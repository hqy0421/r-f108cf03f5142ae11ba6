package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"fareweave/internal/clearing"
	"fareweave/internal/httpapi"
	"fareweave/internal/ledger"
)

func mustJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func paymentStep(t *testing.T, cycle, number, carrier string, amount int64) step {
	t.Helper()
	return step{
		Method: "POST", Path: "/cycles/" + cycle + "/payments",
		Body: mustJSON(t, map[string]any{"number": number, "carrier": carrier, "amount_cents": amount}),
	}
}

// closeThroughFebruary replays the sample through February's close and returns
// the handler, its store, the ledger path and the two frozen receipts' bytes.
func closeThroughFebruary(t *testing.T) (http.Handler, *ledger.Store, string, string, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "state.json")
	store := open(t, file)
	h := httpapi.New(store, fixedNow)
	steps := example(t)
	statuses := []int{
		http.StatusNoContent, http.StatusNoContent, http.StatusNoContent,
		http.StatusNoContent, http.StatusNoContent,
		http.StatusCreated, http.StatusCreated, http.StatusCreated,
		http.StatusOK, http.StatusOK,
		http.StatusCreated, http.StatusOK, http.StatusOK, http.StatusOK,
		http.StatusOK,
	}
	for i, s := range steps[:15] {
		request(t, h, s, statuses[i])
	}
	jan := string(request(t, h, step{Method: "GET", Path: "/cycles/2026-01"}, http.StatusOK))
	feb := string(request(t, h, step{Method: "GET", Path: "/cycles/2026-02"}, http.StatusOK))
	return h, store, file, jan, feb
}

func settlement(t *testing.T, h http.Handler, cycle string) clearing.Settlement {
	t.Helper()
	return parse[clearing.Settlement](t, request(t, h, step{Method: "GET", Path: "/cycles/" + cycle + "/settlement"}, http.StatusOK))
}

func revision(t *testing.T, store *ledger.Store) uint64 {
	t.Helper()
	state, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	return state.Revision
}

func TestPaymentsSettleFrozenCarrierPayables(t *testing.T) {
	h, store, file, janReceipt, febReceipt := closeThroughFebruary(t)

	// January froze Alder 500; February then posted Alder -167 and Birch +167.
	got := settlement(t, h, "2026-01")
	check(t, "January pending", got.Pending, clearing.Allocation{"alder": 500})
	check(t, "January settled", got.Settled, clearing.Allocation{})
	check(t, "January adjustments", got.Adjustments, clearing.Allocation{})

	// One advice for part of the January payable.
	first := paymentStep(t, "2026-01", "ADV-1001", "alder", 300)
	created := parse[clearing.Payment](t, request(t, h, first, http.StatusCreated))
	check(t, "advice cycle", created.Cycle, "2026-01")
	check(t, "advice amount", created.Amount, int64(300))
	beforeReplay := revision(t, store)

	// Identical resubmission of the same bank advice settles nothing new.
	stored := request(t, h, first, http.StatusOK)
	if !bytes.Equal(stored, request(t, h, first, http.StatusOK)) {
		t.Fatalf("replayed advice reply drifted: %s", stored)
	}
	check(t, "replay is not a new mutation", revision(t, store), beforeReplay)
	got = settlement(t, h, "2026-01")
	check(t, "replay did not settle twice", got.Settled, clearing.Allocation{"alder": 300})
	check(t, "replay left the remainder pending", got.Pending, clearing.Allocation{"alder": 200})

	// A second advice may settle the rest of the same period's payable.
	request(t, h, paymentStep(t, "2026-01", "ADV-1002", "alder", 200), http.StatusCreated)
	got = settlement(t, h, "2026-01")
	check(t, "January settled after two advices", got.Settled, clearing.Allocation{"alder": 500})
	check(t, "January pending after two advices", got.Pending, clearing.Allocation{})
	check(t, "two January advices", len(got.Payments), 2)

	// Settling more than the frozen payable is refused.
	request(t, h, paymentStep(t, "2026-01", "ADV-1003", "alder", 1), http.StatusConflict)

	// Reusing an advice number for another carrier or amount is refused.
	request(t, h, paymentStep(t, "2026-01", "ADV-1001", "birch", 300), http.StatusConflict)
	request(t, h, paymentStep(t, "2026-01", "ADV-1001", "alder", 250), http.StatusConflict)

	// An open month cannot be settled.
	request(t, h, paymentStep(t, "2026-03", "ADV-2001", "alder", 10), http.StatusConflict)

	// February froze Alder -167 as a negative adjustment and Birch +167 as a
	// payable; the adjustment is listed apart and cannot be settled.
	feb := settlement(t, h, "2026-02")
	check(t, "February settled", feb.Settled, clearing.Allocation{})
	check(t, "February pending", feb.Pending, clearing.Allocation{"birch": 167})
	check(t, "February adjustments", feb.Adjustments, clearing.Allocation{"alder": -167})
	request(t, h, paymentStep(t, "2026-02", "ADV-3001", "alder", 10), http.StatusBadRequest)
	request(t, h, paymentStep(t, "2026-02", "ADV-3002", "birch", 168), http.StatusConflict)
	request(t, h, paymentStep(t, "2026-02", "ADV-3003", "birch", 100), http.StatusCreated)

	// Frozen receipts stay byte-for-byte unchanged.
	check(t, "January receipt untouched", string(request(t, h, step{Method: "GET", Path: "/cycles/2026-01"}, http.StatusOK)), janReceipt)
	check(t, "February receipt untouched", string(request(t, h, step{Method: "GET", Path: "/cycles/2026-02"}, http.StatusOK)), febReceipt)

	// The reconciliation view carries the same split for the latest closed
	// cycle: Birch's 100 settled and 67 pending, Alder's -167 kept apart.
	rec := parse[clearing.Reconciliation](t, request(t, h, step{Method: "GET", Path: "/cycles/2026-02/reconciliation"}, http.StatusOK))
	check(t, "reconciliation settled", rec.Settled, clearing.Allocation{"birch": 100})
	check(t, "reconciliation pending", rec.Pending, clearing.Allocation{"birch": 67})
	check(t, "reconciliation adjustments", rec.Adjustments, clearing.Allocation{"alder": -167})
	check(t, "reconciliation activity", rec.Activity, clearing.Allocation{"alder": -167, "birch": 167})

	// The ledger keeps the matched advices across a restart, so a re-reported
	// advice is still recognised instead of settling the payable twice.
	reopenedStore := open(t, file)
	reopened := httpapi.New(reopenedStore, fixedNow)
	afterRestart := settlement(t, reopened, "2026-01")
	check(t, "settled after restart", afterRestart.Settled, clearing.Allocation{"alder": 500})
	check(t, "two durable January advices", len(afterRestart.Payments), 2)
	beforeRestartReplay := revision(t, reopenedStore)
	request(t, reopened, first, http.StatusOK)
	check(t, "replay after restart did not mutate", revision(t, reopenedStore), beforeRestartReplay)
	request(t, reopened, paymentStep(t, "2026-01", "ADV-1005", "alder", 1), http.StatusConflict)
}
