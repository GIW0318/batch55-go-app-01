package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-recommend-07"
)

func newPoolWithObjects(t *testing.T, n int) (*impl.RecommendExposureBudgetPool, []string) {
	t.Helper()
	r := impl.NewRecommendExposureBudgetPool()
	ids := make([]string, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("obj-%03d", i)
		if err := r.AddObject(id, 0); err != nil {
			t.Fatalf("AddObject(%s) returned error: %v", id, err)
		}
		ids[i] = id
	}
	return r, ids
}

func exhaustIntoCooldown(t *testing.T, r *impl.RecommendExposureBudgetPool, objectID string, base int64) int64 {
	t.Helper()
	for i := 0; i < impl.MaxExposuresPerObject; i++ {
		res, err := r.Acquire("user-1", objectID, base+int64(i))
		if err != nil {
			t.Fatalf("Acquire %d returned error: %v", i, err)
		}
		if !res.Allowed {
			t.Fatalf("Acquire %d denied: %+v", i, res)
		}
		if _, err := r.CommitExposure("user-1", objectID, base+int64(i)); err != nil {
			t.Fatalf("CommitExposure %d returned error: %v", i, err)
		}
	}
	deniedAt := base + 10
	res, err := r.Acquire("user-1", objectID, deniedAt)
	if err != nil {
		t.Fatalf("fourth Acquire returned error: %v", err)
	}
	if res.Allowed {
		t.Fatal("fourth Acquire must be denied")
	}
	if res.Reason == "" {
		t.Fatal("fourth Acquire must return a denial reason")
	}
	return deniedAt + impl.CooldownSeconds
}

func TestAddObjectAvailable(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	entry, err := r.Entry("obj-1", 0)
	if err != nil {
		t.Fatalf("Entry returned error: %v", err)
	}
	if entry.State != impl.EntryAvailable {
		t.Fatalf("state = %v, want available", entry.State)
	}
	if entry.CooldownUntil != 0 {
		t.Fatalf("cooldown until = %d, want 0", entry.CooldownUntil)
	}
	if entry.WindowCount != 0 {
		t.Fatalf("window count = %d, want 0", entry.WindowCount)
	}
}

func TestAcquireCommitIncrementsWindow(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	res, err := r.Acquire("user-1", "obj-1", 100)
	if err != nil {
		t.Fatalf("Acquire returned error: %v", err)
	}
	if !res.Allowed {
		t.Fatalf("Acquire denied: %+v", res)
	}
	if res.Remaining != 2 {
		t.Fatalf("remaining = %d, want 2", res.Remaining)
	}
	if _, err := r.CommitExposure("user-1", "obj-1", 101); err != nil {
		t.Fatalf("CommitExposure returned error: %v", err)
	}
	if got := r.WindowCount("user-1", "obj-1", 102); got != 1 {
		t.Fatalf("window count = %d, want 1", got)
	}
}

func TestPendingBlocksBudget(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	for i := 0; i < impl.MaxExposuresPerObject; i++ {
		res, err := r.Acquire("user-1", "obj-1", 100)
		if err != nil {
			t.Fatalf("Acquire %d returned error: %v", i, err)
		}
		if !res.Allowed {
			t.Fatalf("pending Acquire %d denied: %+v", i, res)
		}
		if res.Remaining != impl.MaxExposuresPerObject-i-1 {
			t.Fatalf("remaining = %d, want %d", res.Remaining, impl.MaxExposuresPerObject-i-1)
		}
	}
	denied, err := r.Acquire("user-1", "obj-1", 100)
	if err != nil {
		t.Fatalf("fourth Acquire returned error: %v", err)
	}
	if denied.Allowed {
		t.Fatal("fourth pending Acquire must be denied")
	}
	if got := r.WindowCount("user-1", "obj-1", 100); got != 0 {
		t.Fatalf("committed window count = %d, want 0", got)
	}
	entry, err := r.Entry("obj-1", 100)
	if err != nil {
		t.Fatalf("Entry returned error: %v", err)
	}
	if entry.State != impl.EntryCooling {
		t.Fatalf("state = %v, want cooling", entry.State)
	}
}

func TestFourthExposureTriggersCooldown(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	cooldownUntil := exhaustIntoCooldown(t, r, "obj-1", 100)
	entry, err := r.Entry("obj-1", 120)
	if err != nil {
		t.Fatalf("Entry returned error: %v", err)
	}
	if entry.State != impl.EntryCooling {
		t.Fatalf("state = %v, want cooling", entry.State)
	}
	if entry.CooldownUntil != cooldownUntil {
		t.Fatalf("cooldown until = %d, want %d", entry.CooldownUntil, cooldownUntil)
	}
	if got := r.CooldownUntil("obj-1"); got != cooldownUntil {
		t.Fatalf("CooldownUntil = %d, want %d", got, cooldownUntil)
	}
}

func TestCooldownRemovesFromPool(t *testing.T) {
	r, ids := newPoolWithObjects(t, 21)
	exhaustIntoCooldown(t, r, ids[0], 100)
	health, err := r.PoolHealth(200)
	if err != nil {
		t.Fatalf("PoolHealth returned error: %v", err)
	}
	if health.Available != 20 {
		t.Fatalf("available = %d, want 20", health.Available)
	}
	if health.Cooling != 1 {
		t.Fatalf("cooling = %d, want 1", health.Cooling)
	}
}

func TestCooldownExpiryRestoresAvailability(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	cooldownUntil := exhaustIntoCooldown(t, r, "obj-1", 100)
	entry, err := r.Entry("obj-1", cooldownUntil)
	if err != nil {
		t.Fatalf("Entry returned error: %v", err)
	}
	if entry.State != impl.EntryAvailable {
		t.Fatalf("state = %v, want available at cooldown end", entry.State)
	}
}

func TestRollbackReleasesPending(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	for i := 0; i < impl.MaxExposuresPerObject; i++ {
		if _, err := r.Acquire("user-1", "obj-1", 100); err != nil {
			t.Fatalf("Acquire %d returned error: %v", i, err)
		}
	}
	if err := r.RollbackExposure("user-1", "obj-1"); err != nil {
		t.Fatalf("RollbackExposure returned error: %v", err)
	}
	res, err := r.Acquire("user-1", "obj-1", 100)
	if err != nil {
		t.Fatalf("Acquire after rollback returned error: %v", err)
	}
	if !res.Allowed {
		t.Fatalf("Acquire after rollback denied: %+v", res)
	}
	if _, err := r.CommitExposure("user-1", "obj-1", 101); err != nil {
		t.Fatalf("CommitExposure returned error: %v", err)
	}
	if got := r.WindowCount("user-1", "obj-1", 102); got != 1 {
		t.Fatalf("window count = %d, want 1", got)
	}
}

func TestCommitWithoutAcquireRejected(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	if _, err := r.CommitExposure("user-1", "obj-1", 100); !errors.Is(err, impl.ErrNoPendingExposure) {
		t.Fatalf("error = %v, want ErrNoPendingExposure", err)
	}
	if got := r.WindowCount("user-1", "obj-1", 100); got != 0 {
		t.Fatalf("window count = %d, want 0", got)
	}
}

func TestBackupRatioCap(t *testing.T) {
	r, ids := newPoolWithObjects(t, 3)
	exhaustIntoCooldown(t, r, ids[0], 100)
	exhaustIntoCooldown(t, r, ids[1], 100)
	for i := 0; i < 10; i++ {
		if err := r.AddBackupCandidate(fmt.Sprintf("backup-%02d", i), 0); err != nil {
			t.Fatalf("AddBackupCandidate %d returned error: %v", i, err)
		}
	}
	health, err := r.PoolHealth(200)
	if err != nil {
		t.Fatalf("PoolHealth returned error: %v", err)
	}
	if health.Freshness >= impl.FreshnessFloor {
		t.Fatalf("freshness = %.2f, want below floor before refill", health.Freshness)
	}
	added, err := r.RefillFromBackup(10, 200)
	if err != nil {
		t.Fatalf("RefillFromBackup returned error: %v", err)
	}
	if added != 2 {
		t.Fatalf("added = %d, want 2 under 40%% backup cap", added)
	}
	health, err = r.PoolHealth(200)
	if err != nil {
		t.Fatalf("PoolHealth after refill returned error: %v", err)
	}
	if health.BackupActive != 2 {
		t.Fatalf("backup active = %d, want 2", health.BackupActive)
	}
	if health.BackupRatio > impl.MaxBackupRatio+1e-9 {
		t.Fatalf("backup ratio = %.3f, want <= %.3f", health.BackupRatio, impl.MaxBackupRatio)
	}
}

func TestRefillSkipsCooling(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	exhaustIntoCooldown(t, r, "obj-1", 100)
	if err := r.AddBackupCandidate("obj-1", 0); err != nil {
		t.Fatalf("AddBackupCandidate returned error: %v", err)
	}
	added, err := r.RefillFromBackup(1, 200)
	if err != nil {
		t.Fatalf("RefillFromBackup returned error: %v", err)
	}
	if added != 0 {
		t.Fatalf("added = %d, want 0 because object is cooling", added)
	}
}

func TestPoolExhaustedBelowMinimum(t *testing.T) {
	r, _ := newPoolWithObjects(t, 5)
	health, err := r.PoolHealth(0)
	if err != nil {
		t.Fatalf("PoolHealth returned error: %v", err)
	}
	if health.State != impl.PoolExhausted {
		t.Fatalf("state = %v, want exhausted", health.State)
	}
	if health.Reason == "" {
		t.Fatal("exhausted pool must expose a reason code")
	}
}

func TestPoolTightOnLowFreshness(t *testing.T) {
	r, ids := newPoolWithObjects(t, 50)
	for i := 0; i < 26; i++ {
		exhaustIntoCooldown(t, r, ids[i], 100)
	}
	health, err := r.PoolHealth(200)
	if err != nil {
		t.Fatalf("PoolHealth returned error: %v", err)
	}
	if health.Available != 24 {
		t.Fatalf("available = %d, want 24", health.Available)
	}
	if health.State != impl.PoolTight {
		t.Fatalf("state = %v, want tight", health.State)
	}
	if health.Freshness >= impl.FreshnessFloor {
		t.Fatalf("freshness = %.3f, want below floor", health.Freshness)
	}
}

func TestDegradeReasonHealthyPool(t *testing.T) {
	r, _ := newPoolWithObjects(t, 21)
	health, err := r.PoolHealth(0)
	if err != nil {
		t.Fatalf("PoolHealth returned error: %v", err)
	}
	if health.State != impl.PoolHealthy {
		t.Fatalf("state = %v, want healthy", health.State)
	}
	if reason := r.DegradeReason(0); reason != "" {
		t.Fatalf("degrade reason = %q, want empty for healthy pool", reason)
	}
}

func TestConcurrentAcquireCommitAtMostThree(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	const workers = 10
	allowed := make(chan bool, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := r.Acquire("user-1", "obj-1", 100)
			if err != nil || !res.Allowed {
				allowed <- false
				return
			}
			if _, err := r.CommitExposure("user-1", "obj-1", 101); err != nil {
				allowed <- false
				return
			}
			allowed <- true
		}()
	}
	wg.Wait()
	close(allowed)
	successes := 0
	for ok := range allowed {
		if ok {
			successes++
		}
	}
	if successes != impl.MaxExposuresPerObject {
		t.Fatalf("successful exposures = %d, want exactly %d", successes, impl.MaxExposuresPerObject)
	}
	if got := r.WindowCount("user-1", "obj-1", 102); got != impl.MaxExposuresPerObject {
		t.Fatalf("window count = %d, want %d", got, impl.MaxExposuresPerObject)
	}
}

func TestSnapshotRestore(t *testing.T) {
	r := impl.NewRecommendExposureBudgetPool()
	if err := r.AddObject("obj-1", 0); err != nil {
		t.Fatalf("AddObject returned error: %v", err)
	}
	for i := 0; i < impl.MaxExposuresPerObject; i++ {
		if _, err := r.Acquire("user-1", "obj-1", int64(100+i)); err != nil {
			t.Fatalf("Acquire %d returned error: %v", i, err)
		}
		if _, err := r.CommitExposure("user-1", "obj-1", int64(100+i)); err != nil {
			t.Fatalf("CommitExposure %d returned error: %v", i, err)
		}
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewRecommendExposureBudgetPool()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	if got := restored.WindowCount("user-1", "obj-1", 110); got != impl.MaxExposuresPerObject {
		t.Fatalf("restored window count = %d, want %d", got, impl.MaxExposuresPerObject)
	}
	denied, err := restored.Acquire("user-1", "obj-1", 110)
	if err != nil {
		t.Fatalf("restored Acquire returned error: %v", err)
	}
	if denied.Allowed {
		t.Fatal("restored fourth Acquire must be denied")
	}
	if denied.CooldownUntil != 110+impl.CooldownSeconds {
		t.Fatalf("cooldown until = %d, want %d", denied.CooldownUntil, 110+impl.CooldownSeconds)
	}
}
