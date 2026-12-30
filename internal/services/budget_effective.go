package services

import (
	"context"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

// effectivePeople is who a trip's budget is multiplied by: 1 for a whole-group budget, else the
// trip's members (at least 1, so a trip with only an organiser still has a budget).
func effectivePeople(perPerson bool, members int) int64 {
	if !perPerson || members < 1 {
		return 1
	}
	return int64(members)
}

// effectiveBudget is the group figure of a trip's budget: the entered amounts × effectivePeople.
// total is nil when the trip has no overall budget.
func effectiveBudget(trip models.Trip, cats []models.TripCategoryBudget, members int) (total *int64, byCat map[string]int64, people int64) {
	people = effectivePeople(trip.BudgetPerPerson, members)
	if trip.BudgetAmount != nil {
		v := *trip.BudgetAmount * people
		total = &v
	}
	byCat = make(map[string]int64, len(cats))
	for _, c := range cats {
		byCat[c.Category] = c.Amount * people
	}
	return total, byCat, people
}

// withEffectiveBudget fills a trip response's group budget figures from its headcount.
func withEffectiveBudget(r types.TripResponse) *types.TripResponse {
	members := 0
	if r.Headcount != nil {
		members = r.Headcount.Members
	}
	cats := make([]models.TripCategoryBudget, len(r.CategoryBudgets))
	for i, c := range r.CategoryBudgets {
		cats[i] = models.TripCategoryBudget{Category: c.Category, Amount: c.Amount}
	}
	total, byCat, people := effectiveBudget(r.Trip, cats, members)
	r.BudgetPeople, r.EffectiveBudgetAmount = int(people), total
	for i := range r.CategoryBudgets {
		r.CategoryBudgets[i].EffectiveAmount = byCat[r.CategoryBudgets[i].Category]
	}
	return &r
}

// tripMembers is the trip's headcount members (see HeadcountsForTrips). A failed read is an error, never
// "nobody": that would shrink a per-person budget to one person.
func tripMembers(ctx context.Context, q *models.Queries, tripID uuid.UUID) (int, error) {
	rows, err := q.HeadcountsForTrips(ctx, []uuid.UUID{tripID})
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	return int(rows[0].Members), nil
}
