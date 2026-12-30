package services

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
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
	res := &types.TripCardResponse{
		Trip: types.TripCardTrip{
			Title: trip.Title, CoverImage: trip.CoverImage, TripType: trip.TripType, StartLocation: trip.StartLocation,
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
