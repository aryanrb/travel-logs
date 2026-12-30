package services

import (
	"testing"

	"github.com/google/uuid"

	"travel-service/internal/types"
)

func party(name string) types.Party {
	return types.Party{Type: "user", ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(name)), Name: name}
}

func bal(p types.Party, net int64) types.BalanceEntry { return types.BalanceEntry{Party: p, Net: net} }

func TestSettleGreedy(t *testing.T) {
	a, b, c := party("A"), party("B"), party("C")
	got := settleTransfers([]types.BalanceEntry{bal(a, -100), bal(b, -300), bal(c, 400)}, nil, nil)
	if len(got) != 2 || got[0].From != b || got[0].To != c || got[0].Amount != 300 || got[1].From != a || got[1].Amount != 100 {
		t.Fatalf("largest debt first: got %+v", got)
	}
}

func TestSettlePendingCounts(t *testing.T) {
	a, c := party("A"), party("C")
	got := settleTransfers([]types.BalanceEntry{bal(a, -300), bal(c, 300)}, []transfer{{From: a, To: c, Amount: 100}}, nil)
	if len(got) != 1 || got[0].Amount != 200 {
		t.Fatalf("a repayment waiting to be confirmed counts: got %+v", got)
	}
}

func TestSettlePool(t *testing.T) {
	x, a, b := party("X"), party("A"), party("B")
	// X collects 1000 each; X's share of costs is 800, so X's own balance is +200 whatever X paid for.
	in := []types.BalanceEntry{
		{Party: x, TotalPaid: 2400, TotalShare: 800, Net: 1600},
		{Party: a, TotalShare: 800, Net: -500},
		{Party: b, TotalShare: 800, Net: 300},
	}
	got := settleTransfers(in, nil, &poolInfo{CollectorID: x.ID, PerPerson: 1000})
	// The collector's own +200 stays in the pool: no transfer to themselves.
	if len(got) != 2 {
		t.Fatalf("want A pays X and X refunds B, nothing else; got %+v", got)
	}
	if got[0].From != a || got[0].To != x || got[0].Amount != 500 {
		t.Fatalf("debtors pay the collector: got %+v", got[0])
	}
	if got[1].From != x || got[1].To != b || got[1].Amount != 300 {
		t.Fatalf("the collector refunds those owed: got %+v", got[1])
	}
}
