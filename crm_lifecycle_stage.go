package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCustomer         = errors.New("invalid customer")
	ErrCaseNotFound            = errors.New("lifecycle case not found")
	ErrCaseExists              = errors.New("lifecycle case already exists")
	ErrCaseClosed              = errors.New("lifecycle case is closed")
	ErrInvalidEvidence         = errors.New("invalid stage evidence")
	ErrEvidenceExpired         = errors.New("stage evidence already expired")
	ErrEvidenceLimit           = errors.New("open evidence limit reached")
	ErrInvalidStage            = errors.New("invalid lifecycle stage")
	ErrStageNotNext            = errors.New("stage is not the next lifecycle stage")
	ErrEvidenceInsufficient    = errors.New("stage evidence is insufficient")
	ErrEvidenceVersionMismatch = errors.New("evidence bundle version mismatch")
	ErrRollbackPending         = errors.New("rollback request already pending")
	ErrRollbackNotFound        = errors.New("rollback request not found")
	ErrInvalidRollback         = errors.New("invalid rollback request")
	ErrNoRollbackTarget        = errors.New("stage cannot roll back")
	ErrBadSnapshot             = errors.New("malformed lifecycle snapshot")
)

// Lifecycle stages in advancing order.
const (
	StagePotential = "potential"
	StageActive    = "active"
	StageMature    = "mature"
	StageAtRisk    = "at_risk"
	StageChurn     = "churn"
	StageRegained  = "regained"
)

// Case statuses.
const (
	CaseStatusActive = "active"
	CaseStatusClosed = "closed"
)

// Stage change kinds.
const (
	ChangeAdvance  = "advance"
	ChangeRollback = "rollback"
)

// Rollback request states.
const (
	RollbackPending = "pending"
	RollbackApplied = "applied"
	RollbackMerged  = "merged"
)

// StageConfig carries the hard limits and cooldown of the module.
type StageConfig struct {
	MaxOpenEvidence  int
	MaxHistory       int
	RequiredEvidence int
	RollbackCooldown time.Duration
}

// StageEvidence is one piece of evidence bound to a target stage and version.
type StageEvidence struct {
	EvidenceID  string
	CustomerID  string
	TargetStage string
	Version     int
	ValidFrom   time.Time
	ValidUntil  time.Time
	Note        string
}

// LifecycleStageCase is the per-customer stage record.
type LifecycleStageCase struct {
	CustomerID            string
	CurrentStage          string
	Status                string
	OpenedAt              time.Time
	LastChangedAt         time.Time
	ClosedReason          string
	RollbackCooldownUntil time.Time
	LastRollbackRequestID string
}

// Evaluation is the evidence snapshot used by one advance judgment.
type Evaluation struct {
	CustomerID      string
	CurrentStage    string
	TargetStage     string
	Ready           bool
	Required        int
	ValidEvidence   []string
	ExpiredEvidence []string
	BundleVersion   int
	Missing         int
}

// AdvanceResult reports one stage advance attempt.
type AdvanceResult struct {
	CustomerID    string
	FromStage     string
	ToStage       string
	BundleVersion int
	Applied       bool
	Same          bool
}

// RollbackRequest is a one-step rollback ticket.
type RollbackRequest struct {
	RequestID   string
	CustomerID  string
	FromStage   string
	ToStage     string
	Reason      string
	State       string
	Merged      bool
	RequestedAt time.Time
	AppliedAt   time.Time
}

// StageChange is one entry of the append-only stage history.
type StageChange struct {
	Seq           int
	CustomerID    string
	Kind          string
	FromStage     string
	ToStage       string
	BundleVersion int
	RequestID     string
	At            time.Time
}

// CrmLifecycleStage owns lifecycle cases, evidence and stage history.
type CrmLifecycleStage struct {
	cfg StageConfig
	now time.Time
}

// NewCrmLifecycleStage builds an empty module with the given limits.
func NewCrmLifecycleStage(cfg StageConfig) *CrmLifecycleStage {
	return &CrmLifecycleStage{cfg: cfg}
}

// Config returns the limits the module was built with.
func (c *CrmLifecycleStage) Config() StageConfig {
	return c.cfg
}

// SetNow moves the module clock used by evidence and cooldown judgments.
func (c *CrmLifecycleStage) SetNow(now time.Time) {
	c.now = now
}

// OpenCase registers a customer at the potential stage.
func (c *CrmLifecycleStage) OpenCase(customerID string) (LifecycleStageCase, error) {
	return LifecycleStageCase{}, errNotImplemented
}

// CloseCase closes an active lifecycle case.
func (c *CrmLifecycleStage) CloseCase(customerID, reason string) (LifecycleStageCase, error) {
	return LifecycleStageCase{}, errNotImplemented
}

// ReactivateCase reopens a closed case and keeps its stage and cooldown.
func (c *CrmLifecycleStage) ReactivateCase(customerID string) (LifecycleStageCase, error) {
	return LifecycleStageCase{}, errNotImplemented
}

// QueryCase returns one lifecycle case.
func (c *CrmLifecycleStage) QueryCase(customerID string) (LifecycleStageCase, bool) {
	return LifecycleStageCase{}, false
}

// AttachEvidence stores one evidence record with its own validity window.
func (c *CrmLifecycleStage) AttachEvidence(customerID string, ev StageEvidence) (StageEvidence, error) {
	return StageEvidence{}, errNotImplemented
}

// Evidence returns the evidence ledger of one customer by evidence identifier.
func (c *CrmLifecycleStage) Evidence(customerID string) ([]StageEvidence, error) {
	return nil, errNotImplemented
}

// Evaluate reads the evidence snapshot for one target stage.
func (c *CrmLifecycleStage) Evaluate(customerID, targetStage string) (Evaluation, error) {
	return Evaluation{}, errNotImplemented
}

// Advance moves the case exactly one stage when the evidence bundle holds.
func (c *CrmLifecycleStage) Advance(customerID, targetStage string, evidenceVersion int) (AdvanceResult, error) {
	return AdvanceResult{}, errNotImplemented
}

// RequestRollback opens a one-step rollback ticket.
func (c *CrmLifecycleStage) RequestRollback(customerID, reason string) (RollbackRequest, error) {
	return RollbackRequest{}, errNotImplemented
}

// ConfirmRollback applies a pending rollback ticket.
func (c *CrmLifecycleStage) ConfirmRollback(customerID, requestID string) (RollbackRequest, error) {
	return RollbackRequest{}, errNotImplemented
}

// History returns the retained stage history in sequence order.
func (c *CrmLifecycleStage) History(customerID string) ([]StageChange, error) {
	return nil, errNotImplemented
}

// ArchivedChanges returns stage history moved out of the retention window.
func (c *CrmLifecycleStage) ArchivedChanges(customerID string) ([]StageChange, error) {
	return nil, errNotImplemented
}

// Snapshot serialises cases, evidence, history and cooldowns for recovery.
func (c *CrmLifecycleStage) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (c *CrmLifecycleStage) Restore(data []byte) error {
	return errNotImplemented
}
