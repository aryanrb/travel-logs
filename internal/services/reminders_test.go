package services

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

func TestFormatMinor(t *testing.T) {
	cases := map[string]string{
		formatMinor(240000, "NPR"):      "NPR\u00a02,400.00",
		formatMinor(5, "USD"):           "USD\u00a00.05",
		formatMinor(123456789, "EUR"):   "EUR\u00a01,234,567.89",
		formatMinor(1500, "JPY"):        "JPY\u00a01,500",
		formatMinor(12345678950, "NPR"): "NPR\u00a012,34,56,789.50",
		formatMinor(10000000, "INR"):    "INR\u00a01,00,000.00",
		formatMinor(99900, "NPR"):       "NPR\u00a0999.00",
		formatMinor(100000000, "USD"):   "USD\u00a01,000,000.00",
		formatMinor(-1050, "USD"):       "USD\u00a0-10.50",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// Same plan as the web's settleUp: a pending repayment counts as made; the collector and externals are never asked.
func TestDebtsFrom(t *testing.T) {
	a, b, c, coll := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	ext := uuid.New()
	agg := map[partyKey]*balanceAgg{
		{true, a}:    {paid: 3000, share: 1000}, // owed 2000
		{true, b}:    {share: 1000},             // owes 1000, but 400 is pending → 600
		{true, c}:    {share: 1000, settledPaid: 1000},
		{true, coll}: {share: 500}, // collector: never asked
		{false, ext}: {share: 500}, // external payer: no account
	}
	pending := "pending"
	setts := []models.Settlement{
		{Status: pending, Kind: "repayment", FromUserID: &b, ToUserID: &a, Amount: 400},
		{Status: pending, Kind: "contribution", FromUserID: &c, ToUserID: &coll, Amount: 999}, // contributions don't count
	}
	got := debtsFrom(agg, setts, &coll)
	if len(got) != 1 || got[b] != 600 {
		t.Fatalf("debts = %v, want only b: 600", got)
	}
	if got := debtsFrom(agg, nil, nil); got[coll] != 500 || got[b] != 1000 {
		t.Fatalf("without a pool the collector is an ordinary member: %v", got)
	}
}

func TestPushMessageReminders(t *testing.T) {
	trip := uuid.New()
	amt := int64(240000)
	tomorrow := localDay(time.Now()).AddDate(0, 0, 1)
	n := models.GetNotificationForPushRow{ID: uuid.New(), TripID: &trip, TripTitle: strp("Annapurna"), TripCurrency: strp("NPR"), Amount: &amt}

	n.Type = "settle_reminder"
	if got, _ := pushMessage(n); got.Body != "You still owe NPR\u00a02,400.00 for Annapurna." || got.URL != "/trips/"+trip.String()+"/balances" {
		t.Errorf("settle_reminder: %+v", got)
	}
	n.Type = "pool_due"
	if got, _ := pushMessage(n); got.Body != "Your NPR\u00a02,400.00 pool share for Annapurna is due tomorrow." {
		t.Errorf("pool_due: %+v", got)
	}
	n.Type, n.TripStartDate = "trip_starting", &tomorrow
	if got, _ := pushMessage(n); got.Body != "Annapurna starts tomorrow." || got.URL != "/trips/"+trip.String() {
		t.Errorf("trip_starting: %+v", got)
	}
}

// noonToday is today at 12:00 in the reminder zone: inside sending hours.
func noonToday() time.Time {
	y, m, d := time.Now().In(reminderTZ()).Date()
	return time.Date(y, m, d, 12, 0, 0, 0, reminderTZ())
}

func (e *pubEnv) notifAmounts(user uuid.UUID, typ string) []int64 {
	e.t.Helper()
	rows, err := e.q.ListNotifications(e.ctx, models.ListNotificationsParams{UserID: user, Lim: 100})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []int64
	for _, r := range rows {
		if r.Type == typ {
			var a int64
			if r.Amount != nil {
				a = *r.Amount
			}
			out = append(out, a)
		}
	}
	return out
}

func (e *pubEnv) exec(sql string, args ...any) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, sql, args...); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

func TestRemindersQuietHours(t *testing.T) {
	e := newPubEnv(t)
	owner := e.user("owner")
	today := localDay(time.Now())
	trip := e.trip(owner, "Night", ptrTime(today.AddDate(0, 0, 1)), nil)
	_ = trip
	y, m, d := time.Now().In(reminderTZ()).Date()
	c, err := NewRemindersService().Run(e.ctx, time.Date(y, m, d, 3, 0, 0, 0, reminderTZ()))
	if err != nil || !c.Quiet {
		t.Fatalf("3am run = %+v, %v; want quiet", c, err)
	}
	if hasType(e.notifTypes(owner), "trip_starting") {
		t.Fatal("nothing may be sent in quiet hours")
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestTripStartingReminder(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRemindersService()
	owner, going, pending := e.user("owner"), e.user("going"), e.user("pending")
	today := localDay(time.Now())
	trip := e.trip(owner, "Langtang", ptrTime(today.AddDate(0, 0, 1)), nil)
	e.participant(trip, going, "viewer", "accepted")
	e.participant(trip, pending, "collaborator", "pending")

	if _, err := svc.Run(e.ctx, noonToday()); err != nil {
		t.Fatal(err)
	}
	if !hasType(e.notifTypes(owner), "trip_starting") || !hasType(e.notifTypes(going), "trip_starting") {
		t.Fatal("the owner and accepted members must be told the trip starts tomorrow")
	}
	if hasType(e.notifTypes(pending), "trip_starting") {
		t.Fatal("someone who hasn't accepted isn't going")
	}

	// Once per start date.
	if _, err := svc.Run(e.ctx, noonToday()); err != nil {
		t.Fatal(err)
	}
	if n := len(e.notifAmounts(going, "trip_starting")); n != 1 {
		t.Fatalf("second run sent again: %d reminders", n)
	}

	// Moved to today: a fresh reminder for the new date.
	e.exec("UPDATE trips SET start_date = $1 WHERE id = $2", today, trip)
	if _, err := svc.Run(e.ctx, noonToday()); err != nil {
		t.Fatal(err)
	}
	if n := len(e.notifAmounts(going, "trip_starting")); n != 2 {
		t.Fatalf("after moving the date: %d reminders, want 2", n)
	}

	// An owner who's only organising isn't told.
	org := e.user("organiser")
	t2 := e.trip(org, "Organised", ptrTime(today.AddDate(0, 0, 1)), nil)
	e.exec("UPDATE trips SET owner_going = false WHERE id = $1", t2)
	if _, err := svc.Run(e.ctx, noonToday()); err != nil {
		t.Fatal(err)
	}
	if hasType(e.notifTypes(org), "trip_starting") {
		t.Fatal("an organiser who isn't going must not get a start reminder")
	}
}

func TestSettleReminders(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRemindersService()
	exp := NewExpenseService()
	setts := NewSettlementService()
	owner, collab := e.user("owner"), e.user("collab")
	today := localDay(time.Now())
	yesterday := today.AddDate(0, 0, -1)
	trip := e.trip(owner, "Mardi", ptrTime(today.AddDate(0, 0, -5)), &yesterday)
	e.participant(trip, collab, "collaborator", "accepted")

	if _, err := exp.Create(e.ctx, trip, owner, types.ExpenseInput{
		Title: "Lodge", Amount: 1000, Date: types.Date(yesterday),
		PaidBy: types.PartyRef{UserID: uptr(owner)}, SplitMethod: "equal",
		SharedAmong: []types.ShareInput{{UserID: uptr(owner)}, {UserID: uptr(collab)}},
	}); err != nil {
		t.Fatal(err)
	}

	run := func() {
		t.Helper()
		if _, err := svc.Run(e.ctx, noonToday()); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if got := e.notifAmounts(collab, "settle_reminder"); len(got) != 1 || got[0] != 500 {
		t.Fatalf("collab reminders = %v, want one for 500", got)
	}
	if hasType(e.notifTypes(owner), "settle_reminder") {
		t.Fatal("the person who is owed must not be reminded")
	}

	run() // too soon for another
	if n := len(e.notifAmounts(collab, "settle_reminder")); n != 1 {
		t.Fatalf("reminded again within %d days: %d", settleEveryDays, n)
	}

	age := func() {
		e.exec("UPDATE settle_reminders SET last_sent_at = now() - interval '5 days' WHERE trip_id = $1", trip)
	}
	age()
	run()
	if n := len(e.notifAmounts(collab, "settle_reminder")); n != 2 {
		t.Fatalf("after %d days: %d reminders, want 2", settleEveryDays, n)
	}

	// Says they paid (pending): no more reminders.
	pending := "pending"
	if _, err := setts.Create(e.ctx, trip, collab, types.SettlementInput{
		From: types.PartyRef{UserID: uptr(collab)}, To: types.PartyRef{UserID: uptr(owner)},
		Amount: 500, SettledDate: types.Date(today), Status: &pending,
	}); err != nil {
		t.Fatal(err)
	}
	age()
	run()
	if n := len(e.notifAmounts(collab, "settle_reminder")); n != 2 {
		t.Fatalf("reminded after saying they paid: %d", n)
	}

	// At most settleMaxSent, and never for trips that ended long ago.
	other, debtor := e.user("other"), e.user("debtor")
	old := today.AddDate(0, 0, -(settleWindowDays + 5))
	oldTrip := e.trip(other, "Long ago", &old, &old)
	e.participant(oldTrip, debtor, "collaborator", "accepted")
	if _, err := exp.Create(e.ctx, oldTrip, other, types.ExpenseInput{
		Title: "Jeep", Amount: 2000, Date: types.Date(old),
		PaidBy: types.PartyRef{UserID: uptr(other)}, SplitMethod: "equal",
		SharedAmong: []types.ShareInput{{UserID: uptr(other)}, {UserID: uptr(debtor)}},
	}); err != nil {
		t.Fatal(err)
	}
	run()
	if hasType(e.notifTypes(debtor), "settle_reminder") {
		t.Fatal("a trip that ended long ago must not start sending reminders")
	}
	e.exec("UPDATE trips SET end_date = $1 WHERE id = $2", yesterday, oldTrip)
	for i := 0; i < settleMaxSent+2; i++ {
		e.exec("UPDATE settle_reminders SET last_sent_at = now() - interval '5 days' WHERE trip_id = $1", oldTrip)
		run()
	}
	if n := len(e.notifAmounts(debtor, "settle_reminder")); n != settleMaxSent {
		t.Fatalf("sent %d settle reminders, want at most %d", n, settleMaxSent)
	}
}

func TestPoolDueReminder(t *testing.T) {
	e := newPubEnv(t)
	svc := NewRemindersService()
	owner, paid, owes := e.user("owner"), e.user("paid"), e.user("owes")
	today := localDay(time.Now())
	trip := e.trip(owner, "Pool", ptrTime(today.AddDate(0, 0, 10)), nil)
	e.participant(trip, paid, "collaborator", "accepted")
	e.participant(trip, owes, "collaborator", "accepted")
	due := types.Date(today.AddDate(0, 0, 1))
	if _, err := NewPoolService().Set(e.ctx, trip, owner, types.PoolInput{CollectorID: owner, PerPerson: 5000, DueDate: &due}); err != nil {
		t.Fatal(err)
	}
	contribution := "contribution"
	if _, err := NewSettlementService().Create(e.ctx, trip, owner, types.SettlementInput{
		From: types.PartyRef{UserID: uptr(paid)}, To: types.PartyRef{UserID: uptr(owner)},
		Amount: 5000, SettledDate: types.Date(today), Kind: &contribution,
	}); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if _, err := svc.Run(e.ctx, noonToday()); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.notifAmounts(owes, "pool_due"); len(got) != 1 || got[0] != 5000 {
		t.Fatalf("owing payer got %v, want one pool_due for 5000", got)
	}
	if hasType(e.notifTypes(paid), "pool_due") || hasType(e.notifTypes(owner), "pool_due") {
		t.Fatal("someone who paid, or the collector, must not be reminded")
	}
}
