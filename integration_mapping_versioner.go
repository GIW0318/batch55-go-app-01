package task

import "errors"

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

// IntegrationMappingVersioner manages mapping versions and pinned sync tasks.
type IntegrationMappingVersioner struct {
	retention int
}

// NewMappingVersioner creates a versioner with a fixed version retention and a
// maximum number of mapping entries.
func NewMappingVersioner(retention, maxEntries int) (*IntegrationMappingVersioner, error) {
	return nil, errNotImplemented
}

// CreateDraft records a new draft mapping version.
func (v *IntegrationMappingVersioner) CreateDraft(mappingID string, entries []MappingEntry) (MappingVersion, error) {
	return MappingVersion{}, errNotImplemented
}

// Validate checks a draft against sample records.
func (v *IntegrationMappingVersioner) Validate(mappingID string, sample []map[string]string) (ValidationReport, error) {
	return ValidationReport{}, errNotImplemented
}

// Publish activates the latest validated mapping version.
func (v *IntegrationMappingVersioner) Publish(mappingID string) (MappingVersion, error) {
	return MappingVersion{}, errNotImplemented
}

// Rollback reactivates a previously published version.
func (v *IntegrationMappingVersioner) Rollback(mappingID string, version int) (MappingVersion, error) {
	return MappingVersion{}, errNotImplemented
}

// ActiveVersion returns the currently published mapping version.
func (v *IntegrationMappingVersioner) ActiveVersion(mappingID string) (MappingVersion, error) {
	return MappingVersion{}, errNotImplemented
}

// ListVersions returns all versions of a mapping ordered by version number.
func (v *IntegrationMappingVersioner) ListVersions(mappingID string) ([]MappingVersion, error) {
	return nil, errNotImplemented
}

// StartTask starts a sync task pinned to the active mapping version.
func (v *IntegrationMappingVersioner) StartTask(taskID, mappingID string) (SyncTask, error) {
	return SyncTask{}, errNotImplemented
}

// ResolveTarget resolves one target field using the task's pinned version.
func (v *IntegrationMappingVersioner) ResolveTarget(taskID, targetField string) (FieldResolution, error) {
	return FieldResolution{}, errNotImplemented
}

// ApplyRecord maps one source record into target fields.
func (v *IntegrationMappingVersioner) ApplyRecord(taskID string, record map[string]string) (map[string]string, error) {
	return nil, errNotImplemented
}

// CompleteTask closes a running task with a final outcome.
func (v *IntegrationMappingVersioner) CompleteTask(taskID, outcome string) (SyncTask, error) {
	return SyncTask{}, errNotImplemented
}

// TaskStatus returns one task.
func (v *IntegrationMappingVersioner) TaskStatus(taskID string) (SyncTask, error) {
	return SyncTask{}, errNotImplemented
}

// TaskVersion returns the mapping version pinned by one task.
func (v *IntegrationMappingVersioner) TaskVersion(taskID string) (MappingVersion, error) {
	return MappingVersion{}, errNotImplemented
}

// TaskOutput returns the last mapped output of one task.
func (v *IntegrationMappingVersioner) TaskOutput(taskID string) (map[string]string, error) {
	return nil, errNotImplemented
}

// Export serializes the versioner state for recovery.
func (v *IntegrationMappingVersioner) Export() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the versioner state from a previously exported payload.
func (v *IntegrationMappingVersioner) Restore(data []byte) error {
	return errNotImplemented
}
