package services

import (
	"context"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"travel-service/config"
	db "travel-service/internal/database"
	"travel-service/internal/models"
)

// Timed reminders: settle-up nudges after a trip, "your trip starts tomorrow", and pool due dates.
// Each is an ordinary notification (so it's in the bell and goes out as a phone alert) with no actor.
// Every reminder is claimed in the database before it's sent, so overlapping runs never send one twice.

const (
	settleEveryDays  = 4  // days between settle-up reminders
	settleMaxSent    = 3  // settle-up reminders per person per trip
	settleWindowDays = 30 // trips that ended longer ago than this aren't nagged about
	quietUntil       = 8  // reminders go out from 08:00…
	quietFrom        = 20 // …until 20:00, in REMINDER_TZ
	reminderInterval = time.Hour
)

type RemindersService struct {
	q   *models.Queries
	log *zap.Logger
}

func NewRemindersService() *RemindersService {
	return &RemindersService{q: models.New(db.Client), log: zap.L().Named("reminders")}
}

// ReminderCounts says how many of each reminder a run sent.
type ReminderCounts struct {
	Settle   int  `json:"settle"`
	Starting int  `json:"starting"`
	PoolDue  int  `json:"pool_due"`
	TodoDue  int  `json:"todo_due"`
	Quiet    bool `json:"quiet,omitempty"` // outside sending hours: nothing was checked
}

func reminderTZ() *time.Location {
	if config.Env.ReminderTZ != nil {
		return config.Env.ReminderTZ
	}
	loc, err := time.LoadLocation("Asia/Kathmandu")
	if err != nil {
		return time.UTC
	}
	return loc
}

// localDay is midnight of t's calendar day in the reminder zone, as a UTC date (how dates are stored).
func localDay(t time.Time) time.Time {
	y, m, d := t.In(reminderTZ()).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// Loop runs a pass now and then every hour until ctx ends.
func (s *RemindersService) Loop(ctx context.Context) {
	tick := time.NewTicker(reminderInterval)
	defer tick.Stop()
	for {
		if c, err := s.Run(ctx, time.Now()); err != nil {
			s.log.Warn("run", zap.Error(err))
		} else if c.Settle+c.Starting+c.PoolDue > 0 {
			s.log.Info("sent", zap.Int("settle", c.Settle), zap.Int("starting", c.Starting), zap.Int("pool_due", c.PoolDue))
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Run sends whatever reminders are due at now. Outside sending hours it does nothing.
func (s *RemindersService) Run(ctx context.Context, now time.Time) (ReminderCounts, error) {
	var c ReminderCounts
	if h := now.In(reminderTZ()).Hour(); h < quietUntil || h >= quietFrom {
		c.Quiet = true
		return c, nil
	}
	today := localDay(now)
	tomorrow := today.AddDate(0, 0, 1)
	var err error
	if c.Starting, err = s.tripsStarting(ctx, today, tomorrow); err != nil {
		return c, err
	}
	if c.PoolDue, err = s.poolsDue(ctx, tomorrow); err != nil {
		return c, err
	}
	if c.Settle, err = s.settleUp(ctx, today); err != nil {
		return c, err
	}
	if c.TodoDue, err = s.todosDue(ctx, tomorrow); err != nil {
		return c, err
	}
	return c, nil
}

// todosDue tells whoever a to-do is given to that it's due tomorrow, once per due date.
func (s *RemindersService) todosDue(ctx context.Context, tomorrow time.Time) (int, error) {
	todos, err := s.q.TodosDue(ctx, tomorrow)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, td := range todos {
		claimed, err := s.q.ClaimTodoDueReminder(ctx, td.ID)
		if err != nil {
			return n, err
		}
		if claimed == 0 {
			continue
		}
		title := td.Title
		notify(ctx, s.q, notifyParams{UserID: td.AssigneeID, Type: "todo_due", TripID: &td.TripID, SubjectID: &td.ID, Detail: &title})
		n++
	}
	return n, nil
}

func (s *RemindersService) tripsStarting(ctx context.Context, today, tomorrow time.Time) (int, error) {
	trips, err := s.q.TripsStarting(ctx, models.TripsStartingParams{Today: today, Tomorrow: tomorrow})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range trips {
		claimed, err := s.q.ClaimTripStartReminder(ctx, t.ID)
		if err != nil {
			return n, err
		}
		if claimed == 0 {
			continue // another run got it
		}
		goers, err := s.q.TripGoers(ctx, t.ID)
		if err != nil {
			return n, err
		}
		for _, u := range goers {
			notify(ctx, s.q, notifyParams{UserID: u, Type: "trip_starting", TripID: &t.ID})
			n++
		}
	}
	return n, nil
}

func (s *RemindersService) poolsDue(ctx context.Context, tomorrow time.Time) (int, error) {
	pools, err := s.q.PoolsDue(ctx, tomorrow)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range pools {
		claimed, err := s.q.ClaimPoolDueReminder(ctx, p.TripID)
		if err != nil {
			return n, err
		}
		if claimed == 0 {
			continue
		}
		payers, err := s.q.PoolPayers(ctx, p.TripID)
		if err != nil {
			return n, err
		}
		for _, payer := range payers {
			left := p.PerPerson - payer.Paid - payer.Pending
			if left <= 0 {
				continue
			}
			notify(ctx, s.q, notifyParams{UserID: payer.UserID, Type: "pool_due", TripID: &p.TripID, Amount: &left})
			n++
		}
	}
	return n, nil
}

func (s *RemindersService) settleUp(ctx context.Context, today time.Time) (int, error) {
	trips, err := s.q.TripsToSettle(ctx, models.TripsToSettleParams{Today: today, WindowDays: settleWindowDays})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range trips {
		owed, err := tripDebts(ctx, s.q, t.ID)
		if err != nil {
			return n, err
		}
		for user, amount := range owed {
			claimed, err := s.q.ClaimSettleReminder(ctx, models.ClaimSettleReminderParams{
				TripID: t.ID, UserID: user, MaxSent: settleMaxSent, EveryDays: settleEveryDays,
			})
			if err != nil {
				return n, err
			}
			if claimed == 0 {
				continue
			}
			notify(ctx, s.q, notifyParams{UserID: user, Type: "settle_reminder", TripID: &t.ID, Amount: &amount})
			n++
		}
	}
	return n, nil
}

// tripDebts is what each account holder still owes on a trip, as the Balances screen shows it.
func tripDebts(ctx context.Context, q *models.Queries, tripID uuid.UUID) (map[uuid.UUID]int64, error) {
	expenses, err := q.ListExpenses(ctx, tripID)
	if err != nil {
		return nil, err
	}
	shares, err := q.ListTripShares(ctx, tripID)
	if err != nil {
		return nil, err
	}
	setts, err := q.ListSettlements(ctx, tripID)
	if err != nil {
		return nil, err
	}
	var collector *uuid.UUID
	if pool, err := q.GetPool(ctx, tripID); err == nil {
		collector = &pool.CollectorID
	}
	return debtsFrom(aggregateBalances(expenses, shares, setts), setts, collector), nil
}

// debtsFrom mirrors settleUp's plan in web/src/lib/money.ts for everyone but the pool collector:
// a repayment still waiting for confirmation counts as made (so its sender isn't nagged about it).
// The collector holds the pool's money, so they're never told to pay; external payers have no account.
func debtsFrom(agg map[partyKey]*balanceAgg, setts []models.Settlement, collector *uuid.UUID) map[uuid.UUID]int64 {
	plan := map[uuid.UUID]int64{}
	for k, v := range agg {
		if k.isUser {
			plan[k.id] = v.paid - v.share + v.settledPaid - v.settledRecv
		}
	}
	for _, st := range setts {
		if st.Status != "pending" || st.Kind == "contribution" {
			continue
		}
		if st.FromUserID != nil {
			if _, ok := plan[*st.FromUserID]; ok {
				plan[*st.FromUserID] += st.Amount
			}
		}
		if st.ToUserID != nil {
			if _, ok := plan[*st.ToUserID]; ok {
				plan[*st.ToUserID] -= st.Amount
			}
		}
	}
	owed := map[uuid.UUID]int64{}
	for user, net := range plan {
		if net < 0 && (collector == nil || user != *collector) {
			owed[user] = -net
		}
	}
	return owed
}
