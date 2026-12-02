package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-09"
)

var grBase = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func grNew() *impl.GrowthCloseoutDisposition {
	return impl.NewGrowthCloseoutDisposition("exp-a")
}

func grExpose(t *testing.T, g *impl.GrowthCloseoutDisposition, userID string) {
	t.Helper()
	if _, err := g.Assign(userID); err != nil {
		t.Fatalf("Assign(%q) error: %v", userID, err)
	}
}

func grStop(t *testing.T, g *impl.GrowthCloseoutDisposition) {
	t.Helper()
	if err := g.StopEnrollment(); err != nil {
		t.Fatalf("StopEnrollment error: %v", err)
	}
}

func grClassify(t *testing.T, g *impl.GrowthCloseoutDisposition, userID string, kind impl.DispositionKind, target string, at time.Time) impl.UserDisposition {
	t.Helper()
	d, err := g.ClassifyUser(userID, kind, target, at)
	if err != nil {
		t.Fatalf("ClassifyUser(%q, %q) error: %v", userID, kind, err)
	}
	return d
}

func TestAssignBeforeStopReturnsVariant(t *testing.T) {
	g := grNew()
	variant, err := g.Assign("u-1")
	if err != nil {
		t.Fatalf("Assign error: %v", err)
	}
	if variant == "" {
		t.Fatal("variant is empty")
	}
}

func TestAssignAfterStopRejected(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	_, err := g.Assign("u-2")
	if !errors.Is(err, impl.ErrEnrollmentStopped) {
		t.Fatalf("Assign after stop error = %v, want %v", err, impl.ErrEnrollmentStopped)
	}
}

func TestClassifyUnexposedUserRejected(t *testing.T) {
	g := grNew()
	_, err := g.ClassifyUser("ghost", impl.DispositionKeep, "", grBase)
	if !errors.Is(err, impl.ErrNotExposed) {
		t.Fatalf("ClassifyUser unexposed error = %v, want %v", err, impl.ErrNotExposed)
	}
}

func TestClassifyKeepRecordsSevenDayWindow(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	d := grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	if d.Kind != impl.DispositionKeep {
		t.Fatalf("kind = %q, want %q", d.Kind, impl.DispositionKeep)
	}
	wantEnd := grBase.Add(impl.CloseoutWindow)
	if !d.WindowEndsAt.Equal(wantEnd) {
		t.Fatalf("window end = %v, want %v", d.WindowEndsAt, wantEnd)
	}
	if d.ConfigGeneration != 1 {
		t.Fatalf("config generation = %d, want 1", d.ConfigGeneration)
	}
	if d.Applied {
		t.Fatal("applied = true, want false before ApplyDisposition")
	}
}

func TestClassifyTwiceRejected(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	_, err := g.ClassifyUser("u-1", impl.DispositionRollback, "", grBase)
	if !errors.Is(err, impl.ErrAlreadyClassified) {
		t.Fatalf("second ClassifyUser error = %v, want %v", err, impl.ErrAlreadyClassified)
	}
}

func TestApplyRollbackAdvancesGeneration(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionRollback, "", grBase)
	d, err := g.ApplyDisposition("u-1")
	if err != nil {
		t.Fatalf("ApplyDisposition error: %v", err)
	}
	if d.ConfigGeneration != 2 {
		t.Fatalf("disposition generation = %d, want 2", d.ConfigGeneration)
	}
	if !d.Applied {
		t.Fatal("applied = false, want true")
	}
	generation, err := g.ConfigGeneration("u-1")
	if err != nil {
		t.Fatalf("ConfigGeneration error: %v", err)
	}
	if generation != 2 {
		t.Fatalf("config generation = %d, want 2", generation)
	}
}

func TestApplyMigrateWritesCrossExperimentExclusion(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	if err := g.SetTargetCapacity("exp-b", 10); err != nil {
		t.Fatalf("SetTargetCapacity error: %v", err)
	}
	grClassify(t, g, "u-1", impl.DispositionMigrate, "exp-b", grBase)
	if _, err := g.ApplyDisposition("u-1"); err != nil {
		t.Fatalf("ApplyDisposition error: %v", err)
	}
	excluded, err := g.CrossExperimentExcluded("u-1", "exp-a")
	if err != nil {
		t.Fatalf("CrossExperimentExcluded old error: %v", err)
	}
	if !excluded {
		t.Fatal("old experiment excluded = false, want true")
	}
	targetExcluded, err := g.CrossExperimentExcluded("u-1", "exp-b")
	if err != nil {
		t.Fatalf("CrossExperimentExcluded target error: %v", err)
	}
	if targetExcluded {
		t.Fatal("target experiment excluded = true, want false")
	}
}

func TestApplyKeepKeepsGeneration(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	d, err := g.ApplyDisposition("u-1")
	if err != nil {
		t.Fatalf("ApplyDisposition error: %v", err)
	}
	if d.ConfigGeneration != 1 {
		t.Fatalf("keep generation = %d, want 1", d.ConfigGeneration)
	}
	if !d.Applied {
		t.Fatal("applied = false, want true")
	}
}

func TestReclassifyWithinWindowRejected(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	_, err := g.ReclassifyUser("u-1", impl.DispositionRollback, "", grBase.Add(24*time.Hour))
	if !errors.Is(err, impl.ErrWindowOpen) {
		t.Fatalf("ReclassifyUser inside window error = %v, want %v", err, impl.ErrWindowOpen)
	}
}

func TestReclassifyAfterWindowAllowed(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	later := grBase.Add(8 * 24 * time.Hour)
	d, err := g.ReclassifyUser("u-1", impl.DispositionRollback, "", later)
	if err != nil {
		t.Fatalf("ReclassifyUser error: %v", err)
	}
	if d.Kind != impl.DispositionRollback {
		t.Fatalf("kind = %q, want %q", d.Kind, impl.DispositionRollback)
	}
	wantEnd := later.Add(impl.CloseoutWindow)
	if !d.WindowEndsAt.Equal(wantEnd) {
		t.Fatalf("window end = %v, want %v", d.WindowEndsAt, wantEnd)
	}
}

func TestFinishCloseoutRequiresInflightComplete(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	err := g.FinishCloseout(grBase.Add(8 * 24 * time.Hour))
	if !errors.Is(err, impl.ErrInflight) {
		t.Fatalf("FinishCloseout with inflight error = %v, want %v", err, impl.ErrInflight)
	}
	if err := g.CompleteInflight("u-1"); err != nil {
		t.Fatalf("CompleteInflight error: %v", err)
	}
	if err := g.FinishCloseout(grBase.Add(8 * 24 * time.Hour)); err != nil {
		t.Fatalf("FinishCloseout error: %v", err)
	}
}

func TestFinishCloseoutMakesReadOnly(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	if err := g.CompleteInflight("u-1"); err != nil {
		t.Fatalf("CompleteInflight error: %v", err)
	}
	if err := g.FinishCloseout(grBase.Add(8 * 24 * time.Hour)); err != nil {
		t.Fatalf("FinishCloseout error: %v", err)
	}
	if _, err := g.ReclassifyUser("u-1", impl.DispositionRollback, "", grBase.Add(9*24*time.Hour)); !errors.Is(err, impl.ErrClosed) {
		t.Fatalf("ReclassifyUser after finish error = %v, want %v", err, impl.ErrClosed)
	}
	if _, err := g.ApplyDisposition("u-1"); !errors.Is(err, impl.ErrClosed) {
		t.Fatalf("ApplyDisposition after finish error = %v, want %v", err, impl.ErrClosed)
	}
}

func TestCheckCacheAcceptsCurrentGeneration(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionKeep, "", grBase)
	if err := g.CheckCache("u-1", 1); err != nil {
		t.Fatalf("CheckCache with current generation error: %v", err)
	}
}

func TestConcurrentApplySingleGeneration(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grStop(t, g)
	grClassify(t, g, "u-1", impl.DispositionRollback, "", grBase)
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = g.ApplyDisposition("u-1")
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d ApplyDisposition error: %v", i, errs[i])
		}
	}
	generation, err := g.ConfigGeneration("u-1")
	if err != nil {
		t.Fatalf("ConfigGeneration error: %v", err)
	}
	if generation != 2 {
		t.Fatalf("config generation = %d, want 2", generation)
	}
}

func TestSnapshotRestoresDispositions(t *testing.T) {
	g := grNew()
	grExpose(t, g, "u-1")
	grExpose(t, g, "u-2")
	grStop(t, g)
	if err := g.SetTargetCapacity("exp-b", 10); err != nil {
		t.Fatalf("SetTargetCapacity error: %v", err)
	}
	grClassify(t, g, "u-1", impl.DispositionRollback, "", grBase)
	grClassify(t, g, "u-2", impl.DispositionMigrate, "exp-b", grBase)
	if _, err := g.ApplyDisposition("u-1"); err != nil {
		t.Fatalf("ApplyDisposition u-1 error: %v", err)
	}
	if _, err := g.ApplyDisposition("u-2"); err != nil {
		t.Fatalf("ApplyDisposition u-2 error: %v", err)
	}
	payload, err := g.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot error: %v", err)
	}
	restored := impl.NewGrowthCloseoutDisposition("exp-a")
	if err := restored.RestoreSnapshot(payload); err != nil {
		t.Fatalf("RestoreSnapshot error: %v", err)
	}
	rollback, err := restored.UserDisposition("u-1")
	if err != nil {
		t.Fatalf("restored UserDisposition u-1 error: %v", err)
	}
	if rollback.Kind != impl.DispositionRollback || rollback.ConfigGeneration != 2 {
		t.Fatalf("restored rollback = %+v, want rollback with generation 2", rollback)
	}
	migrated, err := restored.UserDisposition("u-2")
	if err != nil {
		t.Fatalf("restored UserDisposition u-2 error: %v", err)
	}
	if migrated.Kind != impl.DispositionMigrate || !migrated.Excluded {
		t.Fatalf("restored migrate = %+v, want migrate with exclusion", migrated)
	}
	excluded, err := restored.CrossExperimentExcluded("u-2", "exp-a")
	if err != nil {
		t.Fatalf("restored CrossExperimentExcluded error: %v", err)
	}
	if !excluded {
		t.Fatal("restored old experiment exclusion = false, want true")
	}
}
