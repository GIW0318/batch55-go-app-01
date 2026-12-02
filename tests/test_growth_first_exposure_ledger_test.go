package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-growth-02"
)

func TestReserveAssignmentReserved(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	if assignment.Status != impl.AssignmentReserved {
		t.Fatalf("assignment status = %q, want %q", assignment.Status, impl.AssignmentReserved)
	}
	if assignment.Variant != "A" || assignment.ID == "" {
		t.Fatalf("assignment = %+v, want variant A with an id", assignment)
	}
}

func TestReservedOnlyNotInAnalysis(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	if _, err := g.ReserveAssignment("exp-1", "user-1", "A", 0); err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	if queue := g.AnalysisQueue("exp-1"); len(queue) != 0 {
		t.Fatalf("analysis queue = %v, want empty for reserved-only user", queue)
	}
	attribution, err := g.ExplainAttribution("exp-1", "user-1")
	if err != nil {
		t.Fatalf("ExplainAttribution returned error: %v", err)
	}
	if attribution.Locked {
		t.Fatalf("reserved-only user reported as locked: %+v", attribution)
	}
}

func TestReclaimBeforeWindowNoop(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	if _, err := g.ReserveAssignment("exp-1", "user-1", "A", 0); err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	result, err := g.ReclaimUnexposed("exp-1", 6*86400)
	if err != nil {
		t.Fatalf("ReclaimUnexposed returned error: %v", err)
	}
	if result.Reclaimed != 0 {
		t.Fatalf("reclaimed before window = %d, want 0", result.Reclaimed)
	}
	status, err := g.AssignmentStatus("exp-1", "user-1")
	if err != nil {
		t.Fatalf("AssignmentStatus returned error: %v", err)
	}
	if status != impl.AssignmentReserved {
		t.Fatalf("assignment status = %q, want %q", status, impl.AssignmentReserved)
	}
}

func TestReclaimAfterWindowAllowsReserve(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	if _, err := g.ReserveAssignment("exp-1", "user-1", "A", 0); err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	result, err := g.ReclaimUnexposed("exp-1", 8*86400)
	if err != nil {
		t.Fatalf("ReclaimUnexposed returned error: %v", err)
	}
	if result.Reclaimed != 1 {
		t.Fatalf("reclaimed after window = %d, want 1", result.Reclaimed)
	}
	status, err := g.AssignmentStatus("exp-1", "user-1")
	if err != nil {
		t.Fatalf("AssignmentStatus returned error: %v", err)
	}
	if status != impl.AssignmentReclaimed {
		t.Fatalf("assignment status = %q, want %q", status, impl.AssignmentReclaimed)
	}
	if _, err := g.ReserveAssignment("exp-1", "user-1", "B", 8*86400); err != nil {
		t.Fatalf("ReserveAssignment after reclaim returned error: %v", err)
	}
	status, err = g.AssignmentStatus("exp-1", "user-1")
	if err != nil {
		t.Fatalf("AssignmentStatus after reserve returned error: %v", err)
	}
	if status != impl.AssignmentReserved {
		t.Fatalf("assignment status after re-reserve = %q, want %q", status, impl.AssignmentReserved)
	}
}

func TestRecordExposureUnknownAssignmentRejected(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	event := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "A",
		AssignmentID: "missing",
		ExposureID:   "exp-1",
		At:           10,
	}
	if _, err := g.RecordExposure(event); !errors.Is(err, impl.ErrAssignmentNotFound) {
		t.Fatalf("exposure with unknown assignment error = %v, want ErrAssignmentNotFound", err)
	}
}

func TestRecordExposureVariantMismatchRejected(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	event := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "B",
		AssignmentID: assignment.ID,
		ExposureID:   "exp-1",
		At:           10,
	}
	if _, err := g.RecordExposure(event); !errors.Is(err, impl.ErrVariantMismatch) {
		t.Fatalf("variant mismatch error = %v, want ErrVariantMismatch", err)
	}
	if queue := g.AnalysisQueue("exp-1"); len(queue) != 0 {
		t.Fatalf("analysis queue after rejected exposure = %v, want empty", queue)
	}
}

func TestFirstExposureWritesLock(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	event := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "A",
		AssignmentID: assignment.ID,
		ExposureID:   "exp-1",
		At:           10,
	}
	result, err := g.RecordExposure(event)
	if err != nil {
		t.Fatalf("RecordExposure returned error: %v", err)
	}
	if result.Lock.Variant != "A" || result.Lock.ExposureID != "exp-1" {
		t.Fatalf("lock = %+v, want variant A and exposure exp-1", result.Lock)
	}
	queue := g.AnalysisQueue("exp-1")
	if len(queue) != 1 || queue[0] != "user-1" {
		t.Fatalf("analysis queue = %v, want [user-1]", queue)
	}
	status, err := g.AssignmentStatus("exp-1", "user-1")
	if err != nil {
		t.Fatalf("AssignmentStatus returned error: %v", err)
	}
	if status != impl.AssignmentLocked {
		t.Fatalf("assignment status = %q, want %q", status, impl.AssignmentLocked)
	}
}

func TestLockExposureIDFixed(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	first := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "A",
		AssignmentID: assignment.ID,
		ExposureID:   "exposure-1",
		At:           10,
	}
	if _, err := g.RecordExposure(first); err != nil {
		t.Fatalf("first RecordExposure returned error: %v", err)
	}
	second := first
	second.ExposureID = "exposure-2"
	second.At = 20
	if _, err := g.RecordExposure(second); err != nil {
		t.Fatalf("second RecordExposure returned error: %v", err)
	}
	attribution, err := g.ExplainAttribution("exp-1", "user-1")
	if err != nil {
		t.Fatalf("ExplainAttribution returned error: %v", err)
	}
	if attribution.ExposureID != "exposure-1" {
		t.Fatalf("first exposure id = %q, want exposure-1", attribution.ExposureID)
	}
	if queue := g.AnalysisQueue("exp-1"); len(queue) != 1 {
		t.Fatalf("analysis queue = %v, want one user", queue)
	}
}

func TestSecondVariantWritesConflictOnly(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	first := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "A",
		AssignmentID: assignment.ID,
		ExposureID:   "exposure-1",
		At:           10,
	}
	if _, err := g.RecordExposure(first); err != nil {
		t.Fatalf("RecordExposure returned error: %v", err)
	}
	conflictEvent := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "B",
		AssignmentID: assignment.ID,
		ExposureID:   "exposure-2",
		At:           20,
	}
	conflict, err := g.RecordConflictExposure(conflictEvent)
	if err != nil {
		t.Fatalf("RecordConflictExposure returned error: %v", err)
	}
	if conflict.FirstVariant != "A" || conflict.ConflictingVariant != "B" {
		t.Fatalf("conflict record = %+v, want A then B", conflict)
	}
	attribution, err := g.ExplainAttribution("exp-1", "user-1")
	if err != nil {
		t.Fatalf("ExplainAttribution returned error: %v", err)
	}
	if !attribution.Locked || attribution.Variant != "A" {
		t.Fatalf("attribution after conflict = %+v, want locked variant A", attribution)
	}
	if len(attribution.Conflicts) != 1 {
		t.Fatalf("conflicts = %v, want 1", attribution.Conflicts)
	}
	if queue := g.AnalysisQueue("exp-1"); len(queue) != 1 {
		t.Fatalf("analysis queue = %v, want one user", queue)
	}
}

func TestReclaimDoesNotTouchOtherExperiment(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	if _, err := g.ReserveAssignment("exp-1", "user-1", "A", 0); err != nil {
		t.Fatalf("ReserveAssignment(exp-1) returned error: %v", err)
	}
	if _, err := g.ReserveAssignment("exp-2", "user-1", "B", 0); err != nil {
		t.Fatalf("ReserveAssignment(exp-2) returned error: %v", err)
	}
	result, err := g.ReclaimUnexposed("exp-1", 8*86400)
	if err != nil {
		t.Fatalf("ReclaimUnexposed returned error: %v", err)
	}
	if result.Reclaimed != 1 {
		t.Fatalf("reclaimed in exp-1 = %d, want 1", result.Reclaimed)
	}
	exp1Status, err := g.AssignmentStatus("exp-1", "user-1")
	if err != nil {
		t.Fatalf("AssignmentStatus(exp-1) returned error: %v", err)
	}
	if exp1Status != impl.AssignmentReclaimed {
		t.Fatalf("exp-1 status = %q, want %q", exp1Status, impl.AssignmentReclaimed)
	}
	exp2Status, err := g.AssignmentStatus("exp-2", "user-1")
	if err != nil {
		t.Fatalf("AssignmentStatus(exp-2) returned error: %v", err)
	}
	if exp2Status != impl.AssignmentReserved {
		t.Fatalf("exp-2 status = %q, want %q", exp2Status, impl.AssignmentReserved)
	}
}

func TestReclaimDoesNotTouchLocked(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	event := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "A",
		AssignmentID: assignment.ID,
		ExposureID:   "exposure-1",
		At:           10,
	}
	if _, err := g.RecordExposure(event); err != nil {
		t.Fatalf("RecordExposure returned error: %v", err)
	}
	result, err := g.ReclaimUnexposed("exp-1", 8*86400)
	if err != nil {
		t.Fatalf("ReclaimUnexposed returned error: %v", err)
	}
	if result.Reclaimed != 0 {
		t.Fatalf("reclaimed locked assignment = %d, want 0", result.Reclaimed)
	}
	status, err := g.AssignmentStatus("exp-1", "user-1")
	if err != nil {
		t.Fatalf("AssignmentStatus returned error: %v", err)
	}
	if status != impl.AssignmentLocked {
		t.Fatalf("assignment status = %q, want %q", status, impl.AssignmentLocked)
	}
}

func TestSnapshotLedgerContainsState(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	event := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "A",
		AssignmentID: assignment.ID,
		ExposureID:   "exposure-1",
		At:           10,
	}
	if _, err := g.RecordExposure(event); err != nil {
		t.Fatalf("RecordExposure returned error: %v", err)
	}
	conflictEvent := event
	conflictEvent.Variant = "B"
	conflictEvent.ExposureID = "exposure-2"
	if _, err := g.RecordConflictExposure(conflictEvent); err != nil {
		t.Fatalf("RecordConflictExposure returned error: %v", err)
	}
	snapshot := g.SnapshotLedger()
	if len(snapshot.Assignments) != 1 || len(snapshot.Locks) != 1 || len(snapshot.Conflicts) != 1 {
		t.Fatalf("snapshot = %+v, want 1 assignment, 1 lock and 1 conflict", snapshot)
	}
	snapshot.Locks[0].Variant = "tampered"
	attribution, err := g.ExplainAttribution("exp-1", "user-1")
	if err != nil {
		t.Fatalf("ExplainAttribution returned error: %v", err)
	}
	if attribution.Variant != "A" {
		t.Fatalf("internal lock changed by snapshot mutation: %+v", attribution)
	}
}

func TestExplainAttributionReportsFields(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	event := impl.ExposureEvent{
		ExperimentID: "exp-1",
		UserID:       "user-1",
		Variant:      "A",
		AssignmentID: assignment.ID,
		ExposureID:   "exposure-1",
		At:           10,
	}
	if _, err := g.RecordExposure(event); err != nil {
		t.Fatalf("RecordExposure returned error: %v", err)
	}
	explanation, err := g.ExplainAttribution("exp-1", "user-1")
	if err != nil {
		t.Fatalf("ExplainAttribution returned error: %v", err)
	}
	if explanation.ExperimentID != "exp-1" || explanation.UserID != "user-1" {
		t.Fatalf("attribution identity = %+v", explanation)
	}
	if !explanation.Locked || explanation.Variant != "A" || explanation.ExposureID != "exposure-1" {
		t.Fatalf("attribution lock = %+v", explanation)
	}
}

func TestEndExperimentStateEnded(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	if err := g.EndExperiment("exp-1", 100); err != nil {
		t.Fatalf("EndExperiment returned error: %v", err)
	}
	state, err := g.ExperimentState("exp-1")
	if err != nil {
		t.Fatalf("ExperimentState returned error: %v", err)
	}
	if state != impl.ExperimentEnded {
		t.Fatalf("experiment state = %q, want %q", state, impl.ExperimentEnded)
	}
}

func TestConcurrentFirstExposureSingleLock(t *testing.T) {
	g := impl.NewGrowthFirstExposureLedger(7, 24)
	assignment, err := g.ReserveAssignment("exp-1", "user-1", "A", 0)
	if err != nil {
		t.Fatalf("ReserveAssignment returned error: %v", err)
	}
	events := []impl.ExposureEvent{
		{ExperimentID: "exp-1", UserID: "user-1", Variant: "A", AssignmentID: assignment.ID, ExposureID: "exposure-1", At: 10},
		{ExperimentID: "exp-1", UserID: "user-1", Variant: "A", AssignmentID: assignment.ID, ExposureID: "exposure-2", At: 11},
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func(i int) {
			defer wg.Done()
			_, errs[i] = g.RecordExposure(events[i])
		}(i)
	}
	wg.Wait()
	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		}
	}
	if success < 1 {
		t.Fatalf("no concurrent exposure succeeded (errors: %v)", errs)
	}
	if queue := g.AnalysisQueue("exp-1"); len(queue) != 1 {
		t.Fatalf("analysis queue after concurrent exposure = %v, want one user", queue)
	}
	attribution, err := g.ExplainAttribution("exp-1", "user-1")
	if err != nil {
		t.Fatalf("ExplainAttribution returned error: %v", err)
	}
	if !attribution.Locked {
		t.Fatalf("concurrent exposure did not lock the user: %+v", attribution)
	}
}
