package task

import (
	"errors"
	"sync"
)

var (
	ErrGenerationNotFound   = errors.New("privacy: backup generation not found")
	ErrGenerationExists     = errors.New("privacy: backup generation already exists")
	ErrAlreadySealed        = errors.New("privacy: backup generation is already sealed")
	ErrGenerationNotSealed  = errors.New("privacy: backup generation is not sealed")
	ErrGenerationDestroyed  = errors.New("privacy: backup generation is destroyed")
	ErrEntryExists          = errors.New("privacy: suppression entry already exists")
	ErrRestoreActive        = errors.New("privacy: another restore job is active")
	ErrJobNotFound          = errors.New("privacy: restore job not found")
	ErrVerificationRequired = errors.New("privacy: replay and verification are required before mounting")
	ErrNotMounted           = errors.New("privacy: restore job is not mounted")
)

var (
	errSubjectNotInGeneration = errors.New("privacy: suppression subject is not in the generation")
	errJobExists              = errors.New("privacy: restore job already exists")
	errInvalidJobState        = errors.New("privacy: restore job is in an invalid state for this operation")
)

const (
	generationBuilding  = "building"
	generationSealed    = "sealed"
	generationDestroyed = "destroyed"

	entryRegistered = "registered"
	entryReplayed   = "replayed"
	entryInvalid    = "invalid"

	jobApplied   = "applied"
	jobVerifying = "verifying"
	jobMountable = "mountable"
	jobMounted   = "mounted"
	jobAborted   = "aborted"
)

// BackupGeneration is one sealed backup generation. Subjects lists the data
// subjects present in the generation at build time.
type BackupGeneration struct {
	GenerationID     string
	ParentID         string
	Status           string
	CreatedAt        int64
	SealedAt         int64
	Subjects         []string
	SuppressionCount int
}

// SuppressionEntry is one append-only deletion record attached to a generation.
type SuppressionEntry struct {
	EntryID      string
	GenerationID string
	SubjectID    string
	RegisteredAt int64
	Status       string
}

// RestoreJob drives replay, verification and mount of one generation.
type RestoreJob struct {
	JobID           string
	GenerationID    string
	Status          string
	ReplayedEntries int
	Visible         bool
}

// SuppressionStatus summarizes the deletion ledger of one generation.
type SuppressionStatus struct {
	GenerationID string
	Registered   int
	Replayed     int
	Invalid      int
}

type restoreJobState struct {
	job     RestoreJob
	mounted []string
}

// PrivacyBackupSuppression owns backup generations, suppression entries and
// restore jobs.
type PrivacyBackupSuppression struct {
	mu          sync.Mutex
	generations map[string]*BackupGeneration
	entries     map[string][]*SuppressionEntry
	entryIDs    map[string]struct{}
	jobs        map[string]*restoreJobState
}

// NewPrivacyBackupSuppression creates an empty backup suppression service.
func NewPrivacyBackupSuppression() *PrivacyBackupSuppression {
	return &PrivacyBackupSuppression{
		generations: make(map[string]*BackupGeneration),
		entries:     make(map[string][]*SuppressionEntry),
		entryIDs:    make(map[string]struct{}),
		jobs:        make(map[string]*restoreJobState),
	}
}

func copyGeneration(gen *BackupGeneration) *BackupGeneration {
	out := *gen
	out.Subjects = append([]string(nil), gen.Subjects...)
	return &out
}

func copyEntry(entry *SuppressionEntry) *SuppressionEntry {
	out := *entry
	return &out
}

func copyJob(state *restoreJobState) *RestoreJob {
	out := state.job
	return &out
}

// RegisterGeneration registers a backup generation in building state.
func (s *PrivacyBackupSuppression) RegisterGeneration(genID, parentID string, subjects []string, createdAt int64) (*BackupGeneration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.generations[genID]; ok {
		return nil, ErrGenerationExists
	}
	gen := &BackupGeneration{
		GenerationID: genID,
		ParentID:     parentID,
		Status:       generationBuilding,
		CreatedAt:    createdAt,
		Subjects:     append([]string(nil), subjects...),
	}
	s.generations[genID] = gen
	return copyGeneration(gen), nil
}

// SealGeneration makes a building generation immutable and restorable.
func (s *PrivacyBackupSuppression) SealGeneration(genID string, sealedAt int64) (*BackupGeneration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gen, ok := s.generations[genID]
	if !ok {
		return nil, ErrGenerationNotFound
	}
	switch gen.Status {
	case generationDestroyed:
		return nil, ErrGenerationDestroyed
	case generationSealed:
		return nil, ErrAlreadySealed
	}
	gen.Status = generationSealed
	gen.SealedAt = sealedAt
	return copyGeneration(gen), nil
}

// AppendSuppression appends one deletion entry to a sealed generation.
func (s *PrivacyBackupSuppression) AppendSuppression(genID, entryID, subjectID string, at int64) (*SuppressionEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gen, ok := s.generations[genID]
	if !ok {
		return nil, ErrGenerationNotFound
	}
	switch gen.Status {
	case generationDestroyed:
		return nil, ErrGenerationDestroyed
	case generationBuilding:
		return nil, ErrGenerationNotSealed
	}
	if _, ok := s.entryIDs[entryID]; ok {
		return nil, ErrEntryExists
	}
	found := false
	for _, subject := range gen.Subjects {
		if subject == subjectID {
			found = true
			break
		}
	}
	if !found {
		return nil, errSubjectNotInGeneration
	}
	entry := &SuppressionEntry{
		EntryID:      entryID,
		GenerationID: genID,
		SubjectID:    subjectID,
		RegisteredAt: at,
		Status:       entryRegistered,
	}
	s.entries[genID] = append(s.entries[genID], entry)
	s.entryIDs[entryID] = struct{}{}
	gen.SuppressionCount = len(s.entries[genID])
	return copyEntry(entry), nil
}

func jobIsActive(status string) bool {
	switch status {
	case jobApplied, jobVerifying, jobMountable:
		return true
	}
	return false
}

func (s *PrivacyBackupSuppression) hasActiveJob(genID string) bool {
	for _, state := range s.jobs {
		if state.job.GenerationID == genID && jobIsActive(state.job.Status) {
			return true
		}
	}
	return false
}

// ApplyRestore opens the only active restore job of a sealed generation.
func (s *PrivacyBackupSuppression) ApplyRestore(jobID, genID string) (*RestoreJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gen, ok := s.generations[genID]
	if !ok {
		return nil, ErrGenerationNotFound
	}
	switch gen.Status {
	case generationDestroyed:
		return nil, ErrGenerationDestroyed
	case generationBuilding:
		return nil, ErrGenerationNotSealed
	}
	if _, ok := s.jobs[jobID]; ok {
		return nil, errJobExists
	}
	if s.hasActiveJob(genID) {
		return nil, ErrRestoreActive
	}
	state := &restoreJobState{job: RestoreJob{
		JobID:        jobID,
		GenerationID: genID,
		Status:       jobApplied,
	}}
	s.jobs[jobID] = state
	return copyJob(state), nil
}

// mergedEntries returns the suppression entries of a generation merged with
// the entries of its parent chain, child first.
func (s *PrivacyBackupSuppression) mergedEntries(genID string) []*SuppressionEntry {
	var merged []*SuppressionEntry
	seen := make(map[string]struct{})
	for current := genID; current != ""; {
		if _, ok := seen[current]; ok {
			break
		}
		seen[current] = struct{}{}
		gen, ok := s.generations[current]
		if !ok {
			break
		}
		merged = append(merged, s.entries[current]...)
		current = gen.ParentID
	}
	return merged
}

// ExecuteReplay replays the deletion manifest of the job generation.
func (s *PrivacyBackupSuppression) ExecuteReplay(jobID string) (*RestoreJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.jobs[jobID]
	if !ok {
		return nil, ErrJobNotFound
	}
	if state.job.Status != jobApplied && state.job.Status != jobVerifying {
		return nil, errInvalidJobState
	}
	merged := s.mergedEntries(state.job.GenerationID)
	for _, entry := range merged {
		if entry.Status == entryRegistered {
			entry.Status = entryReplayed
		}
	}
	state.job.ReplayedEntries = len(merged)
	state.job.Status = jobVerifying
	return copyJob(state), nil
}

// SubmitVerification records whether the restored tables passed verification.
func (s *PrivacyBackupSuppression) SubmitVerification(jobID string, tablesOK bool) (*RestoreJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.jobs[jobID]
	if !ok {
		return nil, ErrJobNotFound
	}
	if state.job.Status != jobVerifying {
		return nil, errInvalidJobState
	}
	if tablesOK {
		state.job.Status = jobMountable
	} else {
		state.job.Status = jobAborted
	}
	return copyJob(state), nil
}

// ApproveMount makes a verified restore set visible to consumers.
func (s *PrivacyBackupSuppression) ApproveMount(jobID string) (*RestoreJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.jobs[jobID]
	if !ok {
		return nil, ErrJobNotFound
	}
	gen, ok := s.generations[state.job.GenerationID]
	if !ok {
		return nil, ErrGenerationNotFound
	}
	if gen.Status == generationDestroyed {
		return nil, ErrGenerationDestroyed
	}
	if state.job.Status != jobMountable {
		return nil, ErrVerificationRequired
	}
	suppressed := make(map[string]struct{})
	for _, entry := range s.mergedEntries(gen.GenerationID) {
		if entry.Status == entryReplayed {
			suppressed[entry.SubjectID] = struct{}{}
		}
	}
	visible := make([]string, 0, len(gen.Subjects))
	for _, subject := range gen.Subjects {
		if _, ok := suppressed[subject]; !ok {
			visible = append(visible, subject)
		}
	}
	state.mounted = visible
	state.job.Status = jobMounted
	state.job.Visible = true
	return copyJob(state), nil
}

// VisibleSubjects returns the non-suppressed subjects of a mounted restore set.
func (s *PrivacyBackupSuppression) VisibleSubjects(jobID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.jobs[jobID]
	if !ok {
		return nil, ErrJobNotFound
	}
	if state.job.Status != jobMounted {
		return nil, ErrNotMounted
	}
	return append([]string(nil), state.mounted...), nil
}

// DestroyGeneration destroys a generation that has no active restore job.
func (s *PrivacyBackupSuppression) DestroyGeneration(genID string) (*BackupGeneration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gen, ok := s.generations[genID]
	if !ok {
		return nil, ErrGenerationNotFound
	}
	if gen.Status == generationDestroyed {
		return nil, ErrGenerationDestroyed
	}
	if s.hasActiveJob(genID) {
		return nil, ErrRestoreActive
	}
	gen.Status = generationDestroyed
	for _, entry := range s.entries[genID] {
		entry.Status = entryInvalid
	}
	return copyGeneration(gen), nil
}

// SuppressionStatus returns the deletion ledger counters of a generation.
func (s *PrivacyBackupSuppression) SuppressionStatus(genID string) (SuppressionStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.generations[genID]; !ok {
		return SuppressionStatus{}, ErrGenerationNotFound
	}
	status := SuppressionStatus{GenerationID: genID}
	for _, entry := range s.entries[genID] {
		switch entry.Status {
		case entryRegistered:
			status.Registered++
		case entryReplayed:
			status.Replayed++
		case entryInvalid:
			status.Invalid++
		}
	}
	return status, nil
}

// Generation returns the current backup generation view.
func (s *PrivacyBackupSuppression) Generation(genID string) (*BackupGeneration, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gen, ok := s.generations[genID]
	if !ok {
		return nil, ErrGenerationNotFound
	}
	return copyGeneration(gen), nil
}

// RestoreJob returns the current restore job view.
func (s *PrivacyBackupSuppression) RestoreJob(jobID string) (*RestoreJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.jobs[jobID]
	if !ok {
		return nil, ErrJobNotFound
	}
	return copyJob(state), nil
}

// Entries returns the deletion entries of a generation in append order.
func (s *PrivacyBackupSuppression) Entries(genID string) ([]SuppressionEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.generations[genID]; !ok {
		return nil, ErrGenerationNotFound
	}
	entries := s.entries[genID]
	out := make([]SuppressionEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, *entry)
	}
	return out, nil
}
