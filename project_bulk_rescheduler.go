package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
	"time"
)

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

const (
	MaxBatchTasks   = 1000
	DateLayout      = "2006-01-02"
	snapshotFormat  = "gsb/batch55-go-app-project-05/snapshot"
	snapshotVersion = 1
)

type Dependency struct {
	TaskID      string
	LagWorkdays int
}

type Task struct {
	ProjectID string
	TaskID    string
	Start     string
	End       string
	Deps      []Dependency
}

type BatchSpec struct {
	ProjectID     string
	TaskIDs       []string
	Anchors       []string
	ShiftWorkdays int
}

type BatchState int

const (
	BatchDraft BatchState = iota
	BatchPrechecked
	BatchApplied
	BatchAborted
)

type Conflict struct {
	TaskID string
	Reason string
}

type PrecheckReport struct {
	BatchID   string
	OK        bool
	Conflicts []Conflict
}

type ApplyResult struct {
	BatchID      string
	FromRevision int
	ToRevision   int
	MovedTasks   []string
	Applied      bool
}

type Schedule struct {
	ProjectID string
	TaskID    string
	Revision  int
	Start     string
	End       string
	Anchor    bool
}

type workCalendar struct {
	holidays map[string]struct{}
}

type taskRecord struct {
	ProjectID string `json:"projectID"`
	TaskID    string `json:"taskID"`
	Revisions []Task `json:"revisions"`
}

type plannedSchedule struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type frozenEdge struct {
	PredecessorProjectID string `json:"predecessorProjectID"`
	PredecessorTaskID    string `json:"predecessorTaskID"`
	SuccessorTaskID      string `json:"successorTaskID"`
	LagWorkdays          int    `json:"lagWorkdays"`
	CrossProject         bool   `json:"crossProject"`
}

type batchRecord struct {
	ID                        string                     `json:"id"`
	Spec                      BatchSpec                  `json:"spec"`
	State                     BatchState                 `json:"state"`
	Report                    PrecheckReport             `json:"report"`
	Result                    *ApplyResult               `json:"result,omitempty"`
	AffectedIDs               []string                   `json:"affectedIDs"`
	FrozenTasks               map[string]Task            `json:"frozenTasks"`
	FrozenRevisions           map[string]int             `json:"frozenRevisions"`
	FrozenEdges               []frozenEdge               `json:"frozenEdges"`
	FrozenEndpointTasks       map[string]Task            `json:"frozenEndpointTasks,omitempty"`
	FrozenDependencyRevisions map[string]int             `json:"frozenDependencyRevisions,omitempty"`
	Plan                      map[string]plannedSchedule `json:"plan,omitempty"`
}

type snapshotEnvelope struct {
	Format        string            `json:"format"`
	Version       int               `json:"version"`
	Holidays      []string          `json:"holidays"`
	ProjectStarts map[string]string `json:"projectStarts"`
	Tasks         []*taskRecord     `json:"tasks"`
	Batches       []*batchRecord    `json:"batches"`
}

type ProjectBulkRescheduler struct {
	mu            sync.Mutex
	calendar      *workCalendar
	projectStarts map[string]string
	tasks         map[string]*taskRecord
	batches       map[string]*batchRecord
}

func NewProjectBulkRescheduler(holidays []string) *ProjectBulkRescheduler {
	return &ProjectBulkRescheduler{
		calendar:      newWorkCalendar(holidays),
		projectStarts: make(map[string]string),
		tasks:         make(map[string]*taskRecord),
		batches:       make(map[string]*batchRecord),
	}
}

func newWorkCalendar(holidays []string) *workCalendar {
	calendar := &workCalendar{holidays: make(map[string]struct{}, len(holidays))}
	for _, holiday := range holidays {
		calendar.holidays[holiday] = struct{}{}
	}
	return calendar
}

func parseDate(value string) (time.Time, error) {
	day, err := time.Parse(DateLayout, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: %q: %v", ErrInvalidDate, value, err)
	}
	return day, nil
}

func (calendar *workCalendar) isWorkday(day time.Time) bool {
	if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
		return false
	}
	_, holiday := calendar.holidays[day.Format(DateLayout)]
	return !holiday
}

func (calendar *workCalendar) shiftDate(value string, shift int) (string, error) {
	day, err := parseDate(value)
	if err != nil {
		return "", err
	}
	if shift == 0 {
		return value, nil
	}
	direction := 1
	remaining := shift
	if shift < 0 {
		direction = -1
		remaining = -shift
	}
	for remaining > 0 {
		day = day.AddDate(0, 0, direction)
		if calendar.isWorkday(day) {
			remaining--
		}
	}
	return day.Format(DateLayout), nil
}

func workdaysBetweenExclusive(calendar *workCalendar, predecessorEnd, successorStart string) (int, error) {
	endDay, err := parseDate(predecessorEnd)
	if err != nil {
		return 0, err
	}
	startDay, err := parseDate(successorStart)
	if err != nil {
		return 0, err
	}
	if startDay.Before(endDay) {
		return 0, fmt.Errorf("dependency interval ends before it starts: %s..%s", predecessorEnd, successorStart)
	}
	count := 0
	for day := endDay.AddDate(0, 0, 1); day.Before(startDay); day = day.AddDate(0, 0, 1) {
		if calendar.isWorkday(day) {
			count++
		}
	}
	return count, nil
}

func taskKey(projectID, taskID string) string {
	return projectID + "\x00" + taskID
}

func cloneTask(task Task) Task {
	task.Deps = append([]Dependency(nil), task.Deps...)
	return task
}

func cloneReport(report PrecheckReport) PrecheckReport {
	report.Conflicts = append([]Conflict(nil), report.Conflicts...)
	return report
}

func cloneApplyResult(result ApplyResult) ApplyResult {
	result.MovedTasks = append([]string(nil), result.MovedTasks...)
	return result
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (record *taskRecord) currentTask() Task {
	return record.Revisions[len(record.Revisions)-1]
}

func (record *taskRecord) currentRevision() int {
	return len(record.Revisions)
}

func (r *ProjectBulkRescheduler) SetProjectStart(projectID, start string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if projectID == "" {
		return fmt.Errorf("%w: projectID is empty", ErrInvalidBatchSpec)
	}
	day, err := parseDate(start)
	if err != nil {
		return err
	}
	r.projectStarts[projectID] = day.Format(DateLayout)
	return nil
}

func (r *ProjectBulkRescheduler) AddTask(task Task) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if task.ProjectID == "" {
		return fmt.Errorf("%w: projectID is empty", ErrInvalidBatchSpec)
	}
	if task.TaskID == "" {
		return fmt.Errorf("%w: taskID is empty", ErrInvalidBatchSpec)
	}
	start, err := parseDate(task.Start)
	if err != nil {
		return err
	}
	end, err := parseDate(task.End)
	if err != nil {
		return err
	}
	if end.Before(start) {
		return fmt.Errorf("%w: task %s/%s ends before it starts", ErrInvalidDate, task.ProjectID, task.TaskID)
	}
	if projectStart, ok := r.projectStarts[task.ProjectID]; ok {
		earliest, err := parseDate(projectStart)
		if err == nil && start.Before(earliest) {
			return fmt.Errorf("%w: task %s/%s starts %s before project start %s", ErrInvalidDate, task.ProjectID, task.TaskID, task.Start, projectStart)
		}
	}
	for _, dependency := range task.Deps {
		if dependency.TaskID == "" {
			return fmt.Errorf("%w: dependency taskID is empty for %s/%s", ErrInvalidBatchSpec, task.ProjectID, task.TaskID)
		}
		if dependency.LagWorkdays < 0 {
			return fmt.Errorf("%w: dependency lag for %s/%s is negative", ErrInvalidBatchSpec, task.ProjectID, task.TaskID)
		}
	}

	copied := cloneTask(task)
	key := taskKey(task.ProjectID, task.TaskID)
	if record, ok := r.tasks[key]; ok {
		record.Revisions = append(record.Revisions, copied)
		return nil
	}
	r.tasks[key] = &taskRecord{
		ProjectID: task.ProjectID,
		TaskID:    task.TaskID,
		Revisions: []Task{copied},
	}
	return nil
}

func (r *ProjectBulkRescheduler) resolveDependencyLocked(projectID, taskID string) (*taskRecord, string, bool) {
	if record, ok := r.tasks[taskKey(projectID, taskID)]; ok {
		return record, projectID, true
	}
	matches := make([]*taskRecord, 0)
	for _, record := range r.tasks {
		if record.TaskID == taskID {
			matches = append(matches, record)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		return matches[i].ProjectID < matches[j].ProjectID
	})
	if len(matches) == 1 {
		return matches[0], matches[0].ProjectID, true
	}
	return nil, "", false
}

func (r *ProjectBulkRescheduler) CreateBatch(batchID string, spec BatchSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if batchID == "" {
		return fmt.Errorf("%w: batchID is empty", ErrInvalidBatchSpec)
	}
	if spec.ProjectID == "" {
		return fmt.Errorf("%w: projectID is empty", ErrInvalidBatchSpec)
	}
	if len(spec.TaskIDs) == 0 {
		return fmt.Errorf("%w: TaskIDs is empty", ErrInvalidBatchSpec)
	}
	if len(spec.TaskIDs) > MaxBatchTasks {
		return fmt.Errorf("%w: %d tasks exceed maximum %d", ErrBatchTooLarge, len(spec.TaskIDs), MaxBatchTasks)
	}
	if _, exists := r.batches[batchID]; exists {
		return fmt.Errorf("%w: batch %q already exists", ErrInvalidBatchSpec, batchID)
	}

	projectTasks := make(map[string]*taskRecord)
	for _, record := range r.tasks {
		if record.ProjectID == spec.ProjectID {
			projectTasks[record.TaskID] = record
		}
	}

	seenTaskIDs := make(map[string]struct{}, len(spec.TaskIDs))
	for _, taskID := range spec.TaskIDs {
		if taskID == "" {
			return fmt.Errorf("%w: batch %q contains an empty taskID", ErrInvalidBatchSpec, batchID)
		}
		if _, ok := projectTasks[taskID]; !ok {
			return fmt.Errorf("%w: %s/%s", ErrTaskNotFound, spec.ProjectID, taskID)
		}
		if _, duplicated := seenTaskIDs[taskID]; duplicated {
			return fmt.Errorf("%w: duplicate task %q in batch %q", ErrInvalidBatchSpec, taskID, batchID)
		}
		seenTaskIDs[taskID] = struct{}{}
	}
	for _, anchorID := range spec.Anchors {
		if anchorID == "" {
			return fmt.Errorf("%w: batch %q contains an empty anchorID", ErrInvalidBatchSpec, batchID)
		}
		if _, ok := projectTasks[anchorID]; !ok {
			return fmt.Errorf("%w: anchor %s/%s", ErrTaskNotFound, spec.ProjectID, anchorID)
		}
	}

	successors := make(map[string][]string)
	for _, record := range projectTasks {
		current := record.currentTask()
		for _, dependency := range current.Deps {
			if _, sameProject := projectTasks[dependency.TaskID]; sameProject {
				successors[dependency.TaskID] = append(successors[dependency.TaskID], record.TaskID)
			}
		}
	}
	for predecessorID, values := range successors {
		sort.Strings(values)
		successors[predecessorID] = values
	}

	affectedSet := make(map[string]struct{})
	affectedIDs := make([]string, 0, len(spec.TaskIDs))
	queue := append([]string(nil), spec.TaskIDs...)
	for len(queue) > 0 {
		taskID := queue[0]
		queue = queue[1:]
		if _, seen := affectedSet[taskID]; seen {
			continue
		}
		if _, exists := projectTasks[taskID]; !exists {
			return fmt.Errorf("%w: %s/%s", ErrTaskNotFound, spec.ProjectID, taskID)
		}
		affectedSet[taskID] = struct{}{}
		affectedIDs = append(affectedIDs, taskID)
		queue = append(queue, successors[taskID]...)
	}

	frozenTasks := make(map[string]Task, len(affectedIDs)+len(spec.Anchors))
	frozenRevisions := make(map[string]int, len(affectedIDs)+len(spec.Anchors))
	for _, taskID := range affectedIDs {
		record := projectTasks[taskID]
		frozenTasks[taskID] = cloneTask(record.currentTask())
		frozenRevisions[taskID] = record.currentRevision()
	}
	for _, anchorID := range spec.Anchors {
		if _, captured := frozenTasks[anchorID]; captured {
			continue
		}
		record := projectTasks[anchorID]
		frozenTasks[anchorID] = cloneTask(record.currentTask())
		frozenRevisions[anchorID] = record.currentRevision()
	}

	frozenEdges := make([]frozenEdge, 0)
	frozenEndpointTasks := make(map[string]Task)
	frozenDependencyRevisions := make(map[string]int)
	for _, successorID := range affectedIDs {
		successor := frozenTasks[successorID]
		for _, dependency := range successor.Deps {
			edge := frozenEdge{
				SuccessorTaskID:   successorID,
				PredecessorTaskID: dependency.TaskID,
				LagWorkdays:       dependency.LagWorkdays,
			}
			predecessor, predecessorProject, found := r.resolveDependencyLocked(spec.ProjectID, dependency.TaskID)
			if !found {
				frozenEdges = append(frozenEdges, edge)
				continue
			}
			edge.PredecessorProjectID = predecessorProject
			edge.CrossProject = predecessorProject != spec.ProjectID
			endpointKey := taskKey(predecessorProject, dependency.TaskID)
			_, capturedInProject := frozenTasks[dependency.TaskID]
			if !(predecessorProject == spec.ProjectID && capturedInProject) {
				if _, exists := frozenEndpointTasks[endpointKey]; !exists {
					frozenEndpointTasks[endpointKey] = cloneTask(predecessor.currentTask())
					frozenDependencyRevisions[endpointKey] = predecessor.currentRevision()
				}
			}
			frozenEdges = append(frozenEdges, edge)
		}
	}

	frozenSpec := BatchSpec{
		ProjectID:     spec.ProjectID,
		TaskIDs:       append([]string(nil), spec.TaskIDs...),
		Anchors:       append([]string(nil), spec.Anchors...),
		ShiftWorkdays: spec.ShiftWorkdays,
	}
	r.batches[batchID] = &batchRecord{
		ID:                        batchID,
		Spec:                      frozenSpec,
		State:                     BatchDraft,
		Report:                    PrecheckReport{BatchID: batchID, Conflicts: []Conflict{}},
		AffectedIDs:               affectedIDs,
		FrozenTasks:               frozenTasks,
		FrozenRevisions:           frozenRevisions,
		FrozenEdges:               frozenEdges,
		FrozenEndpointTasks:       frozenEndpointTasks,
		FrozenDependencyRevisions: frozenDependencyRevisions,
	}
	return nil
}

func (r *ProjectBulkRescheduler) evaluateLocked(batch *batchRecord) (PrecheckReport, map[string]plannedSchedule) {
	conflicts := make([]Conflict, 0)
	addConflict := func(taskID, reason string) {
		conflicts = append(conflicts, Conflict{TaskID: taskID, Reason: reason})
	}

	anchorSet := make(map[string]struct{}, len(batch.Spec.Anchors))
	for _, anchorID := range batch.Spec.Anchors {
		anchorSet[anchorID] = struct{}{}
	}
	blockedAnchors := make(map[string]struct{})

	for _, taskID := range sortedKeys(batch.FrozenTasks) {
		record, exists := r.tasks[taskKey(batch.Spec.ProjectID, taskID)]
		if !exists {
			addConflict(taskID, "frozen task no longer exists in the current schedule state")
			continue
		}
		frozen := batch.FrozenTasks[taskID]
		current := record.currentTask()
		if record.currentRevision() != batch.FrozenRevisions[taskID] || !reflect.DeepEqual(current, frozen) {
			addConflict(taskID, fmt.Sprintf("task version changed after batch %s was frozen", batch.ID))
		}
	}
	for endpointKey, frozen := range batch.FrozenEndpointTasks {
		record, exists := r.tasks[endpointKey]
		if !exists {
			addConflict(frozen.TaskID, "frozen dependency task no longer exists in the current schedule state")
			continue
		}
		current := record.currentTask()
		if record.currentRevision() != batch.FrozenDependencyRevisions[endpointKey] || !reflect.DeepEqual(current, frozen) {
			addConflict(frozen.TaskID, fmt.Sprintf("dependency task version changed after batch %s was frozen", batch.ID))
		}
	}

	if batch.Spec.ShiftWorkdays != 0 {
		for _, taskID := range batch.AffectedIDs {
			if _, anchored := anchorSet[taskID]; anchored {
				blockedAnchors[taskID] = struct{}{}
				addConflict(taskID, "anchor is inside the shifted dependency subgraph and must remain fixed while the connected lag cannot be preserved")
			}
		}
	}

	plans := make(map[string]plannedSchedule, len(batch.AffectedIDs))
	var projectStart time.Time
	hasProjectStart := false
	if projectStartText, ok := r.projectStarts[batch.Spec.ProjectID]; ok {
		if parsed, err := parseDate(projectStartText); err == nil {
			projectStart = parsed
			hasProjectStart = true
		}
	}

	for _, taskID := range batch.AffectedIDs {
		frozen := batch.FrozenTasks[taskID]
		if _, anchored := anchorSet[taskID]; anchored && batch.Spec.ShiftWorkdays != 0 {
			plans[taskID] = plannedSchedule{Start: frozen.Start, End: frozen.End}
			continue
		}
		start, err := r.calendar.shiftDate(frozen.Start, batch.Spec.ShiftWorkdays)
		if err != nil {
			addConflict(taskID, err.Error())
			continue
		}
		end, err := r.calendar.shiftDate(frozen.End, batch.Spec.ShiftWorkdays)
		if err != nil {
			addConflict(taskID, err.Error())
			continue
		}
		plans[taskID] = plannedSchedule{Start: start, End: end}
		if hasProjectStart {
			plannedStart, err := parseDate(start)
			if err == nil && plannedStart.Before(projectStart) {
				addConflict(taskID, fmt.Sprintf("shifted start %s is before project start %s", start, projectStart.Format(DateLayout)))
			}
		}
	}

	for _, edge := range batch.FrozenEdges {
		successor, successorOK := batch.FrozenTasks[edge.SuccessorTaskID]
		if !successorOK {
			addConflict(edge.SuccessorTaskID, "frozen dependency successor is missing")
			continue
		}
		predecessor, plannedPredecessor, predecessorOK := predecessorScheduleLocked(batch, edge, plans)
		if !predecessorOK {
			addConflict(edge.SuccessorTaskID, fmt.Sprintf("dependency predecessor %s is missing or ambiguous", edge.PredecessorTaskID))
			continue
		}
		plannedSuccessor, successorPlanned := plans[edge.SuccessorTaskID]
		if !successorPlanned {
			addConflict(edge.SuccessorTaskID, "dependency successor has no planned schedule")
			continue
		}
		if edge.CrossProject {
			continue
		}
		if _, blockedPredecessor := blockedAnchors[edge.PredecessorTaskID]; blockedPredecessor {
			continue
		}
		if _, blockedSuccessor := blockedAnchors[edge.SuccessorTaskID]; blockedSuccessor {
			continue
		}
		beforeLag, err := workdaysBetweenExclusive(r.calendar, predecessor.End, successor.Start)
		if err != nil {
			addConflict(edge.SuccessorTaskID, err.Error())
			continue
		}
		afterLag, err := workdaysBetweenExclusive(r.calendar, plannedPredecessor.End, plannedSuccessor.Start)
		if err != nil {
			addConflict(edge.SuccessorTaskID, err.Error())
			continue
		}
		if beforeLag != afterLag {
			addConflict(edge.SuccessorTaskID, fmt.Sprintf("workday lag from %s to %s changed from %d to %d; endpoints exclude predecessor end and successor start", edge.PredecessorTaskID, edge.SuccessorTaskID, beforeLag, afterLag))
		}
	}

	sort.SliceStable(conflicts, func(i, j int) bool {
		if conflicts[i].TaskID != conflicts[j].TaskID {
			return conflicts[i].TaskID < conflicts[j].TaskID
		}
		return conflicts[i].Reason < conflicts[j].Reason
	})
	return PrecheckReport{BatchID: batch.ID, OK: len(conflicts) == 0, Conflicts: conflicts}, plans
}

func predecessorScheduleLocked(batch *batchRecord, edge frozenEdge, plans map[string]plannedSchedule) (Task, plannedSchedule, bool) {
	if edge.PredecessorProjectID == batch.Spec.ProjectID {
		if frozen, ok := batch.FrozenTasks[edge.PredecessorTaskID]; ok {
			if planned, ok := plans[edge.PredecessorTaskID]; ok {
				return frozen, planned, true
			}
			return frozen, plannedSchedule{Start: frozen.Start, End: frozen.End}, true
		}
		endpointKey := taskKey(edge.PredecessorProjectID, edge.PredecessorTaskID)
		if frozen, ok := batch.FrozenEndpointTasks[endpointKey]; ok {
			return frozen, plannedSchedule{Start: frozen.Start, End: frozen.End}, true
		}
	}
	endpointKey := taskKey(edge.PredecessorProjectID, edge.PredecessorTaskID)
	if frozen, ok := batch.FrozenEndpointTasks[endpointKey]; ok {
		return frozen, plannedSchedule{Start: frozen.Start, End: frozen.End}, true
	}
	return Task{}, plannedSchedule{}, false
}

func (r *ProjectBulkRescheduler) Precheck(batchID string) (PrecheckReport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	batch, ok := r.batches[batchID]
	if !ok {
		return PrecheckReport{BatchID: batchID}, fmt.Errorf("%w: %q", ErrBatchNotFound, batchID)
	}
	if batch.State == BatchApplied || batch.State == BatchAborted {
		return PrecheckReport{BatchID: batchID}, fmt.Errorf("%w: batch %q is in terminal state %d", ErrBatchState, batchID, batch.State)
	}
	report, plans := r.evaluateLocked(batch)
	batch.Report = report
	batch.Plan = plans
	batch.State = BatchPrechecked
	return cloneReport(report), nil
}

type committedRevision struct {
	record       *taskRecord
	nextTask     Task
	fromRevision int
	toRevision   int
}

func (r *ProjectBulkRescheduler) Apply(batchID string) (ApplyResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	batch, ok := r.batches[batchID]
	if !ok {
		return ApplyResult{}, fmt.Errorf("%w: %q", ErrBatchNotFound, batchID)
	}
	switch batch.State {
	case BatchApplied:
		if batch.Result == nil {
			return ApplyResult{}, fmt.Errorf("%w: applied batch %q has no stored result", ErrBatchState, batchID)
		}
		return cloneApplyResult(*batch.Result), nil
	case BatchAborted:
		return ApplyResult{}, fmt.Errorf("%w: batch %q was aborted", ErrBatchState, batchID)
	case BatchDraft:
		return ApplyResult{}, fmt.Errorf("%w: batch %q has not passed precheck", ErrBatchState, batchID)
	case BatchPrechecked:
	default:
		return ApplyResult{}, fmt.Errorf("%w: batch %q has unknown state %d", ErrBatchState, batchID, batch.State)
	}

	report, plans := r.evaluateLocked(batch)
	batch.Report = report
	batch.Plan = plans
	if !report.OK {
		return ApplyResult{}, fmt.Errorf("%w: batch %q has %d unresolved conflict(s)", ErrBatchState, batchID, len(report.Conflicts))
	}

	anchorSet := make(map[string]struct{}, len(batch.Spec.Anchors))
	for _, anchorID := range batch.Spec.Anchors {
		anchorSet[anchorID] = struct{}{}
	}

	updates := make([]committedRevision, 0, len(batch.AffectedIDs))
	movedTasks := make([]string, 0, len(batch.AffectedIDs))
	for _, taskID := range batch.AffectedIDs {
		if _, anchored := anchorSet[taskID]; anchored {
			continue
		}
		planned, ok := plans[taskID]
		if !ok {
			return ApplyResult{}, fmt.Errorf("%w: planned schedule missing for %s", ErrBatchState, taskID)
		}
		frozen := batch.FrozenTasks[taskID]
		if planned.Start == frozen.Start && planned.End == frozen.End {
			continue
		}
		record, exists := r.tasks[taskKey(batch.Spec.ProjectID, taskID)]
		if !exists {
			return ApplyResult{}, fmt.Errorf("%w: %s/%s", ErrTaskNotFound, batch.Spec.ProjectID, taskID)
		}
		nextTask := record.currentTask()
		nextTask.Start = planned.Start
		nextTask.End = planned.End
		fromRevision := record.currentRevision()
		updates = append(updates, committedRevision{
			record:       record,
			nextTask:     nextTask,
			fromRevision: fromRevision,
			toRevision:   fromRevision + 1,
		})
		movedTasks = append(movedTasks, taskID)
	}

	for _, update := range updates {
		update.record.Revisions = append(update.record.Revisions, cloneTask(update.nextTask))
	}

	result := ApplyResult{
		BatchID:    batchID,
		MovedTasks: movedTasks,
		Applied:    true,
	}
	if len(updates) > 0 {
		result.FromRevision = updates[0].fromRevision
		result.ToRevision = updates[0].toRevision
		for _, update := range updates[1:] {
			if update.fromRevision < result.FromRevision {
				result.FromRevision = update.fromRevision
			}
			if update.toRevision > result.ToRevision {
				result.ToRevision = update.toRevision
			}
		}
	}

	batch.State = BatchApplied
	batch.Result = &result
	batch.Report = PrecheckReport{BatchID: batchID, OK: true, Conflicts: []Conflict{}}
	return cloneApplyResult(result), nil
}

func (r *ProjectBulkRescheduler) AbortBatch(batchID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	batch, ok := r.batches[batchID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrBatchNotFound, batchID)
	}
	if batch.State == BatchApplied || batch.State == BatchAborted {
		return fmt.Errorf("%w: batch %q is in terminal state %d", ErrBatchState, batchID, batch.State)
	}
	batch.State = BatchAborted
	return nil
}

func (r *ProjectBulkRescheduler) BatchState(batchID string) (BatchState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	batch, ok := r.batches[batchID]
	if !ok {
		return BatchDraft, fmt.Errorf("%w: %q", ErrBatchNotFound, batchID)
	}
	return batch.State, nil
}

func (r *ProjectBulkRescheduler) isAnchorRevisionLocked(projectID, taskID string, revision int) bool {
	for _, batch := range r.batches {
		if batch.Spec.ProjectID != projectID {
			continue
		}
		if !containsString(batch.Spec.Anchors, taskID) {
			continue
		}
		if frozenRevision, ok := batch.FrozenRevisions[taskID]; ok && frozenRevision == revision {
			return true
		}
	}
	return false
}

func (r *ProjectBulkRescheduler) TaskSchedule(projectID, taskID string, revision int) (Schedule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.tasks[taskKey(projectID, taskID)]
	if !ok {
		return Schedule{}, fmt.Errorf("%w: %s/%s", ErrTaskNotFound, projectID, taskID)
	}
	if revision < 1 || revision > record.currentRevision() {
		return Schedule{}, fmt.Errorf("%w: %s/%s revision %d", ErrRevisionNotFound, projectID, taskID, revision)
	}
	task := record.Revisions[revision-1]
	return Schedule{
		ProjectID: projectID,
		TaskID:    taskID,
		Revision:  revision,
		Start:     task.Start,
		End:       task.End,
		Anchor:    r.isAnchorRevisionLocked(projectID, taskID, revision),
	}, nil
}

func (r *ProjectBulkRescheduler) CurrentRevision(projectID, taskID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	record, ok := r.tasks[taskKey(projectID, taskID)]
	if !ok {
		return 0, fmt.Errorf("%w: %s/%s", ErrTaskNotFound, projectID, taskID)
	}
	return record.currentRevision(), nil
}

func (r *ProjectBulkRescheduler) ExportSnapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	holidays := make([]string, 0, len(r.calendar.holidays))
	for holiday := range r.calendar.holidays {
		holidays = append(holidays, holiday)
	}
	sort.Strings(holidays)

	taskKeys := sortedKeys(r.tasks)
	tasks := make([]*taskRecord, 0, len(taskKeys))
	for _, key := range taskKeys {
		tasks = append(tasks, r.tasks[key])
	}

	batchIDs := sortedKeys(r.batches)
	batches := make([]*batchRecord, 0, len(batchIDs))
	for _, batchID := range batchIDs {
		batches = append(batches, r.batches[batchID])
	}

	snapshot := snapshotEnvelope{
		Format:        snapshotFormat,
		Version:       snapshotVersion,
		Holidays:      holidays,
		ProjectStarts: make(map[string]string, len(r.projectStarts)),
		Tasks:         tasks,
		Batches:       batches,
	}
	for projectID, start := range r.projectStarts {
		snapshot.ProjectStarts[projectID] = start
	}
	return json.MarshalIndent(snapshot, "", "  ")
}

func (r *ProjectBulkRescheduler) RestoreSnapshot(data []byte) error {
	var snapshot snapshotEnvelope
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot format or version", ErrBadSnapshot)
	}

	restoredTasks := make(map[string]*taskRecord, len(snapshot.Tasks))
	for _, record := range snapshot.Tasks {
		if record == nil || record.ProjectID == "" || record.TaskID == "" || len(record.Revisions) == 0 {
			return fmt.Errorf("%w: task record is incomplete", ErrBadSnapshot)
		}
		key := taskKey(record.ProjectID, record.TaskID)
		if _, exists := restoredTasks[key]; exists {
			return fmt.Errorf("%w: duplicate task %s", ErrBadSnapshot, key)
		}
		for revisionIndex, task := range record.Revisions {
			if task.ProjectID != record.ProjectID || task.TaskID != record.TaskID {
				return fmt.Errorf("%w: revision %d identity mismatch", ErrBadSnapshot, revisionIndex+1)
			}
			start, err := parseDate(task.Start)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
			}
			end, err := parseDate(task.End)
			if err != nil {
				return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
			}
			if end.Before(start) {
				return fmt.Errorf("%w: task %s ends before it starts", ErrBadSnapshot, task.TaskID)
			}
			for _, dependency := range task.Deps {
				if dependency.TaskID == "" || dependency.LagWorkdays < 0 {
					return fmt.Errorf("%w: invalid dependency in task %s", ErrBadSnapshot, task.TaskID)
				}
			}
		}
		restoredTasks[key] = record
	}

	restoredBatches := make(map[string]*batchRecord, len(snapshot.Batches))
	for _, batch := range snapshot.Batches {
		if batch == nil || batch.ID == "" || batch.Spec.ProjectID == "" || len(batch.Spec.TaskIDs) == 0 {
			return fmt.Errorf("%w: batch record is incomplete", ErrBadSnapshot)
		}
		if batch.State < BatchDraft || batch.State > BatchAborted {
			return fmt.Errorf("%w: batch %q has invalid state", ErrBadSnapshot, batch.ID)
		}
		if len(batch.Spec.TaskIDs) > MaxBatchTasks {
			return fmt.Errorf("%w: batch %q exceeds task limit", ErrBadSnapshot, batch.ID)
		}
		if batch.Report.BatchID == "" {
			batch.Report.BatchID = batch.ID
		}
		restoredBatches[batch.ID] = batch
	}

	projectStarts := snapshot.ProjectStarts
	if projectStarts == nil {
		projectStarts = make(map[string]string)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.calendar = newWorkCalendar(snapshot.Holidays)
	r.projectStarts = projectStarts
	r.tasks = restoredTasks
	r.batches = restoredBatches
	return nil
}
