package services

import (
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

func TestBudgetLevel(t *testing.T) {
	for _, c := range []struct {
		spent, budget int64
		want          string
	}{
		{0, 0, ""}, {100, 0, ""}, {899, 1000, ""}, {900, 1000, "near"}, {1000, 1000, "near"}, {1001, 1000, "over"},
	} {
		if got := budgetLevel(c.spent, c.budget); got != c.want {
			t.Errorf("budgetLevel(%d, %d) = %q, want %q", c.spent, c.budget, got, c.want)
		}
	}
}

func TestPushMessageBudget(t *testing.T) {
	trip := uuid.New()
	amt := int64(5000000)
	n := models.GetNotificationForPushRow{ID: uuid.New(), Type: "budget_near", TripID: &trip, TripTitle: strp("Mardi"), TripCurrency: strp("NPR"), Amount: &amt}
	if got, _ := pushMessage(n); got.Body != "Mardi has used 90% of its budget (NPR\u00a050,000.00)." || got.URL != "/trips/"+trip.String()+"/summary" {
		t.Errorf("budget_near: %+v", got)
	}
	n.Type, n.Detail = "budget_over", strp("food")
	if got, _ := pushMessage(n); got.Body != "Mardi is over its food budget of NPR\u00a050,000.00." {
		t.Errorf("budget_over: %+v", got)
	}
}

func TestBudgetAlerts(t *testing.T) {
	e := newPubEnv(t)
	exp := NewExpenseService()
	owner, collab := e.user("owner"), e.user("collab")
	trip := e.trip(owner, "Mardi", nil, nil)
	e.participant(trip, collab, "collaborator", "accepted")
	e.exec("UPDATE trips SET budget_amount = 1000 WHERE id = $1", trip)
	e.exec("INSERT INTO trip_category_budgets (trip_id, category, amount) VALUES ($1, 'food', 300)", trip)

	spend := func(by uuid.UUID, amount int64, category string) {
		t.Helper()
		_, err := exp.Create(e.ctx, trip, by, types.ExpenseInput{
			Title: "x", Amount: amount, Category: &category, Date: types.Date(d(2026, 3, 1)),
			PaidBy: types.PartyRef{UserID: uptr(by)}, SplitMethod: "equal",
			SharedAmong: []types.ShareInput{{UserID: uptr(owner)}, {UserID: uptr(collab)}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	count := func(user uuid.UUID, typ string) int { return len(e.notifAmounts(user, typ)) }

	spend(owner, 800, "tickets")
	if count(collab, "budget_near")+count(collab, "budget_over") != 0 {
		t.Fatal("alerted below 90%")
	}
	spend(owner, 100, "tickets") // 900 of 1000: near the trip budget
	if got := e.notifAmounts(collab, "budget_near"); len(got) != 1 || got[0] != 1000 {
		t.Fatalf("collab near alerts = %v, want one for the 1000 budget", got)
	}
	if count(owner, "budget_near") != 0 {
		t.Fatal("the person who added the expense must not be alerted")
	}
	spend(owner, 10, "tickets") // still near: no repeat
	if count(collab, "budget_near") != 1 {
		t.Fatal("near alert repeated")
	}

	// Straight past the food budget (300) in one go: one "over", no late "near".
	spend(collab, 400, "food")
	if count(owner, "budget_over") != 2 { // the trip (1310 > 1000) and food (400 > 300)
		t.Fatalf("owner over alerts = %d, want 2", count(owner, "budget_over"))
	}
	rows, err := e.q.ListNotifications(e.ctx, models.ListNotificationsParams{UserID: owner, Lim: 100})
	if err != nil {
		t.Fatal(err)
	}
	var food bool
	for _, r := range rows {
		if r.Type == "budget_over" && r.Detail != nil && *r.Detail == "food" {
			food = true
		}
	}
	if !food {
		t.Fatal("food over alert should name the category")
	}
	if count(owner, "budget_near") != 0 {
		t.Fatal("jumping past the budget must not also send near")
	}

	// A "transport" budget covers expenses the app files as "transportation", and is named that way.
	e.exec("INSERT INTO trip_category_budgets (trip_id, category, amount) VALUES ($1, 'transport', 100)", trip)
	spend(owner, 150, "transportation")
	rows, err = e.q.ListNotifications(e.ctx, models.ListNotificationsParams{UserID: collab, Lim: 100})
	if err != nil {
		t.Fatal(err)
	}
	var transport bool
	for _, r := range rows {
		if r.Type == "budget_over" && r.Detail != nil && *r.Detail == "transportation" {
			transport = true
		}
	}
	if !transport {
		t.Fatal("transport budget should alert on transportation expenses, named as the app names them")
	}
	e.exec("DELETE FROM trip_category_budgets WHERE trip_id = $1 AND category = 'transport'", trip)

	// A new budget re-arms its alerts.
	e.exec("UPDATE trips SET budget_amount = 1600 WHERE id = $1", trip)
	spend(owner, 1, "tickets") // 1461 of 1600: near again, for the new budget
	if got := e.notifAmounts(collab, "budget_near"); len(got) != 2 || got[0] != 1600 {
		t.Fatalf("after raising the budget, collab near alerts = %v", got)
	}
}
