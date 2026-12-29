package services

import (
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/models"
)

// DB integration: Replace moves an old account's money records onto the new
// account and leaves every balance on the trip unchanged.
func TestReplaceMemberKeepsBalances(t *testing.T) {
	e := newPubEnv(t)
	owner, old, renewed, b := e.user("owner"), e.user("old"), e.user("new"), e.user("b")
	trip := e.trip(owner, "replace", nil, nil)
	for _, u := range []uuid.UUID{old, renewed, b} {
		e.participant(trip, u, RoleCollaborator, "accepted")
	}
	oldP, err := e.q.GetParticipantByTripUser(e.ctx, models.GetParticipantByTripUserParams{TripID: trip, UserID: uptr(old)})
	if err != nil {
		t.Fatal(err)
	}

	share := func(exp, u uuid.UUID, amt int64) {
		if _, err := e.pool.Exec(e.ctx, "INSERT INTO expense_shares (expense_id, user_id, amount) VALUES ($1,$2,$3)", exp, u, amt); err != nil {
			t.Fatal(err)
		}
	}
	settle := func(from, to uuid.UUID, amt int64) {
		if _, err := e.pool.Exec(e.ctx, "INSERT INTO settlements (trip_id, from_user_id, to_user_id, amount, settled_date, recorded_by) VALUES ($1,$2,$3,$4,now(),$5)", trip, from, to, amt, owner); err != nil {
			t.Fatal(err)
		}
	}
	// Old account paid one cost; both accounts share another (the duplicate case).
	e1 := e.expense(trip, old, 900, "food", false)
	share(e1, old, 300)
	share(e1, b, 300)
	share(e1, owner, 300)
	e2 := e.expense(trip, b, 600, "food", false)
	share(e2, old, 200)
	share(e2, renewed, 200)
	share(e2, b, 200)
	settle(old, b, 100)
	settle(old, renewed, 50) // becomes a repayment to themselves
	settle(b, old, 30)
	if _, err := e.pool.Exec(e.ctx, "INSERT INTO trip_pools (trip_id, collector_id, per_person) VALUES ($1,$2,1000)", trip, old); err != nil {
		t.Fatal(err)
	}

	net := func(u uuid.UUID) int64 {
		var n int64
		err := e.pool.QueryRow(e.ctx, `SELECT
		  coalesce((SELECT sum(amount) FROM expenses WHERE trip_id=$1 AND paid_by_user_id=$2),0)
		- coalesce((SELECT sum(s.amount) FROM expense_shares s JOIN expenses x ON x.id=s.expense_id WHERE x.trip_id=$1 AND s.user_id=$2),0)
		+ coalesce((SELECT sum(amount) FROM settlements WHERE trip_id=$1 AND from_user_id=$2),0)
		- coalesce((SELECT sum(amount) FROM settlements WHERE trip_id=$1 AND to_user_id=$2),0)`, trip, u).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	wantNew, wantB, wantOwner := net(old)+net(renewed), net(b), net(owner)

	svc := NewParticipantService()
	if _, err := svc.Replace(e.ctx, trip, oldP.ID, b, renewed); err == nil {
		t.Fatal("a non-owner replaced a member")
	}
	if _, err := svc.Replace(e.ctx, trip, oldP.ID, owner, e.user("stranger")); err == nil {
		t.Fatal("records moved to an account not on the trip")
	}
	if net(old) == 0 {
		t.Fatal("a refused replace changed data")
	}

	res, err := svc.Replace(e.ctx, trip, oldP.ID, owner, renewed)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if res.ExpensesPaid != 1 || res.Shares != 2 || res.Settlements != 3 || res.SettlementsRemoved != 1 || !res.PoolCollector {
		t.Fatalf("result = %+v", res)
	}
	if got := net(renewed); got != wantNew {
		t.Fatalf("new account net = %d, want %d", got, wantNew)
	}
	if net(old) != 0 || net(b) != wantB || net(owner) != wantOwner {
		t.Fatalf("balances changed: old %d, b %d (want %d), owner %d (want %d)", net(old), net(b), wantB, net(owner), wantOwner)
	}

	var merged int64
	var method string
	if err := e.pool.QueryRow(e.ctx, "SELECT s.amount, x.split_method FROM expense_shares s JOIN expenses x ON x.id=s.expense_id WHERE x.id=$1 AND s.user_id=$2", e2, renewed).Scan(&merged, &method); err != nil {
		t.Fatal(err)
	}
	if merged != 400 || method != "custom" {
		t.Fatalf("shared-by-both cost: share %d split %s, want 400 custom", merged, method)
	}
	var left, collector, status string
	_ = e.pool.QueryRow(e.ctx, "SELECT count(*)::text FROM expense_shares WHERE user_id=$1", old).Scan(&left)
	_ = e.pool.QueryRow(e.ctx, "SELECT collector_id::text FROM trip_pools WHERE trip_id=$1", trip).Scan(&collector)
	_ = e.pool.QueryRow(e.ctx, "SELECT status FROM trip_participants WHERE id=$1", oldP.ID).Scan(&status)
	if left != "0" || collector != renewed.String() || status != "revoked" {
		t.Fatalf("old shares %s, collector %s, old status %s", left, collector, status)
	}
}
