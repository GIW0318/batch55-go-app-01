package task

import (
	"errors"
	"sync"
	"time"
)

// Exported sentinel errors reported by RecommendUserCorrectionSuppression.
var (
	ErrInvalidArgument    = errors.New("recommend user correction: invalid argument")
	ErrAssertionExists    = errors.New("recommend user correction: assertion already registered")
	ErrAssertionNotFound  = errors.New("recommend user correction: assertion not found")
	ErrAssertionState     = errors.New("recommend user correction: invalid assertion state")
	ErrCorrectionNotFound = errors.New("recommend user correction: correction not found")
	ErrCorrectionState    = errors.New("recommend user correction: invalid correction state")
	ErrNotYetExpired      = errors.New("recommend user correction: correction has not expired yet")
)

var errNotImplemented = errors.New("recommend user correction: not implemented")

// Assertion states.
const (
	AssertionStatusActive  = "active"
	AssertionStatusExpired = "expired"
	AssertionStatusRemoved = "removed"
)

// Correction states.
const (
	CorrectionStatusActive   = "active"
	CorrectionStatusExpired  = "expired"
	CorrectionStatusRevoked  = "revoked"
	CorrectionStatusReplaced = "replaced"
)

// Assertion is one profile assertion for a user and dimension.
type Assertion struct {
	ID        string
	UserID    string
	Dimension string
	Source    string
	Value     string
	CreatedAt time.Time
	Status    string
}

// Correction is one user correction declaration with its suppression set.
type Correction struct {
	ID             string
	UserID         string
	Dimension      string
	CorrectedValue string
	Suppressed     []string
	DeclaredAt     time.Time
	ExpiresAt      time.Time
	Status         string
	SupersededBy   string
}

// RecommendUserCorrectionSuppression owns assertions and user corrections.
type RecommendUserCorrectionSuppression struct {
	mu          sync.Mutex
	assertions  map[string]*Assertion
	order       map[string][]string
	corrections map[string]*Correction
	history     map[string][]string
	excluded    map[string]bool
	corrSeq     int
}

// NewRecommendUserCorrectionSuppression builds an empty correction store.
func NewRecommendUserCorrectionSuppression() *RecommendUserCorrectionSuppression {
	return &RecommendUserCorrectionSuppression{
		assertions:  make(map[string]*Assertion),
		order:       make(map[string][]string),
		corrections: make(map[string]*Correction),
		history:     make(map[string][]string),
		excluded:    make(map[string]bool),
	}
}

// SubmitAssertion registers one profile assertion.
func (s *RecommendUserCorrectionSuppression) SubmitAssertion(a Assertion) error {
	return errNotImplemented
}

// ExpireAssertion marks one assertion as expired.
func (s *RecommendUserCorrectionSuppression) ExpireAssertion(assertionID string, at time.Time) error {
	return errNotImplemented
}

// RemoveAssertion marks one assertion as removed.
func (s *RecommendUserCorrectionSuppression) RemoveAssertion(assertionID string) error {
	return errNotImplemented
}

// DeclareCorrection declares a correction and captures its suppression set.
func (s *RecommendUserCorrectionSuppression) DeclareCorrection(c Correction) (Correction, error) {
	return Correction{}, errNotImplemented
}

// SuppressionSet returns the assertion IDs captured by a correction.
func (s *RecommendUserCorrectionSuppression) SuppressionSet(correctionID string) ([]string, error) {
	return nil, errNotImplemented
}

// ActiveCorrection returns the active correction for a user and dimension.
func (s *RecommendUserCorrectionSuppression) ActiveCorrection(userID, dimension string) (Correction, bool, error) {
	return Correction{}, false, errNotImplemented
}

// VisibleAssertions returns the assertion IDs that may be shown at one instant.
func (s *RecommendUserCorrectionSuppression) VisibleAssertions(userID, dimension string, at time.Time) ([]string, error) {
	return nil, errNotImplemented
}

// CorrectedValue returns the correction value in force at one instant.
func (s *RecommendUserCorrectionSuppression) CorrectedValue(userID, dimension string, at time.Time) (string, bool, error) {
	return "", false, errNotImplemented
}

// ExpireCorrection expires a correction and permanently excludes its set.
func (s *RecommendUserCorrectionSuppression) ExpireCorrection(correctionID string, at time.Time) (int, error) {
	return 0, errNotImplemented
}

// RevokeCorrection revokes an active correction and lifts all suppression.
func (s *RecommendUserCorrectionSuppression) RevokeCorrection(correctionID string, at time.Time) error {
	return errNotImplemented
}

// PermanentExclusions returns the assertion IDs permanently excluded.
func (s *RecommendUserCorrectionSuppression) PermanentExclusions(userID, dimension string) ([]string, error) {
	return nil, errNotImplemented
}

// CorrectionHistory returns the corrections of a user and dimension in order.
func (s *RecommendUserCorrectionSuppression) CorrectionHistory(userID, dimension string) ([]Correction, error) {
	return nil, errNotImplemented
}

// Assertions returns the assertions of a user and dimension in creation order.
func (s *RecommendUserCorrectionSuppression) Assertions(userID, dimension string) ([]Assertion, error) {
	return nil, errNotImplemented
}

// AssertionStatus returns the current state of one assertion.
func (s *RecommendUserCorrectionSuppression) AssertionStatus(assertionID string) (string, error) {
	return "", errNotImplemented
}

// IsExcluded reports whether an assertion has been permanently excluded.
func (s *RecommendUserCorrectionSuppression) IsExcluded(assertionID string) bool {
	return false
}
