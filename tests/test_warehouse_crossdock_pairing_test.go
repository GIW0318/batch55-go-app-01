package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-warehouse-06"
)

func newCrossdock(t *testing.T, docks int) *impl.WarehouseCrossdockPairing {
	t.Helper()
	return impl.NewWarehouseCrossdockPairing(impl.CrossdockConfig{MaxDocks: docks})
}

func mustArrival(t *testing.T, w *impl.WarehouseCrossdockPairing, arrivalID, sku string, qty int) impl.ArrivalLine {
	t.Helper()
	line, err := w.RegisterArrival(arrivalID, sku, qty)
	if err != nil {
		t.Fatalf("RegisterArrival(%q, %q, %d) error: %v", arrivalID, sku, qty, err)
	}
	return line
}

func mustDemand(t *testing.T, w *impl.WarehouseCrossdockPairing, demandID, sku string, qty int) impl.DemandLine {
	t.Helper()
	line, err := w.RegisterDemand(demandID, sku, qty)
	if err != nil {
		t.Fatalf("RegisterDemand(%q, %q, %d) error: %v", demandID, sku, qty, err)
	}
	return line
}

func mustPair(t *testing.T, w *impl.WarehouseCrossdockPairing, arrivalID, demandID string, qty int) impl.PairingRecord {
	t.Helper()
	pair, err := w.SubmitPairing(arrivalID, demandID, qty)
	if err != nil {
		t.Fatalf("SubmitPairing(%q, %q, %d) error: %v", arrivalID, demandID, qty, err)
	}
	return pair
}

func dockState(t *testing.T, w *impl.WarehouseCrossdockPairing, dock int) impl.DockState {
	t.Helper()
	for _, state := range w.DockOccupancy() {
		if state.Dock == dock {
			return state
		}
	}
	t.Fatalf("dock %d not found in occupancy", dock)
	return impl.DockState{}
}

func TestRegisterArrivalOccupiesDock(t *testing.T) {
	w := newCrossdock(t, 2)
	line := mustArrival(t, w, "arr-1", "sku-1", 100)
	if line.State != impl.ArrivalAtDock {
		t.Fatalf("arrival state = %q, want %q", line.State, impl.ArrivalAtDock)
	}
	if line.Dock != 1 {
		t.Fatalf("arrival dock = %d, want 1", line.Dock)
	}
	if line.Quantity != 100 || line.PairedQuantity != 0 {
		t.Fatalf("arrival quantities = %d/%d, want 100/0", line.Quantity, line.PairedQuantity)
	}
	if got := len(w.DockOccupancy()); got != 2 {
		t.Fatalf("dock occupancy length = %d, want 2", got)
	}
	state := dockState(t, w, 1)
	if state.State != impl.DockOccupied || state.ArrivalID != "arr-1" {
		t.Fatalf("dock 1 state = %+v, want occupied by arr-1", state)
	}
	if _, err := w.RegisterArrival("arr-1", "sku-2", 10); !errors.Is(err, impl.ErrArrivalExists) {
		t.Fatalf("duplicate arrival error = %v, want %v", err, impl.ErrArrivalExists)
	}
	if _, err := w.RegisterArrival("arr-bad", "sku-1", 0); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("zero quantity arrival error = %v, want %v", err, impl.ErrInvalidInput)
	}
}

func TestRegisterDemandValidatesQuantity(t *testing.T) {
	w := newCrossdock(t, 2)
	demand := mustDemand(t, w, "dem-1", "sku-1", 80)
	if demand.Quantity != 80 || demand.PairingQuantity != 0 || demand.LoadedQuantity != 0 {
		t.Fatalf("demand quantities = %+v, want 80/0/0", demand)
	}
	if demand.State != impl.DemandOpen {
		t.Fatalf("demand state = %q, want %q", demand.State, impl.DemandOpen)
	}
	if _, err := w.RegisterDemand("dem-1", "sku-1", 10); !errors.Is(err, impl.ErrDemandExists) {
		t.Fatalf("duplicate demand error = %v, want %v", err, impl.ErrDemandExists)
	}
	if _, err := w.RegisterDemand("dem-bad", "sku-1", -1); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("negative demand error = %v, want %v", err, impl.ErrInvalidInput)
	}
}

func TestSubmitPairingWithinArrivalQuantity(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 80)

	pair := mustPair(t, w, "arr-1", "dem-1", 50)
	if pair.State != impl.PairPaired || pair.Quantity != 50 {
		t.Fatalf("pairing record = %+v, want paired 50", pair)
	}
	arrival, ok := w.ArrivalOf("arr-1")
	if !ok || arrival.PairedQuantity != 50 || arrival.State != impl.ArrivalPartiallyPaired {
		t.Fatalf("arrival after pairing = %+v ok=%v", arrival, ok)
	}
	demand, ok := w.DemandOf("dem-1")
	if !ok || demand.PairingQuantity != 50 {
		t.Fatalf("demand after pairing = %+v ok=%v", demand, ok)
	}
	if got := len(w.PairingsFor("arr-1")); got != 1 {
		t.Fatalf("pairing count = %d, want 1", got)
	}
}

func TestPairingCannotExceedArrivalQuantity(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 120)
	if _, err := w.SubmitPairing("arr-1", "dem-1", 100); err != nil {
		t.Fatalf("first pairing error: %v", err)
	}
	if _, err := w.SubmitPairing("arr-1", "dem-1", 1); !errors.Is(err, impl.ErrOverPair) {
		t.Fatalf("over pairing error = %v, want %v", err, impl.ErrOverPair)
	}
	arrival, _ := w.ArrivalOf("arr-1")
	if arrival.PairedQuantity != 100 || arrival.State != impl.ArrivalFullyPaired {
		t.Fatalf("arrival after over pairing = %+v, want fully paired 100", arrival)
	}
	demand, _ := w.DemandOf("dem-1")
	if demand.PairingQuantity != 100 {
		t.Fatalf("demand pairing quantity = %d, want 100", demand.PairingQuantity)
	}
}

func TestPairingCannotExceedDemandQuantity(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 40)
	mustPair(t, w, "arr-1", "dem-1", 30)
	if _, err := w.SubmitPairing("arr-1", "dem-1", 20); !errors.Is(err, impl.ErrOverPair) {
		t.Fatalf("demand over pairing error = %v, want %v", err, impl.ErrOverPair)
	}
	demand, _ := w.DemandOf("dem-1")
	if demand.PairingQuantity != 30 {
		t.Fatalf("demand pairing quantity = %d, want 30", demand.PairingQuantity)
	}
	mustPair(t, w, "arr-1", "dem-1", 10)
	demand, _ = w.DemandOf("dem-1")
	arrival, _ := w.ArrivalOf("arr-1")
	if demand.PairingQuantity != 40 || arrival.PairedQuantity != 40 {
		t.Fatalf("quantities after exact pairing = demand %d arrival %d, want 40/40", demand.PairingQuantity, arrival.PairedQuantity)
	}
	if demand.State != impl.DemandFulfilled {
		t.Fatalf("demand state = %q, want %q", demand.State, impl.DemandFulfilled)
	}
}

func TestCancelPairingRestoresDemandOnly(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 80)
	pair := mustPair(t, w, "arr-1", "dem-1", 30)

	canceled, err := w.CancelPairing(pair.ID)
	if err != nil {
		t.Fatalf("CancelPairing error: %v", err)
	}
	if canceled.State != impl.PairCanceled {
		t.Fatalf("canceled pairing state = %q, want %q", canceled.State, impl.PairCanceled)
	}
	demand, _ := w.DemandOf("dem-1")
	if demand.PairingQuantity != 0 {
		t.Fatalf("demand pairing quantity after cancel = %d, want 0", demand.PairingQuantity)
	}
	arrival, _ := w.ArrivalOf("arr-1")
	if arrival.PairedQuantity != 30 {
		t.Fatalf("arrival paired quantity after cancel = %d, want 30", arrival.PairedQuantity)
	}
	if _, err := w.SubmitPairing("arr-1", "dem-1", 80); !errors.Is(err, impl.ErrOverPair) {
		t.Fatalf("pairing beyond remaining arrival error = %v, want %v", err, impl.ErrOverPair)
	}
	mustPair(t, w, "arr-1", "dem-1", 70)
	arrival, _ = w.ArrivalOf("arr-1")
	if arrival.PairedQuantity != 100 {
		t.Fatalf("arrival paired quantity after refill = %d, want 100", arrival.PairedQuantity)
	}
	if got := len(w.PairingsFor("arr-1")); got != 2 {
		t.Fatalf("pairing count = %d, want 2", got)
	}
}

func TestLoadedPairingCannotBeCanceled(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 80)
	pair := mustPair(t, w, "arr-1", "dem-1", 40)
	loaded, err := w.ConfirmLoaded(pair.ID)
	if err != nil {
		t.Fatalf("ConfirmLoaded error: %v", err)
	}
	if loaded.State != impl.PairLoaded {
		t.Fatalf("loaded pairing state = %q, want %q", loaded.State, impl.PairLoaded)
	}
	if _, err := w.CancelPairing(pair.ID); !errors.Is(err, impl.ErrPairingState) {
		t.Fatalf("cancel loaded pairing error = %v, want %v", err, impl.ErrPairingState)
	}
	demand, _ := w.DemandOf("dem-1")
	if demand.LoadedQuantity != 40 {
		t.Fatalf("demand loaded quantity = %d, want 40", demand.LoadedQuantity)
	}
}

func TestCloseWindowCreatesPutawayForUnpaired(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 80)
	mustPair(t, w, "arr-1", "dem-1", 80)

	result, err := w.CloseWindow("arr-1")
	if err != nil {
		t.Fatalf("CloseWindow error: %v", err)
	}
	if result.UnpairedQuantity != 20 {
		t.Fatalf("unpaired quantity = %d, want 20", result.UnpairedQuantity)
	}
	tasks := w.PutawayTasks("arr-1")
	if len(tasks) != 1 || tasks[0].Quantity != 20 || tasks[0].SKU != "sku-1" {
		t.Fatalf("putaway tasks = %+v, want one task of 20 sku-1", tasks)
	}
	arrival, _ := w.ArrivalOf("arr-1")
	if !arrival.WindowClosed || arrival.State != impl.ArrivalPutaway {
		t.Fatalf("arrival after window close = %+v, want closed putaway", arrival)
	}
}

func TestCloseWindowIsOneWay(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 80)
	mustPair(t, w, "arr-1", "dem-1", 80)
	if _, err := w.CloseWindow("arr-1"); err != nil {
		t.Fatalf("first CloseWindow error: %v", err)
	}
	if _, err := w.CloseWindow("arr-1"); !errors.Is(err, impl.ErrWindowClosed) {
		t.Fatalf("second CloseWindow error = %v, want %v", err, impl.ErrWindowClosed)
	}
	if got := len(w.PutawayTasks("arr-1")); got != 1 {
		t.Fatalf("putaway task count after second close = %d, want 1", got)
	}
}

func TestPairingAfterWindowCloseRejected(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 80)
	if _, err := w.CloseWindow("arr-1"); err != nil {
		t.Fatalf("CloseWindow error: %v", err)
	}
	if _, err := w.SubmitPairing("arr-1", "dem-1", 10); !errors.Is(err, impl.ErrWindowClosed) {
		t.Fatalf("pairing after close error = %v, want %v", err, impl.ErrWindowClosed)
	}
	tasks := w.PutawayTasks("arr-1")
	if len(tasks) != 1 || tasks[0].Quantity != 100 {
		t.Fatalf("putaway tasks = %+v, want one task of 100", tasks)
	}
}

func TestCloseFullyPairedCompletesArrival(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 50)
	mustDemand(t, w, "dem-1", "sku-1", 50)
	mustPair(t, w, "arr-1", "dem-1", 50)

	result, err := w.CloseWindow("arr-1")
	if err != nil {
		t.Fatalf("CloseWindow error: %v", err)
	}
	if result.UnpairedQuantity != 0 || result.Putaway != nil {
		t.Fatalf("close result = %+v, want no unpaired quantity and no putaway", result)
	}
	if got := len(w.PutawayTasks("arr-1")); got != 0 {
		t.Fatalf("putaway task count = %d, want 0", got)
	}
	arrival, _ := w.ArrivalOf("arr-1")
	if arrival.State != impl.ArrivalCompleted {
		t.Fatalf("arrival state = %q, want %q", arrival.State, impl.ArrivalCompleted)
	}
}

func TestConfirmLoadedReleasesDockWhenAllPairedLinesLoaded(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 100)
	first := mustPair(t, w, "arr-1", "dem-1", 40)
	second := mustPair(t, w, "arr-1", "dem-1", 20)

	if _, err := w.ConfirmLoaded(first.ID); err != nil {
		t.Fatalf("first ConfirmLoaded error: %v", err)
	}
	if state := dockState(t, w, 1); state.State != impl.DockOccupied {
		t.Fatalf("dock after first load = %+v, want occupied", state)
	}
	if _, err := w.ConfirmLoaded(second.ID); err != nil {
		t.Fatalf("second ConfirmLoaded error: %v", err)
	}
	if state := dockState(t, w, 1); state.State != impl.DockFree {
		t.Fatalf("dock after all loads = %+v, want free", state)
	}
	demand, _ := w.DemandOf("dem-1")
	if demand.LoadedQuantity != 60 {
		t.Fatalf("demand loaded quantity = %d, want 60", demand.LoadedQuantity)
	}
}

func TestPairingsForArrivalKeepsCreationOrder(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 100)
	mustPair(t, w, "arr-1", "dem-1", 10)
	middle := mustPair(t, w, "arr-1", "dem-1", 20)
	mustPair(t, w, "arr-1", "dem-1", 30)
	if _, err := w.CancelPairing(middle.ID); err != nil {
		t.Fatalf("CancelPairing middle error: %v", err)
	}
	ledger := w.PairingsFor("arr-1")
	if len(ledger) != 3 {
		t.Fatalf("pairing ledger length = %d, want 3", len(ledger))
	}
	wantQuantities := []int{10, 20, 30}
	for i, want := range wantQuantities {
		if ledger[i].Quantity != want {
			t.Fatalf("ledger[%d] quantity = %d, want %d", i, ledger[i].Quantity, want)
		}
	}
	if ledger[1].State != impl.PairCanceled {
		t.Fatalf("middle pairing state = %q, want %q", ledger[1].State, impl.PairCanceled)
	}
}

func TestSnapshotRestoreKeepsPairingLedgerAndDock(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 80)
	mustPair(t, w, "arr-1", "dem-1", 30)

	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newCrossdock(t, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	arrival, ok := restored.ArrivalOf("arr-1")
	if !ok || arrival.PairedQuantity != 30 || arrival.Dock != 1 {
		t.Fatalf("restored arrival = %+v ok=%v", arrival, ok)
	}
	demand, ok := restored.DemandOf("dem-1")
	if !ok || demand.PairingQuantity != 30 {
		t.Fatalf("restored demand = %+v ok=%v", demand, ok)
	}
	if got := len(restored.PairingsFor("arr-1")); got != 1 {
		t.Fatalf("restored pairing count = %d, want 1", got)
	}
	if state := dockState(t, restored, 1); state.State != impl.DockOccupied {
		t.Fatalf("restored dock = %+v, want occupied", state)
	}
	closed, err := restored.CloseWindow("arr-1")
	if err != nil {
		t.Fatalf("CloseWindow after restore error: %v", err)
	}
	if closed.UnpairedQuantity != 70 {
		t.Fatalf("unpaired quantity after restore = %d, want 70", closed.UnpairedQuantity)
	}
	if err := restored.Restore([]byte("broken-crossdock-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if _, ok := restored.ArrivalOf("arr-1"); !ok {
		t.Fatalf("arrival disappeared after rejected restore")
	}
}

func TestConcurrentPairingDoesNotExceedArrivalLine(t *testing.T) {
	w := newCrossdock(t, 2)
	mustArrival(t, w, "arr-1", "sku-1", 100)
	mustDemand(t, w, "dem-1", "sku-1", 1000)

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	over := 0
	other := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := w.SubmitPairing("arr-1", "dem-1", 10)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrOverPair):
				over++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()

	if successes != 10 || over != workers-10 || other != 0 {
		t.Fatalf("concurrent pairing outcomes: success=%d over=%d other=%d, want 10/%d/0", successes, over, other, workers-10)
	}
	arrival, _ := w.ArrivalOf("arr-1")
	if arrival.PairedQuantity != 100 {
		t.Fatalf("arrival paired quantity = %d, want 100", arrival.PairedQuantity)
	}
	if got := len(w.PairingsFor("arr-1")); got != 10 {
		t.Fatalf("pairing count = %d, want 10", got)
	}
}
