package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-integration-10"
)

func registerSyncCursor(t *testing.T, s *impl.IntegrationSyncCursorRecovery) *impl.Cursor {
	t.Helper()
	cursor, err := s.RegisterCursor("cur-1", "gen-0", 100, 0, 10000)
	if err != nil {
		t.Fatalf("RegisterCursor: %v", err)
	}
	if cursor == nil {
		t.Fatal("RegisterCursor returned nil cursor")
	}
	return cursor
}

func startRebuildForTest(t *testing.T, s *impl.IntegrationSyncCursorRecovery) (*impl.Cursor, *impl.SyncJob) {
	t.Helper()
	cursor := registerSyncCursor(t, s)
	check, err := s.ValidateGeneration("cur-1", "gen-1", 100)
	if err != nil {
		t.Fatalf("ValidateGeneration: %v", err)
	}
	if check == nil || check.Valid {
		t.Fatalf("ValidateGeneration = %+v, want invalid", check)
	}
	job, err := s.StartRebuild("cur-1", "gen-1", 500, 200)
	if err != nil {
		t.Fatalf("StartRebuild: %v", err)
	}
	if job == nil {
		t.Fatal("StartRebuild returned nil job")
	}
	return cursor, job
}

func applySyncChange(t *testing.T, s *impl.IntegrationSyncCursorRecovery, change impl.Change) impl.ApplyResult {
	t.Helper()
	result, err := s.ApplyChange("cur-1", change, 300)
	if err != nil {
		t.Fatalf("ApplyChange(%s v%d): %v", change.Key, change.Version, err)
	}
	return result
}

func TestRegisterCursorStartsValid(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	cursor := registerSyncCursor(t, s)
	if cursor.ID != "cur-1" || cursor.Generation != "gen-0" || cursor.Position != 100 {
		t.Fatalf("cursor = %+v", cursor)
	}
	if cursor.Status != impl.CursorValid {
		t.Fatalf("status = %q, want %q", cursor.Status, impl.CursorValid)
	}
	if cursor.ExpiresAt != 10000 {
		t.Fatalf("expires at = %d, want 10000", cursor.ExpiresAt)
	}
}

func TestRegisterDuplicateCursorRejected(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	registerSyncCursor(t, s)
	_, err := s.RegisterCursor("cur-1", "gen-1", 10, 0, 5000)
	if !errors.Is(err, impl.ErrCursorExists) {
		t.Fatalf("duplicate RegisterCursor error = %v, want ErrCursorExists", err)
	}
}

func TestValidateSameGenerationStaysValid(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	registerSyncCursor(t, s)
	check, err := s.ValidateGeneration("cur-1", "gen-0", 100)
	if err != nil {
		t.Fatalf("ValidateGeneration: %v", err)
	}
	if !check.Valid || check.Reason != "ok" {
		t.Fatalf("validation = %+v, want valid/ok", check)
	}
	cursor, err := s.CursorByID("cur-1")
	if err != nil {
		t.Fatalf("CursorByID: %v", err)
	}
	if cursor.Status != impl.CursorValid || cursor.Position != 100 {
		t.Fatalf("cursor after validation = %+v", cursor)
	}
}

func TestValidateGenerationMismatchInvalidates(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	registerSyncCursor(t, s)
	check, err := s.ValidateGeneration("cur-1", "gen-1", 100)
	if err != nil {
		t.Fatalf("ValidateGeneration: %v", err)
	}
	if check.Valid || check.Reason != "generation_mismatch" {
		t.Fatalf("validation = %+v, want invalid/generation_mismatch", check)
	}
	cursor, err := s.CursorByID("cur-1")
	if err != nil {
		t.Fatalf("CursorByID: %v", err)
	}
	if cursor.Status != impl.CursorInvalid {
		t.Fatalf("status = %q, want %q", cursor.Status, impl.CursorInvalid)
	}
}

func TestValidateExpiredCursorInvalidates(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	if _, err := s.RegisterCursor("cur-1", "gen-0", 100, 0, 1000); err != nil {
		t.Fatalf("RegisterCursor: %v", err)
	}
	check, err := s.ValidateGeneration("cur-1", "gen-0", 1001)
	if err != nil {
		t.Fatalf("ValidateGeneration: %v", err)
	}
	if check.Valid || check.Reason != "expired" {
		t.Fatalf("validation = %+v, want invalid/expired", check)
	}
	cursor, err := s.CursorByID("cur-1")
	if err != nil {
		t.Fatalf("CursorByID: %v", err)
	}
	if cursor.Status != impl.CursorInvalid {
		t.Fatalf("status = %q, want %q", cursor.Status, impl.CursorInvalid)
	}
}

func TestInvalidateStopsIncrementalApply(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	registerSyncCursor(t, s)
	cursor, err := s.InvalidateCursor("cur-1", "operator reset", 200)
	if err != nil {
		t.Fatalf("InvalidateCursor: %v", err)
	}
	if cursor.Status != impl.CursorInvalid {
		t.Fatalf("status = %q, want %q", cursor.Status, impl.CursorInvalid)
	}
	_, err = s.ApplyChange("cur-1", impl.Change{Key: "k1", Version: 1, Payload: "v1"}, 201)
	if !errors.Is(err, impl.ErrIncrementalStopped) {
		t.Fatalf("ApplyChange error = %v, want ErrIncrementalStopped", err)
	}
}

func TestStartRebuildRequiresInvalidCursor(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	registerSyncCursor(t, s)
	if _, err := s.StartRebuild("cur-1", "gen-1", 500, 200); !errors.Is(err, impl.ErrCursorNotInvalid) {
		t.Fatalf("StartRebuild error = %v, want ErrCursorNotInvalid", err)
	}
}

func TestStartRebuildCreatesRunningJob(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	if job.CursorID != "cur-1" || job.SourceGeneration != "gen-1" {
		t.Fatalf("job = %+v", job)
	}
	if job.Mode != impl.JobRebuild || job.Status != impl.JobRunning {
		t.Fatalf("job mode/status = %q/%q, want rebuild/running", job.Mode, job.Status)
	}
	if job.RebuildWatermark != 500 {
		t.Fatalf("watermark = %d, want 500", job.RebuildWatermark)
	}
	cursor, err := s.CursorByID("cur-1")
	if err != nil {
		t.Fatalf("CursorByID: %v", err)
	}
	if cursor.Status != impl.CursorRebuilding {
		t.Fatalf("cursor status = %q, want %q", cursor.Status, impl.CursorRebuilding)
	}
}

func TestApplySameVersionTwiceDeduplicates(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	first := applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 2, Payload: "a"})
	if !first.Applied || first.Duplicate {
		t.Fatalf("first apply = %+v, want applied", first)
	}
	second := applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 2, Payload: "a-again"})
	if second.Applied || !second.Duplicate {
		t.Fatalf("second apply = %+v, want duplicate", second)
	}
	stored, err := s.JobByID(job.ID)
	if err != nil {
		t.Fatalf("JobByID: %v", err)
	}
	if stored.AppliedCount != 1 || stored.DuplicateCount != 1 {
		t.Fatalf("job counts = %d applied / %d duplicate, want 1/1", stored.AppliedCount, stored.DuplicateCount)
	}
}

func TestApplyHigherVersionWinsAndStaleIgnored(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 2, Payload: "v2"})
	applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 5, Payload: "v5"})
	stale := applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 3, Payload: "v3"})
	if stale.Applied || !stale.Duplicate {
		t.Fatalf("stale apply = %+v, want duplicate", stale)
	}
	stored, err := s.JobByID(job.ID)
	if err != nil {
		t.Fatalf("JobByID: %v", err)
	}
	if stored.AppliedCount != 2 || stored.DuplicateCount != 1 {
		t.Fatalf("job counts = %d/%d, want 2/1", stored.AppliedCount, stored.DuplicateCount)
	}
}

func TestVerifyRebuildRejectsCountMismatch(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 1, Payload: "v1"})
	if _, err := s.VerifyRebuild(job.ID, 2, 400); !errors.Is(err, impl.ErrRebuildMismatch) {
		t.Fatalf("VerifyRebuild error = %v, want ErrRebuildMismatch", err)
	}
	stored, err := s.JobByID(job.ID)
	if err != nil {
		t.Fatalf("JobByID: %v", err)
	}
	if stored.Status != impl.JobRunning {
		t.Fatalf("job status = %q, want still running", stored.Status)
	}
}

func TestCatchUpBeforeVerifyRejected(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	if _, err := s.CatchUp(job.ID, 400); !errors.Is(err, impl.ErrRebuildIncomplete) {
		t.Fatalf("CatchUp error = %v, want ErrRebuildIncomplete", err)
	}
}

func TestVerifyAndCatchUpProducesNewCursor(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 1, Payload: "v1"})
	applySyncChange(t, s, impl.Change{Key: "sku-2", Version: 1, Payload: "v1"})
	verified, err := s.VerifyRebuild(job.ID, 2, 400)
	if err != nil {
		t.Fatalf("VerifyRebuild: %v", err)
	}
	if verified.Status != impl.JobVerified {
		t.Fatalf("job status = %q, want %q", verified.Status, impl.JobVerified)
	}
	next, err := s.CatchUp(job.ID, 500)
	if err != nil {
		t.Fatalf("CatchUp: %v", err)
	}
	if next.ID == "" || next.ID == "cur-1" {
		t.Fatalf("new cursor ID = %q, want a fresh ID", next.ID)
	}
	if next.Status != impl.CursorValid || next.Position != 500 || next.Generation != "gen-1" {
		t.Fatalf("new cursor = %+v", next)
	}
	old, err := s.CursorByID("cur-1")
	if err != nil {
		t.Fatalf("CursorByID old: %v", err)
	}
	if old.Status != impl.CursorSuperseded {
		t.Fatalf("old cursor status = %q, want %q", old.Status, impl.CursorSuperseded)
	}
}

func TestOldCursorUnusableAfterCatchUp(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	applySyncChange(t, s, impl.Change{Key: "sku-1", Version: 1, Payload: "v1"})
	if _, err := s.VerifyRebuild(job.ID, 1, 400); err != nil {
		t.Fatalf("VerifyRebuild: %v", err)
	}
	if _, err := s.CatchUp(job.ID, 500); err != nil {
		t.Fatalf("CatchUp: %v", err)
	}
	_, err := s.ApplyChange("cur-1", impl.Change{Key: "sku-1", Version: 2, Payload: "v2"}, 501)
	if !errors.Is(err, impl.ErrCursorSuperseded) {
		t.Fatalf("ApplyChange old cursor error = %v, want ErrCursorSuperseded", err)
	}
}

func TestRebuildFailureStopsIncrementalAndKeepsCursor(t *testing.T) {
	s := impl.NewIntegrationSyncCursorRecovery()
	_, job := startRebuildForTest(t, s)
	if err := s.FailRebuild(job.ID, "source unavailable", 300); err != nil {
		t.Fatalf("FailRebuild: %v", err)
	}
	job, err := s.JobByID(job.ID)
	if err != nil {
		t.Fatalf("JobByID: %v", err)
	}
	if job.Status != impl.JobFailed || job.FailureReason != "source unavailable" {
		t.Fatalf("failed job = %+v", job)
	}
	cursor, err := s.CursorByID("cur-1")
	if err != nil {
		t.Fatalf("CursorByID: %v", err)
	}
	if cursor.Status != impl.CursorInvalid {
		t.Fatalf("cursor status = %q, want %q", cursor.Status, impl.CursorInvalid)
	}
	_, err = s.ApplyChange("cur-1", impl.Change{Key: "sku-1", Version: 1, Payload: "v1"}, 301)
	if !errors.Is(err, impl.ErrIncrementalStopped) {
		t.Fatalf("ApplyChange after failure = %v, want ErrIncrementalStopped", err)
	}
	if history := s.History("cur-1"); len(history) < 3 {
		t.Fatalf("history length = %d, want at least 3 events", len(history))
	}
}
