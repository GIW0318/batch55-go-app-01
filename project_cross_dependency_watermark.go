package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidProject    = errors.New("invalid project")
	ErrProjectExists     = errors.New("project already exists")
	ErrProjectNotFound   = errors.New("project not found")
	ErrProjectArchived   = errors.New("project archived")
	ErrProjectLimit      = errors.New("project limit reached")
	ErrInvalidTask       = errors.New("invalid task")
	ErrTaskExists        = errors.New("task already exists")
	ErrTaskNotFound      = errors.New("task not found")
	ErrTaskState         = errors.New("task state conflict")
	ErrTaskLimit         = errors.New("task limit reached")
	ErrInvalidEdge       = errors.New("invalid dependency edge")
	ErrEdgeExists        = errors.New("dependency edge already exists")
	ErrEdgeNotFound      = errors.New("dependency edge not found")
	ErrEdgeState         = errors.New("dependency edge state conflict")
	ErrLagRange          = errors.New("lag outside workday range")
	ErrEdgeLimit         = errors.New("dependency edge limit reached")
	ErrWatermarkNotReady = errors.New("task watermark not reached")
	ErrBadSnapshot       = errors.New("malformed dependency snapshot")
)

// Project states.
const (
	ProjectActive   = "active"
	ProjectArchived = "archived"
)

// Task states.
const (
	TaskNotStarted = "not_started"
	TaskInProgress = "in_progress"
	TaskCompleted  = "completed"
)

// Dependency edge states.
const (
	EdgeActive   = "active"
	EdgeConsumed = "consumed"
	EdgeRevoked  = "revoked"
)

// Block reason codes.
const (
	BlockPredecessorIncomplete = "predecessor_incomplete"
	BlockLagNotElapsed         = "lag_not_elapsed"
	BlockDependencyInvalidated = "dependency_invalidated"
)

// WatermarkConfig carries the hard limits of the module.
type WatermarkConfig struct {
	MaxProjects    int
	MaxTasks       int
	MaxEdges       int
	MaxLagWorkdays int
}

// ProjectState is one project and its active or archived state.
type ProjectState struct {
	ID         string
	State      string
	ArchivedAt time.Time
}

// TaskState is one task and its completion or invalidation bookkeeping.
type TaskState struct {
	ID                string
	ProjectID         string
	State             string
	CompletionTime    time.Time
	DependencyInvalid bool
	InvalidReason     string
}

// DependencyEdge is one directed cross-project dependency.
type DependencyEdge struct {
	ID            string
	FromTaskID    string
	ToTaskID      string
	FromProjectID string
	ToProjectID   string
	LagWorkdays   int
	State         string
	CreatedAt     time.Time
	RevokedAt     time.Time
}

// Watermark is the derived earliest start of one task.
type Watermark struct {
	TaskID         string
	Ready          bool
	ReadyAt        time.Time
	PendingTaskIDs []string
	RecomputedAt   time.Time
}

// BlockReason explains why one task cannot move forward.
type BlockReason struct {
	TaskID  string
	Code    string
	Detail  string
	ReadyAt time.Time
}

// ProjectCrossDependencyWatermark owns projects, tasks, cross-project edges
// and derived start watermarks.
type ProjectCrossDependencyWatermark struct {
	cfg WatermarkConfig
	now time.Time
	mu  sync.Mutex
}

// NewProjectCrossDependencyWatermark builds an empty module with the given limits.
func NewProjectCrossDependencyWatermark(cfg WatermarkConfig) *ProjectCrossDependencyWatermark {
	return &ProjectCrossDependencyWatermark{cfg: cfg}
}

// Config returns the limits the module was built with.
func (w *ProjectCrossDependencyWatermark) Config() WatermarkConfig {
	return w.cfg
}

// SetNow moves the module clock used for watermark comparison.
func (w *ProjectCrossDependencyWatermark) SetNow(now time.Time) {
	w.now = now
}

// RegisterProject adds one active project.
func (w *ProjectCrossDependencyWatermark) RegisterProject(projectID string) (ProjectState, error) {
	return ProjectState{}, errNotImplemented
}

// ArchiveProject moves one project to the archived state.
func (w *ProjectCrossDependencyWatermark) ArchiveProject(projectID string) (ProjectState, error) {
	return ProjectState{}, errNotImplemented
}

// RegisterTask adds one task to an active project.
func (w *ProjectCrossDependencyWatermark) RegisterTask(projectID, taskID string) (TaskState, error) {
	return TaskState{}, errNotImplemented
}

// CreateEdge adds one directed cross-project dependency with a workday lag.
func (w *ProjectCrossDependencyWatermark) CreateEdge(edgeID, fromTaskID, toTaskID string, lagWorkdays int) (DependencyEdge, error) {
	return DependencyEdge{}, errNotImplemented
}

// RevokeEdge retires one edge and keeps it as a terminal record.
func (w *ProjectCrossDependencyWatermark) RevokeEdge(edgeID string) (DependencyEdge, error) {
	return DependencyEdge{}, errNotImplemented
}

// CompleteTask records the first completion time of one task.
func (w *ProjectCrossDependencyWatermark) CompleteTask(taskID string) (TaskState, error) {
	return TaskState{}, errNotImplemented
}

// ReopenTask clears the completion stamp and invalidates started successors.
func (w *ProjectCrossDependencyWatermark) ReopenTask(taskID string) (TaskState, error) {
	return TaskState{}, errNotImplemented
}

// StartTask moves one task into progress once its watermark is reached.
func (w *ProjectCrossDependencyWatermark) StartTask(taskID string) (TaskState, error) {
	return TaskState{}, errNotImplemented
}

// Watermark derives the earliest start of one task from its incoming edges.
func (w *ProjectCrossDependencyWatermark) Watermark(taskID string) (Watermark, bool) {
	return Watermark{}, false
}

// BlockedReasons lists the unsatisfied incoming edges of one task.
func (w *ProjectCrossDependencyWatermark) BlockedReasons(taskID string) []BlockReason {
	return nil
}

// IncomingExternalEdges lists effective edges from other projects into a task.
func (w *ProjectCrossDependencyWatermark) IncomingExternalEdges(taskID string) []DependencyEdge {
	return nil
}

// TaskStateOf returns one task record.
func (w *ProjectCrossDependencyWatermark) TaskStateOf(taskID string) (TaskState, bool) {
	return TaskState{}, false
}

// ProjectStateOf returns one project record.
func (w *ProjectCrossDependencyWatermark) ProjectStateOf(projectID string) (ProjectState, bool) {
	return ProjectState{}, false
}

// Snapshot exports projects, tasks, completion stamps and edges.
func (w *ProjectCrossDependencyWatermark) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a snapshot atomically.
func (w *ProjectCrossDependencyWatermark) Restore(data []byte) error {
	return errNotImplemented
}
