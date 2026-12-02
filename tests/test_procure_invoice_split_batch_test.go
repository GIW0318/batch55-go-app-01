package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-09"
)

var procureTestNow = time.Date(2026, 7, 6, 8, 0, 0, 0, time.UTC)

func newProcureModule() *impl.ProcureInvoiceSplitBatch {
	m := impl.NewProcureInvoiceSplitBatch(impl.SplitBatchConfig{
		WindowHours:                168,
		ThresholdCents:             10000000,
		MaxInvoicesPerBatch:        16,
		MaxBatchesPerPurchaseOrder: 8,
	})
	m.SetNow(procureTestNow)
	return m
}

func testInvoice(supplierID, invoiceNo, purchaseOrder string, amountCents int64, at time.Time) impl.Invoice {
	return impl.Invoice{
		SupplierID:    supplierID,
		InvoiceNo:     invoiceNo,
		PurchaseOrder: purchaseOrder,
		AmountCents:   amountCents,
		Currency:      "CNY",
		ReceivedAt:    at,
	}
}

func mustRegisterInvoice(t *testing.T, m *impl.ProcureInvoiceSplitBatch, inv impl.Invoice) impl.InvoiceRecord {
	t.Helper()
	record, err := m.RegisterInvoice(inv)
	if err != nil {
		t.Fatalf("RegisterInvoice(%s/%s) failed: %v", inv.SupplierID, inv.InvoiceNo, err)
	}
	return record
}

func mustAggregate(t *testing.T, m *impl.ProcureInvoiceSplitBatch, purchaseOrder string, at time.Time) impl.WindowAggregate {
	t.Helper()
	agg, err := m.Aggregate(purchaseOrder, at)
	if err != nil {
		t.Fatalf("Aggregate(%q, %v) failed: %v", purchaseOrder, at, err)
	}
	return agg
}

func mustDecide(t *testing.T, m *impl.ProcureInvoiceSplitBatch, purchaseOrder string, at time.Time) impl.Decision {
	t.Helper()
	decision, err := m.Decide(purchaseOrder, at)
	if err != nil {
		t.Fatalf("Decide(%q, %v) failed: %v", purchaseOrder, at, err)
	}
	return decision
}

func TestRegisterInvoiceValidation(t *testing.T) {
	m := newProcureModule()
	inv := testInvoice("SUP-1", "INV-1", "PO-1", 4000000, procureTestNow)
	record := mustRegisterInvoice(t, m, inv)
	if record.Status != impl.InvoiceStatusRegistered || record.InvoiceNo != "INV-1" {
		t.Fatalf("registered invoice = %+v, want registered INV-1", record)
	}
	if record.BatchID != "" {
		t.Fatalf("registered invoice batch = %q, want empty", record.BatchID)
	}
	got, ok := m.LookupInvoice("SUP-1", "INV-1")
	if !ok || got.AmountCents != 4000000 || !got.ReceivedAt.Equal(procureTestNow) {
		t.Fatalf("LookupInvoice = %+v ok=%v, want INV-1", got, ok)
	}

	bad := []impl.Invoice{
		testInvoice("  ", "INV-X", "PO-1", 100, procureTestNow),
		testInvoice("SUP-1", "  ", "PO-1", 100, procureTestNow),
		testInvoice("SUP-1", "INV-X", "  ", 100, procureTestNow),
		testInvoice("SUP-1", "INV-X", "PO-1", 0, procureTestNow),
		testInvoice("SUP-1", "INV-X", "PO-1", -5, procureTestNow),
		testInvoice("SUP-1", "INV-X", "PO-1", 100, time.Time{}),
	}
	for _, candidate := range bad {
		if _, err := m.RegisterInvoice(candidate); !errors.Is(err, impl.ErrInvalidInvoice) {
			t.Fatalf("RegisterInvoice(%+v) error = %v, want ErrInvalidInvoice", candidate, err)
		}
	}
	if _, err := m.Aggregate("  ", procureTestNow); !errors.Is(err, impl.ErrInvalidPurchaseOrder) {
		t.Fatalf("Aggregate(blank) error = %v, want ErrInvalidPurchaseOrder", err)
	}
}

func TestDuplicateInvoiceRejectedWithoutAccumulation(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 4000000, procureTestNow))

	if _, err := m.RegisterInvoice(testInvoice("SUP-1", "INV-1", "PO-1", 9000000, procureTestNow)); !errors.Is(err, impl.ErrDuplicateInvoice) {
		t.Fatalf("duplicate invoice error = %v, want ErrDuplicateInvoice", err)
	}
	agg := mustAggregate(t, m, "PO-1", procureTestNow)
	if agg.InvoiceCount != 1 || agg.NetCents != 4000000 {
		t.Fatalf("aggregate after duplicate = %+v, want one invoice at 4000000", agg)
	}
	record, _ := m.LookupInvoice("SUP-1", "INV-1")
	if record.AmountCents != 4000000 {
		t.Fatalf("duplicate registration overwrote amount to %d", record.AmountCents)
	}
}

func TestAggregateSubtractsCreditNotes(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 10000000, procureTestNow))
	credit, err := m.RegisterCreditNote(impl.CreditNote{
		SupplierID:    "SUP-1",
		NoteNo:        "CN-1",
		PurchaseOrder: "PO-1",
		AmountCents:   3000000,
		Currency:      "CNY",
		ReceivedAt:    procureTestNow.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("RegisterCreditNote failed: %v", err)
	}
	if credit.Status != impl.CreditStatusApplied {
		t.Fatalf("credit status = %q, want applied", credit.Status)
	}
	agg := mustAggregate(t, m, "PO-1", procureTestNow.Add(time.Hour))
	if agg.InvoiceTotalCents != 10000000 || agg.CreditTotalCents != 3000000 || agg.NetCents != 7000000 {
		t.Fatalf("aggregate with credit = %+v, want 10000000-3000000=7000000", agg)
	}
	if agg.InvoiceCount != 1 || agg.CreditCount != 1 {
		t.Fatalf("aggregate counts = %d/%d, want 1/1", agg.InvoiceCount, agg.CreditCount)
	}
	if !agg.WindowEnd.Equal(procureTestNow.Add(time.Hour)) {
		t.Fatalf("window end = %v, want evaluation time", agg.WindowEnd)
	}
	if !agg.WindowStart.Equal(procureTestNow.Add(-167 * time.Hour)) {
		t.Fatalf("window start = %v, want 167 hours before evaluation", agg.WindowStart)
	}
}

func TestWindowBoundariesAreInclusive(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 4000000, procureTestNow))
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-2", "PO-1", 4000000, procureTestNow.Add(168*time.Hour)))
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-3", "PO-1", 4000000, procureTestNow.Add(168*time.Hour+time.Nanosecond)))

	atStart := mustAggregate(t, m, "PO-1", procureTestNow.Add(168*time.Hour))
	if atStart.InvoiceCount != 2 || atStart.NetCents != 8000000 {
		t.Fatalf("aggregate at exact window end = %+v, want two invoices", atStart)
	}
	atNext := mustAggregate(t, m, "PO-1", procureTestNow.Add(168*time.Hour+time.Nanosecond))
	if atNext.InvoiceCount != 2 || atNext.NetCents != 8000000 {
		t.Fatalf("aggregate one nanosecond later = %+v, want the later two invoices", atNext)
	}
}

func TestExactThresholdTriggersMergeBatch(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 4000000, procureTestNow))
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-2", "PO-1", 4000000, procureTestNow.Add(time.Hour)))
	first := mustDecide(t, m, "PO-1", procureTestNow.Add(time.Hour))
	if first.Triggered {
		t.Fatalf("decision at 8000000 = %+v, want below threshold", first)
	}
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-3", "PO-1", 2000000, procureTestNow.Add(2*time.Hour)))

	decision := mustDecide(t, m, "PO-1", procureTestNow.Add(2*time.Hour))
	if !decision.Triggered || decision.NetCents != 10000000 {
		t.Fatalf("decision at threshold = %+v, want triggered at exactly 10000000", decision)
	}
	if decision.BatchID == "" {
		t.Fatal("triggered decision has empty batch identifier")
	}
	batch, ok := m.BatchFor("PO-1")
	if !ok || batch.BatchID != decision.BatchID || batch.State != impl.BatchOpen {
		t.Fatalf("BatchFor = %+v ok=%v, want open batch %q", batch, ok, decision.BatchID)
	}
	invoices := m.BatchInvoices(batch.BatchID)
	if len(invoices) != 3 || invoices[0] != "INV-1" || invoices[1] != "INV-2" || invoices[2] != "INV-3" {
		t.Fatalf("batch invoices = %v, want INV-1 INV-2 INV-3", invoices)
	}
	for _, no := range []string{"INV-1", "INV-2", "INV-3"} {
		record, ok := m.LookupInvoice("SUP-1", no)
		if !ok || record.Status != impl.InvoiceStatusMerged || record.BatchID != batch.BatchID {
			t.Fatalf("invoice %s = %+v ok=%v, want merged into %s", no, record, ok, batch.BatchID)
		}
	}
}

func TestBelowThresholdKeepsInvoicesUnmerged(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 4000000, procureTestNow))
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-2", "PO-1", 4000000, procureTestNow.Add(time.Hour)))
	decision := mustDecide(t, m, "PO-1", procureTestNow.Add(time.Hour))
	if decision.Triggered || decision.BatchID != "" {
		t.Fatalf("decision below threshold = %+v, want untriggered without batch", decision)
	}
	if _, ok := m.BatchFor("PO-1"); ok {
		t.Fatal("open batch exists below the threshold")
	}
	record, _ := m.LookupInvoice("SUP-1", "INV-2")
	if record.Status != impl.InvoiceStatusRegistered || record.BatchID != "" {
		t.Fatalf("invoice status = %+v, want registered without batch", record)
	}
}

func TestClosedBatchDoesNotAbsorbLaterInvoices(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 10000000, procureTestNow))
	oldBatch, ok := m.BatchFor("PO-1")
	if !ok {
		t.Fatal("no open batch after threshold-crossing invoice")
	}
	closed, err := m.CloseBatch(oldBatch.BatchID, procureTestNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("CloseBatch failed: %v", err)
	}
	if closed.State != impl.BatchClosed {
		t.Fatalf("closed batch = %+v, want closed", closed)
	}

	later := procureTestNow.Add(200 * time.Hour)
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-2", "PO-1", 10000000, later))
	newBatch, ok := m.BatchFor("PO-1")
	if !ok || newBatch.BatchID == oldBatch.BatchID {
		t.Fatalf("new open batch = %+v ok=%v, want a fresh batch", newBatch, ok)
	}
	if invoices := m.BatchInvoices(newBatch.BatchID); len(invoices) != 1 || invoices[0] != "INV-2" {
		t.Fatalf("new batch invoices = %v, want only INV-2", invoices)
	}
	old, ok := m.BatchFor("PO-1")
	if !ok || old.BatchID != newBatch.BatchID {
		t.Fatalf("BatchFor after new batch = %+v ok=%v, want %s", old, ok, newBatch.BatchID)
	}
	if batches := m.Batches("PO-1"); len(batches) != 2 {
		t.Fatalf("batch list = %v, want two batches", batches)
	}
	oldRecord, _ := m.LookupInvoice("SUP-1", "INV-1")
	if oldRecord.BatchID != oldBatch.BatchID {
		t.Fatalf("old invoice moved to batch %q, want %q", oldRecord.BatchID, oldBatch.BatchID)
	}
}

func TestCreditNoteCanLowerNetBelowThreshold(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 10000000, procureTestNow))
	batch, ok := m.BatchFor("PO-1")
	if !ok || batch.State != impl.BatchOpen {
		t.Fatalf("batch after trigger = %+v ok=%v, want open", batch, ok)
	}
	if _, err := m.RegisterCreditNote(impl.CreditNote{
		SupplierID:    "SUP-1",
		NoteNo:        "CN-1",
		PurchaseOrder: "PO-1",
		AmountCents:   3000000,
		Currency:      "CNY",
		ReceivedAt:    procureTestNow.Add(time.Hour),
	}); err != nil {
		t.Fatalf("RegisterCreditNote failed: %v", err)
	}
	decision := mustDecide(t, m, "PO-1", procureTestNow.Add(time.Hour))
	if decision.Triggered || decision.NetCents != 7000000 {
		t.Fatalf("decision after credit = %+v, want untriggered at 7000000", decision)
	}
	closed, err := m.CloseBatch(batch.BatchID, procureTestNow.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CloseBatch after credit failed: %v", err)
	}
	if closed.State != impl.BatchClosed {
		t.Fatalf("batch after close = %+v, want closed", closed)
	}
}

func TestCloseBatchIsIdempotent(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 10000000, procureTestNow))
	batch, ok := m.BatchFor("PO-1")
	if !ok {
		t.Fatal("no open batch to close")
	}
	first, err := m.CloseBatch(batch.BatchID, procureTestNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("first CloseBatch failed: %v", err)
	}
	second, err := m.CloseBatch(batch.BatchID, procureTestNow.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("second CloseBatch failed: %v", err)
	}
	if second.State != impl.BatchClosed || second.BatchID != first.BatchID {
		t.Fatalf("second close = %+v, want same closed batch %q", second, first.BatchID)
	}
	if len(second.InvoiceNos) != 1 || second.InvoiceNos[0] != "INV-1" {
		t.Fatalf("closed invoice list = %v, want [INV-1]", second.InvoiceNos)
	}
	if _, err := m.CloseBatch("missing-batch", procureTestNow); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("close unknown batch error = %v, want ErrBatchNotFound", err)
	}
}

func TestInvoicesOutsideWindowAreNotMerged(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 6000000, procureTestNow))
	second := procureTestNow.Add(200 * time.Hour)
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-2", "PO-1", 6000000, second))
	third := second.Add(time.Hour)
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-3", "PO-1", 4000000, third))

	batch, ok := m.BatchFor("PO-1")
	if !ok {
		t.Fatal("no batch after the second window crossed the threshold")
	}
	invoices := m.BatchInvoices(batch.BatchID)
	if len(invoices) != 2 || invoices[0] != "INV-2" || invoices[1] != "INV-3" {
		t.Fatalf("batch invoices = %v, want INV-2 and INV-3 only", invoices)
	}
	old, _ := m.LookupInvoice("SUP-1", "INV-1")
	if old.Status == impl.InvoiceStatusMerged || old.BatchID != "" {
		t.Fatalf("out-of-window invoice = %+v, want unmerged", old)
	}
}

func TestAggregateForUnknownPurchaseOrder(t *testing.T) {
	m := newProcureModule()
	agg, err := m.Aggregate("PO-MISSING", procureTestNow)
	if err != nil {
		t.Fatalf("Aggregate(unknown) failed: %v", err)
	}
	if agg.PurchaseOrder != "PO-MISSING" || agg.InvoiceCount != 0 || agg.CreditCount != 0 || agg.NetCents != 0 {
		t.Fatalf("unknown aggregate = %+v, want empty totals", agg)
	}
	if !agg.WindowEnd.Equal(procureTestNow) || !agg.WindowStart.Equal(procureTestNow.Add(-168*time.Hour)) {
		t.Fatalf("unknown aggregate window = %v..%v, want 168 hours", agg.WindowStart, agg.WindowEnd)
	}
	decision := mustDecide(t, m, "PO-MISSING", procureTestNow)
	if decision.Triggered || decision.BatchID != "" {
		t.Fatalf("unknown decision = %+v, want untriggered", decision)
	}
}

func TestOpenBatchRequiresThresholdAndIsIdempotent(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 4000000, procureTestNow))
	if _, err := m.OpenBatch("PO-1", procureTestNow); !errors.Is(err, impl.ErrThresholdNotMet) {
		t.Fatalf("OpenBatch below threshold error = %v, want ErrThresholdNotMet", err)
	}
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-2", "PO-1", 6000000, procureTestNow.Add(time.Hour)))
	first, err := m.OpenBatch("PO-1", procureTestNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("OpenBatch at threshold failed: %v", err)
	}
	second, err := m.OpenBatch("PO-1", procureTestNow.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("second OpenBatch failed: %v", err)
	}
	if first.BatchID == "" || second.BatchID != first.BatchID {
		t.Fatalf("batch identifiers = %q and %q, want one stable open batch", first.BatchID, second.BatchID)
	}
	if batches := m.Batches("PO-1"); len(batches) != 1 {
		t.Fatalf("batch list = %v, want a single batch", batches)
	}
}

func TestDuplicateCreditNoteRejected(t *testing.T) {
	m := newProcureModule()
	note := impl.CreditNote{
		SupplierID:    "SUP-1",
		NoteNo:        "CN-1",
		PurchaseOrder: "PO-1",
		AmountCents:   3000000,
		Currency:      "CNY",
		ReceivedAt:    procureTestNow,
	}
	if _, err := m.RegisterCreditNote(note); err != nil {
		t.Fatalf("RegisterCreditNote failed: %v", err)
	}
	duplicate := note
	duplicate.AmountCents = 9000000
	if _, err := m.RegisterCreditNote(duplicate); !errors.Is(err, impl.ErrDuplicateCreditNote) {
		t.Fatalf("duplicate credit error = %v, want ErrDuplicateCreditNote", err)
	}
	agg := mustAggregate(t, m, "PO-1", procureTestNow)
	if agg.CreditCount != 1 || agg.CreditTotalCents != 3000000 {
		t.Fatalf("aggregate after duplicate credit = %+v, want one credit at 3000000", agg)
	}
	if _, err := m.RegisterCreditNote(impl.CreditNote{SupplierID: "SUP-1", NoteNo: "CN-2", PurchaseOrder: "PO-1"}); !errors.Is(err, impl.ErrInvalidCreditNote) {
		t.Fatalf("invalid credit error = %v, want ErrInvalidCreditNote", err)
	}
	if got, ok := m.LookupCreditNote("SUP-1", "CN-1"); !ok || got.AmountCents != 3000000 {
		t.Fatalf("LookupCreditNote = %+v ok=%v, want CN-1", got, ok)
	}
}

func TestSnapshotRestoreKeepsLedgerAndBatch(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 4000000, procureTestNow))
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-2", "PO-1", 4000000, procureTestNow.Add(time.Hour)))
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-3", "PO-1", 2000000, procureTestNow.Add(2*time.Hour)))
	if _, err := m.RegisterCreditNote(impl.CreditNote{
		SupplierID:    "SUP-1",
		NoteNo:        "CN-1",
		PurchaseOrder: "PO-1",
		AmountCents:   1000000,
		Currency:      "CNY",
		ReceivedAt:    procureTestNow.Add(3 * time.Hour),
	}); err != nil {
		t.Fatalf("RegisterCreditNote failed: %v", err)
	}
	batch, ok := m.BatchFor("PO-1")
	if !ok {
		t.Fatal("no open batch before snapshot")
	}

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newProcureModule()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	agg := mustAggregate(t, restored, "PO-1", procureTestNow.Add(3*time.Hour))
	if agg.InvoiceCount != 3 || agg.CreditCount != 1 || agg.NetCents != 9000000 {
		t.Fatalf("restored aggregate = %+v, want 3 invoices, 1 credit, net 9000000", agg)
	}
	restoredBatch, ok := restored.BatchFor("PO-1")
	if !ok || restoredBatch.BatchID != batch.BatchID || len(restoredBatch.InvoiceNos) != 3 {
		t.Fatalf("restored batch = %+v ok=%v, want %q with three invoices", restoredBatch, ok, batch.BatchID)
	}
	if _, err := restored.RegisterInvoice(testInvoice("SUP-1", "INV-1", "PO-1", 1, procureTestNow)); !errors.Is(err, impl.ErrDuplicateInvoice) {
		t.Fatalf("duplicate after restore error = %v, want ErrDuplicateInvoice", err)
	}
	if _, err := restored.CloseBatch(batch.BatchID, procureTestNow.Add(4*time.Hour)); err != nil {
		t.Fatalf("CloseBatch after restore failed: %v", err)
	}
}

func TestMalformedSnapshotKeepsLedger(t *testing.T) {
	m := newProcureModule()
	mustRegisterInvoice(t, m, testInvoice("SUP-1", "INV-1", "PO-1", 10000000, procureTestNow))
	batch, ok := m.BatchFor("PO-1")
	if !ok {
		t.Fatal("no open batch before malformed restore")
	}
	if err := m.Restore([]byte(`{"invoices":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore(malformed) error = %v, want ErrBadSnapshot", err)
	}
	agg := mustAggregate(t, m, "PO-1", procureTestNow)
	if agg.InvoiceCount != 1 || agg.NetCents != 10000000 {
		t.Fatalf("aggregate after malformed restore = %+v, want unchanged", agg)
	}
	current, ok := m.BatchFor("PO-1")
	if !ok || current.BatchID != batch.BatchID {
		t.Fatalf("batch after malformed restore = %+v ok=%v, want %q", current, ok, batch.BatchID)
	}
}
