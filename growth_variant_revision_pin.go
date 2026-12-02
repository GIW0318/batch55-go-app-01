package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidExperimentID  = errors.New("invalid experiment id")
	ErrInvalidUserID        = errors.New("invalid user id")
	ErrInvalidPrimaryMetric = errors.New("invalid primary metric")
	ErrInvalidVariantSpec   = errors.New("invalid variant specification")
	ErrDuplicateVariant     = errors.New("duplicate variant name")
	ErrExperimentExists     = errors.New("experiment already exists")
	ErrExperimentNotFound   = errors.New("experiment not found")
	ErrExperimentEnded      = errors.New("experiment already ended")
	ErrRevisionLimit        = errors.New("revision limit reached")
	ErrRevisionNotFound     = errors.New("revision not found")
	ErrRevisionState        = errors.New("revision state conflict")
	ErrRevisionStale        = errors.New("proposal base revision is stale")
	ErrPrimaryMetricLocked  = errors.New("primary metric is locked")
	ErrVariantCountChanged  = errors.New("variant count cannot change this way")
	ErrVariantRemoved       = errors.New("existing variant cannot be removed")
	ErrNoAcceptedRevision   = errors.New("experiment has no accepted revision")
	ErrRevisionPinned       = errors.New("revision still has pinned users")
	ErrRevisionInUse        = errors.New("latest revision cannot be retired")
	ErrPinNotFound          = errors.New("user pin not found")
	ErrBadSnapshot          = errors.New("malformed revision snapshot")
)

// Experiment states.
const (
	ExperimentStateRunning = "running"
	ExperimentStateEnded   = "ended"
)

// Revision states.
const (
	RevisionStatusDraft    = "draft"
	RevisionStatusAccepted = "accepted"
	RevisionStatusRejected = "rejected"
	RevisionStatusRetired  = "retired"
)

// User pin states.
const (
	PinStatePinned   = "pinned"
	PinStateReleased = "released"
)

// RevisionConfig carries the revision budget of one experiment.
type RevisionConfig struct {
	MaxRevisions int
}

// VariantSpec is one variant name with its parameter map.
type VariantSpec struct {
	Name   string
	Params map[string]float64
}

// Experiment is one growth experiment and its variant baseline.
type Experiment struct {
	ExperimentID   string
	PrimaryMetric  string
	State          string
	VariantCount   int
	LatestRevision int
	CreatedAt      time.Time
	EndedAt        time.Time
}

// VariantRevision is one submitted revision snapshot of an experiment.
type VariantRevision struct {
	ExperimentID    string
	Revision        int
	Status          string
	PrimaryMetric   string
	Variants        []VariantSpec
	VariantCount    int
	StructureDigest string
	Note            string
	RejectReason    string
	ProposedAt      time.Time
	AcceptedAt      time.Time
	RetiredAt       time.Time
}

// RevisionProposal is the desired variant structure submitted as a new revision.
type RevisionProposal struct {
	BaseRevision  int
	PrimaryMetric string
	Variants      []VariantSpec
	VariantCount  int
}

// UserPin is the revision and variant one exposed user stays on.
type UserPin struct {
	ExperimentID   string
	UserID         string
	Revision       int
	Variant        string
	State          string
	FirstExposedAt time.Time
	ReleasedAt     time.Time
}

// Assignment is the resolved revision and variant of one user.
type Assignment struct {
	ExperimentID   string
	UserID         string
	Revision       int
	Variant        string
	Pinned         bool
	FirstExposedAt time.Time
}

// PinRelease reports the release of one user pin.
type PinRelease struct {
	ExperimentID string
	UserID       string
	Revision     int
	ReleasedAt   time.Time
}

// RevisionSnapshot is the revision chain with pin counts per revision.
type RevisionSnapshot struct {
	Experiment Experiment
	Revisions  []VariantRevision
	PinCounts  map[int]int
}

// GrowthVariantRevisionPin owns experiments, revisions and user pins.
type GrowthVariantRevisionPin struct {
	cfg RevisionConfig
	now time.Time
}

// NewGrowthVariantRevisionPin builds an empty revision module.
func NewGrowthVariantRevisionPin(cfg RevisionConfig) *GrowthVariantRevisionPin {
	return &GrowthVariantRevisionPin{cfg: cfg}
}

// Config returns the revision budget.
func (g *GrowthVariantRevisionPin) Config() RevisionConfig {
	return g.cfg
}

// SetNow moves the clock used by revision and pin records.
func (g *GrowthVariantRevisionPin) SetNow(now time.Time) {
}

// CreateExperiment opens a running experiment with its baseline variants.
func (g *GrowthVariantRevisionPin) CreateExperiment(experimentID, primaryMetric string, variants []string) (Experiment, error) {
	return Experiment{}, errNotImplemented
}

// ProposeRevision validates and stores one draft revision.
func (g *GrowthVariantRevisionPin) ProposeRevision(experimentID string, proposal RevisionProposal) (VariantRevision, error) {
	return VariantRevision{}, errNotImplemented
}

// AcceptRevision makes one draft revision available to new users.
func (g *GrowthVariantRevisionPin) AcceptRevision(experimentID string, revision int) (VariantRevision, error) {
	return VariantRevision{}, errNotImplemented
}

// RejectRevision closes one draft revision without changing the latest revision.
func (g *GrowthVariantRevisionPin) RejectRevision(experimentID string, revision int, reason string) (VariantRevision, error) {
	return VariantRevision{}, errNotImplemented
}

// AssignUser exposes one user to the latest accepted revision and pins it.
func (g *GrowthVariantRevisionPin) AssignUser(experimentID, userID string) (Assignment, error) {
	return Assignment{}, errNotImplemented
}

// ResolveUser returns the assignment of an already pinned user.
func (g *GrowthVariantRevisionPin) ResolveUser(experimentID, userID string) (Assignment, bool) {
	return Assignment{}, false
}

// ReleasePin ends one user pin so its revision can later be retired.
func (g *GrowthVariantRevisionPin) ReleasePin(experimentID, userID string) (PinRelease, error) {
	return PinRelease{}, errNotImplemented
}

// RetireRevision retires one accepted revision after its pins are cleared.
func (g *GrowthVariantRevisionPin) RetireRevision(experimentID string, revision int) (VariantRevision, error) {
	return VariantRevision{}, errNotImplemented
}

// RollbackViaRevision expresses a rollback as a brand new accepted revision.
func (g *GrowthVariantRevisionPin) RollbackViaRevision(experimentID string, targetRevision int, reason string) (VariantRevision, error) {
	return VariantRevision{}, errNotImplemented
}

// EndExperiment closes an experiment to further revisions and new users.
func (g *GrowthVariantRevisionPin) EndExperiment(experimentID string) (Experiment, error) {
	return Experiment{}, errNotImplemented
}

// Revision returns one revision record.
func (g *GrowthVariantRevisionPin) Revision(experimentID string, revision int) (VariantRevision, bool) {
	return VariantRevision{}, false
}

// Revisions returns the revision chain in revision order.
func (g *GrowthVariantRevisionPin) Revisions(experimentID string) []VariantRevision {
	return nil
}

// PinCount returns the number of users still pinned to one revision.
func (g *GrowthVariantRevisionPin) PinCount(experimentID string, revision int) int {
	return 0
}

// SnapshotRevisions returns the revision chain and pin counts of one experiment.
func (g *GrowthVariantRevisionPin) SnapshotRevisions(experimentID string) (RevisionSnapshot, error) {
	return RevisionSnapshot{}, errNotImplemented
}

// Snapshot serialises the module state for recovery.
func (g *GrowthVariantRevisionPin) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module state with a snapshot payload.
func (g *GrowthVariantRevisionPin) Restore(data []byte) error {
	return errNotImplemented
}
