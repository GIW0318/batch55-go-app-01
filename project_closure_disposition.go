package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrProjectNotFound 表示项目不存在。
	ErrProjectNotFound = errors.New("project closure: project not found")
	// ErrClosureNotFound 表示关闭单不存在。
	ErrClosureNotFound = errors.New("project closure: closure not found")
	// ErrTaskNotFound 表示任务不存在。
	ErrTaskNotFound = errors.New("project closure: task not found")
	// ErrProjectNotActive 表示项目当前不处于活跃状态。
	ErrProjectNotActive = errors.New("project closure: project is not active")
	// ErrIncompleteDisposition 表示仍有未处置任务，不能封存。
	ErrIncompleteDisposition = errors.New("project closure: incomplete disposition")
	// ErrClosureNotDisposing 表示关闭单不在可处置阶段。
	ErrClosureNotDisposing = errors.New("project closure: closure is not disposing")
	// ErrClosureSealed 表示关闭单已经封存，不能再改写。
	ErrClosureSealed = errors.New("project closure: closure is sealed")
	// ErrInvalidDisposition 表示处置结论与任务状态不匹配。
	ErrInvalidDisposition = errors.New("project closure: invalid disposition")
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

// ProjectClosureDisposition 管理项目关闭、任务处置与迁移。
type ProjectClosureDisposition struct {
}

// NewProjectClosureDisposition 创建项目关闭服务。
func NewProjectClosureDisposition() *ProjectClosureDisposition {
	return &ProjectClosureDisposition{}
}

// AddProject 登记一个活跃项目。
func (p *ProjectClosureDisposition) AddProject(projectID string) error {
	return errNotImplemented
}

// AddTask 向活跃项目新增任务。
func (p *ProjectClosureDisposition) AddTask(projectID, taskID, title string, dependencies []string) error {
	return errNotImplemented
}

// Tasks 返回项目下的任务清单。
func (p *ProjectClosureDisposition) Tasks(projectID string) []Task {
	return nil
}

// CreateClosure 为活跃项目创建关闭单。
func (p *ProjectClosureDisposition) CreateClosure(projectID string) (Closure, error) {
	return Closure{}, errNotImplemented
}

// DisposeTask 登记一条完成或取消的处置结论。
func (p *ProjectClosureDisposition) DisposeTask(closureID, taskID string, kind DispositionKind) error {
	return errNotImplemented
}

// MigrateTask 把任务迁移到承接项目，并生成新的任务标识。
func (p *ProjectClosureDisposition) MigrateTask(closureID, taskID, targetProjectID string) (MigratedTask, error) {
	return MigratedTask{}, errNotImplemented
}

// Validate 校验全部未完成任务是否都有处置结论。
func (p *ProjectClosureDisposition) Validate(closureID string) (ValidationReport, error) {
	return ValidationReport{}, errNotImplemented
}

// Seal 在处置完整时封存关闭单并写入不可变快照。
func (p *ProjectClosureDisposition) Seal(closureID string, at time.Time) (ClosureSnapshot, error) {
	return ClosureSnapshot{}, errNotImplemented
}

// Cancel 在封存前取消关闭，让项目回到活跃状态。
func (p *ProjectClosureDisposition) Cancel(closureID string) error {
	return errNotImplemented
}

// Closure 返回关闭单当前状态。
func (p *ProjectClosureDisposition) Closure(closureID string) (Closure, bool) {
	return Closure{}, false
}

// Dispositions 返回关闭单下的处置清单。
func (p *ProjectClosureDisposition) Dispositions(closureID string) []Disposition {
	return nil
}

// Snapshot 返回项目最近一次封存的快照。
func (p *ProjectClosureDisposition) Snapshot(projectID string) (ClosureSnapshot, bool) {
	return ClosureSnapshot{}, false
}

// ProjectStatus 返回项目当前状态。
func (p *ProjectClosureDisposition) ProjectStatus(projectID string) (ProjectStatus, bool) {
	return "", false
}
