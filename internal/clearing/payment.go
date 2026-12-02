package clearing

import (
	"errors"
	"fmt"
)

var (
	ErrPaymentInvalid  = errors.New("payment number, carrier and a positive amount are required")
	ErrCycleNotClosed  = errors.New("payment cycle is not closed")
	ErrNoPayable       = errors.New("carrier has no positive payable in the closed cycle")
	ErrPaymentConflict = errors.New("payment number is already recorded with different details")
	ErrOverSettlement  = errors.New("payments exceed the carrier payable for the cycle")
)

// Payment is a bank payment advice accepted against one closed cycle. The
// frozen cycle report itself is never changed by these records.
type Payment struct {
	Number  string `json:"number"`
	Carrier string `json:"carrier"`
	Cycle   string `json:"cycle"`
	Amount  int64  `json:"amount_cents"`
}

// PaymentRequest is the incoming advice. The cycle comes from the request path,
// so an advice cannot be silently filed under a different month.
type PaymentRequest struct {
	Number  string `json:"number"`
	Carrier string `json:"carrier"`
	Amount  int64  `json:"amount_cents"`
}

func findSnapshot(history []Snapshot, cycle string) (Snapshot, bool) {
	for _, snapshot := range history {
		if snapshot.Cycle == cycle {
			return snapshot, true
		}
	}
	return Snapshot{}, false
}

// MatchPayment applies one advice to a frozen carrier payable in a closed
// cycle. A carrier may settle the same period in several advices, but their
// sum may not exceed that carrier's payable. Repeating an accepted advice
// verbatim is idempotent, while reusing its number for another carrier, amount
// or cycle is a conflict. Only positive payables can be settled; negative
// frozen totals are adjustments and stay unsettled.
func MatchPayment(history []Snapshot, payments map[string]Payment, cycle string, req PaymentRequest) (Payment, bool, error) {
	if req.Number == "" || req.Carrier == "" || req.Amount <= 0 {
		return Payment{}, false, ErrPaymentInvalid
	}
	snapshot, found := findSnapshot(history, cycle)
	if !found {
		return Payment{}, false, fmt.Errorf("%w: %s", ErrCycleNotClosed, cycle)
	}
	candidate := Payment{Number: req.Number, Carrier: req.Carrier, Cycle: cycle, Amount: req.Amount}
	if stored, exists := payments[req.Number]; exists {
		if stored == candidate {
			return stored, false, nil
		}
		return Payment{}, false, fmt.Errorf("%w: number %q", ErrPaymentConflict, req.Number)
	}
	payable := snapshot.Totals[req.Carrier]
	if payable <= 0 {
		return Payment{}, false, fmt.Errorf("%w: %s in %s", ErrNoPayable, req.Carrier, cycle)
	}
	// Settle only the advice's cycle: a later month's reversal against the same
	// carrier never reduces what this closed cycle still owes.
	var settled int64
	for _, payment := range payments {
		if payment.Cycle == cycle && payment.Carrier == req.Carrier {
			settled += payment.Amount
		}
	}
	if req.Amount > payable-settled {
		return Payment{}, false, fmt.Errorf("%w: %s in %s has %d of %d pending", ErrOverSettlement, req.Carrier, cycle, payable-settled, payable)
	}
	payments[req.Number] = candidate
	return candidate, true, nil
}
