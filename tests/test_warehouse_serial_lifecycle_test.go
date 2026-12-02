package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-03"
)

var warehouseBaseTime = time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC)

func newWarehouseTest(t *testing.T) *impl.WarehouseSerialLifecycle {
	t.Helper()
	ledger := impl.NewWarehouseSerialLifecycle(impl.WarehouseConfig{LocationCapacity: 2})
	ledger.SetNow(warehouseBaseTime)
	return ledger
}

func registerSerial(t *testing.T, ledger *impl.WarehouseSerialLifecycle, serialNo, sku string) impl.SerialRecord {
	t.Helper()
	record, err := ledger.RegisterSerial(serialNo, sku)
	if err != nil {
		t.Fatalf("RegisterSerial(%q) failed: %v", serialNo, err)
	}
	return record
}

func bindLocation(t *testing.T, ledger *impl.WarehouseSerialLifecycle, serialNo, locationID string) impl.SerialRecord {
	t.Helper()
	record, err := ledger.BindLocation(serialNo, locationID)
	if err != nil {
		t.Fatalf("BindLocation(%q,%q) failed: %v", serialNo, locationID, err)
	}
	return record
}

func startMove(t *testing.T, ledger *impl.WarehouseSerialLifecycle, serialNo, from, to string) impl.MovePair {
	t.Helper()
	move, err := ledger.StartMove(serialNo, from, to)
	if err != nil {
		t.Fatalf("StartMove(%q,%q,%q) failed: %v", serialNo, from, to, err)
	}
	return move
}

func issueReceipt(t *testing.T, ledger *impl.WarehouseSerialLifecycle, serialNo, customerID string) impl.OutboundReceipt {
	t.Helper()
	receipt, err := ledger.IssueReceipt(serialNo, customerID)
	if err != nil {
		t.Fatalf("IssueReceipt(%q) failed: %v", serialNo, err)
	}
	return receipt
}

func TestRegisterSerialValidationAndTrace(t *testing.T) {
	ledger := newWarehouseTest(t)
	record := registerSerial(t, ledger, "SN-1", "SKU-A")
	if record.State != impl.SerialRegistered || record.LocationID != "" || record.SKU != "SKU-A" {
		t.Fatalf("record = %+v, want registered serial with no location", record)
	}
	if _, err := ledger.RegisterSerial("SN-1", "SKU-A"); !errors.Is(err, impl.ErrSerialExists) {
		t.Fatalf("duplicate serial error = %v, want ErrSerialExists", err)
	}
	if _, err := ledger.RegisterSerial("SN-2", "  "); !errors.Is(err, impl.ErrInvalidSerial) {
		t.Fatalf("blank SKU error = %v, want ErrInvalidSerial", err)
	}
	trace := ledger.Trace("SN-1")
	if len(trace) != 1 || trace[0].Seq != 1 || !trace[0].At.Equal(warehouseBaseTime) {
		t.Fatalf("trace = %+v, want one entry with seq 1 at base time", trace)
	}
}

func TestBindLocationEnforcesCapacity(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	registerSerial(t, ledger, "SN-2", "SKU-A")
	registerSerial(t, ledger, "SN-3", "SKU-B")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	bound := bindLocation(t, ledger, "SN-2", "LOC-A")
	if bound.State != impl.SerialInStock || bound.LocationID != "LOC-A" {
		t.Fatalf("bound record = %+v, want in stock at LOC-A", bound)
	}
	if _, err := ledger.BindLocation("SN-3", "LOC-A"); !errors.Is(err, impl.ErrLocationFull) {
		t.Fatalf("full location error = %v, want ErrLocationFull", err)
	}
	if occupancy := ledger.LocationOccupancy("LOC-A"); len(occupancy) != 2 {
		t.Fatalf("occupancy = %v, want two serials", occupancy)
	}
	bindLocation(t, ledger, "SN-3", "LOC-B")
}

func TestBindLocationRejectsDoubleOccupation(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	if _, err := ledger.BindLocation("SN-1", "LOC-B"); !errors.Is(err, impl.ErrSerialOccupied) {
		t.Fatalf("second binding error = %v, want ErrSerialOccupied", err)
	}
	record, ok := ledger.SerialState("SN-1")
	if !ok || record.LocationID != "LOC-A" {
		t.Fatalf("record after rejected binding = %+v,%v want LOC-A", record, ok)
	}
}

func TestStartMoveBlocksBothEnds(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	move := startMove(t, ledger, "SN-1", "LOC-A", "LOC-B")
	if move.State != impl.MoveOpen || move.FromLocation != "LOC-A" || move.ToLocation != "LOC-B" {
		t.Fatalf("move = %+v, want open LOC-A to LOC-B", move)
	}
	moves := ledger.Moves("SN-1")
	if len(moves) != 1 || moves[0].MoveID != move.MoveID || moves[0].State != impl.MoveOpen {
		t.Fatalf("moves = %+v, want one open pair %q", moves, move.MoveID)
	}
	if _, err := ledger.StartMove("SN-1", "LOC-C", "LOC-D"); !errors.Is(err, impl.ErrMoveInProgress) {
		t.Fatalf("second move error = %v, want ErrMoveInProgress", err)
	}
	record, err := ledger.ConfirmArrival(move.MoveID)
	if err != nil {
		t.Fatalf("ConfirmArrival failed: %v", err)
	}
	if record.State != impl.SerialInStock || record.LocationID != "LOC-B" {
		t.Fatalf("record = %+v, want in stock at LOC-B", record)
	}
	if moves := ledger.Moves("SN-1"); len(moves) != 1 || moves[0].State != impl.MoveArrived {
		t.Fatalf("moves = %+v, want one arrived pair", moves)
	}
}

func TestConfirmArrivalCompletesPair(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	move := startMove(t, ledger, "SN-1", "LOC-A", "LOC-B")
	record, err := ledger.ConfirmArrival(move.MoveID)
	if err != nil {
		t.Fatalf("ConfirmArrival failed: %v", err)
	}
	if record.State != impl.SerialInStock || record.LocationID != "LOC-B" {
		t.Fatalf("record = %+v, want in stock at LOC-B", record)
	}
	moves := ledger.Moves("SN-1")
	if len(moves) != 1 || moves[0].State != impl.MoveArrived || !moves[0].ArrivedAt.Equal(warehouseBaseTime) {
		t.Fatalf("moves = %+v, want one arrived pair at base time", moves)
	}
	if _, err := ledger.BindLocation("SN-1", "LOC-C"); !errors.Is(err, impl.ErrSerialOccupied) {
		t.Fatalf("bind after arrival error = %v, want ErrSerialOccupied", err)
	}
	if trace := ledger.Trace("SN-1"); len(trace) != 4 || trace[3].Seq != 4 {
		t.Fatalf("trace = %+v, want four entries with last seq 4", trace)
	}
}

func TestCancelMoveReturnsToSource(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	move := startMove(t, ledger, "SN-1", "LOC-A", "LOC-B")
	record, err := ledger.CancelMove(move.MoveID)
	if err != nil {
		t.Fatalf("CancelMove failed: %v", err)
	}
	if record.State != impl.SerialInStock || record.LocationID != "LOC-A" {
		t.Fatalf("record = %+v, want back in stock at LOC-A", record)
	}
	moves := ledger.Moves("SN-1")
	if len(moves) != 1 || moves[0].State != impl.MoveCancelled {
		t.Fatalf("moves = %+v, want one cancelled pair", moves)
	}
	if _, err := ledger.CancelMove(move.MoveID); !errors.Is(err, impl.ErrMoveNotOpen) {
		t.Fatalf("second cancel error = %v, want ErrMoveNotOpen", err)
	}
	if _, err := ledger.ConfirmArrival(move.MoveID); !errors.Is(err, impl.ErrMoveNotOpen) {
		t.Fatalf("confirm cancelled error = %v, want ErrMoveNotOpen", err)
	}
}

func TestIssueReceiptSnapshotsFieldsAndShips(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	receipt := issueReceipt(t, ledger, "SN-1", "CUST-9")
	if receipt.State != impl.ReceiptIssued || receipt.SerialNo != "SN-1" || receipt.SKU != "SKU-A" || receipt.LocationID != "LOC-A" || receipt.CustomerID != "CUST-9" {
		t.Fatalf("receipt = %+v, want issued snapshot of SKU-A at LOC-A for CUST-9", receipt)
	}
	record, ok := ledger.SerialState("SN-1")
	if !ok || record.State != impl.SerialShipped || record.LocationID != "" {
		t.Fatalf("record = %+v,%v want shipped without location", record, ok)
	}
	if occupancy := ledger.LocationOccupancy("LOC-A"); len(occupancy) != 0 {
		t.Fatalf("occupancy = %v, want empty after shipment", occupancy)
	}
	stored, ok := ledger.Receipt(receipt.ReceiptID)
	if !ok || stored.SKU != "SKU-A" || !stored.IssuedAt.Equal(warehouseBaseTime) {
		t.Fatalf("stored receipt = %+v,%v", stored, ok)
	}
}

func TestIssueReceiptRequiresInStock(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	move := startMove(t, ledger, "SN-1", "LOC-A", "LOC-B")
	if _, err := ledger.IssueReceipt("SN-1", "CUST-9"); !errors.Is(err, impl.ErrSerialNotInStock) {
		t.Fatalf("in-transit issue error = %v, want ErrSerialNotInStock", err)
	}
	if _, err := ledger.ConfirmArrival(move.MoveID); err != nil {
		t.Fatalf("ConfirmArrival failed: %v", err)
	}
	if _, err := ledger.IssueReceipt("SN-1", "CUST-9"); err != nil {
		t.Fatalf("in-stock issue failed: %v", err)
	}
	if _, err := ledger.IssueReceipt("SN-1", "CUST-9"); !errors.Is(err, impl.ErrSerialNotInStock) {
		t.Fatalf("shipped issue error = %v, want ErrSerialNotInStock", err)
	}
	if _, err := ledger.IssueReceipt("SN-missing", "CUST-9"); !errors.Is(err, impl.ErrSerialNotFound) {
		t.Fatalf("missing serial error = %v, want ErrSerialNotFound", err)
	}
}

func TestSettleReceiptLifecycle(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	receipt := issueReceipt(t, ledger, "SN-1", "CUST-9")
	settled, err := ledger.SettleReceipt(receipt.ReceiptID)
	if err != nil {
		t.Fatalf("SettleReceipt failed: %v", err)
	}
	if settled.State != impl.ReceiptSettled {
		t.Fatalf("receipt state = %q, want settled", settled.State)
	}
	if _, err := ledger.SettleReceipt(receipt.ReceiptID); !errors.Is(err, impl.ErrReceiptState) {
		t.Fatalf("second settle error = %v, want ErrReceiptState", err)
	}
	registerSerial(t, ledger, "SN-2", "SKU-B")
	bindLocation(t, ledger, "SN-2", "LOC-B")
	unsettled := issueReceipt(t, ledger, "SN-2", "CUST-8")
	if _, err := ledger.AcceptReturn(unsettled.ReceiptID, "SN-2"); !errors.Is(err, impl.ErrReceiptNotSettled) {
		t.Fatalf("return on issued receipt error = %v, want ErrReceiptNotSettled", err)
	}
}

func TestAcceptReturnRequiresMatchingReceipt(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	receipt := issueReceipt(t, ledger, "SN-1", "CUST-9")
	if _, err := ledger.SettleReceipt(receipt.ReceiptID); err != nil {
		t.Fatalf("SettleReceipt failed: %v", err)
	}
	if _, err := ledger.AcceptReturn("receipt-missing", "SN-1"); !errors.Is(err, impl.ErrReceiptNotFound) {
		t.Fatalf("missing receipt error = %v, want ErrReceiptNotFound", err)
	}
	if _, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-other"); !errors.Is(err, impl.ErrReceiptMismatch) {
		t.Fatalf("mismatched serial error = %v, want ErrReceiptMismatch", err)
	}
	record, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-1")
	if err != nil {
		t.Fatalf("AcceptReturn failed: %v", err)
	}
	if record.State != impl.SerialReturnInspecting || record.ReceiptID != receipt.ReceiptID {
		t.Fatalf("record = %+v, want return inspection against %q", record, receipt.ReceiptID)
	}
	stored, _ := ledger.Receipt(receipt.ReceiptID)
	if stored.State != impl.ReceiptReturned {
		t.Fatalf("receipt state = %q, want returned", stored.State)
	}
}

func TestReturnBlocksFurtherOutbound(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	receipt := issueReceipt(t, ledger, "SN-1", "CUST-9")
	if _, err := ledger.SettleReceipt(receipt.ReceiptID); err != nil {
		t.Fatalf("SettleReceipt failed: %v", err)
	}
	if _, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-1"); err != nil {
		t.Fatalf("AcceptReturn failed: %v", err)
	}
	if _, err := ledger.IssueReceipt("SN-1", "CUST-7"); !errors.Is(err, impl.ErrSerialNotInStock) {
		t.Fatalf("issue during inspection error = %v, want ErrSerialNotInStock", err)
	}
	if _, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-1"); !errors.Is(err, impl.ErrReceiptReturned) {
		t.Fatalf("second return error = %v, want ErrReceiptReturned", err)
	}
}

func TestTraceIsAppendOnlyAndCopied(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	move := startMove(t, ledger, "SN-1", "LOC-A", "LOC-B")
	if _, err := ledger.ConfirmArrival(move.MoveID); err != nil {
		t.Fatalf("ConfirmArrival failed: %v", err)
	}
	trace := ledger.Trace("SN-1")
	if len(trace) != 4 {
		t.Fatalf("trace length = %d, want 4", len(trace))
	}
	for i, entry := range trace {
		if entry.Seq != i+1 {
			t.Fatalf("trace[%d].Seq = %d, want %d", i, entry.Seq, i+1)
		}
	}
	trace[0].Seq = 99
	trace[0].Reference = "mutated"
	again := ledger.Trace("SN-1")
	if again[0].Seq != 1 || again[0].Reference == "mutated" {
		t.Fatalf("trace changed through returned copy: %+v", again[0])
	}
}

func TestConcurrentStartMoveOnlyOne(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	wg.Add(8)
	for i := 0; i < 8; i++ {
		go func() {
			defer wg.Done()
			if _, err := ledger.StartMove("SN-1", "LOC-A", "LOC-B"); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("concurrent move successes = %d, want 1", successes)
	}
	if moves := ledger.Moves("SN-1"); len(moves) != 1 {
		t.Fatalf("moves = %d, want 1", len(moves))
	}
	record, _ := ledger.SerialState("SN-1")
	if record.State != impl.SerialInTransit {
		t.Fatalf("state = %q, want in transit", record.State)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")
	bindLocation(t, ledger, "SN-1", "LOC-A")
	transit := startMove(t, ledger, "SN-1", "LOC-A", "LOC-B")
	registerSerial(t, ledger, "SN-2", "SKU-B")
	bindLocation(t, ledger, "SN-2", "LOC-C")
	receipt := issueReceipt(t, ledger, "SN-2", "CUST-9")
	if _, err := ledger.SettleReceipt(receipt.ReceiptID); err != nil {
		t.Fatalf("SettleReceipt failed: %v", err)
	}

	payload, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarehouseTest(t)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	first, ok := restored.SerialState("SN-1")
	if !ok || first.State != impl.SerialInTransit {
		t.Fatalf("restored SN-1 = %+v,%v want in transit", first, ok)
	}
	moves := restored.Moves("SN-1")
	if len(moves) != 1 || moves[0].MoveID != transit.MoveID || moves[0].State != impl.MoveOpen {
		t.Fatalf("restored moves = %+v, want open pair %q", moves, transit.MoveID)
	}
	second, ok := restored.SerialState("SN-2")
	if !ok || second.State != impl.SerialShipped {
		t.Fatalf("restored SN-2 = %+v,%v want shipped", second, ok)
	}
	stored, ok := restored.Receipt(receipt.ReceiptID)
	if !ok || stored.State != impl.ReceiptSettled || stored.SKU != "SKU-B" {
		t.Fatalf("restored receipt = %+v,%v want settled SKU-B", stored, ok)
	}
	if trace := restored.Trace("SN-1"); len(trace) != 3 {
		t.Fatalf("restored trace = %d, want 3", len(trace))
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	ledger := newWarehouseTest(t)
	registerSerial(t, ledger, "SN-1", "SKU-A")

	if err := ledger.Restore([]byte("not-a-warehouse-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore malformed error = %v, want ErrBadSnapshot", err)
	}
	record, ok := ledger.SerialState("SN-1")
	if !ok || record.State != impl.SerialRegistered {
		t.Fatalf("ledger damaged by failed restore: %+v,%v", record, ok)
	}
}
