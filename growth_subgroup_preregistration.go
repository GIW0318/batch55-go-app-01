package task

import "errors"

// errNotImplemented marks behaviour that this delivery does not provide yet.
var errNotImplemented = errors.New("subgroup preregistration: not implemented")

var (
	ErrHypothesisNotFound    = errors.New("subgroup preregistration: hypothesis not found")
	ErrHypothesisImmutable   = errors.New("subgroup preregistration: hypothesis is preregistered and immutable")
	ErrHypothesisVoid        = errors.New("subgroup preregistration: hypothesis is void")
	ErrPlanLocked            = errors.New("subgroup preregistration: analysis plan is locked")
	ErrSubgroupLimit         = errors.New("subgroup preregistration: subgroup limit reached")
	ErrDuplicateHypothesis   = errors.New("subgroup preregistration: duplicate dimension and value")
	ErrAccountAlreadyGrouped = errors.New("subgroup preregistration: account already grouped in this dimension")
	ErrGroupingAmbiguous     = errors.New("subgroup preregistration: grouping rule is ambiguous")
	ErrMainEffectMissing     = errors.New("subgroup preregistration: main effect is missing")
	ErrInvalidInput          = errors.New("subgroup preregistration: invalid input")
)

// HypStatus is the lifecycle state of one subgroup hypothesis.
type HypStatus string

const (
	HypDraft         HypStatus = "draft"
	HypPreregistered HypStatus = "preregistered"
	HypAnalyzed      HypStatus = "analyzed"
	HypInsufficient  HypStatus = "insufficient"
	HypVoid          HypStatus = "void"
)

// Zone is the result zone of one subgroup finding.
type Zone string

const (
	ZoneConfirmed   Zone = "confirmed"
	ZoneExploratory Zone = "exploratory"
)

// Finding status values reported by EvaluateSubgroup.
const (
	FindingStatusConfirmed    = "confirmed"
	FindingStatusExploratory  = "exploratory"
	FindingStatusInsufficient = "insufficient"
)

// Release decision values returned by DecideRelease.
const (
	DecisionActionHold                     = "hold"
	DecisionReasonMainEffectNotSignificant = "main_effect_not_significant"
)

// Hypothesis is one preregistered subgroup hypothesis.
type Hypothesis struct {
	ID           string
	ExperimentID string
	Dimension    string
	Value        string
	Direction    string
	MinSample    int
	GroupingRule string
	Priority     int
	Status       HypStatus
	Version      int
	VoidReason   string
}

// Assignment binds one account to exactly one subgroup value per dimension.
type Assignment struct {
	ExperimentID string
	AccountID    string
	Dimension    string
	Value        string
}

// Finding is one confirmed-zone or exploratory-zone subgroup result.
type Finding struct {
	ID           string
	ExperimentID string
	HypothesisID string
	Dimension    string
	Value        string
	Zone         Zone
	Direction    string
	SampleSize   int
	Status       string
}

// SampleCheck reports whether a hypothesis reached its preregistered sample floor.
type SampleCheck struct {
	HypothesisID string
	SampleSize   int
	MinSample    int
	Enough       bool
	Direction    string
}

// FindingsReport keeps confirmed and exploratory findings apart.
type FindingsReport struct {
	Confirmed   []Finding
	Exploratory []Finding
}

// Decision is the release decision driven only by the preregistered main effect.
type Decision struct {
	ExperimentID string
	Action       string
	Reason       string
}

// GrowthSubgroupPreregistration owns hypotheses, assignments and finding zones.
type GrowthSubgroupPreregistration struct {
}

// NewGrowthSubgroupPreregistration creates an empty analysis plan book.
func NewGrowthSubgroupPreregistration(maxSubgroups int) *GrowthSubgroupPreregistration {
	return &GrowthSubgroupPreregistration{}
}

// PreRegister locks one subgroup hypothesis before any subgroup analysis.
func (g *GrowthSubgroupPreregistration) PreRegister(h Hypothesis) (*Hypothesis, error) {
	return nil, errNotImplemented
}

// LockPlan freezes all preregistered hypotheses of one experiment.
func (g *GrowthSubgroupPreregistration) LockPlan(experimentID string) error {
	return errNotImplemented
}

// ReviseHypothesis rejects changes after preregistration.
func (g *GrowthSubgroupPreregistration) ReviseHypothesis(h Hypothesis) (*Hypothesis, error) {
	return nil, errNotImplemented
}

// WithdrawHypothesis voids a preregistered hypothesis while keeping its history.
func (g *GrowthSubgroupPreregistration) WithdrawHypothesis(id, reason string) (*Hypothesis, error) {
	return nil, errNotImplemented
}

// AssignAccount assigns one account to one subgroup value in a dimension.
func (g *GrowthSubgroupPreregistration) AssignAccount(experimentID, accountID, dimension string, matchedValues []string) (*Assignment, error) {
	return nil, errNotImplemented
}

// CheckSample checks a hypothesis against its preregistered sample floor.
func (g *GrowthSubgroupPreregistration) CheckSample(hypothesisID string, sampleSize int) (*SampleCheck, error) {
	return nil, errNotImplemented
}

// EvaluateSubgroup evaluates one subgroup, sending unregistered values to the exploratory zone.
func (g *GrowthSubgroupPreregistration) EvaluateSubgroup(experimentID, dimension, value string, sampleSize int, observedDirection string) (*Finding, error) {
	return nil, errNotImplemented
}

// MarkExploratory records one exploratory finding.
func (g *GrowthSubgroupPreregistration) MarkExploratory(experimentID, dimension, value string, sampleSize int, direction string) (*Finding, error) {
	return nil, errNotImplemented
}

// ReportFindings returns confirmed and exploratory findings separately.
func (g *GrowthSubgroupPreregistration) ReportFindings(experimentID string) (*FindingsReport, error) {
	return nil, errNotImplemented
}

// RecordMainEffect records the preregistered main effect for release decision.
func (g *GrowthSubgroupPreregistration) RecordMainEffect(experimentID, direction string, significant bool) error {
	return errNotImplemented
}

// DecideRelease returns the release decision based only on the main effect.
func (g *GrowthSubgroupPreregistration) DecideRelease(experimentID string) (*Decision, error) {
	return nil, errNotImplemented
}

// Hypotheses lists all hypotheses of one experiment.
func (g *GrowthSubgroupPreregistration) Hypotheses(experimentID string) []Hypothesis {
	return nil
}

// Assignments lists all account assignments of one experiment.
func (g *GrowthSubgroupPreregistration) Assignments(experimentID string) []Assignment {
	return nil
}

// Snapshot exports the complete analysis plan book.
func (g *GrowthSubgroupPreregistration) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the analysis plan book from a snapshot.
func (g *GrowthSubgroupPreregistration) Restore(data []byte) error {
	return errNotImplemented
}
