package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-01"
)

var projectNow = time.Date(2026, 6, 5, 9, 0, 0, 0, time.UTC) // Friday

func newWatermarkModule() *impl.ProjectCrossDependencyWatermark {
	w := impl.NewProjectCrossDependencyWatermark(impl.WatermarkConfig{
		MaxProjects:    8,
		MaxTasks:       24,
		MaxEdges:       40,
		MaxLagWorkdays: 20,
	})
	w.SetNow(projectNow)
	return w
}

func addProject(t *testing.T, w *impl.ProjectCrossDependencyWatermark, projectID string) impl.ProjectState {
	t.Helper()
	project, err := w.RegisterProject(projectID)
	if err != nil {
		t.Fatalf("RegisterProject(%q) failed: %v", projectID, err)
	}
	return project
}

func addTask(t *testing.T, w *impl.ProjectCrossDependencyWatermark, projectID, taskID string) impl.TaskState {
	t.Helper()
	task, err := w.RegisterTask(projectID, taskID)
	if err != nil {
		t.Fatalf("RegisterTask(%q, %q) failed: %v", projectID, taskID, err)
	}
	return task
}

func addEdge(t *testing.T, w *impl.ProjectCrossDependencyWatermark, edgeID, fromTaskID, toTaskID string, lag int) impl.DependencyEdge {
	t.Helper()
	edge, err := w.CreateEdge(edgeID, fromTaskID, toTaskID, lag)
	if err != nil {
		t.Fatalf("CreateEdge(%q, %q, %q, %d) failed: %v", edgeID, fromTaskID, toTaskID, lag, err)
	}
	return edge
}

func markComplete(t *testing.T, w *impl.ProjectCrossDependencyWatermark, taskID string) impl.TaskState {
	t.Helper()
	task, err := w.CompleteTask(taskID)
	if err != nil {
		t.Fatalf("CompleteTask(%q) failed: %v", taskID, err)
	}
	return task
}

func requireWatermark(t *testing.T, w *impl.ProjectCrossDependencyWatermark, taskID string) impl.Watermark {
	t.Helper()
	mark, ok := w.Watermark(taskID)
	if !ok {
		t.Fatalf("Watermark(%q) not found", taskID)
	}
	return mark
}

func requireTask(t *testing.T, w *impl.ProjectCrossDependencyWatermark, taskID string) impl.TaskState {
	t.Helper()
	task, ok := w.TaskStateOf(taskID)
	if !ok {
		t.Fatalf("TaskStateOf(%q) not found", taskID)
	}
	return task
}

func setupPair(t *testing.T, w *impl.ProjectCrossDependencyWatermark) {
	t.Helper()
	addProject(t, w, "p-up")
	addProject(t, w, "p-down")
	addTask(t, w, "p-up", "task-a")
	addTask(t, w, "p-down", "task-b")
}

func TestRegisterProjectAndTaskValidation(t *testing.T) {
	w := newWatermarkModule()
	if _, err := w.RegisterProject("  "); !errors.Is(err, impl.ErrInvalidProject) {
		t.Fatalf("blank project error = %v, want ErrInvalidProject", err)
	}
	project := addProject(t, w, "p-1")
	if project.State != impl.ProjectActive {
		t.Fatalf("new project = %+v, want active", project)
	}
	if _, err := w.RegisterProject("p-1"); !errors.Is(err, impl.ErrProjectExists) {
		t.Fatalf("duplicate project error = %v, want ErrProjectExists", err)
	}
	if got, ok := w.ProjectStateOf("p-1"); !ok || got.State != impl.ProjectActive {
		t.Fatalf("ProjectStateOf(p-1) = %+v, %v; want active", got, ok)
	}
	addProject(t, w, "p-2")

	if _, err := w.RegisterTask("p-1", " "); !errors.Is(err, impl.ErrInvalidTask) {
		t.Fatalf("blank task error = %v, want ErrInvalidTask", err)
	}
	if _, err := w.RegisterTask("p-missing", "task-x"); !errors.Is(err, impl.ErrProjectNotFound) {
		t.Fatalf("unknown project error = %v, want ErrProjectNotFound", err)
	}
	task := addTask(t, w, "p-1", "task-1")
	if task.State != impl.TaskNotStarted || task.ProjectID != "p-1" {
		t.Fatalf("new task = %+v, want not started in p-1", task)
	}
	if _, err := w.RegisterTask("p-1", "task-1"); !errors.Is(err, impl.ErrTaskExists) {
		t.Fatalf("duplicate task error = %v, want ErrTaskExists", err)
	}
	if _, err := w.ArchiveProject("p-2"); err != nil {
		t.Fatalf("ArchiveProject(p-2) failed: %v", err)
	}
	if _, err := w.RegisterTask("p-2", "task-2"); !errors.Is(err, impl.ErrProjectArchived) {
		t.Fatalf("task in archived project error = %v, want ErrProjectArchived", err)
	}

	limited := impl.NewProjectCrossDependencyWatermark(impl.WatermarkConfig{
		MaxProjects: 1, MaxTasks: 1, MaxEdges: 1, MaxLagWorkdays: 20,
	})
	limited.SetNow(projectNow)
	addProject(t, limited, "only")
	if _, err := limited.RegisterProject("second"); !errors.Is(err, impl.ErrProjectLimit) {
		t.Fatalf("project over limit error = %v, want ErrProjectLimit", err)
	}
}

func TestCreateEdgeValidation(t *testing.T) {
	w := newWatermarkModule()
	addProject(t, w, "p-1")
	addProject(t, w, "p-2")
	addTask(t, w, "p-1", "task-a")
	addTask(t, w, "p-1", "task-b")
	addTask(t, w, "p-2", "task-c")

	if _, err := w.CreateEdge("e-same", "task-a", "task-b", 1); !errors.Is(err, impl.ErrInvalidEdge) {
		t.Fatalf("same project edge error = %v, want ErrInvalidEdge", err)
	}
	if _, err := w.CreateEdge("e-neg", "task-a", "task-c", -1); !errors.Is(err, impl.ErrLagRange) {
		t.Fatalf("negative lag error = %v, want ErrLagRange", err)
	}
	if _, err := w.CreateEdge("e-big", "task-a", "task-c", 21); !errors.Is(err, impl.ErrLagRange) {
		t.Fatalf("oversized lag error = %v, want ErrLagRange", err)
	}
	if _, err := w.CreateEdge("e-missing", "task-a", "task-x", 2); !errors.Is(err, impl.ErrTaskNotFound) {
		t.Fatalf("unknown task error = %v, want ErrTaskNotFound", err)
	}

	edge := addEdge(t, w, "e-1", "task-a", "task-c", 3)
	if edge.State != impl.EdgeActive || edge.FromProjectID != "p-1" || edge.ToProjectID != "p-2" {
		t.Fatalf("created edge = %+v, want active p-1 -> p-2", edge)
	}
	if _, err := w.CreateEdge("e-2", "task-a", "task-c", 1); !errors.Is(err, impl.ErrEdgeExists) {
		t.Fatalf("duplicate edge error = %v, want ErrEdgeExists", err)
	}

	capped := impl.NewProjectCrossDependencyWatermark(impl.WatermarkConfig{
		MaxProjects: 4, MaxTasks: 8, MaxEdges: 1, MaxLagWorkdays: 20,
	})
	capped.SetNow(projectNow)
	addProject(t, capped, "p-1")
	addProject(t, capped, "p-2")
	addTask(t, capped, "p-1", "task-a")
	addTask(t, capped, "p-2", "task-b")
	addTask(t, capped, "p-2", "task-c")
	addEdge(t, capped, "e-1", "task-a", "task-b", 1)
	if _, err := capped.CreateEdge("e-2", "task-a", "task-c", 1); !errors.Is(err, impl.ErrEdgeLimit) {
		t.Fatalf("edge over limit error = %v, want ErrEdgeLimit", err)
	}
}

func TestCompletionKeepsFirstTimestamp(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	first := markComplete(t, w, "task-a")
	if first.State != impl.TaskCompleted || !first.CompletionTime.Equal(projectNow) {
		t.Fatalf("first completion = %+v, want completed at %v", first, projectNow)
	}
	w.SetNow(projectNow.Add(2 * time.Hour))
	second := markComplete(t, w, "task-a")
	if second.State != impl.TaskCompleted {
		t.Fatalf("second completion state = %q, want completed", second.State)
	}
	if !second.CompletionTime.Equal(projectNow) {
		t.Fatalf("second completion time = %v, want first time %v", second.CompletionTime, projectNow)
	}
}

func TestFridayLagThreeWorkdaysWatermark(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	addEdge(t, w, "e-1", "task-a", "task-b", 3)

	w.SetNow(time.Date(2026, 6, 5, 17, 30, 0, 0, time.UTC))
	markComplete(t, w, "task-a")
	mark := requireWatermark(t, w, "task-b")
	wantReady := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	if mark.Ready {
		t.Fatalf("watermark = %+v, want not ready on Friday", mark)
	}
	if !mark.ReadyAt.Equal(wantReady) {
		t.Fatalf("watermark ready at = %v, want %v", mark.ReadyAt, wantReady)
	}
	if len(mark.PendingTaskIDs) != 0 {
		t.Fatalf("pending tasks = %v, want none", mark.PendingTaskIDs)
	}
	reasons := w.BlockedReasons("task-b")
	if len(reasons) != 1 || reasons[0].Code != impl.BlockLagNotElapsed {
		t.Fatalf("blocked reasons = %+v, want one lag_not_elapsed", reasons)
	}
	if !reasons[0].ReadyAt.Equal(wantReady) {
		t.Fatalf("blocked ready at = %v, want %v", reasons[0].ReadyAt, wantReady)
	}

	w.SetNow(time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC))
	mark = requireWatermark(t, w, "task-b")
	if !mark.Ready {
		t.Fatalf("watermark on Wednesday = %+v, want ready", mark)
	}
	if got := w.BlockedReasons("task-b"); len(got) != 0 {
		t.Fatalf("blocked reasons on Wednesday = %+v, want none", got)
	}
}

func TestWeekendAndMonthBoundaryLag(t *testing.T) {
	w := newWatermarkModule()
	addProject(t, w, "p-1")
	addProject(t, w, "p-2")
	addTask(t, w, "p-1", "task-a")
	addTask(t, w, "p-2", "task-b")
	addTask(t, w, "p-2", "task-c")
	addEdge(t, w, "e-1", "task-a", "task-b", 1)
	addEdge(t, w, "e-2", "task-a", "task-c", 0)

	w.SetNow(time.Date(2026, 7, 31, 10, 0, 0, 0, time.UTC))
	markComplete(t, w, "task-a")
	oneDay := requireWatermark(t, w, "task-b")
	wantMonday := time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC)
	if !oneDay.ReadyAt.Equal(wantMonday) {
		t.Fatalf("one workday watermark = %v, want Monday %v", oneDay.ReadyAt, wantMonday)
	}
	sameDay := requireWatermark(t, w, "task-c")
	if !sameDay.ReadyAt.Equal(time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("zero lag watermark = %v, want completion date", sameDay.ReadyAt)
	}
	w.SetNow(time.Date(2026, 7, 31, 10, 5, 0, 0, time.UTC))
	if mark := requireWatermark(t, w, "task-c"); !mark.Ready {
		t.Fatalf("zero lag watermark later same day = %+v, want ready", mark)
	}
}

func TestMultipleIncomingEdgesUseLatestWatermark(t *testing.T) {
	w := newWatermarkModule()
	for _, project := range []string{"p-1", "p-2", "p-3", "p-4"} {
		addProject(t, w, project)
	}
	addTask(t, w, "p-1", "task-a")
	addTask(t, w, "p-2", "task-b")
	addTask(t, w, "p-3", "task-c")
	addTask(t, w, "p-4", "task-target")
	addEdge(t, w, "e-1", "task-a", "task-target", 2)
	addEdge(t, w, "e-2", "task-b", "task-target", 5)
	addEdge(t, w, "e-3", "task-c", "task-target", 1)

	w.SetNow(time.Date(2026, 6, 5, 17, 30, 0, 0, time.UTC))
	markComplete(t, w, "task-a")
	markComplete(t, w, "task-b")
	markComplete(t, w, "task-c")
	mark := requireWatermark(t, w, "task-target")
	want := time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC)
	if !mark.ReadyAt.Equal(want) {
		t.Fatalf("multi-edge watermark = %v, want latest %v", mark.ReadyAt, want)
	}
	if mark.Ready {
		t.Fatalf("multi-edge watermark = %+v, want not ready on Friday", mark)
	}
}

func TestRevokeEdgeRecalculatesWatermark(t *testing.T) {
	w := newWatermarkModule()
	addProject(t, w, "p-1")
	addProject(t, w, "p-2")
	addProject(t, w, "p-3")
	addTask(t, w, "p-1", "task-a")
	addTask(t, w, "p-3", "task-b")
	addTask(t, w, "p-2", "task-target")
	addEdge(t, w, "e-short", "task-a", "task-target", 2)
	addEdge(t, w, "e-long", "task-b", "task-target", 5)

	w.SetNow(time.Date(2026, 6, 5, 17, 30, 0, 0, time.UTC))
	markComplete(t, w, "task-a")
	markComplete(t, w, "task-b")
	before := requireWatermark(t, w, "task-target")
	if want := time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC); !before.ReadyAt.Equal(want) {
		t.Fatalf("watermark before revoke = %v, want %v", before.ReadyAt, want)
	}

	revoked, err := w.RevokeEdge("e-long")
	if err != nil {
		t.Fatalf("RevokeEdge(e-long) failed: %v", err)
	}
	if revoked.State != impl.EdgeRevoked || revoked.RevokedAt.IsZero() {
		t.Fatalf("revoked edge = %+v, want revoked with timestamp", revoked)
	}
	after := requireWatermark(t, w, "task-target")
	if want := time.Date(2026, 6, 9, 0, 0, 0, 0, time.UTC); !after.ReadyAt.Equal(want) {
		t.Fatalf("watermark after revoke = %v, want %v", after.ReadyAt, want)
	}
	again, err := w.RevokeEdge("e-long")
	if err != nil {
		t.Fatalf("second RevokeEdge failed: %v", err)
	}
	if again.State != impl.EdgeRevoked || !again.RevokedAt.Equal(revoked.RevokedAt) {
		t.Fatalf("second revoke = %+v, want same revoked record", again)
	}
}

func TestRevokingOnlyEdgeMakesTaskReady(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	addEdge(t, w, "e-1", "task-a", "task-b", 4)
	markComplete(t, w, "task-a")
	if mark := requireWatermark(t, w, "task-b"); mark.Ready {
		t.Fatalf("watermark before revoke = %+v, want not ready", mark)
	}
	if _, err := w.RevokeEdge("e-1"); err != nil {
		t.Fatalf("RevokeEdge failed: %v", err)
	}
	mark := requireWatermark(t, w, "task-b")
	if !mark.Ready {
		t.Fatalf("watermark after revoking only edge = %+v, want ready", mark)
	}
	if !mark.ReadyAt.IsZero() {
		t.Fatalf("ready at after revoking only edge = %v, want zero", mark.ReadyAt)
	}
	if got := w.BlockedReasons("task-b"); len(got) != 0 {
		t.Fatalf("blocked reasons = %+v, want none", got)
	}
}

func TestReopenPredecessorResetsDownstream(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	addEdge(t, w, "e-1", "task-a", "task-b", 2)
	markComplete(t, w, "task-a")
	if mark := requireWatermark(t, w, "task-b"); mark.Ready {
		t.Fatalf("watermark before reopen = %+v, want not ready", mark)
	}

	reopened, err := w.ReopenTask("task-a")
	if err != nil {
		t.Fatalf("ReopenTask(task-a) failed: %v", err)
	}
	if reopened.State != impl.TaskNotStarted || !reopened.CompletionTime.IsZero() {
		t.Fatalf("reopened task = %+v, want not started with cleared completion", reopened)
	}
	mark := requireWatermark(t, w, "task-b")
	if mark.Ready || !mark.ReadyAt.IsZero() {
		t.Fatalf("watermark after reopen = %+v, want not ready with zero time", mark)
	}
	if len(mark.PendingTaskIDs) != 1 || mark.PendingTaskIDs[0] != "task-a" {
		t.Fatalf("pending tasks after reopen = %v, want [task-a]", mark.PendingTaskIDs)
	}
	reasons := w.BlockedReasons("task-b")
	if len(reasons) != 1 || reasons[0].Code != impl.BlockPredecessorIncomplete || reasons[0].TaskID != "task-a" {
		t.Fatalf("blocked reasons after reopen = %+v, want task-a incomplete", reasons)
	}
}

func TestStartedSuccessorKeepsProgressButInvalidatesBasis(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	addEdge(t, w, "e-1", "task-a", "task-b", 1)
	w.SetNow(time.Date(2026, 6, 5, 9, 0, 0, 0, time.UTC))
	markComplete(t, w, "task-a")
	w.SetNow(time.Date(2026, 6, 8, 9, 0, 0, 0, time.UTC))
	if _, err := w.StartTask("task-b"); err != nil {
		t.Fatalf("StartTask(task-b) failed: %v", err)
	}
	if _, err := w.ReopenTask("task-a"); err != nil {
		t.Fatalf("ReopenTask(task-a) failed: %v", err)
	}
	state := requireTask(t, w, "task-b")
	if state.State != impl.TaskInProgress {
		t.Fatalf("started successor state = %q, want in_progress", state.State)
	}
	if !state.DependencyInvalid || state.InvalidReason == "" {
		t.Fatalf("started successor = %+v, want invalidated dependency with reason", state)
	}
	codes := make(map[string]bool)
	for _, reason := range w.BlockedReasons("task-b") {
		codes[reason.Code] = true
	}
	if !codes[impl.BlockDependencyInvalidated] {
		t.Fatalf("blocked reasons = %+v, want dependency_invalidated", w.BlockedReasons("task-b"))
	}
}

func TestReopenTaskStateRules(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	if _, err := w.ReopenTask("task-b"); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("reopen open task error = %v, want ErrTaskState", err)
	}
	if _, err := w.ReopenTask("task-missing"); !errors.Is(err, impl.ErrTaskNotFound) {
		t.Fatalf("reopen unknown task error = %v, want ErrTaskNotFound", err)
	}
	markComplete(t, w, "task-a")
	if _, err := w.ReopenTask("task-a"); err != nil {
		t.Fatalf("first reopen failed: %v", err)
	}
	if _, err := w.ReopenTask("task-a"); !errors.Is(err, impl.ErrTaskState) {
		t.Fatalf("second reopen error = %v, want ErrTaskState", err)
	}
}

func TestStartTaskRequiresWatermark(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	addEdge(t, w, "e-1", "task-a", "task-b", 3)
	w.SetNow(time.Date(2026, 6, 5, 17, 30, 0, 0, time.UTC))
	markComplete(t, w, "task-a")
	if _, err := w.StartTask("task-b"); !errors.Is(err, impl.ErrWatermarkNotReady) {
		t.Fatalf("early StartTask error = %v, want ErrWatermarkNotReady", err)
	}
	if state := requireTask(t, w, "task-b"); state.State != impl.TaskNotStarted {
		t.Fatalf("task after early start = %q, want not_started", state.State)
	}

	w.SetNow(time.Date(2026, 6, 10, 9, 0, 0, 0, time.UTC))
	started, err := w.StartTask("task-b")
	if err != nil {
		t.Fatalf("StartTask(task-b) after watermark failed: %v", err)
	}
	if started.State != impl.TaskInProgress {
		t.Fatalf("started task state = %q, want in_progress", started.State)
	}
	edges := w.IncomingExternalEdges("task-b")
	if len(edges) != 1 || edges[0].State != impl.EdgeConsumed {
		t.Fatalf("incoming edges after start = %+v, want one consumed edge", edges)
	}
}

func TestConcurrentCompletionKeepsSingleStamp(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	const workers = 24
	var wg sync.WaitGroup
	results := make(chan impl.TaskState, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			task, err := w.CompleteTask("task-a")
			results <- task
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent CompleteTask failed: %v", err)
		}
	}
	for task := range results {
		if !task.CompletionTime.Equal(projectNow) {
			t.Fatalf("concurrent completion time = %v, want %v", task.CompletionTime, projectNow)
		}
	}
	if state := requireTask(t, w, "task-a"); !state.CompletionTime.Equal(projectNow) {
		t.Fatalf("stored completion time = %v, want %v", state.CompletionTime, projectNow)
	}
}

func TestIncomingExternalEdgesSortedAndFiltered(t *testing.T) {
	w := newWatermarkModule()
	for _, project := range []string{"p-1", "p-2", "p-3"} {
		addProject(t, w, project)
	}
	addTask(t, w, "p-1", "task-a")
	addTask(t, w, "p-1", "task-b")
	addTask(t, w, "p-3", "task-c")
	addTask(t, w, "p-2", "task-target")
	addEdge(t, w, "e-2", "task-a", "task-target", 1)
	addEdge(t, w, "e-1", "task-c", "task-target", 3)
	addEdge(t, w, "e-3", "task-b", "task-target", 2)

	edges := w.IncomingExternalEdges("task-target")
	if len(edges) != 3 {
		t.Fatalf("incoming edges = %d, want 3", len(edges))
	}
	if edges[0].ID != "e-1" || edges[1].ID != "e-2" || edges[2].ID != "e-3" {
		t.Fatalf("incoming edge order = %v, want e-1 e-2 e-3", []string{edges[0].ID, edges[1].ID, edges[2].ID})
	}
	if _, err := w.RevokeEdge("e-2"); err != nil {
		t.Fatalf("RevokeEdge(e-2) failed: %v", err)
	}
	edges = w.IncomingExternalEdges("task-target")
	if len(edges) != 2 || edges[0].ID != "e-1" || edges[1].ID != "e-3" {
		t.Fatalf("incoming edges after revoke = %+v, want e-1 e-3", edges)
	}
}

func TestSnapshotRestoreKeepsWatermarkAndStamps(t *testing.T) {
	w := newWatermarkModule()
	setupPair(t, w)
	addEdge(t, w, "e-1", "task-a", "task-b", 2)
	markComplete(t, w, "task-a")
	w.SetNow(time.Date(2026, 6, 9, 9, 0, 0, 0, time.UTC))
	if _, err := w.StartTask("task-b"); err != nil {
		t.Fatalf("StartTask(task-b) failed: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWatermarkModule()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if state := requireTask(t, restored, "task-a"); !state.CompletionTime.Equal(projectNow) {
		t.Fatalf("restored completion = %v, want %v", state.CompletionTime, projectNow)
	}
	if state := requireTask(t, restored, "task-b"); state.State != impl.TaskInProgress {
		t.Fatalf("restored successor = %q, want in_progress", state.State)
	}
	edges := restored.IncomingExternalEdges("task-b")
	if len(edges) != 1 || edges[0].State != impl.EdgeConsumed {
		t.Fatalf("restored edge = %+v, want consumed", edges)
	}
	if err := restored.Restore([]byte("broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
	if state := requireTask(t, restored, "task-b"); state.State != impl.TaskInProgress {
		t.Fatalf("state after bad restore = %q, want in_progress", state.State)
	}
}
