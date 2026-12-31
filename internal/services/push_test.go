package services

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"

	"travel-service/config"
	"travel-service/internal/models"
	"travel-service/internal/types"
)

func strp(s string) *string { return &s }

// Wording and links follow web/src/lib/notifications.ts.
func TestPushMessage(t *testing.T) {
	trip := uuid.New()
	actor := uuid.New()
	comment := uuid.New()
	id := uuid.New()
	base := models.GetNotificationForPushRow{ID: id, ActorID: &actor, ActorName: strp("Asha"), TripID: &trip, TripTitle: strp("Annapurna")}

	cases := []struct {
		typ, rsvp     string
		comment       bool
		body, wantURL string
	}{
		{"rsvp", "maybe", false, "Asha might come to Annapurna.", "/trips/" + trip.String() + "/people"},
		{"settlement_pending", "", false, "Asha says they paid you back for Annapurna. Confirm it once the money arrives.", "/trips/" + trip.String() + "/balances"},
		{"settlement_disputed", "", false, "Asha says they didn't get your payment for Annapurna.", "/trips/" + trip.String() + "/balances"},
		{"pool_reminder", "", false, "Asha reminded you to pay your share into the pool for Annapurna.", "/trips/" + trip.String() + "/balances#pool"},
		{"trip_invite", "", false, "Asha invited you to Annapurna.", "/trips#invitations"},
		{"comment_reply", "", true, "Asha replied to your comment on Annapurna.", "/explore/" + trip.String() + "#comment-" + comment.String()},
		{"follow", "", false, "Asha started following you.", "/u/" + actor.String()},
	}
	for _, c := range cases {
		n := base
		n.Type = c.typ
		if c.rsvp != "" {
			n.RsvpStatus = strp(c.rsvp)
		}
		if c.comment {
			n.CommentID = &comment
		}
		got, ok := pushMessage(n)
		if !ok || got.Body != c.body || got.URL != c.wantURL || got.Title != "Annapurna" || got.Tag != id.String() {
			t.Errorf("%s: got %+v ok=%v, want body %q url %q", c.typ, got, ok, c.body, c.wantURL)
		}
	}

	// A guest joined from their link: the owner is told who, and where to undo it.
	g := base
	g.Type, g.Detail = "guest_joined", strp("Ramesh Thapa")
	if got, ok := pushMessage(g); !ok || got.Body != "Asha joined Annapurna as Ramesh Thapa. You can undo it on the People page." || got.URL != "/trips/"+trip.String()+"/people" {
		t.Errorf("guest_joined: %+v ok=%v", got, ok)
	}

	// No actor, no trip: neutral words and the app name as title.
	n := models.GetNotificationForPushRow{ID: id, Type: "waitlist_promoted"}
	if got, _ := pushMessage(n); got.Title != "Travelog" || got.Body != "A spot opened up: you're going to your trip." || got.URL != "/trips" {
		t.Errorf("bare waitlist_promoted: %+v", got)
	}
	if _, ok := pushMessage(models.GetNotificationForPushRow{Type: "something_new"}); ok {
		t.Error("an unknown type must not be pushed")
	}
}

func withPushConfig(t *testing.T) {
	t.Helper()
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	saved, savedHosts := config.Env, pushServiceHosts
	config.Env.VAPIDPublicKey, config.Env.VAPIDPrivateKey, config.Env.VAPIDSubject = pub, priv, "mailto:test@test.local"
	// httptest's TLS server stands in for a push service.
	pushServiceHosts = append([]string{"127.0.0.1"}, savedHosts...)
	t.Cleanup(func() { config.Env = saved; pushHTTPClient = nil; pushServiceHosts = savedHosts })
}

// fakeSubKeys are a real P-256 public key and auth secret, as a browser would send.
func fakeSubKeys(t *testing.T) (p256dh, auth string) {
	t.Helper()
	// A VAPID public key is the same encoding (uncompressed P-256 point, base64url) as p256dh.
	_, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return pub, "AAAAAAAAAAAAAAAAAAAAAA"
}

func TestPushSubscribeAndDeliver(t *testing.T) {
	e := newPubEnv(t)
	withPushConfig(t)
	svc := NewPushService()

	var mu sync.Mutex
	hits := map[string]http.Header{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path] = r.Header.Clone()
		mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/gone-") {
			w.WriteHeader(http.StatusGone)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	pushHTTPClient = srv.Client()

	alice := e.user("alice")
	bob := e.user("bob")
	p256dh, auth := fakeSubKeys(t)
	sub := func(user uuid.UUID, path string) {
		t.Helper()
		in := types.PushSubscriptionInput{Endpoint: srv.URL + path + "-" + uuid.NewString()}
		in.Keys.P256dh, in.Keys.Auth = p256dh, auth
		if err := svc.Subscribe(e.ctx, user, in); err != nil {
			t.Fatalf("subscribe %s: %v", path, err)
		}
	}
	sub(alice, "/ok")
	sub(alice, "/gone")

	// Bad input is refused.
	if err := svc.Subscribe(e.ctx, alice, types.PushSubscriptionInput{Endpoint: "http://insecure"}); err == nil {
		t.Error("a non-https endpoint must be refused")
	}
	// So is an https endpoint that isn't a known push service (no requests to internal hosts).
	for _, ep := range []string{"https://169.254.169.254/latest/meta-data", "https://localhost:8080/x", "https://fcm.googleapis.com.evil.example/x"} {
		in := types.PushSubscriptionInput{Endpoint: ep}
		in.Keys.P256dh, in.Keys.Auth = p256dh, auth
		if err := svc.Subscribe(e.ctx, alice, in); statusOf(err) != http.StatusUnprocessableEntity {
			t.Errorf("subscribe %s: %v, want 422", ep, err)
		}
	}

	n, err := e.q.InsertNotification(e.ctx, models.InsertNotificationParams{UserID: alice, Type: "friend_request", ActorID: &bob})
	if err != nil {
		t.Fatal(err)
	}
	sendPush(e.ctx, e.q, n.ID)

	if len(hits) != 2 {
		t.Fatalf("push service hits = %d, want 2 (one per subscription)", len(hits))
	}
	for path, h := range hits {
		if !strings.HasPrefix(h.Get("Authorization"), "vapid ") || h.Get("Content-Encoding") != "aes128gcm" {
			t.Errorf("%s: missing VAPID auth or encryption headers: %v", path, h)
		}
		if sub := vapidJWTSub(t, h.Get("Authorization")); sub != "mailto:test@test.local" {
			t.Errorf("%s: VAPID sub = %q, want mailto:test@test.local", path, sub)
		}
	}
	left, _ := e.q.ListPushSubscriptions(e.ctx, alice)
	if len(left) != 1 || !strings.Contains(left[0].Endpoint, "/ok-") {
		t.Fatalf("after a 410 the gone subscription must be deleted; left %d", len(left))
	}

	// The same browser signing in as Bob moves to Bob; Alice can't remove Bob's.
	in := types.PushSubscriptionInput{Endpoint: left[0].Endpoint}
	in.Keys.P256dh, in.Keys.Auth = p256dh, auth
	if err := svc.Subscribe(e.ctx, bob, in); err != nil {
		t.Fatal(err)
	}
	if a, _ := e.q.ListPushSubscriptions(e.ctx, alice); len(a) != 0 {
		t.Errorf("alice still has %d subscriptions after the browser moved to bob", len(a))
	}
	_ = svc.Unsubscribe(e.ctx, alice, in.Endpoint)
	if b, _ := e.q.ListPushSubscriptions(e.ctx, bob); len(b) != 1 {
		t.Errorf("alice removed bob's subscription")
	}
	if err := svc.Unsubscribe(e.ctx, bob, in.Endpoint); err != nil {
		t.Fatal(err)
	}
	if b, _ := e.q.ListPushSubscriptions(e.ctx, bob); len(b) != 0 {
		t.Errorf("bob's unsubscribe left %d", len(b))
	}
}

// vapidJWTSub reads the "sub" claim from a "vapid t=<jwt>, k=<key>" Authorization header.
func vapidJWTSub(t *testing.T, header string) string {
	t.Helper()
	tok := strings.TrimPrefix(strings.SplitN(header, ",", 2)[0], "vapid t=")
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a JWT: %q", header)
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims struct {
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		t.Fatal(err)
	}
	return claims.Sub
}

func TestPushEndpointAllowed(t *testing.T) {
	for ep, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                 true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":  true,
		"https://web.push.apple.com/abc":                          true,
		"https://wns2-par02p.notify.windows.com/w/?token=abc":     true,
		"https://FCM.googleapis.com/fcm/send/abc":                 true,
		"https://jmt17.google.com/fcm/send/abc":                   true,
		"https://JMT3.google.com/fcm/send/abc":                    true,
		"https://jmt.google.com/fcm/send/abc":                     false,
		"https://xjmt17.google.com/fcm/send/abc":                  false,
		"https://jmt17.google.com.evil.example/fcm/send/abc":      false,
		"https://accounts.google.com/x":                           false,
		"http://fcm.googleapis.com/fcm/send/abc":                  false,
		"https://storage.googleapis.com/x":                        false,
		"https://evilpush.apple.com/x":                            false,
		"https://push.apple.com.evil.example/x":                   false,
		"https://user@fcm.googleapis.com/x":                       false,
		"https://127.0.0.1/x":                                     false,
		"https://[::1]/x":                                         false,
		"https://fcm.googleapis.com.evil.example/fcm/send":        false,
		"https://metadata.google.internal/computeMetadata/v1/abc": false,
	} {
		if got := pushEndpointAllowed(ep); got != want {
			t.Errorf("pushEndpointAllowed(%q) = %v, want %v", ep, got, want)
		}
	}
}

// A subscription saved before the allowlist (or by any other route) on an unknown host is skipped.
func TestSendPushSkipsUnknownHost(t *testing.T) {
	e := newPubEnv(t)
	withPushConfig(t)
	var mu sync.Mutex
	hits := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	pushHTTPClient = srv.Client()
	alice, bob := e.user("alice"), e.user("bob")
	p256dh, auth := fakeSubKeys(t)
	e.exec("INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth) VALUES ($1, $2, $3, $4)", alice, srv.URL+"/x", p256dh, auth)
	n, err := e.q.InsertNotification(e.ctx, models.InsertNotificationParams{UserID: alice, Type: "friend_request", ActorID: &bob})
	if err != nil {
		t.Fatal(err)
	}
	pushServiceHosts = pushServiceHosts[1:] // drop the test's 127.0.0.1
	sendPush(e.ctx, e.q, n.ID)
	if hits != 0 {
		t.Fatalf("pushed to a host off the allowlist (%d hits)", hits)
	}
	// Back on the list, the same subscription is sent to, so the check above isn't passing by accident.
	pushServiceHosts = append([]string{"127.0.0.1"}, pushServiceHosts...)
	sendPush(e.ctx, e.q, n.ID)
	if hits != 1 {
		t.Fatalf("allowlisted hits = %d, want 1", hits)
	}
}

func TestVAPIDSubscriber(t *testing.T) {
	for in, want := range map[string]string{
		"mailto:you@example.com": "you@example.com",
		"MAILTO:you@example.com": "you@example.com",
		"you@example.com":        "you@example.com",
		"https://example.com":    "https://example.com",
		" mailto:a@b.c ":         "a@b.c",
	} {
		if got := vapidSubscriber(in); got != want {
			t.Errorf("vapidSubscriber(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPushOffWithoutKeys(t *testing.T) {
	saved := config.Env
	t.Cleanup(func() { config.Env = saved })
	config.Env.VAPIDPublicKey = ""
	svc := &PushService{}
	if k := svc.Key(); k.Enabled || k.PublicKey != "" {
		t.Errorf("key without config = %+v, want disabled", k)
	}
	in := types.PushSubscriptionInput{Endpoint: "https://push.example/x"}
	in.Keys.P256dh, in.Keys.Auth = "a", "b"
	if err := svc.Subscribe(t.Context(), uuid.New(), in); err == nil {
		t.Error("subscribe must be refused while push is off")
	}
}
