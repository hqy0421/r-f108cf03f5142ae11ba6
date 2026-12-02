package clearing

import (
	"reflect"
	"testing"
	"time"
)

func frozen(cycle string, totals Allocation) Snapshot {
	return Snapshot{Report: Report{Cycle: cycle, Totals: totals, Postings: []Posting{}}, ClosedAt: time.Time{}}
}

func TestMatchPaymentCapsEachCarrierAndIsIdempotent(t *testing.T) {
	history := []Snapshot{frozen("2026-01", Allocation{"alder": 500, "birch": -120})}
	payments := make(map[string]Payment)

	if _, _, err := MatchPayment(history, payments, "2026-02", PaymentRequest{Number: "P1", Carrier: "alder", Amount: 10}); err == nil {
		t.Fatal("open cycle accepted a payment")
	}
	if _, _, err := MatchPayment(history, payments, "2026-01", PaymentRequest{Number: "P1", Carrier: "birch", Amount: 10}); err == nil {
		t.Fatal("negative adjustment accepted a payment")
	}
	if _, _, err := MatchPayment(history, payments, "2026-01", PaymentRequest{Number: "P1", Carrier: "alder", Amount: 0}); err == nil {
		t.Fatal("zero payment accepted")
	}

	accepted, added, err := MatchPayment(history, payments, "2026-01", PaymentRequest{Number: "P1", Carrier: "alder", Amount: 400})
	if err != nil || !added {
		t.Fatalf("first advice: %+v %v %v", accepted, added, err)
	}

	// The same advice re-reported verbatim is accepted but changes nothing.
	again, added, err := MatchPayment(history, payments, "2026-01", PaymentRequest{Number: "P1", Carrier: "alder", Amount: 400})
	if err != nil || added || !reflect.DeepEqual(again, accepted) {
		t.Fatalf("verbatim replay: %+v %v %v", again, added, err)
	}

	// Reusing the number with another carrier, amount or cycle is a conflict.
	for _, req := range []PaymentRequest{
		{Number: "P1", Carrier: "birch", Amount: 400},
		{Number: "P1", Carrier: "alder", Amount: 401},
	} {
		if _, _, err := MatchPayment(history, payments, "2026-01", req); err == nil {
			t.Fatalf("conflicting reuse accepted: %+v", req)
		}
	}
	if _, _, err := MatchPayment(history, payments, "2026-01", PaymentRequest{Number: "P1b", Carrier: "alder", Amount: 101}); err == nil {
		t.Fatal("payment beyond the remaining payable accepted")
	}
	if _, _, err := MatchPayment(history, payments, "2026-01", PaymentRequest{Number: "P2", Carrier: "alder", Amount: 100}); err != nil {
		t.Fatalf("second advice for the remaining payable rejected: %v", err)
	}
}

func TestSettleListsSettledPendingAndAdjustments(t *testing.T) {
	history := []Snapshot{frozen("2026-01", Allocation{"alder": 500, "birch": 167, "cedar": -80})}
	payments := map[string]Payment{
		"P1": {Number: "P1", Carrier: "alder", Cycle: "2026-01", Amount: 500},
		"P2": {Number: "P2", Carrier: "birch", Cycle: "2026-01", Amount: 100},
		"P0": {Number: "P0", Carrier: "alder", Cycle: "2025-12", Amount: 9},
	}
	got, err := Settle(history, payments, "2026-01")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Allocation{"alder": 500, "birch": 100}); !reflect.DeepEqual(got.Settled, want) {
		t.Errorf("settled = %v, want %v", got.Settled, want)
	}
	if want := (Allocation{"birch": 67}); !reflect.DeepEqual(got.Pending, want) {
		t.Errorf("pending = %v, want %v", got.Pending, want)
	}
	if want := (Allocation{"cedar": -80}); !reflect.DeepEqual(got.Adjustments, want) {
		t.Errorf("adjustments = %v, want %v", got.Adjustments, want)
	}
	if len(got.Payments) != 2 || got.Payments[0].Number != "P1" || got.Payments[1].Number != "P2" {
		t.Errorf("payments = %+v", got.Payments)
	}
}
