package services

import (
	"sort"

	"github.com/google/uuid"

	"travel-service/internal/types"
)

// Who should pay whom to settle a trip. A copy of the web app's settleUp (web/src/lib/money.ts), so the
// guest page agrees with the Balances screen; keep the two in step.

type transfer struct {
	From, To types.Party
	Amount   int64
}

type poolInfo struct {
	CollectorID uuid.UUID
	PerPerson   int64
}

func partyKeyOf(p types.Party) string { return p.Type + ":" + p.ID.String() }

// settleTransfers suggests transfers from balances, counting repayments still waiting to be confirmed
// (pending). With a pool, everything settles through its collector: whoever owes pays them, and they
// refund everyone owed; the collector's own balance is their share paid in minus their share of costs.
func settleTransfers(balances []types.BalanceEntry, pending []transfer, pool *poolInfo) []transfer {
	isCollector := func(p types.Party) bool { return pool != nil && p.Type == "user" && p.ID == pool.CollectorID }
	net := make(map[string]int64, len(balances))
	for _, b := range balances {
		n := b.Net
		if isCollector(b.Party) {
			n = pool.PerPerson - b.TotalShare
		}
		net[partyKeyOf(b.Party)] = n
	}
	for _, t := range pending {
		if _, ok := net[partyKeyOf(t.From)]; ok {
			net[partyKeyOf(t.From)] += t.Amount
		}
		if _, ok := net[partyKeyOf(t.To)]; ok {
			net[partyKeyOf(t.To)] -= t.Amount
		}
	}

	var collector *types.Party
	for i := range balances {
		if isCollector(balances[i].Party) {
			collector = &balances[i].Party
		}
	}
	if collector != nil {
		var out []transfer
		for _, b := range balances {
			if n := net[partyKeyOf(b.Party)]; !isCollector(b.Party) && n < 0 {
				out = append(out, transfer{From: b.Party, To: *collector, Amount: -n})
			}
		}
		for _, b := range balances {
			if n := net[partyKeyOf(b.Party)]; !isCollector(b.Party) && n > 0 {
				out = append(out, transfer{From: *collector, To: b.Party, Amount: n})
			}
		}
		return out
	}

	type side struct {
		party types.Party
		left  int64
	}
	var debtors, creditors []side
	for _, b := range balances {
		switch n := net[partyKeyOf(b.Party)]; {
		case n < 0:
			debtors = append(debtors, side{b.Party, -n})
		case n > 0:
			creditors = append(creditors, side{b.Party, n})
		}
	}
	sort.SliceStable(debtors, func(i, j int) bool { return debtors[i].left > debtors[j].left })
	sort.SliceStable(creditors, func(i, j int) bool { return creditors[i].left > creditors[j].left })
	var out []transfer
	for i, j := 0, 0; i < len(debtors) && j < len(creditors); {
		amount := min(debtors[i].left, creditors[j].left)
		out = append(out, transfer{From: debtors[i].party, To: creditors[j].party, Amount: amount})
		debtors[i].left -= amount
		creditors[j].left -= amount
		if debtors[i].left == 0 {
			i++
		}
		if creditors[j].left == 0 {
			j++
		}
	}
	return out
}
