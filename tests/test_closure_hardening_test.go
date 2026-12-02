package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-08"
)

func TestHardeningSameKindDispositionIsIdempotent(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "结论重复", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)

	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	if err := svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete); err != nil {
		t.Fatalf("same-conclusion retry should be idempotent, got %v", err)
	}
	if rows := svc.Dispositions(closure.ClosureID); len(rows) != 1 {
		t.Fatalf("disposition rows = %d, want 1", len(rows))
	}

	err = svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionCancel)
	if !errors.Is(err, impl.ErrInvalidDisposition) {
		t.Fatalf("conflicting conclusion error = %v, want ErrInvalidDisposition", err)
	}
	rows := svc.Dispositions(closure.ClosureID)
	if len(rows) != 1 || rows[0].Kind != impl.DispositionComplete || rows[0].Status != impl.DispositionCompleted {
		t.Fatalf("disposition changed after conflicting retry: %+v", rows)
	}
	task, ok := findTask(svc.Tasks("p-1"), "t-1")
	if !ok || task.Status != impl.TaskCompleted {
		t.Fatalf("task status = %+v, want completed", task)
	}
}

func TestHardeningMigrationTargetRejectionRollsBack(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "待迁移", nil))
	mustNoError(t, svc.AddTask("p-1", "t-2", "目标缺失", nil))

	// p-2 先开一张空关闭单，进入关闭中，拒绝接收迁移。
	blocker, err := svc.CreateClosure("p-2")
	mustNoError(t, err)

	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)

	if _, err := svc.MigrateTask(closure.ClosureID, "t-1", "p-2"); !errors.Is(err, impl.ErrProjectNotActive) {
		t.Fatalf("inactive target error = %v, want ErrProjectNotActive", err)
	}
	if _, err := svc.MigrateTask(closure.ClosureID, "t-2", "missing"); !errors.Is(err, impl.ErrProjectNotFound) {
		t.Fatalf("missing target error = %v, want ErrProjectNotFound", err)
	}

	if task, ok := findTask(svc.Tasks("p-1"), "t-1"); !ok || task.Status != impl.TaskOpen || task.ReadOnly {
		t.Fatalf("source t-1 after rejected migration = %+v, want open writable", task)
	}
	if task, ok := findTask(svc.Tasks("p-1"), "t-2"); !ok || task.Status != impl.TaskOpen {
		t.Fatalf("source t-2 after rejected migration = %+v, want open", task)
	}
	if tasks := svc.Tasks("p-2"); len(tasks) != 0 {
		t.Fatalf("target p-2 received partial copy: %+v", tasks)
	}
	if rows := svc.Dispositions(closure.ClosureID); len(rows) != 0 {
		t.Fatalf("ledger gained rows after rejected migration: %+v", rows)
	}

	// 解除 p-2 关闭态后迁移可成功，证明拒绝路径保留了完整原状。
	mustNoError(t, svc.Cancel(blocker.ClosureID))
	migrated, err := svc.MigrateTask(closure.ClosureID, "t-1", "p-2")
	mustNoError(t, err)
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-2", impl.DispositionComplete))
	report, err := svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	if !report.Complete {
		t.Fatalf("closure not complete after rollback recovery: %+v", report)
	}
	if _, err := svc.Seal(closure.ClosureID, time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("seal after rejected migrations failed: %v", err)
	}
	if _, ok := findTask(svc.Tasks("p-2"), migrated.TargetTaskID); !ok {
		t.Fatal("successful migration copy missing after recovery")
	}
}

func TestHardeningMigrationDependencySweepOutOfOrder(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "a", "设计", nil))
	mustNoError(t, svc.AddTask("p-1", "b", "开发", []string{"a"}))
	mustNoError(t, svc.AddTask("p-1", "c", "联调", []string{"b"}))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)

	// 故意按 b -> a -> c 的乱序迁移，依赖映射晚于副本生成。
	migratedB, err := svc.MigrateTask(closure.ClosureID, "b", "p-2")
	mustNoError(t, err)
	migratedA, err := svc.MigrateTask(closure.ClosureID, "a", "p-2")
	mustNoError(t, err)
	migratedC, err := svc.MigrateTask(closure.ClosureID, "c", "p-2")
	mustNoError(t, err)

	targetTasks := svc.Tasks("p-2")
	taskB, ok := findTask(targetTasks, migratedB.TargetTaskID)
	if !ok {
		t.Fatal("migrated b missing")
	}
	if len(taskB.Dependencies) != 1 || taskB.Dependencies[0] != migratedA.TargetTaskID {
		t.Fatalf("b deps = %v, want [%s] (sweep)", taskB.Dependencies, migratedA.TargetTaskID)
	}
	taskC, ok := findTask(targetTasks, migratedC.TargetTaskID)
	if !ok {
		t.Fatal("migrated c missing")
	}
	if len(taskC.Dependencies) != 1 || taskC.Dependencies[0] != migratedB.TargetTaskID {
		t.Fatalf("c deps = %v, want [%s]", taskC.Dependencies, migratedB.TargetTaskID)
	}
}

func TestHardeningCancelPartialMigrationScope(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "done-1", "已完成卡", nil))
	mustNoError(t, svc.AddTask("p-1", "cancel-1", "已取消卡", nil))
	mustNoError(t, svc.AddTask("p-1", "a", "迁移依赖根", nil))
	mustNoError(t, svc.AddTask("p-1", "b", "迁移依赖子", []string{"a"}))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)

	mustNoError(t, svc.DisposeTask(closure.ClosureID, "done-1", impl.DispositionComplete))
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "cancel-1", impl.DispositionCancel))
	migratedA, err := svc.MigrateTask(closure.ClosureID, "a", "p-2")
	mustNoError(t, err)
	migratedB, err := svc.MigrateTask(closure.ClosureID, "b", "p-2")
	mustNoError(t, err)

	mustNoError(t, svc.Cancel(closure.ClosureID))

	byID := map[string]impl.Task{}
	for _, task := range svc.Tasks("p-1") {
		byID[task.TaskID] = task
	}
	for _, id := range []string{"done-1", "cancel-1"} {
		task := byID[id]
		if task.Status != impl.TaskOpen || task.ReadOnly {
			t.Fatalf("non-migrated task %s = %+v, want open writable after cancel", id, task)
		}
	}
	for _, id := range []string{"a", "b"} {
		task := byID[id]
		if task.Status != impl.TaskMigrated || !task.ReadOnly {
			t.Fatalf("migrated source replica %s = %+v, want migrated read-only kept", id, task)
		}
	}

	targetTasks := svc.Tasks("p-2")
	if len(targetTasks) != 2 {
		t.Fatalf("target task count = %d, want 2 copies untouched", len(targetTasks))
	}
	taskB, ok := findTask(targetTasks, migratedB.TargetTaskID)
	if !ok {
		t.Fatal("migrated b copy lost after cancel")
	}
	if len(taskB.Dependencies) != 1 || taskB.Dependencies[0] != migratedA.TargetTaskID {
		t.Fatalf("target b deps = %v, want [%s] untouched", taskB.Dependencies, migratedA.TargetTaskID)
	}

	current, ok := svc.Closure(closure.ClosureID)
	if !ok || current.Status != impl.ClosureCancelled {
		t.Fatalf("closure = %+v ok=%v, want cancelled", current, ok)
	}
}

func TestHardeningSnapshotIsImmutableDeepCopy(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "快照任务", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	migrated, err := svc.MigrateTask(closure.ClosureID, "t-1", "p-2")
	mustNoError(t, err)
	_, err = svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	sealedAt := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	snapshot, err := svc.Seal(closure.ClosureID, sealedAt)
	mustNoError(t, err)

	if snapshot.MigrationMap["t-1"] != migrated.TargetTaskID {
		t.Fatalf("migration map = %v, want t-1 -> %s", snapshot.MigrationMap, migrated.TargetTaskID)
	}

	snapshot.Tasks[0].Title = "被调用方篡改"
	snapshot.Tasks[0].Dependencies = append(snapshot.Tasks[0].Dependencies, "bogus-dep")
	snapshot.Dispositions[0].NewTaskID = "tampered"
	snapshot.MigrationMap["t-1"] = "tampered"

	fresh, ok := svc.Snapshot("p-1")
	if !ok {
		t.Fatal("snapshot missing after seal")
	}
	if fresh.Tasks[0].Title != "快照任务" {
		t.Fatalf("stored snapshot task title mutated: %q", fresh.Tasks[0].Title)
	}
	if fresh.Dispositions[0].NewTaskID != migrated.TargetTaskID {
		t.Fatalf("stored disposition mutated: %+v", fresh.Dispositions[0])
	}
	if fresh.MigrationMap["t-1"] != migrated.TargetTaskID {
		t.Fatalf("stored migration map mutated: %v", fresh.MigrationMap)
	}
	if !fresh.SealedAt.Equal(sealedAt) || fresh.Version != 1 {
		t.Fatalf("snapshot metadata wrong: %+v", fresh)
	}
}

func TestHardeningConcurrentDisposeAndSealVisibility(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	const taskCount = 64
	for i := 0; i < taskCount; i++ {
		mustNoError(t, svc.AddTask("p-1", fmt.Sprintf("t-%02d", i), "并发任务", nil))
	}
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)

	var readerWG sync.WaitGroup
	stopReader := make(chan struct{})
	var violationMu sync.Mutex
	var violations []string
	recordViolation := func(format string, args ...any) {
		violationMu.Lock()
		defer violationMu.Unlock()
		violations = append(violations, fmt.Sprintf(format, args...))
	}

	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		for {
			select {
			case <-stopReader:
				return
			default:
			}
			rows := svc.Dispositions(closure.ClosureID)
			if len(rows) > taskCount {
				recordViolation("disposition rows %d exceed %d", len(rows), taskCount)
			}
			tasks := svc.Tasks("p-1")
			if len(tasks) != taskCount {
				recordViolation("task count %d != %d", len(tasks), taskCount)
			}
			if snapshot, ok := svc.Snapshot("p-1"); ok {
				if len(snapshot.Tasks) != taskCount || len(snapshot.Dispositions) != taskCount {
					recordViolation("half-visible snapshot: tasks=%d dispositions=%d", len(snapshot.Tasks), len(snapshot.Dispositions))
				}
				if len(snapshot.MigrationMap) != 0 {
					recordViolation("unexpected migration map size %d", len(snapshot.MigrationMap))
				}
			}
		}
	}()

	var workerWG sync.WaitGroup
	var failureMu sync.Mutex
	var failures []error
	for i := 0; i < taskCount; i++ {
		workerWG.Add(1)
		go func(index int) {
			defer workerWG.Done()
			taskID := fmt.Sprintf("t-%02d", index)
			if err := svc.DisposeTask(closure.ClosureID, taskID, impl.DispositionComplete); err != nil {
				failureMu.Lock()
				failures = append(failures, err)
				failureMu.Unlock()
			}
		}(i)
	}
	workerWG.Wait()
	close(stopReader)
	readerWG.Wait()

	for _, err := range failures {
		t.Fatalf("concurrent dispose failed: %v", err)
	}
	violationMu.Lock()
	if len(violations) > 0 {
		violationMu.Unlock()
		t.Fatalf("reader observed inconsistent state: %v", violations)
	}
	violationMu.Unlock()

	report, err := svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	if !report.Complete || len(report.MissingTaskIDs) != 0 {
		t.Fatalf("report after concurrent dispose = %+v", report)
	}
	snapshot, err := svc.Seal(closure.ClosureID, time.Date(2026, 12, 3, 11, 0, 0, 0, time.UTC))
	mustNoError(t, err)
	if len(snapshot.Dispositions) != taskCount {
		t.Fatalf("sealed dispositions = %d, want %d", len(snapshot.Dispositions), taskCount)
	}
	status, ok := svc.ProjectStatus("p-1")
	if !ok || status != impl.ProjectClosed {
		t.Fatalf("project status = %q,%v want closed", status, ok)
	}
}

func TestHardeningConcurrentSameTaskMigrationSucceedsOnce(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddProject("p-2"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "竞态迁移", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)

	const goroutines = 64
	var wg sync.WaitGroup
	var successes []impl.MigratedTask
	var errorCount int
	var counterMu sync.Mutex
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			migrated, err := svc.MigrateTask(closure.ClosureID, "t-1", "p-2")
			counterMu.Lock()
			defer counterMu.Unlock()
			if err == nil {
				successes = append(successes, migrated)
			} else {
				errorCount++
			}
		}()
	}
	wg.Wait()

	if len(successes) != 1 {
		t.Fatalf("successful migrations = %d (errors=%d), want exactly 1", len(successes), errorCount)
	}
	if errorCount != goroutines-1 {
		t.Fatalf("error count = %d, want %d", errorCount, goroutines-1)
	}
	targetTasks := svc.Tasks("p-2")
	if len(targetTasks) != 1 {
		t.Fatalf("target copies = %d, want exactly 1", len(targetTasks))
	}
	if targetTasks[0].TaskID != successes[0].TargetTaskID {
		t.Fatalf("target task %q != winner %q", targetTasks[0].TaskID, successes[0].TargetTaskID)
	}
	rows := svc.Dispositions(closure.ClosureID)
	if len(rows) != 1 || rows[0].Status != impl.DispositionMigrated || rows[0].NewTaskID != successes[0].TargetTaskID {
		t.Fatalf("ledger rows = %+v, want one migrated row", rows)
	}
}

func TestHardeningErrorsUseSentinels(t *testing.T) {
	svc := impl.NewProjectClosureDisposition()
	if _, err := svc.CreateClosure("nope"); !errors.Is(err, impl.ErrProjectNotFound) {
		t.Fatalf("CreateClosure missing project: %v", err)
	}
	if err := svc.DisposeTask("nope", "t", impl.DispositionComplete); !errors.Is(err, impl.ErrClosureNotFound) {
		t.Fatalf("Dispose missing closure: %v", err)
	}
	if _, err := svc.MigrateTask("nope", "t", "p"); !errors.Is(err, impl.ErrClosureNotFound) {
		t.Fatalf("Migrate missing closure: %v", err)
	}
	if _, err := svc.Validate("nope"); !errors.Is(err, impl.ErrClosureNotFound) {
		t.Fatalf("Validate missing closure: %v", err)
	}
	if _, err := svc.Seal("nope", time.Now()); !errors.Is(err, impl.ErrClosureNotFound) {
		t.Fatalf("Seal missing closure: %v", err)
	}
	if err := svc.Cancel("nope"); !errors.Is(err, impl.ErrClosureNotFound) {
		t.Fatalf("Cancel missing closure: %v", err)
	}

	mustNoError(t, svc.AddProject("p-1"))
	mustNoError(t, svc.AddTask("p-1", "t-1", "x", nil))
	closure, err := svc.CreateClosure("p-1")
	mustNoError(t, err)
	if err := svc.DisposeTask(closure.ClosureID, "missing", impl.DispositionComplete); !errors.Is(err, impl.ErrTaskNotFound) {
		t.Fatalf("Dispose missing task: %v", err)
	}
	if _, err := svc.Seal(closure.ClosureID, time.Now()); !errors.Is(err, impl.ErrIncompleteDisposition) {
		t.Fatalf("Seal incomplete: %v", err)
	}
	mustNoError(t, svc.DisposeTask(closure.ClosureID, "t-1", impl.DispositionComplete))
	_, err = svc.Validate(closure.ClosureID)
	mustNoError(t, err)
	if _, err := svc.Seal(closure.ClosureID, time.Now()); err != nil {
		t.Fatalf("Seal should succeed after validate: %v", err)
	}
	if _, err := svc.Seal(closure.ClosureID, time.Now()); !errors.Is(err, impl.ErrClosureSealed) {
		t.Fatalf("second Seal = %v, want ErrClosureSealed", err)
	}
}
