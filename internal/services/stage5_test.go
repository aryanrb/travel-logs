package services

import (
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/types"
)

func contribInput(from, to uuid.UUID, amount int64, status, kind string) types.SettlementInput {
	return types.SettlementInput{
		From: types.PartyRef{UserID: uptr(from)}, To: types.PartyRef{UserID: uptr(to)},
		Amount: amount, SettledDate: types.Date(d(2026, 3, 2)), Status: &status, Kind: &kind,
	}
}

// Pool create/read/delete, owner-only, collector must be a member.
func TestPoolLifecycle(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	owner := e.user("owner")
	collector := e.user("collector")
	stranger := e.user("stranger")
	trip := e.trip(owner, "Pool", nil, nil)
	e.participant(trip, collector, "collaborator", "accepted")

	due := types.Date(d(2026, 3, 1))
	res, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 500000, DueDate: &due})
	if err != nil {
		t.Fatalf("set pool: %v", err)
	}
	if !res.Enabled || res.CollectorID != collector || res.PerPerson != 500000 || res.Collected != 0 || res.Spent != 0 {
		t.Fatalf("pool response wrong: %+v", res)
	}

	// Non-owner → 403.
	_, err = ps.Set(e.ctx, trip, collector, types.PoolInput{CollectorID: collector, PerPerson: 1000})
	wantStatus(t, err, 403)
	// Collector not a member → 422.
	_, err = ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: stranger, PerPerson: 1000})
	wantStatus(t, err, 422)
	// per_person <= 0 → 422.
	_, err = ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 0})
	wantStatus(t, err, 422)

	if err := ps.Delete(e.ctx, trip, owner); err != nil {
		t.Fatalf("delete pool: %v", err)
	}
	_, err = ps.Get(e.ctx, trip, owner)
	wantStatus(t, err, 404)
}

// A pending contribution notifies the collector and doesn't count until confirmed;
// confirm is limited to the receiver or the owner.
func TestPoolContributionConfirm(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	ss := NewSettlementService()
	owner := e.user("owner")
	collector := e.user("collector")
	member := e.user("member")
	trip := e.trip(owner, "Contrib", nil, nil)
	e.participant(trip, collector, "collaborator", "accepted")
	e.participant(trip, member, "collaborator", "accepted")
	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 500000}); err != nil {
		t.Fatalf("set pool: %v", err)
	}

	st, err := ss.Create(e.ctx, trip, member, contribInput(member, collector, 300000, "pending", "contribution"))
	if err != nil {
		t.Fatalf("contribute: %v", err)
	}
	if st.Kind != "contribution" || st.Status != "pending" {
		t.Fatalf("settlement kind/status wrong: %+v", st)
	}
	if pool, _ := ps.Get(e.ctx, trip, owner); pool.Collected != 0 {
		t.Fatalf("pending contribution must not count: collected=%d", pool.Collected)
	}
	if !hasType(e.notifTypes(collector), "pool_contribution") {
		t.Fatalf("collector should get a pool_contribution notification")
	}

	// A non-receiver, non-owner member can't confirm.
	wantStatus(t, ss.Confirm(e.ctx, trip, st.ID, member), 403)
	// The collector (receiver) can.
	if err := ss.Confirm(e.ctx, trip, st.ID, collector); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if pool, _ := ps.Get(e.ctx, trip, owner); pool.Collected != 300000 {
		t.Fatalf("confirmed contribution should count: collected=%d", pool.Collected)
	}
}

// Contributions must target the collector and need a pool.
func TestContributionValidation(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	ss := NewSettlementService()
	owner := e.user("owner")
	collector := e.user("collector")
	member := e.user("member")
	trip := e.trip(owner, "CV", nil, nil)
	e.participant(trip, collector, "collaborator", "accepted")
	e.participant(trip, member, "collaborator", "accepted")

	// No pool yet → contribution 422.
	_, err := ss.Create(e.ctx, trip, member, contribInput(member, collector, 1000, "completed", "contribution"))
	wantStatus(t, err, 422)

	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 500000}); err != nil {
		t.Fatalf("set pool: %v", err)
	}
	// Contribution to a non-collector → 422.
	_, err = ss.Create(e.ctx, trip, member, contribInput(member, owner, 1000, "completed", "contribution"))
	wantStatus(t, err, 422)
}

// from_pool expenses must be paid by the collector and need a pool; `spent` tracks them.
func TestPoolExpenseFromPool(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	es := NewExpenseService()
	owner := e.user("owner")
	collector := e.user("collector")
	member := e.user("member")
	trip := e.trip(owner, "Spend", nil, nil)
	e.participant(trip, collector, "collaborator", "accepted")
	e.participant(trip, member, "collaborator", "accepted")
	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 500000}); err != nil {
		t.Fatalf("set pool: %v", err)
	}

	poolExp := func(payer uuid.UUID) types.ExpenseInput {
		return types.ExpenseInput{
			Title: "Hotel", Amount: 80000, Date: types.Date(d(2026, 3, 2)),
			PaidBy: types.PartyRef{UserID: uptr(payer)}, SplitMethod: "equal",
			SharedAmong: []types.ShareInput{{UserID: uptr(collector)}, {UserID: uptr(member)}},
			FromPool:    true,
		}
	}

	res, err := es.Create(e.ctx, trip, collector, poolExp(collector))
	if err != nil {
		t.Fatalf("pool expense: %v", err)
	}
	if !res.Expense.FromPool {
		t.Fatalf("from_pool should be true on the created expense")
	}
	if pool, _ := ps.Get(e.ctx, trip, owner); pool.Spent != 80000 {
		t.Fatalf("spent should be 80000, got %d", pool.Spent)
	}

	// from_pool paid by a non-collector → 422.
	_, err = es.Create(e.ctx, trip, collector, poolExp(member))
	wantStatus(t, err, 422)

	// from_pool with no pool → 422.
	noPool := e.trip(owner, "NoPool", nil, nil)
	_, err = es.Create(e.ctx, noPool, owner, types.ExpenseInput{
		Title: "x", Amount: 1000, Date: types.Date(d(2026, 3, 2)),
		PaidBy: types.PartyRef{UserID: uptr(owner)}, SplitMethod: "equal",
		SharedAmong: []types.ShareInput{{UserID: uptr(owner)}}, FromPool: true,
	})
	wantStatus(t, err, 422)
}

// Only the collector sets the payment QR; it must be an https link, empty clears
// it, and a new collector starts without one.
func TestPoolPaymentQR(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	owner := e.user("owner")
	collector := e.user("collector")
	other := e.user("other")
	trip := e.trip(owner, "Pool QR", nil, nil)
	e.participant(trip, collector, "collaborator", "accepted")
	e.participant(trip, other, "collaborator", "accepted")

	qr := func(s string) types.PoolQRInput { return types.PoolQRInput{PaymentQR: &s} }

	// No pool yet → 404.
	_, err := ps.SetPaymentQR(e.ctx, trip, collector, qr("https://ik.example/qr.png"))
	wantStatus(t, err, 404)

	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 1000}); err != nil {
		t.Fatalf("set pool: %v", err)
	}
	// The owner isn't the collector → 403; nor is another member.
	_, err = ps.SetPaymentQR(e.ctx, trip, owner, qr("https://ik.example/qr.png"))
	wantStatus(t, err, 403)
	_, err = ps.SetPaymentQR(e.ctx, trip, other, qr("https://ik.example/qr.png"))
	wantStatus(t, err, 403)
	// Not https → 422.
	_, err = ps.SetPaymentQR(e.ctx, trip, collector, qr("http://ik.example/qr.png"))
	wantStatus(t, err, 422)

	res, err := ps.SetPaymentQR(e.ctx, trip, collector, qr(" https://ik.example/qr.png "))
	if err != nil || res.PaymentQR == nil || *res.PaymentQR != "https://ik.example/qr.png" {
		t.Fatalf("set qr: %+v %v", res, err)
	}
	// Members can see it.
	if got, _ := ps.Get(e.ctx, trip, other); got.PaymentQR == nil {
		t.Fatalf("member should see the QR")
	}
	// Editing the pool with the same collector keeps it.
	if res, _ = ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 2000}); res.PaymentQR == nil {
		t.Fatalf("same collector should keep the QR")
	}
	// A new collector clears it.
	if res, _ = ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: other, PerPerson: 2000}); res.PaymentQR != nil {
		t.Fatalf("new collector should start without a QR: %v", *res.PaymentQR)
	}
	// Empty clears.
	if _, err := ps.SetPaymentQR(e.ctx, trip, other, qr("https://ik.example/b.png")); err != nil {
		t.Fatal(err)
	}
	if res, _ = ps.SetPaymentQR(e.ctx, trip, other, qr("")); res.PaymentQR != nil {
		t.Fatalf("empty should clear the QR")
	}
}

// Pool payments are the collector's to manage: the owner can't record one for
// someone, mark one paid, confirm it or delete it; members can only say they paid.
func TestPoolPaymentsCollectorOnly(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	ss := NewSettlementService()
	owner := e.user("owner")
	collector := e.user("collector")
	member := e.user("member")
	other := e.user("other")
	trip := e.trip(owner, "Collector only", nil, nil)
	e.participant(trip, collector, "collaborator", "accepted")
	e.participant(trip, member, "collaborator", "accepted")
	e.participant(trip, other, "collaborator", "accepted")
	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 500000}); err != nil {
		t.Fatalf("set pool: %v", err)
	}

	// Owner recording for a member → 403; a member for someone else → 403.
	_, err := ss.Create(e.ctx, trip, owner, contribInput(member, collector, 1000, "completed", "contribution"))
	wantStatus(t, err, 403)
	_, err = ss.Create(e.ctx, trip, other, contribInput(member, collector, 1000, "pending", "contribution"))
	wantStatus(t, err, 403)

	// The owner paying in their own share stays pending: only the collector counts it.
	own, err := ss.Create(e.ctx, trip, owner, contribInput(owner, collector, 1000, "completed", "contribution"))
	if err != nil || own.Status != "pending" {
		t.Fatalf("owner's own contribution should be pending: %+v %v", own, err)
	}
	// The owner can't confirm or delete it; the collector can.
	wantStatus(t, ss.Confirm(e.ctx, trip, own.ID, owner), 403)
	wantStatus(t, ss.Delete(e.ctx, trip, own.ID, owner), 403)
	if err := ss.Confirm(e.ctx, trip, own.ID, collector); err != nil {
		t.Fatalf("collector confirm: %v", err)
	}

	// The collector records a member's cash payment, counted straight away.
	cash, err := ss.Create(e.ctx, trip, collector, contribInput(member, collector, 2000, "completed", "contribution"))
	if err != nil || cash.Status != "completed" {
		t.Fatalf("collector record: %+v %v", cash, err)
	}
	// A member's own "I've paid" can only be deleted by the collector.
	mine, err := ss.Create(e.ctx, trip, member, contribInput(member, collector, 3000, "pending", "contribution"))
	if err != nil {
		t.Fatal(err)
	}
	wantStatus(t, ss.Delete(e.ctx, trip, mine.ID, member), 403)
	if err := ss.Delete(e.ctx, trip, mine.ID, collector); err != nil {
		t.Fatalf("collector delete: %v", err)
	}
}

// A new pool notifies everyone who pays in; reminders reach only those who still
// owe (ignoring the collector and anyone whose payment is waiting on them), come
// only from the collector, and at most once a day.
func TestPoolStartedAndReminders(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	ss := NewSettlementService()
	owner := e.user("owner")
	collector := e.user("collector")
	paid := e.user("paid")
	waiting := e.user("waiting")
	owes := e.user("owes")
	viewer := e.user("viewer")
	trip := e.trip(owner, "Reminders", nil, nil)
	for _, u := range []uuid.UUID{collector, paid, waiting, owes} {
		e.participant(trip, u, "collaborator", "accepted")
	}
	e.participant(trip, viewer, "viewer", "accepted")

	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 1000}); err != nil {
		t.Fatalf("set pool: %v", err)
	}
	for _, u := range []uuid.UUID{collector, paid, waiting, owes} {
		if !hasType(e.notifTypes(u), "pool_started") != (u == collector) {
			t.Fatalf("pool_started for %v wrong", u)
		}
	}
	if hasType(e.notifTypes(viewer), "pool_started") {
		t.Fatalf("viewers don't pay in")
	}
	// Editing the pool doesn't announce it again.
	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 1000}); err != nil {
		t.Fatal(err)
	}

	if _, err := ss.Create(e.ctx, trip, collector, contribInput(paid, collector, 1000, "completed", "contribution")); err != nil {
		t.Fatal(err)
	}
	if _, err := ss.Create(e.ctx, trip, waiting, contribInput(waiting, collector, 1000, "pending", "contribution")); err != nil {
		t.Fatal(err)
	}

	_, err := ps.Remind(e.ctx, trip, owner)
	wantStatus(t, err, 403)
	res, err := ps.Remind(e.ctx, trip, collector)
	// The owner is going by default, so owes too: owner + owes.
	if err != nil || res.Reminded != 2 {
		t.Fatalf("remind: %+v %v", res, err)
	}
	if !hasType(e.notifTypes(owes), "pool_reminder") || hasType(e.notifTypes(paid), "pool_reminder") || hasType(e.notifTypes(waiting), "pool_reminder") {
		t.Fatalf("reminders went to the wrong people")
	}
	_, err = ps.Remind(e.ctx, trip, collector)
	wantStatus(t, err, 429)
}
