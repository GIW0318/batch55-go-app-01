package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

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
	DecisionActionRelease                  = "release"
	DecisionReasonMainEffectNotSignificant = "main_effect_not_significant"
	DecisionReasonMainEffectSignificant    = "main_effect_significant"
)

// Frozen grouping-rule dialects understood by the mutual-exclusion resolver.
const (
	groupingRulePriority   = "priority"
	groupingRuleFirstMatch = "first_match"
	groupingRuleFirst      = "first"
	groupingRuleOrder      = "order"
	groupingRuleLastMatch  = "last_match"
	groupingRuleLast       = "last"
	defaultMaxSubgroups    = 5
	snapshotFormatVersion  = 1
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

// mainEffectRecord is the preregistered main-effect verdict for one experiment.
type mainEffectRecord struct {
	Direction   string `json:"direction"`
	Significant bool   `json:"significant"`
}

// experimentBook is the single critical-section ledger of one experiment:
// hypotheses, the account/dimension grouping table, both result zones and the
// main-effect record live together so every update is atomic.
type experimentBook struct {
	id          string
	locked      bool
	started     bool
	hypotheses  []*Hypothesis
	keyToHypID  map[string]string
	assignments []Assignment
	assignIndex map[string]map[string]int
	confirmed   []Finding
	exploratory []Finding
	mainEffect  *mainEffectRecord
}

// snapshotBook is the serializable view of one experiment book.
type snapshotBook struct {
	ExperimentID string            `json:"experiment_id"`
	Locked       bool              `json:"locked"`
	Started      bool              `json:"started"`
	Hypotheses   []Hypothesis      `json:"hypotheses"`
	Assignments  []Assignment      `json:"assignments"`
	Confirmed    []Finding         `json:"confirmed"`
	Exploratory  []Finding         `json:"exploratory"`
	MainEffect   *mainEffectRecord `json:"main_effect,omitempty"`
}

// snapshotData is the complete snapshot payload.
type snapshotData struct {
	Version      int            `json:"version"`
	MaxSubgroups int            `json:"max_subgroups"`
	HypSeq       int            `json:"hyp_seq"`
	FindingSeq   int            `json:"finding_seq"`
	Books        []snapshotBook `json:"books"`
}

// GrowthSubgroupPreregistration owns hypotheses, assignments and finding zones.
type GrowthSubgroupPreregistration struct {
	mu           sync.RWMutex
	maxSubgroups int
	hypSeq       int
	findingSeq   int
	books        map[string]*experimentBook
	hypByID      map[string]*Hypothesis
}

// NewGrowthSubgroupPreregistration creates an empty analysis plan book.
// maxSubgroups is the per-experiment preregistration cap; a non-positive value
// falls back to the hard business cap of five.
func NewGrowthSubgroupPreregistration(maxSubgroups int) *GrowthSubgroupPreregistration {
	if maxSubgroups <= 0 {
		maxSubgroups = defaultMaxSubgroups
	}
	return &GrowthSubgroupPreregistration{
		maxSubgroups: maxSubgroups,
		books:        make(map[string]*experimentBook),
		hypByID:      make(map[string]*Hypothesis),
	}
}

func subgroupKey(dimension, value string) string {
	return dimension + "\x00" + value
}

// bookLocked returns the experiment ledger, creating it when requested. The
// caller must hold g.mu (write lock for mutations).
func (g *GrowthSubgroupPreregistration) bookLocked(experimentID string, create bool) *experimentBook {
	if g.books == nil {
		g.books = make(map[string]*experimentBook)
	}
	book := g.books[experimentID]
	if book == nil && create {
		book = &experimentBook{
			id:          experimentID,
			keyToHypID:  make(map[string]string),
			assignIndex: make(map[string]map[string]int),
		}
		g.books[experimentID] = book
	}
	return book
}

func validateHypothesisInput(h Hypothesis) error {
	if h.ExperimentID == "" || h.Dimension == "" || h.Value == "" ||
		h.Direction == "" || h.GroupingRule == "" {
		return fmt.Errorf("%w: experiment, dimension, value, expected direction and grouping rule are all required", ErrInvalidInput)
	}
	if h.MinSample <= 0 {
		return fmt.Errorf("%w: min sample must be positive, got %d", ErrInvalidInput, h.MinSample)
	}
	return nil
}

func uniqueValues(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

// PreRegister locks one subgroup hypothesis before any subgroup analysis.
func (g *GrowthSubgroupPreregistration) PreRegister(h Hypothesis) (*Hypothesis, error) {
	if err := validateHypothesisInput(h); err != nil {
		return nil, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if g.hypByID == nil {
		g.hypByID = make(map[string]*Hypothesis)
	}
	book := g.bookLocked(h.ExperimentID, true)

	if book.locked {
		return nil, fmt.Errorf("%w: experiment %s", ErrPlanLocked, h.ExperimentID)
	}

	// Rule 12: once the experiment is underway, a brand-new segmentation
	// dimension is rejected; the only recourse is a new experiment.
	if book.started {
		dimensionKnown := false
		for _, hyp := range book.hypotheses {
			if hyp.Dimension == h.Dimension {
				dimensionKnown = true
				break
			}
		}
		if !dimensionKnown {
			return nil, fmt.Errorf("%w: new dimension %q cannot be added mid-experiment; open a new experiment", ErrPlanLocked, h.Dimension)
		}
	}

	key := subgroupKey(h.Dimension, h.Value)
	if _, exists := book.keyToHypID[key]; exists {
		return nil, fmt.Errorf("%w: %s/%s in experiment %s", ErrDuplicateHypothesis, h.Dimension, h.Value, h.ExperimentID)
	}

	if len(book.hypotheses) >= g.maxSubgroups {
		return nil, fmt.Errorf("%w: experiment %s allows at most %d preregistered subgroups", ErrSubgroupLimit, h.ExperimentID, g.maxSubgroups)
	}

	g.hypSeq++
	hypothesis := &Hypothesis{
		ID:           fmt.Sprintf("hyp-%d", g.hypSeq),
		ExperimentID: h.ExperimentID,
		Dimension:    h.Dimension,
		Value:        h.Value,
		Direction:    h.Direction,
		MinSample:    h.MinSample,
		GroupingRule: h.GroupingRule,
		Priority:     h.Priority,
		Status:       HypPreregistered,
		Version:      1,
	}

	book.hypotheses = append(book.hypotheses, hypothesis)
	book.keyToHypID[key] = hypothesis.ID
	g.hypByID[hypothesis.ID] = hypothesis

	result := *hypothesis
	return &result, nil
}

// LockPlan freezes all preregistered hypotheses of one experiment.
func (g *GrowthSubgroupPreregistration) LockPlan(experimentID string) error {
	if experimentID == "" {
		return fmt.Errorf("%w: experiment id is required", ErrInvalidInput)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	book := g.bookLocked(experimentID, true)
	book.locked = true
	return nil
}

// ReviseHypothesis rejects any change to a preregistered hypothesis. The frozen
// identity, expected direction, sample floor and grouping rule are immutable;
// an identical submission is a no-op returning the stored record.
func (g *GrowthSubgroupPreregistration) ReviseHypothesis(h Hypothesis) (*Hypothesis, error) {
	if h.ID == "" {
		return nil, fmt.Errorf("%w: hypothesis id is required", ErrInvalidInput)
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	hypothesis := g.hypByID[h.ID]
	if hypothesis == nil {
		return nil, fmt.Errorf("%w: %s", ErrHypothesisNotFound, h.ID)
	}

	if h.ExperimentID != hypothesis.ExperimentID ||
		h.Dimension != hypothesis.Dimension ||
		h.Value != hypothesis.Value ||
		h.Direction != hypothesis.Direction ||
		h.MinSample != hypothesis.MinSample ||
		h.GroupingRule != hypothesis.GroupingRule ||
		h.Priority != hypothesis.Priority {
		return nil, fmt.Errorf("%w: hypothesis %s", ErrHypothesisImmutable, h.ID)
	}

	result := *hypothesis
	return &result, nil
}

// WithdrawHypothesis marks a preregistered hypothesis void while keeping the
// record and its reason in the ledger.
func (g *GrowthSubgroupPreregistration) WithdrawHypothesis(id, reason string) (*Hypothesis, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: hypothesis id is required", ErrInvalidInput)
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	hypothesis := g.hypByID[id]
	if hypothesis == nil {
		return nil, fmt.Errorf("%w: %s", ErrHypothesisNotFound, id)
	}

	if hypothesis.Status != HypVoid {
		hypothesis.Status = HypVoid
		hypothesis.VoidReason = reason
		hypothesis.Version++
	}

	result := *hypothesis
	return &result, nil
}

// groupCandidate is one simultaneous hit that has a preregistered hypothesis.
type groupCandidate struct {
	value string
	hyp   *Hypothesis
}

// resolveGroupingLocked applies the frozen grouping rules to simultaneous
// matched values. It returns the single chosen value. When the rule cannot
// decide, it returns ErrGroupingAmbiguous together with the involved
// hypotheses so the caller can void them. The caller holds g.mu.
func (g *GrowthSubgroupPreregistration) resolveGroupingLocked(book *experimentBook, dimension string, matchedValues []string) (string, []*Hypothesis, error) {
	distinct := uniqueValues(matchedValues)
	if len(distinct) == 1 {
		return distinct[0], nil, nil
	}

	candidates := make([]groupCandidate, 0, len(distinct))
	for _, value := range distinct {
		if hypID, ok := book.keyToHypID[subgroupKey(dimension, value)]; ok {
			candidates = append(candidates, groupCandidate{value: value, hyp: g.hypByID[hypID]})
		}
	}

	if len(candidates) == 0 {
		return "", nil, ErrGroupingAmbiguous
	}
	if len(candidates) == 1 {
		return candidates[0].value, []*Hypothesis{candidates[0].hyp}, nil
	}

	involved := make([]*Hypothesis, 0, len(candidates))
	rule := candidates[0].hyp.GroupingRule
	for _, candidate := range candidates {
		involved = append(involved, candidate.hyp)
		if candidate.hyp.GroupingRule != rule {
			return "", involved, ErrGroupingAmbiguous
		}
	}

	switch rule {
	case groupingRulePriority:
		// Lower Priority number wins (priority 1 is the highest); an exact
		// tie between the best candidates cannot be broken by the rule.
		winner := candidates[0]
		tied := false
		for _, candidate := range candidates[1:] {
			switch {
			case candidate.hyp.Priority < winner.hyp.Priority:
				winner = candidate
				tied = false
			case candidate.hyp.Priority == winner.hyp.Priority:
				tied = true
			}
		}
		if tied {
			return "", involved, ErrGroupingAmbiguous
		}
		return winner.value, involved, nil

	case groupingRuleFirstMatch, groupingRuleFirst, groupingRuleOrder:
		// The frozen rule explicitly names the first submitted hit.
		return candidates[0].value, involved, nil

	case groupingRuleLastMatch, groupingRuleLast:
		return candidates[len(candidates)-1].value, involved, nil

	default:
		return "", involved, ErrGroupingAmbiguous
	}
}

// AssignAccount binds one account to exactly one value per dimension. Repeating
// the same value is idempotent; a different value never creates a second row.
// Simultaneous hits are resolved through the preregistered grouping rule; an
// unresolvable overlap voids the involved hypotheses and reports ambiguity.
func (g *GrowthSubgroupPreregistration) AssignAccount(experimentID, accountID, dimension string, matchedValues []string) (*Assignment, error) {
	if experimentID == "" || accountID == "" || dimension == "" {
		return nil, fmt.Errorf("%w: experimentID, accountID and dimension are required", ErrInvalidInput)
	}
	if len(matchedValues) == 0 {
		return nil, fmt.Errorf("%w: matchedValues must contain at least one value", ErrInvalidInput)
	}
	for _, value := range matchedValues {
		if value == "" {
			return nil, fmt.Errorf("%w: matched values must not be empty", ErrInvalidInput)
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	book := g.bookLocked(experimentID, true)

	// The grouping table is unique per account and dimension: an existing row
	// is the authoritative binding.
	if dimensions, ok := book.assignIndex[accountID]; ok {
		if index, exists := dimensions[dimension]; exists {
			existing := book.assignments[index]
			for _, value := range matchedValues {
				if value == existing.Value {
					result := existing
					return &result, nil
				}
			}
			return nil, fmt.Errorf("%w: account %s is already grouped as %q in dimension %q", ErrAccountAlreadyGrouped, accountID, existing.Value, dimension)
		}
	}

	chosen, involved, err := g.resolveGroupingLocked(book, dimension, matchedValues)
	if err != nil {
		if errors.Is(err, ErrGroupingAmbiguous) {
			ruleName := ""
			if len(involved) > 0 && involved[0] != nil {
				ruleName = involved[0].GroupingRule
			}
			reason := fmt.Sprintf("grouping ambiguous: simultaneous hits in dimension %q could not be resolved by the frozen grouping rule %q", dimension, ruleName)
			for _, hypothesis := range involved {
				if hypothesis.Status != HypVoid {
					hypothesis.Status = HypVoid
					hypothesis.VoidReason = reason
					hypothesis.Version++
				}
			}
		}
		return nil, err
	}

	assignment := Assignment{
		ExperimentID: experimentID,
		AccountID:    accountID,
		Dimension:    dimension,
		Value:        chosen,
	}
	index := len(book.assignments)
	book.assignments = append(book.assignments, assignment)
	if book.assignIndex[accountID] == nil {
		book.assignIndex[accountID] = make(map[string]int)
	}
	book.assignIndex[accountID][dimension] = index
	book.started = true

	result := assignment
	return &result, nil
}

// CheckSample checks a hypothesis against its preregistered sample floor.
// Below the floor the direction is deliberately left empty.
func (g *GrowthSubgroupPreregistration) CheckSample(hypothesisID string, sampleSize int) (*SampleCheck, error) {
	if hypothesisID == "" {
		return nil, fmt.Errorf("%w: hypothesis id is required", ErrInvalidInput)
	}
	g.mu.RLock()
	defer g.mu.RUnlock()

	hypothesis := g.hypByID[hypothesisID]
	if hypothesis == nil {
		return nil, fmt.Errorf("%w: %s", ErrHypothesisNotFound, hypothesisID)
	}
	if hypothesis.Status == HypVoid {
		return nil, fmt.Errorf("%w: %s", ErrHypothesisVoid, hypothesisID)
	}

	check := &SampleCheck{
		HypothesisID: hypothesis.ID,
		SampleSize:   sampleSize,
		MinSample:    hypothesis.MinSample,
	}
	if sampleSize < hypothesis.MinSample {
		check.Enough = false
		check.Direction = ""
	} else {
		check.Enough = true
		check.Direction = hypothesis.Direction
	}
	return check, nil
}

// EvaluateSubgroup evaluates one subgroup. A preregistered key produces a
// confirmed-track finding (insufficient when the sample floor is not met); an
// unregistered dimension or value is isolated in the exploratory zone.
func (g *GrowthSubgroupPreregistration) EvaluateSubgroup(experimentID, dimension, value string, sampleSize int, observedDirection string) (*Finding, error) {
	if experimentID == "" || dimension == "" || value == "" {
		return nil, fmt.Errorf("%w: experimentID, dimension and value are required", ErrInvalidInput)
	}
	if sampleSize < 0 {
		return nil, fmt.Errorf("%w: sample size must not be negative", ErrInvalidInput)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	book := g.bookLocked(experimentID, true)
	book.started = true

	if hypothesisID, ok := book.keyToHypID[subgroupKey(dimension, value)]; ok {
		hypothesis := g.hypByID[hypothesisID]
		if hypothesis.Status == HypVoid {
			return nil, fmt.Errorf("%w: %s/%s", ErrHypothesisVoid, dimension, value)
		}

		g.findingSeq++
		finding := Finding{
			ID:           fmt.Sprintf("find-%d", g.findingSeq),
			ExperimentID: experimentID,
			HypothesisID: hypothesis.ID,
			Dimension:    dimension,
			Value:        value,
			Zone:         ZoneConfirmed,
			SampleSize:   sampleSize,
		}

		if sampleSize < hypothesis.MinSample {
			finding.Status = FindingStatusInsufficient
			finding.Direction = ""
			hypothesis.Status = HypInsufficient
		} else {
			finding.Status = FindingStatusConfirmed
			finding.Direction = observedDirection
			hypothesis.Status = HypAnalyzed
		}

		book.confirmed = append(book.confirmed, finding)
		result := finding
		return &result, nil
	}

	g.findingSeq++
	finding := Finding{
		ID:           fmt.Sprintf("find-%d", g.findingSeq),
		ExperimentID: experimentID,
		Dimension:    dimension,
		Value:        value,
		Zone:         ZoneExploratory,
		Direction:    observedDirection,
		SampleSize:   sampleSize,
		Status:       FindingStatusExploratory,
	}
	book.exploratory = append(book.exploratory, finding)

	result := finding
	return &result, nil
}

// MarkExploratory records one exploratory-zone finding. Exploratory records are
// always isolated from the confirmed zone and from release decisions.
func (g *GrowthSubgroupPreregistration) MarkExploratory(experimentID, dimension, value string, sampleSize int, direction string) (*Finding, error) {
	if experimentID == "" || dimension == "" || value == "" {
		return nil, fmt.Errorf("%w: experimentID, dimension and value are required", ErrInvalidInput)
	}
	if sampleSize < 0 {
		return nil, fmt.Errorf("%w: sample size must not be negative", ErrInvalidInput)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	book := g.bookLocked(experimentID, true)
	book.started = true

	g.findingSeq++
	finding := Finding{
		ID:           fmt.Sprintf("find-%d", g.findingSeq),
		ExperimentID: experimentID,
		Dimension:    dimension,
		Value:        value,
		Zone:         ZoneExploratory,
		Direction:    direction,
		SampleSize:   sampleSize,
		Status:       FindingStatusExploratory,
	}
	book.exploratory = append(book.exploratory, finding)

	result := finding
	return &result, nil
}

// ReportFindings returns confirmed and exploratory findings in separate slices;
// each slice is non-nil and explicitly empty when its zone has no records.
func (g *GrowthSubgroupPreregistration) ReportFindings(experimentID string) (*FindingsReport, error) {
	if experimentID == "" {
		return nil, fmt.Errorf("%w: experiment id is required", ErrInvalidInput)
	}
	g.mu.RLock()
	defer g.mu.RUnlock()

	report := &FindingsReport{
		Confirmed:   make([]Finding, 0),
		Exploratory: make([]Finding, 0),
	}
	if book := g.books[experimentID]; book != nil {
		report.Confirmed = append(report.Confirmed, book.confirmed...)
		report.Exploratory = append(report.Exploratory, book.exploratory...)
	}
	return report, nil
}

// RecordMainEffect records the preregistered main effect that drives release.
func (g *GrowthSubgroupPreregistration) RecordMainEffect(experimentID, direction string, significant bool) error {
	if experimentID == "" {
		return fmt.Errorf("%w: experiment id is required", ErrInvalidInput)
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	book := g.bookLocked(experimentID, true)
	book.mainEffect = &mainEffectRecord{Direction: direction, Significant: significant}
	book.started = true
	return nil
}

// DecideRelease returns the release decision based only on the preregistered
// main effect. Exploratory findings and subgroup conflicts never change it.
func (g *GrowthSubgroupPreregistration) DecideRelease(experimentID string) (*Decision, error) {
	if experimentID == "" {
		return nil, fmt.Errorf("%w: experiment id is required", ErrInvalidInput)
	}
	g.mu.RLock()
	defer g.mu.RUnlock()

	book := g.books[experimentID]
	if book == nil || book.mainEffect == nil {
		return nil, fmt.Errorf("%w: experiment %s", ErrMainEffectMissing, experimentID)
	}

	decision := &Decision{ExperimentID: experimentID}
	if book.mainEffect.Significant {
		decision.Action = DecisionActionRelease
		decision.Reason = DecisionReasonMainEffectSignificant
	} else {
		decision.Action = DecisionActionHold
		decision.Reason = DecisionReasonMainEffectNotSignificant
	}
	return decision, nil
}

// Hypotheses lists all hypotheses of one experiment in registration order.
func (g *GrowthSubgroupPreregistration) Hypotheses(experimentID string) []Hypothesis {
	g.mu.RLock()
	defer g.mu.RUnlock()

	result := make([]Hypothesis, 0)
	if book := g.books[experimentID]; book != nil {
		for _, hypothesis := range book.hypotheses {
			result = append(result, *hypothesis)
		}
	}
	return result
}

// Assignments lists all account assignment rows of one experiment.
func (g *GrowthSubgroupPreregistration) Assignments(experimentID string) []Assignment {
	g.mu.RLock()
	defer g.mu.RUnlock()

	result := make([]Assignment, 0)
	if book := g.books[experimentID]; book != nil {
		result = append(result, book.assignments...)
	}
	return result
}

// Snapshot exports the complete plan book: hypotheses, lock state, grouping
// table, both result zones and the main-effect record.
func (g *GrowthSubgroupPreregistration) Snapshot() ([]byte, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	snapshot := snapshotData{
		Version:      snapshotFormatVersion,
		MaxSubgroups: g.maxSubgroups,
		HypSeq:       g.hypSeq,
		FindingSeq:   g.findingSeq,
		Books:        make([]snapshotBook, 0, len(g.books)),
	}

	experimentIDs := make([]string, 0, len(g.books))
	for experimentID := range g.books {
		experimentIDs = append(experimentIDs, experimentID)
	}
	sort.Strings(experimentIDs)

	for _, experimentID := range experimentIDs {
		book := g.books[experimentID]
		exported := snapshotBook{
			ExperimentID: book.id,
			Locked:       book.locked,
			Started:      book.started,
			Hypotheses:   make([]Hypothesis, 0, len(book.hypotheses)),
			Assignments:  append(make([]Assignment, 0, len(book.assignments)), book.assignments...),
			Confirmed:    append(make([]Finding, 0, len(book.confirmed)), book.confirmed...),
			Exploratory:  append(make([]Finding, 0, len(book.exploratory)), book.exploratory...),
		}
		for _, hypothesis := range book.hypotheses {
			exported.Hypotheses = append(exported.Hypotheses, *hypothesis)
		}
		if book.mainEffect != nil {
			mainEffect := *book.mainEffect
			exported.MainEffect = &mainEffect
		}
		snapshot.Books = append(snapshot.Books, exported)
	}

	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("snapshot encode: %w", err)
	}
	return data, nil
}

func validateSnapshot(snapshot *snapshotData) error {
	if snapshot.Version != snapshotFormatVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrInvalidInput, snapshot.Version)
	}

	seenBooks := make(map[string]struct{}, len(snapshot.Books))
	seenHypotheses := make(map[string]struct{})
	for _, book := range snapshot.Books {
		if book.ExperimentID == "" {
			return fmt.Errorf("%w: snapshot contains an experiment without an id", ErrInvalidInput)
		}
		if _, exists := seenBooks[book.ExperimentID]; exists {
			return fmt.Errorf("%w: duplicate experiment %q in snapshot", ErrInvalidInput, book.ExperimentID)
		}
		seenBooks[book.ExperimentID] = struct{}{}

		for _, hypothesis := range book.Hypotheses {
			if hypothesis.ID == "" {
				return fmt.Errorf("%w: snapshot contains a hypothesis without an id", ErrInvalidInput)
			}
			if _, exists := seenHypotheses[hypothesis.ID]; exists {
				return fmt.Errorf("%w: duplicate hypothesis id %q in snapshot", ErrInvalidInput, hypothesis.ID)
			}
			seenHypotheses[hypothesis.ID] = struct{}{}
			if hypothesis.ExperimentID != "" && hypothesis.ExperimentID != book.ExperimentID {
				return fmt.Errorf("%w: hypothesis %q belongs to a mismatched experiment", ErrInvalidInput, hypothesis.ID)
			}
		}

		assignmentKeys := make(map[string]struct{})
		for _, assignment := range book.Assignments {
			if assignment.AccountID == "" || assignment.Dimension == "" || assignment.Value == "" {
				return fmt.Errorf("%w: snapshot contains an invalid assignment", ErrInvalidInput)
			}
			key := assignment.AccountID + "\x00" + assignment.Dimension
			if _, exists := assignmentKeys[key]; exists {
				return fmt.Errorf("%w: snapshot contains duplicate grouping row for account %q in dimension %q", ErrInvalidInput, assignment.AccountID, assignment.Dimension)
			}
			assignmentKeys[key] = struct{}{}
		}
	}
	return nil
}

// Restore replaces the plan book from a snapshot. The payload is fully parsed
// and validated before any live state is touched, so a corrupt payload returns
// ErrInvalidInput and leaves the current book unchanged (all-or-nothing).
func (g *GrowthSubgroupPreregistration) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("%w: empty snapshot payload", ErrInvalidInput)
	}

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: malformed snapshot payload: %v", ErrInvalidInput, err)
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return err
	}

	books := make(map[string]*experimentBook, len(snapshot.Books))
	hypByID := make(map[string]*Hypothesis)

	for _, exported := range snapshot.Books {
		book := &experimentBook{
			id:          exported.ExperimentID,
			locked:      exported.Locked,
			started:     exported.Started,
			keyToHypID:  make(map[string]string),
			assignIndex: make(map[string]map[string]int),
		}

		for _, stored := range exported.Hypotheses {
			hypothesis := stored
			book.hypotheses = append(book.hypotheses, &hypothesis)
			hypByID[hypothesis.ID] = book.hypotheses[len(book.hypotheses)-1]
			book.keyToHypID[subgroupKey(hypothesis.Dimension, hypothesis.Value)] = hypothesis.ID
		}

		book.assignments = append(book.assignments, exported.Assignments...)
		for index, assignment := range book.assignments {
			if book.assignIndex[assignment.AccountID] == nil {
				book.assignIndex[assignment.AccountID] = make(map[string]int)
			}
			book.assignIndex[assignment.AccountID][assignment.Dimension] = index
		}

		book.confirmed = append(book.confirmed, exported.Confirmed...)
		book.exploratory = append(book.exploratory, exported.Exploratory...)
		if exported.MainEffect != nil {
			mainEffect := *exported.MainEffect
			book.mainEffect = &mainEffect
		}

		books[book.id] = book
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.books = books
	g.hypByID = hypByID
	g.hypSeq = snapshot.HypSeq
	g.findingSeq = snapshot.FindingSeq
	if snapshot.MaxSubgroups > 0 {
		g.maxSubgroups = snapshot.MaxSubgroups
	}
	return nil
}
