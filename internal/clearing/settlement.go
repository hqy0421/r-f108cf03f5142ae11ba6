package clearing

import (
	"errors"
	"slices"
	"strings"
)

// Settlement reports how a closed cycle's frozen carrier payables stand against
// accepted bank advices. Settled and pending always describe positive payables;
// adjustments carry the negative frozen totals, which are never netted against
// or settled by payments. Frozen cycle receipts themselves stay unchanged.
type Settlement struct {
	Cycle       string     `json:"cycle"`
	Settled     Allocation `json:"settled"`
	Pending     Allocation `json:"pending"`
	Adjustments Allocation `json:"adjustments"`
	Payments    []Payment  `json:"payments"`
}

// Settle reconciles accepted payments for one closed cycle against that cycle's
// frozen carrier totals. It does not modify the frozen report.
func Settle(history []Snapshot, payments map[string]Payment, cycle string) (Settlement, error) {
	snapshot, found := findSnapshot(history, cycle)
	if !found {
		return Settlement{}, errors.New("payment cycle is not closed")
	}
	result := Settlement{
		Cycle: cycle, Settled: make(Allocation), Pending: make(Allocation),
		Adjustments: make(Allocation), Payments: []Payment{},
	}
	for _, payment := range payments {
		if payment.Cycle != cycle {
			continue
		}
		result.Settled[payment.Carrier] += payment.Amount
		result.Payments = append(result.Payments, payment)
	}
	slices.SortFunc(result.Payments, func(a, b Payment) int {
		return strings.Compare(a.Number, b.Number)
	})
	for carrier, total := range snapshot.Totals {
		if total > 0 {
			if outstanding := total - result.Settled[carrier]; outstanding > 0 {
				result.Pending[carrier] = outstanding
			}
			continue
		}
		if total < 0 {
			result.Adjustments[carrier] = total
		}
	}
	for carrier, settled := range result.Settled {
		if settled == 0 {
			delete(result.Settled, carrier)
		}
	}
	return result, nil
}
