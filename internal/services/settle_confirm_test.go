package services

import (
	"testing"

	"github.com/google/uuid"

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
