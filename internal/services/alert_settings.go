package services

import (
	"context"
	"regexp"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

// AlertSettingsService keeps each person's phone-alert choices: notification types they don't want
// pushed, and trips they've muted. Muted things still appear in the in-app list (see sendPush).
type AlertSettingsService struct {
	q    *models.Queries
	pool *pgxpool.Pool
}

func NewAlertSettingsService() *AlertSettingsService {
	return &AlertSettingsService{q: models.New(db.Client), pool: db.Client}
}

// Notification types are snake_case words; anything else is refused rather than stored.
var notificationTypeRe = regexp.MustCompile(`^[a-z][a-z_]{1,39}$`)

func (s *AlertSettingsService) Get(ctx context.Context, userID uuid.UUID) (*types.AlertSettings, error) {
	mutedTypes, err := s.q.ListMutedTypes(ctx, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	trips, err := s.q.ListMutedTrips(ctx, userID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := &types.AlertSettings{MutedTypes: mutedTypes, MutedTrips: make([]types.MutedTrip, len(trips))}
	if out.MutedTypes == nil {
		out.MutedTypes = []string{}
	}
	for i, t := range trips {
		out.MutedTrips[i] = types.MutedTrip{ID: t.ID, Title: t.Title}
	}
	return out, nil
}

// SetMutedTypes replaces the list of types not pushed to this person's devices.
func (s *AlertSettingsService) SetMutedTypes(ctx context.Context, userID uuid.UUID, muted []string) (*types.AlertSettings, error) {
	if len(muted) > 60 {
		return nil, apperror.UnprocessableEntity("too many types")
	}
	for _, t := range muted {
		if !notificationTypeRe.MatchString(t) {
			return nil, apperror.UnprocessableEntity("unknown notification type")
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, apperror.Internal("could not start transaction")
	}
	defer tx.Rollback(ctx)
	qtx := s.q.WithTx(tx)
	if err := qtx.DeleteMutedTypes(ctx, userID); err != nil {
		return nil, apperror.FromDB(err)
	}
	for _, t := range muted {
		if err := qtx.InsertMutedType(ctx, models.InsertMutedTypeParams{UserID: userID, Type: t}); err != nil {
			return nil, apperror.FromDB(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, apperror.Internal("could not save settings")
	}
	return s.Get(ctx, userID)
}

// MuteTrip turns phone alerts for one trip off or back on. Anyone who can see the trip may mute it.
func (s *AlertSettingsService) MuteTrip(ctx context.Context, tripID, userID uuid.UUID, muted bool) (*types.TripMute, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	var err error
	if muted {
		err = s.q.MuteTrip(ctx, models.MuteTripParams{UserID: userID, TripID: tripID})
	} else {
		err = s.q.UnmuteTrip(ctx, models.UnmuteTripParams{UserID: userID, TripID: tripID})
	}
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	return &types.TripMute{Muted: muted}, nil
}

func (s *AlertSettingsService) TripMuted(ctx context.Context, tripID, userID uuid.UUID) (*types.TripMute, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	m, err := s.q.IsTripMuted(ctx, models.IsTripMutedParams{UserID: userID, TripID: tripID})
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	return &types.TripMute{Muted: m}, nil
}
