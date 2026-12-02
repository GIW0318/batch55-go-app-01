package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidVersionerConfig = errors.New("invalid versioner config")
	ErrInvalidMapping         = errors.New("invalid mapping")
	ErrMappingConflict        = errors.New("mapping target conflict")
	ErrSampleMissingField     = errors.New("sample missing source field")
	ErrInvalidSample          = errors.New("invalid sample")
	ErrNotDraft               = errors.New("mapping version is not a draft")
	ErrMappingNotValidated    = errors.New("mapping version not validated")
	ErrMappingNotPublished    = errors.New("mapping has no published version")
	ErrVersionNotFound        = errors.New("mapping version not found")
	ErrVersionNotPublished    = errors.New("mapping version never published")
	ErrTargetNotMapped        = errors.New("target field not mapped")
	ErrSourceMissing          = errors.New("source field missing in record")
	ErrTaskExists             = errors.New("sync task already exists")
	ErrTaskNotFound           = errors.New("sync task not found")
	ErrTaskNotRunning         = errors.New("sync task not running")
	ErrInvalidOutcome         = errors.New("invalid task outcome")
	ErrRestoreFailed          = errors.New("restore failed")
)

const (
	TaskRunning   = "running"
	TaskCompleted = "completed"
	TaskFailed    = "failed"
)

// MappingState describes the lifecycle of a mapping version.
type MappingState string

const (
	MappingDraft      MappingState = "draft"
	MappingValidated  MappingState = "validated"
	MappingPublished  MappingState = "published"
	MappingSuperseded MappingState = "superseded"
)

// MappingEntry maps one source field to one target field with an explicit
// priority; the smaller number wins.
type MappingEntry struct {
	SourceField string
	TargetField string
	Priority    int
}

// MappingVersion is one immutable version of a field mapping.
type MappingVersion struct {
	MappingID string
	Version   int
	State     MappingState
	Entries   []MappingEntry
}

// ValidationReport describes a sample validation run.
type ValidationReport struct {
	MappingID      string
	Version        int
	Valid          bool
	MissingSources []string
	Conflicts      []string
}

// SyncTask is one synchronization task pinned to a mapping version.
type SyncTask struct {
	TaskID         string
	MappingID      string
	MappingVersion int
	State          string
	AppliedCount   int
	LastOutput     map[string]string
}

// FieldResolution reports which source feeds one target inside a task.
type FieldResolution struct {
	TaskID         string
	TargetField    string
	SourceField    string
	SkippedSources []string
}

const (
	exportFormat  = "gsb/batch55-go-app-integration-03"
	exportVersion = 1
)

// IntegrationMappingVersioner manages mapping versions and pinned sync tasks.
type IntegrationMappingVersioner struct {
	mu         sync.RWMutex
	retention  int
	maxEntries int
	mappings   map[string]*mappingState
	tasks      map[string]*taskState
}

type mappingState struct {
	versions      []*MappingVersion
	activeVersion int
}

type taskState struct {
	task   SyncTask
	pinned MappingVersion
}

type exportPayload struct {
	Format        string          `json:"format"`
	SchemaVersion int             `json:"schema_version"`
	Retention     int             `json:"retention"`
	MaxEntries    int             `json:"max_entries"`
	Mappings      []mappingExport `json:"mappings"`
	Tasks         []taskExport    `json:"tasks"`
}

type mappingExport struct {
	MappingID     string           `json:"mapping_id"`
	ActiveVersion int              `json:"active_version"`
	Versions      []MappingVersion `json:"versions"`
}

type taskExport struct {
	Task   SyncTask       `json:"task"`
	Pinned MappingVersion `json:"pinned"`
}

// NewMappingVersioner creates a versioner with a fixed version retention and a
// maximum number of mapping entries.
func NewMappingVersioner(retention, maxEntries int) (*IntegrationMappingVersioner, error) {
	if retention <= 0 || maxEntries <= 0 {
		return nil, fmt.Errorf("%w: retention and maxEntries must be positive", ErrInvalidVersionerConfig)
	}
	return &IntegrationMappingVersioner{
		retention:  retention,
		maxEntries: maxEntries,
		mappings:   make(map[string]*mappingState),
		tasks:      make(map[string]*taskState),
	}, nil
}

func cloneMappingEntries(entries []MappingEntry) []MappingEntry {
	if entries == nil {
		return nil
	}
	cloned := make([]MappingEntry, len(entries))
	copy(cloned, entries)
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneMappingVersion(version MappingVersion) MappingVersion {
	version.Entries = cloneMappingEntries(version.Entries)
	return version
}

func cloneSyncTask(task SyncTask) SyncTask {
	task.LastOutput = cloneStringMap(task.LastOutput)
	return task
}

func (v *IntegrationMappingVersioner) mappingLocked(mappingID string) (*mappingState, error) {
	mapping := v.mappings[mappingID]
	if mapping == nil {
		return nil, fmt.Errorf("%w: mapping %q", ErrVersionNotFound, mappingID)
	}
	return mapping, nil
}

func latestVersionLocked(mapping *mappingState) *MappingVersion {
	if len(mapping.versions) == 0 {
		return nil
	}
	return mapping.versions[len(mapping.versions)-1]
}

func findVersionLocked(mapping *mappingState, version int) *MappingVersion {
	for _, candidate := range mapping.versions {
		if candidate.Version == version {
			return candidate
		}
	}
	return nil
}

func mappedTargetFields(entries []MappingEntry) []string {
	seen := make(map[string]struct{})
	targets := make([]string, 0)
	for _, entry := range entries {
		if _, ok := seen[entry.TargetField]; ok {
			continue
		}
		seen[entry.TargetField] = struct{}{}
		targets = append(targets, entry.TargetField)
	}
	return targets
}

// resolveEntries applies explicit priority to one target. Candidates are
// ordered by priority and source name so equal-priority losers are stable.
func resolveEntries(entries []MappingEntry, targetField string) (MappingEntry, []MappingEntry, error) {
	candidates := make([]MappingEntry, 0)
	for _, entry := range entries {
		if entry.TargetField == targetField {
			candidates = append(candidates, entry)
		}
	}
	if len(candidates) == 0 {
		return MappingEntry{}, nil, fmt.Errorf("%w: target %q", ErrTargetNotMapped, targetField)
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Priority != candidates[j].Priority {
			return candidates[i].Priority < candidates[j].Priority
		}
		return candidates[i].SourceField < candidates[j].SourceField
	})
	return candidates[0], candidates[1:], nil
}

func resolveTargetLocked(pinned MappingVersion, targetField string) (FieldResolution, error) {
	winner, skippedEntries, err := resolveEntries(pinned.Entries, targetField)
	if err != nil {
		return FieldResolution{}, err
	}
	skippedSources := make([]string, 0, len(skippedEntries))
	for _, entry := range skippedEntries {
		skippedSources = append(skippedSources, entry.SourceField)
	}
	return FieldResolution{
		TargetField:    targetField,
		SourceField:    winner.SourceField,
		SkippedSources: skippedSources,
	}, nil
}

func buildRecordOutput(pinned MappingVersion, record map[string]string) (map[string]string, error) {
	output := make(map[string]string)
	for _, targetField := range mappedTargetFields(pinned.Entries) {
		resolution, err := resolveTargetLocked(pinned, targetField)
		if err != nil {
			return nil, err
		}
		value, ok := record[resolution.SourceField]
		if !ok {
			return nil, fmt.Errorf("%w: target %q requires source %q", ErrSourceMissing, targetField, resolution.SourceField)
		}
		output[targetField] = value
	}
	return output, nil
}

// CreateDraft records a new draft mapping version.
func (v *IntegrationMappingVersioner) CreateDraft(mappingID string, entries []MappingEntry) (MappingVersion, error) {
	if mappingID == "" {
		return MappingVersion{}, fmt.Errorf("%w: mapping id is empty", ErrInvalidMapping)
	}
	if len(entries) == 0 || len(entries) > v.maxEntries {
		return MappingVersion{}, fmt.Errorf("%w: entry count %d is outside range 1..%d", ErrInvalidMapping, len(entries), v.maxEntries)
	}
	for index, entry := range entries {
		if entry.SourceField == "" || entry.TargetField == "" {
			return MappingVersion{}, fmt.Errorf("%w: entry %d has an empty source or target", ErrInvalidMapping, index)
		}
	}

	v.mu.Lock()
	defer v.mu.Unlock()

	mapping := v.mappings[mappingID]
	if mapping == nil {
		mapping = &mappingState{}
		v.mappings[mappingID] = mapping
	}
	nextVersion := 1
	if latest := latestVersionLocked(mapping); latest != nil {
		nextVersion = latest.Version + 1
	}
	version := &MappingVersion{
		MappingID: mappingID,
		Version:   nextVersion,
		State:     MappingDraft,
		Entries:   cloneMappingEntries(entries),
	}
	mapping.versions = append(mapping.versions, version)
	return cloneMappingVersion(*version), nil
}

// Validate checks a draft against sample records.
func (v *IntegrationMappingVersioner) Validate(mappingID string, sample []map[string]string) (ValidationReport, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	mapping, err := v.mappingLocked(mappingID)
	if err != nil {
		return ValidationReport{}, err
	}
	current := latestVersionLocked(mapping)
	if current == nil {
		return ValidationReport{}, fmt.Errorf("%w: mapping %q has no versions", ErrVersionNotFound, mappingID)
	}
	if current.State != MappingDraft && current.State != MappingValidated {
		return ValidationReport{
			MappingID:      mappingID,
			Version:        current.Version,
			Valid:          false,
			MissingSources: []string{},
			Conflicts:      []string{},
		}, fmt.Errorf("%w: version %d is %s", ErrNotDraft, current.Version, current.State)
	}

	report := ValidationReport{
		MappingID:      mappingID,
		Version:        current.Version,
		Valid:          false,
		MissingSources: []string{},
		Conflicts:      []string{},
	}

	seenSources := make(map[string]struct{})
	for _, entry := range current.Entries {
		if _, seen := seenSources[entry.SourceField]; seen {
			continue
		}
		seenSources[entry.SourceField] = struct{}{}

		present := false
		for _, row := range sample {
			if row == nil {
				continue
			}
			if _, ok := row[entry.SourceField]; ok {
				present = true
				break
			}
		}
		if !present {
			report.MissingSources = append(report.MissingSources, entry.SourceField)
		}
	}

	conflictSet := make(map[string]struct{})
	byTarget := make(map[string][]MappingEntry)
	for _, entry := range current.Entries {
		byTarget[entry.TargetField] = append(byTarget[entry.TargetField], entry)
	}

	for _, targetField := range mappedTargetFields(current.Entries) {
		group := byTarget[targetField]
		minimumPriority := group[0].Priority
		for _, entry := range group[1:] {
			if entry.Priority < minimumPriority {
				minimumPriority = entry.Priority
			}
		}
		winningSources := make(map[string]struct{})
		for _, entry := range byTarget[targetField] {
			if entry.Priority == minimumPriority {
				winningSources[entry.SourceField] = struct{}{}
			}
		}
		if len(winningSources) >= 2 {
			conflictSet[targetField] = struct{}{}
		}
	}
	for _, targetField := range mappedTargetFields(current.Entries) {
		if _, isConflict := conflictSet[targetField]; isConflict {
			report.Conflicts = append(report.Conflicts, targetField)
		}
	}

	if len(report.MissingSources) > 0 || len(report.Conflicts) > 0 {
		current.State = MappingDraft
		var validationErrors []error
		if len(report.Conflicts) > 0 {
			validationErrors = append(validationErrors, fmt.Errorf("%w: target fields %s", ErrMappingConflict, strings.Join(report.Conflicts, ", ")))
		}
		if len(report.MissingSources) > 0 {
			validationErrors = append(validationErrors, fmt.Errorf("%w: source fields %s", ErrSampleMissingField, strings.Join(report.MissingSources, ", ")))
		}
		return report, errors.Join(validationErrors...)
	}

	current.State = MappingValidated
	report.Valid = true
	return report, nil
}

// Publish activates the latest validated mapping version.
func (v *IntegrationMappingVersioner) Publish(mappingID string) (MappingVersion, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	mapping, err := v.mappingLocked(mappingID)
	if err != nil {
		return MappingVersion{}, err
	}
	candidate := latestVersionLocked(mapping)
	if candidate == nil {
		return MappingVersion{}, fmt.Errorf("%w: mapping %q has no versions", ErrVersionNotFound, mappingID)
	}
	if candidate.State == MappingDraft {
		return MappingVersion{}, fmt.Errorf("%w: version %d", ErrMappingNotValidated, candidate.Version)
	}
	if candidate.State != MappingValidated {
		return MappingVersion{}, fmt.Errorf("%w: latest version %d is %s", ErrNotDraft, candidate.Version, candidate.State)
	}

	for _, version := range mapping.versions {
		if version.Version == candidate.Version {
			version.State = MappingPublished
			continue
		}
		if version.State == MappingPublished {
			version.State = MappingSuperseded
		}
	}
	mapping.activeVersion = candidate.Version
	return cloneMappingVersion(*candidate), nil
}

// Rollback reactivates a previously published version.
func (v *IntegrationMappingVersioner) Rollback(mappingID string, version int) (MappingVersion, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	mapping, err := v.mappingLocked(mappingID)
	if err != nil {
		return MappingVersion{}, err
	}
	target := findVersionLocked(mapping, version)
	if target == nil {
		return MappingVersion{}, fmt.Errorf("%w: mapping %q version %d", ErrVersionNotFound, mappingID, version)
	}
	if target.State != MappingPublished && target.State != MappingSuperseded {
		return MappingVersion{}, fmt.Errorf("%w: mapping %q version %d state %s", ErrVersionNotPublished, mappingID, version, target.State)
	}

	latest := latestVersionLocked(mapping)
	if latest != nil && latest.Version-target.Version >= v.retention {
		return MappingVersion{}, fmt.Errorf("%w: mapping %q version %d is outside retention of %d versions", ErrVersionNotFound, mappingID, version, v.retention)
	}

	for _, candidate := range mapping.versions {
		if candidate.Version == target.Version {
			candidate.State = MappingPublished
			continue
		}
		if candidate.State == MappingPublished {
			candidate.State = MappingSuperseded
		}
	}
	mapping.activeVersion = target.Version
	return cloneMappingVersion(*target), nil
}

// ActiveVersion returns the currently published mapping version.
func (v *IntegrationMappingVersioner) ActiveVersion(mappingID string) (MappingVersion, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	mapping := v.mappings[mappingID]
	if mapping == nil || mapping.activeVersion == 0 {
		return MappingVersion{}, fmt.Errorf("%w: mapping %q", ErrMappingNotPublished, mappingID)
	}
	active := findVersionLocked(mapping, mapping.activeVersion)
	if active == nil || active.State != MappingPublished {
		return MappingVersion{}, fmt.Errorf("%w: mapping %q", ErrMappingNotPublished, mappingID)
	}
	return cloneMappingVersion(*active), nil
}

// ListVersions returns all versions of a mapping ordered by version number.
func (v *IntegrationMappingVersioner) ListVersions(mappingID string) ([]MappingVersion, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	mapping, err := v.mappingLocked(mappingID)
	if err != nil {
		return nil, err
	}
	versions := make([]MappingVersion, 0, len(mapping.versions))
	for _, version := range mapping.versions {
		versions = append(versions, cloneMappingVersion(*version))
	}
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].Version < versions[j].Version
	})
	return versions, nil
}

// StartTask starts a sync task pinned to the active mapping version.
func (v *IntegrationMappingVersioner) StartTask(taskID, mappingID string) (SyncTask, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	if _, exists := v.tasks[taskID]; exists {
		return SyncTask{}, fmt.Errorf("%w: task %q", ErrTaskExists, taskID)
	}
	mapping := v.mappings[mappingID]
	if mapping == nil || mapping.activeVersion == 0 {
		return SyncTask{}, fmt.Errorf("%w: mapping %q", ErrMappingNotPublished, mappingID)
	}
	active := findVersionLocked(mapping, mapping.activeVersion)
	if active == nil || active.State != MappingPublished {
		return SyncTask{}, fmt.Errorf("%w: mapping %q", ErrMappingNotPublished, mappingID)
	}

	pinned := cloneMappingVersion(*active)
	task := SyncTask{
		TaskID:         taskID,
		MappingID:      mappingID,
		MappingVersion: pinned.Version,
		State:          TaskRunning,
		AppliedCount:   0,
		LastOutput:     make(map[string]string),
	}
	v.tasks[taskID] = &taskState{task: task, pinned: pinned}
	return cloneSyncTask(task), nil
}

// ResolveTarget resolves one target field using the task's pinned version.
func (v *IntegrationMappingVersioner) ResolveTarget(taskID, targetField string) (FieldResolution, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	task, ok := v.tasks[taskID]
	if !ok {
		return FieldResolution{}, fmt.Errorf("%w: task %q", ErrTaskNotFound, taskID)
	}
	resolution, err := resolveTargetLocked(task.pinned, targetField)
	if err != nil {
		return FieldResolution{}, err
	}
	resolution.TaskID = taskID
	return resolution, nil
}

// ApplyRecord maps one source record into target fields.
func (v *IntegrationMappingVersioner) ApplyRecord(taskID string, record map[string]string) (map[string]string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	task, ok := v.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("%w: task %q", ErrTaskNotFound, taskID)
	}
	if task.task.State != TaskRunning {
		return nil, fmt.Errorf("%w: task %q state %s", ErrTaskNotRunning, taskID, task.task.State)
	}

	output, err := buildRecordOutput(task.pinned, record)
	if err != nil {
		return nil, err
	}
	task.task.AppliedCount++
	task.task.LastOutput = output
	return cloneStringMap(output), nil
}

// CompleteTask closes a running task with a final outcome.
func (v *IntegrationMappingVersioner) CompleteTask(taskID, outcome string) (SyncTask, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	task, ok := v.tasks[taskID]
	if !ok {
		return SyncTask{}, fmt.Errorf("%w: task %q", ErrTaskNotFound, taskID)
	}
	if task.task.State != TaskRunning {
		return SyncTask{}, fmt.Errorf("%w: task %q state %s", ErrTaskNotRunning, taskID, task.task.State)
	}
	if outcome != TaskCompleted && outcome != TaskFailed {
		return SyncTask{}, fmt.Errorf("%w: outcome %q", ErrInvalidOutcome, outcome)
	}

	task.task.State = outcome
	return cloneSyncTask(task.task), nil
}

// TaskStatus returns one task.
func (v *IntegrationMappingVersioner) TaskStatus(taskID string) (SyncTask, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	task, ok := v.tasks[taskID]
	if !ok {
		return SyncTask{}, fmt.Errorf("%w: task %q", ErrTaskNotFound, taskID)
	}
	return cloneSyncTask(task.task), nil
}

// TaskVersion returns the mapping version pinned by one task.
func (v *IntegrationMappingVersioner) TaskVersion(taskID string) (MappingVersion, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	task, ok := v.tasks[taskID]
	if !ok {
		return MappingVersion{}, fmt.Errorf("%w: task %q", ErrTaskNotFound, taskID)
	}
	return cloneMappingVersion(task.pinned), nil
}

// TaskOutput returns the last mapped output of one task.
func (v *IntegrationMappingVersioner) TaskOutput(taskID string) (map[string]string, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	task, ok := v.tasks[taskID]
	if !ok {
		return nil, fmt.Errorf("%w: task %q", ErrTaskNotFound, taskID)
	}
	return cloneStringMap(task.task.LastOutput), nil
}

// Export serializes the versioner state for recovery.
func (v *IntegrationMappingVersioner) Export() ([]byte, error) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	payload := exportPayload{
		Format:        exportFormat,
		SchemaVersion: exportVersion,
		Retention:     v.retention,
		MaxEntries:    v.maxEntries,
		Mappings:      make([]mappingExport, 0, len(v.mappings)),
		Tasks:         make([]taskExport, 0, len(v.tasks)),
	}
	for mappingID, mapping := range v.mappings {
		exportedMapping := mappingExport{
			MappingID:     mappingID,
			ActiveVersion: mapping.activeVersion,
			Versions:      make([]MappingVersion, 0, len(mapping.versions)),
		}
		for _, version := range mapping.versions {
			exportedMapping.Versions = append(exportedMapping.Versions, cloneMappingVersion(*version))
		}
		payload.Mappings = append(payload.Mappings, exportedMapping)
	}
	for _, task := range v.tasks {
		payload.Tasks = append(payload.Tasks, taskExport{
			Task:   cloneSyncTask(task.task),
			Pinned: cloneMappingVersion(task.pinned),
		})
	}
	sort.Slice(payload.Mappings, func(i, j int) bool {
		return payload.Mappings[i].MappingID < payload.Mappings[j].MappingID
	})
	sort.Slice(payload.Tasks, func(i, j int) bool {
		return payload.Tasks[i].Task.TaskID < payload.Tasks[j].Task.TaskID
	})

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("export integration mapping versioner: %w", err)
	}
	return data, nil
}

// Restore replaces the versioner state from a previously exported payload.
func (v *IntegrationMappingVersioner) Restore(data []byte) error {
	var payload exportPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: invalid JSON: %v", ErrRestoreFailed, err)
	}
	if payload.Format != exportFormat || payload.SchemaVersion != exportVersion {
		return fmt.Errorf("%w: unsupported export payload", ErrRestoreFailed)
	}
	if payload.Retention <= 0 || payload.MaxEntries <= 0 {
		return fmt.Errorf("%w: invalid exported configuration", ErrRestoreFailed)
	}

	restoredMappings := make(map[string]*mappingState, len(payload.Mappings))
	for _, exportedMapping := range payload.Mappings {
		if exportedMapping.MappingID == "" {
			return fmt.Errorf("%w: empty mapping id", ErrRestoreFailed)
		}
		mapping := &mappingState{activeVersion: exportedMapping.ActiveVersion}
		seenVersions := make(map[int]struct{})
		for _, exportedVersion := range exportedMapping.Versions {
			if exportedVersion.Version <= 0 {
				return fmt.Errorf("%w: invalid version number", ErrRestoreFailed)
			}
			if _, exists := seenVersions[exportedVersion.Version]; exists {
				return fmt.Errorf("%w: duplicate version %d", ErrRestoreFailed, exportedVersion.Version)
			}
			seenVersions[exportedVersion.Version] = struct{}{}
			exportedVersion.MappingID = exportedMapping.MappingID
			exportedVersion.Entries = cloneMappingEntries(exportedVersion.Entries)
			mapping.versions = append(mapping.versions, &exportedVersion)
		}
		sort.Slice(mapping.versions, func(i, j int) bool {
			return mapping.versions[i].Version < mapping.versions[j].Version
		})
		if mapping.activeVersion != 0 {
			active := findVersionLocked(mapping, mapping.activeVersion)
			if active == nil || active.State != MappingPublished {
				return fmt.Errorf("%w: active version is invalid", ErrRestoreFailed)
			}
		}
		restoredMappings[exportedMapping.MappingID] = mapping
	}

	restoredTasks := make(map[string]*taskState, len(payload.Tasks))
	for _, exportedTask := range payload.Tasks {
		task := exportedTask.Task
		if task.TaskID == "" || task.MappingID == "" {
			return fmt.Errorf("%w: task identity is incomplete", ErrRestoreFailed)
		}
		if task.State != TaskRunning && task.State != TaskCompleted && task.State != TaskFailed {
			return fmt.Errorf("%w: invalid task state %q", ErrRestoreFailed, task.State)
		}
		pinned := cloneMappingVersion(exportedTask.Pinned)
		if pinned.MappingID != task.MappingID || pinned.Version != task.MappingVersion || pinned.Version <= 0 {
			return fmt.Errorf("%w: pinned mapping does not match task", ErrRestoreFailed)
		}
		if _, ok := restoredMappings[task.MappingID]; !ok {
			return fmt.Errorf("%w: pinned mapping %q is missing", ErrRestoreFailed, task.MappingID)
		}
		if findVersionLocked(restoredMappings[task.MappingID], pinned.Version) == nil {
			return fmt.Errorf("%w: pinned version %d is missing", ErrRestoreFailed, pinned.Version)
		}
		task.LastOutput = cloneStringMap(task.LastOutput)
		restoredTasks[task.TaskID] = &taskState{task: task, pinned: pinned}
	}

	v.mu.Lock()
	defer v.mu.Unlock()
	v.retention = payload.Retention
	v.maxEntries = payload.MaxEntries
	v.mappings = restoredMappings
	v.tasks = restoredTasks
	return nil
}
