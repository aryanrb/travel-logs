package services

import (
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/types"
)

func (e *pubEnv) usageEvents(trip uuid.UUID) map[string]bool {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, "SELECT event FROM usage_events WHERE trip_id = $1", trip)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var ev string
		if err := rows.Scan(&ev); err != nil {
			e.t.Fatal(err)
		}
		out[ev] = true
	}
	return out
}

func TestUsageMilestones(t *testing.T) {
	e := newPubEnv(t)
	owner, collab := e.user("owner"), e.user("collab")
	created, err := NewTripService().Create(e.ctx, owner, types.TripInput{Title: "Mardi"})
	if err != nil {
		t.Fatal(err)
	}
	trip := created.ID
	e.trips = append(e.trips, trip)
	t.Cleanup(func() { e.exec("DELETE FROM usage_events WHERE trip_id = $1", trip) })
	e.participant(trip, collab, "collaborator", "accepted")
	if got := e.usageEvents(trip); !got[usageTripCreated] || len(got) != 1 {
		t.Fatalf("after create: %v", got)
	}

	if _, err := NewExpenseService().Create(e.ctx, trip, owner, types.ExpenseInput{
		Title: "Lodge", Amount: 1000, Date: types.Date(d(2026, 3, 1)),
		PaidBy: types.PartyRef{UserID: uptr(owner)}, SplitMethod: "equal",
		SharedAmong: []types.ShareInput{{UserID: uptr(owner)}, {UserID: uptr(collab)}},
	}); err != nil {
		t.Fatal(err)
	}
	if !e.usageEvents(trip)[usageFirstExpense] {
		t.Fatal("first expense not recorded")
	}

	// A partial repayment is the first one but doesn't settle the trip; the rest does.
	setts := NewSettlementService()
	pay := func(amount int64) {
		t.Helper()
		if _, err := setts.Create(e.ctx, trip, collab, types.SettlementInput{
			From: types.PartyRef{UserID: uptr(collab)}, To: types.PartyRef{UserID: uptr(owner)},
			Amount: amount, SettledDate: types.Date(d(2026, 3, 2)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	pay(200)
	if got := e.usageEvents(trip); !got[usageFirstRepaid] || got[usageTripSettled] {
		t.Fatalf("after partial: %v", got)
	}
	pay(300)
	if !e.usageEvents(trip)[usageTripSettled] {
		t.Fatal("settled not recorded")
	}

	if err := NewTripService().SetPublic(e.ctx, trip, owner, true, true); err != nil {
		t.Fatal(err)
	}
	copied, err := NewPublicService().Copy(e.ctx, trip, collab, types.CopyTripInput{Title: "My Mardi", StartDate: types.Date(d(2026, 5, 1))})
	if err != nil {
		t.Fatal(err)
	}
	e.trips = append(e.trips, copied.ID)
	t.Cleanup(func() { e.exec("DELETE FROM usage_events WHERE trip_id = $1", copied.ID) })
	if !e.usageEvents(trip)[usageTripPublished] || !e.usageEvents(copied.ID)[usageTripCopied] {
		t.Fatal("publish or copy not recorded")
	}

	rep, err := NewUsageService().Report(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, c := range rep.Events {
		counts[c.Event] = c.Total
	}
	for _, ev := range []string{usageTripCreated, usageFirstExpense, usageFirstRepaid, usageTripSettled, usageTripPublished, usageTripCopied} {
		if counts[ev] < 1 {
			t.Errorf("report missing %s: %v", ev, counts)
		}
	}
	if len(rep.Funnel) != 5 {
		t.Errorf("funnel = %v", rep.Funnel)
	}
}
