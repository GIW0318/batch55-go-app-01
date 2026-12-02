package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPlan          = errors.New("invalid success plan")
	ErrPlanExists           = errors.New("success plan already exists")
	ErrPlanNotFound         = errors.New("success plan not found")
	ErrInvalidMilestone     = errors.New("invalid milestone")
	ErrMilestoneExists      = errors.New("milestone already exists")
	ErrMilestoneNotFound    = errors.New("milestone not found")
	ErrMilestoneLimit       = errors.New("milestone limit reached")
	ErrPlanState            = errors.New("success plan state conflict")
	ErrDependencyPending    = errors.New("preceding milestone is not achieved")
	ErrEvidenceInsufficient = errors.New("evidence does not satisfy the milestone")
	ErrAlreadyAchieved      = errors.New("milestone already achieved")
	ErrStateConflict        = errors.New("milestone state conflict")
	ErrBadSnapshot          = errors.New("malformed success plan snapshot")
)

// Success plan lifecycle states.
const (
	PlanDraft        = "draft"
	PlanActive       = "active"
	PlanRebaselining = "rebaselining"
	PlanEnded        = "ended"
)

// Milestone lifecycle states.
const (
	MilestoneNotStarted           = "not_started"
	MilestoneInProgress           = "in_progress"
	MilestoneAwaitingConfirmation = "awaiting_confirmation"
	MilestoneAchieved             = "achieved"
	MilestoneSlipped              = "slipped"
)

// PlanConfig carries the hard limits of the module.
type PlanConfig struct {
	MaxMilestones int
}

// MilestoneSpec is the creation payload of one milestone.
type MilestoneSpec struct {
	MilestoneID   string
	DependsOn     []string
	TargetValue   int64
	EvidenceStart time.Time
	EvidenceEnd   time.Time
	PlannedAt     time.Time
}

// Milestone is one ordered success criterion of a plan.
type Milestone struct {
	MilestoneID      string
	PlanID           string
	DependsOn        []string
	TargetValue      int64
	EvidenceStart    time.Time
	EvidenceEnd      time.Time
	PlannedAt        time.Time
	Status           string
	EvidenceValue    int64
	EvidenceAt       time.Time
	EvidenceValid    bool
	Confirmed        bool
	ConfirmationNote string
	SlipDays         int
}

// Evidence is one customer outcome submitted for a milestone.
type Evidence struct {
	Value int64
	At    time.Time
}

// Plan is one customer success plan and its current baseline pointer.
type Plan struct {
	PlanID          string
	AccountID       string
	State           string
	BaselineID      string
	BaselineVersion int
}

// Baseline is one immutable milestone baseline of a plan.
type Baseline struct {
	BaselineID   string
	PlanID       string
	Version      int
	CreatedAt    time.Time
	Reason       string
	ReadOnly     bool
	MilestoneIDs []string
}

// PlanSnapshot is the full milestone view of one plan.
type PlanSnapshot struct {
	Plan       Plan
	Baseline   Baseline
	Milestones []Milestone
	Baselines  []Baseline
}

// SuccessPlanMilestone advances milestone-based customer success plans.
type SuccessPlanMilestone struct {
	cfg PlanConfig
	now time.Time
}

// NewSuccessPlanMilestone builds an empty module with the given limits.
func NewSuccessPlanMilestone(cfg PlanConfig) *SuccessPlanMilestone {
	return &SuccessPlanMilestone{cfg: cfg}
}

// Config returns the limits of the module.
func (m *SuccessPlanMilestone) Config() PlanConfig {
	return m.cfg
}

// SetNow moves the module clock used for confirmations and snapshots.
func (m *SuccessPlanMilestone) SetNow(now time.Time) {
	m.now = now
}

// CreatePlan registers one draft success plan.
func (m *SuccessPlanMilestone) CreatePlan(planID, accountID string) (Plan, error) {
	return Plan{}, errNotImplemented
}

// AddMilestone appends one milestone to a draft plan.
func (m *SuccessPlanMilestone) AddMilestone(planID string, spec MilestoneSpec) (Milestone, error) {
	return Milestone{}, errNotImplemented
}

// ActivatePlan freezes the first baseline and starts the milestones.
func (m *SuccessPlanMilestone) ActivatePlan(planID string) (Plan, error) {
	return Plan{}, errNotImplemented
}

// SubmitEvidence records one evidence value for a milestone.
func (m *SuccessPlanMilestone) SubmitEvidence(planID, milestoneID string, ev Evidence) (Milestone, error) {
	return Milestone{}, errNotImplemented
}

// AdvanceMilestone checks dependencies and evidence and moves to confirmation.
func (m *SuccessPlanMilestone) AdvanceMilestone(planID, milestoneID string) (Milestone, error) {
	return Milestone{}, errNotImplemented
}

// ConfirmMilestone records the customer decision of one pending milestone.
func (m *SuccessPlanMilestone) ConfirmMilestone(planID, milestoneID string, confirmed bool, note string) (Milestone, error) {
	return Milestone{}, errNotImplemented
}

// SlipMilestone rebaselines the milestone and later unfinished milestones.
func (m *SuccessPlanMilestone) SlipMilestone(planID, milestoneID string, days int) (Milestone, error) {
	return Milestone{}, errNotImplemented
}

// RebaselinePlan creates a new baseline version and freezes the old one.
func (m *SuccessPlanMilestone) RebaselinePlan(planID, reason string) (Plan, error) {
	return Plan{}, errNotImplemented
}

// PlanState returns one plan record.
func (m *SuccessPlanMilestone) PlanState(planID string) (Plan, bool) {
	return Plan{}, false
}

// Milestones returns the milestones of one plan in addition order.
func (m *SuccessPlanMilestone) Milestones(planID string) []Milestone {
	return nil
}

// Baseline returns the current baseline of one plan.
func (m *SuccessPlanMilestone) Baseline(planID string) (Baseline, bool) {
	return Baseline{}, false
}

// Baselines returns every baseline of one plan in version order.
func (m *SuccessPlanMilestone) Baselines(planID string) []Baseline {
	return nil
}

// MilestoneState returns one milestone record.
func (m *SuccessPlanMilestone) MilestoneState(planID, milestoneID string) (Milestone, bool) {
	return Milestone{}, false
}

// SnapshotPlan returns the plan, current baseline and milestone evidence state.
func (m *SuccessPlanMilestone) SnapshotPlan(planID string) (PlanSnapshot, error) {
	return PlanSnapshot{}, errNotImplemented
}

// Snapshot serialises every plan, baseline and milestone.
func (m *SuccessPlanMilestone) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (m *SuccessPlanMilestone) Restore(data []byte) error {
	return errNotImplemented
}
