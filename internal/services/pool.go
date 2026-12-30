package services

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

type PoolService struct {
	q   *models.Queries
	db  *pgxpool.Pool
	log *zap.Logger
}

func NewPoolService() *PoolService {
	return &PoolService{q: models.New(db.Client), db: db.Client, log: zap.L().Named("PoolService")}
}

// poolPerPerson returns a trip pool's per_person figure, or nil when none (used by
// the join page's planned_cost_per_person).
func poolPerPerson(ctx context.Context, q *models.Queries, tripID uuid.UUID) *int64 {
	p, err := q.GetPool(ctx, tripID)
	if err != nil {
		return nil
	}
	v := p.PerPerson
	return &v
}

func (s *PoolService) Get(ctx context.Context, tripID, userID uuid.UUID) (*types.PoolResponse, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	pool, err := s.q.GetPool(ctx, tripID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.NotFound("this trip has no pool")
		}
		return nil, apperror.FromDB(err)
	}
	collected, err := s.q.PoolCollected(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	spent, err := s.q.PoolSpent(ctx, tripID)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	return &types.PoolResponse{
		Enabled: true, CollectorID: pool.CollectorID, PerPerson: pool.PerPerson,
		DueDate: types.DateFromPtr(pool.DueDate), Collected: collected, Spent: spent, PaymentQR: pool.PaymentQr, RemindedAt: pool.RemindedAt,
	}, nil
}

// SetPaymentQR sets or clears the payment QR. Only the collector may: it's their
// account the money goes to, so not even the owner can change it for them.
func (s *PoolService) SetPaymentQR(ctx context.Context, tripID, userID uuid.UUID, in types.PoolQRInput) (*types.PoolResponse, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	pool, err := s.q.GetPool(ctx, tripID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.NotFound("this trip has no pool")
		}
		return nil, apperror.FromDB(err)
	}
	if pool.CollectorID != userID {
		return nil, apperror.Forbidden("only the collector can change the payment QR")
	}
	qr, err := normalizeHTTPSURL(in.PaymentQR)
	if err != nil {
		return nil, err
	}
	if err := s.q.SetPoolPaymentQR(ctx, models.SetPoolPaymentQRParams{TripID: tripID, PaymentQr: qr}); err != nil {
		return nil, apperror.FromDB(err)
	}
	return s.Get(ctx, tripID, userID)
}

// Set creates or updates the pool (owner only). The collector must be a current
// member with an account.
func (s *PoolService) Set(ctx context.Context, tripID, userID uuid.UUID, in types.PoolInput) (*types.PoolResponse, error) {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	if in.PerPerson <= 0 {
		return nil, apperror.UnprocessableEntity("per_person must be greater than 0 (in minor units)")
	}
	if err := s.requireMember(ctx, tripID, in.CollectorID); err != nil {
		return nil, err
	}
	_, existed := s.q.GetPool(ctx, tripID)
	isNew := errors.Is(existed, pgx.ErrNoRows)
	if _, err := s.q.UpsertPool(ctx, models.UpsertPoolParams{
		TripID: tripID, CollectorID: in.CollectorID, PerPerson: in.PerPerson, DueDate: types.DatePtr(in.DueDate),
	}); err != nil {
		return nil, apperror.FromDB(err)
	}
	// A new pool asks everyone who pays in for their share.
	if isNew {
		s.notifyPayers(ctx, tripID, userID, "pool_started", false)
		recordUsage(ctx, s.q, usagePoolStarted, tripID)
	}
	return s.Get(ctx, tripID, userID)
}

// Remind nudges everyone who still owes the pool (not counting what they say
// they've sent and the collector hasn't confirmed yet). Collector only, at most
// once a day.
func (s *PoolService) Remind(ctx context.Context, tripID, userID uuid.UUID) (*types.PoolRemindResponse, error) {
	if _, _, err := requireViewer(ctx, s.q, tripID, userID); err != nil {
		return nil, err
	}
	pool, err := s.q.GetPool(ctx, tripID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperror.NotFound("this trip has no pool")
		}
		return nil, apperror.FromDB(err)
	}
	if pool.CollectorID != userID {
		return nil, apperror.Forbidden("only the collector can send reminders")
	}
	if pool.RemindedAt != nil && time.Since(*pool.RemindedAt) < remindEvery {
		return nil, apperror.TooManyRequests("You've already sent reminders today. Try again tomorrow.")
	}
	n := s.notifyPayers(ctx, tripID, userID, "pool_reminder", true)
	if n > 0 {
		if err := s.q.SetPoolReminded(ctx, tripID); err != nil {
			return nil, apperror.FromDB(err)
		}
	}
	return &types.PoolRemindResponse{Reminded: n}, nil
}

// remindEvery is how often the collector may send pool reminders.
const remindEvery = 24 * time.Hour

// notifyPayers notifies the people asked to pay into the pool (only those who
// still owe, when owingOnly) and returns how many it notified.
func (s *PoolService) notifyPayers(ctx context.Context, tripID, actorID uuid.UUID, kind string, owingOnly bool) int {
	pool, err := s.q.GetPool(ctx, tripID)
	if err != nil {
		return 0
	}
	payers, err := s.q.PoolPayers(ctx, tripID)
	if err != nil {
		s.log.Warn("pool payers", zap.Error(err))
		return 0
	}
	n := 0
	for _, p := range payers {
		if owingOnly && p.Paid+p.Pending >= pool.PerPerson {
			continue
		}
		notify(ctx, s.q, notifyParams{UserID: p.UserID, Type: kind, ActorID: &actorID, TripID: &tripID})
		n++
	}
	return n
}

func (s *PoolService) Delete(ctx context.Context, tripID, userID uuid.UUID) error {
	if _, err := requireOwner(ctx, s.q, tripID, userID); err != nil {
		return err
	}
	// Contributions stay as settlements; pool expenses stay paid by the collector.
	return apperror.FromDBOrNil(s.q.DeletePool(ctx, tripID))
}

// requireMember confirms a user is the owner or an accepted participant with an
// account — the only valid collectors.
func (s *PoolService) requireMember(ctx context.Context, tripID, candidate uuid.UUID) error {
	trip, err := s.q.GetTrip(ctx, tripID)
	if err != nil {
		return apperror.FromDB(err)
	}
	if trip.OwnerID == candidate {
		return nil
	}
	uid := candidate
	p, err := s.q.GetParticipantByTripUser(ctx, models.GetParticipantByTripUserParams{TripID: tripID, UserID: &uid})
	if err != nil || p.Status != "accepted" {
		return apperror.UnprocessableEntity("collector_id must be a current trip member")
	}
	return nil
}
