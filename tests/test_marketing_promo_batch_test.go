package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-marketing-02"
)

func TestCreateBatchStartsDraft(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	batch, err := m.CreateBatch("batch-1", 100)
	if err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	if batch.Status != impl.BatchDraft {
		t.Fatalf("new batch status = %q, want %q", batch.Status, impl.BatchDraft)
	}
	if batch.Capacity != 100 {
		t.Fatalf("batch capacity = %d, want 100", batch.Capacity)
	}
}

func TestGenerateCodesUniqueAndCounted(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 3)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if len(codes) != 3 {
		t.Fatalf("generated %d codes, want 3", len(codes))
	}
	seen := map[string]bool{}
	for _, code := range codes {
		if seen[code] {
			t.Fatalf("duplicate generated code %q", code)
		}
		seen[code] = true
		status, err := m.CodeStatus(code)
		if err != nil {
			t.Fatalf("CodeStatus(%q) returned error: %v", code, err)
		}
		if status != impl.CodeUnallocated {
			t.Fatalf("code %q status = %q, want %q", code, status, impl.CodeUnallocated)
		}
	}
	status, err := m.BatchStatus("batch-1")
	if err != nil {
		t.Fatalf("BatchStatus returned error: %v", err)
	}
	if status != impl.BatchGenerated {
		t.Fatalf("batch status = %q, want %q", status, impl.BatchGenerated)
	}
}

func TestCapacityAndPartnerLimitsRejected(t *testing.T) {
	m := impl.NewMarketingPromoBatch(3, 2)
	if _, err := m.CreateBatch("small", 2); err != nil {
		t.Fatalf("CreateBatch(small) returned error: %v", err)
	}
	if _, err := m.GenerateCodes("small", 3); !errors.Is(err, impl.ErrBatchCapacityExceeded) {
		t.Fatalf("GenerateCodes over capacity error = %v, want ErrBatchCapacityExceeded", err)
	}

	if _, err := m.CreateBatch("full", 3); err != nil {
		t.Fatalf("CreateBatch(full) returned error: %v", err)
	}
	codes, err := m.GenerateCodes("full", 3)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "full", "partner-a", codes[:2]); err != nil {
		t.Fatalf("first Allocate returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-2", "full", "partner-a", codes[2:]); !errors.Is(err, impl.ErrPartnerLimitExceeded) {
		t.Fatalf("second Allocate for partner error = %v, want ErrPartnerLimitExceeded", err)
	}
}

func TestAllocatePutsCodesInPendingAllocation(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 2)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	alloc, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes)
	if err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	if alloc.Status != impl.AllocationPending {
		t.Fatalf("allocation status = %q, want %q", alloc.Status, impl.AllocationPending)
	}
	if alloc.PartnerID != "partner-a" || len(alloc.Codes) != 2 {
		t.Fatalf("allocation = %+v, want partner-a with 2 codes", alloc)
	}
	status, err := m.AllocationStatus("alloc-1")
	if err != nil {
		t.Fatalf("AllocationStatus returned error: %v", err)
	}
	if status != impl.AllocationPending {
		t.Fatalf("allocation status query = %q, want %q", status, impl.AllocationPending)
	}
	for _, code := range codes {
		codeStatus, err := m.CodeStatus(code)
		if err != nil {
			t.Fatalf("CodeStatus(%q) returned error: %v", code, err)
		}
		if codeStatus != impl.CodeAllocated {
			t.Fatalf("code %q status = %q, want %q", code, codeStatus, impl.CodeAllocated)
		}
	}
}

func TestDuplicateCodeAllocationRejected(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 2)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("first Allocate returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-2", "batch-1", "partner-b", []string{codes[0]}); !errors.Is(err, impl.ErrDuplicateAllocation) {
		t.Fatalf("duplicate Allocate error = %v, want ErrDuplicateAllocation", err)
	}
}

func TestConfirmAllocationMakesCodesRedeemable(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	alloc, err := m.ConfirmAllocation("alloc-1")
	if err != nil {
		t.Fatalf("ConfirmAllocation returned error: %v", err)
	}
	if alloc.Status != impl.AllocationEffective {
		t.Fatalf("allocation status = %q, want %q", alloc.Status, impl.AllocationEffective)
	}
	status, err := m.CodeStatus(codes[0])
	if err != nil {
		t.Fatalf("CodeStatus returned error: %v", err)
	}
	if status != impl.CodeRedeemable {
		t.Fatalf("code status = %q, want %q", status, impl.CodeRedeemable)
	}
}

func TestRedeemBeforeActivationRejected(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-1"); err != nil {
		t.Fatalf("ConfirmAllocation returned error: %v", err)
	}
	if _, err := m.Redeem(codes[0], "order-1", "partner-a"); !errors.Is(err, impl.ErrBatchNotActive) {
		t.Fatalf("Redeem before activation error = %v, want ErrBatchNotActive", err)
	}
	status, err := m.CodeStatus(codes[0])
	if err != nil {
		t.Fatalf("CodeStatus returned error: %v", err)
	}
	if status != impl.CodeRedeemable {
		t.Fatalf("code status after rejected redeem = %q, want %q", status, impl.CodeRedeemable)
	}
}

func TestActivateThenRedeemCapturesSnapshot(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-1"); err != nil {
		t.Fatalf("ConfirmAllocation returned error: %v", err)
	}
	if err := m.Activate("batch-1"); err != nil {
		t.Fatalf("Activate returned error: %v", err)
	}
	redemption, err := m.Redeem(codes[0], "order-7", "partner-a")
	if err != nil {
		t.Fatalf("Redeem returned error: %v", err)
	}
	if redemption.Code != codes[0] || redemption.BatchID != "batch-1" || redemption.OrderID != "order-7" || redemption.PartnerID != "partner-a" {
		t.Fatalf("redemption snapshot = %+v", redemption)
	}
	status, err := m.CodeStatus(codes[0])
	if err != nil {
		t.Fatalf("CodeStatus returned error: %v", err)
	}
	if status != impl.CodeRedeemed {
		t.Fatalf("code status = %q, want %q", status, impl.CodeRedeemed)
	}
	batchStatus, err := m.BatchStatus("batch-1")
	if err != nil {
		t.Fatalf("BatchStatus returned error: %v", err)
	}
	if batchStatus != impl.BatchPartiallyRedeemed {
		t.Fatalf("batch status = %q, want %q", batchStatus, impl.BatchPartiallyRedeemed)
	}
}

func TestRedeemSameOrderIsIdempotent(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-1"); err != nil {
		t.Fatalf("ConfirmAllocation returned error: %v", err)
	}
	if err := m.Activate("batch-1"); err != nil {
		t.Fatalf("Activate returned error: %v", err)
	}
	first, err := m.Redeem(codes[0], "order-7", "partner-a")
	if err != nil {
		t.Fatalf("first Redeem returned error: %v", err)
	}
	second, err := m.Redeem(codes[0], "order-7", "partner-a")
	if err != nil {
		t.Fatalf("repeated Redeem returned error: %v", err)
	}
	if first != second {
		t.Fatalf("repeated Redeem = %+v, want %+v", second, first)
	}
	report, err := m.Reconcile("batch-1")
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}
	if report.Redeemed != 1 {
		t.Fatalf("reconciled redeemed = %d, want 1", report.Redeemed)
	}
}

func TestRedeemDifferentOrderRejected(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-1"); err != nil {
		t.Fatalf("ConfirmAllocation returned error: %v", err)
	}
	if err := m.Activate("batch-1"); err != nil {
		t.Fatalf("Activate returned error: %v", err)
	}
	if _, err := m.Redeem(codes[0], "order-7", "partner-a"); err != nil {
		t.Fatalf("first Redeem returned error: %v", err)
	}
	if _, err := m.Redeem(codes[0], "order-8", "partner-a"); !errors.Is(err, impl.ErrCodeAlreadyRedeemed) {
		t.Fatalf("Redeem with different order error = %v, want ErrCodeAlreadyRedeemed", err)
	}
}

func TestRedeemCrossBatchRejected(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch(batch-1) returned error: %v", err)
	}
	if _, err := m.CreateBatch("batch-2", 10); err != nil {
		t.Fatalf("CreateBatch(batch-2) returned error: %v", err)
	}
	codes1, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes(batch-1) returned error: %v", err)
	}
	codes2, err := m.GenerateCodes("batch-2", 1)
	if err != nil {
		t.Fatalf("GenerateCodes(batch-2) returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes1); err != nil {
		t.Fatalf("Allocate(batch-1) returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-2", "batch-2", "partner-b", codes2); err != nil {
		t.Fatalf("Allocate(batch-2) returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-1"); err != nil {
		t.Fatalf("ConfirmAllocation(alloc-1) returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-2"); err != nil {
		t.Fatalf("ConfirmAllocation(alloc-2) returned error: %v", err)
	}
	if err := m.Activate("batch-1"); err != nil {
		t.Fatalf("Activate(batch-1) returned error: %v", err)
	}
	if err := m.Activate("batch-2"); err != nil {
		t.Fatalf("Activate(batch-2) returned error: %v", err)
	}
	if _, err := m.Redeem(codes2[0], "order-9", "partner-a"); !errors.Is(err, impl.ErrCrossBatchCode) {
		t.Fatalf("cross-batch Redeem error = %v, want ErrCrossBatchCode", err)
	}
}

func TestRedeemUnallocatedCodeRejected(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if err := m.Activate("batch-1"); err != nil {
		t.Fatalf("Activate returned error: %v", err)
	}
	if _, err := m.Redeem(codes[0], "order-1", "partner-a"); !errors.Is(err, impl.ErrCodeNotAllocated) {
		t.Fatalf("unallocated Redeem error = %v, want ErrCodeNotAllocated", err)
	}
}

func TestRevokeVoidsOnlyUnredeemed(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 2)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-1"); err != nil {
		t.Fatalf("ConfirmAllocation returned error: %v", err)
	}
	if err := m.Activate("batch-1"); err != nil {
		t.Fatalf("Activate returned error: %v", err)
	}
	if _, err := m.Redeem(codes[0], "order-1", "partner-a"); err != nil {
		t.Fatalf("Redeem returned error: %v", err)
	}
	result, err := m.Revoke("batch-1")
	if err != nil {
		t.Fatalf("Revoke returned error: %v", err)
	}
	if result.Voided != 1 || result.RedeemedKept != 1 {
		t.Fatalf("revoke result = %+v, want 1 voided and 1 kept", result)
	}
	if len(result.RedeemedCodes) != 1 || result.RedeemedCodes[0].Code != codes[0] {
		t.Fatalf("revoked redeemed snapshot = %+v", result.RedeemedCodes)
	}
	redeemedStatus, err := m.CodeStatus(codes[0])
	if err != nil {
		t.Fatalf("CodeStatus(redeemed) returned error: %v", err)
	}
	if redeemedStatus != impl.CodeRedeemed {
		t.Fatalf("redeemed code status after revoke = %q, want %q", redeemedStatus, impl.CodeRedeemed)
	}
	voidedStatus, err := m.CodeStatus(codes[1])
	if err != nil {
		t.Fatalf("CodeStatus(voided) returned error: %v", err)
	}
	if voidedStatus != impl.CodeVoided {
		t.Fatalf("unredeemed code status after revoke = %q, want %q", voidedStatus, impl.CodeVoided)
	}
	if _, err := m.Redeem(codes[1], "order-2", "partner-a"); !errors.Is(err, impl.ErrCodeVoided) {
		t.Fatalf("Redeem voided code error = %v, want ErrCodeVoided", err)
	}
	batchStatus, err := m.BatchStatus("batch-1")
	if err != nil {
		t.Fatalf("BatchStatus returned error: %v", err)
	}
	if batchStatus != impl.BatchRevoked {
		t.Fatalf("batch status after revoke = %q, want %q", batchStatus, impl.BatchRevoked)
	}
}

func TestConcurrentAllocateSameCodeSingleWinner(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 10); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 1)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = m.Allocate("alloc-1", "batch-1", "partner-a", []string{codes[0]})
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = m.Allocate("alloc-2", "batch-1", "partner-b", []string{codes[0]})
	}()
	wg.Wait()
	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("concurrent duplicate allocation succeeded %d times, want exactly 1 (errors: %v)", success, errs)
	}
	status, err := m.CodeStatus(codes[0])
	if err != nil {
		t.Fatalf("CodeStatus returned error: %v", err)
	}
	if status != impl.CodeAllocated {
		t.Fatalf("code status = %q, want %q", status, impl.CodeAllocated)
	}
}

func TestReconcileTotalsAfterRevoke(t *testing.T) {
	m := impl.NewMarketingPromoBatch(100, 5)
	if _, err := m.CreateBatch("batch-1", 3); err != nil {
		t.Fatalf("CreateBatch returned error: %v", err)
	}
	codes, err := m.GenerateCodes("batch-1", 3)
	if err != nil {
		t.Fatalf("GenerateCodes returned error: %v", err)
	}
	if _, err := m.Allocate("alloc-1", "batch-1", "partner-a", codes); err != nil {
		t.Fatalf("Allocate returned error: %v", err)
	}
	if _, err := m.ConfirmAllocation("alloc-1"); err != nil {
		t.Fatalf("ConfirmAllocation returned error: %v", err)
	}
	if err := m.Activate("batch-1"); err != nil {
		t.Fatalf("Activate returned error: %v", err)
	}
	if _, err := m.Redeem(codes[0], "order-1", "partner-a"); err != nil {
		t.Fatalf("Redeem returned error: %v", err)
	}
	if _, err := m.Revoke("batch-1"); err != nil {
		t.Fatalf("Revoke returned error: %v", err)
	}
	report, err := m.Reconcile("batch-1")
	if err != nil {
		t.Fatalf("Reconcile returned error: %v", err)
	}
	want := impl.ReconcileReport{Capacity: 3, Generated: 3, Allocated: 3, Redeemed: 1, Voided: 2, Unallocated: 0}
	if report != want {
		t.Fatalf("reconcile report = %+v, want %+v", report, want)
	}
}
