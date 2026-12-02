package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-project-06"
)

func newEffortLedger(t *testing.T, maxRevisions int) *impl.ProjectEffortBaseline {
	t.Helper()
	return impl.NewProjectEffortBaseline(impl.EffortConfig{MaxRevisions: maxRevisions})
}

func mustEffortTask(t *testing.T, p *impl.ProjectEffortBaseline, taskID, title string) impl.EffortTask {
	t.Helper()
	task, err := p.CreateTask(taskID, title)
	if err != nil {
		t.Fatalf("CreateTask(%q) error: %v", taskID, err)
	}
	return task
}

func mustApprovedBaseline(t *testing.T, p *impl.ProjectEffortBaseline, taskID string, hours int) impl.BaselineRevision {
	t.Helper()
	rev, err := p.SubmitBaseline(taskID, hours)
	if err != nil {
		t.Fatalf("SubmitBaseline(%q, %d) error: %v", taskID, hours, err)
	}
	approved, err := p.ApproveBaseline(taskID, rev.ID)
	if err != nil {
		t.Fatalf("ApproveBaseline(%q, %q) error: %v", taskID, rev.ID, err)
	}
	return approved
}

func mustConsume(t *testing.T, p *impl.ProjectEffortBaseline, taskID, key, member string, hours int) impl.ConsumptionEntry {
	t.Helper()
	entry, err := p.RecordConsumption(taskID, key, member, hours)
	if err != nil {
		t.Fatalf("RecordConsumption(%q, %q, %d) error: %v", taskID, key, hours, err)
	}
	return entry
}

func TestCreateTaskStartsOpen(t *testing.T) {
	p := newEffortLedger(t, 50)
	task := mustEffortTask(t, p, "task-1", "Billing migration")
	if task.State != impl.TaskOpen {
		t.Fatalf("task state = %q, want %q", task.State, impl.TaskOpen)
	}
	if task.Title != "Billing migration" {
		t.Fatalf("task title = %q, want Billing migration", task.Title)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 0 {
		t.Fatalf("Remaining = %d, %v; want 0, nil", got, err)
	}
	if _, err := p.CreateTask("task-1", "duplicate"); !errors.Is(err, impl.ErrTaskExists) {
		t.Fatalf("duplicate CreateTask error = %v, want %v", err, impl.ErrTaskExists)
	}
	if _, err := p.CreateTask("", "no id"); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty task id error = %v, want %v", err, impl.ErrInvalidInput)
	}
}

func TestSubmitBaselineCreatesDraftRevision(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")

	first, err := p.SubmitBaseline("task-1", 10)
	if err != nil {
		t.Fatalf("SubmitBaseline error: %v", err)
	}
	if first.Number != 1 || first.State != impl.BaselineDraft || first.Hours != 10 {
		t.Fatalf("first revision = %+v, want number 1 draft 10 hours", first)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 0 {
		t.Fatalf("Remaining before approval = %d, %v; want 0, nil", got, err)
	}
	second, err := p.SubmitBaseline("task-1", 12)
	if err != nil {
		t.Fatalf("second SubmitBaseline error: %v", err)
	}
	if second.Number != 2 || second.State != impl.BaselineDraft {
		t.Fatalf("second revision = %+v, want number 2 draft", second)
	}
	if got := len(p.BaselineHistory("task-1")); got != 2 {
		t.Fatalf("baseline history length = %d, want 2", got)
	}
}

func TestApproveBaselineMakesItCurrent(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	draft, err := p.SubmitBaseline("task-1", 10)
	if err != nil {
		t.Fatalf("SubmitBaseline error: %v", err)
	}
	approved, err := p.ApproveBaseline("task-1", draft.ID)
	if err != nil {
		t.Fatalf("ApproveBaseline error: %v", err)
	}
	if approved.State != impl.BaselineApproved {
		t.Fatalf("approved revision state = %q, want %q", approved.State, impl.BaselineApproved)
	}
	task, ok := p.TaskOf("task-1")
	if !ok || task.State != impl.TaskConsuming || task.CurrentRevision != 1 {
		t.Fatalf("task after approval = %+v ok=%v, want consuming revision 1", task, ok)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 10 {
		t.Fatalf("Remaining = %d, %v; want 10, nil", got, err)
	}
	if _, err := p.ApproveBaseline("task-1", draft.ID); !errors.Is(err, impl.ErrBaselineState) {
		t.Fatalf("second approval error = %v, want %v", err, impl.ErrBaselineState)
	}
}

func TestApprovedBaselineSupersedesPreviousRevision(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	first := mustApprovedBaseline(t, p, "task-1", 10)
	second := mustApprovedBaseline(t, p, "task-1", 12)

	history := p.BaselineHistory("task-1")
	if len(history) != 2 {
		t.Fatalf("baseline history length = %d, want 2", len(history))
	}
	if history[0].ID != first.ID || history[0].State != impl.BaselineSuperseded || history[0].SupersededBy != 2 {
		t.Fatalf("first revision after supersede = %+v", history[0])
	}
	if history[1].ID != second.ID || history[1].State != impl.BaselineApproved {
		t.Fatalf("second revision = %+v, want approved", history[1])
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 12 {
		t.Fatalf("Remaining = %d, %v; want 12, nil", got, err)
	}
}

func TestRebaseAppendsRevisionAndKeepsConsumption(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	old := mustApprovedBaseline(t, p, "task-1", 10)
	mustConsume(t, p, "task-1", "work-1", "member-1", 4)

	rebased, err := p.Rebase("task-1", 12)
	if err != nil {
		t.Fatalf("Rebase error: %v", err)
	}
	if rebased.Number != 2 || rebased.State != impl.BaselineApproved {
		t.Fatalf("rebased revision = %+v, want number 2 approved", rebased)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 8 {
		t.Fatalf("Remaining after rebase = %d, %v; want 8, nil", got, err)
	}
	history := p.BaselineHistory("task-1")
	if len(history) != 2 {
		t.Fatalf("baseline history length = %d, want 2", len(history))
	}
	if history[0].ID != old.ID || history[0].State != impl.BaselineSuperseded {
		t.Fatalf("old revision after rebase = %+v, want superseded", history[0])
	}
	if got := len(p.Consumptions("task-1")); got != 1 {
		t.Fatalf("consumption count after rebase = %d, want 1", got)
	}
}

func TestRebaseBelowConsumedEffortRejected(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)
	mustConsume(t, p, "task-1", "work-1", "member-1", 4)

	if _, err := p.Rebase("task-1", 3); !errors.Is(err, impl.ErrRebaseBelowConsumed) {
		t.Fatalf("Rebase below consumed error = %v, want %v", err, impl.ErrRebaseBelowConsumed)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 6 {
		t.Fatalf("Remaining after rejected rebase = %d, %v; want 6, nil", got, err)
	}
	if got := len(p.BaselineHistory("task-1")); got != 1 {
		t.Fatalf("baseline history length after rejected rebase = %d, want 1", got)
	}
}

func TestConsumptionEntryKeyIsIdempotent(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)

	first := mustConsume(t, p, "task-1", "work-1", "member-1", 3)
	second := mustConsume(t, p, "task-1", "work-1", "member-1", 3)
	if second.ID != first.ID {
		t.Fatalf("duplicate entry returned id %q, want %q", second.ID, first.ID)
	}
	if got := len(p.Consumptions("task-1")); got != 1 {
		t.Fatalf("entry count after duplicate = %d, want 1", got)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 7 {
		t.Fatalf("Remaining after duplicate = %d, %v; want 7, nil", got, err)
	}
	mustConsume(t, p, "task-1", "work-2", "member-2", 2)
	if got, err := p.Remaining("task-1"); err != nil || got != 5 {
		t.Fatalf("Remaining after second entry = %d, %v; want 5, nil", got, err)
	}
}

func TestReversalIsIndependentNegativeEntry(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)
	original := mustConsume(t, p, "task-1", "work-1", "member-1", 4)

	reversal, err := p.ReverseConsumption("task-1", "work-1", 3)
	if err != nil {
		t.Fatalf("ReverseConsumption error: %v", err)
	}
	if reversal.Hours != -3 {
		t.Fatalf("reversal hours = %d, want -3", reversal.Hours)
	}
	if reversal.ReversalOf != original.ID {
		t.Fatalf("reversal target = %q, want %q", reversal.ReversalOf, original.ID)
	}
	entries := p.Consumptions("task-1")
	if len(entries) != 2 {
		t.Fatalf("consumption entry count = %d, want 2", len(entries))
	}
	if entries[0].ID != original.ID || entries[0].Hours != 4 {
		t.Fatalf("original entry changed to %+v", entries[0])
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 9 {
		t.Fatalf("Remaining after reversal = %d, %v; want 9, nil", got, err)
	}
	if _, err := p.ReverseConsumption("task-1", "work-1", 2); !errors.Is(err, impl.ErrReversalExceedsEntry) {
		t.Fatalf("over reversal error = %v, want %v", err, impl.ErrReversalExceedsEntry)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 9 {
		t.Fatalf("Remaining after rejected reversal = %d, %v; want 9, nil", got, err)
	}
}

func TestRemainingRecomputedAgainstLatestBaseline(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)
	mustConsume(t, p, "task-1", "work-1", "member-1", 4)

	if got, err := p.Remaining("task-1"); err != nil || got != 6 {
		t.Fatalf("Remaining before new baseline = %d, %v; want 6, nil", got, err)
	}
	mustApprovedBaseline(t, p, "task-1", 12)
	if got, err := p.Remaining("task-1"); err != nil || got != 8 {
		t.Fatalf("Remaining after new baseline = %d, %v; want 8, nil", got, err)
	}
	mustConsume(t, p, "task-1", "work-2", "member-2", 3)
	if got, err := p.Remaining("task-1"); err != nil || got != 5 {
		t.Fatalf("Remaining after extra consumption = %d, %v; want 5, nil", got, err)
	}
}

func TestCloseCompleteRequiresZeroRemaining(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)
	mustConsume(t, p, "task-1", "work-1", "member-1", 10)

	closed, err := p.CloseTask("task-1", impl.CloseModeComplete, "")
	if err != nil {
		t.Fatalf("CloseTask complete error: %v", err)
	}
	if closed.State != impl.TaskClosed || closed.CloseMode != impl.CloseModeComplete {
		t.Fatalf("closed task = %+v, want closed/complete", closed)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 0 {
		t.Fatalf("Remaining after complete close = %d, %v; want 0, nil", got, err)
	}
	if _, err := p.CloseTask("task-1", impl.CloseModeComplete, ""); !errors.Is(err, impl.ErrTaskClosed) {
		t.Fatalf("second close error = %v, want %v", err, impl.ErrTaskClosed)
	}
}

func TestCloseWithRemainderNeedsCancelReason(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)
	mustConsume(t, p, "task-1", "work-1", "member-1", 2)

	if _, err := p.CloseTask("task-1", impl.CloseModeComplete, ""); !errors.Is(err, impl.ErrRemainingNotZero) {
		t.Fatalf("complete close with remainder error = %v, want %v", err, impl.ErrRemainingNotZero)
	}
	task, ok := p.TaskOf("task-1")
	if !ok || task.State == impl.TaskClosed {
		t.Fatalf("task closed despite remainder: %+v ok=%v", task, ok)
	}
	if _, err := p.CloseTask("task-1", impl.CloseModeCancel, ""); !errors.Is(err, impl.ErrCloseReasonRequired) {
		t.Fatalf("cancel close without reason error = %v, want %v", err, impl.ErrCloseReasonRequired)
	}
	closed, err := p.CloseTask("task-1", impl.CloseModeCancel, "scope moved to next quarter")
	if err != nil {
		t.Fatalf("cancel close error: %v", err)
	}
	if closed.State != impl.TaskClosed || closed.CloseMode != impl.CloseModeCancel || closed.CloseReason != "scope moved to next quarter" {
		t.Fatalf("canceled task = %+v", closed)
	}
}

func TestClosedTaskRejectsLedgerChanges(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)
	if _, err := p.CloseTask("task-1", impl.CloseModeCancel, "descoped"); err != nil {
		t.Fatalf("CloseTask error: %v", err)
	}
	if _, err := p.RecordConsumption("task-1", "work-2", "member-1", 1); !errors.Is(err, impl.ErrTaskClosed) {
		t.Fatalf("consumption on closed task error = %v, want %v", err, impl.ErrTaskClosed)
	}
	if _, err := p.SubmitBaseline("task-1", 20); !errors.Is(err, impl.ErrTaskClosed) {
		t.Fatalf("baseline on closed task error = %v, want %v", err, impl.ErrTaskClosed)
	}
	if _, err := p.Rebase("task-1", 20); !errors.Is(err, impl.ErrTaskClosed) {
		t.Fatalf("rebase on closed task error = %v, want %v", err, impl.ErrTaskClosed)
	}
}

func TestBaselineRevisionLimitIsHard(t *testing.T) {
	p := newEffortLedger(t, 3)
	mustEffortTask(t, p, "task-1", "Data migration")
	for i := 0; i < 3; i++ {
		mustApprovedBaseline(t, p, "task-1", 10+i)
	}
	if _, err := p.SubmitBaseline("task-1", 99); !errors.Is(err, impl.ErrRevisionLimit) {
		t.Fatalf("fourth baseline error = %v, want %v", err, impl.ErrRevisionLimit)
	}
	if got := len(p.BaselineHistory("task-1")); got != 3 {
		t.Fatalf("baseline history length = %d, want 3", got)
	}
}

func TestSnapshotRestoreKeepsRevisionChainAndEntries(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)
	mustConsume(t, p, "task-1", "work-1", "member-1", 4)
	if _, err := p.ReverseConsumption("task-1", "work-1", 1); err != nil {
		t.Fatalf("ReverseConsumption error: %v", err)
	}

	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newEffortLedger(t, 50)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	task, ok := restored.TaskOf("task-1")
	if !ok || task.State != impl.TaskConsuming || task.CurrentRevision != 1 {
		t.Fatalf("restored task = %+v ok=%v", task, ok)
	}
	if got, err := restored.Remaining("task-1"); err != nil || got != 7 {
		t.Fatalf("restored Remaining = %d, %v; want 7, nil", got, err)
	}
	history := restored.BaselineHistory("task-1")
	if len(history) != 1 || history[0].State != impl.BaselineApproved {
		t.Fatalf("restored history = %+v, want one approved revision", history)
	}
	entries := restored.Consumptions("task-1")
	if len(entries) != 2 || entries[0].Hours != 4 || entries[1].Hours != -1 {
		t.Fatalf("restored entries = %+v, want 4 and -1", entries)
	}
	if err := restored.Restore([]byte("broken-effort-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if _, ok := restored.TaskOf("task-1"); !ok {
		t.Fatalf("task disappeared after rejected restore")
	}
}

func TestConcurrentSameEntryKeyCountsOnce(t *testing.T) {
	p := newEffortLedger(t, 50)
	mustEffortTask(t, p, "task-1", "Data migration")
	mustApprovedBaseline(t, p, "task-1", 10)

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	failures := 0
	ids := map[string]bool{}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			entry, err := p.RecordConsumption("task-1", "work-1", fmt.Sprintf("member-%d", n), 2)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
				return
			}
			successes++
			ids[entry.ID] = true
		}(i)
	}
	wg.Wait()

	if successes != workers || failures != 0 {
		t.Fatalf("concurrent record outcomes: success=%d failure=%d, want %d/0", successes, failures, workers)
	}
	if len(ids) != 1 {
		t.Fatalf("distinct entry ids = %d, want 1", len(ids))
	}
	if got := len(p.Consumptions("task-1")); got != 1 {
		t.Fatalf("entry count = %d, want 1", got)
	}
	if got, err := p.Remaining("task-1"); err != nil || got != 8 {
		t.Fatalf("Remaining = %d, %v; want 8, nil", got, err)
	}
}
