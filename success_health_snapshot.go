package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Sentinel errors used by the health snapshot service.
var (
	ErrNotImplemented            = errors.New("not implemented")
	ErrInvalidWeights            = errors.New("weights must sum to one and be positive")
	ErrWeightTooHigh             = errors.New("single component weight exceeds forty percent")
	ErrWeightVersionNotFound     = errors.New("weight version not found")
	ErrUnknownComponent          = errors.New("unknown score component")
	ErrInvalidComponentValue     = errors.New("component value must be between zero and one hundred")
	ErrSourceRequired            = errors.New("component source is required")
	ErrInvalidFreshness          = errors.New("component expiry precedes its collection time")
	ErrInsufficientComponents    = errors.New("fewer than three valid components")
	ErrInvalidDate               = errors.New("date must use YYYY-MM-DD")
	ErrSnapshotExists            = errors.New("daily snapshot already exists")
	ErrSnapshotNotFound          = errors.New("health snapshot not found")
	ErrSnapshotAlreadySuperseded = errors.New("health snapshot already superseded")
	ErrSupersedeRequiresNextDay  = errors.New("superseding snapshot must be the next day")
	ErrAccountExists             = errors.New("account already exists")
	ErrAccountNotFound           = errors.New("account not found")
)

// ComponentName identifies one weighted health-score component.
type ComponentName string

const (
	ComponentUsage      ComponentName = "usage"
	ComponentSupport    ComponentName = "support"
	ComponentBilling    ComponentName = "billing"
	ComponentEngagement ComponentName = "engagement"
	ComponentNPS        ComponentName = "nps"
)

// DefaultWeightVersion is the weight set published with the service.
const DefaultWeightVersion = "w1"

// WeightSet is one immutable version of component weights.
type WeightSet struct {
	Version string
	Weights map[ComponentName]float64
}

// ComponentEvidence is one collected component value with source and freshness.
type ComponentEvidence struct {
	Component   ComponentName
	Value       float64
	Source      string
	CollectedAt time.Time
	ExpiresAt   time.Time
}

// ScoreComponent is one component that participated in a snapshot.
type ScoreComponent struct {
	Component ComponentName
	Weight    float64
	Value     float64
	Source    string
}

// SnapshotState is the publication state of a daily snapshot.
type SnapshotState string

const (
	SnapshotPublished  SnapshotState = "published"
	SnapshotSuperseded SnapshotState = "superseded"
)

// AccountHealth is the monitoring state of an account.
type AccountHealth string

const (
	AccountNormal AccountHealth = "normal"
	AccountWatch  AccountHealth = "watch"
	AccountRisk   AccountHealth = "risk"
)

// HealthSnapshot is one published daily health score.
type HealthSnapshot struct {
	ID            string
	AccountID     string
	Date          string
	Score         float64
	Components    []ScoreComponent
	Excluded      []ComponentName
	WeightVersion string
	State         SnapshotState
	SupersededBy  string
	PublishedAt   time.Time
}

// ScoreExplanation lists included and excluded components for one score.
type ScoreExplanation struct {
	Score         float64
	Included      []ScoreComponent
	Excluded      []ComponentName
	WeightVersion string
}

// componentOrder is the canonical order used for evaluation and presentation.
var componentOrder = []ComponentName{
	ComponentUsage,
	ComponentSupport,
	ComponentBilling,
	ComponentEngagement,
	ComponentNPS,
}

// maxComponentWeight is the hard cap: no single component may weigh more than 40%.
const maxComponentWeight = 0.40

// weightSumTolerance accepts decimal weight sets whose floating-point sum drifts
// by a few ulps from exactly one.
const weightSumTolerance = 1e-9

// snapshotIDCounter issues process-unique snapshot identifiers so that IDs stay
// unique even across service instances restored from different dumps.
var snapshotIDCounter atomic.Uint64

func nextSnapshotID() string {
	return fmt.Sprintf("health-snapshot-%d", snapshotIDCounter.Add(1))
}

// defaultWeightSet is the immutable w1 set shipped with the service.
func defaultWeightSet() WeightSet {
	return WeightSet{
		Version: DefaultWeightVersion,
		Weights: map[ComponentName]float64{
			ComponentUsage:      0.30,
			ComponentSupport:    0.25,
			ComponentBilling:    0.20,
			ComponentEngagement: 0.15,
			ComponentNPS:        0.10,
		},
	}
}

func cloneWeights(weights map[ComponentName]float64) map[ComponentName]float64 {
	cloned := make(map[ComponentName]float64, len(weights))
	for component, weight := range weights {
		cloned[component] = weight
	}
	return cloned
}

func cloneScoreComponents(components []ScoreComponent) []ScoreComponent {
	cloned := make([]ScoreComponent, len(components))
	copy(cloned, components)
	return cloned
}

func cloneComponentNames(names []ComponentName) []ComponentName {
	cloned := make([]ComponentName, len(names))
	copy(cloned, names)
	return cloned
}

// cloneHealthSnapshot returns a deep copy so callers can never mutate a stored,
// already-published snapshot through a returned pointer.
func cloneHealthSnapshot(snapshot *HealthSnapshot) *HealthSnapshot {
	if snapshot == nil {
		return nil
	}
	cloned := *snapshot
	cloned.Components = cloneScoreComponents(snapshot.Components)
	cloned.Excluded = cloneComponentNames(snapshot.Excluded)
	return &cloned
}

// validateDate enforces the canonical YYYY-MM-DD form.
func validateDate(date string) (time.Time, error) {
	if len(date) != len("2006-01-02") || date[4] != '-' || date[7] != '-' {
		return time.Time{}, fmt.Errorf("%w: %q", ErrInvalidDate, date)
	}
	parsed, err := time.Parse("2006-01-02", date)
	if err != nil || parsed.Format("2006-01-02") != date {
		return time.Time{}, fmt.Errorf("%w: %q", ErrInvalidDate, date)
	}
	return parsed, nil
}

func isKnownComponent(component ComponentName) bool {
	for _, known := range componentOrder {
		if component == known {
			return true
		}
	}
	return false
}

// validateWeights enforces the weight-version contract: every component is known
// and positively weighted, no single weight exceeds forty percent, and the full
// set sums to one. A failing set is never registered.
func validateWeights(weights map[ComponentName]float64) error {
	if len(weights) == 0 {
		return fmt.Errorf("%w: weight set is empty", ErrInvalidWeights)
	}
	total := 0.0
	for component, weight := range weights {
		if !isKnownComponent(component) {
			return fmt.Errorf("%w: %q", ErrUnknownComponent, string(component))
		}
		if math.IsNaN(weight) || math.IsInf(weight, 0) || weight <= 0 {
			return fmt.Errorf("%w: component %q weight must be positive", ErrInvalidWeights, string(component))
		}
		if weight > maxComponentWeight {
			return fmt.Errorf("%w: component %q weight %.4f", ErrWeightTooHigh, string(component), weight)
		}
		total += weight
	}
	if math.Abs(total-1) > weightSumTolerance {
		return fmt.Errorf("%w: weights sum to %.12f, want 1", ErrInvalidWeights, total)
	}
	return nil
}

// evidenceIsValid reports whether evidence participates at the evaluation
// instant: it must have been collected by then and must not have expired.
// Expiry is inclusive of the expiry instant (at ExpiresAt the evidence is stale).
func evidenceIsValid(evidence ComponentEvidence, now time.Time) bool {
	if now.Before(evidence.CollectedAt) {
		return false
	}
	return now.Before(evidence.ExpiresAt)
}

// accountHealthForScore maps a frozen total score to the monitoring state.
func accountHealthForScore(score float64) AccountHealth {
	switch {
	case score >= 75:
		return AccountNormal
	case score >= 50:
		return AccountWatch
	default:
		return AccountRisk
	}
}

// persistedState is the JSON shape produced by Dump and consumed by Load.
type persistedState struct {
	CurrentVersion string                                         `json:"current_version"`
	Versions       map[string]WeightSet                           `json:"versions"`
	Evidence       map[string]map[ComponentName]ComponentEvidence `json:"evidence"`
	Snapshots      map[string]map[string]*HealthSnapshot          `json:"snapshots"`
	Merges         map[string]string                              `json:"merges,omitempty"`
}

// SuccessHealthSnapshot computes, publishes and explains customer health scores.
//
// All state is guarded by a single mutex. The check for an existing daily
// snapshot, score computation and the write of the frozen snapshot happen in
// one critical section, which makes concurrent publishes for the same account
// and date resolve to exactly one winner.
type SuccessHealthSnapshot struct {
	mu        sync.Mutex
	versions  map[string]WeightSet
	current   string
	evidence  map[string]map[ComponentName]ComponentEvidence
	snapshots map[string]map[string]*HealthSnapshot
	merges    map[string]string
}

// NewSuccessHealthSnapshot returns a service with the default weight set.
func NewSuccessHealthSnapshot() *SuccessHealthSnapshot {
	defaultSet := defaultWeightSet()
	return &SuccessHealthSnapshot{
		versions: map[string]WeightSet{
			DefaultWeightVersion: {
				Version: DefaultWeightVersion,
				Weights: cloneWeights(defaultSet.Weights),
			},
		},
		current:   DefaultWeightVersion,
		evidence:  make(map[string]map[ComponentName]ComponentEvidence),
		snapshots: make(map[string]map[string]*HealthSnapshot),
		merges:    make(map[string]string),
	}
}

// SetWeights registers a new immutable weight version and makes it the current
// version used by subsequently published snapshots. Already published snapshots
// keep their own frozen weight version and component weights.
func (s *SuccessHealthSnapshot) SetWeights(version string, weights map[ComponentName]float64) error {
	if strings.TrimSpace(version) == "" {
		return fmt.Errorf("%w: empty version", ErrWeightVersionNotFound)
	}
	if err := validateWeights(weights); err != nil {
		return err
	}
	frozen := WeightSet{Version: version, Weights: cloneWeights(weights)}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.versions[version] = frozen
	s.current = version
	return nil
}

// ResolveWeights returns a frozen copy of a registered weight version.
func (s *SuccessHealthSnapshot) ResolveWeights(version string) (WeightSet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	weightSet, ok := s.versions[version]
	if !ok {
		return WeightSet{}, fmt.Errorf("%w: %q", ErrWeightVersionNotFound, version)
	}
	return WeightSet{Version: weightSet.Version, Weights: cloneWeights(weightSet.Weights)}, nil
}

// CollectComponent records the latest component evidence for an account.
// Validation happens before any state change.
func (s *SuccessHealthSnapshot) CollectComponent(accountID string, evidence ComponentEvidence) error {
	if strings.TrimSpace(accountID) == "" {
		return fmt.Errorf("%w: empty account id", ErrAccountNotFound)
	}
	if !isKnownComponent(evidence.Component) {
		return fmt.Errorf("%w: %q", ErrUnknownComponent, string(evidence.Component))
	}
	if math.IsNaN(evidence.Value) || math.IsInf(evidence.Value, 0) || evidence.Value < 0 || evidence.Value > 100 {
		return fmt.Errorf("%w: component %q value %v", ErrInvalidComponentValue, string(evidence.Component), evidence.Value)
	}
	if strings.TrimSpace(evidence.Source) == "" {
		return ErrSourceRequired
	}
	if evidence.ExpiresAt.Before(evidence.CollectedAt) {
		return fmt.Errorf("%w: component %q", ErrInvalidFreshness, string(evidence.Component))
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	accountEvidence, ok := s.evidence[accountID]
	if !ok {
		accountEvidence = make(map[ComponentName]ComponentEvidence)
		s.evidence[accountID] = accountEvidence
	}
	accountEvidence[evidence.Component] = evidence
	return nil
}

// EvidenceFor returns the latest evidence recorded for one account component.
func (s *SuccessHealthSnapshot) EvidenceFor(accountID string, component ComponentName) (ComponentEvidence, error) {
	if !isKnownComponent(component) {
		return ComponentEvidence{}, fmt.Errorf("%w: %q", ErrUnknownComponent, string(component))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	evidence, ok := s.evidence[accountID][component]
	if !ok {
		return ComponentEvidence{}, fmt.Errorf("%w: account=%s component=%s", ErrAccountNotFound, accountID, string(component))
	}
	return evidence, nil
}

// evaluateLocked computes the live score for an account at `now` under the
// named weight version. Missing or expired components are dropped first; the
// remaining weights are renormalized so missing data is never counted as zero.
// The caller must hold s.mu.
func (s *SuccessHealthSnapshot) evaluateLocked(accountID string, now time.Time, version string) (float64, []ScoreComponent, []ComponentName, error) {
	weightSet, ok := s.versions[version]
	if !ok {
		return 0, nil, nil, fmt.Errorf("%w: %q", ErrWeightVersionNotFound, version)
	}
	weights := weightSet.Weights

	included := make([]ScoreComponent, 0, len(componentOrder))
	excluded := make([]ComponentName, 0, len(componentOrder))
	weightedTotal := 0.0
	remainingWeight := 0.0

	for _, component := range componentOrder {
		evidence, hasEvidence := s.evidence[accountID][component]
		if !hasEvidence || !evidenceIsValid(evidence, now) {
			excluded = append(excluded, component)
			continue
		}

		weight := weights[component]
		included = append(included, ScoreComponent{
			Component: component,
			Weight:    weight,
			Value:     evidence.Value,
			Source:    evidence.Source,
		})
		weightedTotal += weight * evidence.Value
		remainingWeight += weight
	}

	if len(included) < 3 {
		return 0, included, excluded, fmt.Errorf("%w: account %s has %d valid component(s)", ErrInsufficientComponents, accountID, len(included))
	}
	if remainingWeight <= 0 {
		return 0, included, excluded, fmt.Errorf("%w: remaining weights sum to zero", ErrInsufficientComponents)
	}

	return weightedTotal / remainingWeight, included, excluded, nil
}

// Score computes the weighted score on valid components only. Missing and
// expired components are removed and the surviving weights are renormalized.
// Fewer than three valid components is an error.
func (s *SuccessHealthSnapshot) Score(accountID, date string, now time.Time) (float64, error) {
	if _, err := validateDate(date); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	score, _, _, err := s.evaluateLocked(accountID, now, s.current)
	return score, err
}

// ExplainScore lists the components that built the score, the components that
// were excluded (missing or expired) and the weight version in effect. The
// returned score is exactly the renormalized weighted result of Included.
func (s *SuccessHealthSnapshot) ExplainScore(accountID, date string, now time.Time) (ScoreExplanation, error) {
	if _, err := validateDate(date); err != nil {
		return ScoreExplanation{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	version := s.current
	score, included, excluded, err := s.evaluateLocked(accountID, now, version)
	if err != nil {
		return ScoreExplanation{}, err
	}
	return ScoreExplanation{
		Score:         score,
		Included:      cloneScoreComponents(included),
		Excluded:      cloneComponentNames(excluded),
		WeightVersion: version,
	}, nil
}

// PublishSnapshot freezes one daily snapshot for an account. At most one
// snapshot exists per account and date; a repeat publish returns
// ErrSnapshotExists. The score, participating components, exclusion list and
// weight version are written atomically with the uniqueness check.
func (s *SuccessHealthSnapshot) PublishSnapshot(accountID, date string, now time.Time) (*HealthSnapshot, error) {
	if _, err := validateDate(date); err != nil {
		return nil, err
	}
	if strings.TrimSpace(accountID) == "" {
		return nil, fmt.Errorf("%w: empty account id", ErrAccountNotFound)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	daily := s.snapshots[accountID]
	if daily != nil {
		if existing := daily[date]; existing != nil {
			return nil, ErrSnapshotExists
		}
	}

	version := s.current
	score, included, excluded, err := s.evaluateLocked(accountID, now, version)
	if err != nil {
		return nil, err
	}

	snapshot := &HealthSnapshot{
		ID:            nextSnapshotID(),
		AccountID:     accountID,
		Date:          date,
		Score:         score,
		Components:    included,
		Excluded:      excluded,
		WeightVersion: version,
		State:         SnapshotPublished,
		PublishedAt:   now,
	}

	if s.snapshots[accountID] == nil {
		s.snapshots[accountID] = make(map[string]*HealthSnapshot)
	}
	s.snapshots[accountID][date] = snapshot

	return cloneHealthSnapshot(snapshot), nil
}

// SupersedeSnapshot records a one-way replacement: the snapshot at `date` is
// marked superseded by the snapshot at `newDate`, which must be the immediate
// next calendar day and must already be published. Published snapshots are
// never rewritten in place.
func (s *SuccessHealthSnapshot) SupersedeSnapshot(accountID, date, newDate string) error {
	oldDate, err := validateDate(date)
	if err != nil {
		return err
	}
	newDateParsed, err := validateDate(newDate)
	if err != nil {
		return err
	}
	if !newDateParsed.Equal(oldDate.AddDate(0, 0, 1)) {
		return fmt.Errorf("%w: %s cannot be superseded by %s", ErrSupersedeRequiresNextDay, date, newDate)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	oldSnapshot := s.snapshots[accountID][date]
	newSnapshot := s.snapshots[accountID][newDate]
	if oldSnapshot == nil || newSnapshot == nil {
		return fmt.Errorf("%w: account=%s %s -> %s", ErrSnapshotNotFound, accountID, date, newDate)
	}
	if oldSnapshot.State == SnapshotSuperseded {
		return fmt.Errorf("%w: account=%s date=%s", ErrSnapshotAlreadySuperseded, accountID, date)
	}

	oldSnapshot.State = SnapshotSuperseded
	oldSnapshot.SupersededBy = newSnapshot.ID
	return nil
}

// Snapshot returns one published (or previously published and later superseded)
// snapshot exactly as frozen at publication time.
func (s *SuccessHealthSnapshot) Snapshot(accountID, date string) (*HealthSnapshot, error) {
	if _, err := validateDate(date); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot := s.snapshots[accountID][date]
	if snapshot == nil {
		return nil, fmt.Errorf("%w: account=%s date=%s", ErrSnapshotNotFound, accountID, date)
	}
	return cloneHealthSnapshot(snapshot), nil
}

// Trend returns the requested snapshots ordered by date ascending. Every
// requested date must have a stored snapshot; otherwise the first missing date
// produces ErrSnapshotNotFound.
func (s *SuccessHealthSnapshot) Trend(accountID string, dates []string) ([]HealthSnapshot, error) {
	for _, date := range dates {
		if _, err := validateDate(date); err != nil {
			return nil, err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	trend := make([]HealthSnapshot, 0, len(dates))
	for _, date := range dates {
		snapshot := s.snapshots[accountID][date]
		if snapshot == nil {
			return nil, fmt.Errorf("%w: account=%s date=%s has no published snapshot", ErrSnapshotNotFound, accountID, date)
		}
		trend = append(trend, *cloneHealthSnapshot(snapshot))
	}

	sort.SliceStable(trend, func(i, j int) bool {
		return trend[i].Date < trend[j].Date
	})
	return trend, nil
}

// AccountState returns the monitoring state implied by the latest daily
// snapshot of the account. An account without any snapshot is not found.
func (s *SuccessHealthSnapshot) AccountState(accountID string) (AccountHealth, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	daily := s.snapshots[accountID]
	if len(daily) == 0 {
		return AccountRisk, fmt.Errorf("%w: account=%s has no snapshot", ErrAccountNotFound, accountID)
	}

	latestDate := ""
	var latest *HealthSnapshot
	for date, snapshot := range daily {
		if latest == nil || date > latestDate {
			latestDate = date
			latest = snapshot
		}
	}
	return accountHealthForScore(latest.Score), nil
}

// MergeAccounts folds `fromAccountID` into `toAccountID`. Historical snapshots
// are deliberately left keyed under the original account and are never
// re-attached; new snapshots are published under the merged account. The
// current component evidence is carried into the target account so the merged
// account can be scored immediately; the source evidence remains readable.
func (s *SuccessHealthSnapshot) MergeAccounts(fromAccountID, toAccountID string) error {
	if strings.TrimSpace(fromAccountID) == "" || strings.TrimSpace(toAccountID) == "" {
		return fmt.Errorf("%w: account ids are required", ErrAccountNotFound)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.evidence[toAccountID] == nil {
		s.evidence[toAccountID] = make(map[ComponentName]ComponentEvidence)
	}
	for component, evidence := range s.evidence[fromAccountID] {
		if _, exists := s.evidence[toAccountID][component]; !exists {
			s.evidence[toAccountID][component] = evidence
		}
	}
	if s.snapshots[toAccountID] == nil {
		s.snapshots[toAccountID] = make(map[string]*HealthSnapshot)
	}
	s.merges[fromAccountID] = toAccountID
	return nil
}

// Dump serializes the registered weight versions, all component evidence and
// all published snapshots (including supersession links).
func (s *SuccessHealthSnapshot) Dump() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	dump := persistedState{
		CurrentVersion: s.current,
		Versions:       make(map[string]WeightSet, len(s.versions)),
		Evidence:       s.evidence,
		Snapshots:      s.snapshots,
		Merges:         s.merges,
	}
	for version, weightSet := range s.versions {
		dump.Versions[version] = WeightSet{
			Version: weightSet.Version,
			Weights: cloneWeights(weightSet.Weights),
		}
	}

	data, err := json.MarshalIndent(dump, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("dump health snapshot state: %w", err)
	}
	return data, nil
}

// Load replaces the service state with a previously dumped state. After load,
// the one-snapshot-per-account-day invariant and all frozen scores/states hold.
func (s *SuccessHealthSnapshot) Load(data []byte) error {
	var dump persistedState
	if err := json.Unmarshal(data, &dump); err != nil {
		return fmt.Errorf("load health snapshot state: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	versions := dump.Versions
	if versions == nil {
		versions = make(map[string]WeightSet)
	}
	evidence := dump.Evidence
	if evidence == nil {
		evidence = make(map[string]map[ComponentName]ComponentEvidence)
	}
	snapshots := dump.Snapshots
	if snapshots == nil {
		snapshots = make(map[string]map[string]*HealthSnapshot)
	}
	merges := dump.Merges
	if merges == nil {
		merges = make(map[string]string)
	}

	current := dump.CurrentVersion
	if current == "" {
		current = DefaultWeightVersion
	}
	if _, ok := versions[current]; !ok {
		if _, ok := versions[DefaultWeightVersion]; ok {
			current = DefaultWeightVersion
		} else {
			return fmt.Errorf("load health snapshot state: current weight version %q is missing", current)
		}
	}

	s.versions = versions
	s.current = current
	s.evidence = evidence
	s.snapshots = snapshots
	s.merges = merges
	return nil
}
