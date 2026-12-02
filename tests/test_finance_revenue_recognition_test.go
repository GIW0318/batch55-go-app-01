package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-finance-01"
)

func mustRegisterContract(t *testing.T, f *impl.FinanceRevenueRecognition, contractID string, total int64) impl.Contract {
	t.Helper()
	contract, err := f.RegisterContract(contractID, total)
	if err != nil {
		t.Fatalf("RegisterContract(%q,%d) failed: %v", contractID, total, err)
	}
	return contract
}

func mustAddObligation(t *testing.T, f *impl.FinanceRevenueRecognition, contractID, obligationID string, price int64) impl.Obligation {
	t.Helper()
	obligation, err := f.AddObligation(contractID, obligationID, price)
	if err != nil {
		t.Fatalf("AddObligation(%q,%q,%d) failed: %v", contractID, obligationID, price, err)
	}
	return obligation
}

func mustGeneratePlan(t *testing.T, f *impl.FinanceRevenueRecognition, contractID string) impl.AllocationPlan {
	t.Helper()
	plan, err := f.GeneratePlan(contractID)
	if err != nil {
		t.Fatalf("GeneratePlan(%q) failed: %v", contractID, err)
	}
	return plan
}

func mustActivatePlan(t *testing.T, f *impl.FinanceRevenueRecognition, contractID string) {
	t.Helper()
	if err := f.ActivatePlan(contractID); err != nil {
		t.Fatalf("ActivatePlan(%q) failed: %v", contractID, err)
	}
}

func mustRecognize(t *testing.T, f *impl.FinanceRevenueRecognition, obligationID, period string, amount int64) impl.RecognitionRecord {
	t.Helper()
	record, err := f.Recognize(obligationID, period, amount)
	if err != nil {
		t.Fatalf("Recognize(%q,%q,%d) failed: %v", obligationID, period, amount, err)
	}
	return record
}

func allocationOf(t *testing.T, plan impl.AllocationPlan, obligationID string) int64 {
	t.Helper()
	for _, allocation := range plan.Allocations {
		if allocation.ObligationID == obligationID {
			return allocation.Amount
		}
	}
	t.Fatalf("plan v%d has no allocation for %q: %+v", plan.Version, obligationID, plan.Allocations)
	return 0
}

func planSum(plan impl.AllocationPlan) int64 {
	var total int64
	for _, allocation := range plan.Allocations {
		total += allocation.Amount
	}
	return total
}

func newTwoObligationStudy(t *testing.T) *impl.FinanceRevenueRecognition {
	t.Helper()
	f := impl.NewFinanceRevenueRecognition()
	mustRegisterContract(t, f, "C-1", 1000)
	mustAddObligation(t, f, "C-1", "ob-a", 600)
	mustAddObligation(t, f, "C-1", "ob-b", 400)
	mustGeneratePlan(t, f, "C-1")
	mustActivatePlan(t, f, "C-1")
	return f
}

func TestRegisterContractValidation(t *testing.T) {
	f := impl.NewFinanceRevenueRecognition()
	contract := mustRegisterContract(t, f, "C-1", 1000)
	if contract.ID != "C-1" || contract.Total != 1000 {
		t.Fatalf("contract = %+v", contract)
	}
	if _, err := f.RegisterContract("C-1", 500); !errors.Is(err, impl.ErrContractExists) {
		t.Fatalf("duplicate contract error = %v, want ErrContractExists", err)
	}
	if _, err := f.RegisterContract("C-2", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero total error = %v, want ErrInvalidAmount", err)
	}
	if _, err := f.RegisterContract("", 100); !errors.Is(err, impl.ErrInvalidContract) {
		t.Fatalf("empty contract id error = %v, want ErrInvalidContract", err)
	}
}

func TestAddObligationValidation(t *testing.T) {
	f := impl.NewFinanceRevenueRecognition()
	mustRegisterContract(t, f, "C-1", 1000)
	first := mustAddObligation(t, f, "C-1", "ob-a", 600)
	if first.State != impl.ObligationStateNotStarted || first.Confirmed != 0 {
		t.Fatalf("new obligation = %+v", first)
	}
	mustAddObligation(t, f, "C-1", "ob-b", 400)
	if _, err := f.AddObligation("C-1", "ob-a", 100); !errors.Is(err, impl.ErrObligationExists) {
		t.Fatalf("duplicate obligation error = %v, want ErrObligationExists", err)
	}
	if _, err := f.AddObligation("C-1", "ob-c", 0); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero standalone price error = %v, want ErrInvalidAmount", err)
	}
	if _, err := f.AddObligation("missing", "ob-d", 100); !errors.Is(err, impl.ErrContractNotFound) {
		t.Fatalf("unknown contract error = %v, want ErrContractNotFound", err)
	}
}

func TestGeneratePlanSplitsByStandalonePrice(t *testing.T) {
	f := impl.NewFinanceRevenueRecognition()
	mustRegisterContract(t, f, "C-1", 1000)
	mustAddObligation(t, f, "C-1", "ob-a", 600)
	mustAddObligation(t, f, "C-1", "ob-b", 400)
	plan := mustGeneratePlan(t, f, "C-1")
	if plan.Version != 1 || plan.State != impl.PlanStateDraft || plan.Total != 1000 {
		t.Fatalf("plan = %+v", plan)
	}
	if got := allocationOf(t, plan, "ob-a"); got != 600 {
		t.Fatalf("ob-a allocation = %d, want 600", got)
	}
	if got := allocationOf(t, plan, "ob-b"); got != 400 {
		t.Fatalf("ob-b allocation = %d, want 400", got)
	}
	if got := planSum(plan); got != 1000 {
		t.Fatalf("plan sum = %d, want 1000", got)
	}
}

func TestActivatePlanRequiredBeforeRecognition(t *testing.T) {
	f := impl.NewFinanceRevenueRecognition()
	mustRegisterContract(t, f, "C-1", 1000)
	mustAddObligation(t, f, "C-1", "ob-a", 600)
	mustAddObligation(t, f, "C-1", "ob-b", 400)
	if _, err := f.Recognize("ob-a", "2026-01", 100); !errors.Is(err, impl.ErrNoActivePlan) {
		t.Fatalf("recognition without active plan error = %v, want ErrNoActivePlan", err)
	}
	mustGeneratePlan(t, f, "C-1")
	mustActivatePlan(t, f, "C-1")
	active, err := f.ActivePlan("C-1")
	if err != nil || active.Version != 1 || active.State != impl.PlanStateActive {
		t.Fatalf("active plan = %+v, %v", active, err)
	}
	if err := f.ActivatePlan("C-1"); !errors.Is(err, impl.ErrPlanState) {
		t.Fatalf("second activation error = %v, want ErrPlanState", err)
	}
}

func TestRecognizeUpdatesObligation(t *testing.T) {
	f := newTwoObligationStudy(t)
	record := mustRecognize(t, f, "ob-a", "2026-01", 300)
	if record.ObligationID != "ob-a" || record.Period != "2026-01" || record.Amount != 300 || record.PlanVersion != 1 {
		t.Fatalf("recognition record = %+v", record)
	}
	if got := f.Confirmed("ob-a"); got != 300 {
		t.Fatalf("confirmed = %d, want 300", got)
	}
	obligation, ok := f.Obligation("ob-a")
	if !ok || obligation.State != impl.ObligationStateInProgress || obligation.Confirmed != 300 {
		t.Fatalf("obligation after recognition = %+v, %v", obligation, ok)
	}
}

func TestDuplicateRecognitionRejected(t *testing.T) {
	f := newTwoObligationStudy(t)
	mustRecognize(t, f, "ob-a", "2026-01", 300)
	if _, err := f.Recognize("ob-a", "2026-01", 1); !errors.Is(err, impl.ErrAlreadyRecognized) {
		t.Fatalf("duplicate recognition error = %v, want ErrAlreadyRecognized", err)
	}
	if got := f.Confirmed("ob-a"); got != 300 {
		t.Fatalf("confirmed after duplicate = %d, want 300", got)
	}
}

func TestOverRecognitionRejected(t *testing.T) {
	f := newTwoObligationStudy(t)
	if _, err := f.Recognize("ob-a", "2026-01", 601); !errors.Is(err, impl.ErrOverRecognize) {
		t.Fatalf("over recognition error = %v, want ErrOverRecognize", err)
	}
	if got := f.Confirmed("ob-a"); got != 0 {
		t.Fatalf("confirmed after rejected over recognition = %d, want 0", got)
	}
	mustRecognize(t, f, "ob-a", "2026-01", 600)
	obligation, ok := f.Obligation("ob-a")
	if !ok || obligation.State != impl.ObligationStateRecognized {
		t.Fatalf("fully recognized obligation = %+v, %v", obligation, ok)
	}
}

func TestChangeContractReallocatesOnlyOpenBalance(t *testing.T) {
	f := newTwoObligationStudy(t)
	mustRecognize(t, f, "ob-a", "2026-01", 300)
	changed, err := f.ChangeContract("C-1", 200)
	if err != nil {
		t.Fatalf("ChangeContract failed: %v", err)
	}
	if changed.Version != 2 || changed.Total != 1200 || changed.State != impl.PlanStateActive {
		t.Fatalf("changed plan = %+v", changed)
	}
	if got := allocationOf(t, changed, "ob-a"); got != 840 {
		t.Fatalf("ob-a new allocation = %d, want 840", got)
	}
	if got := allocationOf(t, changed, "ob-b"); got != 360 {
		t.Fatalf("ob-b new allocation = %d, want 360", got)
	}
	if got := planSum(changed); got != 1200 {
		t.Fatalf("changed plan sum = %d, want 1200", got)
	}
	original, err := f.Plan("C-1", 1)
	if err != nil {
		t.Fatalf("Plan(1) failed: %v", err)
	}
	if got := allocationOf(t, original, "ob-a"); got != 600 {
		t.Fatalf("original ob-a allocation = %d, want 600", got)
	}
	if got := f.Confirmed("ob-a"); got != 300 {
		t.Fatalf("confirmed after contract change = %d, want 300", got)
	}
}

func TestChangeContractKeepsConfirmedAmount(t *testing.T) {
	f := newTwoObligationStudy(t)
	mustRecognize(t, f, "ob-a", "2026-01", 300)
	if _, err := f.ChangeContract("C-1", 200); err != nil {
		t.Fatalf("ChangeContract failed: %v", err)
	}
	if got := f.Confirmed("ob-a"); got != 300 {
		t.Fatalf("confirmed before new recognition = %d, want 300", got)
	}
	if _, err := f.Recognize("ob-a", "2026-02", 541); !errors.Is(err, impl.ErrOverRecognize) {
		t.Fatalf("over recognition after change error = %v, want ErrOverRecognize", err)
	}
	mustRecognize(t, f, "ob-a", "2026-02", 540)
	if got := f.Confirmed("ob-a"); got != 840 {
		t.Fatalf("confirmed after second recognition = %d, want 840", got)
	}
}

func TestPlanVersionsAndSupersededState(t *testing.T) {
	f := newTwoObligationStudy(t)
	mustRecognize(t, f, "ob-a", "2026-01", 300)
	if _, err := f.ChangeContract("C-1", 200); err != nil {
		t.Fatalf("ChangeContract failed: %v", err)
	}
	versions := f.PlanVersions("C-1")
	if len(versions) != 2 || versions[0] != 1 || versions[1] != 2 {
		t.Fatalf("plan versions = %+v", versions)
	}
	first, err := f.Plan("C-1", 1)
	if err != nil || first.State != impl.PlanStateSuperseded {
		t.Fatalf("first plan = %+v, %v", first, err)
	}
	second, err := f.Plan("C-1", 2)
	if err != nil || second.State != impl.PlanStateActive {
		t.Fatalf("second plan = %+v, %v", second, err)
	}
	if _, err := f.Plan("C-1", 9); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan error = %v, want ErrPlanNotFound", err)
	}
}

func TestTailDifferenceKeepsContractTotal(t *testing.T) {
	f := impl.NewFinanceRevenueRecognition()
	mustRegisterContract(t, f, "C-2", 1000)
	mustAddObligation(t, f, "C-2", "ob-a", 1)
	mustAddObligation(t, f, "C-2", "ob-b", 1)
	mustAddObligation(t, f, "C-2", "ob-c", 1)
	plan := mustGeneratePlan(t, f, "C-2")
	if got := planSum(plan); got != 1000 {
		t.Fatalf("plan sum = %d, want 1000", got)
	}
	for _, allocation := range plan.Allocations {
		if allocation.Amount != 333 && allocation.Amount != 334 {
			t.Fatalf("allocation = %+v, want 333 or 334", allocation)
		}
	}
	if got := allocationOf(t, plan, "ob-a"); got != 334 {
		t.Fatalf("ob-a allocation = %d, want 334 as the deterministic remainder holder", got)
	}
}

func TestClosedPeriodRejectsRecognition(t *testing.T) {
	f := newTwoObligationStudy(t)
	if err := f.ClosePeriod("2026-03"); err != nil {
		t.Fatalf("ClosePeriod failed: %v", err)
	}
	if _, err := f.Recognize("ob-a", "2026-03", 100); !errors.Is(err, impl.ErrPeriodClosed) {
		t.Fatalf("closed period recognition error = %v, want ErrPeriodClosed", err)
	}
	if got := f.Confirmed("ob-a"); got != 0 {
		t.Fatalf("confirmed after closed period rejection = %d, want 0", got)
	}
	if err := f.OpenPeriod("2026-03"); err != nil {
		t.Fatalf("OpenPeriod failed: %v", err)
	}
	mustRecognize(t, f, "ob-a", "2026-03", 100)
}

func TestAdjustmentRequiresApproval(t *testing.T) {
	f := newTwoObligationStudy(t)
	note, err := f.SubmitAdjustment(impl.AdjustmentNote{
		ID:           "adj-1",
		ContractID:   "C-1",
		ObligationID: "ob-a",
		Period:       "2026-04",
		Amount:       30,
	})
	if err != nil {
		t.Fatalf("SubmitAdjustment failed: %v", err)
	}
	if note.State != impl.AdjustmentStatePending {
		t.Fatalf("submitted note = %+v", note)
	}
	if _, err := f.SubmitAdjustment(impl.AdjustmentNote{
		ID: "adj-1", ContractID: "C-1", ObligationID: "ob-a", Period: "2026-04", Amount: 30,
	}); !errors.Is(err, impl.ErrAdjustmentExists) {
		t.Fatalf("duplicate adjustment error = %v, want ErrAdjustmentExists", err)
	}
	if _, err := f.PostAdjustment("adj-1"); !errors.Is(err, impl.ErrAdjustmentState) {
		t.Fatalf("post before approval error = %v, want ErrAdjustmentState", err)
	}
	if err := f.ApproveAdjustment("adj-1"); err != nil {
		t.Fatalf("ApproveAdjustment failed: %v", err)
	}
	approved, ok := f.Adjustment("adj-1")
	if !ok || approved.State != impl.AdjustmentStateApproved {
		t.Fatalf("approved note = %+v, %v", approved, ok)
	}
}

func TestPostedAdjustmentDoesNotRewriteOriginal(t *testing.T) {
	f := newTwoObligationStudy(t)
	mustRecognize(t, f, "ob-a", "2026-01", 300)
	if _, err := f.SubmitAdjustment(impl.AdjustmentNote{
		ID: "adj-1", ContractID: "C-1", ObligationID: "ob-a", Period: "2026-02", Amount: 30,
	}); err != nil {
		t.Fatalf("SubmitAdjustment failed: %v", err)
	}
	if err := f.ApproveAdjustment("adj-1"); err != nil {
		t.Fatalf("ApproveAdjustment failed: %v", err)
	}
	adjustmentRecord, err := f.PostAdjustment("adj-1")
	if err != nil {
		t.Fatalf("PostAdjustment failed: %v", err)
	}
	if adjustmentRecord.Period != "2026-02" || adjustmentRecord.Amount != 30 {
		t.Fatalf("adjustment record = %+v", adjustmentRecord)
	}
	original := f.RecordsForPeriod("2026-01")
	if len(original) != 1 || original[0].Amount != 300 {
		t.Fatalf("original period records = %+v", original)
	}
	if got := f.Confirmed("ob-a"); got != 330 {
		t.Fatalf("confirmed after adjustment = %d, want 330", got)
	}
	if _, err := f.PostAdjustment("adj-1"); !errors.Is(err, impl.ErrAdjustmentState) {
		t.Fatalf("second post error = %v, want ErrAdjustmentState", err)
	}
}

func TestRecordsForPeriodDeterministicOrder(t *testing.T) {
	f := newTwoObligationStudy(t)
	mustRecognize(t, f, "ob-b", "2026-05", 100)
	mustRecognize(t, f, "ob-a", "2026-05", 200)
	records := f.RecordsForPeriod("2026-05")
	if len(records) != 2 {
		t.Fatalf("records = %+v", records)
	}
	if records[0].ObligationID != "ob-a" || records[0].Amount != 200 {
		t.Fatalf("records[0] = %+v", records[0])
	}
	if records[1].ObligationID != "ob-b" || records[1].Amount != 100 {
		t.Fatalf("records[1] = %+v", records[1])
	}
	if got := f.RecordsForPeriod("2026-06"); len(got) != 0 {
		t.Fatalf("records for empty period = %+v", got)
	}
}
