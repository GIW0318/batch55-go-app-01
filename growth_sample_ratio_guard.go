package task

import "errors"

// MinWindowSample is the fixed minimum recorded count for a usable window.
const MinWindowSample = 1000

// VariantShare is one variant and its pre-registered expected share in basis points.
type VariantShare struct {
	Variant          string
	ShareBasisPoints int
}

// ExperimentConfig is the pre-registered ratio plan for one experiment.
type ExperimentConfig struct {
	Variants                         []VariantShare
	DeviationThresholdBasisPoints    int
	CompletenessToleranceBasisPoints int
}

// WindowCheck is the settlement result of one experiment window.
type WindowCheck struct {
	ExperimentID  string
	Window        int
	ExpectedTotal int
	RecordedTotal int
	Complete      bool
	Status        string
	Imbalanced    bool
	Direction     string
	Streak        int
}

// ImbalanceFlag reports the consecutive same-direction imbalance streak.
type ImbalanceFlag struct {
	ExperimentID string
	Window       int
	Direction    string
	Streak       int
	Confirmed    bool
}

// Verdict is the experiment-level conclusion after confirmation or manual voiding.
type Verdict struct {
	ExperimentID string
	Status       string
	Reason       string
	Window       int
	Conclusion   string
}

// Gap is one variant-level difference found during completeness reconciliation.
type Gap struct {
	Variant    string
	Expected   int
	Recorded   int
	Difference int
	Source     string
}

// CompletenessReport lists the reconciliation gaps of one window.
type CompletenessReport struct {
	ExperimentID string
	Window       int
	Complete     bool
	Gaps         []Gap
}

// ConclusionView is the externally visible experiment conclusion.
type ConclusionView struct {
	ExperimentID string
	Status       string
	Reason       string
	Enrolled     map[string]int
}

// Window statuses.
const (
	WindowNormal       = "normal"
	WindowSuspected    = "suspected"
	WindowInsufficient = "insufficient"
	WindowIncomplete   = "incomplete"
)

// Experiment statuses.
const (
	ExperimentValid  = "valid"
	ExperimentVoided = "voided"
)

// Conclusion statuses.
const (
	ConclusionAvailable    = "available"
	ConclusionUnavailable  = "unavailable"
	ConclusionInsufficient = "insufficient"
)

// VoidReasonRatioImbalance is recorded when three complete windows confirm imbalance.
const VoidReasonRatioImbalance = "ratio_imbalance"

var (
	errNotImplemented = errors.New("not implemented")

	ErrExperimentExists     = errors.New("experiment already registered")
	ErrExperimentNotFound   = errors.New("experiment not found")
	ErrInvalidRatio         = errors.New("variant shares must sum to 10000 basis points")
	ErrInvalidThreshold     = errors.New("deviation threshold must be positive and at most 10000")
	ErrInvalidTolerance     = errors.New("completeness tolerance must be positive and at most 10000")
	ErrWindowOutOfOrder     = errors.New("window is not the next settlement window")
	ErrWindowAlreadyChecked = errors.New("window already settled")
	ErrWindowNotChecked     = errors.New("window has not been settled")
	ErrInsufficientWindows  = errors.New("not enough consecutive complete imbalance windows")
	ErrExperimentVoided     = errors.New("experiment conclusion is voided and irreversible")
	ErrReasonRequired       = errors.New("void reason is required")
	ErrAssignmentConflict   = errors.New("assignment key already recorded for another variant")
	ErrInvalidArgument      = errors.New("invalid argument")
)

// GrowthSampleRatioGuard owns experiment ratio checks and invalidation verdicts.
type GrowthSampleRatioGuard struct{}

// NewGrowthSampleRatioGuard creates an empty ratio guard.
func NewGrowthSampleRatioGuard() *GrowthSampleRatioGuard {
	return &GrowthSampleRatioGuard{}
}

// RegisterExperiment pre-registers one experiment's expected shares and thresholds.
func (g *GrowthSampleRatioGuard) RegisterExperiment(expID string, cfg ExperimentConfig) error {
	return errNotImplemented
}

// EndExperiment closes an experiment that did not reach three complete windows.
func (g *GrowthSampleRatioGuard) EndExperiment(expID string) (ConclusionView, error) {
	return ConclusionView{}, errNotImplemented
}

// CheckWindow reconciles completeness and evaluates one window's actual ratio.
func (g *GrowthSampleRatioGuard) CheckWindow(expID string, window int, expected, recorded map[string]int) (WindowCheck, error) {
	return WindowCheck{}, errNotImplemented
}

// FlagImbalance returns the streak information for a settled window.
func (g *GrowthSampleRatioGuard) FlagImbalance(expID string, window int) (ImbalanceFlag, error) {
	return ImbalanceFlag{}, errNotImplemented
}

// ConfirmInvalid voids an experiment after three consecutive complete imbalance windows.
func (g *GrowthSampleRatioGuard) ConfirmInvalid(expID string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// RecordAssignment records one unique assignment before it is counted.
func (g *GrowthSampleRatioGuard) RecordAssignment(expID, assignmentID, variant string) error {
	return errNotImplemented
}

// AssignmentCount returns the unique assignment count for one variant.
func (g *GrowthSampleRatioGuard) AssignmentCount(expID, variant string) int {
	return 0
}

// VoidConclusion manually voids an experiment conclusion with a reason.
func (g *GrowthSampleRatioGuard) VoidConclusion(expID, reason string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// PauseEnrollment closes enrollment without voiding the conclusion.
func (g *GrowthSampleRatioGuard) PauseEnrollment(expID string) error {
	return errNotImplemented
}

// ResumeEnrollment reopens enrollment unless the experiment is voided.
func (g *GrowthSampleRatioGuard) ResumeEnrollment(expID string) error {
	return errNotImplemented
}

// VerifyCompleteness exposes the expected-versus-recorded gap list for diagnosis.
func (g *GrowthSampleRatioGuard) VerifyCompleteness(expID string, window int) (CompletenessReport, error) {
	return CompletenessReport{}, errNotImplemented
}

// Conclusion returns the current conclusion availability.
func (g *GrowthSampleRatioGuard) Conclusion(expID string) (ConclusionView, error) {
	return ConclusionView{}, errNotImplemented
}

// EnrollmentOpen reports whether new assignments are still accepted.
func (g *GrowthSampleRatioGuard) EnrollmentOpen(expID string) bool {
	return false
}
