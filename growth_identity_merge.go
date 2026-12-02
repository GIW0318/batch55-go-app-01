package task

import (
	"errors"
	"time"
)

var (
	ErrNotImplemented      = errors.New("not implemented")
	ErrNotFound            = errors.New("not found")
	ErrInvalidInput        = errors.New("invalid input")
	ErrAlreadyBound        = errors.New("device already bound")
	ErrAssignmentImmutable = errors.New("assignment is immutable")
	ErrAlreadyMerged       = errors.New("device already merged")
	ErrNotBound            = errors.New("device is not bound")
)

const (
	IdentityAnonymous = "anonymous"
	IdentityBound     = "bound"
	IdentityMerged    = "merged"
	IdentityConflict  = "conflict"

	AssignmentAnonymous = "anonymous"
	AssignmentAccount   = "account"
	AssignmentMerged    = "merged"
	AssignmentConflict  = "conflict"

	MergeResultMerged   = "merged"
	MergeResultConflict = "conflict"
)

// ContaminationRetention is how long a contamination exposure stays visible.
const ContaminationRetention = 30 * 24 * time.Hour

// Identity is the experiment identity of one device.
type Identity struct {
	DeviceID  string
	AccountID string
	State     string
	BoundAt   time.Time
}

// Assignment is one experiment variant assigned to a device or an account.
type Assignment struct {
	ID           string
	SubjectID    string
	ExperimentID string
	Variant      string
	Source       string
	Exposures    int
	AssignedAt   time.Time
}

// MergeRecord is the single merge result of one device.
type MergeRecord struct {
	ID              string
	DeviceID        string
	AccountID       string
	Result          string
	Variant         string
	ContaminationID string
	MergedAt        time.Time
}

// Contamination records anonymous exposures polluted by a variant conflict.
type Contamination struct {
	ID           string
	DeviceID     string
	AccountID    string
	ExperimentID string
	Exposures    int
	RecordedAt   time.Time
	ExpiresAt    time.Time
}

// AssignmentExplanation is the support-facing view of one experiment assignment.
type AssignmentExplanation struct {
	DeviceID     string
	AccountID    string
	ExperimentID string
	Variant      string
	Source       string
	Contaminated bool
}

// GrowthIdentityMerge coordinates anonymous and account experiment identities.
type GrowthIdentityMerge struct {
	identities     map[string]Identity
	anonymous      map[string]Assignment
	accounts       map[string]Assignment
	merges         map[string]MergeRecord
	contaminations map[string]Contamination
	mergeSeq       int
	contSeq        int
}

// NewGrowthIdentityMerge returns an empty identity merge ledger.
func NewGrowthIdentityMerge() *GrowthIdentityMerge {
	return &GrowthIdentityMerge{
		identities:     make(map[string]Identity),
		anonymous:      make(map[string]Assignment),
		accounts:       make(map[string]Assignment),
		merges:         make(map[string]MergeRecord),
		contaminations: make(map[string]Contamination),
	}
}

// Bind associates an anonymous device with an account.
func (g *GrowthIdentityMerge) Bind(deviceID, accountID string, at time.Time) (Identity, error) {
	return Identity{}, ErrNotImplemented
}

// AssignAnonymous records the anonymous assignment of a device.
func (g *GrowthIdentityMerge) AssignAnonymous(deviceID, experimentID, variant string, exposures int, at time.Time) (Assignment, error) {
	return Assignment{}, ErrNotImplemented
}

// AssignAccount records the immutable account assignment of an experiment.
func (g *GrowthIdentityMerge) AssignAccount(accountID, experimentID, variant string, at time.Time) (Assignment, error) {
	return Assignment{}, ErrNotImplemented
}

// Merge merges the anonymous identity into the account identity once.
func (g *GrowthIdentityMerge) Merge(deviceID string, at time.Time) (MergeRecord, error) {
	return MergeRecord{}, ErrNotImplemented
}

// ResolveConflict adopts the account assignment and records contamination.
func (g *GrowthIdentityMerge) ResolveConflict(deviceID string, at time.Time) (MergeRecord, error) {
	return MergeRecord{}, ErrNotImplemented
}

// RejectRemerge rejects any second merge attempt for a device.
func (g *GrowthIdentityMerge) RejectRemerge(deviceID string) error {
	return ErrNotImplemented
}

// MarkContamination writes a contamination record for one experiment.
func (g *GrowthIdentityMerge) MarkContamination(deviceID, experimentID string, exposures int, at time.Time) (Contamination, error) {
	return Contamination{}, ErrNotImplemented
}

// SnapshotIdentity returns the current identity of a device.
func (g *GrowthIdentityMerge) SnapshotIdentity(deviceID string) (Identity, error) {
	return Identity{}, ErrNotImplemented
}

// ExplainAssignment explains which variant and source support should see.
func (g *GrowthIdentityMerge) ExplainAssignment(deviceID, experimentID string) (AssignmentExplanation, error) {
	return AssignmentExplanation{}, ErrNotImplemented
}

// ActiveAssignment returns the account assignment of one experiment.
func (g *GrowthIdentityMerge) ActiveAssignment(accountID, experimentID string) (Assignment, error) {
	return Assignment{}, ErrNotImplemented
}

// MergeRecordFor returns the merge record of a device.
func (g *GrowthIdentityMerge) MergeRecordFor(deviceID string) (MergeRecord, error) {
	return MergeRecord{}, ErrNotImplemented
}

// Contaminations returns the contamination records of a device.
func (g *GrowthIdentityMerge) Contaminations(deviceID string) []Contamination {
	return nil
}
