package services

import (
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
