package services

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/types"
)

func TestPaymentDetails(t *testing.T) {
	e := newPubEnv(t)
	users := NewUserService()
	owner, member, pending, stranger := e.user("owner"), e.user("member"), e.user("pending"), e.user("stranger")
	trip := e.trip(owner, "Pay", nil, nil)
	e.participant(trip, member, "collaborator", "accepted")
	e.participant(trip, pending, "viewer", "pending")

	set := func(u uuid.UUID, qr, note string) error {
		return users.SetPayment(e.ctx, u, types.PaymentInput{PaymentQR: sp(qr), PaymentNote: sp(note)})
	}
	if err := set(owner, "https://ik.example/owner-qr.png", "  eSewa 9800000000 "); err != nil {
		t.Fatal(err)
	}
	if err := set(member, "", "Khalti 9811111111"); err != nil {
		t.Fatal(err)
	}
	if err := set(pending, "https://ik.example/p.png", ""); err != nil {
		t.Fatal(err)
	}
	if err := set(stranger, "https://ik.example/s.png", ""); err != nil {
		t.Fatal(err)
	}

	// Validation.
	wantStatus(t, set(owner, "http://insecure/qr.png", ""), 422)
	wantStatus(t, set(owner, "", strings.Repeat("x", maxPaymentNoteLen+1)), 422)

	me, err := users.Me(e.ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	if me.PaymentQR == nil || *me.PaymentQR != "https://ik.example/owner-qr.png" || me.PaymentNote == nil || *me.PaymentNote != "eSewa 9800000000" {
		t.Fatalf("GET /me payment = %v %v", me.PaymentQR, me.PaymentNote)
	}

	got, err := users.TripPaymentDetails(e.ctx, trip, member)
	if err != nil {
		t.Fatal(err)
	}
	byUser := map[uuid.UUID]types.PaymentDetails{}
	for _, d := range got {
		byUser[d.UserID] = d
	}
	if len(got) != 2 || byUser[owner].PaymentQR == nil || byUser[member].PaymentNote == nil || byUser[member].PaymentQR != nil {
		t.Fatalf("trip details = %+v; want the owner's QR+note and the member's note only", got)
	}

	// Someone not on the trip can't see them.
	_, err = users.TripPaymentDetails(e.ctx, trip, stranger)
	if err == nil {
		t.Fatal("a stranger must not see the trip's payment details")
	}

	// Clearing.
	if err := set(member, "", ""); err != nil {
		t.Fatal(err)
	}
	got, _ = users.TripPaymentDetails(e.ctx, trip, owner)
	if len(got) != 1 {
		t.Fatalf("after clearing, %d members have details; want 1", len(got))
	}
}
