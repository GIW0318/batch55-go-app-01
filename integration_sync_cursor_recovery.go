package task

import "errors"

// errNotImplemented marks behaviour that this delivery does not provide yet.
var errNotImplemented = errors.New("sync cursor recovery: not implemented")

var (
	ErrCursorNotFound     = errors.New("sync cursor recovery: cursor not found")
	ErrCursorExists       = errors.New("sync cursor recovery: cursor already exists")
	ErrCursorNotInvalid   = errors.New("sync cursor recovery: cursor is not invalid")
	ErrCursorSuperseded   = errors.New("sync cursor recovery: cursor already superseded")
	ErrIncrementalStopped = errors.New("sync cursor recovery: incremental sync stopped")
	ErrJobNotFound        = errors.New("sync cursor recovery: rebuild job not found")
	ErrRebuildIncomplete  = errors.New("sync cursor recovery: rebuild is not complete")
	ErrRebuildMismatch    = errors.New("sync cursor recovery: rebuild count mismatch")
	ErrInvalidInput       = errors.New("sync cursor recovery: invalid input")
)

// CursorStatus is the lifecycle state of one incremental cursor.
type CursorStatus string

const (
	CursorChecking   CursorStatus = "checking"
	CursorValid      CursorStatus = "valid"
	CursorInvalid    CursorStatus = "invalid"
	CursorRebuilding CursorStatus = "rebuilding"
	CursorSuperseded CursorStatus = "superseded"
)

// JobMode is the operating mode of a rebuild job.
type JobMode string

const (
	JobIncremental JobMode = "incremental"
	JobRebuild     JobMode = "rebuild"
	JobCatchUp     JobMode = "catchup"
)

// JobStatus is the lifecycle state of a rebuild job.
type JobStatus string

const (
	JobRunning   JobStatus = "running"
	JobVerified  JobStatus = "verified"
	JobCompleted JobStatus = "completed"
	JobFailed    JobStatus = "failed"
)

// Cursor is one incremental sync cursor bound to a source generation.
type Cursor struct {
	ID           string
	Generation   string
	Position     int64
	Status       CursorStatus
	IssuedAt     int64
	ExpiresAt    int64
	RebuildJobID string
}

// SyncJob is one incremental, rebuild or catch-up job.
type SyncJob struct {
	ID               string
	CursorID         string
	SourceGeneration string
	Mode             JobMode
	Status           JobStatus
	RebuildWatermark int64
	AppliedCount     int
	DuplicateCount   int
	FailureReason    string
}

// Change is one source change identified by primary key and version.
type Change struct {
	Key     string
	Version int64
	Payload string
	At      int64
}

// ApplyResult reports whether one change was applied or ignored as duplicate.
type ApplyResult struct {
	Applied   bool
	Duplicate bool
	Version   int64
	Reason    string
}

// CursorValidation reports the result of a generation check.
type CursorValidation struct {
	Valid  bool
	Reason string
	Cursor *Cursor
}

// CursorEvent is one entry in a cursor history.
type CursorEvent struct {
	CursorID string
	Type     string
	Detail   string
	At       int64
}

// IntegrationSyncCursorRecovery owns cursors, rebuild jobs and applied change versions.
type IntegrationSyncCursorRecovery struct {
}

// NewIntegrationSyncCursorRecovery creates an empty sync recovery book.
func NewIntegrationSyncCursorRecovery() *IntegrationSyncCursorRecovery {
	return &IntegrationSyncCursorRecovery{}
}

// RegisterCursor registers a new valid incremental cursor.
func (s *IntegrationSyncCursorRecovery) RegisterCursor(id, generation string, position, issuedAt, expiresAt int64) (*Cursor, error) {
	return nil, errNotImplemented
}

// ValidateGeneration checks a cursor generation and expiry against the source.
func (s *IntegrationSyncCursorRecovery) ValidateGeneration(cursorID, sourceGeneration string, now int64) (*CursorValidation, error) {
	return nil, errNotImplemented
}

// InvalidateCursor forces one cursor into the invalid state.
func (s *IntegrationSyncCursorRecovery) InvalidateCursor(cursorID, reason string, at int64) (*Cursor, error) {
	return nil, errNotImplemented
}

// StartRebuild starts a full rebuild for an invalid cursor.
func (s *IntegrationSyncCursorRecovery) StartRebuild(cursorID, sourceGeneration string, watermark int64, at int64) (*SyncJob, error) {
	return nil, errNotImplemented
}

// ApplyChange applies one source change with primary-key version deduplication.
func (s *IntegrationSyncCursorRecovery) ApplyChange(cursorID string, change Change, at int64) (ApplyResult, error) {
	return ApplyResult{}, errNotImplemented
}

// VerifyRebuild verifies that a rebuild applied the expected number of changes.
func (s *IntegrationSyncCursorRecovery) VerifyRebuild(jobID string, expectedApplied int, at int64) (*SyncJob, error) {
	return nil, errNotImplemented
}

// CatchUp verifies transition to catch-up and returns the new cursor.
func (s *IntegrationSyncCursorRecovery) CatchUp(jobID string, at int64) (*Cursor, error) {
	return nil, errNotImplemented
}

// FailRebuild marks a rebuild job failed while keeping the old cursor.
func (s *IntegrationSyncCursorRecovery) FailRebuild(jobID, reason string, at int64) error {
	return errNotImplemented
}

// CursorByID returns one cursor.
func (s *IntegrationSyncCursorRecovery) CursorByID(id string) (*Cursor, error) {
	return nil, errNotImplemented
}

// JobByID returns one rebuild job.
func (s *IntegrationSyncCursorRecovery) JobByID(id string) (*SyncJob, error) {
	return nil, errNotImplemented
}

// History returns the ordered history of one cursor.
func (s *IntegrationSyncCursorRecovery) History(cursorID string) []CursorEvent {
	return nil
}

// Snapshot exports the complete sync recovery book.
func (s *IntegrationSyncCursorRecovery) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the sync recovery book from a snapshot.
func (s *IntegrationSyncCursorRecovery) Restore(data []byte) error {
	return errNotImplemented
}
