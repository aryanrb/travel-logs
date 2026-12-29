package services

import (
	"context"

	"github.com/google/uuid"
	"go.uber.org/zap"

	db "travel-service/internal/database"
	"travel-service/internal/models"
	"travel-service/internal/types"
	"travel-service/internal/utils/apperror"
)

// Usage milestones: one row per (event, trip), no user and no content. See migration 025.
const (
	usageTripCreated   = "trip_created"
	usageTripCopied    = "trip_copied" // the new trip made from a public one
	usageFirstExpense  = "first_expense"
	usagePoolStarted   = "pool_started"
	usageFirstRepaid   = "first_settlement"
	usageTripSettled   = "trip_settled" // nobody with an account owes anything (pending repayments count)
	usageTripPublished = "trip_published"
	usageTodoAdded     = "first_todo"
	usagePlanAdded     = "first_planned_activity"
)

// recordUsage notes a milestone. Best-effort: a failure is logged, never surfaced.
func recordUsage(ctx context.Context, q *models.Queries, event string, tripID uuid.UUID) {
	if err := q.RecordUsage(ctx, models.RecordUsageParams{Event: event, TripID: tripID}); err != nil {
		zap.L().Named("usage").Warn("record", zap.String("event", event), zap.Error(err))
	}
}

// afterExpenseSaved runs once an expense is committed, wherever it was added from.
func afterExpenseSaved(ctx context.Context, q *models.Queries, tripID, actor uuid.UUID) {
	recordUsage(ctx, q, usageFirstExpense, tripID)
	checkBudgets(ctx, q, tripID, actor)
}

// afterRepayment runs once a settlement is recorded or confirmed: notes the first one, and the trip
// being settled once nobody with an account owes anything.
func afterRepayment(ctx context.Context, q *models.Queries, tripID uuid.UUID) {
	recordUsage(ctx, q, usageFirstRepaid, tripID)
	debts, err := tripDebts(ctx, q, tripID)
	if err != nil {
		zap.L().Named("usage").Warn("debts", zap.Error(err))
		return
	}
	if len(debts) == 0 {
		recordUsage(ctx, q, usageTripSettled, tripID)
	}
}

// UsageService reports the counts to moderators.
type UsageService struct{ q *models.Queries }

func NewUsageService() *UsageService { return &UsageService{q: models.New(db.Client)} }

func (s *UsageService) Report(ctx context.Context) (*types.UsageReport, error) {
	rows, err := s.q.UsageCounts(ctx)
	if err != nil {
		return nil, apperror.FromDB(err)
	}
	out := &types.UsageReport{Events: make([]types.UsageCount, len(rows))}
	for i, r := range rows {
		out.Events[i] = types.UsageCount{Event: r.Event, Total: r.Total, Last7Days: r.Last7Days, Last30Days: r.Last30Days}
	}
	for _, f := range []struct{ from, to string }{
		{usageTripCreated, usageFirstExpense},
		{usageFirstExpense, usageTripSettled},
		{usageTripCopied, usageFirstExpense},
		{usageTripCreated, usagePoolStarted},
		{usageTripSettled, usageTripPublished},
	} {
		n, err := s.q.UsageFollowedBy(ctx, models.UsageFollowedByParams{FirstEvent: f.from, ThenEvent: f.to})
		if err != nil {
			return nil, apperror.FromDB(err)
		}
		out.Funnel = append(out.Funnel, types.UsageStep{From: f.from, To: f.to, Count: n})
	}
	return out, nil
}
