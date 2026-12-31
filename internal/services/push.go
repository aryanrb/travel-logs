package services

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"travel-service/config"
	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

// PushService stores the browsers people turned phone alerts on in.
type PushService struct {
	q *models.Queries
}

func NewPushService() *PushService {
	return &PushService{q: models.New(db.Client)}
}

// Key tells the web app whether push is on, and the public key browsers subscribe with.
func (s *PushService) Key() types.PushKeyResponse {
	if !config.Env.PushEnabled() {
		return types.PushKeyResponse{Enabled: false}
	}
	return types.PushKeyResponse{Enabled: true, PublicKey: config.Env.VAPIDPublicKey}
}

// Subscribe saves this browser for the caller. A browser already saved for someone else
// (another account signed in on the same device) moves to the caller.
func (s *PushService) Subscribe(ctx context.Context, userID uuid.UUID, in types.PushSubscriptionInput) error {
	if !config.Env.PushEnabled() {
		return apperror.BadRequest("phone alerts aren't set up on this server")
	}
	if !strings.HasPrefix(in.Endpoint, "https://") || len(in.Endpoint) > 2048 || in.Keys.P256dh == "" || in.Keys.Auth == "" ||
		len(in.Keys.P256dh) > 256 || len(in.Keys.Auth) > 256 {
		return apperror.BadRequest("invalid push subscription")
	}
	if !pushEndpointAllowed(in.Endpoint) {
		return apperror.UnprocessableEntity("this browser's push service isn't supported")
	}
	return apperror.FromDBOrNil(s.q.UpsertPushSubscription(ctx, models.UpsertPushSubscriptionParams{
		UserID: userID, Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth,
	}))
}

// pushServiceHosts are the browsers' push services we send to; the server POSTs to whatever
// endpoint a browser hands over, so anything else is refused (no requests to internal hosts).
// An entry starting with "." matches any subdomain; otherwise the host must match exactly.
var pushServiceHosts = []string{
	"fcm.googleapis.com",         // Chrome, Edge on Android, Opera, Samsung Internet
	"android.googleapis.com",     // older Chrome subscriptions (GCM)
	".push.services.mozilla.com", // Firefox (updates.push.services.mozilla.com)
	".push.apple.com",            // Safari (web.push.apple.com)
	".notify.windows.com",        // Edge on Windows (WNS)
}

// Newer Chrome hands out FCM endpoints on numbered Google hosts (https://jmt17.google.com/fcm/send/...).
var chromePushHost = regexp.MustCompile(`^jmt[0-9]+\.google\.com$`)

// pushEndpointAllowed reports whether endpoint is https on a known push service host.
func pushEndpointAllowed(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	if chromePushHost.MatchString(host) {
		return true
	}
	for _, h := range pushServiceHosts {
		if strings.HasPrefix(h, ".") {
			if strings.HasSuffix(host, h) {
				return true
			}
		} else if host == h {
			return true
		}
	}
	return false
}

// Unsubscribe forgets this browser, if it's the caller's.
func (s *PushService) Unsubscribe(ctx context.Context, userID uuid.UUID, endpoint string) error {
	if endpoint == "" {
		return apperror.BadRequest("endpoint is required")
	}
	return apperror.FromDBOrNil(s.q.DeletePushSubscription(ctx, models.DeletePushSubscriptionParams{UserID: userID, Endpoint: endpoint}))
}

// ─── Sending ──────────────────────────────────────────────────────────────────

// pushPayload is what the service worker shows. Keep in step with web/public/sw.js.
type pushPayload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	// Same tag replaces an earlier alert instead of stacking (one per notification).
	Tag string `json:"tag"`
}

const pushTimeout = 20 * time.Second

// pushHTTPClient replaces the default client in tests.
var pushHTTPClient webpush.HTTPClient

// pushAsync sends notification id to its recipient's browsers in the background. Best-effort:
// failures are logged, never surfaced. Callers must have committed the notification already.
func pushAsync(id uuid.UUID) {
	if !config.Env.PushEnabled() || db.Client == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
		defer cancel()
		sendPush(ctx, models.New(db.Client), id)
	}()
}

func sendPush(ctx context.Context, q *models.Queries, id uuid.UUID) {
	log := zap.L().Named("push")
	n, err := q.GetNotificationForPush(ctx, id)
	if err != nil {
		log.Warn("load notification", zap.Error(err))
		return
	}
	// Muted types and trips still show in the app; they just don't buzz the phone.
	if muted, err := q.PushMuted(ctx, models.PushMutedParams{UserID: n.UserID, Type: n.Type, TripID: n.TripID}); err != nil {
		log.Warn("muted", zap.Error(err))
	} else if muted {
		return
	}
	subs, err := q.ListPushSubscriptions(ctx, n.UserID)
	if err != nil {
		log.Warn("list subscriptions", zap.Error(err))
		return
	}
	if len(subs) == 0 {
		return
	}
	msg, ok := pushMessage(n)
	if !ok {
		return
	}
	body, _ := json.Marshal(msg)
	opts := &webpush.Options{
		Subscriber:      vapidSubscriber(config.Env.VAPIDSubject),
		VAPIDPublicKey:  config.Env.VAPIDPublicKey,
		VAPIDPrivateKey: config.Env.VAPIDPrivateKey,
		TTL:             int((24 * time.Hour).Seconds()),
		Urgency:         webpush.UrgencyNormal,
		HTTPClient:      pushHTTPClient,
	}
	for _, sub := range subs {
		if !pushEndpointAllowed(sub.Endpoint) {
			log.Warn("skip subscription on an unknown push service")
			continue
		}
		res, err := webpush.SendNotificationWithContext(ctx, body, &webpush.Subscription{
			Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
		}, opts)
		if err != nil {
			log.Warn("send", zap.Error(err))
			continue
		}
		res.Body.Close()
		switch {
		case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
			// The browser unsubscribed or the person cleared site data: stop sending there.
			if err := q.DeletePushSubscriptionByEndpoint(ctx, sub.Endpoint); err != nil {
				log.Warn("delete expired subscription", zap.Error(err))
			}
		case res.StatusCode >= 400:
			log.Warn("push service refused", zap.Int("status", res.StatusCode))
		}
	}
}

// vapidSubscriber strips a leading "mailto:" from VAPID_SUBJECT: webpush-go adds its own to
// anything not starting with "https:", so "mailto:you@example.com" would become "mailto:mailto:…".
func vapidSubscriber(subject string) string {
	subject = strings.TrimSpace(subject)
	if len(subject) >= len("mailto:") && strings.EqualFold(subject[:len("mailto:")], "mailto:") {
		return subject[len("mailto:"):]
	}
	return subject
}

var rsvpWords = map[string]string{
	"going": "is going to", "maybe": "might come to", "declined": "can't make it to",
	"waitlist": "joined the waitlist for", "requested": "asked to join",
}

// pushMessage words a notification and says where tapping it goes. Keep in step with
// describeNotification in web/src/lib/notifications.ts. ok is false for a type it doesn't know.
func pushMessage(n models.GetNotificationForPushRow) (pushPayload, bool) {
	who := "Someone"
	if n.ActorName != nil && *n.ActorName != "" {
		who = *n.ActorName
	}
	trip := "your trip"
	if n.TripTitle != nil && *n.TripTitle != "" {
		trip = *n.TripTitle
	}
	tripPath := func(suffix string) string {
		if n.TripID == nil {
			return "/trips"
		}
		return "/trips/" + n.TripID.String() + suffix
	}
	comment := "/notifications"
	if n.TripID != nil {
		comment = "/explore/" + n.TripID.String() + "#comments-heading"
		if n.CommentID != nil {
			comment = "/explore/" + n.TripID.String() + "#comment-" + n.CommentID.String()
		}
	}
	amount := func() string {
		if n.Amount == nil || n.TripCurrency == nil {
			return "money"
		}
		return formatMinor(*n.Amount, *n.TripCurrency)
	}
	profile := "/friends"
	if n.ActorID != nil {
		profile = "/u/" + n.ActorID.String()
	}

	var body, url string
	switch n.Type {
	case "rsvp":
		w, ok := rsvpWords[strVal(n.RsvpStatus)]
		if !ok {
			w = rsvpWords["going"]
		}
		body, url = fmt.Sprintf("%s %s %s.", who, w, trip), tripPath("/people")
	case "rsvp_request":
		body, url = fmt.Sprintf("%s asked to join %s.", who, trip), tripPath("/people")
	case "waitlist_promoted":
		body, url = fmt.Sprintf("A spot opened up: you're going to %s.", trip), tripPath("")
	case "comment":
		body, url = fmt.Sprintf("%s asked a question on %s.", who, trip), comment
	case "comment_reply":
		body, url = fmt.Sprintf("%s replied to your comment on %s.", who, trip), comment
	case "friend_request":
		body, url = fmt.Sprintf("%s wants to be your friend.", who), "/friends?tab=requests"
	case "friend_accepted":
		body, url = fmt.Sprintf("%s accepted your friend request.", who), profile
	case "follow":
		body, url = fmt.Sprintf("%s started following you.", who), profile
	case "like":
		url = "/trips"
		if n.TripID != nil {
			url = "/explore/" + n.TripID.String()
		}
		body = fmt.Sprintf("%s liked %s.", who, trip)
	case "pool_contribution":
		body, url = fmt.Sprintf("%s says they paid into the pool for %s. Confirm it once the money arrives.", who, trip), tripPath("/balances")
	case "settlement_pending":
		body, url = fmt.Sprintf("%s says they paid you back for %s. Confirm it once the money arrives.", who, trip), tripPath("/balances")
	case "settlement_disputed":
		body, url = fmt.Sprintf("%s says they didn't get your payment for %s.", who, trip), tripPath("/balances")
	case "settlement_confirmed":
		body, url = fmt.Sprintf("%s confirmed your repayment for %s.", who, trip), tripPath("/balances")
	case "trip_invite":
		body, url = fmt.Sprintf("%s invited you to %s.", who, trip), "/trips#invitations"
	case "invite_accepted":
		body, url = fmt.Sprintf("%s joined %s.", who, trip), tripPath("/people")
	case "guest_joined":
		guest := "a guest"
		if n.Detail != nil && *n.Detail != "" {
			guest = *n.Detail
		}
		body, url = fmt.Sprintf("%s joined %s as %s. You can undo it on the People page.", who, trip, guest), tripPath("/people")
	case "invite_declined":
		body, url = fmt.Sprintf("%s declined your invitation to %s.", who, trip), tripPath("/people")
	case "pool_started":
		body, url = fmt.Sprintf("%s started a trip pool for %s. Pay in your share.", who, trip), tripPath("/balances#pool")
	case "pool_reminder":
		body, url = fmt.Sprintf("%s reminded you to pay your share into the pool for %s.", who, trip), tripPath("/balances#pool")
	case "todo_assigned":
		task := "a to-do"
		if n.Detail != nil && *n.Detail != "" {
			task = "“" + *n.Detail + "”"
		}
		body, url = fmt.Sprintf("%s gave you %s for %s.", who, task, trip), tripPath("/todos")
	case "todo_due":
		task := "A to-do"
		if n.Detail != nil && *n.Detail != "" {
			task = "“" + *n.Detail + "”"
		}
		body, url = fmt.Sprintf("%s is due tomorrow for %s.", task, trip), tripPath("/todos")
	case "budget_near", "budget_over":
		budget := "budget"
		if n.Detail != nil && *n.Detail != "" {
			budget = *n.Detail + " budget"
		}
		if n.Type == "budget_near" {
			body = fmt.Sprintf("%s has used 90%% of its %s (%s).", trip, budget, amount())
		} else {
			body = fmt.Sprintf("%s is over its %s of %s.", trip, budget, amount())
		}
		url = tripPath("/summary")
	case "settle_reminder":
		body, url = fmt.Sprintf("You still owe %s for %s.", amount(), trip), tripPath("/balances")
	case "pool_due":
		body, url = fmt.Sprintf("Your %s pool share for %s is due tomorrow.", amount(), trip), tripPath("/balances#pool")
	case "trip_starting":
		when := "soon"
		if n.TripStartDate != nil {
			switch days := int(n.TripStartDate.Sub(localDay(time.Now())).Hours() / 24); days {
			case 0:
				when = "today"
			case 1:
				when = "tomorrow"
			}
		}
		body, url = fmt.Sprintf("%s starts %s.", trip, when), tripPath("")
	default:
		return pushPayload{}, false
	}
	title := "Travelog"
	if n.TripTitle != nil && *n.TripTitle != "" {
		title = *n.TripTitle
	}
	return pushPayload{Title: title, Body: body, URL: url, Tag: n.ID.String()}, true
}
