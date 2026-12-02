package task

import (
	"errors"
	"reflect"
	"testing"
)

func zzContractLedger(t *testing.T) *FinanceArWriteoff {
	t.Helper()
	f := NewFinanceArWriteoff()
	if err := f.Configure(180, []AgingRule{
		{Label: "1-90", MinDays: 1, MaxDays: 90, RateBasisPoints: 100},
		{Label: "91-180", MinDays: 91, MaxDays: 180, RateBasisPoints: 500},
		{Label: "181-365", MinDays: 181, MaxDays: 365, RateBasisPoints: 2000},
		{Label: "366+", MinDays: 366, MaxDays: 0, RateBasisPoints: 5000},
	}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	return f
}

func zzMustRegister(t *testing.T, f *FinanceArWriteoff, r Receivable) *Receivable {
	t.Helper()
	got, err := f.RegisterReceivable(r)
	if err != nil {
		t.Fatalf("RegisterReceivable(%q): %v", r.ID, err)
	}
	return got
}

func zzBucketByLabel(t *testing.T, buckets []AgingBucket, label string) AgingBucket {
	t.Helper()
	for _, b := range buckets {
		if b.Label == label {
			return b
		}
	}
	t.Fatalf("bucket %q not found in %+v", label, buckets)
	return AgingBucket{}
}

func TestContractConfigureValidationAndAtomicReplace(t *testing.T) {
	f := NewFinanceArWriteoff()
	badCases := [][]AgingRule{
		{{Label: "a", MinDays: 1, MaxDays: 90, RateBasisPoints: 100}, {Label: "b", MinDays: 90, MaxDays: 180, RateBasisPoints: 500}},
		{{Label: "a", MinDays: 1, MaxDays: 90, RateBasisPoints: 100}, {Label: "b", MinDays: 91, MaxDays: 80, RateBasisPoints: 500}},
		{{Label: "a", MinDays: 0, MaxDays: 90, RateBasisPoints: 100}},
		{{Label: "a", MinDays: 1, MaxDays: 90, RateBasisPoints: -1}},
		{{Label: "a", MinDays: 366, MaxDays: 0, RateBasisPoints: 100}, {Label: "b", MinDays: 400, MaxDays: 0, RateBasisPoints: 500}},
	}
	for i, rules := range badCases {
		if err := f.Configure(180, rules); !errors.Is(err, ErrInvalidRules) {
			t.Fatalf("bad case %d: err=%v want ErrInvalidRules", i, err)
		}
	}
	if err := f.Configure(77, []AgingRule{{Label: "1-30", MinDays: 1, MaxDays: 30, RateBasisPoints: 100}}); err != nil {
		t.Fatalf("valid Configure: %v", err)
	}
	zzMustRegister(t, f, Receivable{ID: "ar-x", CustomerID: "c", AmountCents: 10000, DueDay: 0})
	if _, err := f.SubmitWriteoff("ar-x", "alice", "", 10000, 77); err != nil {
		t.Fatalf("threshold 77 at day 77 should pass inclusive: %v", err)
	}
	zzMustRegister(t, f, Receivable{ID: "ar-y", CustomerID: "c", AmountCents: 500, DueDay: 0})
	if err := f.Configure(180, []AgingRule{
		{Label: "a", MinDays: 1, MaxDays: 90, RateBasisPoints: 100},
		{Label: "b", MinDays: 90, MaxDays: 180, RateBasisPoints: 500},
	}); !errors.Is(err, ErrInvalidRules) {
		t.Fatalf("overlapping reconfigure err=%v want ErrInvalidRules", err)
	}
	if _, err := f.SubmitWriteoff("ar-y", "alice", "", 500, 77); err != nil {
		t.Fatalf("failed Configure must retain threshold 77: %v", err)
	}
}

func TestContractRegisterInputValidation(t *testing.T) {
	f := zzContractLedger(t)
	if _, err := f.RegisterReceivable(Receivable{ID: "", CustomerID: "c", AmountCents: 100}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty id err=%v", err)
	}
	if _, err := f.RegisterReceivable(Receivable{ID: "a", CustomerID: "", AmountCents: 100}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty customer err=%v", err)
	}
	if _, err := f.RegisterReceivable(Receivable{ID: "a", CustomerID: "c", AmountCents: 0}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("zero amount err=%v", err)
	}
	zzMustRegister(t, f, Receivable{ID: "ar-1", CustomerID: "c", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 100})
	if _, err := f.RegisterReceivable(Receivable{ID: "ar-1", CustomerID: "c", AmountCents: 1}); !errors.Is(err, ErrReceivableExists) {
		t.Fatalf("duplicate err=%v", err)
	}
	stored, err := f.Receivable("ar-1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != ArOpen || stored.RemainingCents != 10000 {
		t.Fatalf("stored = %+v", stored)
	}
	if _, err := f.Receivable("missing"); !errors.Is(err, ErrReceivableNotFound) {
		t.Fatalf("missing receivable err=%v", err)
	}
}

func TestContractAgingBandsOrderProvisionAndBoundaries(t *testing.T) {
	f := zzContractLedger(t)
	items := []Receivable{
		{ID: "due-future", CustomerID: "c", AmountCents: 10000, DueDay: 1000},
		{ID: "d1", CustomerID: "c", AmountCents: 10000, DueDay: 199},
		{ID: "d90", CustomerID: "c", AmountCents: 10000, DueDay: 110},
		{ID: "d91", CustomerID: "c", AmountCents: 10000, DueDay: 109},
		{ID: "d180", CustomerID: "c", AmountCents: 10000, DueDay: 20},
		{ID: "d181", CustomerID: "c", AmountCents: 10000, DueDay: 19},
		{ID: "d365", CustomerID: "c", AmountCents: 10000, DueDay: -165},
		{ID: "d366", CustomerID: "c", AmountCents: 10000, DueDay: -166},
		{ID: "d1000", CustomerID: "c", AmountCents: 10000, DueDay: -800},
		{ID: "other-cust", CustomerID: "other", AmountCents: 99999, DueDay: 0},
	}
	for _, r := range items {
		zzMustRegister(t, f, r)
	}
	buckets, err := f.ComputeAging("c", 200)
	if err != nil {
		t.Fatal(err)
	}
	wantOrder := []string{AgingNotDueLabel, "1-90", "91-180", "181-365", "366+"}
	if len(buckets) != len(wantOrder) {
		t.Fatalf("bucket count = %d (%+v), want %d", len(buckets), buckets, len(wantOrder))
	}
	for i, label := range wantOrder {
		if buckets[i].Label != label {
			t.Fatalf("order[%d]=%q want %q; all=%+v", i, buckets[i].Label, label, buckets)
		}
	}
	type bandWant struct {
		amount, provision int64
		count             int
	}
	checks := map[string]bandWant{
		AgingNotDueLabel: {10000, 0, 1},
		"1-90":           {20000, 200, 2},
		"91-180":         {20000, 1000, 2},
		"181-365":        {20000, 4000, 2},
		"366+":           {20000, 10000, 2},
	}
	for label, want := range checks {
		b := zzBucketByLabel(t, buckets, label)
		if b.AmountCents != want.amount || b.ProvisionCents != want.provision || b.Count != want.count {
			t.Fatalf("bucket %s = %+v want amount/prov/count %d/%d/%d", label, b, want.amount, want.provision, want.count)
		}
	}
	report, err := f.ExportAging("c", 200)
	if err != nil {
		t.Fatal(err)
	}
	if report.TotalAmountCents != 90000 || report.TotalProvisionCents != 15200 {
		t.Fatalf("report totals = %d/%d want 90000/15200", report.TotalAmountCents, report.TotalProvisionCents)
	}
	other, err := f.ExportAging("other", 200)
	if err != nil {
		t.Fatal(err)
	}
	if other.TotalAmountCents != 99999 {
		t.Fatalf("other customer total = %d", other.TotalAmountCents)
	}
}

func TestContractProvisionSnapshotFreezeAndIdempotency(t *testing.T) {
	f := zzContractLedger(t)
	zzMustRegister(t, f, Receivable{ID: "ar-1", CustomerID: "c", AmountCents: 10000, DueDay: 100})
	first, err := f.AccrueProvision("2026-11", 300)
	if err != nil {
		t.Fatal(err)
	}
	if first.TotalAmountCents != 10000 || first.TotalProvisionCents != 2000 || first.ItemCount != 1 {
		t.Fatalf("first run = %+v", first)
	}
	zzMustRegister(t, f, Receivable{ID: "ar-2", CustomerID: "c", AmountCents: 5000, DueDay: 0})
	second, err := f.AccrueProvision("2026-11", 999)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID || second.TotalProvisionCents != 2000 || second.TotalAmountCents != 10000 || second.ItemCount != 1 {
		t.Fatalf("idempotent run = %+v vs first %+v", second, first)
	}
	later, err := f.AccrueProvision("2026-12", 300)
	if err != nil {
		t.Fatal(err)
	}
	if later.TotalAmountCents != 15000 || later.TotalProvisionCents != 3000 || later.ItemCount != 2 {
		t.Fatalf("later run = %+v want 15000/3000/2", later)
	}
	stored, _ := f.Receivable("ar-1")
	if stored.ProvisionCents != 2000 {
		t.Fatalf("ar-1 provision field = %d want 2000", stored.ProvisionCents)
	}
	if _, err := f.AccrueProvision("", 300); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty period err=%v", err)
	}
}

func TestContractSubmitValidationLockAndThreshold(t *testing.T) {
	f := zzContractLedger(t)
	zzMustRegister(t, f, Receivable{ID: "ar-1", CustomerID: "c", AmountCents: 10000, DueDay: 0})
	if _, err := f.SubmitWriteoff("ar-1", "alice", "", 0, 180); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("zero amount err=%v", err)
	}
	if _, err := f.SubmitWriteoff("ar-1", "alice", "", 10001, 180); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("over balance err=%v", err)
	}
	if _, err := f.SubmitWriteoff("ar-1", "", "", 10000, 180); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty requester err=%v", err)
	}
	if _, err := f.SubmitWriteoff("nope", "alice", "", 100, 180); !errors.Is(err, ErrReceivableNotFound) {
		t.Fatalf("missing receivable err=%v", err)
	}
	if _, err := f.SubmitWriteoff("ar-1", "alice", "bad", 10000, 179); !errors.Is(err, ErrBelowThreshold) {
		t.Fatalf("day179 err=%v want ErrBelowThreshold", err)
	}
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad", 10000, 180)
	if err != nil {
		t.Fatalf("day180 submit: %v", err)
	}
	if ticket.Status != TicketPending {
		t.Fatalf("ticket status = %q", ticket.Status)
	}
	stored, _ := f.Receivable("ar-1")
	if stored.Status != ArPendingWriteoff || stored.WriteoffID != ticket.ID {
		t.Fatalf("locked receivable = %+v", stored)
	}
	if _, err := f.SubmitWriteoff("ar-1", "alice", "again", 1000, 181); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("resubmit during approval err=%v want ErrInvalidTransition", err)
	}
}

func TestContractApprovalTransitions(t *testing.T) {
	f := zzContractLedger(t)
	zzMustRegister(t, f, Receivable{ID: "ar-1", CustomerID: "c", AmountCents: 10000, DueDay: 0})
	ticket, err := f.SubmitWriteoff("ar-1", "alice", "bad", 10000, 180)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 181); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("execute pending err=%v want ErrNotApproved", err)
	}
	if _, err := f.ApproveWriteoff(ticket.ID, "", 181); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty approver err=%v want ErrInvalidInput", err)
	}
	approved, err := f.ApproveWriteoff(ticket.ID, "bob", 181)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if approved.Status != TicketApproved || approved.ApprovedBy != "bob" || approved.ApprovedAtDay != 181 {
		t.Fatalf("approved ticket = %+v", approved)
	}
	if _, err := f.ApproveWriteoff(ticket.ID, "bob", 182); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("duplicate approve err=%v want ErrInvalidTransition", err)
	}
	archive, err := f.ExecuteWriteoff(ticket.ID, 182)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	if archive.AgingDays != 180 || archive.Bucket != "91-180" || archive.ApprovedBy != "bob" || archive.ExecutedAtDay != 182 {
		t.Fatalf("archive = %+v", archive)
	}
	if _, err := f.ExecuteWriteoff(ticket.ID, 183); !errors.Is(err, ErrAlreadyWrittenOff) {
		t.Fatalf("double execute err=%v want ErrAlreadyWrittenOff", err)
	}
	if _, err := f.ApproveWriteoff("missing-ticket", "bob", 183); !errors.Is(err, ErrTicketNotFound) {
		t.Fatalf("approve missing ticket err=%v", err)
	}
}

func TestContractHeadlineAuditWorksheet(t *testing.T) {
	f := zzContractLedger(t)

	// Case A: 200-day overdue invoice fully written off, then 500 recovery.
	zzMustRegister(t, f, Receivable{ID: "ar-a", CustomerID: "cust-a", InvoiceNo: "INV-A", AmountCents: 10000, DueDay: 0})
	tA, err := f.SubmitWriteoff("ar-a", "alice", "bad debt", 10000, 200)
	if err != nil {
		t.Fatalf("case A submit: %v", err)
	}
	if _, err := f.ApproveWriteoff(tA.ID, "bob", 201); err != nil {
		t.Fatalf("case A approve: %v", err)
	}
	archA, err := f.ExecuteWriteoff(tA.ID, 202)
	if err != nil {
		t.Fatalf("case A execute: %v", err)
	}
	if archA.AgingDays != 200 || archA.Bucket != "181-365" {
		t.Fatalf("case A archive aging = %d/%q", archA.AgingDays, archA.Bucket)
	}
	recovery, err := f.RegisterPayment("ar-a", 500, 203)
	if err != nil {
		t.Fatalf("recovery register: %v", err)
	}
	if recovery.Status != RecoveryPending || recovery.AmountCents != 500 {
		t.Fatalf("recovery = %+v", recovery)
	}
	afterPayment, _ := f.Receivable("ar-a")
	if afterPayment.Status != ArWrittenOff || afterPayment.RemainingCents != 0 || afterPayment.RecoveryCents != 500 {
		t.Fatalf("case A receivable after recovery = %+v", afterPayment)
	}
	buckets, err := f.ComputeAging("cust-a", 205)
	if err != nil {
		t.Fatal(err)
	}
	var agingTotal int64
	for _, b := range buckets {
		agingTotal += b.AmountCents
	}
	if agingTotal != 0 || len(buckets) != 0 {
		t.Fatalf("headline bug: recovery reopened invoice; buckets=%+v total=%d", buckets, agingTotal)
	}
	posted, err := f.PostRecovery(recovery.ID, 204)
	if err != nil {
		t.Fatalf("post recovery: %v", err)
	}
	if posted.Status != RecoveryPosted || posted.AtDay != 204 {
		t.Fatalf("posted recovery = %+v", posted)
	}
	archiveAfterRecovery, err := f.Archive("ar-a")
	if err != nil {
		t.Fatalf("archive must survive recovery: %v", err)
	}
	if archiveAfterRecovery.AmountCents != 10000 || archiveAfterRecovery.TicketID != tA.ID {
		t.Fatalf("archive rewritten by recovery: %+v", archiveAfterRecovery)
	}

	// Case B: 170-day item must be blocked at submit despite the narrative
	// that an approval flow supposedly passed.
	zzMustRegister(t, f, Receivable{ID: "ar-b", CustomerID: "cust-b", InvoiceNo: "INV-B", AmountCents: 8000, DueDay: 0})
	if _, err := f.SubmitWriteoff("ar-b", "operator", "writeoff", 8000, 170); !errors.Is(err, ErrBelowThreshold) {
		t.Fatalf("case B day170 submit err=%v want ErrBelowThreshold", err)
	}
	storedB, _ := f.Receivable("ar-b")
	if storedB.Status != ArOpen {
		t.Fatalf("case B status after rejected submit = %q want open", storedB.Status)
	}
	if _, err := f.Archive("ar-b"); err == nil {
		t.Fatal("case B must not have an archive after rejected submit")
	}
	tB, err := f.SubmitWriteoff("ar-b", "operator", "writeoff", 8000, 180)
	if err != nil {
		t.Fatalf("case B day180 submit: %v", err)
	}
	if tB.Status != TicketPending {
		t.Fatalf("case B ticket = %+v", tB)
	}
}

func TestContractPartialWriteoffKeepsOriginalDueDate(t *testing.T) {
	f := zzContractLedger(t)
	zzMustRegister(t, f, Receivable{ID: "ar-p", CustomerID: "cust-p", InvoiceNo: "INV-P", AmountCents: 10000, DueDay: 100})
	t1, err := f.SubmitWriteoff("ar-p", "alice", "partial", 4000, 280)
	if err != nil {
		t.Fatalf("partial submit at aging 180: %v", err)
	}
	if _, err := f.ApproveWriteoff(t1.ID, "bob", 281); err != nil {
		t.Fatal(err)
	}
	arch1, err := f.ExecuteWriteoff(t1.ID, 282)
	if err != nil {
		t.Fatal(err)
	}
	if arch1.AmountCents != 4000 || arch1.AgingDays != 180 || arch1.Bucket != "91-180" {
		t.Fatalf("partial archive1 = %+v", arch1)
	}
	r, _ := f.Receivable("ar-p")
	if r.RemainingCents != 6000 || r.Status != ArOpen || r.DueDay != 100 {
		t.Fatalf("after partial = %+v", r)
	}
	buckets, err := f.ComputeAging("cust-p", 400)
	if err != nil {
		t.Fatal(err)
	}
	b181 := zzBucketByLabel(t, buckets, "181-365")
	if b181.AmountCents != 6000 || b181.Count != 1 || b181.ProvisionCents != 1200 {
		t.Fatalf("remaining aging = %+v want 6000/1/1200 in 181-365", b181)
	}
	for _, b := range buckets {
		if b.Label == "91-180" {
			t.Fatalf("remaining restarted aging band at writeoff day: %+v", b)
		}
	}
	run, err := f.AccrueProvision("2026-12", 400)
	if err != nil {
		t.Fatal(err)
	}
	if run.TotalAmountCents != 6000 || run.TotalProvisionCents != 1200 || run.ItemCount != 1 {
		t.Fatalf("partial-period provision = %+v", run)
	}
	runAgain, err := f.AccrueProvision("2026-12", 999)
	if err != nil {
		t.Fatal(err)
	}
	if runAgain.ID != run.ID || runAgain.TotalProvisionCents != 1200 {
		t.Fatalf("partial period not idempotent: %+v", runAgain)
	}
	t2, err := f.SubmitWriteoff("ar-p", "alice", "remainder", 6000, 400)
	if err != nil {
		t.Fatalf("second partial submit: %v", err)
	}
	if _, err := f.ApproveWriteoff(t2.ID, "bob", 400); err != nil {
		t.Fatal(err)
	}
	arch2, err := f.ExecuteWriteoff(t2.ID, 401)
	if err != nil {
		t.Fatal(err)
	}
	if arch2.AmountCents != 6000 || arch2.AgingDays != 300 {
		t.Fatalf("archive2 = %+v want 6000 aging 300", arch2)
	}
	latest, err := f.Archive("ar-p")
	if err != nil {
		t.Fatal(err)
	}
	if latest.TicketID != t2.ID {
		t.Fatalf("latest archive = %+v", latest)
	}
	if len(f.archives) != 2 {
		t.Fatalf("expected both partial archives retained, got %d", len(f.archives))
	}
	finalBuckets, _ := f.ComputeAging("cust-p", 401)
	if len(finalBuckets) != 0 {
		t.Fatalf("fully written off partial chain still ages: %+v", finalBuckets)
	}
}

func TestContractRelatedPartyRequiresSeniorApprover(t *testing.T) {
	f := zzContractLedger(t)
	zzMustRegister(t, f, Receivable{ID: "ar-rp1", CustomerID: "RP-GROUP-1", InvoiceNo: "INV-RP1", AmountCents: 10000, DueDay: 0})
	t1, err := f.SubmitWriteoff("ar-rp1", "alice", "related party", 10000, 180)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ApproveWriteoff(t1.ID, "bob", 181); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("junior approver on related party err=%v want ErrNotApproved", err)
	}
	if _, err := f.ExecuteWriteoff(t1.ID, 181); !errors.Is(err, ErrNotApproved) {
		t.Fatal("failed level approval must leave ticket pending")
	}
	approved, err := f.ApproveWriteoff(t1.ID, "cfo", 181)
	if err != nil {
		t.Fatalf("senior cfo approval: %v", err)
	}
	if approved.ApprovedBy != "cfo" {
		t.Fatalf("approved by = %q", approved.ApprovedBy)
	}
	arch, err := f.ExecuteWriteoff(t1.ID, 182)
	if err != nil {
		t.Fatal(err)
	}
	if arch.ApprovedBy != "cfo" || arch.CustomerID != "RP-GROUP-1" {
		t.Fatalf("related archive = %+v", arch)
	}

	zzMustRegister(t, f, Receivable{ID: "ar-rp2", CustomerID: "related-party-cust", InvoiceNo: "INV-RP2", AmountCents: 5000, DueDay: 0})
	t2, err := f.SubmitWriteoff("ar-rp2", "alice", "related", 5000, 200)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ApproveWriteoff(t2.ID, "L2-risk-officer", 201); err != nil {
		t.Fatalf("explicit level-2 approver should pass: %v", err)
	}
	if _, err := f.ExecuteWriteoff(t2.ID, 202); err != nil {
		t.Fatal(err)
	}

	zzMustRegister(t, f, Receivable{ID: "ar-n", CustomerID: "cust-normal", InvoiceNo: "INV-N", AmountCents: 1000, DueDay: 0})
	t3, err := f.SubmitWriteoff("ar-n", "alice", "normal", 1000, 180)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ApproveWriteoff(t3.ID, "bob", 181); err != nil {
		t.Fatalf("normal customer approver bob should pass: %v", err)
	}
	if _, err := f.ExecuteWriteoff(t3.ID, 182); err != nil {
		t.Fatal(err)
	}
}

func TestContractSnapshotFullFidelityAndCorruptAtomicity(t *testing.T) {
	f := zzContractLedger(t)
	zzMustRegister(t, f, Receivable{ID: "ar-1", CustomerID: "cust-1", InvoiceNo: "INV-1", AmountCents: 10000, DueDay: 0})
	zzMustRegister(t, f, Receivable{ID: "ar-2", CustomerID: "cust-2", InvoiceNo: "INV-2", AmountCents: 4000, DueDay: 100})

	p1, err := f.AccrueProvision("2026-11", 200)
	if err != nil {
		t.Fatal(err)
	}
	if p1.TotalAmountCents != 14000 || p1.TotalProvisionCents != 2200 || p1.ItemCount != 2 {
		t.Fatalf("P1 = %+v", p1)
	}

	t1, err := f.SubmitWriteoff("ar-1", "alice", "bad", 10000, 200)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ApproveWriteoff(t1.ID, "bob", 201); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ExecuteWriteoff(t1.ID, 202); err != nil {
		t.Fatal(err)
	}
	rec, err := f.RegisterPayment("ar-1", 500, 203)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.PostRecovery(rec.ID, 204); err != nil {
		t.Fatal(err)
	}

	t2, err := f.SubmitWriteoff("ar-2", "alice", "partial", 1000, 280)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ApproveWriteoff(t2.ID, "bob", 281); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ExecuteWriteoff(t2.ID, 282); err != nil {
		t.Fatal(err)
	}
	p2, err := f.AccrueProvision("2026-12", 400)
	if err != nil {
		t.Fatal(err)
	}
	if p2.TotalAmountCents != 3000 || p2.TotalProvisionCents != 600 || p2.ItemCount != 1 {
		t.Fatalf("P2 = %+v want 3000/600/1", p2)
	}

	reportC1Before, _ := f.ExportAging("cust-1", 400)
	reportC2Before, _ := f.ExportAging("cust-2", 400)

	data, err := f.Snapshot()
	if err != nil || len(data) == 0 {
		t.Fatalf("Snapshot: %v len=%d", err, len(data))
	}

	restored := NewFinanceArWriteoff()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	r1, err := restored.Receivable("ar-1")
	if err != nil {
		t.Fatal(err)
	}
	if r1.Status != ArWrittenOff || r1.RemainingCents != 0 || r1.RecoveryCents != 500 {
		t.Fatalf("restored ar-1 = %+v", r1)
	}
	r2, err := restored.Receivable("ar-2")
	if err != nil {
		t.Fatal(err)
	}
	if r2.Status != ArOpen || r2.RemainingCents != 3000 || r2.DueDay != 100 {
		t.Fatalf("restored ar-2 = %+v", r2)
	}
	a1, err := restored.Archive("ar-1")
	if err != nil {
		t.Fatal(err)
	}
	if a1.TicketID != t1.ID || a1.AmountCents != 10000 || a1.AgingDays != 200 || a1.ApprovedBy != "bob" {
		t.Fatalf("restored archive1 = %+v", a1)
	}
	a2, err := restored.Archive("ar-2")
	if err != nil {
		t.Fatal(err)
	}
	if a2.TicketID != t2.ID || a2.AmountCents != 1000 {
		t.Fatalf("restored archive2 = %+v", a2)
	}
	if len(restored.archives) != 2 || len(restored.tickets) != 2 || len(restored.recoveries) != 1 || len(restored.provisions) != 2 {
		t.Fatalf("restored collections: archives=%d tickets=%d recoveries=%d provisions=%d",
			len(restored.archives), len(restored.tickets), len(restored.recoveries), len(restored.provisions))
	}
	if restored.recoveries[rec.ID].Status != RecoveryPosted {
		t.Fatal("recovery posting state not preserved")
	}
	if _, err := restored.PostRecovery(rec.ID, 500); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("double post after restore err=%v want ErrInvalidTransition", err)
	}
	p1Again, err := restored.AccrueProvision("2026-11", 999)
	if err != nil {
		t.Fatal(err)
	}
	if p1Again.ID != p1.ID || p1Again.TotalProvisionCents != 2200 {
		t.Fatalf("restored provision not idempotent: %+v vs %+v", p1Again, p1)
	}
	p2Again, _ := restored.AccrueProvision("2026-12", 999)
	if p2Again.ID != p2.ID || p2Again.TotalProvisionCents != 600 {
		t.Fatalf("restored P2 not frozen: %+v", p2Again)
	}
	reportC1After, _ := restored.ExportAging("cust-1", 400)
	reportC2After, _ := restored.ExportAging("cust-2", 400)
	if !reflect.DeepEqual(reportC1Before, reportC1After) || !reflect.DeepEqual(reportC2Before, reportC2After) {
		t.Fatalf("aging diverged after restore:\nbefore=%+v/%+v\nafter=%+v/%+v",
			reportC1Before, reportC2Before, reportC1After, reportC2After)
	}

	corrupt := [][]byte{nil, []byte(""), []byte("not-json"), []byte(`{"version":99}`), []byte(`{"version":1,"receivables":`), []byte(`{"version":1,"rules":[{"MinDays":1,"MaxDays":10,"RateBasisPoints":1},{"MinDays":5,"MaxDays":20}]}`)}
	for i, payload := range corrupt {
		if err := f.Restore(payload); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("corrupt payload %d err=%v want ErrInvalidInput", i, err)
		}
	}
	still1, err := f.Receivable("ar-1")
	if err != nil || still1.Status != ArWrittenOff || still1.RecoveryCents != 500 {
		t.Fatalf("existing ledger changed after failed restores: %+v err=%v", still1, err)
	}
	if len(f.archives) != 2 || len(f.provisions) != 2 || len(f.recoveries) != 1 {
		t.Fatalf("collections changed after failed restore: %d/%d/%d", len(f.archives), len(f.provisions), len(f.recoveries))
	}
	reportC2Still, _ := f.ExportAging("cust-2", 400)
	if !reflect.DeepEqual(reportC2Before, reportC2Still) {
		t.Fatal("aging changed after corrupt restore")
	}
}

func TestContractRecoveryNotFoundAndDoublePost(t *testing.T) {
	f := zzContractLedger(t)
	if _, err := f.PostRecovery("ghost", 1); err == nil {
		t.Fatal("PostRecovery missing should error")
	}
	zzMustRegister(t, f, Receivable{ID: "ar-1", CustomerID: "c", AmountCents: 100, DueDay: 0})
	rec, err := f.RegisterPayment("ar-1", 100, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.PostRecovery(rec.ID, 11); err != nil {
		t.Fatal(err)
	}
	if _, err := f.PostRecovery(rec.ID, 12); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("double post err=%v want ErrInvalidTransition", err)
	}
	if _, err := f.RegisterPayment("missing", 10, 1); !errors.Is(err, ErrReceivableNotFound) {
		t.Fatalf("payment missing receivable err=%v", err)
	}
	if _, err := f.RegisterPayment("ar-1", 0, 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("zero payment err=%v", err)
	}
}
