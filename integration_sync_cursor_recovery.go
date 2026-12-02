package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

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

// Cursor history event types, recorded in occurrence order.
const (
	CursorEventRegistered        = "registered"
	CursorEventGenerationInvalid = "generation_invalidated"
	CursorEventInvalidated       = "cursor_invalidated"
	CursorEventRebuildStarted    = "rebuild_started"
	CursorEventRebuildVerified   = "rebuild_verified"
	CursorEventCatchUpCompleted  = "catch_up_completed"
	CursorEventRebuildFailed     = "rebuild_failed"
	CursorEventRebuildVoided     = "rebuild_voided"
	CursorEventWindowRechecked   = "window_rechecked"
)

// Tuning defaults for the batch and retention-window guards.
const (
	// DefaultMaxRebuildBatch is the per-batch application cap for one rebuild.
	// Volume above the cap is advanced in batches; it never forces an early switch.
	DefaultMaxRebuildBatch = 128
	// DefaultRetentionWindowChangeVolume is the change volume the source change
	// retention window is assumed to cover for one rebuild epoch.
	DefaultRetentionWindowChangeVolume = 100000
	// DefaultRecoveredCursorTTL keeps a catch-up produced cursor valid long enough
	// for follow-up generation checks in the abstract clock used by the API.
	DefaultRecoveredCursorTTL int64 = 10_000_000

	snapshotFormatMarker  = "gsb/batch55-go-app-integration-10/sync-cursor-recovery"
	snapshotFormatVersion = 1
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

	StartedAt          int64
	VerifiedAt         int64
	CompletedAt        int64
	FailedAt           int64
	LastVersion        int64
	BatchCount         int
	WindowRechecked    bool
	WindowRetainedFrom int64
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

// IntegrationSyncCursorRecovery owns cursors, rebuild jobs and applied change
// versions. Every state transition runs under one mutex so job status, apply
// counters and the cursor switch happen in a single critical section.
type IntegrationSyncCursorRecovery struct {
	mu sync.Mutex

	cursors   map[string]*Cursor
	jobs      map[string]*SyncJob
	histories map[string][]CursorEvent

	// appliedVersions is keyed by rebuild job ID, then primary key, and stores
	// the highest version applied for that key within that rebuild epoch.
	// Ledgers are per job so a re-reset starts a fresh dedup account and two
	// rebuilds never mix their counts.
	appliedVersions map[string]map[string]int64

	// MaxBatchSize caps one apply batch for a single rebuild; over-cap volume
	// is tracked as additional batches and never triggers a cursor switch.
	MaxBatchSize int

	// RetentionWindowChanges is the change volume covered by the source
	// retention window for one rebuild epoch. A larger rebuild must have its
	// window coverage re-checked before CatchUp switches the cursor.
	RetentionWindowChanges int
}

// NewIntegrationSyncCursorRecovery creates an empty sync recovery book.
func NewIntegrationSyncCursorRecovery() *IntegrationSyncCursorRecovery {
	return &IntegrationSyncCursorRecovery{
		cursors:                make(map[string]*Cursor),
		jobs:                   make(map[string]*SyncJob),
		histories:              make(map[string][]CursorEvent),
		appliedVersions:        make(map[string]map[string]int64),
		MaxBatchSize:           DefaultMaxRebuildBatch,
		RetentionWindowChanges: DefaultRetentionWindowChangeVolume,
	}
}

func cloneCursor(cursor *Cursor) *Cursor {
	if cursor == nil {
		return nil
	}
	clone := *cursor
	return &clone
}

func cloneJob(job *SyncJob) *SyncJob {
	if job == nil {
		return nil
	}
	clone := *job
	return &clone
}

func (s *IntegrationSyncCursorRecovery) appendEventLocked(cursorID, eventType, detail string, at int64) {
	s.histories[cursorID] = append(s.histories[cursorID], CursorEvent{
		CursorID: cursorID,
		Type:     eventType,
		Detail:   detail,
		At:       at,
	})
}

// nextCursorIDLocked returns a fresh cursor ID that cannot collide with a
// user-registered cursor ID. Caller holds s.mu.
func (s *IntegrationSyncCursorRecovery) nextCursorIDLocked() string {
	for candidate := len(s.cursors) + 1; ; candidate++ {
		id := fmt.Sprintf("cur-%d", candidate)
		if _, exists := s.cursors[id]; !exists {
			return id
		}
	}
}

// nextJobIDLocked returns a fresh rebuild job ID. Caller holds s.mu.
func (s *IntegrationSyncCursorRecovery) nextJobIDLocked() string {
	for candidate := len(s.jobs) + 1; ; candidate++ {
		id := fmt.Sprintf("job-%d", candidate)
		if _, exists := s.jobs[id]; !exists {
			return id
		}
	}
}

// voidActiveRebuildLocked terminates the running rebuild bound to cursor when
// a generation reset or explicit invalidation arrives mid-rebuild. The job is
// marked failed (voided) and its per-job ledger is retained for audit; the
// caller is responsible for moving the cursor back to invalid.
func (s *IntegrationSyncCursorRecovery) voidActiveRebuildLocked(cursor *Cursor, reason string, at int64) {
	if cursor.RebuildJobID == "" {
		return
	}
	job := s.jobs[cursor.RebuildJobID]
	if job == nil || job.Status != JobRunning {
		return
	}
	job.Status = JobFailed
	job.FailureReason = reason
	job.FailedAt = at
	s.appendEventLocked(cursor.ID, CursorEventRebuildVoided,
		fmt.Sprintf("job=%s reason=%s", job.ID, reason), at)
}

// RegisterCursor registers a new valid incremental cursor bound to a source
// generation, position and validity window.
func (s *IntegrationSyncCursorRecovery) RegisterCursor(id, generation string, position, issuedAt, expiresAt int64) (*Cursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id == "" || position < 0 || expiresAt < issuedAt {
		return nil, ErrInvalidInput
	}
	if _, exists := s.cursors[id]; exists {
		return nil, ErrCursorExists
	}

	cursor := &Cursor{
		ID:         id,
		Generation: generation,
		Position:   position,
		Status:     CursorValid,
		IssuedAt:   issuedAt,
		ExpiresAt:  expiresAt,
	}
	s.cursors[id] = cursor
	s.histories[id] = []CursorEvent{{
		CursorID: id,
		Type:     CursorEventRegistered,
		Detail:   fmt.Sprintf("generation=%s position=%d expires_at=%d", generation, position, expiresAt),
		At:       issuedAt,
	}}
	return cloneCursor(cursor), nil
}

// ValidateGeneration checks the cursor generation (or the active rebuild
// epoch generation while a rebuild is running) and its expiry against the
// source. A generation change or expiry invalidates the whole cursor; a pass
// leaves the cursor valid and never advances its position.
func (s *IntegrationSyncCursorRecovery) ValidateGeneration(cursorID, sourceGeneration string, now int64) (*CursorValidation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cursor, exists := s.cursors[cursorID]
	if !exists {
		return nil, ErrCursorNotFound
	}
	if cursor.Status == CursorSuperseded {
		return &CursorValidation{Valid: false, Reason: "superseded", Cursor: cloneCursor(cursor)}, nil
	}

	// While a rebuild is in flight the epoch to compare against is the rebuild
	// target generation: a second source reset must void that rebuild.
	boundGeneration := cursor.Generation
	if cursor.Status == CursorRebuilding {
		if job := s.jobs[cursor.RebuildJobID]; job != nil && job.Status == JobRunning {
			boundGeneration = job.SourceGeneration
		}
	}

	if sourceGeneration != boundGeneration {
		const reason = "generation_mismatch"
		s.voidActiveRebuildLocked(cursor, reason, now)
		cursor.Status = CursorInvalid
		s.appendEventLocked(cursorID, CursorEventGenerationInvalid, reason, now)
		return &CursorValidation{Valid: false, Reason: reason, Cursor: cloneCursor(cursor)}, nil
	}

	if now > cursor.ExpiresAt {
		const reason = "expired"
		s.voidActiveRebuildLocked(cursor, reason, now)
		cursor.Status = CursorInvalid
		s.appendEventLocked(cursorID, CursorEventGenerationInvalid, reason, now)
		return &CursorValidation{Valid: false, Reason: reason, Cursor: cloneCursor(cursor)}, nil
	}

	return &CursorValidation{Valid: true, Reason: "ok", Cursor: cloneCursor(cursor)}, nil
}

// InvalidateCursor forces one cursor into the invalid state. Any running
// rebuild bound to it is voided so its counts cannot be mixed with a later
// rebuild.
func (s *IntegrationSyncCursorRecovery) InvalidateCursor(cursorID, reason string, at int64) (*Cursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cursor, exists := s.cursors[cursorID]
	if !exists {
		return nil, ErrCursorNotFound
	}
	if cursor.Status == CursorSuperseded {
		return nil, ErrCursorSuperseded
	}
	if reason == "" {
		reason = "manual_invalidated"
	}

	s.voidActiveRebuildLocked(cursor, reason, at)
	cursor.Status = CursorInvalid
	s.appendEventLocked(cursorID, CursorEventInvalidated, reason, at)
	return cloneCursor(cursor), nil
}

// StartRebuild starts a full rebuild for an invalid cursor. The job records
// the target source generation, rebuild watermark and start time, and owns a
// fresh per-job version ledger and counters.
func (s *IntegrationSyncCursorRecovery) StartRebuild(cursorID, sourceGeneration string, watermark int64, at int64) (*SyncJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cursor, exists := s.cursors[cursorID]
	if !exists {
		return nil, ErrCursorNotFound
	}
	if sourceGeneration == "" || watermark < 0 || at < 0 {
		return nil, ErrInvalidInput
	}

	switch cursor.Status {
	case CursorInvalid:
		// Only an invalid cursor may start a full rebuild.
	case CursorSuperseded:
		return nil, ErrCursorSuperseded
	default:
		// Valid, checking or already rebuilding.
		return nil, ErrCursorNotInvalid
	}

	jobID := s.nextJobIDLocked()
	job := &SyncJob{
		ID:               jobID,
		CursorID:         cursorID,
		SourceGeneration: sourceGeneration,
		Mode:             JobRebuild,
		Status:           JobRunning,
		RebuildWatermark: watermark,
		StartedAt:        at,
	}
	s.jobs[jobID] = job
	s.appliedVersions[jobID] = make(map[string]int64)

	cursor.Status = CursorRebuilding
	cursor.RebuildJobID = jobID
	s.appendEventLocked(cursorID, CursorEventRebuildStarted,
		fmt.Sprintf("generation=%s watermark=%d", sourceGeneration, watermark), at)
	return cloneJob(job), nil
}

// ApplyChange applies one source change during a running rebuild with
// primary-key version deduplication. The same key+version is applied once; a
// later higher version supersedes the stored one and a lower/stale version is
// ignored as duplicate. Duplicates only bump the duplicate counter.
func (s *IntegrationSyncCursorRecovery) ApplyChange(cursorID string, change Change, at int64) (ApplyResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cursor, exists := s.cursors[cursorID]
	if !exists {
		return ApplyResult{}, ErrCursorNotFound
	}

	switch cursor.Status {
	case CursorSuperseded:
		return ApplyResult{}, ErrCursorSuperseded
	case CursorRebuilding:
		// Route to the rebuild job bound to this cursor.
	default:
		// Valid cursors run the ordinary incremental channel outside this
		// recovery book; invalid/failed/voided cursors have incremental stopped.
		return ApplyResult{}, ErrIncrementalStopped
	}

	job := s.jobs[cursor.RebuildJobID]
	if job == nil || job.Status != JobRunning {
		return ApplyResult{}, ErrIncrementalStopped
	}

	ledger := s.appliedVersions[job.ID]
	if ledger == nil {
		ledger = make(map[string]int64)
		s.appliedVersions[job.ID] = ledger
	}

	if previousVersion, seen := ledger[change.Key]; seen && change.Version <= previousVersion {
		job.DuplicateCount++
		return ApplyResult{
			Applied:   false,
			Duplicate: true,
			Version:   change.Version,
			Reason:    "duplicate",
		}, nil
	}

	ledger[change.Key] = change.Version
	job.AppliedCount++
	job.LastVersion = change.Version

	batchSize := s.MaxBatchSize
	if batchSize <= 0 {
		batchSize = DefaultMaxRebuildBatch
	}
	if job.AppliedCount%batchSize == 0 {
		job.BatchCount++
	}

	return ApplyResult{
		Applied:   true,
		Duplicate: false,
		Version:   change.Version,
		Reason:    "applied",
	}, nil
}

// VerifyRebuild checks that the rebuild applied exactly expectedApplied
// distinct changes. A mismatch leaves the job running so the rebuild can
// continue; a match moves the job to verified.
func (s *IntegrationSyncCursorRecovery) VerifyRebuild(jobID string, expectedApplied int, at int64) (*SyncJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.jobs[jobID]
	if !exists {
		return nil, ErrJobNotFound
	}
	if job.Status != JobRunning {
		return nil, ErrRebuildIncomplete
	}
	if expectedApplied != job.AppliedCount {
		return nil, ErrRebuildMismatch
	}

	job.Status = JobVerified
	job.VerifiedAt = at
	s.appendEventLocked(job.CursorID, CursorEventRebuildVerified,
		fmt.Sprintf("applied=%d expected=%d", job.AppliedCount, expectedApplied), at)
	return cloneJob(job), nil
}

// RecheckWindowCoverage records that the source change-retention window still
// covers the rebuild range before CatchUp. retainedFrom is the oldest source
// position still retained by the window; coverage requires it not to be newer
// than the rebuild watermark.
func (s *IntegrationSyncCursorRecovery) RecheckWindowCoverage(jobID string, retainedFrom, at int64) (*SyncJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.jobs[jobID]
	if !exists {
		return nil, ErrJobNotFound
	}
	if job.Status == JobFailed || job.Status == JobCompleted {
		return nil, ErrRebuildIncomplete
	}
	if retainedFrom > job.RebuildWatermark {
		return nil, ErrRebuildIncomplete
	}

	job.WindowRechecked = true
	job.WindowRetainedFrom = retainedFrom
	s.appendEventLocked(job.CursorID, CursorEventWindowRechecked,
		fmt.Sprintf("retained_from=%d watermark=%d", retainedFrom, job.RebuildWatermark), at)
	return cloneJob(job), nil
}

// CatchUp performs the verified rebuild -> new cursor switch inside one
// critical section: a fresh valid cursor starts at the rebuild watermark and
// binds the rebuild generation, the old cursor becomes superseded and the job
// completes. Concurrent callers serialize and only one succeeds.
func (s *IntegrationSyncCursorRecovery) CatchUp(jobID string, at int64) (*Cursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.jobs[jobID]
	if !exists {
		return nil, ErrJobNotFound
	}
	if job.Status != JobVerified {
		return nil, ErrRebuildIncomplete
	}

	windowLimit := s.RetentionWindowChanges
	if windowLimit <= 0 {
		windowLimit = DefaultRetentionWindowChangeVolume
	}
	if job.AppliedCount > windowLimit && !job.WindowRechecked {
		return nil, ErrRebuildIncomplete
	}

	oldCursor, exists := s.cursors[job.CursorID]
	if !exists {
		return nil, ErrCursorNotFound
	}

	newID := s.nextCursorIDLocked()
	newCursor := &Cursor{
		ID:           newID,
		Generation:   job.SourceGeneration,
		Position:     job.RebuildWatermark,
		Status:       CursorValid,
		IssuedAt:     at,
		ExpiresAt:    at + DefaultRecoveredCursorTTL,
		RebuildJobID: job.ID,
	}
	s.cursors[newID] = newCursor
	s.histories[newID] = []CursorEvent{{
		CursorID: newID,
		Type:     CursorEventRegistered,
		Detail:   fmt.Sprintf("created by catch-up job=%s", job.ID),
		At:       at,
	}}

	oldCursor.Status = CursorSuperseded
	job.Status = JobCompleted
	job.CompletedAt = at
	s.appendEventLocked(oldCursor.ID, CursorEventCatchUpCompleted,
		fmt.Sprintf("new_cursor=%s generation=%s position=%d", newID, job.SourceGeneration, job.RebuildWatermark), at)

	return cloneCursor(newCursor), nil
}

// FailRebuild marks a rebuild failed and keeps its cursor invalid so
// incremental application stays stopped. The failed job and cursor remain
// queryable but are never reused by a new rebuild epoch.
func (s *IntegrationSyncCursorRecovery) FailRebuild(jobID, reason string, at int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.jobs[jobID]
	if !exists {
		return ErrJobNotFound
	}
	if job.Status == JobFailed {
		return nil
	}
	if job.Status == JobCompleted {
		return ErrRebuildIncomplete
	}

	job.Status = JobFailed
	if reason != "" {
		job.FailureReason = reason
	} else {
		job.FailureReason = "rebuild failed"
	}
	job.FailedAt = at

	if cursor, ok := s.cursors[job.CursorID]; ok && cursor.Status != CursorSuperseded {
		cursor.Status = CursorInvalid
	}
	s.appendEventLocked(job.CursorID, CursorEventRebuildFailed, job.FailureReason, at)
	return nil
}

// CursorByID returns one cursor as a safe copy.
func (s *IntegrationSyncCursorRecovery) CursorByID(id string) (*Cursor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cursor, exists := s.cursors[id]
	if !exists {
		return nil, ErrCursorNotFound
	}
	return cloneCursor(cursor), nil
}

// JobByID returns one rebuild job as a safe copy.
func (s *IntegrationSyncCursorRecovery) JobByID(id string) (*SyncJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, exists := s.jobs[id]
	if !exists {
		return nil, ErrJobNotFound
	}
	return cloneJob(job), nil
}

// History returns the ordered history of one cursor as a copy.
func (s *IntegrationSyncCursorRecovery) History(cursorID string) []CursorEvent {
	s.mu.Lock()
	defer s.mu.Unlock()

	events := s.histories[cursorID]
	if len(events) == 0 {
		return []CursorEvent{}
	}
	return append([]CursorEvent(nil), events...)
}

// recoverySnapshot is the serializable complete book: cursors, jobs, ordered
// histories and per-job applied key versions.
type recoverySnapshot struct {
	Format                 string                      `json:"format"`
	Version                int                         `json:"version"`
	Cursors                []*Cursor                   `json:"cursors"`
	Jobs                   []*SyncJob                  `json:"jobs"`
	Histories              map[string][]CursorEvent    `json:"histories"`
	AppliedVersions        map[string]map[string]int64 `json:"applied_versions"`
	MaxBatchSize           int                         `json:"max_batch_size"`
	RetentionWindowChanges int                         `json:"retention_window_changes"`
}

// Snapshot exports the complete sync recovery book.
func (s *IntegrationSyncCursorRecovery) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cursorIDs := make([]string, 0, len(s.cursors))
	for id := range s.cursors {
		cursorIDs = append(cursorIDs, id)
	}
	sort.Strings(cursorIDs)
	cursors := make([]*Cursor, 0, len(cursorIDs))
	for _, id := range cursorIDs {
		cursors = append(cursors, cloneCursor(s.cursors[id]))
	}

	jobIDs := make([]string, 0, len(s.jobs))
	for id := range s.jobs {
		jobIDs = append(jobIDs, id)
	}
	sort.Strings(jobIDs)
	jobs := make([]*SyncJob, 0, len(jobIDs))
	for _, id := range jobIDs {
		jobs = append(jobs, cloneJob(s.jobs[id]))
	}

	histories := make(map[string][]CursorEvent, len(s.histories))
	for cursorID, events := range s.histories {
		histories[cursorID] = append([]CursorEvent(nil), events...)
	}

	ledgers := make(map[string]map[string]int64, len(s.appliedVersions))
	for jobID, ledger := range s.appliedVersions {
		copied := make(map[string]int64, len(ledger))
		for key, version := range ledger {
			copied[key] = version
		}
		ledgers[jobID] = copied
	}

	return json.Marshal(recoverySnapshot{
		Format:                 snapshotFormatMarker,
		Version:                snapshotFormatVersion,
		Cursors:                cursors,
		Jobs:                   jobs,
		Histories:              histories,
		AppliedVersions:        ledgers,
		MaxBatchSize:           s.MaxBatchSize,
		RetentionWindowChanges: s.RetentionWindowChanges,
	})
}

// Restore replaces the recovery book from a snapshot. The payload is fully
// decoded and validated before any live state is touched, so a corrupt
// payload returns ErrInvalidInput and leaves the current book unchanged.
func (s *IntegrationSyncCursorRecovery) Restore(data []byte) error {
	var snapshot recoverySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrInvalidInput
	}
	if snapshot.Format != snapshotFormatMarker || snapshot.Version != snapshotFormatVersion {
		return ErrInvalidInput
	}

	cursors := make(map[string]*Cursor, len(snapshot.Cursors))
	for _, cursor := range snapshot.Cursors {
		if cursor == nil || cursor.ID == "" {
			return ErrInvalidInput
		}
		copied := *cursor
		cursors[cursor.ID] = &copied
	}

	jobs := make(map[string]*SyncJob, len(snapshot.Jobs))
	for _, job := range snapshot.Jobs {
		if job == nil || job.ID == "" {
			return ErrInvalidInput
		}
		copied := *job
		jobs[job.ID] = &copied
	}

	histories := make(map[string][]CursorEvent, len(snapshot.Histories))
	for cursorID, events := range snapshot.Histories {
		copied := make([]CursorEvent, len(events))
		copy(copied, events)
		histories[cursorID] = copied
	}

	ledgers := make(map[string]map[string]int64, len(snapshot.AppliedVersions))
	for jobID, ledger := range snapshot.AppliedVersions {
		copied := make(map[string]int64, len(ledger))
		for key, version := range ledger {
			copied[key] = version
		}
		ledgers[jobID] = copied
	}
	for jobID := range jobs {
		if _, exists := ledgers[jobID]; !exists {
			ledgers[jobID] = make(map[string]int64)
		}
	}

	maxBatchSize := snapshot.MaxBatchSize
	if maxBatchSize <= 0 {
		maxBatchSize = DefaultMaxRebuildBatch
	}
	retentionWindow := snapshot.RetentionWindowChanges
	if retentionWindow <= 0 {
		retentionWindow = DefaultRetentionWindowChangeVolume
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cursors = cursors
	s.jobs = jobs
	s.histories = histories
	s.appliedVersions = ledgers
	s.MaxBatchSize = maxBatchSize
	s.RetentionWindowChanges = retentionWindow
	return nil
}
