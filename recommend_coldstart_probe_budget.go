package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidProbe         = errors.New("invalid probe arguments")
	ErrProbeNotFound        = errors.New("probe not found")
	ErrProbeState           = errors.New("probe state conflict")
	ErrProbeActive          = errors.New("probe is still active")
	ErrBudgetExhausted      = errors.New("daily probe budget exhausted")
	ErrTagBudgetExhausted   = errors.New("daily tag probe limit reached")
	ErrSessionMismatch      = errors.New("feedback session does not match probe")
	ErrEvidenceInsufficient = errors.New("insufficient positive evidence")
	ErrTagConfirmed         = errors.New("tag already confirmed")
	ErrCooldownActive       = errors.New("excluded tag cooldown still active")
	ErrTagNotExcluded       = errors.New("tag is not excluded")
	ErrSelectQuotaExhausted = errors.New("annual active selection quota exhausted")
	ErrBadSnapshot          = errors.New("malformed probe snapshot")
)

// Probe states.
const (
	ProbeDispatched = "dispatched"
	ProbeExposed    = "exposed"
	ProbeResponded  = "responded"
	ProbeExpired    = "expired"
	ProbeRevoked    = "revoked"
)

// Tag evidence states.
const (
	TagUnknown   = "unknown"
	TagProbing   = "probing"
	TagConfirmed = "confirmed"
	TagExcluded  = "excluded"
	TagCooling   = "cooling"
)

// ProbeConfig carries all budgets, limits and time windows of the probe channel.
type ProbeConfig struct {
	DailyProbeBudget  int
	PerTagDailyLimit  int
	SessionGap        time.Duration
	ExcludeCooldown   time.Duration
	AnnualSelectLimit int
	ProbeTTL          time.Duration
}

// Probe is one interest probe issued to one user and session.
type Probe struct {
	ProbeID       string
	UserID        string
	Tag           string
	ObjectID      string
	SessionID     string
	State         string
	IssuedAt      time.Time
	ExpiresAt     time.Time
	FeedbackCount int
}

// TagEvidence is the evidence ledger of one user and tag pair.
type TagEvidence struct {
	UserID          string
	Tag             string
	State           string
	Weak            int
	Positive        int
	Negative        int
	Sessions        []string
	FirstPositiveAt time.Time
	LastPositiveAt  time.Time
	ConfirmedAt     time.Time
	ExcludedAt      time.Time
	SelectedAt      time.Time
	Reason          string
}

// InterestSnapshot is the read model of one user's probes and evidence.
type InterestSnapshot struct {
	UserID    string
	DailyUsed int
	Probes    []Probe
	Evidence  []TagEvidence
}

// ProbeExplanation explains one probe together with its evidence and budget.
type ProbeExplanation struct {
	Probe           Probe
	Evidence        TagEvidence
	BudgetUsedToday int
}

// RecommendColdstartProbeBudget owns probes, evidence, cooldowns and daily budget.
type RecommendColdstartProbeBudget struct {
	mu  sync.Mutex
	cfg ProbeConfig
	now time.Time
}

// NewRecommendColdstartProbeBudget builds an empty probe ledger with the given configuration.
func NewRecommendColdstartProbeBudget(cfg ProbeConfig) *RecommendColdstartProbeBudget {
	return &RecommendColdstartProbeBudget{cfg: cfg}
}

// Config returns the effective probe configuration.
func (r *RecommendColdstartProbeBudget) Config() ProbeConfig {
	return r.cfg
}

// SetNow moves the ledger clock used for budget days, cooldowns and selections.
func (r *RecommendColdstartProbeBudget) SetNow(now time.Time) {
	r.now = now
}

// IssueProbe consumes one daily and one per-tag probe slot.
func (r *RecommendColdstartProbeBudget) IssueProbe(userID, tag, objectID, sessionID string) (Probe, error) {
	return Probe{}, errNotImplemented
}

// RecordExposure marks a dispatched probe as exposed.
func (r *RecommendColdstartProbeBudget) RecordExposure(probeID string) (Probe, error) {
	return Probe{}, errNotImplemented
}

// RecordFeedback records positive or negative evidence from the probe session.
func (r *RecommendColdstartProbeBudget) RecordFeedback(probeID, sessionID string, positive bool) (TagEvidence, error) {
	return TagEvidence{}, errNotImplemented
}

// PromoteTag confirms a tag after two distinct positive sessions with enough gap.
func (r *RecommendColdstartProbeBudget) PromoteTag(userID, tag string) (TagEvidence, error) {
	return TagEvidence{}, errNotImplemented
}

// ExcludeTag excludes a tag and starts its cooldown window.
func (r *RecommendColdstartProbeBudget) ExcludeTag(userID, tag, reason string) (TagEvidence, error) {
	return TagEvidence{}, errNotImplemented
}

// ReopenTag returns an excluded tag to probing after its full cooldown.
func (r *RecommendColdstartProbeBudget) ReopenTag(userID, tag string) (TagEvidence, error) {
	return TagEvidence{}, errNotImplemented
}

// SelectTag confirms one unconfirmed tag through the annual active selection channel.
func (r *RecommendColdstartProbeBudget) SelectTag(userID, tag string) (TagEvidence, error) {
	return TagEvidence{}, errNotImplemented
}

// ReleaseBudget returns the slot of a probe that expired without a response.
func (r *RecommendColdstartProbeBudget) ReleaseBudget(probeID string) (Probe, error) {
	return Probe{}, errNotImplemented
}

// SnapshotInterest returns the probes and evidence of one user.
func (r *RecommendColdstartProbeBudget) SnapshotInterest(userID string) (InterestSnapshot, error) {
	return InterestSnapshot{}, errNotImplemented
}

// ExplainProbe returns one probe, its evidence and today's used budget.
func (r *RecommendColdstartProbeBudget) ExplainProbe(probeID string) (ProbeExplanation, error) {
	return ProbeExplanation{}, errNotImplemented
}

// ProbeState returns one probe record.
func (r *RecommendColdstartProbeBudget) ProbeState(probeID string) (Probe, bool) {
	return Probe{}, false
}

// EvidenceState returns one user and tag evidence record.
func (r *RecommendColdstartProbeBudget) EvidenceState(userID, tag string) (TagEvidence, bool) {
	return TagEvidence{}, false
}

// Snapshot serialises probes, evidence, cooldowns and daily usage.
func (r *RecommendColdstartProbeBudget) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the ledger content with a snapshot payload.
func (r *RecommendColdstartProbeBudget) Restore(data []byte) error {
	return errNotImplemented
}
