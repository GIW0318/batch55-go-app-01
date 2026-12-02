package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCycle    = errors.New("invalid churn cycle")
	ErrCycleExists     = errors.New("churn cycle already exists")
	ErrCycleOpen       = errors.New("customer already has an open churn cycle")
	ErrCycleNotFound   = errors.New("churn cycle not found")
	ErrCycleClosed     = errors.New("churn cycle is closed")
	ErrCooldownActive  = errors.New("winback cooldown is still active")
	ErrSnapshotMissing = errors.New("contract terms snapshot is missing")
	ErrQuoteNotFound   = errors.New("winback quote not found")
	ErrQuoteClosed     = errors.New("winback quote is already closed")
	ErrInvalidPolicy   = errors.New("invalid policy version")
	ErrBadSnapshot     = errors.New("malformed winback snapshot")
)

// Churn cycle states.
const (
	CycleStateCooling   = "cooling"
	CycleStateEligible  = "eligible"
	CycleStateWonBack   = "won_back"
	CycleStateAbandoned = "abandoned"
)

// Terms snapshot states.
const (
	SnapshotStateFrozen  = "frozen"
	SnapshotStateMissing = "missing"
)

// Winback quote states.
const (
	QuoteStateDraft    = "draft"
	QuoteStateAccepted = "accepted"
	QuoteStateRejected = "rejected"
)

// WinbackConfig carries the cooling period.
type WinbackConfig struct {
	CoolingDays int
}

// ContractTerms is one customer contract's commercial terms.
type ContractTerms struct {
	Segment         string
	MonthlyPrice    int
	TermMonths      int
	DiscountPercent int
	PolicyVersion   int
}

// Policy is one published commercial policy version.
type Policy struct {
	ID              string
	Segment         string
	Version         int
	MonthlyPrice    int
	TermMonths      int
	DiscountPercent int
}

// TermsSnapshot is the read-only contract snapshot frozen at churn time.
type TermsSnapshot struct {
	State         string
	CapturedAt    time.Time
	Terms         ContractTerms
	PolicyVersion int
}

// ChurnCycle is one customer churn episode.
type ChurnCycle struct {
	CycleID     string
	CustomerID  string
	ChurnedAt   time.Time
	State       string
	Snapshot    TermsSnapshot
	WonBackAt   time.Time
	ClosedAt    time.Time
	CloseReason string
	ContractID  string
}

// WinbackQuote is a winback offer generated from a churn snapshot.
type WinbackQuote struct {
	QuoteID         string
	CycleID         string
	CustomerID      string
	Terms           ContractTerms
	SnapshotState   string
	CreatedAt       time.Time
	State           string
	RejectionReason string
}

// Contract is the new contract produced by a successful winback.
type Contract struct {
	ContractID      string
	CustomerID      string
	Terms           ContractTerms
	EffectiveFrom   time.Time
	PreviousCycleID string
}

// WinbackResult is the atomic outcome of accepting a winback quote.
type WinbackResult struct {
	Cycle    ChurnCycle
	Quote    WinbackQuote
	Contract Contract
}

// Eligibility reports whether one customer's churn cycle can be won back now.
type Eligibility struct {
	CustomerID     string
	CycleID        string
	Eligible       bool
	CooldownEndsAt time.Time
	SnapshotState  string
	Reason         string
}

// EligibilityExplanation explains cooldown, snapshot and unavailability reasons.
type EligibilityExplanation struct {
	CustomerID string
	Cycles     []Eligibility
	Reason     string
}

// SuccessWinbackEligibility governs churn snapshots, cooldown and winback closure.
type SuccessWinbackEligibility struct {
	cfg WinbackConfig
}

// NewSuccessWinbackEligibility builds an empty winback desk.
func NewSuccessWinbackEligibility(cfg WinbackConfig) *SuccessWinbackEligibility {
	return &SuccessWinbackEligibility{cfg: cfg}
}

// Config returns the configured cooling period.
func (s *SuccessWinbackEligibility) Config() WinbackConfig {
	return s.cfg
}

// SetNow moves the winback clock.
func (s *SuccessWinbackEligibility) SetNow(now time.Time) {
}

// MarkChurn opens a churn cycle and freezes the contract terms snapshot.
func (s *SuccessWinbackEligibility) MarkChurn(customerID string, terms *ContractTerms) (ChurnCycle, error) {
	return ChurnCycle{}, errNotImplemented
}

// PublishPolicy records one commercial policy version.
func (s *SuccessWinbackEligibility) PublishPolicy(policy Policy) (Policy, error) {
	return Policy{}, errNotImplemented
}

// CheckCooldown reports whether the customer's churn cycle can be won back.
func (s *SuccessWinbackEligibility) CheckCooldown(customerID string) (Eligibility, error) {
	return Eligibility{}, errNotImplemented
}

// QuoteFromSnapshot creates a winback quote from the frozen churn snapshot.
func (s *SuccessWinbackEligibility) QuoteFromSnapshot(cycleID string) (WinbackQuote, error) {
	return WinbackQuote{}, errNotImplemented
}

// AcceptWinback accepts a quote, creates a contract and closes the cycle.
func (s *SuccessWinbackEligibility) AcceptWinback(quoteID string) (WinbackResult, error) {
	return WinbackResult{}, errNotImplemented
}

// RejectQuote rejects only the current quote and leaves the cycle open.
func (s *SuccessWinbackEligibility) RejectQuote(quoteID, reason string) (WinbackQuote, error) {
	return WinbackQuote{}, errNotImplemented
}

// CloseCycle abandons an open churn cycle.
func (s *SuccessWinbackEligibility) CloseCycle(cycleID, reason string) (ChurnCycle, error) {
	return ChurnCycle{}, errNotImplemented
}

// ExplainEligibility explains cooldown, snapshot state and reasons.
func (s *SuccessWinbackEligibility) ExplainEligibility(customerID string) (EligibilityExplanation, error) {
	return EligibilityExplanation{}, errNotImplemented
}

// CycleState returns a copy of one churn cycle.
func (s *SuccessWinbackEligibility) CycleState(cycleID string) (ChurnCycle, bool) {
	return ChurnCycle{}, false
}

// CyclesForCustomer returns the customer's churn cycles in creation order.
func (s *SuccessWinbackEligibility) CyclesForCustomer(customerID string) []ChurnCycle {
	return nil
}

// ContractFor returns the winback contract generated for a churn cycle.
func (s *SuccessWinbackEligibility) ContractFor(cycleID string) (Contract, bool) {
	return Contract{}, false
}

// Snapshot serialises the winback desk for recovery.
func (s *SuccessWinbackEligibility) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the winback desk content with a snapshot payload.
func (s *SuccessWinbackEligibility) Restore(data []byte) error {
	return errNotImplemented
}
