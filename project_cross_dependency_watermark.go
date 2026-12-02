package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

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

const (
	snapshotVersion   = 1
	defaultMaxLag     = 20
	unlimitedCapacity = 1 << 30
	pairKeySeparator  = "\x00"
	invalidReasonJoin = " | "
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

// snapshotEnvelope is the versioned on-disk form of the whole module.
type snapshotEnvelope struct {
	Version  int              `json:"version"`
	Now      time.Time        `json:"now"`
	Config   WatermarkConfig  `json:"config"`
	Projects []ProjectState   `json:"projects"`
	Tasks    []TaskState      `json:"tasks"`
	Edges    []DependencyEdge `json:"edges"`
}

// ProjectCrossDependencyWatermark owns projects, tasks, cross-project edges
// and derived start watermarks.
type ProjectCrossDependencyWatermark struct {
	cfg WatermarkConfig
	now time.Time
	mu  sync.Mutex

	projects  map[string]ProjectState
	tasks     map[string]TaskState
	edges     map[string]DependencyEdge
	pairIndex map[string]string
}

// NewProjectCrossDependencyWatermark builds an empty module with the given limits.
func NewProjectCrossDependencyWatermark(cfg WatermarkConfig) *ProjectCrossDependencyWatermark {
	return &ProjectCrossDependencyWatermark{
		cfg:       cfg,
		projects:  make(map[string]ProjectState),
		tasks:     make(map[string]TaskState),
		edges:     make(map[string]DependencyEdge),
		pairIndex: make(map[string]string),
	}
}

// Config returns the limits the module was built with.
func (w *ProjectCrossDependencyWatermark) Config() WatermarkConfig {
	return w.cfg
}

// SetNow moves the module clock used for watermark comparison.
func (w *ProjectCrossDependencyWatermark) SetNow(now time.Time) {
	w.mu.Lock()
	w.now = now
	w.mu.Unlock()
}

func (w *ProjectCrossDependencyWatermark) clockNowLocked() time.Time {
	if w.now.IsZero() {
		return time.Now()
	}
	return w.now
}

func (w *ProjectCrossDependencyWatermark) projectCapacity() int {
	if w.cfg.MaxProjects > 0 {
		return w.cfg.MaxProjects
	}
	return unlimitedCapacity
}

func (w *ProjectCrossDependencyWatermark) taskCapacity() int {
	if w.cfg.MaxTasks > 0 {
		return w.cfg.MaxTasks
	}
	return unlimitedCapacity
}

func (w *ProjectCrossDependencyWatermark) edgeCapacity() int {
	if w.cfg.MaxEdges > 0 {
		return w.cfg.MaxEdges
	}
	return unlimitedCapacity
}

func (w *ProjectCrossDependencyWatermark) lagLimit() int {
	if w.cfg.MaxLagWorkdays > 0 {
		return w.cfg.MaxLagWorkdays
	}
	return defaultMaxLag
}

func normalizeIdentifier(value string) string {
	return strings.TrimSpace(value)
}

func dependencyPairKey(fromTaskID, toTaskID string) string {
	return fromTaskID + pairKeySeparator + toTaskID
}

// workdayReadyAt returns the midnight of the lag-th workday counted from the
// first workday strictly after the completion day. Lag zero lands on the
// completion day itself. Weekends are skipped (Monday-Friday workweek).
func workdayReadyAt(completion time.Time, lagWorkdays int) time.Time {
	location := completion.Location()
	readyDay := time.Date(
		completion.Year(), completion.Month(), completion.Day(),
		0, 0, 0, 0, location,
	)
	for remaining := lagWorkdays; remaining > 0; {
		readyDay = readyDay.AddDate(0, 0, 1)
		if weekday := readyDay.Weekday(); weekday != time.Saturday && weekday != time.Sunday {
			remaining--
		}
	}
	return readyDay
}

// effectiveIncomingLocked returns the non-revoked cross-project edges pointing
// at taskID, sorted by edge identifier for stable output. The caller must hold
// w.mu.
func (w *ProjectCrossDependencyWatermark) effectiveIncomingLocked(taskID string) []DependencyEdge {
	edges := make([]DependencyEdge, 0)
	for _, edge := range w.edges {
		if edge.ToTaskID != taskID || edge.State == EdgeRevoked {
			continue
		}
		if edge.FromProjectID == edge.ToProjectID {
			continue
		}
		edges = append(edges, edge)
	}
	sort.Slice(edges, func(i, j int) bool {
		return edges[i].ID < edges[j].ID
	})
	return edges
}

// deriveWatermarkLocked recomputes the watermark from every currently effective
// incoming edge. The caller must hold w.mu.
func (w *ProjectCrossDependencyWatermark) deriveWatermarkLocked(taskID string) (Watermark, bool) {
	if _, ok := w.tasks[taskID]; !ok {
		return Watermark{TaskID: taskID}, false
	}

	now := w.clockNowLocked()
	mark := Watermark{TaskID: taskID, RecomputedAt: now}
	edges := w.effectiveIncomingLocked(taskID)
	if len(edges) == 0 {
		// No incoming dependency means the task is already at its watermark.
		mark.Ready = true
		return mark, true
	}

	var latestReadyAt time.Time
	pending := make(map[string]struct{})
	for _, edge := range edges {
		predecessor := w.tasks[edge.FromTaskID]
		if predecessor.CompletionTime.IsZero() {
			pending[edge.FromTaskID] = struct{}{}
			continue
		}
		readyAt := workdayReadyAt(predecessor.CompletionTime, edge.LagWorkdays)
		if readyAt.After(latestReadyAt) {
			latestReadyAt = readyAt
		}
	}

	pendingTaskIDs := make([]string, 0, len(pending))
	for predecessorID := range pending {
		pendingTaskIDs = append(pendingTaskIDs, predecessorID)
	}
	sort.Strings(pendingTaskIDs)

	mark.PendingTaskIDs = pendingTaskIDs
	mark.ReadyAt = latestReadyAt
	mark.Ready = len(pendingTaskIDs) == 0 && !now.Before(latestReadyAt)
	return mark, true
}

// markDependencyInvalidLocked flags an already-started successor whose
// dependency basis has ceased to be valid. The flag and reason are retained as
// an audit trail and never roll the task state backwards. The caller holds w.mu.
func (w *ProjectCrossDependencyWatermark) markDependencyInvalidLocked(taskID, reason string) {
	task, ok := w.tasks[taskID]
	if !ok {
		return
	}
	if task.DependencyInvalid {
		if !strings.Contains(task.InvalidReason, reason) {
			task.InvalidReason = task.InvalidReason + invalidReasonJoin + reason
		}
	} else {
		task.DependencyInvalid = true
		task.InvalidReason = reason
	}
	w.tasks[taskID] = task
}

// RegisterProject adds one active project.
func (w *ProjectCrossDependencyWatermark) RegisterProject(projectID string) (ProjectState, error) {
	id := normalizeIdentifier(projectID)
	if id == "" {
		return ProjectState{}, ErrInvalidProject
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.projects[id]; exists {
		return ProjectState{}, ErrProjectExists
	}
	if len(w.projects) >= w.projectCapacity() {
		return ProjectState{}, ErrProjectLimit
	}

	project := ProjectState{ID: id, State: ProjectActive}
	w.projects[id] = project
	return project, nil
}

// ArchiveProject moves one project to the archived state.
func (w *ProjectCrossDependencyWatermark) ArchiveProject(projectID string) (ProjectState, error) {
	id := normalizeIdentifier(projectID)

	w.mu.Lock()
	defer w.mu.Unlock()

	project, ok := w.projects[id]
	if !ok {
		return ProjectState{}, ErrProjectNotFound
	}
	if project.State != ProjectArchived {
		project.State = ProjectArchived
		project.ArchivedAt = w.clockNowLocked()
		w.projects[id] = project
	}
	return project, nil
}

// RegisterTask adds one task to an active project.
func (w *ProjectCrossDependencyWatermark) RegisterTask(projectID, taskID string) (TaskState, error) {
	projectIDNormalized := normalizeIdentifier(projectID)
	taskIDNormalized := normalizeIdentifier(taskID)
	if taskIDNormalized == "" {
		return TaskState{}, ErrInvalidTask
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	project, ok := w.projects[projectIDNormalized]
	if !ok {
		return TaskState{}, ErrProjectNotFound
	}
	if project.State != ProjectActive {
		return TaskState{}, ErrProjectArchived
	}
	if _, exists := w.tasks[taskIDNormalized]; exists {
		return TaskState{}, ErrTaskExists
	}
	if len(w.tasks) >= w.taskCapacity() {
		return TaskState{}, ErrTaskLimit
	}

	task := TaskState{
		ID:        taskIDNormalized,
		ProjectID: projectIDNormalized,
		State:     TaskNotStarted,
	}
	w.tasks[taskIDNormalized] = task
	return task, nil
}

// CreateEdge adds one directed cross-project dependency with a workday lag.
func (w *ProjectCrossDependencyWatermark) CreateEdge(edgeID, fromTaskID, toTaskID string, lagWorkdays int) (DependencyEdge, error) {
	edgeIDNormalized := normalizeIdentifier(edgeID)
	fromID := normalizeIdentifier(fromTaskID)
	toID := normalizeIdentifier(toTaskID)

	if edgeIDNormalized == "" {
		return DependencyEdge{}, ErrInvalidEdge
	}
	if lagWorkdays < 0 || lagWorkdays > w.lagLimit() {
		return DependencyEdge{}, ErrLagRange
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	fromTask, ok := w.tasks[fromID]
	if !ok {
		return DependencyEdge{}, ErrTaskNotFound
	}
	toTask, ok := w.tasks[toID]
	if !ok {
		return DependencyEdge{}, ErrTaskNotFound
	}
	if fromID == toID {
		return DependencyEdge{}, ErrInvalidEdge
	}

	fromProject, ok := w.projects[fromTask.ProjectID]
	if !ok {
		return DependencyEdge{}, ErrProjectNotFound
	}
	toProject, ok := w.projects[toTask.ProjectID]
	if !ok {
		return DependencyEdge{}, ErrProjectNotFound
	}
	if fromProject.State != ProjectActive || toProject.State != ProjectActive {
		return DependencyEdge{}, ErrProjectArchived
	}
	if fromTask.ProjectID == toTask.ProjectID {
		return DependencyEdge{}, ErrInvalidEdge
	}

	if _, exists := w.edges[edgeIDNormalized]; exists {
		return DependencyEdge{}, ErrEdgeExists
	}
	if _, exists := w.pairIndex[dependencyPairKey(fromID, toID)]; exists {
		return DependencyEdge{}, ErrEdgeExists
	}
	if len(w.edges) >= w.edgeCapacity() {
		return DependencyEdge{}, ErrEdgeLimit
	}

	edge := DependencyEdge{
		ID:            edgeIDNormalized,
		FromTaskID:    fromID,
		ToTaskID:      toID,
		FromProjectID: fromTask.ProjectID,
		ToProjectID:   toTask.ProjectID,
		LagWorkdays:   lagWorkdays,
		State:         EdgeActive,
		CreatedAt:     w.clockNowLocked(),
	}
	w.edges[edge.ID] = edge
	w.pairIndex[dependencyPairKey(edge.FromTaskID, edge.ToTaskID)] = edge.ID
	return edge, nil
}

// RevokeEdge retires one edge and keeps it as a terminal record. Revoking an
// already revoked edge returns the same record and its first revocation time.
func (w *ProjectCrossDependencyWatermark) RevokeEdge(edgeID string) (DependencyEdge, error) {
	id := normalizeIdentifier(edgeID)

	w.mu.Lock()
	defer w.mu.Unlock()

	edge, ok := w.edges[id]
	if !ok {
		return DependencyEdge{}, ErrEdgeNotFound
	}
	if edge.State == EdgeRevoked {
		return edge, nil
	}

	now := w.clockNowLocked()
	edge.State = EdgeRevoked
	edge.RevokedAt = now
	w.edges[id] = edge

	if target, exists := w.tasks[edge.ToTaskID]; exists && target.State == TaskInProgress {
		reason := fmt.Sprintf(
			"edge %s (%s -> %s) was revoked at %s; its dependency basis is no longer effective",
			edge.ID, edge.FromTaskID, edge.ToTaskID, now.Format(time.RFC3339),
		)
		w.markDependencyInvalidLocked(edge.ToTaskID, reason)
	}
	return edge, nil
}

// CompleteTask records the first completion time of one task. Repeated
// completion returns the first stamp and never writes a second one.
func (w *ProjectCrossDependencyWatermark) CompleteTask(taskID string) (TaskState, error) {
	id := normalizeIdentifier(taskID)

	w.mu.Lock()
	defer w.mu.Unlock()

	task, ok := w.tasks[id]
	if !ok {
		return TaskState{}, ErrTaskNotFound
	}
	if !task.CompletionTime.IsZero() {
		return task, nil
	}

	task.State = TaskCompleted
	task.CompletionTime = w.clockNowLocked()
	w.tasks[id] = task
	return task, nil
}

// ReopenTask clears the completion stamp of a completed task and returns it to
// not-started. Not-started or in-progress tasks cannot be reopened. Started
// successors keep their progress but are flagged when their basis breaks.
func (w *ProjectCrossDependencyWatermark) ReopenTask(taskID string) (TaskState, error) {
	id := normalizeIdentifier(taskID)

	w.mu.Lock()
	defer w.mu.Unlock()

	task, ok := w.tasks[id]
	if !ok {
		return TaskState{}, ErrTaskNotFound
	}
	if task.State != TaskCompleted || task.CompletionTime.IsZero() {
		return TaskState{}, ErrTaskState
	}

	now := w.clockNowLocked()
	task.State = TaskNotStarted
	task.CompletionTime = time.Time{}
	w.tasks[id] = task

	for _, edge := range w.edges {
		if edge.FromTaskID != id || edge.State == EdgeRevoked {
			continue
		}
		target, exists := w.tasks[edge.ToTaskID]
		if !exists || target.State != TaskInProgress {
			continue
		}
		reason := fmt.Sprintf(
			"predecessor %s reopened at %s and its completion stamp was cleared; edge %s dependency basis is invalidated",
			id, now.Format(time.RFC3339), edge.ID,
		)
		w.markDependencyInvalidLocked(edge.ToTaskID, reason)
	}
	return task, nil
}

// StartTask moves one task into progress once its derived watermark is ready.
// Success marks every effective incoming edge consumed; the watermark remains
// replayable from the stored edges.
func (w *ProjectCrossDependencyWatermark) StartTask(taskID string) (TaskState, error) {
	id := normalizeIdentifier(taskID)

	w.mu.Lock()
	defer w.mu.Unlock()

	task, ok := w.tasks[id]
	if !ok {
		return TaskState{}, ErrTaskNotFound
	}
	if task.State == TaskCompleted {
		return TaskState{}, ErrTaskState
	}

	mark, _ := w.deriveWatermarkLocked(id)
	if !mark.Ready {
		return TaskState{}, ErrWatermarkNotReady
	}

	if task.State == TaskNotStarted {
		task.State = TaskInProgress
		w.tasks[id] = task
	}

	for _, edge := range w.effectiveIncomingLocked(id) {
		if edge.State != EdgeActive {
			continue
		}
		edge.State = EdgeConsumed
		w.edges[edge.ID] = edge
	}

	return w.tasks[id], nil
}

// Watermark derives the earliest start of one task from its effective incoming
// edges on every call; it is never a cached wake-up result.
func (w *ProjectCrossDependencyWatermark) Watermark(taskID string) (Watermark, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.deriveWatermarkLocked(normalizeIdentifier(taskID))
}

// BlockedReasons lists the unsatisfied incoming edges of one task together with
// the persistent dependency-invalidation marker.
func (w *ProjectCrossDependencyWatermark) BlockedReasons(taskID string) []BlockReason {
	id := normalizeIdentifier(taskID)

	w.mu.Lock()
	defer w.mu.Unlock()

	task, ok := w.tasks[id]
	if !ok {
		return nil
	}

	now := w.clockNowLocked()
	reasons := make([]BlockReason, 0)
	for _, edge := range w.effectiveIncomingLocked(id) {
		predecessor := w.tasks[edge.FromTaskID]
		if predecessor.CompletionTime.IsZero() {
			reasons = append(reasons, BlockReason{
				TaskID: edge.FromTaskID,
				Code:   BlockPredecessorIncomplete,
				Detail: fmt.Sprintf(
					"predecessor task %s of edge %s has no completion stamp",
					edge.FromTaskID, edge.ID,
				),
			})
			continue
		}

		readyAt := workdayReadyAt(predecessor.CompletionTime, edge.LagWorkdays)
		if now.Before(readyAt) {
			reasons = append(reasons, BlockReason{
				TaskID: edge.FromTaskID,
				Code:   BlockLagNotElapsed,
				Detail: fmt.Sprintf(
					"edge %s with lag %d workdays from completion %s reaches the watermark at %s",
					edge.ID, edge.LagWorkdays,
					predecessor.CompletionTime.Format(time.RFC3339),
					readyAt.Format(time.RFC3339),
				),
				ReadyAt: readyAt,
			})
		}
	}

	if task.DependencyInvalid {
		reasons = append(reasons, BlockReason{
			TaskID: id,
			Code:   BlockDependencyInvalidated,
			Detail: task.InvalidReason,
		})
	}
	return reasons
}

// IncomingExternalEdges lists the non-revoked cross-project incoming edges of a
// task, including consumed ones, ordered stably by edge identifier.
func (w *ProjectCrossDependencyWatermark) IncomingExternalEdges(taskID string) []DependencyEdge {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.effectiveIncomingLocked(normalizeIdentifier(taskID))
}

// TaskStateOf returns one task record.
func (w *ProjectCrossDependencyWatermark) TaskStateOf(taskID string) (TaskState, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	task, ok := w.tasks[normalizeIdentifier(taskID)]
	return task, ok
}

// ProjectStateOf returns one project record.
func (w *ProjectCrossDependencyWatermark) ProjectStateOf(projectID string) (ProjectState, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	project, ok := w.projects[normalizeIdentifier(projectID)]
	return project, ok
}

// Snapshot exports projects, tasks, completion stamps and edges as one
// versioned JSON payload.
func (w *ProjectCrossDependencyWatermark) Snapshot() ([]byte, error) {
	w.mu.Lock()
	envelope := snapshotEnvelope{
		Version:  snapshotVersion,
		Now:      w.clockNowLocked(),
		Config:   w.cfg,
		Projects: make([]ProjectState, 0, len(w.projects)),
		Tasks:    make([]TaskState, 0, len(w.tasks)),
		Edges:    make([]DependencyEdge, 0, len(w.edges)),
	}
	for _, project := range w.projects {
		envelope.Projects = append(envelope.Projects, project)
	}
	for _, task := range w.tasks {
		envelope.Tasks = append(envelope.Tasks, task)
	}
	for _, edge := range w.edges {
		envelope.Edges = append(envelope.Edges, edge)
	}
	w.mu.Unlock()

	sort.Slice(envelope.Projects, func(i, j int) bool { return envelope.Projects[i].ID < envelope.Projects[j].ID })
	sort.Slice(envelope.Tasks, func(i, j int) bool { return envelope.Tasks[i].ID < envelope.Tasks[j].ID })
	sort.Slice(envelope.Edges, func(i, j int) bool { return envelope.Edges[i].ID < envelope.Edges[j].ID })

	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("marshal dependency snapshot: %w", err)
	}
	return data, nil
}

// Restore loads a snapshot atomically: the payload is fully decoded and
// validated before any live state is replaced, so a corrupt payload leaves the
// module unchanged and reports ErrBadSnapshot.
func (w *ProjectCrossDependencyWatermark) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if err := validateSnapshotEnvelope(&envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	projects := make(map[string]ProjectState, len(envelope.Projects))
	for _, project := range envelope.Projects {
		projects[project.ID] = project
	}
	tasks := make(map[string]TaskState, len(envelope.Tasks))
	for _, task := range envelope.Tasks {
		tasks[task.ID] = task
	}
	edges := make(map[string]DependencyEdge, len(envelope.Edges))
	pairIndex := make(map[string]string, len(envelope.Edges))
	for _, edge := range envelope.Edges {
		edges[edge.ID] = edge
		pairIndex[dependencyPairKey(edge.FromTaskID, edge.ToTaskID)] = edge.ID
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.projects = projects
	w.tasks = tasks
	w.edges = edges
	w.pairIndex = pairIndex
	w.cfg = envelope.Config
	w.now = envelope.Now
	return nil
}

func validateSnapshotEnvelope(envelope *snapshotEnvelope) error {
	if envelope.Version != snapshotVersion {
		return fmt.Errorf("unsupported snapshot version %d", envelope.Version)
	}

	projectIDs := make(map[string]struct{}, len(envelope.Projects))
	for _, project := range envelope.Projects {
		if normalizeIdentifier(project.ID) == "" {
			return errors.New("project with empty identifier")
		}
		if _, duplicate := projectIDs[project.ID]; duplicate {
			return fmt.Errorf("duplicate project %q", project.ID)
		}
		projectIDs[project.ID] = struct{}{}
		if project.State != ProjectActive && project.State != ProjectArchived {
			return fmt.Errorf("project %q has invalid state %q", project.ID, project.State)
		}
	}

	taskIDs := make(map[string]struct{}, len(envelope.Tasks))
	tasksByID := make(map[string]TaskState, len(envelope.Tasks))
	for _, task := range envelope.Tasks {
		if normalizeIdentifier(task.ID) == "" {
			return errors.New("task with empty identifier")
		}
		if _, duplicate := taskIDs[task.ID]; duplicate {
			return fmt.Errorf("duplicate task %q", task.ID)
		}
		taskIDs[task.ID] = struct{}{}
		tasksByID[task.ID] = task
		if _, exists := projectIDs[task.ProjectID]; !exists {
			return fmt.Errorf("task %q references missing project %q", task.ID, task.ProjectID)
		}
		switch task.State {
		case TaskNotStarted, TaskInProgress, TaskCompleted:
		default:
			return fmt.Errorf("task %q has invalid state %q", task.ID, task.State)
		}
	}

	edgeIDs := make(map[string]struct{}, len(envelope.Edges))
	pairs := make(map[string]string, len(envelope.Edges))
	for _, edge := range envelope.Edges {
		if normalizeIdentifier(edge.ID) == "" {
			return errors.New("edge with empty identifier")
		}
		if _, duplicate := edgeIDs[edge.ID]; duplicate {
			return fmt.Errorf("duplicate edge %q", edge.ID)
		}
		edgeIDs[edge.ID] = struct{}{}

		fromTask, exists := tasksByID[edge.FromTaskID]
		if !exists {
			return fmt.Errorf("edge %q references missing from-task %q", edge.ID, edge.FromTaskID)
		}
		toTask, exists := tasksByID[edge.ToTaskID]
		if !exists {
			return fmt.Errorf("edge %q references missing to-task %q", edge.ID, edge.ToTaskID)
		}
		if fromTask.ProjectID == toTask.ProjectID {
			return fmt.Errorf("edge %q is not cross-project", edge.ID)
		}
		if edge.FromProjectID != fromTask.ProjectID || edge.ToProjectID != toTask.ProjectID {
			return fmt.Errorf("edge %q project references do not match its tasks", edge.ID)
		}
		if edge.LagWorkdays < 0 || edge.LagWorkdays > defaultMaxLag {
			return fmt.Errorf("edge %q lag %d outside 0..%d", edge.ID, edge.LagWorkdays, defaultMaxLag)
		}
		switch edge.State {
		case EdgeActive, EdgeConsumed, EdgeRevoked:
		default:
			return fmt.Errorf("edge %q has invalid state %q", edge.ID, edge.State)
		}

		pairKey := dependencyPairKey(edge.FromTaskID, edge.ToTaskID)
		if previousEdgeID, duplicate := pairs[pairKey]; duplicate {
			return fmt.Errorf("same-direction pair appears on edges %q and %q", previousEdgeID, edge.ID)
		}
		pairs[pairKey] = edge.ID
	}
	return nil
}
