package services

import (
	"fmt"
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/models"
	"travel-service/internal/types"
)

// Money counts only once the receiver says it arrived: the organiser's own payments,
// and ones they record between two others, wait for the receiver too.
func TestOnlyReceiverCompletes(t *testing.T) {
	e := newPubEnv(t)
	ss := NewSettlementService()
	owner := e.user("owner")
	a := e.user("a")
	b := e.user("b")
	trip := e.trip(owner, "Receiver confirms", nil, nil)
	e.participant(trip, a, "collaborator", "accepted")
	e.participant(trip, b, "collaborator", "accepted")
	create := func(by uuid.UUID, in types.SettlementInput) string {
		t.Helper()
		st, err := ss.Create(e.ctx, trip, by, in)
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		return st.Status
	}

	ownerToA, err := ss.Create(e.ctx, trip, owner, contribInput(owner, a, 1000, "completed", "repayment"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if ownerToA.Status != "pending" {
		t.Fatalf("organiser paying a member: status %q, want pending", ownerToA.Status)
	}
	if !hasType(e.notifTypes(a), "settlement_pending") {
		t.Fatalf("member should be asked to confirm the organiser's payment")
	}

	if got := create(owner, contribInput(a, b, 500, "completed", "repayment")); got != "pending" {
		t.Fatalf("organiser recording a→b: status %q, want pending", got)
	}
	if !hasType(e.notifTypes(b), "settlement_pending") {
		t.Fatalf("receiver b should be asked to confirm")
	}
	if got := create(a, contribInput(b, a, 300, "completed", "repayment")); got != "completed" {
		t.Fatalf("receiver recording their own receipt: status %q, want completed", got)
	}
	guide := "Guide Ram"
	toGuest := types.SettlementInput{
		From: types.PartyRef{UserID: uptr(a)}, To: types.PartyRef{ExternalName: &guide},
		Amount: 200, SettledDate: types.Date(d(2026, 3, 2)),
	}
	if got := create(owner, toGuest); got != "completed" {
		t.Fatalf("organiser answering for a guest: status %q, want completed", got)
	}

	wantStatus(t, ss.Confirm(e.ctx, trip, ownerToA.ID, owner), 403)
	if err := ss.Confirm(e.ctx, trip, ownerToA.ID, a); err != nil {
		t.Fatalf("receiver confirm: %v", err)
	}
}

// "Not received" keeps the payment, marked disputed and not counted, until the receiver
// confirms it or the payer asks again.
func TestDisputeAndReask(t *testing.T) {
	e := newPubEnv(t)
	ss := NewSettlementService()
	owner := e.user("owner")
	a := e.user("a")
	b := e.user("b")
	trip := e.trip(owner, "Not received", nil, nil)
	e.participant(trip, a, "collaborator", "accepted")
	e.participant(trip, b, "collaborator", "accepted")
	st, err := ss.Create(e.ctx, trip, a, contribInput(a, b, 1000, "completed", "repayment"))
	if err != nil || st.Status != "pending" {
		t.Fatalf("create: %v %+v", err, st)
	}
	status := func() string {
		t.Helper()
		row, err := ss.q.GetSettlement(e.ctx, st.ID)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		return row.Status
	}
	before, err := computeTripBalances(e.ctx, ss.q, trip)
	if err != nil {
		t.Fatal(err)
	}

	wantStatus(t, ss.Dispute(e.ctx, trip, st.ID, owner), 403) // b can answer; the owner can't for them
	wantStatus(t, ss.Dispute(e.ctx, trip, st.ID, a), 403)     // nor the payer
	if err := ss.Dispute(e.ctx, trip, st.ID, b); err != nil {
		t.Fatalf("dispute: %v", err)
	}
	if got := status(); got != "disputed" {
		t.Fatalf("status %q, want disputed", got)
	}
	if !hasType(e.notifTypes(a), "settlement_disputed") {
		t.Fatalf("payer should hear it wasn't received")
	}
	after, _ := computeTripBalances(e.ctx, ss.q, trip)
	if fmt.Sprint(before) != fmt.Sprint(after) {
		t.Fatalf("a disputed payment must not move balances:\n%v\n%v", before, after)
	}

	wantStatus(t, ss.Dispute(e.ctx, trip, st.ID, b), 409)
	wantStatus(t, ss.Reask(e.ctx, trip, st.ID, b), 403)
	pendingBefore := countType(e.notifTypes(b), "settlement_pending")
	if err := ss.Reask(e.ctx, trip, st.ID, a); err != nil {
		t.Fatalf("reask: %v", err)
	}
	if got := status(); got != "pending" {
		t.Fatalf("status %q, want pending", got)
	}
	if countType(e.notifTypes(b), "settlement_pending") != pendingBefore+1 {
		t.Fatalf("receiver should be asked again")
	}
	wantStatus(t, ss.Reask(e.ctx, trip, st.ID, a), 409)

	// Disputed, then it turns up after all: the receiver can still confirm.
	if err := ss.Dispute(e.ctx, trip, st.ID, b); err != nil {
		t.Fatalf("dispute again: %v", err)
	}
	if err := ss.Confirm(e.ctx, trip, st.ID, b); err != nil {
		t.Fatalf("confirm disputed: %v", err)
	}
	if got := status(); got != "completed" {
		t.Fatalf("status %q, want completed", got)
	}
	if !hasType(e.notifTypes(a), "settlement_confirmed") {
		t.Fatalf("payer should hear it was confirmed")
	}
}

// A disputed pool payment doesn't count towards what's been collected.
func TestDisputedContributionNotCollected(t *testing.T) {
	e := newPubEnv(t)
	ps := NewPoolService()
	ss := NewSettlementService()
	owner := e.user("owner")
	collector := e.user("collector")
	member := e.user("member")
	trip := e.trip(owner, "Pool dispute", nil, nil)
	e.participant(trip, collector, "collaborator", "accepted")
	e.participant(trip, member, "collaborator", "accepted")
	if _, err := ps.Set(e.ctx, trip, owner, types.PoolInput{CollectorID: collector, PerPerson: 500000}); err != nil {
		t.Fatalf("set pool: %v", err)
	}
	st, err := ss.Create(e.ctx, trip, member, contribInput(member, collector, 300000, "pending", "contribution"))
	if err != nil {
		t.Fatalf("contribute: %v", err)
	}
	wantStatus(t, ss.Dispute(e.ctx, trip, st.ID, owner), 403)
	if err := ss.Dispute(e.ctx, trip, st.ID, collector); err != nil {
		t.Fatalf("dispute: %v", err)
	}
	if pool, _ := ps.Get(e.ctx, trip, owner); pool.Collected != 0 {
		t.Fatalf("disputed contribution must not count: collected=%d", pool.Collected)
	}
	if err := ss.Reask(e.ctx, trip, st.ID, member); err != nil {
		t.Fatalf("reask: %v", err)
	}
	if countType(e.notifTypes(collector), "pool_contribution") != 2 {
		t.Fatalf("collector should be asked again")
	}
}

func countType(ts []string, want string) int {
	n := 0
	for _, t := range ts {
		if t == want {
			n++
		}
	}
	return n
}

// A stale "Not received" (say, from a second tab) must not overwrite a payment confirmed a
// moment earlier: the status only changes from the state the action expects.
func TestStatusChangeOnlyFromExpectedState(t *testing.T) {
	e := newPubEnv(t)
	ss := NewSettlementService()
	owner := e.user("owner")
	b := e.user("b")
	trip := e.trip(owner, "Race", nil, nil)
	e.participant(trip, b, "collaborator", "accepted")
	st, err := ss.Create(e.ctx, trip, owner, contribInput(owner, b, 1000, "pending", "repayment"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ss.Confirm(e.ctx, trip, st.ID, b); err != nil {
		t.Fatal(err)
	}
	n, err := ss.q.SetSettlementStatus(e.ctx, models.SetSettlementStatusParams{ID: st.ID, FromStatus: "pending", ToStatus: "disputed"})
	if err != nil || n != 0 {
		t.Fatalf("stale pending→disputed on a completed payment: rows=%d err=%v, want 0 rows", n, err)
	}
	if row, _ := ss.q.GetSettlement(e.ctx, st.ID); row.Status != "completed" {
		t.Fatalf("status %q, want completed", row.Status)
	}
}
