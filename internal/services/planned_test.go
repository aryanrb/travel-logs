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
