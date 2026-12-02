package task

import (
	"errors"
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

// SuccessHealthSnapshot computes, publishes and explains customer health scores.
type SuccessHealthSnapshot struct {
}

// NewSuccessHealthSnapshot returns a service with the default weight set.
func NewSuccessHealthSnapshot() *SuccessHealthSnapshot {
	return &SuccessHealthSnapshot{}
}

// SetWeights registers a new weight version and makes it current.
func (s *SuccessHealthSnapshot) SetWeights(version string, weights map[ComponentName]float64) error {
	return ErrNotImplemented
}

// ResolveWeights returns a frozen weight version.
func (s *SuccessHealthSnapshot) ResolveWeights(version string) (WeightSet, error) {
	return WeightSet{}, ErrNotImplemented
}

// CollectComponent records one component evidence for an account.
func (s *SuccessHealthSnapshot) CollectComponent(accountID string, evidence ComponentEvidence) error {
	return ErrNotImplemented
}

// EvidenceFor returns the latest evidence of one component.
func (s *SuccessHealthSnapshot) EvidenceFor(accountID string, component ComponentName) (ComponentEvidence, error) {
	return ComponentEvidence{}, ErrNotImplemented
}

// Score computes the weighted score on valid components only.
func (s *SuccessHealthSnapshot) Score(accountID, date string, now time.Time) (float64, error) {
	return 0, ErrNotImplemented
}

// ExplainScore lists the components that built the score and those excluded.
func (s *SuccessHealthSnapshot) ExplainScore(accountID, date string, now time.Time) (ScoreExplanation, error) {
	return ScoreExplanation{}, ErrNotImplemented
}

// PublishSnapshot freezes one daily snapshot for an account.
func (s *SuccessHealthSnapshot) PublishSnapshot(accountID, date string, now time.Time) (*HealthSnapshot, error) {
	return nil, ErrNotImplemented
}

// SupersedeSnapshot marks an older snapshot as superseded by the next day's snapshot.
func (s *SuccessHealthSnapshot) SupersedeSnapshot(accountID, date, newDate string) error {
	return ErrNotImplemented
}

// Snapshot returns one published snapshot.
func (s *SuccessHealthSnapshot) Snapshot(accountID, date string) (*HealthSnapshot, error) {
	return nil, ErrNotImplemented
}

// Trend returns the requested published snapshots ordered by date.
func (s *SuccessHealthSnapshot) Trend(accountID string, dates []string) ([]HealthSnapshot, error) {
	return nil, ErrNotImplemented
}

// AccountState returns the monitoring state implied by the latest snapshot.
func (s *SuccessHealthSnapshot) AccountState(accountID string) (AccountHealth, error) {
	return AccountNormal, ErrNotImplemented
}

// MergeAccounts folds one account into another while keeping historical snapshots.
func (s *SuccessHealthSnapshot) MergeAccounts(fromAccountID, toAccountID string) error {
	return ErrNotImplemented
}

// Dump serializes the service state.
func (s *SuccessHealthSnapshot) Dump() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Load replaces the service state from a dump.
func (s *SuccessHealthSnapshot) Load(data []byte) error {
	return ErrNotImplemented
}
