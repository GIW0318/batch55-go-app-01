package task

import "errors"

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

var errNotImplemented = errors.New("privacy: not implemented")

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

// PrivacyBackupSuppression owns backup generations, suppression entries and
// restore jobs.
type PrivacyBackupSuppression struct {
}

// NewPrivacyBackupSuppression creates an empty backup suppression service.
func NewPrivacyBackupSuppression() *PrivacyBackupSuppression {
	return &PrivacyBackupSuppression{}
}

// RegisterGeneration registers a backup generation in building state.
func (s *PrivacyBackupSuppression) RegisterGeneration(genID, parentID string, subjects []string, createdAt int64) (*BackupGeneration, error) {
	return nil, errNotImplemented
}

// SealGeneration makes a building generation immutable and restorable.
func (s *PrivacyBackupSuppression) SealGeneration(genID string, sealedAt int64) (*BackupGeneration, error) {
	return nil, errNotImplemented
}

// AppendSuppression appends one deletion entry to a sealed generation.
func (s *PrivacyBackupSuppression) AppendSuppression(genID, entryID, subjectID string, at int64) (*SuppressionEntry, error) {
	return nil, errNotImplemented
}

// ApplyRestore opens the only active restore job of a sealed generation.
func (s *PrivacyBackupSuppression) ApplyRestore(jobID, genID string) (*RestoreJob, error) {
	return nil, errNotImplemented
}

// ExecuteReplay replays the deletion manifest of the job generation.
func (s *PrivacyBackupSuppression) ExecuteReplay(jobID string) (*RestoreJob, error) {
	return nil, errNotImplemented
}

// SubmitVerification records whether the restored tables passed verification.
func (s *PrivacyBackupSuppression) SubmitVerification(jobID string, tablesOK bool) (*RestoreJob, error) {
	return nil, errNotImplemented
}

// ApproveMount makes a verified restore set visible to consumers.
func (s *PrivacyBackupSuppression) ApproveMount(jobID string) (*RestoreJob, error) {
	return nil, errNotImplemented
}

// VisibleSubjects returns the non-suppressed subjects of a mounted restore set.
func (s *PrivacyBackupSuppression) VisibleSubjects(jobID string) ([]string, error) {
	return nil, errNotImplemented
}

// DestroyGeneration destroys a generation that has no active restore job.
func (s *PrivacyBackupSuppression) DestroyGeneration(genID string) (*BackupGeneration, error) {
	return nil, errNotImplemented
}

// SuppressionStatus returns the deletion ledger counters of a generation.
func (s *PrivacyBackupSuppression) SuppressionStatus(genID string) (SuppressionStatus, error) {
	return SuppressionStatus{}, errNotImplemented
}

// Generation returns the current backup generation view.
func (s *PrivacyBackupSuppression) Generation(genID string) (*BackupGeneration, error) {
	return nil, errNotImplemented
}

// RestoreJob returns the current restore job view.
func (s *PrivacyBackupSuppression) RestoreJob(jobID string) (*RestoreJob, error) {
	return nil, errNotImplemented
}

// Entries returns the deletion entries of a generation in append order.
func (s *PrivacyBackupSuppression) Entries(genID string) ([]SuppressionEntry, error) {
	return nil, errNotImplemented
}
