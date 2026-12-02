package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-finance-10"
)

func newFinanceLedger(t *testing.T) *impl.FinanceArWriteoff {
	t.Helper()
	f := impl.NewFinanceArWriteoff()
	err := f.Configure(180, []impl.AgingRule{
		{Label: "1-90", MinDays: 1, MaxDays: 90, RateBasisPoints: 100},
		{Label: "91-180", MinDays: 91, MaxDays: 180, RateBasisPoints: 500},
		{Label: "181-365", MinDays: 181, MaxDays: 365, RateBasisPoints: 2000},
		{Label: "366+", MinDays: 366, MaxDays: 0, RateBasisPoints: 5000},
	})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	return f
}

func registerFinanceReceivable(t *testing.T, f *impl.FinanceArWriteoff, r impl.Receivable) *impl.Receivable {
	t.Helper()
	got, err := f.RegisterReceivable(r)
	if err != nil {
		t.Fatalf("RegisterReceivable(%q): %v", r.ID, err)
	}
	return got
}

func findAgingBucket(t *testing.T, buckets []impl.AgingBucket, label string) impl.AgingBucket {
	t.Helper()
	for _, bucket := range buckets {
		if bucket.Label == label {
			return bucket
		}
	}
	t.Fatalf("aging bucket %q not found in %+v", label, buckets)
	return impl.AgingBucket{}
}

func TestConfigureRejectsOverlappingRules(t *testing.T) {
	f := impl.NewFinanceArWriteoff()
	err := f.Configure(180, []impl.AgingRule{
		{Label: "a", MinDays: 1, MaxDays: 90, RateBasisPoints: 100},
		{Label: "b", MinDays: 90, MaxDays: 180, RateBasisPoints: 500},
	})
	if !errors.Is(err, impl.ErrInvalidRules) {
		t.Fatalf("Configure overlapping error = %v, want ErrInvalidRules", err)
	}
}

func TestRegisterReceivableStartsOpen(t *testing.T) {
	f := newFinanceLedger(t)
	r := registerFinanceReceivable(t, f, impl.Receivable{
		ID:          "ar-1",
		CustomerID:  "cust-1",
		InvoiceNo:   "INV-1",
		AmountCents: 10000,
		DueDay:      100,
	})
	if r.Status != impl.ArOpen {
		t.Fatalf("status = %q, want %q", r.Status, impl.ArOpen)
	}
	if r.AmountCents != 10000 || r.RemainingCents != 10000 {
		t.Fatalf("amounts = %d/%d, want 10000/10000", r.AmountCents, r.RemainingCents)
	}
	stored, err := f.Receivable("ar-1")
	if err != nil {
		t.Fatalf("Receivable: %v", err)
	}
	if stored.InvoiceNo != "INV-1" || stored.CustomerID != "cust-1" {
		t.Fatalf("stored receivable = %+v", stored)
	}
}

func TestRegisterDuplicateReceivableRejected(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 100})
	_, err := f.RegisterReceivable(impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-2", AmountCents: 5000, DueDay: 120})
	if !errors.Is(err, impl.ErrReceivableExists) {
		t.Fatalf("duplicate error = %v, want ErrReceivableExists", err)
	}
}

func TestComputeAgingBuckets(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 100})
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-2", CustomerID: "cust-1", InvoiceNo: "INV-2", AmountCents: 20000, DueDay: 300})
	buckets, err := f.ComputeAging("cust-1", 200)
	if err != nil {
		t.Fatalf("ComputeAging: %v", err)
	}
	if len(buckets) != 2 {
		t.Fatalf("bucket count = %d, want 2: %+v", len(buckets), buckets)
	}
	overdue := findAgingBucket(t, buckets, "91-180")
	if overdue.AmountCents != 10000 || overdue.Count != 1 {
		t.Fatalf("overdue bucket = %+v, want 10000/1", overdue)
	}
	notDue := findAgingBucket(t, buckets, impl.AgingNotDueLabel)
	if notDue.AmountCents != 20000 || notDue.Count != 1 || notDue.ProvisionCents != 0 {
		t.Fatalf("not-due bucket = %+v, want 20000/1/0", notDue)
	}
}

func TestExportAgingTotals(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 100})
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-2", CustomerID: "cust-1", InvoiceNo: "INV-2", AmountCents: 20000, DueDay: 300})
	report, err := f.ExportAging("cust-1", 200)
	if err != nil {
		t.Fatalf("ExportAging: %v", err)
	}
	if report.CustomerID != "cust-1" || report.AsOfDay != 200 {
		t.Fatalf("report header = %+v", report)
	}
	if report.TotalAmountCents != 30000 {
		t.Fatalf("total amount = %d, want 30000", report.TotalAmountCents)
	}
	if len(report.Buckets) != 2 {
		t.Fatalf("bucket count = %d, want 2", len(report.Buckets))
	}
	if got := findAgingBucket(t, report.Buckets, "91-180").AmountCents; got != 10000 {
		t.Fatalf("91-180 amount = %d, want 10000", got)
	}
}

func TestAccrueProvisionAmounts(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 100})
	run, err := f.AccrueProvision("2026-11", 300)
	if err != nil {
		t.Fatalf("AccrueProvision: %v", err)
	}
	if run.Period != "2026-11" || run.AsOfDay != 300 || run.ItemCount != 1 {
		t.Fatalf("provision run = %+v", run)
	}
	if run.TotalAmountCents != 10000 || run.TotalProvisionCents != 2000 {
		t.Fatalf("provision totals = %d/%d, want 10000/2000", run.TotalAmountCents, run.TotalProvisionCents)
	}
}

func TestAccrueProvisionSamePeriodIsIdempotent(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 100})
	first, err := f.AccrueProvision("2026-11", 300)
	if err != nil {
		t.Fatalf("first AccrueProvision: %v", err)
	}
	second, err := f.AccrueProvision("2026-11", 500)
	if err != nil {
		t.Fatalf("second AccrueProvision: %v", err)
	}
	if second.ID != first.ID {
		t.Fatalf("second run ID = %q, want %q", second.ID, first.ID)
	}
	if second.TotalProvisionCents != 2000 {
		t.Fatalf("second provision = %d, want frozen 2000", second.TotalProvisionCents)
	}
}

func TestSubmitWriteoffBelowThresholdRejected(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	_, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 179)
	if !errors.Is(err, impl.ErrBelowThreshold) {
		t.Fatalf("SubmitWriteoff error = %v, want ErrBelowThreshold", err)
	}
}

func TestSubmitWriteoffAtThresholdPending(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 180)
	if err != nil {
		t.Fatalf("SubmitWriteoff: %v", err)
	}
	if ticket.Status != impl.TicketPending || ticket.AmountCents != 10000 {
		t.Fatalf("ticket = %+v", ticket)
	}
	stored, err := f.Receivable("ar-1")
	if err != nil {
		t.Fatalf("Receivable: %v", err)
	}
	if stored.Status != impl.ArPendingWriteoff {
		t.Fatalf("status = %q, want %q", stored.Status, impl.ArPendingWriteoff)
	}
}

func TestExecuteWriteoffRequiresApproval(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 180)
	if err != nil {
		t.Fatalf("SubmitWriteoff: %v", err)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 181); !errors.Is(err, impl.ErrNotApproved) {
		t.Fatalf("ExecuteWriteoff error = %v, want ErrNotApproved", err)
	}
}

func TestApproveAndExecuteCreatesArchive(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 180)
	if err != nil {
		t.Fatalf("SubmitWriteoff: %v", err)
	}
	approved, err := f.ApproveWriteoff(ticket.ID, "bob", 181)
	if err != nil {
		t.Fatalf("ApproveWriteoff: %v", err)
	}
	if approved.Status != impl.TicketApproved || approved.ApprovedBy != "bob" {
		t.Fatalf("approved ticket = %+v", approved)
	}
	archive, err := f.ExecuteWriteoff(ticket.ID, 182)
	if err != nil {
		t.Fatalf("ExecuteWriteoff: %v", err)
	}
	if archive.TicketID != ticket.ID || archive.AmountCents != 10000 || archive.AgingDays != 180 {
		t.Fatalf("archive = %+v", archive)
	}
	if archive.CustomerID != "cust-1" || archive.InvoiceNo != "INV-1" || archive.ApprovedBy != "bob" {
		t.Fatalf("archive identity = %+v", archive)
	}
	stored, err := f.Receivable("ar-1")
	if err != nil {
		t.Fatalf("Receivable: %v", err)
	}
	if stored.Status != impl.ArWrittenOff || stored.RemainingCents != 0 {
		t.Fatalf("written-off receivable = %+v", stored)
	}
	latest, err := f.Archive("ar-1")
	if err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if latest.TicketID != ticket.ID {
		t.Fatalf("archive lookup ticket = %q, want %q", latest.TicketID, ticket.ID)
	}
}

func TestWrittenOffExcludedFromAging(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 180)
	if err != nil {
		t.Fatalf("SubmitWriteoff: %v", err)
	}
	if _, err := f.ApproveWriteoff(ticket.ID, "bob", 181); err != nil {
		t.Fatalf("ApproveWriteoff: %v", err)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 182); err != nil {
		t.Fatalf("ExecuteWriteoff: %v", err)
	}
	buckets, err := f.ComputeAging("cust-1", 200)
	if err != nil {
		t.Fatalf("ComputeAging: %v", err)
	}
	var total int64
	for _, bucket := range buckets {
		total += bucket.AmountCents
	}
	if total != 0 {
		t.Fatalf("aging total after writeoff = %d, want 0: %+v", total, buckets)
	}
}

func TestPostWriteoffPaymentCreatesRecovery(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 180)
	if err != nil {
		t.Fatalf("SubmitWriteoff: %v", err)
	}
	if _, err := f.ApproveWriteoff(ticket.ID, "bob", 181); err != nil {
		t.Fatalf("ApproveWriteoff: %v", err)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 182); err != nil {
		t.Fatalf("ExecuteWriteoff: %v", err)
	}
	recovery, err := f.RegisterPayment("ar-1", 500, 200)
	if err != nil {
		t.Fatalf("RegisterPayment: %v", err)
	}
	if recovery.AmountCents != 500 || recovery.Status != impl.RecoveryPending {
		t.Fatalf("recovery = %+v", recovery)
	}
	stored, err := f.Receivable("ar-1")
	if err != nil {
		t.Fatalf("Receivable: %v", err)
	}
	if stored.Status != impl.ArWrittenOff || stored.RemainingCents != 0 || stored.RecoveryCents != 500 {
		t.Fatalf("receivable after recovery = %+v", stored)
	}
	posted, err := f.PostRecovery(recovery.ID, 201)
	if err != nil {
		t.Fatalf("PostRecovery: %v", err)
	}
	if posted.Status != impl.RecoveryPosted || posted.AtDay != 201 {
		t.Fatalf("posted recovery = %+v", posted)
	}
	if _, err := f.Archive("ar-1"); err != nil {
		t.Fatalf("Archive after recovery: %v", err)
	}
}

func TestExecuteWriteoffTwiceRejected(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 180)
	if err != nil {
		t.Fatalf("SubmitWriteoff: %v", err)
	}
	if _, err := f.ApproveWriteoff(ticket.ID, "bob", 181); err != nil {
		t.Fatalf("ApproveWriteoff: %v", err)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 182); err != nil {
		t.Fatalf("first ExecuteWriteoff: %v", err)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 183); !errors.Is(err, impl.ErrAlreadyWrittenOff) {
		t.Fatalf("second ExecuteWriteoff error = %v, want ErrAlreadyWrittenOff", err)
	}
}

func TestSnapshotRestoreKeepsWriteoffArchive(t *testing.T) {
	f := newFinanceLedger(t)
	registerFinanceReceivable(t, f, impl.Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad debt", 10000, 180)
	if err != nil {
		t.Fatalf("SubmitWriteoff: %v", err)
	}
	if _, err := f.ApproveWriteoff(ticket.ID, "bob", 181); err != nil {
		t.Fatalf("ApproveWriteoff: %v", err)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 182); err != nil {
		t.Fatalf("ExecuteWriteoff: %v", err)
	}
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned empty data")
	}
	restored := impl.NewFinanceArWriteoff()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	stored, err := restored.Receivable("ar-1")
	if err != nil {
		t.Fatalf("restored Receivable: %v", err)
	}
	if stored.Status != impl.ArWrittenOff || stored.RemainingCents != 0 {
		t.Fatalf("restored receivable = %+v", stored)
	}
	archive, err := restored.Archive("ar-1")
	if err != nil {
		t.Fatalf("restored Archive: %v", err)
	}
	if archive.TicketID != ticket.ID || archive.AmountCents != 10000 {
		t.Fatalf("restored archive = %+v", archive)
	}
}
