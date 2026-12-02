package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	// ErrProjectNotFound 表示项目不存在。
	ErrProjectNotFound = errors.New("project closure: project not found")
	// ErrClosureNotFound 表示关闭单不存在。
	ErrClosureNotFound = errors.New("project closure: closure not found")
	// ErrTaskNotFound 表示任务不存在（或不在当前关闭单台账范围内）。
	ErrTaskNotFound = errors.New("project closure: task not found")
	// ErrProjectNotActive 表示项目当前不处于活跃状态。
	ErrProjectNotActive = errors.New("project closure: project is not active")
	// ErrIncompleteDisposition 表示仍有未处置任务，不能封存。
	ErrIncompleteDisposition = errors.New("project closure: incomplete disposition")
	// ErrClosureNotDisposing 表示关闭单不在可处置/可封存阶段。
	ErrClosureNotDisposing = errors.New("project closure: closure is not disposing")
	// ErrClosureSealed 表示关闭单已经封存，不能再改写。
	ErrClosureSealed = errors.New("project closure: closure is sealed")
	// ErrInvalidDisposition 表示处置结论与任务当前状态不匹配（含重复处置、改口）。
	ErrInvalidDisposition = errors.New("project closure: invalid disposition")
	// ErrProjectAlreadyExists 表示项目标识已被登记。
	ErrProjectAlreadyExists = errors.New("project closure: project already exists")
	// ErrTaskAlreadyExists 表示同一项目内任务标识重复。
	ErrTaskAlreadyExists = errors.New("project closure: task already exists")
	// ErrLimitExceeded 表示任务数或迁移映射条数超过上限，操作被拒绝且原状保留。
	ErrLimitExceeded = errors.New("project closure: limit exceeded")
)

// 容量上限：超限一律在任何状态变更之前拒绝，不做“先拆后滚”。
const (
	// MaxTasksPerProject 限制单个项目下的任务条数（含迁移承接生成的副本）。
	MaxTasksPerProject = 10000
	// MaxMigrationEntriesPerClosure 限制单张关闭单的迁移映射条数。
	MaxMigrationEntriesPerClosure = 10000
)

// ProjectStatus 描述项目的生命周期位置。
type ProjectStatus string

const (
	ProjectActive  ProjectStatus = "active"
	ProjectClosing ProjectStatus = "closing"
	ProjectClosed  ProjectStatus = "closed"
)

// ClosureStatus 描述关闭单所处的阶段。
type ClosureStatus string

const (
	ClosureDraft       ClosureStatus = "draft"
	ClosureDisposing   ClosureStatus = "disposing"
	ClosurePendingSeal ClosureStatus = "pending_seal"
	ClosureSealed      ClosureStatus = "sealed"
	ClosureCancelled   ClosureStatus = "cancelled"
)

// DispositionKind 是任务的处置方式。
type DispositionKind string

const (
	DispositionComplete DispositionKind = "complete"
	DispositionCancel   DispositionKind = "cancel"
	DispositionMigrate  DispositionKind = "migrate"
)

// DispositionStatus 描述单条任务处置的完成情况。
type DispositionStatus string

const (
	DispositionPending   DispositionStatus = "pending"
	DispositionCompleted DispositionStatus = "completed"
	DispositionCancelled DispositionStatus = "cancelled"
	DispositionMigrated  DispositionStatus = "migrated"
)

// TaskStatus 描述任务本身的状态。
type TaskStatus string

const (
	TaskOpen      TaskStatus = "open"
	TaskCompleted TaskStatus = "completed"
	TaskCancelled TaskStatus = "cancelled"
	TaskMigrated  TaskStatus = "migrated"
)

// Task 是项目中的一项任务。
type Task struct {
	TaskID       string
	ProjectID    string
	Title        string
	Dependencies []string
	Status       TaskStatus
	ReadOnly     bool
}

// Disposition 是关闭单里的一条任务处置。
type Disposition struct {
	ClosureID       string
	TaskID          string
	Kind            DispositionKind
	Status          DispositionStatus
	TargetProjectID string
	NewTaskID       string
}

// Closure 是项目关闭单。
type Closure struct {
	ClosureID string
	ProjectID string
	Status    ClosureStatus
	Version   int
	SealedAt  time.Time
}

// ClosureSnapshot 是封存后的不可变快照。
type ClosureSnapshot struct {
	ClosureID    string
	ProjectID    string
	Version      int
	SealedAt     time.Time
	Tasks        []Task
	Dispositions []Disposition
	MigrationMap map[string]string
}

// ValidationReport 是处置完整性校验结果。
type ValidationReport struct {
	ClosureID      string
	Complete       bool
	MissingTaskIDs []string
}

// MigratedTask 描述一次任务迁移的结果。
type MigratedTask struct {
	SourceTaskID    string
	TargetTaskID    string
	TargetProjectID string
	Dependencies    []string
}

// projectState 是服务内部的项目台账。
type projectState struct {
	ID     string
	Status ProjectStatus
	tasks  map[string]*Task
	order  []string
}

// migratedCopyRef 指向本次关闭单迁移到承接项目的副本，用于依赖边改写。
type migratedCopyRef struct {
	projectID string
	taskID    string
}

// closureState 是关闭单的内部处置台账；内嵌 Closure 作为对外返回的值。
type closureState struct {
	Closure

	// scope 是建单时纳入台账的任务标识（当时项目内所有未完成任务），
	// 顺序固定，校验缺失列表与快照任务清单都按此顺序。
	scope    []string
	scopeSet map[string]struct{}

	// dispositions 按源任务标识唯一；dispOrder 记录首次登记顺序。
	dispositions map[string]*Disposition
	dispOrder    []string

	// migration 为源任务标识 -> 承接项目新任务标识，按源标识唯一。
	migration map[string]string

	// copies 记录本单迁出的全部承接副本，供依赖边迟来映射时清扫。
	copies []migratedCopyRef
}

// ProjectClosureDisposition 管理项目关闭、任务处置与迁移。
//
// 服务用一把读写锁保护全部台账：每个关闭单的登记、处置、迁移、校验、
// 封存都在同一个临界区内完成，因此同一关闭单的操作严格串行（跨关闭单
// 触及共享项目/承接项目时也不会交错）。封存快照在锁内完整构造后一次性
// 发布，读方要么看到封存前状态，要么看到封存后的完整清单，不会看到
// 只写了一半的迁移映射。
type ProjectClosureDisposition struct {
	mu        sync.RWMutex
	projects  map[string]*projectState
	closures  map[string]*closureState
	snapshots map[string]ClosureSnapshot

	closureSeq uint64
	taskSeq    uint64
}

// NewProjectClosureDisposition 创建项目关闭服务。
func NewProjectClosureDisposition() *ProjectClosureDisposition {
	return &ProjectClosureDisposition{
		projects:  make(map[string]*projectState),
		closures:  make(map[string]*closureState),
		snapshots: make(map[string]ClosureSnapshot),
	}
}

// cloneStrings 返回依赖切片的独立副本，nil 保持 nil。
func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	result := make([]string, len(values))
	copy(result, values)
	return result
}

// cloneTask 返回任务的值拷贝，依赖边一并深拷贝。
func cloneTask(task *Task) Task {
	if task == nil {
		return Task{}
	}
	copied := *task
	copied.Dependencies = cloneStrings(task.Dependencies)
	return copied
}

// cloneSnapshot 返回快照的深拷贝，调用方改写返回值不会污染已发布快照。
func cloneSnapshot(snapshot ClosureSnapshot) ClosureSnapshot {
	copied := snapshot
	copied.Tasks = make([]Task, 0, len(snapshot.Tasks))
	for i := range snapshot.Tasks {
		copied.Tasks = append(copied.Tasks, cloneTask(&snapshot.Tasks[i]))
	}
	copied.Dispositions = append([]Disposition(nil), snapshot.Dispositions...)
	if snapshot.MigrationMap != nil {
		copied.MigrationMap = make(map[string]string, len(snapshot.MigrationMap))
		for sourceID, targetID := range snapshot.MigrationMap {
			copied.MigrationMap[sourceID] = targetID
		}
	}
	return copied
}

// lockedClosure 取关闭单；调用方必须持有 p.mu（写锁）。
func (p *ProjectClosureDisposition) lockedClosure(closureID string) (*closureState, error) {
	closure, ok := p.closures[closureID]
	if !ok {
		return nil, ErrClosureNotFound
	}
	return closure, nil
}

// missingTaskIDs 返回台账中尚无终态处置的任务标识，保持建单顺序。
func (c *closureState) missingTaskIDs() []string {
	var missing []string
	for _, taskID := range c.scope {
		disposition, ok := c.dispositions[taskID]
		if !ok || disposition.Status == DispositionPending {
			missing = append(missing, taskID)
		}
	}
	return missing
}

// newMigratedTaskID 生成承接项目内唯一的新任务标识。
func (p *ProjectClosureDisposition) newMigratedTaskID(target *projectState) string {
	for {
		p.taskSeq++
		candidate := fmt.Sprintf("migrated-%d", p.taskSeq)
		if _, exists := target.tasks[candidate]; !exists {
			return candidate
		}
	}
}

// rewriteDependencyEdges 把本单承接副本中指向 oldSourceID 的依赖边改写为
// newTargetID。用于“依赖任务晚于被依赖任务迁移”的乱序场景：依赖映射
// 一旦建立，所有已生成副本里的旧标识都被一次性清扫干净。
func (p *ProjectClosureDisposition) rewriteDependencyEdges(closure *closureState, oldSourceID, newTargetID string) {
	for _, ref := range closure.copies {
		project, ok := p.projects[ref.projectID]
		if !ok {
			continue
		}
		task, ok := project.tasks[ref.taskID]
		if !ok {
			continue
		}
		for index, dependency := range task.Dependencies {
			if dependency == oldSourceID {
				task.Dependencies[index] = newTargetID
			}
		}
	}
}

// AddProject 登记一个活跃项目。
func (p *ProjectClosureDisposition) AddProject(projectID string) error {
	if projectID == "" {
		return errors.New("project closure: project id is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.projects[projectID]; exists {
		return ErrProjectAlreadyExists
	}
	p.projects[projectID] = &projectState{
		ID:     projectID,
		Status: ProjectActive,
		tasks:  make(map[string]*Task),
	}
	return nil
}

// AddTask 向活跃项目新增任务。项目进入关闭中或已关闭后一律拒绝，
// 新任务无法绕过关闭单台账混入。
func (p *ProjectClosureDisposition) AddTask(projectID, taskID, title string, dependencies []string) error {
	if projectID == "" || taskID == "" {
		return errors.New("project closure: project id and task id are required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	project, ok := p.projects[projectID]
	if !ok {
		return ErrProjectNotFound
	}
	if project.Status != ProjectActive {
		return ErrProjectNotActive
	}
	if _, exists := project.tasks[taskID]; exists {
		return ErrTaskAlreadyExists
	}
	if len(project.tasks) >= MaxTasksPerProject {
		return ErrLimitExceeded
	}

	project.tasks[taskID] = &Task{
		TaskID:       taskID,
		ProjectID:    projectID,
		Title:        title,
		Dependencies: cloneStrings(dependencies),
		Status:       TaskOpen,
	}
	project.order = append(project.order, taskID)
	return nil
}

// Tasks 返回项目下的任务清单（值拷贝，依赖边独立）。
func (p *ProjectClosureDisposition) Tasks(projectID string) []Task {
	p.mu.RLock()
	defer p.mu.RUnlock()

	project, ok := p.projects[projectID]
	if !ok {
		return nil
	}
	tasks := make([]Task, 0, len(project.order))
	for _, taskID := range project.order {
		if task, ok := project.tasks[taskID]; ok {
			tasks = append(tasks, cloneTask(task))
		}
	}
	return tasks
}

// ProjectStatus 返回项目当前状态。
func (p *ProjectClosureDisposition) ProjectStatus(projectID string) (ProjectStatus, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	project, ok := p.projects[projectID]
	if !ok {
		return "", false
	}
	return project.Status, true
}

// CreateClosure 为活跃项目创建关闭单：项目转关闭中，关闭单进入处置中，
// 并固定台账范围（建单时所有未完成任务）。
func (p *ProjectClosureDisposition) CreateClosure(projectID string) (Closure, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	project, ok := p.projects[projectID]
	if !ok {
		return Closure{}, ErrProjectNotFound
	}
	if project.Status != ProjectActive {
		return Closure{}, ErrProjectNotActive
	}

	p.closureSeq++
	closureID := fmt.Sprintf("closure-%d", p.closureSeq)
	closure := &closureState{
		Closure: Closure{
			ClosureID: closureID,
			ProjectID: projectID,
			Status:    ClosureDisposing,
			Version:   1,
		},
		scopeSet:     make(map[string]struct{}),
		dispositions: make(map[string]*Disposition),
		migration:    make(map[string]string),
	}

	for _, taskID := range project.order {
		task := project.tasks[taskID]
		if task != nil && task.Status == TaskOpen {
			closure.scope = append(closure.scope, taskID)
			closure.scopeSet[taskID] = struct{}{}
		}
	}

	p.closures[closureID] = closure
	project.Status = ProjectClosing
	return closure.Closure, nil
}

// DisposeTask 登记一条完成或取消的处置结论。同一任务的结论只允许落一次：
// 同一结论重复提交幂等返回原结论；不同结论（含对已迁移任务再处置）报错且
// 不改状态。封存后调用返回 ErrClosureSealed。
func (p *ProjectClosureDisposition) DisposeTask(closureID, taskID string, kind DispositionKind) error {
	if kind != DispositionComplete && kind != DispositionCancel {
		if kind == DispositionMigrate {
			return fmt.Errorf("%w: use MigrateTask to migrate a task", ErrInvalidDisposition)
		}
		return fmt.Errorf("%w: unknown disposition kind %q", ErrInvalidDisposition, kind)
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	closure, err := p.lockedClosure(closureID)
	if err != nil {
		return err
	}
	if closure.Status == ClosureSealed {
		return ErrClosureSealed
	}
	if closure.Status == ClosureCancelled {
		return fmt.Errorf("%w: closure %s is cancelled", ErrClosureNotDisposing, closureID)
	}

	project, ok := p.projects[closure.ProjectID]
	if !ok {
		return ErrProjectNotFound
	}
	task, ok := project.tasks[taskID]
	if !ok {
		return ErrTaskNotFound
	}
	if _, inScope := closure.scopeSet[taskID]; !inScope {
		return ErrTaskNotFound
	}

	if existing, exists := closure.dispositions[taskID]; exists && existing.Status != DispositionPending {
		if existing.Kind == kind {
			// 同一结论的重复提交：按原结论幂等返回，不重复落账、不改状态。
			return nil
		}
		return fmt.Errorf("%w: task %s already concluded as %s", ErrInvalidDisposition, taskID, existing.Kind)
	}

	status := DispositionCompleted
	taskStatus := TaskCompleted
	if kind == DispositionCancel {
		status = DispositionCancelled
		taskStatus = TaskCancelled
	}

	closure.dispositions[taskID] = &Disposition{
		ClosureID: closureID,
		TaskID:    taskID,
		Kind:      kind,
		Status:    status,
	}
	closure.dispOrder = append(closure.dispOrder, taskID)
	task.Status = taskStatus
	return nil
}

// MigrateTask 把任务迁移到活跃承接项目：生成新任务标识，复制标题与依赖边
// （已迁移依赖指向承接项目新标识），原项目保留只读副本，并在台账中留下
// 迁移结论与源->新映射。任何前置条件不满足都在变更前拒绝，整次迁移回退、
// 不留半套副本。同一源任务只能迁移成功一次。
func (p *ProjectClosureDisposition) MigrateTask(closureID, taskID, targetProjectID string) (MigratedTask, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	closure, err := p.lockedClosure(closureID)
	if err != nil {
		return MigratedTask{}, err
	}
	if closure.Status == ClosureSealed {
		return MigratedTask{}, ErrClosureSealed
	}
	if closure.Status == ClosureCancelled {
		return MigratedTask{}, fmt.Errorf("%w: closure %s is cancelled", ErrClosureNotDisposing, closureID)
	}

	sourceProject, ok := p.projects[closure.ProjectID]
	if !ok {
		return MigratedTask{}, ErrProjectNotFound
	}
	sourceTask, ok := sourceProject.tasks[taskID]
	if !ok {
		return MigratedTask{}, ErrTaskNotFound
	}
	if _, inScope := closure.scopeSet[taskID]; !inScope {
		return MigratedTask{}, ErrTaskNotFound
	}
	if existing, exists := closure.dispositions[taskID]; exists && existing.Status != DispositionPending {
		return MigratedTask{}, fmt.Errorf("%w: task %s already disposed as %s", ErrInvalidDisposition, taskID, existing.Kind)
	}

	targetProject, ok := p.projects[targetProjectID]
	if !ok {
		return MigratedTask{}, ErrProjectNotFound
	}
	if targetProject.Status != ProjectActive {
		return MigratedTask{}, fmt.Errorf("%w: target project %s", ErrProjectNotActive, targetProjectID)
	}
	if len(closure.migration) >= MaxMigrationEntriesPerClosure {
		return MigratedTask{}, ErrLimitExceeded
	}
	if len(targetProject.tasks) >= MaxTasksPerProject {
		return MigratedTask{}, ErrLimitExceeded
	}

	// 依赖边重写：已建立映射的依赖直接指向承接项目新标识；尚未迁移的
	// 依赖暂保留原标识，待其迁移时由 rewriteDependencyEdges 清扫改写。
	dependencies := make([]string, 0, len(sourceTask.Dependencies))
	for _, dependency := range sourceTask.Dependencies {
		if mappedID, mapped := closure.migration[dependency]; mapped {
			dependencies = append(dependencies, mappedID)
		} else {
			dependencies = append(dependencies, dependency)
		}
	}

	newTaskID := p.newMigratedTaskID(targetProject)

	// 提交点：所有校验与容量检查均已完成，以下内存写入不会失败，
	// 因而整次迁移在锁内原子生效，不存在半套副本。
	copiedTask := &Task{
		TaskID:       newTaskID,
		ProjectID:    targetProjectID,
		Title:        sourceTask.Title,
		Dependencies: dependencies,
		Status:       TaskOpen,
	}
	targetProject.tasks[newTaskID] = copiedTask
	targetProject.order = append(targetProject.order, newTaskID)

	sourceTask.Status = TaskMigrated
	sourceTask.ReadOnly = true

	closure.dispositions[taskID] = &Disposition{
		ClosureID:       closureID,
		TaskID:          taskID,
		Kind:            DispositionMigrate,
		Status:          DispositionMigrated,
		TargetProjectID: targetProjectID,
		NewTaskID:       newTaskID,
	}
	closure.dispOrder = append(closure.dispOrder, taskID)
	closure.migration[taskID] = newTaskID
	closure.copies = append(closure.copies, migratedCopyRef{
		projectID: targetProjectID,
		taskID:    newTaskID,
	})

	// 乱序迁移兜底：把此前副本中指向本源任务旧标识的边改写为新标识。
	p.rewriteDependencyEdges(closure, taskID, newTaskID)

	return MigratedTask{
		SourceTaskID:    taskID,
		TargetTaskID:    newTaskID,
		TargetProjectID: targetProjectID,
		Dependencies:    cloneStrings(dependencies),
	}, nil
}

// Validate 校验台账范围内是否每个未完成任务都有终态处置。完整时关闭单
// 进入待封存；不完整时报告缺失任务标识且关闭单保持处置中。
func (p *ProjectClosureDisposition) Validate(closureID string) (ValidationReport, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	closure, err := p.lockedClosure(closureID)
	if err != nil {
		return ValidationReport{}, err
	}
	if closure.Status == ClosureCancelled {
		return ValidationReport{}, fmt.Errorf("%w: closure %s is cancelled", ErrClosureNotDisposing, closureID)
	}

	missing := closure.missingTaskIDs()
	report := ValidationReport{
		ClosureID:      closureID,
		Complete:       len(missing) == 0,
		MissingTaskIDs: missing,
	}
	if report.Complete && closure.Status == ClosureDisposing {
		closure.Status = ClosurePendingSeal
	}
	return report, nil
}

// Seal 在处置完整且关闭单处于待封存时写入不可变快照，项目转已关闭。
// 快照覆盖任务清单、处置结论、迁移映射与封存版本；快照在锁内完整构造后
// 一次性发布。未处置完返回 ErrIncompleteDisposition 且不改变任何状态。
func (p *ProjectClosureDisposition) Seal(closureID string, at time.Time) (ClosureSnapshot, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	closure, err := p.lockedClosure(closureID)
	if err != nil {
		return ClosureSnapshot{}, err
	}
	if closure.Status == ClosureSealed {
		return ClosureSnapshot{}, ErrClosureSealed
	}
	if closure.Status == ClosureCancelled {
		return ClosureSnapshot{}, fmt.Errorf("%w: closure %s is cancelled", ErrClosureNotDisposing, closureID)
	}

	missing := closure.missingTaskIDs()
	if len(missing) > 0 {
		return ClosureSnapshot{}, fmt.Errorf("%w: %d task(s) still pending: %v", ErrIncompleteDisposition, len(missing), missing)
	}
	if closure.Status != ClosurePendingSeal {
		return ClosureSnapshot{}, fmt.Errorf("%w: validate closure %s before sealing", ErrClosureNotDisposing, closureID)
	}

	project, ok := p.projects[closure.ProjectID]
	if !ok {
		return ClosureSnapshot{}, ErrProjectNotFound
	}

	snapshot := p.buildSnapshot(closure, project, at)

	// 一次性发布：snapshot 的切片与映射均为全新分配，发布后不再被内部修改；
	// Snapshot 读路径在 RLock 下返回深拷贝。
	p.snapshots[closure.ProjectID] = snapshot

	closure.Status = ClosureSealed
	closure.SealedAt = at
	project.Status = ProjectClosed

	return cloneSnapshot(snapshot), nil
}

// buildSnapshot 从当前台账构造完整快照值（全部为独立副本）。
func (p *ProjectClosureDisposition) buildSnapshot(closure *closureState, project *projectState, at time.Time) ClosureSnapshot {
	tasks := make([]Task, 0, len(closure.scope))
	for _, taskID := range closure.scope {
		if task, ok := project.tasks[taskID]; ok {
			tasks = append(tasks, cloneTask(task))
		}
	}

	dispositions := make([]Disposition, 0, len(closure.dispOrder))
	for _, taskID := range closure.dispOrder {
		if disposition, ok := closure.dispositions[taskID]; ok {
			dispositions = append(dispositions, *disposition)
		}
	}

	migrationMap := make(map[string]string, len(closure.migration))
	for sourceID, targetID := range closure.migration {
		migrationMap[sourceID] = targetID
	}

	return ClosureSnapshot{
		ClosureID:    closure.ClosureID,
		ProjectID:    closure.ProjectID,
		Version:      closure.Version,
		SealedAt:     at,
		Tasks:        tasks,
		Dispositions: dispositions,
		MigrationMap: migrationMap,
	}
}

// Cancel 在封存前取消关闭单：项目回到活跃；完成/取消的处置恢复为待处置、
// 原任务回到 open；已迁移任务的承接副本与依赖边保留在承接项目不动，
// 原项目的只读迁移副本也保留。封存后取消返回 ErrClosureSealed。
func (p *ProjectClosureDisposition) Cancel(closureID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	closure, err := p.lockedClosure(closureID)
	if err != nil {
		return err
	}
	if closure.Status == ClosureSealed {
		return ErrClosureSealed
	}
	if closure.Status == ClosureCancelled {
		return fmt.Errorf("%w: closure %s already cancelled", ErrClosureNotDisposing, closureID)
	}

	project, ok := p.projects[closure.ProjectID]
	if !ok {
		return ErrProjectNotFound
	}

	project.Status = ProjectActive

	for _, taskID := range closure.dispOrder {
		disposition := closure.dispositions[taskID]
		if disposition == nil {
			continue
		}
		task, taskExists := project.tasks[taskID]

		switch disposition.Status {
		case DispositionCompleted, DispositionCancelled:
			// 结论作废：处置行恢复待处置，原任务回到未完成。
			if taskExists {
				task.Status = TaskOpen
				task.ReadOnly = false
			}
			disposition.Status = DispositionPending
			disposition.Kind = ""
			disposition.TargetProjectID = ""
			disposition.NewTaskID = ""
		case DispositionMigrated:
			// 迁移不回滚：承接项目副本与依赖边不动；原项目保留只读副本。
			if taskExists {
				task.Status = TaskMigrated
				task.ReadOnly = true
			}
		}
	}

	closure.Status = ClosureCancelled
	return nil
}

// Closure 返回关闭单当前状态的值拷贝。
func (p *ProjectClosureDisposition) Closure(closureID string) (Closure, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	closure, ok := p.closures[closureID]
	if !ok {
		return Closure{}, false
	}
	return closure.Closure, true
}

// Dispositions 返回关闭单下的处置清单（值拷贝，按首次登记顺序）。
func (p *ProjectClosureDisposition) Dispositions(closureID string) []Disposition {
	p.mu.RLock()
	defer p.mu.RUnlock()

	closure, ok := p.closures[closureID]
	if !ok {
		return nil
	}
	dispositions := make([]Disposition, 0, len(closure.dispOrder))
	for _, taskID := range closure.dispOrder {
		if disposition, ok := closure.dispositions[taskID]; ok {
			dispositions = append(dispositions, *disposition)
		}
	}
	return dispositions
}

// Snapshot 返回项目最近一次封存的不可变快照（深拷贝）。
func (p *ProjectClosureDisposition) Snapshot(projectID string) (ClosureSnapshot, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()

	snapshot, ok := p.snapshots[projectID]
	if !ok {
		return ClosureSnapshot{}, false
	}
	return cloneSnapshot(snapshot), true
}
