package task

import (
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-03"
)

func newExtraLedger(t *testing.T, capacity int) *impl.WarehouseSerialLifecycle {
	t.Helper()
	now, err := time.Parse(time.RFC3339, "2026-11-03T08:00:00Z")
	if err != nil {
		t.Fatal(err)
	}
	ledger := impl.NewWarehouseSerialLifecycle(impl.WarehouseConfig{LocationCapacity: capacity})
	ledger.SetNow(now)
	if got := ledger.Config().LocationCapacity; got != capacity {
		t.Fatalf("Config().LocationCapacity = %d, want %d", got, capacity)
	}
	return ledger
}

func mustExtraRegister(t *testing.T, ledger *impl.WarehouseSerialLifecycle, serialNo, sku string) impl.SerialRecord {
	t.Helper()
	record, err := ledger.RegisterSerial(serialNo, sku)
	if err != nil {
		t.Fatalf("RegisterSerial(%q) failed: %v", serialNo, err)
	}
	return record
}

func mustExtraBind(t *testing.T, ledger *impl.WarehouseSerialLifecycle, serialNo, locationID string) impl.SerialRecord {
	t.Helper()
	record, err := ledger.BindLocation(serialNo, locationID)
	if err != nil {
		t.Fatalf("BindLocation(%q,%q) failed: %v", serialNo, locationID, err)
	}
	return record
}

func mustExtraIssue(t *testing.T, ledger *impl.WarehouseSerialLifecycle, serialNo, customerID string) impl.OutboundReceipt {
	t.Helper()
	receipt, err := ledger.IssueReceipt(serialNo, customerID)
	if err != nil {
		t.Fatalf("IssueReceipt(%q) failed: %v", serialNo, err)
	}
	return receipt
}

func mustExtraSettle(t *testing.T, ledger *impl.WarehouseSerialLifecycle, receiptID string) impl.OutboundReceipt {
	t.Helper()
	receipt, err := ledger.SettleReceipt(receiptID)
	if err != nil {
		t.Fatalf("SettleReceipt(%q) failed: %v", receiptID, err)
	}
	return receipt
}

// TestExtraCompleteReturnRestocksSameSerial verifies repair re-entry keeps the
// original serial and that the same identity can ship again under a new receipt.
func TestExtraCompleteReturnRestocksSameSerial(t *testing.T) {
	ledger := newExtraLedger(t, 4)
	mustExtraRegister(t, ledger, "SN-R1", "SKU-R")
	mustExtraBind(t, ledger, "SN-R1", "LOC-A")
	original := mustExtraIssue(t, ledger, "SN-R1", "CUST-1")
	mustExtraSettle(t, ledger, original.ReceiptID)
	if _, err := ledger.AcceptReturn(original.ReceiptID, "SN-R1"); err != nil {
		t.Fatalf("AcceptReturn failed: %v", err)
	}
	record, err := ledger.CompleteReturn("SN-R1", "LOC-C", false)
	if err != nil {
		t.Fatalf("CompleteReturn restock failed: %v", err)
	}
	if record.State != impl.SerialInStock || record.LocationID != "LOC-C" {
		t.Fatalf("restocked record = %+v, want in_stock at LOC-C", record)
	}
	if occupancy := ledger.LocationOccupancy("LOC-C"); len(occupancy) != 1 || occupancy[0] != "SN-R1" {
		t.Fatalf("LOC-C occupancy = %v, want [SN-R1]", occupancy)
	}

	reissued := mustExtraIssue(t, ledger, "SN-R1", "CUST-2")
	if reissued.ReceiptID == original.ReceiptID {
		t.Fatalf("re-issue reused original receipt id %q", reissued.ReceiptID)
	}
	if reissued.SKU != "SKU-R" || reissued.LocationID != "LOC-C" || reissued.CustomerID != "CUST-2" {
		t.Fatalf("new receipt snapshot = %+v", reissued)
	}
	stored, ok := ledger.Receipt(original.ReceiptID)
	if !ok || stored.State != impl.ReceiptReturned || stored.CustomerID != "CUST-1" || stored.LocationID != "LOC-A" {
		t.Fatalf("original receipt rewritten: %+v ok=%v", stored, ok)
	}

	var linked bool
	for _, entry := range ledger.Trace("SN-R1") {
		if entry.Action == "return_accepted" && entry.Reference == original.ReceiptID && entry.FromLocation == "LOC-A" {
			linked = true
		}
	}
	if !linked {
		t.Fatalf("trace missing return_accepted linked to original receipt %q", original.ReceiptID)
	}
}

// TestExtraCompleteReturnScrap marks the serial scrapped and blocks further outbound.
func TestExtraCompleteReturnScrap(t *testing.T) {
	ledger := newExtraLedger(t, 2)
	mustExtraRegister(t, ledger, "SN-S1", "SKU-S")
	mustExtraBind(t, ledger, "SN-S1", "LOC-A")
	receipt := mustExtraIssue(t, ledger, "SN-S1", "CUST-9")
	mustExtraSettle(t, ledger, receipt.ReceiptID)
	if _, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-S1"); err != nil {
		t.Fatalf("AcceptReturn failed: %v", err)
	}
	record, err := ledger.CompleteReturn("SN-S1", "", true)
	if err != nil {
		t.Fatalf("CompleteReturn scrap failed: %v", err)
	}
	if record.State != impl.SerialScrapped || record.LocationID != "" {
		t.Fatalf("scrapped record = %+v, want scrapped without location", record)
	}
	if _, err := ledger.IssueReceipt("SN-S1", "CUST-X"); !errors.Is(err, impl.ErrSerialNotInStock) {
		t.Fatalf("issue scrapped serial error = %v, want ErrSerialNotInStock", err)
	}
	if occupancy := ledger.LocationOccupancy("LOC-A"); len(occupancy) != 0 {
		t.Fatalf("LOC-A occupancy after scrap = %v, want empty", occupancy)
	}
	if _, err := ledger.CompleteReturn("SN-S1", "LOC-C", false); err == nil {
		t.Fatal("second CompleteReturn after scrap succeeded, want conflict error")
	}
}

// TestExtraIncidentWrongReturnNeverMatchesReceipt reproduces the handover
// complaint: the returned serial is not the one recorded on the original credential.
func TestExtraIncidentWrongReturnNeverMatchesReceipt(t *testing.T) {
	ledger := newExtraLedger(t, 2)
	mustExtraRegister(t, ledger, "SN-GENUINE", "SKU-X")
	mustExtraBind(t, ledger, "SN-GENUINE", "LOC-A")
	move, err := ledger.StartMove("SN-GENUINE", "LOC-A", "LOC-B")
	if err != nil {
		t.Fatalf("StartMove failed: %v", err)
	}
	if _, err := ledger.ConfirmArrival(move.MoveID); err != nil {
		t.Fatalf("ConfirmArrival failed: %v", err)
	}
	receipt := mustExtraIssue(t, ledger, "SN-GENUINE", "CUST-COMPLAINT")
	mustExtraSettle(t, ledger, receipt.ReceiptID)

	if _, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-IMPOSTOR"); !errors.Is(err, impl.ErrReceiptMismatch) {
		t.Fatalf("wrong return error = %v, want ErrReceiptMismatch", err)
	}
	stored, _ := ledger.Receipt(receipt.ReceiptID)
	if stored.State != impl.ReceiptSettled {
		t.Fatalf("receipt state after mismatch = %q, want settled", stored.State)
	}
	genuine, _ := ledger.SerialState("SN-GENUINE")
	if genuine.State != impl.SerialShipped {
		t.Fatalf("genuine state after mismatch = %q, want shipped", genuine.State)
	}

	record, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-GENUINE")
	if err != nil {
		t.Fatalf("correct AcceptReturn failed: %v", err)
	}
	if record.State != impl.SerialReturnInspecting || record.ReceiptID != receipt.ReceiptID {
		t.Fatalf("correct return record = %+v", record)
	}
}

// TestExtraTransitBelongsToNeitherEnd verifies the single-occupancy invariant:
// an in-transit serial appears in neither source nor destination occupancy.
func TestExtraTransitBelongsToNeitherEnd(t *testing.T) {
	ledger := newExtraLedger(t, 2)
	mustExtraRegister(t, ledger, "SN-T1", "SKU-T")
	mustExtraBind(t, ledger, "SN-T1", "LOC-A")
	move, err := ledger.StartMove("SN-T1", "LOC-A", "LOC-B")
	if err != nil {
		t.Fatalf("StartMove failed: %v", err)
	}
	if occupancy := ledger.LocationOccupancy("LOC-A"); len(occupancy) != 0 {
		t.Fatalf("LOC-A occupied during transit: %v", occupancy)
	}
	if occupancy := ledger.LocationOccupancy("LOC-B"); len(occupancy) != 0 {
		t.Fatalf("LOC-B occupied during transit: %v", occupancy)
	}
	if _, err := ledger.BindLocation("SN-T1", "LOC-A"); !errors.Is(err, impl.ErrSerialInTransit) {
		t.Fatalf("bind source during transit error = %v, want ErrSerialInTransit", err)
	}
	if _, err := ledger.BindLocation("SN-T1", "LOC-B"); !errors.Is(err, impl.ErrSerialInTransit) {
		t.Fatalf("bind destination during transit error = %v, want ErrSerialInTransit", err)
	}
	if _, err := ledger.StartMove("SN-T1", "LOC-A", "LOC-B"); !errors.Is(err, impl.ErrMoveInProgress) {
		t.Fatalf("duplicate move error = %v, want ErrMoveInProgress", err)
	}
	if _, err := ledger.ConfirmArrival(move.MoveID); err != nil {
		t.Fatalf("ConfirmArrival failed: %v", err)
	}
	if occupancy := ledger.LocationOccupancy("LOC-A"); len(occupancy) != 0 {
		t.Fatalf("LOC-A still occupied after arrival: %v", occupancy)
	}
	if occupancy := ledger.LocationOccupancy("LOC-B"); len(occupancy) != 1 || occupancy[0] != "SN-T1" {
		t.Fatalf("LOC-B occupancy after arrival = %v, want [SN-T1]", occupancy)
	}
}

// TestExtraCapacityHardCapOnReturn checks the capacity hard top on the return path.
func TestExtraCapacityHardCapOnReturn(t *testing.T) {
	ledger := newExtraLedger(t, 1)
	mustExtraRegister(t, ledger, "SN-A", "SKU")
	mustExtraBind(t, ledger, "SN-A", "LOC-D")
	move, err := ledger.StartMove("SN-A", "LOC-D", "LOC-E")
	if err != nil {
		t.Fatalf("StartMove into empty cap-1 location failed: %v", err)
	}
	if _, err := ledger.ConfirmArrival(move.MoveID); err != nil {
		t.Fatalf("ConfirmArrival failed: %v", err)
	}

	mustExtraRegister(t, ledger, "SN-B", "SKU")
	mustExtraBind(t, ledger, "SN-B", "LOC-F")
	receipt := mustExtraIssue(t, ledger, "SN-B", "C")
	mustExtraSettle(t, ledger, receipt.ReceiptID)
	if _, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-B"); err != nil {
		t.Fatalf("AcceptReturn SN-B failed: %v", err)
	}
	if _, err := ledger.CompleteReturn("SN-B", "LOC-E", false); !errors.Is(err, impl.ErrLocationFull) {
		t.Fatalf("return into full LOC-E error = %v, want ErrLocationFull", err)
	}
}

// TestExtraSnapshotRoundTripWithReturnFlow restores a ledger that completed a return.
func TestExtraSnapshotRoundTripWithReturnFlow(t *testing.T) {
	ledger := newExtraLedger(t, 3)
	mustExtraRegister(t, ledger, "SN-X", "SKU-X")
	mustExtraBind(t, ledger, "SN-X", "LOC-A")
	move, err := ledger.StartMove("SN-X", "LOC-A", "LOC-B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.ConfirmArrival(move.MoveID); err != nil {
		t.Fatal(err)
	}
	receipt := mustExtraIssue(t, ledger, "SN-X", "CUST-Z")
	mustExtraSettle(t, ledger, receipt.ReceiptID)
	if _, err := ledger.AcceptReturn(receipt.ReceiptID, "SN-X"); err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.CompleteReturn("SN-X", "LOC-C", false); err != nil {
		t.Fatal(err)
	}

	payload, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newExtraLedger(t, 9)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	record, ok := restored.SerialState("SN-X")
	if !ok || record.State != impl.SerialInStock || record.LocationID != "LOC-C" {
		t.Fatalf("restored SN-X = %+v,%v, want in_stock at LOC-C", record, ok)
	}
	if restored.Config().LocationCapacity != 3 {
		t.Fatalf("restored capacity = %d, want 3", restored.Config().LocationCapacity)
	}
	if occupancy := restored.LocationOccupancy("LOC-C"); len(occupancy) != 1 || occupancy[0] != "SN-X" {
		t.Fatalf("restored LOC-C occupancy = %v", occupancy)
	}
	moves := restored.Moves("SN-X")
	if len(moves) != 1 || moves[0].MoveID != move.MoveID || moves[0].State != impl.MoveArrived {
		t.Fatalf("restored moves = %+v", moves)
	}
	stored, ok := restored.Receipt(receipt.ReceiptID)
	if !ok || stored.State != impl.ReceiptReturned {
		t.Fatalf("restored receipt = %+v,%v", stored, ok)
	}
	if trace := restored.Trace("SN-X"); len(trace) != 8 {
		t.Fatalf("restored trace length = %d, want 8: %+v", len(trace), trace)
	}
}

// TestExtraCorruptSnapshotVariantsKeepLedger proves failed restore never rewrites
// the live books.
func TestExtraCorruptSnapshotVariantsKeepLedger(t *testing.T) {
	ledger := newExtraLedger(t, 2)
	mustExtraRegister(t, ledger, "SN-KEEP", "SKU-K")

	inconsistent := []byte(`{"version":1,"serials":{"SN-KEEP":{"SerialNo":"SN-KEEP","State":"in_stock","LocationID":"LOC-X"}}}`)
	if err := ledger.Restore(inconsistent); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("inconsistent snapshot error = %v, want ErrBadSnapshot", err)
	}
	if err := ledger.Restore([]byte(`{"version":99}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("unknown version error = %v, want ErrBadSnapshot", err)
	}
	if err := ledger.Restore([]byte(`{truncated`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("truncated payload error = %v, want ErrBadSnapshot", err)
	}
	record, ok := ledger.SerialState("SN-KEEP")
	if !ok || record.State != impl.SerialRegistered {
		t.Fatalf("ledger damaged by failed restore: %+v,%v", record, ok)
	}
}

// TestExtraConcurrentBindSameLocationCapacity proves the critical section enforces
// the per-location hard cap under concurrent allocation.
func TestExtraConcurrentBindSameLocationCapacity(t *testing.T) {
	ledger := newExtraLedger(t, 1)
	for i := 0; i < 16; i++ {
		mustExtraRegister(t, ledger, "SN-C"+strconv.Itoa(i), "SKU-C")
	}
	var wg sync.WaitGroup
	var mutex sync.Mutex
	bound := 0
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if _, err := ledger.BindLocation("SN-C"+strconv.Itoa(index), "LOC-SHARED"); err == nil {
				mutex.Lock()
				bound++
				mutex.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if bound != 1 {
		t.Fatalf("concurrent binds succeeded = %d, want exactly 1 under cap 1", bound)
	}
	if occupancy := ledger.LocationOccupancy("LOC-SHARED"); len(occupancy) != 1 {
		t.Fatalf("shared occupancy = %v, want exactly one serial", occupancy)
	}
}
