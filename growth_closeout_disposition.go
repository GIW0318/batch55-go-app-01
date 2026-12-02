package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrEnrollmentStopped  = errors.New("experiment enrollment stopped")
	ErrNotExposed         = errors.New("user was not exposed to the experiment")
	ErrAlreadyClassified  = errors.New("user already classified")
	ErrWindowOpen         = errors.New("observation window still open")
	ErrClosed             = errors.New("closeout already finished")
	ErrInvalidDisposition = errors.New("invalid disposition kind")
	ErrStaleGeneration    = errors.New("stale configuration generation")
	ErrInflight           = errors.New("inflight requests still open")
	ErrTargetMissing      = errors.New("migration target experiment missing")
	ErrCapacityExceeded   = errors.New("migration target capacity exceeded")
)

// CloseoutWindow is the fixed observation window of every disposition class.
const CloseoutWindow = 7 * 24 * time.Hour

// DispositionKind is the frozen class assigned to one exposed user.
type DispositionKind string

// Disposition classes.
const (
	DispositionKeep     DispositionKind = "keep"
	DispositionRollback DispositionKind = "rollback"
	DispositionMigrate  DispositionKind = "migrate"
)

// UserDisposition records the single disposition of one exposed user.
type UserDisposition struct {
	UserID           string
	Kind             DispositionKind
	TargetExperiment string
	ConfigGeneration int
	Excluded         bool
	ClassifiedAt     time.Time
	WindowEndsAt     time.Time
	Applied          bool
}

// GrowthCloseoutDisposition manages experiment closeout dispositions.
type GrowthCloseoutDisposition struct {
}

// NewGrowthCloseoutDisposition builds an empty closeout book for one experiment.
func NewGrowthCloseoutDisposition(experimentID string) *GrowthCloseoutDisposition {
	return &GrowthCloseoutDisposition{}
}

// StopEnrollment closes the experiment to new assignments.
func (g *GrowthCloseoutDisposition) StopEnrollment() error {
	return errNotImplemented
}

// Assign places one new user in a variant before enrollment stops.
func (g *GrowthCloseoutDisposition) Assign(userID string) (string, error) {
	return "", errNotImplemented
}

// ClassifyUser freezes one disposition for an exposed user.
func (g *GrowthCloseoutDisposition) ClassifyUser(userID string, kind DispositionKind, targetExperiment string, at time.Time) (UserDisposition, error) {
	return UserDisposition{}, errNotImplemented
}

// ReclassifyUser changes the disposition after its observation window.
func (g *GrowthCloseoutDisposition) ReclassifyUser(userID string, kind DispositionKind, targetExperiment string, at time.Time) (UserDisposition, error) {
	return UserDisposition{}, errNotImplemented
}

// ApplyDisposition executes the frozen disposition once.
func (g *GrowthCloseoutDisposition) ApplyDisposition(userID string) (UserDisposition, error) {
	return UserDisposition{}, errNotImplemented
}

// CompleteInflight marks the user's inflight requests as finished.
func (g *GrowthCloseoutDisposition) CompleteInflight(userID string) error {
	return errNotImplemented
}

// FinishCloseout makes all configuration read-only.
func (g *GrowthCloseoutDisposition) FinishCloseout(at time.Time) error {
	return errNotImplemented
}

// ConfigGeneration returns the current client configuration generation.
func (g *GrowthCloseoutDisposition) ConfigGeneration(userID string) (int, error) {
	return 0, errNotImplemented
}

// CheckCache rejects a request carrying a stale configuration generation.
func (g *GrowthCloseoutDisposition) CheckCache(userID string, generation int) error {
	return errNotImplemented
}

// CrossExperimentExcluded reports whether the user is excluded from an experiment.
func (g *GrowthCloseoutDisposition) CrossExperimentExcluded(userID, experimentID string) (bool, error) {
	return false, errNotImplemented
}

// UserDisposition returns the frozen disposition of one user.
func (g *GrowthCloseoutDisposition) UserDisposition(userID string) (UserDisposition, error) {
	return UserDisposition{}, errNotImplemented
}

// SetTargetCapacity declares the remaining capacity of a migration target.
func (g *GrowthCloseoutDisposition) SetTargetCapacity(experimentID string, capacity int) error {
	return errNotImplemented
}

// ExportSnapshot serialises the closeout book for recovery.
func (g *GrowthCloseoutDisposition) ExportSnapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreSnapshot replaces the closeout book with a snapshot payload.
func (g *GrowthCloseoutDisposition) RestoreSnapshot(data []byte) error {
	return errNotImplemented
}
