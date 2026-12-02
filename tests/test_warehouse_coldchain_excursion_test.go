package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-05"
)

var coldBase = time.Date(2026, 4, 6, 8, 0, 0, 0, time.UTC)

func newColdchain(t *testing.T, limitMinutes int) *impl.WarehouseColdchainExcursion {
	t.Helper()
	return impl.NewWarehouseColdchainExcursion(limitMinutes)
}

func openColdExcursion(t *testing.T, w *impl.WarehouseColdchainExcursion, batchID string, at time.Time) string {
	t.Helper()
	id, err := w.OpenExcursion(batchID, at)
	if err != nil {
		t.Fatalf("OpenExcursion(%s): %v", batchID, err)
	}
	return id
}

func closeColdExcursion(t *testing.T, w *impl.WarehouseColdchainExcursion, batchID string, at time.Time) int {
	t.Helper()
	minutes, err := w.CloseExcursion(batchID, at)
	if err != nil {
		t.Fatalf("CloseExcursion(%s): %v", batchID, err)
	}
	return minutes
}

func coldOffset(t *testing.T, w *impl.WarehouseColdchainExcursion, batchID string) impl.OffsetSnapshot {
	t.Helper()
	snapshot, err := w.CumulativeOffset(batchID)
	if err != nil {
		t.Fatalf("CumulativeOffset(%s): %v", batchID, err)
	}
	return snapshot
}

func raiseColdOffset(t *testing.T, w *impl.WarehouseColdchainExcursion, batchID string, at time.Time, minutes int) {
	t.Helper()
	openColdExcursion(t, w, batchID, at)
	closeColdExcursion(t, w, batchID, at.Add(time.Duration(minutes)*time.Minute))
}

func TestWarmBackPausesAndKeepsCumulative(t *testing.T) {
	w := newColdchain(t, 60)
	openColdExcursion(t, w, "b-1", coldBase)
	if got := closeColdExcursion(t, w, "b-1", coldBase.Add(40*time.Minute)); got != 40 {
		t.Fatalf("cumulative after 40 minutes = %d, want 40", got)
	}
	snapshot := coldOffset(t, w, "b-1")
	if snapshot.Minutes != 40 {
		t.Fatalf("cumulative offset after warm-back = %d, want 40", snapshot.Minutes)
	}
	if snapshot.Version != 1 {
		t.Fatalf("cumulative version = %d, want 1", snapshot.Version)
	}
	if snapshot.State != impl.TempNormal {
		t.Fatalf("batch state = %v, want TempNormal after warm-back", snapshot.State)
	}
	interval, err := w.CurrentInterval("b-1")
	if err != nil {
		t.Fatalf("CurrentInterval: %v", err)
	}
	if interval.State != impl.IntervalPaused {
		t.Fatalf("interval state = %v, want IntervalPaused after warm-back", interval.State)
	}
	if interval.Minutes != 40 {
		t.Fatalf("interval minutes = %d, want 40", interval.Minutes)
	}
}

func TestSecondExcursionCrossesThreshold(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 40)
	raiseColdOffset(t, w, "b-1", coldBase.Add(40*time.Minute), 25)

	snapshot := coldOffset(t, w, "b-1")
	if snapshot.Minutes != 65 {
		t.Fatalf("cumulative offset = %d, want 65", snapshot.Minutes)
	}
	if snapshot.Version != 2 {
		t.Fatalf("cumulative version = %d, want 2", snapshot.Version)
	}
	if snapshot.State != impl.TempPendingAssessment {
		t.Fatalf("batch state = %v, want TempPendingAssessment", snapshot.State)
	}
	state, err := w.BatchState("b-1")
	if err != nil {
		t.Fatalf("BatchState: %v", err)
	}
	if state != impl.TempPendingAssessment {
		t.Fatalf("BatchState = %v, want TempPendingAssessment", state)
	}
}

func TestRepeatedOpenDoesNotDoubleCount(t *testing.T) {
	w := newColdchain(t, 60)
	openColdExcursion(t, w, "b-1", coldBase)
	if _, err := w.OpenExcursion("b-1", coldBase.Add(5*time.Minute)); !errors.Is(err, impl.ErrExcursionOpen) {
		t.Fatalf("second OpenExcursion error = %v, want ErrExcursionOpen", err)
	}
	if got := closeColdExcursion(t, w, "b-1", coldBase.Add(10*time.Minute)); got != 10 {
		t.Fatalf("cumulative after rejected duplicate open = %d, want 10", got)
	}
	if snapshot := coldOffset(t, w, "b-1"); snapshot.Minutes != 10 || snapshot.Version != 1 {
		t.Fatalf("offset after duplicate open = %+v, want 10 minutes at version 1", snapshot)
	}
}

func TestCumulativeVersionIncreasesMonotonically(t *testing.T) {
	w := newColdchain(t, 100)
	raiseColdOffset(t, w, "b-1", coldBase, 10)
	first := coldOffset(t, w, "b-1")
	raiseColdOffset(t, w, "b-1", coldBase.Add(20*time.Minute), 20)
	second := coldOffset(t, w, "b-1")
	raiseColdOffset(t, w, "b-1", coldBase.Add(60*time.Minute), 5)
	third := coldOffset(t, w, "b-1")

	if first.Minutes != 10 || second.Minutes != 30 || third.Minutes != 35 {
		t.Fatalf("cumulative sequence = %d,%d,%d, want 10,30,35", first.Minutes, second.Minutes, third.Minutes)
	}
	if first.Version != 1 || second.Version != 2 || third.Version != 3 {
		t.Fatalf("version sequence = %d,%d,%d, want 1,2,3", first.Version, second.Version, third.Version)
	}
	if third.Minutes < second.Minutes || second.Minutes < first.Minutes {
		t.Fatalf("cumulative offset decreased: %d,%d,%d", first.Minutes, second.Minutes, third.Minutes)
	}
}

func TestBelowThresholdCannotBeAssessed(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 30)
	state, err := w.BatchState("b-1")
	if err != nil {
		t.Fatalf("BatchState: %v", err)
	}
	if state != impl.TempNormal {
		t.Fatalf("state below threshold = %v, want TempNormal", state)
	}
	if _, err := w.CreateAssessment("b-1", coldBase.Add(30*time.Minute)); !errors.Is(err, impl.ErrAssessmentNotAllowed) {
		t.Fatalf("CreateAssessment below threshold error = %v, want ErrAssessmentNotAllowed", err)
	}
}

func TestAssessmentBindsCumulativeVersion(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 40)
	raiseColdOffset(t, w, "b-1", coldBase.Add(40*time.Minute), 25)

	assessment, err := w.CreateAssessment("b-1", coldBase.Add(65*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment: %v", err)
	}
	if assessment.BoundVersion != 2 {
		t.Fatalf("assessment bound version = %d, want 2", assessment.BoundVersion)
	}
	if assessment.State != impl.AssessmentOpen {
		t.Fatalf("assessment state = %v, want AssessmentOpen", assessment.State)
	}
	if assessment.BatchID != "b-1" {
		t.Fatalf("assessment batch = %s, want b-1", assessment.BatchID)
	}
}

func TestConcurrentAssessmentCreationAllowsOne(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 40)
	raiseColdOffset(t, w, "b-1", coldBase.Add(40*time.Minute), 25)

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	conflicts := 0
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			_, err := w.CreateAssessment("b-1", coldBase.Add(66*time.Minute))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else if errors.Is(err, impl.ErrAssessmentOpen) {
				conflicts++
			} else {
				t.Errorf("concurrent CreateAssessment unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("successful assessment creations = %d, want exactly 1", successes)
	}
	if conflicts != workers-1 {
		t.Fatalf("conflicting assessment creations = %d, want %d", conflicts, workers-1)
	}
	assessment, err := w.AssessmentFor("b-1")
	if err != nil {
		t.Fatalf("AssessmentFor: %v", err)
	}
	if assessment.State != impl.AssessmentOpen || assessment.ID == "" {
		t.Fatalf("assessment after concurrent creation = %+v, want one open assessment", assessment)
	}
}

func TestReleaseConclusionReleasesBatch(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 65)
	assessment, err := w.CreateAssessment("b-1", coldBase.Add(65*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment: %v", err)
	}
	if err := w.SubmitConclusion(assessment.ID, impl.OutcomeRelease, "within release policy"); err != nil {
		t.Fatalf("SubmitConclusion: %v", err)
	}
	if err := w.ExecuteDisposition(assessment.ID); err != nil {
		t.Fatalf("ExecuteDisposition: %v", err)
	}
	if state, err := w.BatchState("b-1"); err != nil || state != impl.TempReleased {
		t.Fatalf("state after release = %v, %v; want TempReleased", state, err)
	}
	stored, err := w.AssessmentFor("b-1")
	if err != nil {
		t.Fatalf("AssessmentFor: %v", err)
	}
	if stored.State != impl.AssessmentExecuted || stored.Outcome != impl.OutcomeRelease {
		t.Fatalf("assessment after release = %+v, want executed release", stored)
	}
}

func TestDowngradeConclusionDowngradesBatch(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 65)
	assessment, err := w.CreateAssessment("b-1", coldBase.Add(65*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment: %v", err)
	}
	if err := w.SubmitConclusion(assessment.ID, impl.OutcomeDowngrade, "shorten shelf life"); err != nil {
		t.Fatalf("SubmitConclusion: %v", err)
	}
	if err := w.ExecuteDisposition(assessment.ID); err != nil {
		t.Fatalf("ExecuteDisposition: %v", err)
	}
	if state, err := w.BatchState("b-1"); err != nil || state != impl.TempDowngraded {
		t.Fatalf("state after downgrade = %v, %v; want TempDowngraded", state, err)
	}
}

func TestScrapConclusionIsTerminal(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 65)
	assessment, err := w.CreateAssessment("b-1", coldBase.Add(65*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment: %v", err)
	}
	if err := w.SubmitConclusion(assessment.ID, impl.OutcomeScrap, "temperature abuse"); err != nil {
		t.Fatalf("SubmitConclusion: %v", err)
	}
	if err := w.ExecuteDisposition(assessment.ID); err != nil {
		t.Fatalf("ExecuteDisposition: %v", err)
	}
	if state, err := w.BatchState("b-1"); err != nil || state != impl.TempScrapped {
		t.Fatalf("state after scrap = %v, %v; want TempScrapped", state, err)
	}
	if _, err := w.CreateAssessment("b-1", coldBase.Add(90*time.Minute)); !errors.Is(err, impl.ErrScrapped) {
		t.Fatalf("CreateAssessment after scrap error = %v, want ErrScrapped", err)
	}
}

func TestNewOffsetAfterConclusionReturnsToPending(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 65)
	first, err := w.CreateAssessment("b-1", coldBase.Add(65*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment: %v", err)
	}
	if err := w.SubmitConclusion(first.ID, impl.OutcomeRelease, "release"); err != nil {
		t.Fatalf("SubmitConclusion: %v", err)
	}
	if err := w.ExecuteDisposition(first.ID); err != nil {
		t.Fatalf("ExecuteDisposition: %v", err)
	}

	raiseColdOffset(t, w, "b-1", coldBase.Add(100*time.Minute), 10)
	snapshot := coldOffset(t, w, "b-1")
	if snapshot.Minutes != 75 || snapshot.Version != 2 {
		t.Fatalf("offset after new excursion = %d minutes at version %d, want 75 at version 2", snapshot.Minutes, snapshot.Version)
	}
	if snapshot.State != impl.TempPendingAssessment {
		t.Fatalf("state after new excursion = %v, want TempPendingAssessment", snapshot.State)
	}
	second, err := w.CreateAssessment("b-1", coldBase.Add(110*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment after new excursion: %v", err)
	}
	if second.BoundVersion != 2 {
		t.Fatalf("second assessment bound version = %d, want 2", second.BoundVersion)
	}
	if second.ID == first.ID {
		t.Fatalf("second assessment reused the executed assessment identifier %q", second.ID)
	}
}

func TestStaleConclusionIsRejected(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 65)
	assessment, err := w.CreateAssessment("b-1", coldBase.Add(65*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment: %v", err)
	}
	raiseColdOffset(t, w, "b-1", coldBase.Add(65*time.Minute), 10)
	if err := w.SubmitConclusion(assessment.ID, impl.OutcomeRelease, "release"); err != nil {
		t.Fatalf("SubmitConclusion: %v", err)
	}
	if err := w.ExecuteDisposition(assessment.ID); !errors.Is(err, impl.ErrStaleConclusion) {
		t.Fatalf("ExecuteDisposition with stale version error = %v, want ErrStaleConclusion", err)
	}
	if state, err := w.BatchState("b-1"); err != nil || state != impl.TempPendingAssessment {
		t.Fatalf("state after stale conclusion = %v, %v; want TempPendingAssessment", state, err)
	}
	stored, err := w.AssessmentFor("b-1")
	if err != nil {
		t.Fatalf("AssessmentFor: %v", err)
	}
	if stored.State != impl.AssessmentConcluded {
		t.Fatalf("stale assessment state = %v, want AssessmentConcluded", stored.State)
	}
}

func TestSamplingIsSortedAndCounted(t *testing.T) {
	w := newColdchain(t, 60)
	if err := w.RecordSample("b-1", coldBase.Add(2*time.Minute), 10.5); err != nil {
		t.Fatalf("RecordSample late: %v", err)
	}
	if err := w.RecordSample("b-1", coldBase, 7.0); err != nil {
		t.Fatalf("RecordSample first: %v", err)
	}
	if err := w.RecordSample("b-1", coldBase.Add(time.Minute), 9.2); err != nil {
		t.Fatalf("RecordSample middle: %v", err)
	}
	samples := w.Samples("b-1")
	if len(samples) != 3 {
		t.Fatalf("sample count = %d, want 3", len(samples))
	}
	if !samples[0].At.Equal(coldBase) || samples[1].Celsius != 9.2 || !samples[2].At.Equal(coldBase.Add(2*time.Minute)) {
		t.Fatalf("samples not sorted by time: %+v", samples)
	}
	if count := w.SampleCount("b-1"); count != 3 {
		t.Fatalf("SampleCount = %d, want 3", count)
	}
}

func TestExportByZoneListsOnlyOffsetBatches(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 65)
	raiseColdOffset(t, w, "b-4", coldBase, 40)
	raiseColdOffset(t, w, "b-3", coldBase, 30)
	if err := w.AssignZone("b-1", "cold-a"); err != nil {
		t.Fatalf("AssignZone(b-1): %v", err)
	}
	if err := w.AssignZone("b-2", "cold-a"); err != nil {
		t.Fatalf("AssignZone(b-2): %v", err)
	}
	if err := w.AssignZone("b-3", "cold-b"); err != nil {
		t.Fatalf("AssignZone(b-3): %v", err)
	}
	if err := w.AssignZone("b-4", "cold-a"); err != nil {
		t.Fatalf("AssignZone(b-4): %v", err)
	}

	rows := w.ExportByZone("cold-a")
	if len(rows) != 2 {
		t.Fatalf("zone export rows = %d, want 2 offset batches", len(rows))
	}
	if rows[0].BatchID != "b-1" || rows[1].BatchID != "b-4" {
		t.Fatalf("zone export order = %s,%s, want b-1,b-4", rows[0].BatchID, rows[1].BatchID)
	}
	if rows[0].Minutes != 65 || rows[1].Minutes != 40 {
		t.Fatalf("zone export minutes = %d,%d, want 65,40", rows[0].Minutes, rows[1].Minutes)
	}
	if rows[0].ZoneID != "cold-a" {
		t.Fatalf("zone export zone = %s, want cold-a", rows[0].ZoneID)
	}
}

func TestExecuteWithoutConclusionIsRejected(t *testing.T) {
	w := newColdchain(t, 60)
	raiseColdOffset(t, w, "b-1", coldBase, 65)
	assessment, err := w.CreateAssessment("b-1", coldBase.Add(65*time.Minute))
	if err != nil {
		t.Fatalf("CreateAssessment: %v", err)
	}
	if err := w.ExecuteDisposition(assessment.ID); !errors.Is(err, impl.ErrAssessmentNotConcluded) {
		t.Fatalf("ExecuteDisposition without conclusion error = %v, want ErrAssessmentNotConcluded", err)
	}
	if state, err := w.BatchState("b-1"); err != nil || state != impl.TempPendingAssessment {
		t.Fatalf("state after rejected execution = %v, %v; want TempPendingAssessment", state, err)
	}
	if stored, err := w.AssessmentFor("b-1"); err != nil || stored.State != impl.AssessmentOpen {
		t.Fatalf("assessment state after rejected execution = %v, %v; want AssessmentOpen", stored.State, err)
	}
}
