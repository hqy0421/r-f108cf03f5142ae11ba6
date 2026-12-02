package ledger

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"fareweave/internal/catalog"
	"fareweave/internal/clearing"
	"fareweave/internal/events"
)

// A ledger written before payment advices existed keeps its frozen history and
// starts with an empty payments section.
func TestOpenMigratesLedgerWithoutPayments(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	legacy := State{
		Format: 1, FirstCycle: "2026-01", Revision: 4,
		Catalog: catalog.New(), Taps: map[string]events.Tap{},
		Closed: []clearing.Snapshot{},
	}
	payload, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, payload, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(file, "2026-01")
	if err != nil {
		t.Fatal(err)
	}
	state, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	if state.Format != formatVersion || state.Revision != 4 || state.Payments == nil {
		t.Fatalf("migrated state: %+v", state)
	}

	payments := map[string]clearing.Payment{}
	_, _, err = clearing.MatchPayment(state.Closed, payments, "2026-01", clearing.PaymentRequest{Number: "P1", Carrier: "alder", Amount: 5})
	if err == nil {
		t.Fatal("open cycle accepted a payment after migration")
	}
}
