package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrAccountNotFound       = errors.New("risk account not found")
	ErrSignalNotFound        = errors.New("risk signal not found")
	ErrInvalidSignal         = errors.New("invalid risk signal")
	ErrSignalLimit           = errors.New("active signal limit exceeded")
	ErrThresholdNotMet       = errors.New("risk threshold not met")
	ErrCaseNotClosable       = errors.New("risk case not closable")
	ErrCaseTerminal          = errors.New("risk case in a terminal state")
	ErrFalsePositiveCooldown = errors.New("false positive cooldown active")
	ErrBadSnapshot           = errors.New("malformed risk case snapshot")
)

// MaxActiveSignals caps the active signals of one account case.
const MaxActiveSignals = 20

// FalsePositiveCooldown is the retry window after a false positive close.
const FalsePositiveCooldown = 30 * 24 * time.Hour

// CaseState is the lifecycle state of one risk case.
type CaseState string

// RenewalOutcome is the recorded renewal result of one account.
type RenewalOutcome string

const (
	CaseStateObserving     CaseState = "observing"
	CaseStateOpen          CaseState = "open"
	CaseStateProcessing    CaseState = "processing"
	CaseStateResolved      CaseState = "resolved"
	CaseStateChurned       CaseState = "churned"
	CaseStateFalsePositive CaseState = "false_positive"
)

const (
	RenewalSuccess   RenewalOutcome = "success"
	RenewalFailure   RenewalOutcome = "failure"
	RenewalCancelled RenewalOutcome = "cancelled"
)

// RiskSignal is one weighted churn signal of an account.
type RiskSignal struct {
	SignalKey string
	AccountID string
	Type      string
	Source    string
	Weight    int
	Active    bool
	CreatedAt time.Time
	ExpiresAt time.Time
}

// RiskContribution is the explainable weight of one signal.
type RiskContribution struct {
	SignalKey string
	Type      string
	Source    string
	Weight    int
	Active    bool
}

// RiskCase is the accumulated risk view of one account.
type RiskCase struct {
	CaseID       string
	AccountID    string
	State        CaseState
	ActiveWeight int
	TotalWeight  int
	SignalCount  int
	OpenedAt     time.Time
	ClosedAt     time.Time
	CloseBasis   string
	Renewal      RenewalOutcome
}

// SuccessRiskSignalCase owns risk signals and their account case.
type SuccessRiskSignalCase struct {
	threshold int
}

// NewSuccessRiskSignalCase builds an empty risk service.
func NewSuccessRiskSignalCase(threshold int) *SuccessRiskSignalCase {
	return &SuccessRiskSignalCase{threshold: threshold}
}

// IngestSignal records one weighted signal; the signal key is idempotent.
func (s *SuccessRiskSignalCase) IngestSignal(accountID, signalKey, signalType, source string, weight int, expiresAt, at time.Time) (RiskSignal, error) {
	return RiskSignal{}, errNotImplemented
}

// Accumulate sums the active signal weights of one account.
func (s *SuccessRiskSignalCase) Accumulate(accountID string, now time.Time) (int, error) {
	return 0, errNotImplemented
}

// OpenCase opens a risk case when the active weight reaches the threshold.
func (s *SuccessRiskSignalCase) OpenCase(accountID string, at time.Time) (RiskCase, error) {
	return RiskCase{}, errNotImplemented
}

// ResolveSignal marks one signal inactive and reduces the case weight.
func (s *SuccessRiskSignalCase) ResolveSignal(signalKey string, at time.Time) error {
	return errNotImplemented
}

// ExpireSignals marks every due signal of one account inactive.
func (s *SuccessRiskSignalCase) ExpireSignals(accountID string, now time.Time) ([]string, error) {
	return nil, errNotImplemented
}

// CloseCase closes a case whose active signal set is empty.
func (s *SuccessRiskSignalCase) CloseCase(accountID, basis string, at time.Time) (RiskCase, error) {
	return RiskCase{}, errNotImplemented
}

// MarkFalsePositive closes a case and starts the false positive cooldown.
func (s *SuccessRiskSignalCase) MarkFalsePositive(accountID string, at time.Time) (RiskCase, error) {
	return RiskCase{}, errNotImplemented
}

// MarkChurned moves a case into the churned terminal state.
func (s *SuccessRiskSignalCase) MarkChurned(accountID, reason string, at time.Time) (RiskCase, error) {
	return RiskCase{}, errNotImplemented
}

// RecordRenewalOutcome records a renewal success, failure or cancellation.
func (s *SuccessRiskSignalCase) RecordRenewalOutcome(accountID string, outcome RenewalOutcome, at time.Time) (RiskCase, error) {
	return RiskCase{}, errNotImplemented
}

// Case returns the current risk case of one account.
func (s *SuccessRiskSignalCase) Case(accountID string) (RiskCase, bool) {
	return RiskCase{}, false
}

// Signal returns one signal by key.
func (s *SuccessRiskSignalCase) Signal(signalKey string) (RiskSignal, bool) {
	return RiskSignal{}, false
}

// ExplainRisk returns the sorted signal contributions and the close basis.
func (s *SuccessRiskSignalCase) ExplainRisk(accountID string) ([]RiskContribution, string, error) {
	return nil, "", errNotImplemented
}

// Snapshot serialises signals, cases, renewals and cooldowns.
func (s *SuccessRiskSignalCase) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (s *SuccessRiskSignalCase) Restore(data []byte) error {
	return errNotImplemented
}
