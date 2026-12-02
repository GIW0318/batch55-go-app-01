package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-08"
)

func mustNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func findTask(tasks []impl.Task, id string) (impl.Task, bool) {
	for _, task := range tasks {
		if task.TaskID == id {
			return task, true
		}
	}
	return impl.Task{}, false
}

func TestAddProjectAndTask(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "接入单点登录", nil))
	tasks := svc.Tasks("p-1")
	if len(tasks) != 1 {
		t.Fatalf("task count = %d, want 1", len(tasks))
	}
	if tasks[0].TaskID != "t-1" || tasks[0].Status != impl.TaskOpen {
		t.Fatalf("task = %+v, want open t-1", tasks[0])
	}
	if tasks[0].ReadOnly {
		t.Fatal("new task unexpectedly read-only")
	}
	status, ok := svc.ProjectStatus("p-1")
	if !ok || status != impl.ProjectActive {
		t.Fatalf("project status = %q, %v; want active, true", status, ok)
	}
}

func TestAddTaskUnknownProject(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	err := svc.AddTask("missing", "t-1", "no project", nil)
	if !errors.Is(err, impl.ErrProjectNotFound) {
		t.Fatalf("error = %v, want ErrProjectNotFound", err)
	}
}

func TestCreateClosureMovesProjectToClosing(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "整理凭证", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	if closure.Status != impl.ClosureDisposing {
		t.Fatalf("closure status = %q, want %q", closure.Status, impl.ClosureDisposing)
	}
	if closure.Version != 1 {
		t.Fatalf("closure version = %d, want 1", closure.Version)
	}
	status, ok := svc.ProjectStatus("p-1")
	if !ok || status != impl.ProjectClosing {
		t.Fatalf("project status = %q, %v; want closing, true", status, ok)
	}
}

func TestAddTaskRejectedAfterClosure(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "收尾", nil))
	_, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	err = svc.AddTask("p-1", "t-2", "关闭后新增", nil)
	if err == nil {
		t.Fatal("task added to a closing project")
	}
	if tasks := svc.Tasks("p-1"); len(tasks) != 1 {
		t.Fatalf("task count after rejected add = %d, want 1", len(tasks))
	}
}

func TestDisposeTaskCompletesTask(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "补齐文档", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	tasks := svc.Tasks("p-1")
	task, ok := findTask(tasks, "t-1")
	if !ok {
		t.Fatal("t-1 missing after disposition")
	}
	if task.Status != impl.TaskCompleted {
		t.Fatalf("task status = %q, want %q", task.Status, impl.TaskCompleted)
	}
	dispositions := svc.Dispositions(closure.ClosureID)
	if len(dispositions) != 1 {
		t.Fatalf("disposition count = %d, want 1", len(dispositions))
	}
	if dispositions[0].Kind != impl.DispositionComplete || dispositions[0].Status != impl.DispositionCompleted {
		t.Fatalf("disposition = %+v, want completed complete", dispositions[0])
	}
}

func TestValidateReportsMissingDispositions(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "一", nil))
	mustNoError(t, svc.AddTask("p-1", "t-2", "二", nil))
	mustNoError(t, svc.AddTask("p-1", "t-3", "三", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-2", impl.DispositionCancel))
	report, err := svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	if report.Complete {
		t.Fatal("validation reported complete with one undisposed task")
	}
	if len(report.MissingTaskIDs) != 1 || report.MissingTaskIDs[0] != "t-3" {
		t.Fatalf("missing tasks = %v, want [t-3]", report.MissingTaskIDs)
	}
}

func TestValidateMarksClosureReadyToSeal(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "一", nil))
	mustNoError(t, svc.AddTask("p-1", "t-2", "二", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-2", impl.DispositionCancel))
	report, err := svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	if !report.Complete {
		t.Fatalf("validation incomplete, missing %v", report.MissingTaskIDs)
	}
	current, ok := svc.Closure(closure.ClosureID)
	if !ok {
		t.Fatal("closure missing")
	}
	if current.Status != impl.ClosurePendingSeal {
		t.Fatalf("closure status = %q, want %q", current.Status, impl.ClosurePendingSeal)
	}
}

func TestSealClosesProjectAndWritesSnapshot(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "一", nil))
	mustNoError(t, svc.AddTask("p-1", "t-2", "二", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-2", impl.DispositionCancel))
	_, err = svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	sealedAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	snapshot, err := svc.Seal(closure.ClosureID, sealedAt)
	mustNoError(t, err)
	if snapshot.Version != 1 {
		t.Fatalf("snapshot version = %d, want 1", snapshot.Version)
	}
	if !snapshot.SealedAt.Equal(sealedAt) {
		t.Fatalf("sealed at = %v, want %v", snapshot.SealedAt, sealedAt)
	}
	if len(snapshot.Tasks) != 2 || len(snapshot.Dispositions) != 2 {
		t.Fatalf("snapshot tasks/dispositions = %d/%d, want 2/2", len(snapshot.Tasks), len(snapshot.Dispositions))
	}
	status, ok := svc.ProjectStatus("p-1")
	if !ok || status != impl.ProjectClosed {
		t.Fatalf("project status = %q, %v; want closed, true", status, ok)
	}
	current, ok := svc.Closure(closure.ClosureID)
	if !ok || current.Status != impl.ClosureSealed {
		t.Fatalf("closure status = %q, %v; want sealed, true", current.Status, ok)
	}
}

func TestSealRejectedWhenDispositionMissing(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "一", nil))
	mustNoError(t, svc.AddTask("p-1", "t-2", "二", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	_, err = svc.Seal(closure.ClosureID, time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrIncompleteDisposition) {
		t.Fatalf("seal error = %v, want ErrIncompleteDisposition", err)
	}
	status, ok := svc.ProjectStatus("p-1")
	if !ok || status != impl.ProjectClosing {
		t.Fatalf("project status = %q, %v; want closing, true", status, ok)
	}
	current, ok := svc.Closure(closure.ClosureID)
	if !ok || current.Status != impl.ClosureDisposing {
		t.Fatalf("closure status = %q, %v; want disposing, true", current.Status, ok)
	}
}

func TestMigrateTaskCreatesTargetCopy(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "迁移报表任务", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	migrated, err := svc.MigrateTask(closure.ClosureID, "t-1", "p-2")
	mustNoError(t, err)
	if migrated.TargetTaskID == "" || migrated.TargetTaskID == "t-1" {
		t.Fatalf("target task ID = %q, want a fresh identifier", migrated.TargetTaskID)
	}
	if migrated.TargetProjectID != "p-2" {
		t.Fatalf("target project = %q, want p-2", migrated.TargetProjectID)
	}
	targetTasks := svc.Tasks("p-2")
	if len(targetTasks) != 1 {
		t.Fatalf("target task count = %d, want 1", len(targetTasks))
	}
	if targetTasks[0].TaskID != migrated.TargetTaskID || targetTasks[0].Title != "迁移报表任务" {
		t.Fatalf("target task = %+v, want copied title and new ID", targetTasks[0])
	}
	source, ok := findTask(svc.Tasks("p-1"), "t-1")
	if !ok {
		t.Fatal("source task missing")
	}
	if source.Status != impl.TaskMigrated || !source.ReadOnly {
		t.Fatalf("source task = %+v, want migrated and read-only", source)
	}
	dispositions := svc.Dispositions(closure.ClosureID)
	if len(dispositions) != 1 || dispositions[0].Status != impl.DispositionMigrated {
		t.Fatalf("dispositions = %+v, want one migrated disposition", dispositions)
	}
	if dispositions[0].NewTaskID != migrated.TargetTaskID {
		t.Fatalf("disposition new task = %q, want %q", dispositions[0].NewTaskID, migrated.TargetTaskID)
	}
}

func TestMigratePreservesDependencyEdges(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "a", "设计", nil))
	mustNoError(t, svc.AddTask("p-1", "b", "开发", []string{"a"}))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	migratedA, err := svc.MigrateTask(closure.ClosureID, "a", "p-2")
	mustNoError(t, err)
	migratedB, err := svc.MigrateTask(closure.ClosureID, "b", "p-2")
	mustNoError(t, err)
	tasks := svc.Tasks("p-2")
	taskB, ok := findTask(tasks, migratedB.TargetTaskID)
	if !ok {
		t.Fatal("migrated task b missing in target project")
	}
	if len(taskB.Dependencies) != 1 || taskB.Dependencies[0] != migratedA.TargetTaskID {
		t.Fatalf("task b dependencies = %v, want [%s]", taskB.Dependencies, migratedA.TargetTaskID)
	}
}

func TestDisposeMigratedTaskRejected(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "迁移", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	_, err = svc.MigrateTask(closure.ClosureID, "t-1", "p-2")
	mustNoError(t, err)
	err = svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete)
	if err == nil {
		t.Fatal("migrated task accepted a second disposition")
	}
	dispositions := svc.Dispositions(closure.ClosureID)
	if len(dispositions) != 1 || dispositions[0].Status != impl.DispositionMigrated {
		t.Fatalf("dispositions = %+v, want migrated disposition unchanged", dispositions)
	}
}

func TestCancelClosureRestoresActiveProject(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "一", nil))
	mustNoError(t, svc.AddTask("p-1", "t-2", "二", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-2", impl.DispositionCancel))
	mustNoError(t, svc.Cancel(closure.ClosureID))
	status, ok := svc.ProjectStatus("p-1")
	if !ok || status != impl.ProjectActive {
		t.Fatalf("project status = %q, %v; want active, true", status, ok)
	}
	current, ok := svc.Closure(closure.ClosureID)
	if !ok || current.Status != impl.ClosureCancelled {
		t.Fatalf("closure status = %q, %v; want cancelled, true", current.Status, ok)
	}
	for _, task := range svc.Tasks("p-1") {
		if task.Status != impl.TaskOpen {
			t.Fatalf("task %s status = %q, want open after cancellation", task.TaskID, task.Status)
		}
	}
}

func TestCancelKeepsMigratedTaskInTarget(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "迁移后撤销", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	migrated, err := svc.MigrateTask(closure.ClosureID, "t-1", "p-2")
	mustNoError(t, err)
	mustNoError(t, svc.Cancel(closure.ClosureID))
	status, ok := svc.ProjectStatus("p-1")
	if !ok || status != impl.ProjectActive {
		t.Fatalf("project status = %q, %v; want active, true", status, ok)
	}
	if _, ok := findTask(svc.Tasks("p-2"), migrated.TargetTaskID); !ok {
		t.Fatalf("migrated task %q disappeared from target project", migrated.TargetTaskID)
	}
}

func TestSealedClosureRejectsFurtherChanges(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "封存对象", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	_, err = svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	_, err = svc.Seal(closure.ClosureID, time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC))
	mustNoError(t, err)
	if err := svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionCancel); err == nil {
		t.Fatal("sealed closure accepted a new disposition")
	}
	if err := svc.Cancel(closure.ClosureID); err == nil {
		t.Fatal("sealed closure accepted cancellation")
	}
	if err := svc.AddTask("p-1", "t-2", "封存后新增", nil); err == nil {
		t.Fatal("closed project accepted a new task")
	}
	if dispositions := svc.Dispositions(closure.ClosureID); len(dispositions) != 1 {
		t.Fatalf("disposition count after rejected changes = %d, want 1", len(dispositions))
	}
}
