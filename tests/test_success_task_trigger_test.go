package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-08"
)

var successJan = time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)

func successEvaluateMet(t *testing.T, s *impl.SuccessTaskTrigger, accountID, ruleID string, at time.Time) *impl.Evaluation {
	t.Helper()
	evaluation, err := s.EvaluateTrigger(accountID, ruleID, true, at)
	if err != nil {
		t.Fatalf("evaluate trigger: %v", err)
	}
	if evaluation == nil || evaluation.Task == nil {
		t.Fatalf("evaluation returned no task: %#v", evaluation)
	}
	return evaluation
}

func TestEvaluateTriggerCreatesTask(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	if !evaluation.Created {
		t.Fatalf("first evaluation did not create a task")
	}
	task := evaluation.Task
	if task.State != impl.TaskPending {
		t.Fatalf("task state = %q, want %q", task.State, impl.TaskPending)
	}
	if task.Period != "2026-01" {
		t.Fatalf("task period = %q, want 2026-01", task.Period)
	}
	if evaluation.Trigger.State != impl.TriggerConsumed {
		t.Fatalf("trigger state = %q, want %q", evaluation.Trigger.State, impl.TriggerConsumed)
	}
	if got := len(s.Tasks()); got != 1 {
		t.Fatalf("task count = %d, want 1", got)
	}
}

func TestSamePeriodEvaluateReturnsExistingTask(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	first := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	second, err := s.EvaluateTrigger("ACC-1", "RULE-1", true, successJan.Add(48*time.Hour))
	if err != nil {
		t.Fatalf("second evaluation: %v", err)
	}
	if second.Created {
		t.Fatalf("same-period evaluation created another task")
	}
	if second.Task == nil || second.Task.ID != first.Task.ID {
		t.Fatalf("second evaluation task = %#v, want existing task %s", second.Task, first.Task.ID)
	}
	if got := len(s.Tasks()); got != 1 {
		t.Fatalf("task count after same-period evaluation = %d, want 1", got)
	}
}

func TestCreateTaskUniqueKey(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	first, err := s.CreateTask("ACC-1", "RULE-1", "2026-01", successJan)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	second, err := s.CreateTask("ACC-1", "RULE-1", "2026-01", successJan.Add(time.Hour))
	if err != nil {
		t.Fatalf("second create: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("task ids differ for same key: %q vs %q", first.ID, second.ID)
	}
	if got := len(s.Tasks()); got != 1 {
		t.Fatalf("task count for duplicate key = %d, want 1", got)
	}
}

func TestSnoozeDelaysWithoutConsumingTrigger(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	until := successJan.Add(10 * 24 * time.Hour)
	if err := s.Snooze(evaluation.Task.ID, until, successJan.Add(time.Hour)); err != nil {
		t.Fatalf("snooze task: %v", err)
	}
	state, err := s.TaskState(evaluation.Task.ID)
	if err != nil {
		t.Fatalf("task state: %v", err)
	}
	if state != impl.TaskPending {
		t.Fatalf("task state after snooze = %q, want %q", state, impl.TaskPending)
	}
	stored, err := s.TaskByKey("ACC-1", "RULE-1", "2026-01")
	if err != nil {
		t.Fatalf("task by key: %v", err)
	}
	if !stored.SnoozedUntil.Equal(until) {
		t.Fatalf("snoozed until = %v, want %v", stored.SnoozedUntil, until)
	}
	record, err := s.TriggerRecord("ACC-1", "RULE-1")
	if err != nil {
		t.Fatalf("trigger record: %v", err)
	}
	if record.State != impl.TriggerConsumed {
		t.Fatalf("trigger state after snooze = %q, want %q", record.State, impl.TriggerConsumed)
	}
	again := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan.Add(2*24*time.Hour))
	if again.Created || again.Task.ID != evaluation.Task.ID {
		t.Fatalf("evaluation after snooze created a new task: %#v", again)
	}
}

func TestSnoozeBeyondThirtyDaysRejected(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	until := successJan.Add(31 * 24 * time.Hour)
	if err := s.Snooze(evaluation.Task.ID, until, successJan.Add(time.Hour)); !errors.Is(err, impl.ErrSnoozeTooLong) {
		t.Fatalf("snooze beyond thirty days error = %v, want ErrSnoozeTooLong", err)
	}
	stored, err := s.TaskByKey("ACC-1", "RULE-1", "2026-01")
	if err != nil {
		t.Fatalf("task by key: %v", err)
	}
	if !stored.SnoozedUntil.IsZero() {
		t.Fatalf("rejected snooze changed the task: %#v", stored)
	}
}

func TestConditionGoneCancelsPendingTask(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	result, err := s.EvaluateTrigger("ACC-1", "RULE-1", false, successJan.Add(5*24*time.Hour))
	if err != nil {
		t.Fatalf("evaluate disappeared condition: %v", err)
	}
	if result.Cancelled == nil || result.Cancelled.ID != evaluation.Task.ID {
		t.Fatalf("cancelled task = %#v, want %s", result.Cancelled, evaluation.Task.ID)
	}
	state, err := s.TaskState(evaluation.Task.ID)
	if err != nil {
		t.Fatalf("task state: %v", err)
	}
	if state != impl.TaskCancelled {
		t.Fatalf("pending task state after condition gone = %q, want %q", state, impl.TaskCancelled)
	}
	record, err := s.TriggerRecord("ACC-1", "RULE-1")
	if err != nil {
		t.Fatalf("trigger record: %v", err)
	}
	if record.State != impl.TriggerPendingRearm || record.LastConditionMet {
		t.Fatalf("trigger record after condition gone = %#v, want pending rearm", record)
	}
}

func TestConditionGoneKeepsInProgressTask(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	if err := s.Start(evaluation.Task.ID); err != nil {
		t.Fatalf("start task: %v", err)
	}
	result, err := s.EvaluateTrigger("ACC-1", "RULE-1", false, successJan.Add(5*24*time.Hour))
	if err != nil {
		t.Fatalf("evaluate disappeared condition: %v", err)
	}
	if result.Cancelled != nil {
		t.Fatalf("in-progress task was cancelled: %#v", result.Cancelled)
	}
	state, err := s.TaskState(evaluation.Task.ID)
	if err != nil {
		t.Fatalf("task state: %v", err)
	}
	if state != impl.TaskInProgress {
		t.Fatalf("in-progress task state after condition gone = %q, want %q", state, impl.TaskInProgress)
	}
}

func TestCancelInProgressTaskRejected(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	if err := s.Start(evaluation.Task.ID); err != nil {
		t.Fatalf("start task: %v", err)
	}
	if err := s.Cancel(evaluation.Task.ID, "no longer needed", successJan.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("cancel in-progress task error = %v, want ErrInvalidTransition", err)
	}
	state, err := s.TaskState(evaluation.Task.ID)
	if err != nil {
		t.Fatalf("task state: %v", err)
	}
	if state != impl.TaskInProgress {
		t.Fatalf("task state after rejected cancel = %q, want %q", state, impl.TaskInProgress)
	}
}

func TestStartThenComplete(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	if err := s.Start(evaluation.Task.ID); err != nil {
		t.Fatalf("start task: %v", err)
	}
	if err := s.Complete(evaluation.Task.ID, successJan.Add(48*time.Hour)); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	state, err := s.TaskState(evaluation.Task.ID)
	if err != nil {
		t.Fatalf("task state: %v", err)
	}
	if state != impl.TaskCompleted {
		t.Fatalf("task state after complete = %q, want %q", state, impl.TaskCompleted)
	}
}

func TestCloseInProgressTask(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	if err := s.Start(evaluation.Task.ID); err != nil {
		t.Fatalf("start task: %v", err)
	}
	if err := s.Close(evaluation.Task.ID, "customer declined", successJan.Add(48*time.Hour)); err != nil {
		t.Fatalf("close task: %v", err)
	}
	state, err := s.TaskState(evaluation.Task.ID)
	if err != nil {
		t.Fatalf("task state: %v", err)
	}
	if state != impl.TaskClosed {
		t.Fatalf("task state after close = %q, want %q", state, impl.TaskClosed)
	}
	stored, err := s.TaskByKey("ACC-1", "RULE-1", "2026-01")
	if err != nil {
		t.Fatalf("task by key: %v", err)
	}
	if stored.Reason != "customer declined" {
		t.Fatalf("close reason = %q, want customer declined", stored.Reason)
	}
}

func TestRearmRequiresUnsatisfiedObservation(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	if err := s.Rearm("ACC-1", "RULE-1", successJan.Add(time.Hour)); !errors.Is(err, impl.ErrConditionStillMet) {
		t.Fatalf("rearm without observation error = %v, want ErrConditionStillMet", err)
	}
	record, err := s.TriggerRecord("ACC-1", "RULE-1")
	if err != nil {
		t.Fatalf("trigger record: %v", err)
	}
	if record.State != impl.TriggerConsumed {
		t.Fatalf("trigger state after rejected rearm = %q, want %q", record.State, impl.TriggerConsumed)
	}
}

func TestRearmAllowsNextPeriodTrigger(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	january := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	if _, err := s.EvaluateTrigger("ACC-1", "RULE-1", false, successJan.Add(5*24*time.Hour)); err != nil {
		t.Fatalf("evaluate disappeared condition: %v", err)
	}
	if err := s.Rearm("ACC-1", "RULE-1", successJan.Add(6*24*time.Hour)); err != nil {
		t.Fatalf("rearm trigger: %v", err)
	}
	februaryAt := time.Date(2026, 2, 10, 9, 0, 0, 0, time.UTC)
	february := successEvaluateMet(t, s, "ACC-1", "RULE-1", februaryAt)
	if !february.Created {
		t.Fatalf("next period evaluation did not create a task")
	}
	if february.Task.Period != "2026-02" {
		t.Fatalf("next period task period = %q, want 2026-02", february.Task.Period)
	}
	if february.Task.ID == january.Task.ID {
		t.Fatalf("next period reused the previous task")
	}
	if got := len(s.Tasks()); got != 2 {
		t.Fatalf("task count after next period trigger = %d, want 2", got)
	}
}

func TestTriggerRecordLifecycle(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	january := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	record, err := s.TriggerRecord("ACC-1", "RULE-1")
	if err != nil {
		t.Fatalf("trigger record after create: %v", err)
	}
	if record.State != impl.TriggerConsumed || record.TaskID != january.Task.ID {
		t.Fatalf("trigger record after create = %#v, want consumed with task %s", record, january.Task.ID)
	}
	if _, err := s.EvaluateTrigger("ACC-1", "RULE-1", false, successJan.Add(5*24*time.Hour)); err != nil {
		t.Fatalf("evaluate disappeared condition: %v", err)
	}
	record, err = s.TriggerRecord("ACC-1", "RULE-1")
	if err != nil {
		t.Fatalf("trigger record after false: %v", err)
	}
	if record.State != impl.TriggerPendingRearm {
		t.Fatalf("trigger state after false = %q, want %q", record.State, impl.TriggerPendingRearm)
	}
	if err := s.Rearm("ACC-1", "RULE-1", successJan.Add(6*24*time.Hour)); err != nil {
		t.Fatalf("rearm trigger: %v", err)
	}
	record, err = s.TriggerRecord("ACC-1", "RULE-1")
	if err != nil {
		t.Fatalf("trigger record after rearm: %v", err)
	}
	if record.State != impl.TriggerFired {
		t.Fatalf("trigger state after rearm = %q, want %q", record.State, impl.TriggerFired)
	}
}

func TestSnapshotTriggersRoundTrip(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	evaluation := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan)
	snap, err := s.SnapshotTriggers()
	if err != nil {
		t.Fatalf("snapshot triggers: %v", err)
	}
	if _, err := s.EvaluateTrigger("ACC-1", "RULE-1", false, successJan.Add(5*24*time.Hour)); err != nil {
		t.Fatalf("evaluate disappeared condition: %v", err)
	}
	if err := s.RestoreTriggers(snap); err != nil {
		t.Fatalf("restore triggers: %v", err)
	}
	state, err := s.TaskState(evaluation.Task.ID)
	if err != nil {
		t.Fatalf("task state after restore: %v", err)
	}
	if state != impl.TaskPending {
		t.Fatalf("task state after restore = %q, want %q", state, impl.TaskPending)
	}
	record, err := s.TriggerRecord("ACC-1", "RULE-1")
	if err != nil {
		t.Fatalf("trigger record after restore: %v", err)
	}
	if record.State != impl.TriggerConsumed {
		t.Fatalf("trigger state after restore = %q, want %q", record.State, impl.TriggerConsumed)
	}
	again := successEvaluateMet(t, s, "ACC-1", "RULE-1", successJan.Add(24*time.Hour))
	if again.Created || again.Task.ID != evaluation.Task.ID {
		t.Fatalf("evaluation after restore created a new task: %#v", again)
	}
}

func TestConcurrentEvaluateSingleTask(t *testing.T) {
	s := impl.NewSuccessTaskTrigger()
	const workers = 32
	type result struct {
		id      string
		created bool
		err     error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			evaluation, err := s.EvaluateTrigger("ACC-R", "RULE-R", true, successJan.Add(time.Duration(i)*time.Minute))
			if err != nil {
				results <- result{err: err}
				return
			}
			if evaluation == nil || evaluation.Task == nil {
				results <- result{err: fmt.Errorf("no task in evaluation")}
				return
			}
			results <- result{id: evaluation.Task.ID, created: evaluation.Created}
		}(i)
	}
	wg.Wait()
	close(results)

	var first string
	createdCount := 0
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent evaluation: %v", res.err)
		}
		if res.created {
			createdCount++
		}
		if first == "" {
			first = res.id
			continue
		}
		if res.id != first {
			t.Fatalf("concurrent evaluations returned different tasks: %q vs %q", first, res.id)
		}
	}
	if createdCount != 1 {
		t.Fatalf("created tasks = %d, want 1", createdCount)
	}
	if got := len(s.Tasks()); got != 1 {
		t.Fatalf("task count after concurrent evaluations = %d, want 1", got)
	}
}
