package services

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

// CardService hands out the random code behind a finished trip's shareable picture card, and serves the
// card's headline by that code. The code never reveals the trip; the owner can turn it off.
type CardService struct {
	q   *models.Queries
	log *zap.Logger
}

func NewCardService() *CardService {
	return &CardService{q: models.New(db.Client), log: zap.L().Named("CardService")}
}

// tripEnded reports whether the trip's end date is before today, in the reminder zone (Nepal by default).
// A trip without an end date never counts as ended.
func tripEnded(t models.Trip, now time.Time) bool {
	return t.EndDate != nil && localDay(*t.EndDate).Before(localDay(now))
}

func newCardCode() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// GetOrCreate returns the trip's card code, making one the first time. Anyone on the trip may, once it has ended.
func (s *CardService) GetOrCreate(ctx context.Context, tripID, userID uuid.UUID) (*types.CardLinkResponse, error) {
	_, trip, err := requireViewer(ctx, s.q, tripID, userID)
	if err != nil {
		return nil, err
	}
	if !tripEnded(trip, time.Now()) {
		return nil, apperror.UnprocessableEntity("the trip hasn't ended yet")
	}
	if link, err := s.q.GetCardLinkByTrip(ctx, tripID); err == nil {
		return &types.CardLinkResponse{Code: link.Code}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.FromDB(err)
	}
	code, err := newCardCode()
	if err != nil {
		return nil, err
	}
	link, err := s.q.InsertCardLink(ctx, models.InsertCardLinkParams{TripID: tripID, Code: code, CreatedBy: &userID})
	if errors.Is(err, pgx.ErrNoRows) {
		// Someone else made it at the same moment: use theirs.
		link, err = s.q.GetCardLinkByTrip(ctx, tripID)
	}
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	return &types.CardLinkResponse{Code: link.Code}, nil
}

// Get returns the trip's card code when there is one (anyone on the trip), so the owner can always turn it off.
func (s *CardService) Get(ctx context.Context, tripID, userID uuid.UUID) (*types.CardLinkResponse, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	link, err := s.q.GetCardLinkByTrip(ctx, tripID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.NotFound("this trip has no card link")
		}
		return nil, apperror.FromDB(err)
	}
	return &types.CardLinkResponse{Code: link.Code}, nil
}

// TurnOff deletes the trip's card code, so its link stops working. Owner only; nothing to do when there's none.
func (s *CardService) TurnOff(ctx context.Context, tripID, userID uuid.UUID) error {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return err
	}
	return apperror.FromDBOrNil(s.q.DeleteCardLink(ctx, tripID))
}

// Headline is what the card shows. The per-person cost appears only when the trip is public and shows its costs.
func (s *CardService) Headline(ctx context.Context, code string) (*types.TripCardResponse, error) {
	link, err := s.q.GetCardLinkByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.NotFound("this card link doesn't work")
		}
		return nil, apperror.FromDB(err)
	}
	trip, err := s.q.GetTrip(ctx, link.TripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	rawDests, err := s.q.ListDestinations(ctx, trip.ID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	dests := make([]types.TripCardDestination, len(rawDests))
	for i, d := range rawDests {
		dests[i] = types.TripCardDestination{Name: d.Name, SortOrder: d.SortOrder}
	}
	travellers, err := tripMembers(ctx, s.q, trip.ID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	if trip.IsPublic {
		// Match the public page, which counts the owner and collaborators (not viewers).
		collabs, err := s.q.ListPublicPeople(ctx, trip.ID)
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		travellers = len(collabs) + 1
	}
	cover, coverPath := trip.CoverImage, (*string)(nil)
	if _, uploaded := cardCoverSource(trip.CoverImage); uploaded {
		p := "/v1/public/cards/" + code + "/cover"
		cover, coverPath = nil, &p
	}
	res := &types.TripCardResponse{
		Trip: types.TripCardTrip{
			Title: trip.Title, CoverImage: cover, CoverPath: coverPath, TripType: trip.TripType, StartLocation: trip.StartLocation,
			StartDate: types.DateFromPtr(trip.StartDate), EndDate: types.DateFromPtr(trip.EndDate), Currency: trip.Currency,
		},
		Destinations: dests,
		Travellers:   travellers,
	}
	if trip.IsPublic && trip.ShowCostsPublic {
		total, err := s.q.PublicTotalExpenses(ctx, trip.ID)
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		res.CostPerPerson = costPerPerson(true, total, int32(travellers))
	}
	return res, nil
}

// cardCoverSource is the address to fetch an uploaded (ImageKit) cover from, as a JPEG up to 1200px wide.
// ok is false for anything else: a cover linked from another site is shown as it is, never fetched here.
func cardCoverSource(cover *string) (string, bool) {
	if cover == nil {
		return "", false
	}
	u, err := url.Parse(*cover)
	if err != nil || u.Scheme != "https" || u.Host != "ik.imagekit.io" {
		return "", false
	}
	q := u.Query()
	q.Del("tr")
	rest := q.Encode()
	if rest != "" {
		rest += "&"
	}
	// ImageKit's documented form is plain commas.
	return fmt.Sprintf("https://ik.imagekit.io%s?%str=w-1200,f-jpg", u.EscapedPath(), rest), true
}

var coverClient = &http.Client{Timeout: 10 * time.Second}

const maxCoverBytes = 8 << 20

// Cover streams a card's uploaded cover, so the card never hands out its address. The caller closes body.
func (s *CardService) Cover(ctx context.Context, code string) (body io.ReadCloser, contentType string, err error) {
	link, err := s.q.GetCardLinkByCode(ctx, code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", apperror.NotFound("this card link doesn't work")
		}
		return nil, "", apperror.FromDB(err)
	}
	trip, err := s.q.GetTrip(ctx, link.TripID)
	if err != nil {
		return nil, "", apperror.FromDB(err)
	}
	return fetchCover(ctx, trip.CoverImage)

}

// fetchCover streams a trip's uploaded cover (ImageKit only, JPEG or PNG, size-capped) so a public page
// can show it without revealing its address, which contains the uploader's id.
func fetchCover(ctx context.Context, cover *string) (io.ReadCloser, string, error) {
	src, ok := cardCoverSource(cover)
	if !ok {
		return nil, "", apperror.NotFound("there's no uploaded cover")
	}
	return fetchImage(ctx, src)
}

// fetchImage streams an ImageKit image (JPEG or PNG, size-capped) from an address already checked by
// cardCoverSource.
func fetchImage(ctx context.Context, src string) (io.ReadCloser, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return nil, "", err
	}
	res, err := coverClient.Do(req)
	if err != nil {
		return nil, "", apperror.NotFound("the cover couldn't be loaded")
	}
	ct := strings.TrimSpace(strings.Split(res.Header.Get("Content-Type"), ";")[0])
	if res.StatusCode != http.StatusOK || (ct != "image/jpeg" && ct != "image/png") {
		res.Body.Close()
		return nil, "", apperror.NotFound("the cover couldn't be loaded")
	}
	return struct {
		io.Reader
		io.Closer
	}{io.LimitReader(res.Body, maxCoverBytes), res.Body}, ct, nil
}
