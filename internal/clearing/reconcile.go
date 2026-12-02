package clearing

import "maps"

type Reconciliation struct {
	Cycle      string     `json:"cycle"`
	Opening    Allocation `json:"opening"`
	Activity   Allocation `json:"activity"`
	Closing    Allocation `json:"closing"`
	Difference Allocation `json:"difference"`
	// Settlement breaks the closing carrier balances out against accepted bank
	// advices: settled and pending describe positive payables, while negative
	// frozen totals stay listed as adjustments instead of netting them away.
	Settled     Allocation `json:"settled"`
	Pending     Allocation `json:"pending"`
	Adjustments Allocation `json:"adjustments"`
}

// Reconcile compares the cycle's stated activity with its itemized postings and
// reports how that cycle's payables stand against its accepted payments.
func Reconcile(history []Snapshot, payments map[string]Payment) Reconciliation {
	last := history[len(history)-1]
	r := Reconciliation{
		Cycle: last.Cycle, Opening: make(Allocation), Activity: maps.Clone(last.Totals),
		Closing: make(Allocation), Difference: make(Allocation),
		Adjustments: make(Allocation),
	}
	settled, _ := Settle(history, payments, last.Cycle)
	r.Settled, r.Pending, r.Adjustments = settled.Settled, settled.Pending, settled.Adjustments
	for _, snapshot := range history[:len(history)-1] {
		add(r.Opening, snapshot.Totals)
	}
	add(r.Closing, r.Opening)
	add(r.Closing, r.Activity)

	for _, posting := range last.Postings {
		add(r.Difference, posting.Delta)
	}
	for carrier, amount := range r.Activity {
		r.Difference[carrier] -= amount
		if r.Difference[carrier] == 0 {
			delete(r.Difference, carrier)
		}
	}
	return r
}
