package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrTaskNotFound     = errors.New("task not found")
	ErrBatchNotFound    = errors.New("batch not found")
	ErrBatchTooLarge    = errors.New("batch exceeds task limit")
	ErrBatchState       = errors.New("batch state conflict")
	ErrInvalidDate      = errors.New("invalid date")
	ErrInvalidBatchSpec = errors.New("invalid batch specification")
	ErrRevisionNotFound = errors.New("schedule revision not found")
	ErrBadSnapshot      = errors.New("malformed rescheduler snapshot")
)

// MaxBatchTasks is the hard upper bound of tasks in one reschedule batch.
const MaxBatchTasks = 1000

// DateLayout is the calendar date format used by schedule inputs and outputs.
const DateLayout = "2006-01-02"

// Dependency is one predecessor edge with a lag measured in workdays.
type Dependency struct {
	TaskID      string
	LagWorkdays int
}

// Task is one project task with its calendar dates and predecessors.
type Task struct {
	ProjectID string
	TaskID    string
	Start     string
	End       string
	Deps      []Dependency
}

// BatchSpec freezes the input of one bulk reschedule.
type BatchSpec struct {
	ProjectID     string
	TaskIDs       []string
	Anchors       []string
	ShiftWorkdays int
}

// BatchState is the lifecycle state of one reschedule batch.
type BatchState int

const (
	BatchDraft BatchState = iota
	BatchPrechecked
	BatchApplied
	BatchAborted
)

// Conflict reports one task that blocks a batch.
type Conflict struct {
	TaskID string
	Reason string
}

// PrecheckReport is the frozen result of a batch precheck.
type PrecheckReport struct {
	BatchID   string
	OK        bool
	Conflicts []Conflict
}

// ApplyResult reports the revisions produced by one batch application.
type ApplyResult struct {
	BatchID      string
	FromRevision int
	ToRevision   int
	MovedTasks   []string
	Applied      bool
}

// Schedule is one read-only revision of a task schedule.
type Schedule struct {
	ProjectID string
	TaskID    string
	Revision  int
	Start     string
	End       string
	Anchor    bool
}

// ProjectBulkRescheduler owns project tasks, their schedule revisions and
// reschedule batches.
type ProjectBulkRescheduler struct {
	holidays []string
}

// NewProjectBulkRescheduler creates a rescheduler that skips weekends and the
// supplied holiday dates.
func NewProjectBulkRescheduler(holidays []string) *ProjectBulkRescheduler {
	return &ProjectBulkRescheduler{}
}

// SetProjectStart records the earliest allowed date of a project.
func (r *ProjectBulkRescheduler) SetProjectStart(projectID, start string) error {
	return errNotImplemented
}

// AddTask registers a task or replaces its current schedule.
func (r *ProjectBulkRescheduler) AddTask(task Task) error {
	return errNotImplemented
}

// CreateBatch freezes the affected subgraph, anchors and shift of a batch.
func (r *ProjectBulkRescheduler) CreateBatch(batchID string, spec BatchSpec) error {
	return errNotImplemented
}

// Precheck evaluates the frozen batch and stores its conflict report.
func (r *ProjectBulkRescheduler) Precheck(batchID string) (PrecheckReport, error) {
	return PrecheckReport{}, errNotImplemented
}

// Apply writes the new schedule revisions of a prechecked batch atomically.
func (r *ProjectBulkRescheduler) Apply(batchID string) (ApplyResult, error) {
	return ApplyResult{}, errNotImplemented
}

// AbortBatch stops a batch before it is applied.
func (r *ProjectBulkRescheduler) AbortBatch(batchID string) error {
	return errNotImplemented
}

// BatchState returns the lifecycle state of one batch.
func (r *ProjectBulkRescheduler) BatchState(batchID string) (BatchState, error) {
	return BatchDraft, errNotImplemented
}

// TaskSchedule returns one immutable revision of a task schedule.
func (r *ProjectBulkRescheduler) TaskSchedule(projectID, taskID string, revision int) (Schedule, error) {
	return Schedule{}, errNotImplemented
}

// CurrentRevision returns the revision currently in force for a task.
func (r *ProjectBulkRescheduler) CurrentRevision(projectID, taskID string) (int, error) {
	return 0, errNotImplemented
}

// ExportSnapshot serializes all tasks, revisions and batches.
func (r *ProjectBulkRescheduler) ExportSnapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreSnapshot replaces all state with a previously exported snapshot.
func (r *ProjectBulkRescheduler) RestoreSnapshot(data []byte) error {
	return errNotImplemented
}
