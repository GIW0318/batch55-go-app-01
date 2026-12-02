package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-05"
)

func projectDay(t *testing.T, value string) time.Time {
	t.Helper()
	day, err := time.Parse(impl.DateLayout, value)
	if err != nil {
		t.Fatalf("parse date %q: %v", value, err)
	}
	return day.UTC()
}

func holidayLookup(holidays []string) map[string]bool {
	set := make(map[string]bool, len(holidays))
	for _, holiday := range holidays {
		set[holiday] = true
	}
	return set
}

func isProjectWorkday(day time.Time, holidays map[string]bool) bool {
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		return false
	}
	return !holidays[day.Format(impl.DateLayout)]
}

func projectWorkdaysBetween(t *testing.T, from, to string, holidays []string) int {
	t.Helper()
	start := projectDay(t, from)
	end := projectDay(t, to)
	set := holidayLookup(holidays)
	count := 0
	for day := start.AddDate(0, 0, 1); day.Before(end); day = day.AddDate(0, 0, 1) {
		if isProjectWorkday(day, set) {
			count++
		}
	}
	return count
}

func newProjectRescheduler(t *testing.T, holidays []string) *impl.ProjectBulkRescheduler {
	t.Helper()
	r := impl.NewProjectBulkRescheduler(holidays)
	if err := r.SetProjectStart("p1", "2026-01-05"); err != nil {
		t.Fatalf("SetProjectStart: %v", err)
	}
	return r
}

func addProjectTask(t *testing.T, r *impl.ProjectBulkRescheduler, taskID, start, end string, deps ...impl.Dependency) {
	t.Helper()
	task := impl.Task{
		ProjectID: "p1",
		TaskID:    taskID,
		Start:     start,
		End:       end,
		Deps:      deps,
	}
	if err := r.AddTask(task); err != nil {
		t.Fatalf("AddTask(%s): %v", taskID, err)
	}
}

func createProjectBatch(t *testing.T, r *impl.ProjectBulkRescheduler, batchID string, taskIDs, anchors []string, shift int) {
	t.Helper()
	spec := impl.BatchSpec{
		ProjectID:     "p1",
		TaskIDs:       taskIDs,
		Anchors:       anchors,
		ShiftWorkdays: shift,
	}
	if err := r.CreateBatch(batchID, spec); err != nil {
		t.Fatalf("CreateBatch(%s): %v", batchID, err)
	}
}

func precheckProjectBatch(t *testing.T, r *impl.ProjectBulkRescheduler, batchID string) impl.PrecheckReport {
	t.Helper()
	report, err := r.Precheck(batchID)
	if err != nil {
		t.Fatalf("Precheck(%s): %v", batchID, err)
	}
	return report
}

func applyProjectBatch(t *testing.T, r *impl.ProjectBulkRescheduler, batchID string) impl.ApplyResult {
	t.Helper()
	result, err := r.Apply(batchID)
	if err != nil {
		t.Fatalf("Apply(%s): %v", batchID, err)
	}
	return result
}

func projectSchedule(t *testing.T, r *impl.ProjectBulkRescheduler, taskID string, revision int) impl.Schedule {
	t.Helper()
	schedule, err := r.TaskSchedule("p1", taskID, revision)
	if err != nil {
		t.Fatalf("TaskSchedule(%s, rev %d): %v", taskID, revision, err)
	}
	return schedule
}

func TestBatchStartsAsDraftAndPrechecks(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)

	state, err := r.BatchState("b-1")
	if err != nil {
		t.Fatalf("BatchState after create: %v", err)
	}
	if state != impl.BatchDraft {
		t.Fatalf("state after create = %v, want BatchDraft", state)
	}
	report := precheckProjectBatch(t, r, "b-1")
	if !report.OK {
		t.Fatalf("precheck report not OK: %+v", report.Conflicts)
	}
	if len(report.Conflicts) != 0 {
		t.Fatalf("precheck conflicts = %+v, want none", report.Conflicts)
	}
	state, err = r.BatchState("b-1")
	if err != nil {
		t.Fatalf("BatchState after precheck: %v", err)
	}
	if state != impl.BatchPrechecked {
		t.Fatalf("state after precheck = %v, want BatchPrechecked", state)
	}
}

func TestShiftMovesNonAnchorTaskByWorkdays(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")

	result := applyProjectBatch(t, r, "b-1")
	if !result.Applied {
		t.Fatalf("apply result not marked applied: %+v", result)
	}
	if result.FromRevision != 1 || result.ToRevision != 2 {
		t.Fatalf("revision range = %d..%d, want 1..2", result.FromRevision, result.ToRevision)
	}
	if !reflect.DeepEqual(result.MovedTasks, []string{"T1"}) {
		t.Fatalf("moved tasks = %v, want [T1]", result.MovedTasks)
	}
	schedule := projectSchedule(t, r, "T1", 2)
	if schedule.Start != "2026-01-12" || schedule.End != "2026-01-16" {
		t.Fatalf("shifted schedule = %s..%s, want 2026-01-12..2026-01-16", schedule.Start, schedule.End)
	}
}

func TestWorkCalendarSkipsWeekendAndHoliday(t *testing.T) {
	holidays := []string{"2026-06-08"}
	r := newProjectRescheduler(t, holidays)
	if err := r.SetProjectStart("p1", "2026-06-01"); err != nil {
		t.Fatalf("SetProjectStart: %v", err)
	}
	addProjectTask(t, r, "T1", "2026-06-05", "2026-06-05")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 3)
	precheckProjectBatch(t, r, "b-1")
	applyProjectBatch(t, r, "b-1")

	schedule := projectSchedule(t, r, "T1", 2)
	if schedule.Start != "2026-06-11" || schedule.End != "2026-06-11" {
		t.Fatalf("schedule over weekend and holiday = %s..%s, want 2026-06-11..2026-06-11", schedule.Start, schedule.End)
	}
}

func TestAnchorKeepsDatesAndRevision(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T0", "2026-01-05", "2026-01-06")
	addProjectTask(t, r, "T1", "2026-01-07", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, []string{"T0"}, 5)
	precheckProjectBatch(t, r, "b-1")
	applyProjectBatch(t, r, "b-1")

	anchor := projectSchedule(t, r, "T0", 1)
	if anchor.Start != "2026-01-05" || anchor.End != "2026-01-06" {
		t.Fatalf("anchor dates = %s..%s, want unchanged 2026-01-05..2026-01-06", anchor.Start, anchor.End)
	}
	if revision, err := r.CurrentRevision("p1", "T0"); err != nil || revision != 1 {
		t.Fatalf("anchor revision = %d, %v; want 1", revision, err)
	}
	moved := projectSchedule(t, r, "T1", 2)
	if moved.Start != "2026-01-14" || moved.End != "2026-01-16" {
		t.Fatalf("shifted task = %s..%s, want 2026-01-14..2026-01-16", moved.Start, moved.End)
	}
}

func TestDependencyLagStaysInWorkdays(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	addProjectTask(t, r, "T2", "2026-01-14", "2026-01-16", impl.Dependency{TaskID: "T1", LagWorkdays: 2})
	addProjectTask(t, r, "T3", "2026-01-20", "2026-01-23", impl.Dependency{TaskID: "T2", LagWorkdays: 1})
	beforeLag1 := projectWorkdaysBetween(t, "2026-01-09", "2026-01-14", nil)
	beforeLag2 := projectWorkdaysBetween(t, "2026-01-16", "2026-01-20", nil)
	if beforeLag1 != 2 || beforeLag2 != 1 {
		t.Fatalf("fixture lags = %d/%d, want 2/1", beforeLag1, beforeLag2)
	}

	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")
	applyProjectBatch(t, r, "b-1")

	t1 := projectSchedule(t, r, "T1", 2)
	t2 := projectSchedule(t, r, "T2", 2)
	t3 := projectSchedule(t, r, "T3", 2)
	if lag := projectWorkdaysBetween(t, t1.End, t2.Start, nil); lag != beforeLag1 {
		t.Fatalf("T1->T2 lag after shift = %d workdays, want %d", lag, beforeLag1)
	}
	if lag := projectWorkdaysBetween(t, t2.End, t3.Start, nil); lag != beforeLag2 {
		t.Fatalf("T2->T3 lag after shift = %d workdays, want %d", lag, beforeLag2)
	}
	if t2.Start != "2026-01-21" || t3.Start != "2026-01-27" {
		t.Fatalf("successor starts = %s and %s, want 2026-01-21 and 2026-01-27", t2.Start, t3.Start)
	}
}

func TestOldRevisionStaysReadableAfterApply(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")
	applyProjectBatch(t, r, "b-1")

	old := projectSchedule(t, r, "T1", 1)
	if old.Start != "2026-01-05" || old.End != "2026-01-09" {
		t.Fatalf("revision one = %s..%s, want original dates", old.Start, old.End)
	}
	current := projectSchedule(t, r, "T1", 2)
	if current.Start != "2026-01-12" || current.End != "2026-01-16" {
		t.Fatalf("revision two = %s..%s, want shifted dates", current.Start, current.End)
	}
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != 2 {
		t.Fatalf("current revision = %d, %v; want 2", revision, err)
	}
	if _, err := r.TaskSchedule("p1", "T1", 3); !errors.Is(err, impl.ErrRevisionNotFound) {
		t.Fatalf("revision three error = %v, want ErrRevisionNotFound", err)
	}
}

func TestConflictBlocksWholeBatch(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-07")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, -5)

	report := precheckProjectBatch(t, r, "b-1")
	if report.OK {
		t.Fatalf("precheck accepted a shift before the project start")
	}
	if len(report.Conflicts) == 0 || report.Conflicts[0].TaskID != "T1" {
		t.Fatalf("conflicts = %+v, want T1 listed", report.Conflicts)
	}
	if _, err := r.Apply("b-1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("Apply on conflicting precheck error = %v, want ErrBatchState", err)
	}
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != 1 {
		t.Fatalf("revision after rejected batch = %d, %v; want 1", revision, err)
	}
	if _, err := r.TaskSchedule("p1", "T1", 2); !errors.Is(err, impl.ErrRevisionNotFound) {
		t.Fatalf("revision two after rejected batch error = %v, want ErrRevisionNotFound", err)
	}
}

func TestBatchRejectsMoreThanThousandTasks(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	taskIDs := make([]string, 0, impl.MaxBatchTasks+1)
	for i := 0; i <= impl.MaxBatchTasks; i++ {
		taskIDs = append(taskIDs, "T"+string(rune('A'+i%26))+string(rune('A'+(i/26)%26)))
	}
	spec := impl.BatchSpec{ProjectID: "p1", TaskIDs: taskIDs, ShiftWorkdays: 1}
	if err := r.CreateBatch("b-big", spec); !errors.Is(err, impl.ErrBatchTooLarge) {
		t.Fatalf("CreateBatch with %d tasks error = %v, want ErrBatchTooLarge", len(taskIDs), err)
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")

	first := applyProjectBatch(t, r, "b-1")
	second := applyProjectBatch(t, r, "b-1")
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("second apply = %+v, want first result %+v", second, first)
	}
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != 2 {
		t.Fatalf("revision after repeat apply = %d, %v; want 2", revision, err)
	}
	if _, err := r.TaskSchedule("p1", "T1", 3); !errors.Is(err, impl.ErrRevisionNotFound) {
		t.Fatalf("revision three after repeat apply error = %v, want ErrRevisionNotFound", err)
	}
}

func TestConcurrentApplyProducesOneRevision(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")

	const workers = 8
	var wg sync.WaitGroup
	results := make(chan impl.ApplyResult, workers)
	errs := make(chan error, workers)
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			result, err := r.Apply("b-1")
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Apply: %v", err)
		}
	}
	for result := range results {
		if result.ToRevision != 2 {
			t.Fatalf("concurrent result revision = %d, want 2", result.ToRevision)
		}
	}
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != 2 {
		t.Fatalf("current revision = %d, %v; want 2 after concurrent apply", revision, err)
	}
	if _, err := r.TaskSchedule("p1", "T1", 3); !errors.Is(err, impl.ErrRevisionNotFound) {
		t.Fatalf("revision three after concurrent apply error = %v, want ErrRevisionNotFound", err)
	}
}

func TestAbortedBatchNeverApplies(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	if err := r.AbortBatch("b-1"); err != nil {
		t.Fatalf("AbortBatch: %v", err)
	}
	if state, err := r.BatchState("b-1"); err != nil || state != impl.BatchAborted {
		t.Fatalf("state after abort = %v, %v; want BatchAborted", state, err)
	}
	if _, err := r.Apply("b-1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("Apply on aborted batch error = %v, want ErrBatchState", err)
	}
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != 1 {
		t.Fatalf("revision after aborted batch = %d, %v; want 1", revision, err)
	}
}

func TestBatchStateTransitionsAreGuarded(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")
	precheckProjectBatch(t, r, "b-1")
	applyProjectBatch(t, r, "b-1")

	if state, err := r.BatchState("b-1"); err != nil || state != impl.BatchApplied {
		t.Fatalf("state after apply = %v, %v; want BatchApplied", state, err)
	}
	if _, err := r.Precheck("b-1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("Precheck after apply error = %v, want ErrBatchState", err)
	}
	if err := r.AbortBatch("b-1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("AbortBatch after apply error = %v, want ErrBatchState", err)
	}
}

func TestTaskChangedAfterFreezeFailsPrecheck(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)

	addProjectTask(t, r, "T1", "2026-01-06", "2026-01-09")
	revisionBefore, err := r.CurrentRevision("p1", "T1")
	if err != nil {
		t.Fatalf("CurrentRevision after external edit: %v", err)
	}
	report := precheckProjectBatch(t, r, "b-1")
	if report.OK {
		t.Fatalf("precheck accepted a task changed after the batch was frozen")
	}
	if len(report.Conflicts) == 0 || report.Conflicts[0].TaskID != "T1" {
		t.Fatalf("conflicts = %+v, want T1 listed", report.Conflicts)
	}
	if _, err := r.Apply("b-1"); !errors.Is(err, impl.ErrBatchState) {
		t.Fatalf("Apply after frozen-task conflict error = %v, want ErrBatchState", err)
	}
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != revisionBefore {
		t.Fatalf("revision after rejected batch = %d, %v; want %d", revision, err, revisionBefore)
	}
}

func TestSnapshotRestoreRecoversRevisions(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")
	applyProjectBatch(t, r, "b-1")

	snapshot, err := r.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}
	createProjectBatch(t, r, "b-2", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-2")
	applyProjectBatch(t, r, "b-2")
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != 3 {
		t.Fatalf("revision before restore = %d, %v; want 3", revision, err)
	}

	if err := r.RestoreSnapshot(snapshot); err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	if revision, err := r.CurrentRevision("p1", "T1"); err != nil || revision != 2 {
		t.Fatalf("revision after restore = %d, %v; want 2", revision, err)
	}
	restored := projectSchedule(t, r, "T1", 2)
	if restored.Start != "2026-01-12" || restored.End != "2026-01-16" {
		t.Fatalf("restored revision = %s..%s, want 2026-01-12..2026-01-16", restored.Start, restored.End)
	}
	if _, err := r.TaskSchedule("p1", "T1", 3); !errors.Is(err, impl.ErrRevisionNotFound) {
		t.Fatalf("revision three after restore error = %v, want ErrRevisionNotFound", err)
	}
}

func TestUnrelatedTaskIsNotMoved(t *testing.T) {
	r := newProjectRescheduler(t, nil)
	addProjectTask(t, r, "T1", "2026-01-05", "2026-01-09")
	addProjectTask(t, r, "T9", "2026-02-02", "2026-02-06")
	createProjectBatch(t, r, "b-1", []string{"T1"}, nil, 5)
	precheckProjectBatch(t, r, "b-1")
	applyProjectBatch(t, r, "b-1")

	unrelated := projectSchedule(t, r, "T9", 1)
	if unrelated.Start != "2026-02-02" || unrelated.End != "2026-02-06" {
		t.Fatalf("unrelated task = %s..%s, want unchanged 2026-02-02..2026-02-06", unrelated.Start, unrelated.End)
	}
	if revision, err := r.CurrentRevision("p1", "T9"); err != nil || revision != 1 {
		t.Fatalf("unrelated revision = %d, %v; want 1", revision, err)
	}
}
