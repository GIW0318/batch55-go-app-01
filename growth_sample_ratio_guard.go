package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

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

// EndReasonInsufficientWindows explains an early close with too few judgeable windows.
const EndReasonInsufficientWindows = "fewer_than_three_complete_windows"

// Reconciliation gap sources identify whether a gap is a total or variant difference.
const (
	GapSourceTotal   = "total"
	GapSourceVariant = "variant"
)

// Direction tokens describe the observed deviation of the leading deviating variant.
const (
	DirectionOver  = "over"
	DirectionUnder = "under"
)

// Void operator kinds are retained in the audit state together with the reason.
const (
	VoidOperatorAuto   = "system"
	VoidOperatorManual = "reviewer"
)

var (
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
	ErrEnrollmentClosed     = errors.New("enrollment is closed for this experiment")
)

// windowRecord is the immutable settled evidence of one window: the settlement
// view together with the single canonical reconciliation report and raw counts.
type windowRecord struct {
	check    WindowCheck
	report   CompletenessReport
	expected map[string]int
	recorded map[string]int
}

// experimentState owns the pre-registered plan, settled window evidence, the
// consecutive-direction state machine and the deduplicated assignment ledger.
type experimentState struct {
	id           string
	cfg          ExperimentConfig
	variantOrder []string
	shareByVar   map[string]int

	nextWindow int
	windows    map[int]*windowRecord

	// Streak is the length of the current unbroken run of same-direction
	// suspected-imbalance windows ending at the latest settled window.
	streak        int
	streakDir     string
	streakTrigger int

	enrollmentOpen bool

	voided       bool
	voidReason   string
	voidOperator string
	voidWindow   int
	voidVerdict  *Verdict

	ended     bool
	endStatus string
	endReason string

	assignments map[string]string
	counts      map[string]int
}

// GrowthSampleRatioGuard owns experiment ratio checks and invalidation verdicts.
//
// A single mutex serializes every state transition so that concurrent settlement
// and enrollment calls observe one consistent, fully committed state. Views are
// returned as value copies with copied maps/slices and never alias internal data.
type GrowthSampleRatioGuard struct {
	mu   sync.Mutex
	exps map[string]*experimentState
}

// NewGrowthSampleRatioGuard creates an empty ratio guard.
func NewGrowthSampleRatioGuard() *GrowthSampleRatioGuard {
	return &GrowthSampleRatioGuard{exps: make(map[string]*experimentState)}
}

func (g *GrowthSampleRatioGuard) experimentsLocked() map[string]*experimentState {
	if g.exps == nil {
		g.exps = make(map[string]*experimentState)
	}
	return g.exps
}

func (g *GrowthSampleRatioGuard) experimentLocked(expID string) (*experimentState, error) {
	exp, ok := g.experimentsLocked()[expID]
	if !ok {
		return nil, ErrExperimentNotFound
	}
	return exp, nil
}

// RegisterExperiment pre-registers one experiment's expected shares and thresholds.
// The share sum must be exactly 10000 basis points and both thresholds must be
// positive and within the basis-point range. Experiment IDs are unique.
func (g *GrowthSampleRatioGuard) RegisterExperiment(expID string, cfg ExperimentConfig) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if expID == "" {
		return ErrInvalidArgument
	}
	if _, exists := g.experimentsLocked()[expID]; exists {
		return ErrExperimentExists
	}
	if len(cfg.Variants) == 0 {
		return ErrInvalidRatio
	}

	order := make([]string, 0, len(cfg.Variants))
	shares := make(map[string]int, len(cfg.Variants))
	shareSum := 0
	for _, variant := range cfg.Variants {
		if variant.Variant == "" {
			return ErrInvalidRatio
		}
		if _, duplicated := shares[variant.Variant]; duplicated {
			return ErrInvalidRatio
		}
		if variant.ShareBasisPoints < 0 {
			return ErrInvalidRatio
		}
		order = append(order, variant.Variant)
		shares[variant.Variant] = variant.ShareBasisPoints
		shareSum += variant.ShareBasisPoints
	}
	if shareSum != 10000 {
		return ErrInvalidRatio
	}
	if cfg.DeviationThresholdBasisPoints <= 0 || cfg.DeviationThresholdBasisPoints > 10000 {
		return ErrInvalidThreshold
	}
	if cfg.CompletenessToleranceBasisPoints <= 0 || cfg.CompletenessToleranceBasisPoints > 10000 {
		return ErrInvalidTolerance
	}

	registered := ExperimentConfig{
		Variants:                         append([]VariantShare(nil), cfg.Variants...),
		DeviationThresholdBasisPoints:    cfg.DeviationThresholdBasisPoints,
		CompletenessToleranceBasisPoints: cfg.CompletenessToleranceBasisPoints,
	}
	g.exps[expID] = &experimentState{
		id:             expID,
		cfg:            registered,
		variantOrder:   order,
		shareByVar:     shares,
		nextWindow:     1,
		windows:        make(map[int]*windowRecord),
		enrollmentOpen: true,
		assignments:    make(map[string]string),
		counts:         make(map[string]int),
	}
	return nil
}

// EndExperiment closes an experiment that did not reach a valid void chain.
// With fewer than three judgeable complete windows the conclusion is marked
// insufficient; it is never marked unavailable here.
func (g *GrowthSampleRatioGuard) EndExperiment(expID string) (ConclusionView, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return ConclusionView{}, err
	}
	if exp.voided || exp.ended {
		return exp.conclusionViewLocked(), nil
	}

	completeUsable := 0
	for _, record := range exp.windows {
		if record.check.Status == WindowNormal || record.check.Status == WindowSuspected {
			completeUsable++
		}
	}

	exp.ended = true
	if completeUsable < 3 {
		exp.endStatus = ConclusionInsufficient
		exp.endReason = EndReasonInsufficientWindows
	} else {
		exp.endStatus = ConclusionAvailable
		exp.endReason = ""
	}
	return exp.conclusionViewLocked(), nil
}

// CheckWindow settles one window in strict numbering order. The reconciliation
// result is computed once, stored as evidence and reused by VerifyCompleteness.
func (g *GrowthSampleRatioGuard) CheckWindow(expID string, window int, expected, recorded map[string]int) (WindowCheck, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return WindowCheck{}, err
	}
	if exp.voided {
		return WindowCheck{}, ErrExperimentVoided
	}
	if _, settled := exp.windows[window]; settled {
		return WindowCheck{}, ErrWindowAlreadyChecked
	}
	if window != exp.nextWindow {
		return WindowCheck{}, ErrWindowOutOfOrder
	}

	report := reconcileWindow(exp, window, expected, recorded)
	check := WindowCheck{
		ExperimentID:  expID,
		Window:        window,
		ExpectedTotal: sumCounts(expected),
		RecordedTotal: sumCounts(recorded),
		Complete:      report.Complete,
	}

	switch {
	case !report.Complete:
		// Missing/unreconciled evidence: the window is undecidable and breaks
		// the consecutive sequence; its raw counts remain stored for diagnosis.
		check.Status = WindowIncomplete
		exp.resetStreakLocked()
	case check.RecordedTotal < MinWindowSample:
		// Too few samples: not a normal ratio, but never a void trigger.
		check.Status = WindowInsufficient
		exp.resetStreakLocked()
	default:
		imbalanced, direction := evaluateRatio(exp.cfg, recorded, check.RecordedTotal)
		check.Imbalanced = imbalanced
		check.Direction = direction
		if imbalanced {
			check.Status = WindowSuspected
			exp.advanceStreakLocked(direction, window)
		} else {
			check.Status = WindowNormal
			exp.resetStreakLocked()
		}
	}
	check.Streak = exp.streak

	exp.windows[window] = &windowRecord{
		check:    check,
		report:   report,
		expected: cloneIntMap(expected),
		recorded: cloneIntMap(recorded),
	}
	exp.nextWindow++
	return check, nil
}

// FlagImbalance returns the stored streak information of a settled window.
// It never recomputes a result.
func (g *GrowthSampleRatioGuard) FlagImbalance(expID string, window int) (ImbalanceFlag, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return ImbalanceFlag{}, err
	}
	record, ok := exp.windows[window]
	if !ok {
		return ImbalanceFlag{}, ErrWindowNotChecked
	}
	check := record.check
	return ImbalanceFlag{
		ExperimentID: expID,
		Window:       window,
		Direction:    check.Direction,
		Streak:       check.Streak,
		Confirmed:    check.Imbalanced && check.Streak >= 3,
	}, nil
}

// ConfirmInvalid voids the experiment only when the current unbroken chain is
// three complete, sufficiently sampled windows with the same imbalance direction.
func (g *GrowthSampleRatioGuard) ConfirmInvalid(expID string) (Verdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return Verdict{}, err
	}
	if exp.voided {
		return Verdict{}, ErrExperimentVoided
	}
	if exp.streak < 3 || exp.streakDir == "" {
		return Verdict{}, ErrInsufficientWindows
	}

	triggerWindow := exp.streakTrigger
	if triggerWindow <= 0 {
		triggerWindow = exp.nextWindow - 1
	}
	verdict := Verdict{
		ExperimentID: expID,
		Status:       ExperimentVoided,
		Reason:       VoidReasonRatioImbalance,
		Window:       triggerWindow,
		Conclusion:   ConclusionUnavailable,
	}
	exp.applyVoidLocked(verdict, VoidOperatorAuto)
	return verdict, nil
}

// RecordAssignment records one unique assignment key before it is counted.
// Repeated reports with the same key and variant are idempotent; the same key
// bound to another variant is a conflict and is never counted twice.
func (g *GrowthSampleRatioGuard) RecordAssignment(expID, assignmentID, variant string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return err
	}
	if assignmentID == "" || variant == "" {
		return ErrInvalidArgument
	}
	if exp.voided {
		return ErrExperimentVoided
	}
	if !exp.enrollmentOpen {
		return ErrEnrollmentClosed
	}
	if existing, recorded := exp.assignments[assignmentID]; recorded {
		if existing == variant {
			return nil
		}
		return ErrAssignmentConflict
	}
	exp.assignments[assignmentID] = variant
	exp.counts[variant]++
	return nil
}

// AssignmentCount returns the number of unique assignments for one variant.
func (g *GrowthSampleRatioGuard) AssignmentCount(expID, variant string) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, ok := g.experimentsLocked()[expID]
	if !ok {
		return 0
	}
	return exp.counts[variant]
}

// VoidConclusion manually voids an experiment conclusion. A non-empty reason is
// mandatory; assignment data is never deleted.
func (g *GrowthSampleRatioGuard) VoidConclusion(expID, reason string) (Verdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return Verdict{}, err
	}
	if strings.TrimSpace(reason) == "" {
		return Verdict{}, ErrReasonRequired
	}
	if exp.voided {
		return Verdict{}, ErrExperimentVoided
	}

	triggerWindow := exp.nextWindow - 1
	if triggerWindow < 0 {
		triggerWindow = 0
	}
	verdict := Verdict{
		ExperimentID: expID,
		Status:       ExperimentVoided,
		Reason:       reason,
		Window:       triggerWindow,
		Conclusion:   ConclusionUnavailable,
	}
	exp.applyVoidLocked(verdict, VoidOperatorManual)
	return verdict, nil
}

// PauseEnrollment closes intake without changing the conclusion state.
func (g *GrowthSampleRatioGuard) PauseEnrollment(expID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return err
	}
	if exp.voided {
		return ErrExperimentVoided
	}
	exp.enrollmentOpen = false
	return nil
}

// ResumeEnrollment reopens intake for a non-voided experiment. A voided
// experiment is irreversible and can never resume.
func (g *GrowthSampleRatioGuard) ResumeEnrollment(expID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return err
	}
	if exp.voided {
		return ErrExperimentVoided
	}
	exp.enrollmentOpen = true
	return nil
}

// VerifyCompleteness returns the canonical reconciliation report stored when the
// window was settled, so diagnosis and the settlement view share one result.
func (g *GrowthSampleRatioGuard) VerifyCompleteness(expID string, window int) (CompletenessReport, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return CompletenessReport{}, err
	}
	record, ok := exp.windows[window]
	if !ok {
		return CompletenessReport{}, ErrWindowNotChecked
	}
	report := record.report
	report.Gaps = cloneGaps(record.report.Gaps)
	return report, nil
}

// Conclusion returns a consistent snapshot of the experiment conclusion.
func (g *GrowthSampleRatioGuard) Conclusion(expID string) (ConclusionView, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, err := g.experimentLocked(expID)
	if err != nil {
		return ConclusionView{}, err
	}
	return exp.conclusionViewLocked(), nil
}

// EnrollmentOpen reports whether new assignments are currently accepted.
func (g *GrowthSampleRatioGuard) EnrollmentOpen(expID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()

	exp, ok := g.experimentsLocked()[expID]
	if !ok {
		return false
	}
	return exp.enrollmentOpen
}

func (e *experimentState) applyVoidLocked(verdict Verdict, operator string) {
	e.voided = true
	e.enrollmentOpen = false
	e.voidReason = verdict.Reason
	e.voidOperator = operator
	e.voidWindow = verdict.Window
	e.voidVerdict = &verdict
	e.resetStreakLocked()
}

func (e *experimentState) resetStreakLocked() {
	e.streak = 0
	e.streakDir = ""
	e.streakTrigger = 0
}

// advanceStreakLocked extends the current same-direction run or starts a new
// run at one. Direction changes never accumulate into the previous run.
func (e *experimentState) advanceStreakLocked(direction string, window int) {
	if e.streakDir == direction && e.streak > 0 {
		e.streak++
		if e.streak == 3 {
			e.streakTrigger = window
		}
		return
	}
	e.streak = 1
	e.streakDir = direction
	e.streakTrigger = 0
}

func (e *experimentState) conclusionViewLocked() ConclusionView {
	enrolled := make(map[string]int, len(e.counts))
	for variant, count := range e.counts {
		enrolled[variant] = count
	}
	view := ConclusionView{ExperimentID: e.id, Enrolled: enrolled}
	switch {
	case e.voided:
		view.Status = ConclusionUnavailable
		view.Reason = e.voidReason
	case e.ended:
		view.Status = e.endStatus
		view.Reason = e.endReason
	default:
		view.Status = ConclusionAvailable
	}
	return view
}

// reconcileWindow compares totals and every variant row against the expected
// counts. Rows with a nonzero count difference become gaps; a row whose
// relative basis-point drift exceeds the registered tolerance makes the window
// undecidable.
func reconcileWindow(exp *experimentState, window int, expected, recorded map[string]int) CompletenessReport {
	expectedTotal := sumCounts(expected)
	recordedTotal := sumCounts(recorded)
	tolerance := exp.cfg.CompletenessToleranceBasisPoints

	gaps := make([]Gap, 0)
	complete := true

	totalDifference := recordedTotal - expectedTotal
	if totalDifference != 0 {
		gaps = append(gaps, Gap{
			Variant:    "",
			Expected:   expectedTotal,
			Recorded:   recordedTotal,
			Difference: totalDifference,
			Source:     GapSourceTotal,
		})
		if relativeBasisPoints(expectedTotal, recordedTotal) > tolerance {
			complete = false
		}
	}

	names := make([]string, 0, len(exp.variantOrder)+len(expected)+len(recorded))
	seen := make(map[string]struct{}, len(exp.variantOrder)+len(expected)+len(recorded))
	for _, variant := range exp.variantOrder {
		if _, ok := seen[variant]; ok {
			continue
		}
		seen[variant] = struct{}{}
		names = append(names, variant)
	}
	extra := make([]string, 0)
	for variant := range expected {
		if _, ok := seen[variant]; !ok {
			extra = append(extra, variant)
		}
	}
	for variant := range recorded {
		if _, ok := seen[variant]; !ok {
			extra = append(extra, variant)
		}
	}
	sort.Strings(extra)
	names = append(names, extra...)

	for _, variant := range names {
		expectedCount := expected[variant]
		recordedCount := recorded[variant]
		difference := recordedCount - expectedCount
		if difference == 0 {
			continue
		}
		gaps = append(gaps, Gap{
			Variant:    variant,
			Expected:   expectedCount,
			Recorded:   recordedCount,
			Difference: difference,
			Source:     GapSourceVariant,
		})
		if relativeBasisPoints(expectedCount, recordedCount) > tolerance {
			complete = false
		}
	}

	return CompletenessReport{
		ExperimentID: exp.id,
		Window:       window,
		Complete:     complete,
		Gaps:         gaps,
	}
}

// relativeBasisPoints returns |recorded-expected| as basis points of the
// expected baseline. A missing baseline with any recorded difference is treated
// as a full 10000-basis-point drift.
func relativeBasisPoints(expected, recorded int) int {
	difference := recorded - expected
	if difference < 0 {
		difference = -difference
	}
	if expected <= 0 {
		if difference == 0 {
			return 0
		}
		return 10000
	}
	return difference * 10000 / expected
}

// evaluateRatio computes actual variant shares in basis points from the
// recorded counts and compares them with the pre-registered shares. The first
// registered variant among the largest exceeding deviations wins, keeping the
// direction series deterministic.
func evaluateRatio(cfg ExperimentConfig, recorded map[string]int, recordedTotal int) (bool, string) {
	if recordedTotal <= 0 {
		return false, ""
	}
	threshold := cfg.DeviationThresholdBasisPoints
	bestVariant := ""
	bestDeviation := 0
	bestAbsolute := 0
	for _, variantShare := range cfg.Variants {
		actualShare := recorded[variantShare.Variant] * 10000 / recordedTotal
		deviation := actualShare - variantShare.ShareBasisPoints
		absolute := deviation
		if absolute < 0 {
			absolute = -absolute
		}
		if absolute > threshold && absolute > bestAbsolute {
			bestAbsolute = absolute
			bestDeviation = deviation
			bestVariant = variantShare.Variant
		}
	}
	if bestVariant == "" {
		return false, ""
	}
	direction := DirectionOver
	if bestDeviation < 0 {
		direction = DirectionUnder
	}
	return true, direction + ":" + bestVariant
}

func sumCounts(counts map[string]int) int {
	total := 0
	for _, count := range counts {
		total += count
	}
	return total
}

func cloneIntMap(source map[string]int) map[string]int {
	cloned := make(map[string]int, len(source))
	for key, value := range source {
		cloned[key] = value
	}
	return cloned
}

func cloneGaps(source []Gap) []Gap {
	if len(source) == 0 {
		return make([]Gap, 0)
	}
	cloned := make([]Gap, len(source))
	copy(cloned, source)
	return cloned
}
