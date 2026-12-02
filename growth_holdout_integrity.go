package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidAccount       = errors.New("invalid account")
	ErrInvalidTime          = errors.New("invalid time")
	ErrInvalidExperiment    = errors.New("invalid experiment")
	ErrMemberNotFound       = errors.New("holdout member not found")
	ErrFreezeNotExpired     = errors.New("holdout freeze has not expired")
	ErrAlreadyReleased      = errors.New("holdout member already released")
	ErrHoldoutMember        = errors.New("account is in the holdout group")
	ErrReviewRequired       = errors.New("contamination review required")
	ErrInvalidEvent         = errors.New("invalid contamination event")
	ErrEventConflict        = errors.New("contamination event belongs to another account")
	ErrEventNotFound        = errors.New("contamination event not found")
	ErrEventClosed          = errors.New("contamination event is closed")
	ErrEvidenceInsufficient = errors.New("two independent evidence items are required")
	ErrInvalidEvidence      = errors.New("invalid contamination evidence")
)

// Holdout freeze policy constants.
const (
	HoldoutFreezeDays       = 90
	HoldoutMaxRate          = 0.10
	HoldoutRequiredEvidence = 2
)

// Holdout member states.
const (
	MemberStateCandidate    = "candidate"
	MemberStateFrozen       = "frozen"
	MemberStateContaminated = "contaminated"
	MemberStateReleased     = "released"
	MemberStateRemoved      = "removed"
)

// Contamination event states.
const (
	ContaminationStateDetected  = "detected"
	ContaminationStateReviewing = "reviewing"
	ContaminationStateConfirmed = "confirmed"
	ContaminationStateExcluded  = "excluded"
)

// HoldoutMember is one account's holdout membership for one freeze period.
type HoldoutMember struct {
	AccountID       string
	State           string
	FrozenAt        time.Time
	FreezeUntil     time.Time
	Contaminated    bool
	ControlEligible bool
}

// ContaminationEvent is one reported bypass touch of a holdout member.
type ContaminationEvent struct {
	ID          string
	AccountID   string
	Source      string
	Evidence    []string
	State       string
	ConfirmedAt time.Time
}

// HoldoutMetrics is the holdout group's analysis view.
type HoldoutMetrics struct {
	Members         int
	Active          int
	Contaminated    int
	ControlEligible int
	ConfirmedEvents int
	Rate            float64
	ReviewRequired  bool
}

// Assignment is the answer to one experiment assignment request.
type Assignment struct {
	AccountID    string
	ExperimentID string
	Assigned     bool
	Reason       string
}

// GrowthHoldoutIntegrity owns holdout membership and contamination records.
type GrowthHoldoutIntegrity struct {
}

// NewGrowthHoldoutIntegrity builds an empty holdout ledger.
func NewGrowthHoldoutIntegrity() *GrowthHoldoutIntegrity {
	return &GrowthHoldoutIntegrity{}
}

// Freeze puts one account into the holdout group for the fixed freeze period.
func (g *GrowthHoldoutIntegrity) Freeze(accountID string, now time.Time) (HoldoutMember, error) {
	return HoldoutMember{}, errNotImplemented
}

// Member returns one holdout member.
func (g *GrowthHoldoutIntegrity) Member(accountID string) (HoldoutMember, bool) {
	return HoldoutMember{}, false
}

// RequestAssignment decides whether an account may enter an experiment.
func (g *GrowthHoldoutIntegrity) RequestAssignment(accountID, experimentID string, now time.Time) (Assignment, error) {
	return Assignment{}, errNotImplemented
}

// Release releases one member only after the freeze period has expired.
func (g *GrowthHoldoutIntegrity) Release(accountID string, now time.Time) error {
	return errNotImplemented
}

// ReportContamination registers one bypass touch event in the detected state.
func (g *GrowthHoldoutIntegrity) ReportContamination(eventID, accountID, source string, now time.Time) (ContaminationEvent, error) {
	return ContaminationEvent{}, errNotImplemented
}

// AddEvidence appends one independent evidence item to an event.
func (g *GrowthHoldoutIntegrity) AddEvidence(eventID, evidence string) error {
	return errNotImplemented
}

// ConfirmContamination confirms an event that has two independent evidence items.
func (g *GrowthHoldoutIntegrity) ConfirmContamination(eventID string, now time.Time) error {
	return errNotImplemented
}

// ExcludeContamination excludes one event without changing the member.
func (g *GrowthHoldoutIntegrity) ExcludeContamination(eventID string) error {
	return errNotImplemented
}

// ContaminationEvent returns one event.
func (g *GrowthHoldoutIntegrity) ContaminationEvent(eventID string) (ContaminationEvent, bool) {
	return ContaminationEvent{}, false
}

// Metrics returns the holdout analysis view.
func (g *GrowthHoldoutIntegrity) Metrics() HoldoutMetrics {
	return HoldoutMetrics{}
}

// CompleteReview records that the contamination review has been completed.
func (g *GrowthHoldoutIntegrity) CompleteReview() error {
	return errNotImplemented
}

// MergeAccounts merges one account into another and carries holdout eligibility.
func (g *GrowthHoldoutIntegrity) MergeAccounts(primary, secondary string, now time.Time) error {
	return errNotImplemented
}

// Events lists contamination events of one account in event id order.
func (g *GrowthHoldoutIntegrity) Events(accountID string) []ContaminationEvent {
	return nil
}

// Count returns the number of holdout member records.
func (g *GrowthHoldoutIntegrity) Count() int {
	return 0
}
