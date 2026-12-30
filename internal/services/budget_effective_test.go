package services

import (
	"context"
	"testing"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

func TestEffectivePeople(t *testing.T) {
	for _, c := range []struct {
		perPerson bool
		members   int
		want      int64
	}{
		{false, 6, 1}, {true, 6, 6}, {true, 0, 1},
	} {
		if got := effectivePeople(c.perPerson, c.members); got != c.want {
			t.Errorf("effectivePeople(%v, %d) = %d, want %d", c.perPerson, c.members, got, c.want)
		}
	}
}

func TestEffectiveBudget(t *testing.T) {
	amt := int64(1500000)
	cats := []models.TripCategoryBudget{{Category: "food", Amount: 300000}}

	total, byCat, people := effectiveBudget(models.Trip{BudgetAmount: &amt, BudgetPerPerson: true}, cats, 6)
	if total == nil || *total != 9000000 || byCat["food"] != 1800000 || people != 6 {
		t.Errorf("per person: total=%v food=%d people=%d", total, byCat["food"], people)
	}

	total, byCat, people = effectiveBudget(models.Trip{BudgetAmount: &amt}, cats, 6)
	if total == nil || *total != 1500000 || byCat["food"] != 300000 || people != 1 {
		t.Errorf("whole group: total=%v food=%d people=%d", total, byCat["food"], people)
	}

	if total, _, _ = effectiveBudget(models.Trip{BudgetPerPerson: true}, nil, 6); total != nil {
		t.Errorf("no total: got %d, want nil", *total)
	}
}

func TestSetBudgetPerPerson(t *testing.T) {
	e := newPubEnv(t)
	svc := NewTripService()
	owner, a, b := e.user("owner"), e.user("a"), e.user("b")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, a, "collaborator", "accepted")
	e.participant(trip, b, "viewer", "accepted")
	amt := int64(1000000)

	r, err := svc.SetBudget(e.ctx, trip, owner, types.BudgetInput{
		BudgetAmount: &amt, BudgetPerPerson: true,
		CategoryBudgets: []types.CategoryBudgetInput{{Category: "food", Amount: 200000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !r.BudgetPerPerson || r.BudgetPeople != 3 || r.EffectiveBudgetAmount == nil || *r.EffectiveBudgetAmount != 3000000 || *r.BudgetAmount != 1000000 {
		t.Fatalf("per person: per=%v people=%d eff=%v amt=%v", r.BudgetPerPerson, r.BudgetPeople, r.EffectiveBudgetAmount, *r.BudgetAmount)
	}
	if len(r.CategoryBudgets) != 1 || r.CategoryBudgets[0].Amount != 200000 || r.CategoryBudgets[0].EffectiveAmount != 600000 {
		t.Fatalf("category: %+v", r.CategoryBudgets)
	}

	// The list endpoint carries the same figures.
	list, err := svc.List(e.ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, tr := range list.Owned {
		if tr.ID == trip {
			found = true
			if tr.EffectiveBudgetAmount == nil || *tr.EffectiveBudgetAmount != 3000000 || tr.CategoryBudgets[0].EffectiveAmount != 600000 {
				t.Errorf("list: eff=%v cats=%+v", tr.EffectiveBudgetAmount, tr.CategoryBudgets)
			}
		}
	}
	if !found {
		t.Fatal("trip missing from list")
	}

	// An older client that doesn't send the flag sets a whole-group budget.
	r, err = svc.SetBudget(e.ctx, trip, owner, types.BudgetInput{BudgetAmount: &amt})
	if err != nil {
		t.Fatal(err)
	}
	if r.BudgetPerPerson || r.BudgetPeople != 1 || *r.EffectiveBudgetAmount != 1000000 {
		t.Fatalf("whole group: per=%v people=%d eff=%v", r.BudgetPerPerson, r.BudgetPeople, *r.EffectiveBudgetAmount)
	}
}

func TestBudgetAlertsPerPerson(t *testing.T) {
	e := newPubEnv(t)
	exp := NewExpenseService()
	owner, a, b := e.user("owner"), e.user("a"), e.user("b")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, a, "collaborator", "accepted")
	e.exec("UPDATE trips SET budget_amount = 100000, budget_per_person = true WHERE id = $1", trip) // × 2 = 200000

	spend := func(amount int64) {
		t.Helper()
		cat := "food"
		if _, err := exp.Create(e.ctx, trip, owner, types.ExpenseInput{
			Title: "x", Amount: amount, Category: &cat, Date: types.Date(d(2026, 3, 1)),
			PaidBy: types.PartyRef{UserID: uptr(owner)}, SplitMethod: "equal",
			SharedAmong: []types.ShareInput{{UserID: uptr(owner)}, {UserID: uptr(a)}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	spend(170000)
	if got := e.notifAmounts(a, "budget_near"); len(got) != 0 {
		t.Fatalf("170000 of 200000 alerted: %v", got)
	}
	spend(10000) // 180000 of 200000
	if got := e.notifAmounts(a, "budget_near"); len(got) != 1 || got[0] != 200000 {
		t.Fatalf("near alerts = %v, want one for 200000", got)
	}
	e.participant(trip, b, "collaborator", "accepted") // now 300000
	spend(10000)                                       // 190000 of 300000: nothing new
	if got := e.notifAmounts(a, "budget_near"); len(got) != 1 {
		t.Fatalf("after someone joined, near alerts = %v", got)
	}
	spend(90000) // 280000 of 300000
	if got := e.notifAmounts(a, "budget_near"); len(got) != 2 || got[0] != 300000 {
		t.Fatalf("near alerts = %v, want a new one for 300000", got)
	}
}

func TestPlannedCostPerPersonPerPerson(t *testing.T) {
	e := newPubEnv(t)
	owner := e.user("owner")
	id := e.trip(owner, "Mardi", nil, nil)
	amt := int64(1500000)
	if got := plannedCostPerPerson(e.ctx, e.q, models.Trip{ID: id, BudgetAmount: &amt, BudgetPerPerson: true}, 4); got == nil || *got != 1500000 {
		t.Errorf("per person: got %v, want 1500000", got)
	}
	group := int64(6000000)
	if got := plannedCostPerPerson(e.ctx, e.q, models.Trip{ID: id, BudgetAmount: &group}, 4); got == nil || *got != 1500000 {
		t.Errorf("whole group: got %v, want 1500000", got)
	}
}

func TestPublicPlannedPerPerson(t *testing.T) {
	e := newPubEnv(t)
	owner, a := e.user("owner"), e.user("a")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, a, "collaborator", "accepted")
	e.exec("UPDATE trips SET budget_amount = 100000, budget_per_person = true WHERE id = $1", trip)
	e.publish(trip, true)
	e.expense(trip, owner, 5000, "food", false)
	got, err := NewPublicService().GetTrip(e.ctx, trip, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Budget == nil || got.Budget.Planned == nil || *got.Budget.Planned != 200000 {
		t.Fatalf("public planned = %+v, want 200000", got.Budget)
	}
}

func TestTripMembersReportsReadErrors(t *testing.T) {
	e := newPubEnv(t)
	owner, a := e.user("owner"), e.user("a")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, a, "collaborator", "accepted")
	if n, err := tripMembers(e.ctx, e.q, trip); err != nil || n != 2 {
		t.Fatalf("tripMembers = %d, %v; want 2, nil", n, err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, err := tripMembers(ctx, e.q, trip); err == nil {
		t.Fatal("a failed headcount read must be reported, not counted as nobody")
	}
}
