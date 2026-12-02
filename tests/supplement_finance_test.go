package task

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-finance-02"
)

// suppFinLines 是补充测试专用的标准两行账单（合计 1250）。
func suppFinLines() []impl.BillLine {
	return []impl.BillLine{
		{LineID: "line-1", Description: "subscription", Amount: 1000},
		{LineID: "line-2", Description: "usage", Amount: 250},
	}
}

// suppFinSentVersion 走完 创建→计算→复核→激活→发送 全链路，返回管理器、批次、已发送版本。
func suppFinSentVersion(t *testing.T, f *impl.FinanceBillingRun, batchID, period string, lines []impl.BillLine) impl.BillVersion {
	t.Helper()
	if _, err := f.CreateBatch(batchID, period); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	v, err := f.Calculate(batchID, lines)
	if err != nil {
		t.Fatalf("Calculate: %v", err)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatalf("SubmitReview: %v", err)
	}
	if _, err := f.ActivateVersion(batchID, v.ID); err != nil {
		t.Fatalf("ActivateVersion: %v", err)
	}
	if _, err := f.MarkSent(batchID, v.ID); err != nil {
		t.Fatalf("MarkSent: %v", err)
	}
	return v
}

func TestSuppFinInvalidLinesRejected(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("b-invalid", "2026-02"); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	cases := map[string][]impl.BillLine{
		"empty":     {},
		"nil":       nil,
		"negative":  {{LineID: "l1", Amount: -1}},
		"zero":      {{LineID: "l1", Amount: 0}},
		"mixed-bad": {{LineID: "l1", Amount: 10}, {LineID: "l2", Amount: -3}},
	}
	for name, lines := range cases {
		if _, err := f.Calculate("b-invalid", lines); !errors.Is(err, impl.ErrInvalidLine) {
			t.Fatalf("%s: err=%v, want ErrInvalidLine", name, err)
		}
	}
	status, err := f.BatchStatus("b-invalid")
	if err != nil || status != impl.BatchDraft {
		t.Fatalf("batch status after rejected calculations = %q, %v; want draft", status, err)
	}
	v, err := f.Calculate("b-invalid", suppFinLines())
	if err != nil {
		t.Fatalf("valid Calculate after rejections: %v", err)
	}
	if v.Status != impl.VersionDraft {
		t.Fatalf("new version status = %q, want draft", v.Status)
	}
}

func TestSuppFinCreateBatchValidationAndDuplicate(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	if _, err := f.CreateBatch("", "2026-02"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty batch id err = %v, want ErrInvalidArgument", err)
	}
	if _, err := f.CreateBatch("b-x", ""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty period err = %v, want ErrInvalidArgument", err)
	}
	b1, err := f.CreateBatch("b-dup", "2026-02")
	if err != nil {
		t.Fatalf("first CreateBatch: %v", err)
	}
	if _, err := f.CreateBatch("b-dup", "2026-03"); !errors.Is(err, impl.ErrBatchExists) {
		t.Fatalf("duplicate CreateBatch err = %v, want ErrBatchExists", err)
	}
	got, err := f.GetBatch("b-dup")
	if err != nil {
		t.Fatalf("GetBatch: %v", err)
	}
	if got.Period != b1.Period || got.Status != impl.BatchDraft {
		t.Fatalf("duplicate creation mutated original batch: %+v", got)
	}
	if _, err := f.CreateBatch("b-missing-owner", "2026-02"); err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if _, err := f.Calculate("no-such-batch", suppFinLines()); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("Calculate missing batch err = %v, want ErrBatchNotFound", err)
	}
}

func TestSuppFinExportStateMatrix(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	const batchID, period = "b-export", "2026-03"
	if _, err := f.CreateBatch(batchID, period); err != nil {
		t.Fatal(err)
	}
	v1, err := f.Calculate(batchID, suppFinLines())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ExportBill(v1.ID); !errors.Is(err, impl.ErrVersionNotDraft) {
		t.Fatalf("export draft err = %v, want ErrVersionNotDraft", err)
	}
	if _, err := f.ExportBill("VB-NOPE"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("export missing err = %v, want ErrVersionNotFound", err)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ActivateVersion(batchID, v1.ID); err != nil {
		t.Fatal(err)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil || !reflect.DeepEqual(exported, suppFinLines()) {
		t.Fatalf("export current v1 = %+v, %v", exported, err)
	}
	if _, err := f.MarkSent(batchID, v1.ID); err != nil {
		t.Fatal(err)
	}
	if exported, err := f.ExportBill(v1.ID); err != nil || !reflect.DeepEqual(exported, suppFinLines()) {
		t.Fatalf("export sent v1 = %+v, %v", exported, err)
	}

	v2, err := f.Rerun(batchID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ActivateVersion(batchID, v2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ExportBill(v2.ID); err != nil {
		t.Fatalf("export current v2: %v", err)
	}

	v3, err := f.Rerun(batchID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ActivateVersion(batchID, v3.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ExportBill(v2.ID); !errors.Is(err, impl.ErrVersionVoided) {
		t.Fatalf("export voided v2 err = %v, want ErrVersionVoided", err)
	}
	if _, err := f.ActivateVersion(batchID, v2.ID); !errors.Is(err, impl.ErrVersionVoided) {
		t.Fatalf("reactivate voided v2 err = %v, want ErrVersionVoided", err)
	}
	if status, _ := f.VersionStatus(v1.ID); status != impl.VersionSent {
		t.Fatalf("v1 status = %q, want sent", status)
	}
}

func TestSuppFinMarkSentIdempotentReturnsFirstResult(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	v1 := suppFinSentVersion(t, f, "b-send-idem", "2026-04", suppFinLines())

	first, err := f.MarkSent("b-send-idem", v1.ID)
	if err != nil {
		t.Fatalf("repeat MarkSent: %v", err)
	}
	again, err := f.MarkSent("b-send-idem", v1.ID)
	if err != nil {
		t.Fatalf("second repeat MarkSent: %v", err)
	}
	if !reflect.DeepEqual(again, first) {
		t.Fatalf("repeated sent views differ:\nfirst=%+v\nagain=%+v", first, again)
	}
	if first.Status != impl.VersionSent || !reflect.DeepEqual(first.Lines, suppFinLines()) {
		t.Fatalf("first sent view unexpected: %+v", first)
	}
	// 发送后追加贷项，重复发送仍返回第一次的冻结结果（行快照不变）。
	if _, err := f.AppendCredit(v1.ID, impl.CreditAdjustment{ID: "c1", Amount: -50, Reason: "credit"}); err != nil {
		t.Fatalf("AppendCredit: %v", err)
	}
	repeat, err := f.MarkSent("b-send-idem", v1.ID)
	if err != nil {
		t.Fatalf("MarkSent after credit: %v", err)
	}
	if !reflect.DeepEqual(repeat.Lines, suppFinLines()) {
		t.Fatalf("repeat MarkSent lines changed: %+v", repeat.Lines)
	}
	current, ok, err := f.CurrentVersion("2026-04")
	if err != nil || ok {
		t.Fatalf("CurrentVersion after send = %+v ok=%v err=%v; want empty", current, ok, err)
	}
}

func TestSuppFinCreditCapRejectsWholeAdjustment(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	lines := []impl.BillLine{{LineID: "l1", Description: "only", Amount: 100}}
	v1 := suppFinSentVersion(t, f, "b-credit-cap", "2026-05", lines)

	if _, err := f.AppendCredit(v1.ID, impl.CreditAdjustment{ID: "c-60", Amount: -60, Reason: "first"}); err != nil {
		t.Fatalf("credit -60: %v", err)
	}
	// 累计 110 > 可调金额 100：整笔拒绝。
	_, err := f.AppendCredit(v1.ID, impl.CreditAdjustment{ID: "c-50", Amount: -50, Reason: "over cap"})
	if !errors.Is(err, impl.ErrCreditExceedsLimit) {
		t.Fatalf("over-cap credit err = %v, want ErrCreditExceedsLimit", err)
	}
	credits, err := f.GetCredits(v1.ID)
	if err != nil || len(credits) != 1 || credits[0].ID != "c-60" {
		t.Fatalf("credits after rejected adjustment = %+v err=%v; want only c-60", credits, err)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil || !reflect.DeepEqual(exported, lines) {
		t.Fatalf("lines mutated by credits: %+v err=%v", exported, err)
	}

	// 边界：累计恰好等于可调金额允许。
	f2 := impl.NewFinanceBillingRun()
	v2 := suppFinSentVersion(t, f2, "b-credit-eq", "2026-06", lines)
	if _, err := f2.AppendCredit(v2.ID, impl.CreditAdjustment{ID: "c-100", Amount: -100, Reason: "exact"}); err != nil {
		t.Fatalf("exact-limit credit should pass: %v", err)
	}

	// 未发送版本追加贷项一律拒绝。
	f3 := impl.NewFinanceBillingRun()
	if _, err := f3.CreateBatch("b-credit-unsent", "2026-07"); err != nil {
		t.Fatal(err)
	}
	draft, err := f3.Calculate("b-credit-unsent", lines)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f3.AppendCredit(draft.ID, impl.CreditAdjustment{ID: "c", Amount: -1}); !errors.Is(err, impl.ErrCreditOnUnsent) {
		t.Fatalf("credit on draft err = %v, want ErrCreditOnUnsent", err)
	}
}

func TestSuppFinCancelClearsDraftAndRequiresRereview(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	const batchID, period = "b-cancel", "2026-08"
	if _, err := f.CreateBatch(batchID, period); err != nil {
		t.Fatal(err)
	}
	v1, err := f.Calculate(batchID, suppFinLines())
	if err != nil {
		t.Fatal(err)
	}
	if err := f.CancelCalculation(batchID); err != nil {
		t.Fatalf("CancelCalculation: %v", err)
	}
	if status, _ := f.BatchStatus(batchID); status != impl.BatchDraft {
		t.Fatalf("batch status after cancel = %q, want draft", status)
	}
	if _, err := f.VersionStatus(v1.ID); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("cancelled draft status err = %v, want ErrVersionNotFound", err)
	}
	if _, err := f.ExportBill(v1.ID); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("export cancelled draft err = %v, want ErrVersionNotFound", err)
	}
	if _, ok, err := f.CurrentVersion(period); err != nil || ok {
		t.Fatalf("current after cancel = ok=%v err=%v; want empty", ok, err)
	}
	// 取消后再计算必须重新复核。
	v2, err := f.Calculate(batchID, suppFinLines())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.ActivateVersion(batchID, v2.ID); !errors.Is(err, impl.ErrReviewRequired) {
		t.Fatalf("activate after cancel without review err = %v, want ErrReviewRequired", err)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ActivateVersion(batchID, v2.ID); err != nil {
		t.Fatalf("activate after re-review: %v", err)
	}
	// 非计算中状态取消返回 ErrBatchNotCalculating。
	if err := f.CancelCalculation(batchID); !errors.Is(err, impl.ErrBatchNotCalculating) {
		t.Fatalf("cancel effective batch err = %v, want ErrBatchNotCalculating", err)
	}
}

func TestSuppFinCancelAfterRerunKeepsSentVersion(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	v1 := suppFinSentVersion(t, f, "b-cancel-rerun", "2026-09", suppFinLines())
	v2, err := f.Rerun("b-cancel-rerun")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.CancelCalculation("b-cancel-rerun"); err != nil {
		t.Fatalf("CancelCalculation after rerun: %v", err)
	}
	if status, _ := f.BatchStatus("b-cancel-rerun"); status != impl.BatchEffective {
		t.Fatalf("batch status after cancel-rerun = %q, want effective (pre-round)", status)
	}
	if _, err := f.VersionStatus(v2.ID); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("rerun draft after cancel err = %v, want ErrVersionNotFound", err)
	}
	if status, err := f.VersionStatus(v1.ID); err != nil || status != impl.VersionSent {
		t.Fatalf("sent v1 after cancel = %q, %v; want sent", status, err)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil || !reflect.DeepEqual(exported, suppFinLines()) {
		t.Fatalf("sent v1 lines after cancel = %+v, %v", exported, err)
	}
}

func TestSuppFinSnapshotRestoreReturnsCreditsAndCurrent(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	const batchID, period = "b-snap-credit", "2026-10"
	v1 := suppFinSentVersion(t, f, batchID, period, suppFinLines())
	credit := impl.CreditAdjustment{ID: "c-snap-1", Amount: -50, Reason: "snapshot credit"}
	if _, err := f.AppendCredit(v1.ID, credit); err != nil {
		t.Fatal(err)
	}
	v2, err := f.Rerun(batchID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ActivateVersion(batchID, v2.ID); err != nil {
		t.Fatal(err)
	}
	snapshot, err := f.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	// 快照之后制造新状态：v2 发送、再追加贷项。
	if _, err := f.MarkSent(batchID, v2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AppendCredit(v1.ID, impl.CreditAdjustment{ID: "c-after", Amount: -10, Reason: "after snapshot"}); err != nil {
		t.Fatal(err)
	}
	if err := f.Restore(snapshot); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	if status, _ := f.VersionStatus(v2.ID); status != impl.VersionCurrent {
		t.Fatalf("v2 after restore = %q, want current", status)
	}
	current, ok, err := f.CurrentVersion(period)
	if err != nil || !ok || current.ID != v2.ID {
		t.Fatalf("current after restore = %+v ok=%v err=%v", current, ok, err)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil || !reflect.DeepEqual(exported, suppFinLines()) {
		t.Fatalf("v1 lines after restore = %+v, %v", exported, err)
	}
	credits, err := f.GetCredits(v1.ID)
	if err != nil || len(credits) != 1 || credits[0] != credit {
		t.Fatalf("credits after restore = %+v, %v; want exactly %+v", credits, err, credit)
	}
	if status, _ := f.VersionStatus(v1.ID); status != impl.VersionSent {
		t.Fatalf("v1 status after restore = %q, want sent", status)
	}
	if err := f.Restore([]byte("{not-json")); err == nil {
		t.Fatal("Restore with corrupt data expected error")
	}
}

func TestSuppFinConcurrentActivationSingleCurrentMany(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	const period = "2026-11-cr"
	const perBatch = 6
	batches := []string{"b-cr-a", "b-cr-b"}
	for _, batchID := range batches {
		if _, err := f.CreateBatch(batchID, period); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < perBatch; i++ {
			v, err := f.Calculate(batchID, suppFinLines())
			if err != nil {
				t.Fatalf("Calculate %s#%d: %v", batchID, i, err)
			}
			if err := f.SubmitReview(batchID); err != nil {
				t.Fatalf("SubmitReview %s#%d: %v", batchID, i, err)
			}
			_ = v
		}
	}

	// 重新收集全部已复核草稿（ListPeriodVersions 按序号返回）。
	versions := f.ListPeriodVersions(period)
	if len(versions) != 2*perBatch {
		t.Fatalf("version count = %d, want %d", len(versions), 2*perBatch)
	}
	owner := map[string]string{}
	for _, v := range versions {
		owner[v.ID] = v.BatchID
	}

	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make([]error, len(versions))
	wg.Add(len(versions))
	for i, v := range versions {
		go func(i int, v impl.BillVersion) {
			defer wg.Done()
			<-start
			_, errs[i] = f.ActivateVersion(owner[v.ID], v.ID)
		}(i, v)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("activation #%d (%s) returned error: %v", i, versions[i].ID, err)
		}
	}

	currentCount, voidedCount := 0, 0
	for _, v := range f.ListPeriodVersions(period) {
		switch v.Status {
		case impl.VersionCurrent:
			currentCount++
		case impl.VersionVoided:
			voidedCount++
		}
	}
	if currentCount != 1 {
		t.Fatalf("current count = %d, want exactly 1 (voided=%d)", currentCount, voidedCount)
	}
	current, ok, err := f.CurrentVersion(period)
	if err != nil || !ok {
		t.Fatalf("CurrentVersion = %+v ok=%v err=%v", current, ok, err)
	}
	if current.Status != impl.VersionCurrent {
		t.Fatalf("CurrentVersion status = %q", current.Status)
	}
}

func TestSuppFinConcurrentMarkSentSameVersion(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	v1 := suppFinSentVersion(t, f, "b-send-race", "2026-12", suppFinLines())
	// suppFinSentVersion 已经发送过一次；这里并发重复发送同一已发送版本，
	// 全部应幂等返回第一次结果且无竞争。
	const n = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	views := make([]impl.SentBill, n)
	errs := make([]error, n)
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			views[i], errs[i] = f.MarkSent("b-send-race", v1.ID)
		}(i)
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("MarkSent #%d: %v", i, err)
		}
		if !reflect.DeepEqual(views[i].Lines, suppFinLines()) {
			t.Fatalf("MarkSent #%d lines mismatch", i)
		}
	}
	status, _ := f.VersionStatus(v1.ID)
	if status != impl.VersionSent {
		t.Fatalf("status = %q, want sent", status)
	}
}

func TestSuppFinSendActivateRaceCorrelation(t *testing.T) {
	const rounds = 60
	for round := 0; round < rounds; round++ {
		f := impl.NewFinanceBillingRun()
		batchID := fmt.Sprintf("b-race9-%d", round)
		period := fmt.Sprintf("2026-race9-%d", round)
		if _, err := f.CreateBatch(batchID, period); err != nil {
			t.Fatal(err)
		}
		v1, err := f.Calculate(batchID, suppFinLines())
		if err != nil {
			t.Fatal(err)
		}
		if err := f.SubmitReview(batchID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.ActivateVersion(batchID, v1.ID); err != nil {
			t.Fatal(err)
		}
		v2, err := f.Rerun(batchID)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.SubmitReview(batchID); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		var wg sync.WaitGroup
		var markErr, actErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, markErr = f.MarkSent(batchID, v1.ID)
		}()
		go func() {
			defer wg.Done()
			<-start
			_, actErr = f.ActivateVersion(batchID, v2.ID)
		}()
		close(start)
		wg.Wait()

		// 不变量：v2 一定成为唯一当前版本；账期内至多一个 current。
		v2Status, err := f.VersionStatus(v2.ID)
		if err != nil || v2Status != impl.VersionCurrent {
			t.Fatalf("round %d: v2 status=%q err=%v, want current (markErr=%v actErr=%v)",
				round, v2Status, err, markErr, actErr)
		}
		current, ok, err := f.CurrentVersion(period)
		if err != nil || !ok || current.ID != v2.ID {
			t.Fatalf("round %d: current=%+v ok=%v err=%v", round, current, ok, err)
		}
		currentCount := 0
		for _, v := range f.ListPeriodVersions(period) {
			if v.Status == impl.VersionCurrent {
				currentCount++
			}
		}
		if currentCount != 1 {
			t.Fatalf("round %d: currentCount=%d want 1", round, currentCount)
		}

		v1Status, _ := f.VersionStatus(v1.ID)
		if markErr == nil {
			// 发送先提交：v1 已发送只读且行快照不变。
			if v1Status != impl.VersionSent {
				t.Fatalf("round %d: mark ok but v1 status=%q want sent", round, v1Status)
			}
			exported, err := f.ExportBill(v1.ID)
			if err != nil || !reflect.DeepEqual(exported, suppFinLines()) {
				t.Fatalf("round %d: sent v1 export=%+v err=%v", round, exported, err)
			}
		} else {
			// 激活先提交：发送目标已不是当前版本，返回冲突且 v1 已作废。
			if !errors.Is(markErr, impl.ErrVersionNotCurrent) {
				t.Fatalf("round %d: markErr=%v want ErrVersionNotCurrent", round, markErr)
			}
			if v1Status != impl.VersionVoided {
				t.Fatalf("round %d: conflict but v1 status=%q want voided", round, v1Status)
			}
			if _, err := f.ExportBill(v1.ID); !errors.Is(err, impl.ErrVersionVoided) {
				t.Fatalf("round %d: export v1 err=%v want ErrVersionVoided", round, err)
			}
		}
		if actErr != nil {
			t.Fatalf("round %d: Activate v2 must always succeed, got %v", round, actErr)
		}
	}
}

func TestSuppFinAdjustmentLeavesTraceOnSentOriginal(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	const batchID, period = "b-adjust", "2026-13"
	v1 := suppFinSentVersion(t, f, batchID, period, suppFinLines())

	adjusted := []impl.BillLine{
		{LineID: "line-1", Description: "subscription", Amount: 1000},
		{LineID: "line-2", Description: "usage corrected", Amount: 300},
		{LineID: "line-3", Description: "late fee", Amount: 50},
	}
	v2, err := f.Calculate(batchID, adjusted)
	if err != nil {
		t.Fatalf("adjustment Calculate: %v", err)
	}
	trace, err := f.GetTrace(v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range trace {
		if strings.Contains(entry, v2.ID) {
			found = true
		}
	}
	if !found {
		t.Fatalf("original sent version trace missing adjustment ref %s: %v", v2.ID, trace)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatal(err)
	}
	result, err := f.ActivateVersion(batchID, v2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.VoidedVersionID != "" {
		t.Fatalf("activating adjustment after send voided %q; want no unsent old current", result.VoidedVersionID)
	}
	if status, _ := f.VersionStatus(v1.ID); status != impl.VersionSent {
		t.Fatalf("original v1 status = %q, want sent readonly", status)
	}
	original, err := f.ExportBill(v1.ID)
	if err != nil || !reflect.DeepEqual(original, suppFinLines()) {
		t.Fatalf("original v1 lines rewritten: %+v err=%v", original, err)
	}
	newLines, err := f.ExportBill(v2.ID)
	if err != nil || !reflect.DeepEqual(newLines, adjusted) {
		t.Fatalf("adjustment v2 lines = %+v err=%v", newLines, err)
	}
}

func TestSuppFinReturnedSlicesAreDefensiveCopies(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	const batchID, period = "b-copy", "2026-14"
	v1 := suppFinSentVersion(t, f, batchID, period, suppFinLines())

	sent, err := f.MarkSent(batchID, v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	sent.Lines[0].Amount = 999999
	sent.Credits = append(sent.Credits, impl.CreditAdjustment{ID: "hack", Amount: 1})
	exported, err := f.ExportBill(v1.ID)
	if err != nil || exported[0].Amount != 1000 {
		t.Fatalf("internal snapshot aliased caller slice: %+v err=%v", exported, err)
	}

	v2, err := f.Rerun(batchID)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.SubmitReview(batchID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ActivateVersion(batchID, v2.ID); err != nil {
		t.Fatal(err)
	}
	current, ok, err := f.CurrentVersion(period)
	if err != nil || !ok {
		t.Fatalf("CurrentVersion: %+v ok=%v err=%v", current, ok, err)
	}
	current.Lines[1].Amount = -1
	exported2, err := f.ExportBill(v2.ID)
	if err != nil || exported2[1].Amount != 250 {
		t.Fatalf("current lines aliased: %+v err=%v", exported2, err)
	}
}

func TestSuppFinConcurrentCreditCapAtomic(t *testing.T) {
	f := impl.NewFinanceBillingRun()
	lines := []impl.BillLine{{LineID: "l1", Description: "big", Amount: 1000}}
	v1 := suppFinSentVersion(t, f, "b-credit-concurrent", "2026-15", lines)

	const n = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted, rejected := 0, 0
	rejectOK := true
	wg.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := f.AppendCredit(v1.ID, impl.CreditAdjustment{
				ID:     fmt.Sprintf("c-%02d", i),
				Amount: -60,
				Reason: "concurrent credit",
			})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				accepted++
			} else if errors.Is(err, impl.ErrCreditExceedsLimit) {
				rejected++
			} else {
				rejectOK = false
				t.Errorf("credit #%d unexpected error: %v", i, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	// 每张贷项调减 60，账单可调总额 1000：最多接受 16 笔（960），第 17 笔起整笔拒绝。
	if accepted != 16 || rejected != 4 || !rejectOK {
		t.Fatalf("accepted=%d rejected=%d rejectOK=%v; want 16/4/true", accepted, rejected, rejectOK)
	}
	credits, err := f.GetCredits(v1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(credits) != 16 {
		t.Fatalf("stored credits = %d, want 16", len(credits))
	}
	total := int64(0)
	for _, c := range credits {
		total += -c.Amount
	}
	if total != 960 || total > 1000 {
		t.Fatalf("cumulative credit magnitude = %d, want 960 (<=1000)", total)
	}
	exported, err := f.ExportBill(v1.ID)
	if err != nil || !reflect.DeepEqual(exported, lines) {
		t.Fatalf("original lines changed under concurrent credits: %+v err=%v", exported, err)
	}
}
