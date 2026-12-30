package services

import (
	"testing"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

func bp(b bool) *bool { return &b }

func TestPlannedEntries(t *testing.T) {
	e := newPubEnv(t)
	tl := NewTimelineService()
	owner := e.user("owner")
	trip := e.trip(owner, "Plan", tp(d(2026, 4, 1)), tp(d(2026, 4, 5)))

	// Created as a plan with an estimate.
	created, err := tl.CreateEntry(e.ctx, trip, owner, types.EntryInput{
		Title: "Poon Hill sunrise", EntryDate: types.Date(d(2026, 4, 2)), Planned: bp(true), EstimatedCost: i64p(150000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !created.Planned || created.EstimatedCost == nil || *created.EstimatedCost != 150000 {
		t.Fatalf("created = planned %v estimate %v", created.Planned, created.EstimatedCost)
	}

	// An estimate must be positive.
	_, err = tl.CreateEntry(e.ctx, trip, owner, types.EntryInput{Title: "Bad", EntryDate: types.Date(d(2026, 4, 2)), Planned: bp(true), EstimatedCost: i64p(0)})
	wantStatus(t, err, 422)

	get := func() models.TimelineEntry {
		t.Helper()
		got, err := e.q.GetEntry(e.ctx, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// An older client's edit (no plan fields) leaves the plan alone.
	if err := tl.UpdateEntry(e.ctx, trip, created.ID, owner, types.EntryInput{Title: "Poon Hill", EntryDate: types.Date(d(2026, 4, 2))}); err != nil {
		t.Fatal(err)
	}
	if g := get(); !g.Planned || g.EstimatedCost == nil || g.Title != "Poon Hill" {
		t.Fatalf("plan lost on an edit without plan fields: %+v", g)
	}

	// Marking it done.
	if err := tl.UpdateEntry(e.ctx, trip, created.ID, owner, types.EntryInput{Title: "Poon Hill", EntryDate: types.Date(d(2026, 4, 2)), Planned: bp(false), EstimatedCost: i64p(150000)}); err != nil {
		t.Fatal(err)
	}
	if g := get(); g.Planned || g.EstimatedCost == nil {
		t.Fatalf("after done: planned %v, estimate %v (kept for estimated vs spent)", g.Planned, g.EstimatedCost)
	}

	// Sending plan fields without an estimate clears it.
	if err := tl.UpdateEntry(e.ctx, trip, created.ID, owner, types.EntryInput{Title: "Poon Hill", EntryDate: types.Date(d(2026, 4, 2)), Planned: bp(true)}); err != nil {
		t.Fatal(err)
	}
	if g := get(); !g.Planned || g.EstimatedCost != nil {
		t.Fatalf("estimate not cleared: %+v", g)
	}

	// Only done activities count in the summary.
	if _, err := tl.CreateEntry(e.ctx, trip, owner, types.EntryInput{Title: "Arrived", EntryDate: types.Date(d(2026, 4, 1))}); err != nil {
		t.Fatal(err)
	}
	sum, err := NewSummaryService().Get(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	if sum.TimelineEntries != 1 {
		t.Fatalf("summary counts %d activities, want 1 (the planned one left out)", sum.TimelineEntries)
	}

	// Published: the plan that didn't happen isn't shown, and a copy doesn't take it.
	e.publish(trip, false)
	pub, err := NewPublicService().GetTrip(e.ctx, trip, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pub.Entries) != 1 || pub.Entries[0].Title != "Arrived" {
		t.Fatalf("public entries = %+v, want only the done one", pub.Entries)
	}
	caller := e.user("caller")
	cp, err := NewPublicService().Copy(e.ctx, trip, caller, types.CopyTripInput{Title: "Mine", StartDate: types.Date(d(2026, 5, 1))})
	if err != nil {
		t.Fatal(err)
	}
	e.trips = append(e.trips, cp.ID)
	copied, _ := e.q.ListEntries(e.ctx, cp.ID)
	if len(copied) != 1 || !copied[0].Planned || copied[0].EstimatedCost != nil {
		t.Fatalf("copy entries = %+v; want one planned activity without an estimate", copied)
	}
}

func TestPlannedJourneys(t *testing.T) {
	e := newPubEnv(t)
	ts, tl := NewTransportService(), NewTimelineService()
	owner := e.user("owner")
	trip := e.trip(owner, "Plan", tp(d(2026, 4, 1)), tp(d(2026, 4, 5)))
	km := 20.0

	planned, err := ts.Create(e.ctx, trip, owner, types.TransportInput{Type: "bus", Destination: sp("Pokhara"), DistanceKm: &km, CostAmount: i64p(150000), Planned: bp(true)})
	if err != nil {
		t.Fatal(err)
	}
	if !planned.Planned {
		t.Fatal("journey not saved as planned")
	}
	if !e.usageEvents(trip)[usagePlanAdded] {
		t.Fatal("a planned journey should count as adding a plan")
	}
	// A plan can't be split: there's no cost to share yet.
	_, err = ts.Create(e.ctx, trip, owner, types.TransportInput{Type: "bus", Planned: bp(true), Expense: &types.ExpenseInput{Amount: 100}})
	wantStatus(t, err, 422)

	get := func() models.Transportation {
		t.Helper()
		g, err := e.q.GetTransport(e.ctx, planned.ID)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	// An older client's edit (no planned field) leaves the plan alone.
	if err := ts.Update(e.ctx, trip, planned.ID, owner, types.TransportInput{Type: "bus", Destination: sp("Pokhara"), CostAmount: i64p(150000)}); err != nil {
		t.Fatal(err)
	}
	if !get().Planned {
		t.Fatal("plan lost on an edit without the planned field")
	}

	// Done journeys, one inside a planned activity.
	done, err := ts.Create(e.ctx, trip, owner, types.TransportInput{Type: "jeep", Destination: sp("Ghandruk"), DistanceKm: &km})
	if err != nil {
		t.Fatal(err)
	}
	act, err := tl.CreateEntry(e.ctx, trip, owner, types.EntryInput{Title: "Later", EntryDate: types.Date(d(2026, 4, 4)), Planned: bp(true)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Create(e.ctx, trip, owner, types.TransportInput{Type: "taxi", EntryID: &act.ID}); err != nil {
		t.Fatal(err)
	}

	// The summary counts only what was travelled.
	sum, err := NewSummaryService().Get(e.ctx, trip, owner)
	if err != nil {
		t.Fatal(err)
	}
	var journeys int64
	for _, b := range sum.Transportation {
		journeys += b.Count
	}
	if journeys != 2 { // jeep + the taxi (done, though its activity is planned)
		t.Fatalf("summary journeys = %d, want 2", journeys)
	}

	// Public page and copies: only the jeep (the bus is planned, the taxi's activity is hidden).
	e.publish(trip, false)
	pub, err := NewPublicService().GetTrip(e.ctx, trip, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pub.Transportation) != 1 || pub.Transportation[0].ID != done.ID {
		t.Fatalf("public journeys = %+v, want only the jeep", pub.Transportation)
	}
	cp, err := NewPublicService().Copy(e.ctx, trip, e.user("caller"), types.CopyTripInput{Title: "Mine", StartDate: types.Date(d(2026, 5, 1))})
	if err != nil {
		t.Fatal(err)
	}
	e.trips = append(e.trips, cp.ID)
	copied, _ := e.q.ListTransport(e.ctx, cp.ID)
	if len(copied) != 1 || !copied[0].Planned || copied[0].Type != "jeep" {
		t.Fatalf("copied journeys = %+v; want the jeep, as a plan", copied)
	}

	// Marked done.
	if err := ts.Update(e.ctx, trip, planned.ID, owner, types.TransportInput{Type: "bus", Planned: bp(false)}); err != nil {
		t.Fatal(err)
	}
	if get().Planned {
		t.Fatal("still planned after marking done")
	}
}

// A planned activity hasn't happened, so like a planned journey it can't carry a shared cost:
// not nested on create or edit, not linked from the expense side, and an activity that already
// has a cost can't go back to the plan.
func TestPlannedEntryNoExpense(t *testing.T) {
	e := newPubEnv(t)
	tl := NewTimelineService()
	exp := NewExpenseService()
	owner := e.user("owner")
	trip := e.trip(owner, "Plan", tp(d(2026, 4, 1)), tp(d(2026, 4, 5)))
	day := types.Date(d(2026, 4, 2))
	cost := func() *types.ExpenseInput {
		return &types.ExpenseInput{Title: "Tea", Amount: 5000, Date: day, PaidBy: types.PartyRef{UserID: uptr(owner)},
			SplitMethod: "equal", SharedAmong: []types.ShareInput{{UserID: uptr(owner)}}}
	}

	_, err := tl.CreateEntry(e.ctx, trip, owner, types.EntryInput{Title: "Sunrise", EntryDate: day, Planned: bp(true), Expense: cost()})
	wantStatus(t, err, 422)

	plan, err := tl.CreateEntry(e.ctx, trip, owner, types.EntryInput{Title: "Sunrise", EntryDate: day, Planned: bp(true)})
	if err != nil {
		t.Fatal(err)
	}
	// Nested on an edit that keeps it planned, explicitly or by omitting the plan fields.
	wantStatus(t, tl.UpdateEntry(e.ctx, trip, plan.ID, owner, types.EntryInput{Title: "Sunrise", EntryDate: day, Planned: bp(true), Expense: cost()}), 422)
	wantStatus(t, tl.UpdateEntry(e.ctx, trip, plan.ID, owner, types.EntryInput{Title: "Sunrise", EntryDate: day, Expense: cost()}), 422)
	// Linked from the expense side.
	in := *cost()
	in.EntryID = &plan.ID
	_, err = exp.Create(e.ctx, trip, owner, in)
	wantStatus(t, err, 422)
	if has, _ := e.q.EntryHasExpenses(e.ctx, &plan.ID); has {
		t.Fatal("a refused request left an expense on the planned activity")
	}

	// Marking it done in the same edit that records the cost is fine.
	if err := tl.UpdateEntry(e.ctx, trip, plan.ID, owner, types.EntryInput{Title: "Sunrise", EntryDate: day, Planned: bp(false), Expense: cost()}); err != nil {
		t.Fatal(err)
	}
	// Now it has a cost, it can't go back to the plan; other edits still work.
	wantStatus(t, tl.UpdateEntry(e.ctx, trip, plan.ID, owner, types.EntryInput{Title: "Sunrise", EntryDate: day, Planned: bp(true)}), 422)
	if err := tl.UpdateEntry(e.ctx, trip, plan.ID, owner, types.EntryInput{Title: "Sunrise!", EntryDate: day, Planned: bp(false)}); err != nil {
		t.Fatal(err)
	}
	// A done activity can be linked from the expense side.
	if _, err := exp.Create(e.ctx, trip, owner, in); err != nil {
		t.Fatal(err)
	}
}
