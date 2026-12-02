package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-finance-06"
)

func newCommissionOrder(t *testing.T) *impl.FinanceCommissionAccrual {
	t.Helper()
	ledger := impl.NewFinanceCommissionAccrual()
	if err := ledger.RegisterPlan(impl.CommissionPlan{ID: "plan-1", Version: 1, RateBasisPoints: 500}); err != nil {
		t.Fatalf("register plan: %v", err)
	}
	if err := ledger.BindOwner("order-1", "seller-1"); err != nil {
		t.Fatalf("bind owner: %v", err)
	}
	return ledger
}

func TestAccrualSnapshotsPlanVersionAndRate(t *testing.T) {
	ledger := newCommissionOrder(t)
	entry, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000)
	if err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if entry.Accrued != 50 || entry.RateBasisPoints != 500 || entry.PlanVersion != 1 {
		t.Fatalf("entry = %+v, want accrued 50 at 500bp version 1", entry)
	}
	if entry.Status != impl.EntryStatusAccrued {
		t.Fatalf("status = %q, want accrued", entry.Status)
	}
	stored, ok := ledger.Entry("order-1", "line-1", "plan-1")
	if !ok {
		t.Fatalf("entry not found")
	}
	if stored.Accrued != 50 || stored.OwnerID != "seller-1" {
		t.Fatalf("stored entry = %+v, want 50 owned by seller-1", stored)
	}
}

func TestAccrualRequiresOwner(t *testing.T) {
	ledger := impl.NewFinanceCommissionAccrual()
	if err := ledger.RegisterPlan(impl.CommissionPlan{ID: "plan-1", Version: 1, RateBasisPoints: 500}); err != nil {
		t.Fatalf("register plan: %v", err)
	}
	_, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000)
	if !errors.Is(err, impl.ErrOwnerNotBound) {
		t.Fatalf("accrue err = %v, want ErrOwnerNotBound", err)
	}
	if _, ok := ledger.Entry("order-1", "line-1", "plan-1"); ok {
		t.Fatalf("entry exists after failed accrual")
	}
}

func TestDuplicateAccrualRejected(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("first accrue: %v", err)
	}
	_, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000)
	if !errors.Is(err, impl.ErrAlreadyAccrued) {
		t.Fatalf("second accrue err = %v, want ErrAlreadyAccrued", err)
	}
	balance, err := ledger.Balance("order-1")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance.Accrued != 50 {
		t.Fatalf("accrued = %d, want 50", balance.Accrued)
	}
}

func TestPlanUpgradeDoesNotRewriteHistory(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue order-1: %v", err)
	}
	if err := ledger.RegisterPlan(impl.CommissionPlan{ID: "plan-1", Version: 2, RateBasisPoints: 800}); err != nil {
		t.Fatalf("register plan v2: %v", err)
	}
	oldEntry, ok := ledger.Entry("order-1", "line-1", "plan-1")
	if !ok {
		t.Fatalf("old entry missing")
	}
	if oldEntry.Accrued != 50 || oldEntry.RateBasisPoints != 500 || oldEntry.PlanVersion != 1 {
		t.Fatalf("old entry = %+v, want unchanged 50 at 500bp version 1", oldEntry)
	}
	if err := ledger.BindOwner("order-2", "seller-1"); err != nil {
		t.Fatalf("bind owner order-2: %v", err)
	}
	newEntry, err := ledger.Accrue("order-2", "line-1", "plan-1", 1000)
	if err != nil {
		t.Fatalf("accrue order-2: %v", err)
	}
	if newEntry.Accrued != 80 || newEntry.RateBasisPoints != 800 || newEntry.PlanVersion != 2 {
		t.Fatalf("new entry = %+v, want 80 at 800bp version 2", newEntry)
	}
}

func TestStalePlanVersionRejected(t *testing.T) {
	ledger := impl.NewFinanceCommissionAccrual()
	if err := ledger.RegisterPlan(impl.CommissionPlan{ID: "plan-1", Version: 1, RateBasisPoints: 500}); err != nil {
		t.Fatalf("register v1: %v", err)
	}
	if err := ledger.RegisterPlan(impl.CommissionPlan{ID: "plan-1", Version: 2, RateBasisPoints: 800}); err != nil {
		t.Fatalf("register v2: %v", err)
	}
	err := ledger.RegisterPlan(impl.CommissionPlan{ID: "plan-1", Version: 1, RateBasisPoints: 500})
	if !errors.Is(err, impl.ErrPlanVersionStale) {
		t.Fatalf("register stale version err = %v, want ErrPlanVersionStale", err)
	}
	plan, err := ledger.PlanSnapshot("plan-1")
	if err != nil {
		t.Fatalf("plan snapshot: %v", err)
	}
	if plan.Version != 2 || plan.RateBasisPoints != 800 {
		t.Fatalf("plan = %+v, want version 2 at 800bp", plan)
	}
}

func TestReturnReversalUsesOriginalRate(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	reversal, err := ledger.RegisterReturn("order-1", "line-1", 200, "2026-Q1")
	if err != nil {
		t.Fatalf("register return: %v", err)
	}
	if reversal.Amount != -10 {
		t.Fatalf("reversal amount = %d, want -10", reversal.Amount)
	}
	entry, ok := ledger.Entry("order-1", "line-1", "plan-1")
	if !ok {
		t.Fatalf("entry missing")
	}
	if entry.Reversed != 10 {
		t.Fatalf("reversed = %d, want 10", entry.Reversed)
	}
	balance, err := ledger.Balance("order-1")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance.Accrued != 50 || balance.Reversed != 10 || balance.Outstanding != 40 {
		t.Fatalf("balance = %+v, want accrued 50 reversed 10 outstanding 40", balance)
	}
}

func TestReturnReversalCappedAtRemaining(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if _, err := ledger.RegisterReturn("order-1", "line-1", 200, "2026-Q1"); err != nil {
		t.Fatalf("first return: %v", err)
	}
	reversal, err := ledger.RegisterReturn("order-1", "line-1", 5000, "2026-Q1")
	if !errors.Is(err, impl.ErrReversalExceedsAccrued) {
		t.Fatalf("second return err = %v, want ErrReversalExceedsAccrued", err)
	}
	if reversal.Amount != -40 {
		t.Fatalf("capped reversal = %d, want -40", reversal.Amount)
	}
	entry, ok := ledger.Entry("order-1", "line-1", "plan-1")
	if !ok || entry.Reversed != 50 {
		t.Fatalf("entry = %+v ok = %v, want reversed 50", entry, ok)
	}
}

func TestFullPaymentMovesNetCommissionToSettleable(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if _, err := ledger.RegisterReturn("order-1", "line-1", 200, "2026-Q1"); err != nil {
		t.Fatalf("register return: %v", err)
	}
	payment, err := ledger.RegisterPayment("order-1", 1000)
	if err != nil {
		t.Fatalf("register payment: %v", err)
	}
	if payment.TotalPaid != 1000 {
		t.Fatalf("total paid = %d, want 1000", payment.TotalPaid)
	}
	moved, err := ledger.MoveToSettleable("order-1")
	if err != nil {
		t.Fatalf("move to settleable: %v", err)
	}
	if moved != 40 {
		t.Fatalf("moved = %d, want 40", moved)
	}
	balance, err := ledger.Balance("order-1")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance.Settleable != 40 || balance.Settled != 0 {
		t.Fatalf("balance = %+v, want settleable 40 settled 0", balance)
	}
	entry, ok := ledger.Entry("order-1", "line-1", "plan-1")
	if !ok || entry.Status != impl.EntryStatusSettleable {
		t.Fatalf("entry = %+v ok = %v, want settleable status", entry, ok)
	}
}

func TestMoveToSettleableRequiresPayment(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	_, err := ledger.MoveToSettleable("order-1")
	if !errors.Is(err, impl.ErrPaymentMissing) {
		t.Fatalf("move err = %v, want ErrPaymentMissing", err)
	}
	balance, err := ledger.Balance("order-1")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance.Settleable != 0 {
		t.Fatalf("settleable = %d, want 0", balance.Settleable)
	}
}

func TestSettleReducesSettleable(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if _, err := ledger.RegisterPayment("order-1", 1000); err != nil {
		t.Fatalf("register payment: %v", err)
	}
	if _, err := ledger.MoveToSettleable("order-1"); err != nil {
		t.Fatalf("move to settleable: %v", err)
	}
	remaining, err := ledger.Settle("order-1", 50)
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("remaining settleable = %d, want 0", remaining)
	}
	balance, err := ledger.Balance("order-1")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance.Settled != 50 || balance.Settleable != 0 || balance.Outstanding != 0 {
		t.Fatalf("balance = %+v, want settled 50 settleable 0 outstanding 0", balance)
	}
}

func TestSettledEntryCannotBeReturned(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if _, err := ledger.RegisterPayment("order-1", 1000); err != nil {
		t.Fatalf("register payment: %v", err)
	}
	if _, err := ledger.MoveToSettleable("order-1"); err != nil {
		t.Fatalf("move to settleable: %v", err)
	}
	if _, err := ledger.Settle("order-1", 50); err != nil {
		t.Fatalf("settle: %v", err)
	}
	_, err := ledger.RegisterReturn("order-1", "line-1", 100, "2026-Q2")
	if !errors.Is(err, impl.ErrEntrySettled) {
		t.Fatalf("return after settle err = %v, want ErrEntrySettled", err)
	}
	recovery, err := ledger.RegisterRecovery("order-1", "line-1", 10, "2026-Q2")
	if err != nil {
		t.Fatalf("register recovery: %v", err)
	}
	if recovery.Amount != -10 {
		t.Fatalf("recovery amount = %d, want -10", recovery.Amount)
	}
	entry, ok := ledger.Entry("order-1", "line-1", "plan-1")
	if !ok || entry.Settled != 40 {
		t.Fatalf("entry = %+v ok = %v, want settled 40", entry, ok)
	}
}

func TestTransferOwnerKeepsAmounts(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	transfer, err := ledger.TransferOwner("order-1", "seller-2")
	if err != nil {
		t.Fatalf("transfer owner: %v", err)
	}
	if transfer.Amount != 50 || transfer.ToOwner != "seller-2" || transfer.Status != impl.TransferStatusTransferred {
		t.Fatalf("transfer = %+v, want 50 to seller-2 transferred", transfer)
	}
	entry, ok := ledger.Entry("order-1", "line-1", "plan-1")
	if !ok {
		t.Fatalf("entry missing")
	}
	if entry.OwnerID != "seller-2" || entry.Accrued != 50 || entry.RateBasisPoints != 500 {
		t.Fatalf("entry = %+v, want owner seller-2 amount 50 rate 500", entry)
	}
}

func TestBalanceConservesAmounts(t *testing.T) {
	ledger := newCommissionOrder(t)
	if _, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000); err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if _, err := ledger.RegisterReturn("order-1", "line-1", 200, "2026-Q1"); err != nil {
		t.Fatalf("register return: %v", err)
	}
	if _, err := ledger.RegisterPayment("order-1", 1000); err != nil {
		t.Fatalf("register payment: %v", err)
	}
	if _, err := ledger.MoveToSettleable("order-1"); err != nil {
		t.Fatalf("move to settleable: %v", err)
	}
	if _, err := ledger.Settle("order-1", 40); err != nil {
		t.Fatalf("settle: %v", err)
	}
	balance, err := ledger.Balance("order-1")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance.Accrued != 50 || balance.Reversed != 10 || balance.Settleable != 0 {
		t.Fatalf("balance = %+v, want accrued 50 reversed 10 settleable 0", balance)
	}
	if balance.Settled != 40 || balance.Outstanding != 0 {
		t.Fatalf("balance = %+v, want settled 40 outstanding 0", balance)
	}
	if balance.Accrued-balance.Reversed != balance.Settled+balance.Outstanding {
		t.Fatalf("balance does not conserve: %+v", balance)
	}
}

func TestUnknownPlanAndInvalidAmount(t *testing.T) {
	ledger := impl.NewFinanceCommissionAccrual()
	if err := ledger.BindOwner("order-1", "seller-1"); err != nil {
		t.Fatalf("bind owner: %v", err)
	}
	_, err := ledger.Accrue("order-1", "line-1", "missing-plan", 1000)
	if !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("unknown plan err = %v, want ErrPlanNotFound", err)
	}
	if err := ledger.RegisterPlan(impl.CommissionPlan{ID: "plan-1", Version: 1, RateBasisPoints: 500}); err != nil {
		t.Fatalf("register plan: %v", err)
	}
	_, err = ledger.Accrue("order-1", "line-1", "plan-1", 0)
	if !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount err = %v, want ErrInvalidAmount", err)
	}
}

func TestConcurrentAccrualCreatesOneEntry(t *testing.T) {
	ledger := newCommissionOrder(t)
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := ledger.Accrue("order-1", "line-1", "plan-1", 1000)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	successes := 0
	duplicates := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrAlreadyAccrued):
			duplicates++
		default:
			t.Fatalf("unexpected accrual err = %v", err)
		}
	}
	if successes != 1 || duplicates != workers-1 {
		t.Fatalf("successes = %d duplicates = %d, want 1 and %d", successes, duplicates, workers-1)
	}
	balance, err := ledger.Balance("order-1")
	if err != nil {
		t.Fatalf("balance: %v", err)
	}
	if balance.Accrued != 50 {
		t.Fatalf("accrued = %d, want 50", balance.Accrued)
	}
}
