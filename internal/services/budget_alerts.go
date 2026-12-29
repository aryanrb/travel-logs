package services

import (
	"context"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"travel-service/internal/models"
)

// Budget alerts tell everyone going, once, when spending reaches budgetNearPercent of a budget and
// again when it goes over: the whole trip's budget and each category's. Each alert is claimed in
// budget_alerts, keyed by the budget amount, so it fires once per budget and fires again if the
// budget changes. Spending that falls back under doesn't re-arm it: a deleted expense shouldn't
// mean a second "nearly over" for the same budget.
const budgetNearPercent = 90

// budgetExpenseCategory maps a category budget's name to the expense category it covers. Budgets use a
// fixed set (budgetCategories); the web app files expenses under its own names and maps these three
// between the two (BUDGET_CATEGORY_TO_API in web/src/lib/api.ts).
var budgetExpenseCategory = map[string]string{"transport": "transportation", "fees": "tickets", "other": "miscellaneous"}

// budgetDisplayName is how a category budget is named in an alert: the name people see in the app.
func budgetDisplayName(category string) string {
	if c, ok := budgetExpenseCategory[category]; ok {
		return c
	}
	return category
}

// budgetLevel says which alert spending has reached: "over", "near" or "" for neither.
func budgetLevel(spent, budget int64) string {
	switch {
	case budget <= 0:
		return ""
	case spent > budget:
		return "over"
	case spent*100 >= budget*budgetNearPercent:
		return "near"
	}
	return ""
}

// checkBudgets runs after an expense is saved, outside its transaction. Best-effort like notify:
// it logs failures and never fails the save. actor made the change and isn't notified about it.
func checkBudgets(ctx context.Context, q *models.Queries, tripID, actor uuid.UUID) {
	log := zap.L().Named("budget-alerts")
	trip, err := q.GetTrip(ctx, tripID)
	if err != nil {
		log.Warn("load trip", zap.Error(err))
		return
	}
	type check struct {
		scope  string // "" for the whole trip, else the category
		spent  int64
		budget int64
	}
	var checks []check
	if trip.BudgetAmount != nil {
		total, err := q.TotalExpenses(ctx, tripID)
		if err != nil {
			log.Warn("total", zap.Error(err))
			return
		}
		checks = append(checks, check{"", total, *trip.BudgetAmount})
	}
	cats, err := q.ListCategoryBudgets(ctx, tripID)
	if err != nil {
		log.Warn("category budgets", zap.Error(err))
		return
	}
	if len(cats) > 0 {
		rows, err := q.CategoryBreakdown(ctx, tripID)
		if err != nil {
			log.Warn("breakdown", zap.Error(err))
			return
		}
		spent := make(map[string]int64, len(rows))
		for _, r := range rows {
			spent[r.Category] = r.Total
		}
		for _, c := range cats {
			checks = append(checks, check{c.Category, spent[c.Category] + spent[budgetExpenseCategory[c.Category]], c.Amount})
		}
	}

	var goers []uuid.UUID
	for _, c := range checks {
		level := budgetLevel(c.spent, c.budget)
		if level == "" {
			continue
		}
		// Claim "near" too when jumping straight past the budget, so a later edit doesn't send it late.
		if level == "over" {
			if _, err := q.ClaimBudgetAlert(ctx, models.ClaimBudgetAlertParams{TripID: tripID, Scope: c.scope, Level: "near", Budget: c.budget}); err != nil {
				log.Warn("claim", zap.Error(err))
				return
			}
		}
		n, err := q.ClaimBudgetAlert(ctx, models.ClaimBudgetAlertParams{TripID: tripID, Scope: c.scope, Level: level, Budget: c.budget})
		if err != nil {
			log.Warn("claim", zap.Error(err))
			return
		}
		if n == 0 {
			continue // already sent for this budget
		}
		if goers == nil {
			if goers, err = q.TripGoers(ctx, tripID); err != nil {
				log.Warn("goers", zap.Error(err))
				return
			}
		}
		amount := c.budget
		var detail *string
		if c.scope != "" {
			name := budgetDisplayName(c.scope)
			detail = &name
		}
		for _, u := range goers {
			if u == actor {
				continue // they just saw it on the expense they saved
			}
			notify(ctx, q, notifyParams{UserID: u, Type: "budget_" + level, TripID: &tripID, Amount: &amount, Detail: detail})
		}
	}
}
