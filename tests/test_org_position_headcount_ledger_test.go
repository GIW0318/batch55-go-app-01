package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-03"
)

var orgBaseTime = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func newOrgTest(t *testing.T) *impl.OrgPositionHeadcountLedger {
	t.Helper()
	ledger := impl.NewOrgPositionHeadcountLedger()
	ledger.SetNow(orgBaseTime)
	return ledger
}

func publishPlan(t *testing.T, ledger *impl.OrgPositionHeadcountLedger, planID, departmentID string, approved int) impl.HeadcountPlan {
	t.Helper()
	plan, err := ledger.PublishPlan(planID, departmentID, approved)
	if err != nil {
		t.Fatalf("PublishPlan(%q,%q,%d) failed: %v", planID, departmentID, approved, err)
	}
	return plan
}

func createPosition(t *testing.T, ledger *impl.OrgPositionHeadcountLedger, positionID, departmentID, title string) impl.Position {
	t.Helper()
	position, err := ledger.CreatePosition(positionID, departmentID, title)
	if err != nil {
		t.Fatalf("CreatePosition(%q) failed: %v", positionID, err)
	}
	return position
}

func openPosition(t *testing.T, ledger *impl.OrgPositionHeadcountLedger, positionID string) impl.Position {
	t.Helper()
	position, err := ledger.OpenPosition(positionID)
	if err != nil {
		t.Fatalf("OpenPosition(%q) failed: %v", positionID, err)
	}
	return position
}

func lockHeadcount(t *testing.T, ledger *impl.OrgPositionHeadcountLedger, positionID, candidateID string, ttl time.Duration) impl.HeadcountLock {
	t.Helper()
	lock, err := ledger.LockHeadcount(positionID, candidateID, ttl)
	if err != nil {
		t.Fatalf("LockHeadcount(%q) failed: %v", positionID, err)
	}
	return lock
}

func hireEmployee(t *testing.T, ledger *impl.OrgPositionHeadcountLedger, positionID, lockID, employeeID string) impl.Position {
	t.Helper()
	position, err := ledger.Hire(positionID, lockID, employeeID)
	if err != nil {
		t.Fatalf("Hire(%q) failed: %v", positionID, err)
	}
	return position
}

func TestPublishPlanVersions(t *testing.T) {
	ledger := newOrgTest(t)
	first := publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	if first.Version != 1 || first.Approved != 2 || first.DepartmentID != "dept-a" {
		t.Fatalf("first plan = %+v, want dept-a version 1 approved 2", first)
	}
	second := publishPlan(t, ledger, "plan-a2", "dept-a", 3)
	if second.Version != 2 || second.Approved != 3 {
		t.Fatalf("second plan = %+v, want version 2 approved 3", second)
	}
	current, ok := ledger.CurrentPlan("dept-a")
	if !ok || current.PlanID != "plan-a2" || current.Version != 2 {
		t.Fatalf("current plan = %+v,%v want plan-a2 version 2", current, ok)
	}
	stored, ok := ledger.PlanByID("plan-a1")
	if !ok || stored.Approved != 2 {
		t.Fatalf("plan by id = %+v,%v want approved 2", stored, ok)
	}
	if _, err := ledger.PublishPlan("plan-bad", "dept-a", -1); !errors.Is(err, impl.ErrInvalidPlan) {
		t.Fatalf("negative approved error = %v, want ErrInvalidPlan", err)
	}
}

func TestOpenPositionRequiresPlan(t *testing.T) {
	ledger := newOrgTest(t)
	if _, err := ledger.CreatePosition("pos-x", "dept-missing", "Engineer"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("missing plan error = %v, want ErrPlanNotFound", err)
	}
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	position := createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	if position.State != impl.PositionPlanned || position.PlanVersion != 1 {
		t.Fatalf("position = %+v, want planned on plan version 1", position)
	}
	opened := openPosition(t, ledger, "pos-a1")
	if opened.State != impl.PositionOpen {
		t.Fatalf("opened state = %q, want open", opened.State)
	}
	if _, err := ledger.OpenPosition("pos-a1"); !errors.Is(err, impl.ErrPositionState) {
		t.Fatalf("second open error = %v, want ErrPositionState", err)
	}
	if _, err := ledger.CreatePosition("pos-a1", "dept-a", "Duplicate"); !errors.Is(err, impl.ErrPositionExists) {
		t.Fatalf("duplicate position error = %v, want ErrPositionExists", err)
	}
}

func TestLockExpiresAtAbsoluteTime(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	if !lock.ExpiresAt.Equal(orgBaseTime.Add(time.Hour)) {
		t.Fatalf("expiry = %v, want %v", lock.ExpiresAt, orgBaseTime.Add(time.Hour))
	}
	balance := ledger.Balance("dept-a")
	if balance.Locked != 1 || balance.Remaining != 1 {
		t.Fatalf("balance = %+v, want locked 1 remaining 1", balance)
	}
	ledger.SetNow(orgBaseTime.Add(2 * time.Hour))
	balance = ledger.Balance("dept-a")
	if balance.Locked != 0 || balance.Remaining != 2 {
		t.Fatalf("expired balance = %+v, want locked 0 remaining 2", balance)
	}
	if _, err := ledger.Hire("pos-a1", lock.LockID, "emp-1"); !errors.Is(err, impl.ErrLockExpired) {
		t.Fatalf("hire expired lock error = %v, want ErrLockExpired", err)
	}
}

func TestHireOccupiesPosition(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	position := hireEmployee(t, ledger, "pos-a1", lock.LockID, "emp-1")
	if position.State != impl.PositionOccupied || position.OccupantID != "emp-1" {
		t.Fatalf("position = %+v, want occupied by emp-1", position)
	}
	balance := ledger.Balance("dept-a")
	if balance.Occupied != 1 || balance.Locked != 0 || balance.Remaining != 1 {
		t.Fatalf("balance = %+v, want occupied 1 locked 0 remaining 1", balance)
	}
	if _, err := ledger.ReleaseLock(lock.LockID); !errors.Is(err, impl.ErrLockState) {
		t.Fatalf("release hired lock error = %v, want ErrLockState", err)
	}
}

func TestHireRejectsExhaustedDepartment(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 1)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	createPosition(t, ledger, "pos-a2", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")
	openPosition(t, ledger, "pos-a2")
	first := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	hireEmployee(t, ledger, "pos-a1", first.LockID, "emp-1")
	if _, err := ledger.LockHeadcount("pos-a2", "cand-2", time.Hour); !errors.Is(err, impl.ErrHeadcountExhausted) {
		t.Fatalf("exhausted lock error = %v, want ErrHeadcountExhausted", err)
	}
	balance := ledger.Balance("dept-a")
	if balance.Occupied != 1 || balance.Remaining != 0 {
		t.Fatalf("balance = %+v, want occupied 1 remaining 0", balance)
	}
}

func TestReleasePositionFreesHeadcount(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	hireEmployee(t, ledger, "pos-a1", lock.LockID, "emp-1")
	released, err := ledger.ReleasePosition("pos-a1")
	if err != nil {
		t.Fatalf("ReleasePosition failed: %v", err)
	}
	if released.State != impl.PositionOpen || released.OccupantID != "" {
		t.Fatalf("released position = %+v, want open without occupant", released)
	}
	balance := ledger.Balance("dept-a")
	if balance.Occupied != 0 || balance.Remaining != 2 {
		t.Fatalf("balance = %+v, want occupied 0 remaining 2", balance)
	}
	if _, err := ledger.ReleasePosition("pos-a1"); !errors.Is(err, impl.ErrPositionState) {
		t.Fatalf("second release error = %v, want ErrPositionState", err)
	}
}

func TestCloseRejectsOccupiedPosition(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	hireEmployee(t, ledger, "pos-a1", lock.LockID, "emp-1")
	if _, err := ledger.ClosePosition("pos-a1"); !errors.Is(err, impl.ErrPositionOccupied) {
		t.Fatalf("close occupied error = %v, want ErrPositionOccupied", err)
	}
	occupants := ledger.Occupants("dept-a")
	if len(occupants) != 1 || occupants[0].PositionID != "pos-a1" || occupants[0].OccupantID != "emp-1" {
		t.Fatalf("occupants = %+v, want pos-a1 held by emp-1", occupants)
	}
}

func TestCloseRejectsActiveLock(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	if _, err := ledger.ClosePosition("pos-a1"); !errors.Is(err, impl.ErrPositionLocked) {
		t.Fatalf("close locked error = %v, want ErrPositionLocked", err)
	}
	if _, err := ledger.ReleaseLock(lock.LockID); err != nil {
		t.Fatalf("ReleaseLock failed: %v", err)
	}
	closed, err := ledger.ClosePosition("pos-a1")
	if err != nil {
		t.Fatalf("ClosePosition after release failed: %v", err)
	}
	if closed.State != impl.PositionClosed {
		t.Fatalf("closed state = %q, want closed", closed.State)
	}
}

func TestCloseFreePosition(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 1)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")
	closed, err := ledger.ClosePosition("pos-a1")
	if err != nil {
		t.Fatalf("ClosePosition failed: %v", err)
	}
	if closed.State != impl.PositionClosed {
		t.Fatalf("closed state = %q, want closed", closed.State)
	}
	if _, err := ledger.LockHeadcount("pos-a1", "cand-1", time.Hour); !errors.Is(err, impl.ErrPositionState) {
		t.Fatalf("lock closed position error = %v, want ErrPositionState", err)
	}
}

func TestConcurrentLockSingleWinner(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	openPosition(t, ledger, "pos-a1")

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	wg.Add(8)
	for i := 0; i < 8; i++ {
		go func() {
			defer wg.Done()
			if _, err := ledger.LockHeadcount("pos-a1", "cand-x", time.Hour); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("concurrent lock successes = %d, want 1", successes)
	}
	balance := ledger.Balance("dept-a")
	if balance.Locked != 1 || balance.Remaining != 1 {
		t.Fatalf("balance = %+v, want locked 1 remaining 1", balance)
	}
}

func TestTransferCommitsAndConservesHeadcount(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	publishPlan(t, ledger, "plan-b1", "dept-b", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	createPosition(t, ledger, "pos-b1", "dept-b", "Engineer")
	openPosition(t, ledger, "pos-a1")
	openPosition(t, ledger, "pos-b1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	hireEmployee(t, ledger, "pos-a1", lock.LockID, "emp-1")

	transfer, err := ledger.StartTransfer("pos-a1", "pos-b1", "emp-1")
	if err != nil {
		t.Fatalf("StartTransfer failed: %v", err)
	}
	if transfer.State != impl.TransferPending || transfer.FromDepartmentID != "dept-a" || transfer.ToDepartmentID != "dept-b" {
		t.Fatalf("transfer = %+v, want pending dept-a to dept-b", transfer)
	}
	source := ledger.Balance("dept-a")
	target := ledger.Balance("dept-b")
	if source.Occupied != 1 || source.Remaining != 1 || target.Locked != 1 || target.Remaining != 1 {
		t.Fatalf("balances before commit = %+v and %+v", source, target)
	}

	committed, err := ledger.CommitTransfer(transfer.TransferID)
	if err != nil {
		t.Fatalf("CommitTransfer failed: %v", err)
	}
	if committed.State != impl.TransferCommitted {
		t.Fatalf("transfer state = %q, want committed", committed.State)
	}
	source = ledger.Balance("dept-a")
	target = ledger.Balance("dept-b")
	if source.Occupied != 0 || source.Remaining != 2 || target.Occupied != 1 || target.Locked != 0 || target.Remaining != 1 {
		t.Fatalf("balances after commit = %+v and %+v", source, target)
	}
	targetPosition, ok := ledger.PositionState("pos-b1")
	if !ok || targetPosition.State != impl.PositionOccupied || targetPosition.OccupantID != "emp-1" {
		t.Fatalf("target position = %+v,%v want occupied by emp-1", targetPosition, ok)
	}
	sourcePosition, ok := ledger.PositionState("pos-a1")
	if !ok || sourcePosition.State != impl.PositionOpen {
		t.Fatalf("source position = %+v,%v want open", sourcePosition, ok)
	}
}

func TestTransferRejectsExhaustedTarget(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	publishPlan(t, ledger, "plan-b1", "dept-b", 1)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	createPosition(t, ledger, "pos-b1", "dept-b", "Engineer")
	createPosition(t, ledger, "pos-b2", "dept-b", "Engineer")
	openPosition(t, ledger, "pos-a1")
	openPosition(t, ledger, "pos-b1")
	openPosition(t, ledger, "pos-b2")
	lockA := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	hireEmployee(t, ledger, "pos-a1", lockA.LockID, "emp-1")
	lockB := lockHeadcount(t, ledger, "pos-b1", "cand-2", time.Hour)
	hireEmployee(t, ledger, "pos-b1", lockB.LockID, "emp-2")

	if _, err := ledger.StartTransfer("pos-a1", "pos-b2", "emp-1"); !errors.Is(err, impl.ErrHeadcountExhausted) {
		t.Fatalf("exhausted transfer error = %v, want ErrHeadcountExhausted", err)
	}
	source := ledger.Balance("dept-a")
	target := ledger.Balance("dept-b")
	if source.Occupied != 1 || target.Occupied != 1 || target.Locked != 0 {
		t.Fatalf("balances after rejected transfer = %+v and %+v", source, target)
	}
}

func TestTransferCommitState(t *testing.T) {
	ledger := newOrgTest(t)
	if _, err := ledger.CommitTransfer("transfer-missing"); !errors.Is(err, impl.ErrTransferNotFound) {
		t.Fatalf("missing transfer error = %v, want ErrTransferNotFound", err)
	}
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	publishPlan(t, ledger, "plan-b1", "dept-b", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	createPosition(t, ledger, "pos-b1", "dept-b", "Engineer")
	openPosition(t, ledger, "pos-a1")
	openPosition(t, ledger, "pos-b1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	hireEmployee(t, ledger, "pos-a1", lock.LockID, "emp-1")
	if _, err := ledger.StartTransfer("pos-a1", "pos-b1", "emp-other"); !errors.Is(err, impl.ErrInvalidTransfer) {
		t.Fatalf("employee mismatch error = %v, want ErrInvalidTransfer", err)
	}
	transfer, err := ledger.StartTransfer("pos-a1", "pos-b1", "emp-1")
	if err != nil {
		t.Fatalf("StartTransfer failed: %v", err)
	}
	if _, err := ledger.CommitTransfer(transfer.TransferID); err != nil {
		t.Fatalf("CommitTransfer failed: %v", err)
	}
	if _, err := ledger.CommitTransfer(transfer.TransferID); !errors.Is(err, impl.ErrTransferState) {
		t.Fatalf("second commit error = %v, want ErrTransferState", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)
	publishPlan(t, ledger, "plan-b1", "dept-b", 2)
	createPosition(t, ledger, "pos-a1", "dept-a", "Engineer")
	createPosition(t, ledger, "pos-b1", "dept-b", "Engineer")
	openPosition(t, ledger, "pos-a1")
	openPosition(t, ledger, "pos-b1")
	lock := lockHeadcount(t, ledger, "pos-a1", "cand-1", time.Hour)
	hireEmployee(t, ledger, "pos-a1", lock.LockID, "emp-1")
	transfer, err := ledger.StartTransfer("pos-a1", "pos-b1", "emp-1")
	if err != nil {
		t.Fatalf("StartTransfer failed: %v", err)
	}
	payload, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newOrgTest(t)
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	plan, ok := restored.CurrentPlan("dept-a")
	if !ok || plan.Approved != 2 || plan.Version != 1 {
		t.Fatalf("restored plan = %+v,%v", plan, ok)
	}
	source := restored.Balance("dept-a")
	target := restored.Balance("dept-b")
	if source.Occupied != 1 || target.Locked != 1 || target.Remaining != 1 {
		t.Fatalf("restored balances = %+v and %+v", source, target)
	}
	storedTransfer, ok := restored.TransferState(transfer.TransferID)
	if !ok || storedTransfer.State != impl.TransferPending {
		t.Fatalf("restored transfer = %+v,%v want pending", storedTransfer, ok)
	}
	if _, err := restored.CommitTransfer(transfer.TransferID); err != nil {
		t.Fatalf("CommitTransfer after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	ledger := newOrgTest(t)
	publishPlan(t, ledger, "plan-a1", "dept-a", 2)

	if err := ledger.Restore([]byte("not-a-headcount-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore malformed error = %v, want ErrBadSnapshot", err)
	}
	plan, ok := ledger.CurrentPlan("dept-a")
	if !ok || plan.PlanID != "plan-a1" {
		t.Fatalf("ledger damaged by failed restore: %+v,%v", plan, ok)
	}
}
