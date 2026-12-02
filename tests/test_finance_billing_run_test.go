package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-finance-02"
)

func billLines() []impl.BillLine {
	return []impl.BillLine{
		{LineID: "line-1", Description: "subscription", Amount: 1000},
		{LineID: "line-2", Description: "usage", Amount: 250},
	}
}

func TestCreateBatchStartsDraft(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	batch, err := f.CreateBatch("batch-1", "2026-01")
	if err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	if batch.Status != impl.BatchDraft {
		t.Fatalf("batch status = %q, want %q", batch.Status, impl.BatchDraft)
	}
	if batch.Period != "2026-01" {
		t.Fatalf("batch period = %q, want 2026-01", batch.Period)
	}
}

func TestCalculateProducesDraftVersion(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	lines := billLines()
	version, err := f.Calculate("batch-1", lines)
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if version.Status != impl.VersionDraft {
		t.Fatalf("version status = %q, want %q", version.Status, impl.VersionDraft)
	}
	if !reflect.DeepEqual(version.Lines, lines) {
		t.Fatalf("version lines = %+v, want %+v", version.Lines, lines)
	}
	batchStatus, err := f.BatchStatus("batch-1")
	if err != nil {
		t.Fatalf("BatchStatus returned error: %v", err)
	}
	if batchStatus != impl.BatchCalculating {
		t.Fatalf("batch status = %q, want %q", batchStatus, impl.BatchCalculating)
	}
	status, err := f.VersionStatus(version.ID)
	if err != nil {
		t.Fatalf("VersionStatus returned error: %v", err)
	}
	if status != impl.VersionDraft {
		t.Fatalf("queried version status = %q, want %q", status, impl.VersionDraft)
	}
}

func TestSubmitReviewMovesBatch(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	if _, err := f.Calculate("batch-1", billLines()); err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	status, err := f.BatchStatus("batch-1")
	if err != nil {
		t.Fatalf("BatchStatus returned error: %v", err)
	}
	if status != impl.BatchPendingReview {
		t.Fatalf("batch status = %q, want %q", status, impl.BatchPendingReview)
	}
}

func TestActivateBeforeReviewRejected(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	version, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", version.ID); !errors.Is(err, impl.ErrReviewRequired) {
		t.Fatalf("activate before review error = %v, want ErrReviewRequired", err)
	}
}

func TestActivateV1Current(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	version, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	result, err := f.ActivateVersion("batch-1", version.ID)
	if err != nil {
		t.Fatalf("ActivateVersion returned error: %v", err)
	}
	if result.CurrentVersionID != version.ID {
		t.Fatalf("current version = %q, want %q", result.CurrentVersionID, version.ID)
	}
	current, ok, err := f.CurrentVersion("2026-01")
	if err != nil {
		t.Fatalf("CurrentVersion returned error: %v", err)
	}
	if !ok || current.ID != version.ID {
		t.Fatalf("CurrentVersion = %+v, %v, want %q", current, ok, version.ID)
	}
}

func TestActivateV2VoidsUnsentV1(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	v2, err := f.Rerun("batch-1")
	if err != nil {
		t.Fatalf("Rerun returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview after rerun returned error: %v", err)
	}
	result, err := f.ActivateVersion("batch-1", v2.ID)
	if err != nil {
		t.Fatalf("activate v2 returned error: %v", err)
	}
	if result.VoidedVersionID != v1.ID {
		t.Fatalf("voided version = %q, want %q", result.VoidedVersionID, v1.ID)
	}
	v1Status, err := f.VersionStatus(v1.ID)
	if err != nil {
		t.Fatalf("VersionStatus(v1) returned error: %v", err)
	}
	if v1Status != impl.VersionVoided {
		t.Fatalf("v1 status = %q, want %q", v1Status, impl.VersionVoided)
	}
	current, ok, err := f.CurrentVersion("2026-01")
	if err != nil {
		t.Fatalf("CurrentVersion returned error: %v", err)
	}
	if !ok || current.ID != v2.ID {
		t.Fatalf("current version = %+v, %v, want v2", current, ok)
	}
}

func TestMarkSentFreezesAndClearsCurrent(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	version, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", version.ID); err != nil {
		t.Fatalf("ActivateVersion returned error: %v", err)
	}
	sent, err := f.MarkSent("batch-1", version.ID)
	if err != nil {
		t.Fatalf("MarkSent returned error: %v", err)
	}
	if sent.Status != impl.VersionSent {
		t.Fatalf("sent status = %q, want %q", sent.Status, impl.VersionSent)
	}
	if !reflect.DeepEqual(sent.Lines, billLines()) {
		t.Fatalf("sent lines = %+v, want frozen copy", sent.Lines)
	}
	if _, ok, err := f.CurrentVersion("2026-01"); err != nil {
		t.Fatalf("CurrentVersion returned error: %v", err)
	} else if ok {
		t.Fatalf("CurrentVersion still reports a current version after send")
	}
}

func TestSentVersionDoesNotOccupyCurrent(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	if _, err := f.MarkSent("batch-1", v1.ID); err != nil {
		t.Fatalf("MarkSent returned error: %v", err)
	}
	v2, err := f.Rerun("batch-1")
	if err != nil {
		t.Fatalf("Rerun returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview after rerun returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v2.ID); err != nil {
		t.Fatalf("activate v2 returned error: %v", err)
	}
	v1Status, err := f.VersionStatus(v1.ID)
	if err != nil {
		t.Fatalf("VersionStatus(v1) returned error: %v", err)
	}
	if v1Status != impl.VersionSent {
		t.Fatalf("sent v1 status = %q, want %q", v1Status, impl.VersionSent)
	}
	current, ok, err := f.CurrentVersion("2026-01")
	if err != nil {
		t.Fatalf("CurrentVersion returned error: %v", err)
	}
	if !ok || current.ID != v2.ID {
		t.Fatalf("current version = %+v, %v, want v2", current, ok)
	}
}

func TestRerunAfterSentKeepsSentLines(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	if _, err := f.MarkSent("batch-1", v1.ID); err != nil {
		t.Fatalf("MarkSent returned error: %v", err)
	}
	if _, err := f.Rerun("batch-1"); err != nil {
		t.Fatalf("Rerun returned error: %v", err)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil {
		t.Fatalf("ExportBill returned error: %v", err)
	}
	if !reflect.DeepEqual(exported, billLines()) {
		t.Fatalf("sent lines after rerun = %+v, want original %+v", exported, billLines())
	}
	status, err := f.VersionStatus(v1.ID)
	if err != nil {
		t.Fatalf("VersionStatus returned error: %v", err)
	}
	if status != impl.VersionSent {
		t.Fatalf("sent version status after rerun = %q, want %q", status, impl.VersionSent)
	}
}

func TestExportVoidedRejected(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	v2, err := f.Rerun("batch-1")
	if err != nil {
		t.Fatalf("Rerun returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview after rerun returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v2.ID); err != nil {
		t.Fatalf("activate v2 returned error: %v", err)
	}
	if _, err := f.ExportBill(v1.ID); !errors.Is(err, impl.ErrVersionVoided) {
		t.Fatalf("export voided version error = %v, want ErrVersionVoided", err)
	}
}

func TestAppendCreditOnlyOnSent(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	credit := impl.CreditAdjustment{ID: "credit-1", Amount: -50, Reason: "service credit"}
	if _, err := f.AppendCredit(v1.ID, credit); !errors.Is(err, impl.ErrCreditOnUnsent) {
		t.Fatalf("credit on unsent version error = %v, want ErrCreditOnUnsent", err)
	}
	if _, err := f.MarkSent("batch-1", v1.ID); err != nil {
		t.Fatalf("MarkSent returned error: %v", err)
	}
	sent, err := f.AppendCredit(v1.ID, credit)
	if err != nil {
		t.Fatalf("AppendCredit on sent version returned error: %v", err)
	}
	if len(sent.Credits) != 1 || sent.Credits[0] != credit {
		t.Fatalf("credits = %+v, want one credit %+v", sent.Credits, credit)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil {
		t.Fatalf("ExportBill returned error: %v", err)
	}
	if !reflect.DeepEqual(exported, billLines()) {
		t.Fatalf("bill lines changed by credit: %+v", exported)
	}
}

func TestActivateSentVersionRejected(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	if _, err := f.MarkSent("batch-1", v1.ID); err != nil {
		t.Fatalf("MarkSent returned error: %v", err)
	}
	if _, err := f.Rerun("batch-1"); err != nil {
		t.Fatalf("Rerun returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview after rerun returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); !errors.Is(err, impl.ErrVersionAlreadySent) {
		t.Fatalf("activate sent version error = %v, want ErrVersionAlreadySent", err)
	}
}

func TestConcurrentActivateSingleCurrent(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch(batch-1) returned error: %v", err)
	}
	if _, err := f.CreateBatch("batch-2", "2026-01"); err != nil {
		t.Fatalf("CreateBatch(batch-2) returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate(batch-1) returned error: %v", err)
	}
	v2, err := f.Calculate("batch-2", billLines())
	if err != nil {
		t.Fatalf("Calculate(batch-2) returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview(batch-1) returned error: %v", err)
	}
	if err := f.SubmitReview("batch-2"); err != nil {
		t.Fatalf("SubmitReview(batch-2) returned error: %v", err)
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = f.ActivateVersion("batch-1", v1.ID)
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = f.ActivateVersion("batch-2", v2.ID)
	}()
	wg.Wait()
	currentCount := 0
	for _, id := range []string{v1.ID, v2.ID} {
		status, err := f.VersionStatus(id)
		if err != nil {
			t.Fatalf("VersionStatus(%q) returned error: %v", id, err)
		}
		if status == impl.VersionCurrent {
			currentCount++
		}
	}
	if currentCount != 1 {
		t.Fatalf("current versions among v1/v2 = %d, want exactly 1 (errors: %v)", currentCount, errs)
	}
	current, ok, err := f.CurrentVersion("2026-01")
	if err != nil {
		t.Fatalf("CurrentVersion returned error: %v", err)
	}
	if !ok || (current.ID != v1.ID && current.ID != v2.ID) {
		t.Fatalf("current version = %+v, %v, want v1 or v2", current, ok)
	}
}

func TestVersionStatusReportsStates(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if status, err := f.VersionStatus(v1.ID); err != nil || status != impl.VersionDraft {
		t.Fatalf("v1 status = %q, %v, want draft", status, err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	v2, err := f.Rerun("batch-1")
	if err != nil {
		t.Fatalf("Rerun returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview after rerun returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v2.ID); err != nil {
		t.Fatalf("activate v2 returned error: %v", err)
	}
	if _, err := f.MarkSent("batch-1", v2.ID); err != nil {
		t.Fatalf("MarkSent returned error: %v", err)
	}
	v3, err := f.Rerun("batch-1")
	if err != nil {
		t.Fatalf("second Rerun returned error: %v", err)
	}
	for id, want := range map[string]string{
		v1.ID: impl.VersionVoided,
		v2.ID: impl.VersionSent,
		v3.ID: impl.VersionDraft,
	} {
		got, err := f.VersionStatus(id)
		if err != nil {
			t.Fatalf("VersionStatus(%q) returned error: %v", id, err)
		}
		if got != want {
			t.Fatalf("VersionStatus(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestSnapshotRestoreKeepsCurrentAndSent(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("batch-1", "2026-01"); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	v1, err := f.Calculate("batch-1", billLines())
	if err != nil {
		t.Fatalf("Calculate returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v1.ID); err != nil {
		t.Fatalf("activate v1 returned error: %v", err)
	}
	if _, err := f.MarkSent("batch-1", v1.ID); err != nil {
		t.Fatalf("MarkSent returned error: %v", err)
	}
	v2, err := f.Rerun("batch-1")
	if err != nil {
		t.Fatalf("Rerun returned error: %v", err)
	}
	if err := f.SubmitReview("batch-1"); err != nil {
		t.Fatalf("SubmitReview after rerun returned error: %v", err)
	}
	if _, err := f.ActivateVersion("batch-1", v2.ID); err != nil {
		t.Fatalf("activate v2 returned error: %v", err)
	}
	snapshot, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	if _, err := f.MarkSent("batch-1", v2.ID); err != nil {
		t.Fatalf("MarkSent v2 returned error: %v", err)
	}
	if err := f.Restore(snapshot); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	status, err := f.VersionStatus(v2.ID)
	if err != nil {
		t.Fatalf("VersionStatus(v2) after restore returned error: %v", err)
	}
	if status != impl.VersionCurrent {
		t.Fatalf("v2 status after restore = %q, want %q", status, impl.VersionCurrent)
	}
	current, ok, err := f.CurrentVersion("2026-01")
	if err != nil {
		t.Fatalf("CurrentVersion after restore returned error: %v", err)
	}
	if !ok || current.ID != v2.ID {
		t.Fatalf("current version after restore = %+v, %v, want v2", current, ok)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil {
		t.Fatalf("ExportBill(v1) after restore returned error: %v", err)
	}
	if !reflect.DeepEqual(exported, billLines()) {
		t.Fatalf("v1 lines after restore = %+v, want %+v", exported, billLines())
	}
}
