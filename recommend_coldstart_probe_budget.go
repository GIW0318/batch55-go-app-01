package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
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

const snapshotVersion = 1

// Effective defaults used when a ProbeConfig field is left at its zero value.
const (
	defaultDailyProbeBudget  = 6
	defaultPerTagDailyLimit  = 2
	defaultSessionGap        = time.Hour
	defaultExcludeCooldown   = 30 * 24 * time.Hour
	defaultAnnualSelectLimit = 1
	defaultProbeTTL          = 24 * time.Hour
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

// AccountTagLine is one tag row of the single-user probe account page.
type AccountTagLine struct {
	Tag               string        `json:"tag"`
	State             string        `json:"state"`
	Weak              int           `json:"weak"`
	Positive          int           `json:"positive"`
	Negative          int           `json:"negative"`
	Sessions          []string      `json:"sessions"`
	FirstPositiveAt   time.Time     `json:"firstPositiveAt"`
	LastPositiveAt    time.Time     `json:"lastPositiveAt"`
	ConfirmedAt       time.Time     `json:"confirmedAt"`
	ExcludedAt        time.Time     `json:"excludedAt"`
	SelectedAt        time.Time     `json:"selectedAt"`
	Reason            string        `json:"reason"`
	CooldownUntil     time.Time     `json:"cooldownUntil"`
	CooldownRemaining time.Duration `json:"cooldownRemaining"`
	TagUsedToday      int           `json:"tagUsedToday"`
	PerTagDailyLimit  int           `json:"perTagDailyLimit"`
}

// AccountPage is the single-user probe ledger page used as the next-round
// issuance basis: today's hard budget, every tag's evidence and cooldown deadline.
type AccountPage struct {
	UserID            string           `json:"userId"`
	Now               time.Time        `json:"now"`
	Day               string           `json:"day"`
	DailyBudget       int              `json:"dailyProbeBudget"`
	DailyUsed         int              `json:"dailyUsed"`
	DailyRemaining    int              `json:"dailyRemaining"`
	PerTagDailyLimit  int              `json:"perTagDailyLimit"`
	AnnualSelectLimit int              `json:"annualSelectLimit"`
	AnnualSelectUsed  int              `json:"annualSelectUsed"`
	Tags              []AccountTagLine `json:"tags"`
	Probes            []Probe          `json:"probes"`
}

// dayUsage tracks the slots occupied by one user on one natural day.
type dayUsage struct {
	Used    int            `json:"used"`
	TagUsed map[string]int `json:"tagUsed"`
}

// snapshotBlob is the versioned on-disk/bytes representation of the whole ledger.
type snapshotBlob struct {
	Version     int                                `json:"version"`
	Probes      map[string]*Probe                  `json:"probes"`
	Evidence    map[string]map[string]*TagEvidence `json:"evidence"`
	Days        map[string]map[string]*dayUsage    `json:"days"`
	SelectYears map[string]map[string]int          `json:"selectYears"`
}

// probeIDCounter keeps process-wide unique probe ids even across Restore calls.
var probeIDCounter atomic.Uint64

func newProbeID() string {
	return fmt.Sprintf("probe-%d", probeIDCounter.Add(1))
}

func normalizeConfig(cfg ProbeConfig) ProbeConfig {
	if cfg.DailyProbeBudget <= 0 {
		cfg.DailyProbeBudget = defaultDailyProbeBudget
	}
	if cfg.PerTagDailyLimit <= 0 {
		cfg.PerTagDailyLimit = defaultPerTagDailyLimit
	}
	if cfg.SessionGap <= 0 {
		cfg.SessionGap = defaultSessionGap
	}
	if cfg.ExcludeCooldown <= 0 {
		cfg.ExcludeCooldown = defaultExcludeCooldown
	}
	if cfg.AnnualSelectLimit <= 0 {
		cfg.AnnualSelectLimit = defaultAnnualSelectLimit
	}
	if cfg.ProbeTTL <= 0 {
		cfg.ProbeTTL = defaultProbeTTL
	}
	return cfg
}

func dayKey(t time.Time) string  { return t.Format("2006-01-02") }
func yearKey(t time.Time) string { return t.Format("2006") }

func containsString(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

func cloneSessions(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

// cloneEvidence returns a value copy whose Sessions slice is independent.
func cloneEvidence(ev *TagEvidence) TagEvidence {
	if ev == nil {
		return TagEvidence{}
	}
	cp := *ev
	cp.Sessions = cloneSessions(ev.Sessions)
	return cp
}

// confirmationReady reports whether the tag has two distinct positive sessions
// and the first/last positive feedback span at least the configured session gap.
func confirmationReady(ev *TagEvidence, gap time.Duration) bool {
	if ev == nil || len(ev.Sessions) < 2 {
		return false
	}
	if ev.FirstPositiveAt.IsZero() || ev.LastPositiveAt.IsZero() {
		return false
	}
	return !ev.LastPositiveAt.Before(ev.FirstPositiveAt.Add(gap))
}

// RecommendColdstartProbeBudget owns probes, evidence, cooldowns and daily budget.
type RecommendColdstartProbeBudget struct {
	mu          sync.Mutex
	cfg         ProbeConfig
	now         time.Time
	probes      map[string]*Probe
	evidence    map[string]map[string]*TagEvidence
	days        map[string]map[string]*dayUsage
	selectYears map[string]map[string]int
}

// NewRecommendColdstartProbeBudget builds an empty probe ledger with the given
// configuration; zero-valued fields fall back to the documented defaults.
func NewRecommendColdstartProbeBudget(cfg ProbeConfig) *RecommendColdstartProbeBudget {
	return &RecommendColdstartProbeBudget{
		cfg:         normalizeConfig(cfg),
		probes:      make(map[string]*Probe),
		evidence:    make(map[string]map[string]*TagEvidence),
		days:        make(map[string]map[string]*dayUsage),
		selectYears: make(map[string]map[string]int),
	}
}

// Config returns the effective probe configuration.
func (r *RecommendColdstartProbeBudget) Config() ProbeConfig {
	return r.cfg
}

// SetNow moves the ledger clock used for budget days, cooldowns and selections.
func (r *RecommendColdstartProbeBudget) SetNow(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

func (r *RecommendColdstartProbeBudget) nowLocked() time.Time {
	if r.now.IsZero() {
		return time.Now()
	}
	return r.now
}

func (r *RecommendColdstartProbeBudget) evidenceMapLocked(userID string) map[string]*TagEvidence {
	m := r.evidence[userID]
	if m == nil {
		m = make(map[string]*TagEvidence)
		r.evidence[userID] = m
	}
	return m
}

func (r *RecommendColdstartProbeBudget) lookupEvidenceLocked(userID, tag string) *TagEvidence {
	if m := r.evidence[userID]; m != nil {
		return m[tag]
	}
	return nil
}

func (r *RecommendColdstartProbeBudget) ensureEvidenceLocked(userID, tag string) *TagEvidence {
	m := r.evidenceMapLocked(userID)
	ev := m[tag]
	if ev == nil {
		ev = &TagEvidence{UserID: userID, Tag: tag, State: TagProbing}
		m[tag] = ev
	}
	return ev
}

func (r *RecommendColdstartProbeBudget) dayBucketLocked(userID, day string) *dayUsage {
	m := r.days[userID]
	if m == nil {
		m = make(map[string]*dayUsage)
		r.days[userID] = m
	}
	bucket := m[day]
	if bucket == nil {
		bucket = &dayUsage{TagUsed: make(map[string]int)}
		m[day] = bucket
	}
	if bucket.TagUsed == nil {
		bucket.TagUsed = make(map[string]int)
	}
	return bucket
}

func (r *RecommendColdstartProbeBudget) annualSelectUsedLocked(userID, year string) int {
	if m := r.selectYears[userID]; m != nil {
		return m[year]
	}
	return 0
}

func (r *RecommendColdstartProbeBudget) consumeAnnualSelectLocked(userID, year string) {
	m := r.selectYears[userID]
	if m == nil {
		m = make(map[string]int)
		r.selectYears[userID] = m
	}
	m[year]++
}

// returnSlotLocked gives back the daily and per-tag slot occupied by a probe,
// counted on the natural day the probe was issued. Caller holds r.mu.
func (r *RecommendColdstartProbeBudget) returnSlotLocked(p *Probe) {
	issueDay := dayKey(p.IssuedAt)
	userDays := r.days[p.UserID]
	if userDays == nil {
		return
	}
	bucket := userDays[issueDay]
	if bucket == nil {
		return
	}
	if bucket.Used > 0 {
		bucket.Used--
	}
	if count := bucket.TagUsed[p.Tag]; count > 0 {
		bucket.TagUsed[p.Tag]--
	}
}

// IssueProbe consumes one daily and one per-tag probe slot atomically.
func (r *RecommendColdstartProbeBudget) IssueProbe(userID, tag, objectID, sessionID string) (Probe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if userID == "" || tag == "" || objectID == "" || sessionID == "" {
		return Probe{}, fmt.Errorf("%w: user, tag, object and session must all be non-empty", ErrInvalidProbe)
	}

	now := r.nowLocked()
	day := dayKey(now)
	bucket := r.dayBucketLocked(userID, day)

	if bucket.Used >= r.cfg.DailyProbeBudget {
		return Probe{}, fmt.Errorf("%w: user=%s day=%s used=%d limit=%d",
			ErrBudgetExhausted, userID, day, bucket.Used, r.cfg.DailyProbeBudget)
	}
	if bucket.TagUsed[tag] >= r.cfg.PerTagDailyLimit {
		return Probe{}, fmt.Errorf("%w: user=%s tag=%s day=%s count=%d limit=%d",
			ErrTagBudgetExhausted, userID, tag, day, bucket.TagUsed[tag], r.cfg.PerTagDailyLimit)
	}

	bucket.Used++
	bucket.TagUsed[tag]++

	probe := &Probe{
		ProbeID:   newProbeID(),
		UserID:    userID,
		Tag:       tag,
		ObjectID:  objectID,
		SessionID: sessionID,
		State:     ProbeDispatched,
		IssuedAt:  now,
		ExpiresAt: now.Add(r.cfg.ProbeTTL),
	}
	r.probes[probe.ProbeID] = probe
	return *probe, nil
}

// RecordExposure marks a dispatched, still-valid probe as exposed.
func (r *RecommendColdstartProbeBudget) RecordExposure(probeID string) (Probe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	probe, ok := r.probes[probeID]
	if !ok {
		return Probe{}, fmt.Errorf("%w: probe=%s", ErrProbeNotFound, probeID)
	}
	if probe.State != ProbeDispatched {
		return *probe, fmt.Errorf("%w: probe=%s state=%s", ErrProbeState, probeID, probe.State)
	}
	if !r.nowLocked().Before(probe.ExpiresAt) {
		return *probe, fmt.Errorf("%w: probe=%s expired at=%s", ErrProbeState, probeID, probe.ExpiresAt)
	}

	probe.State = ProbeExposed
	return *probe, nil
}

// RecordFeedback records positive or negative evidence from the probe session.
// Positive feedback adds weak and positive counts and registers the session once;
// two distinct sessions with enough span confirm the tag immediately.
func (r *RecommendColdstartProbeBudget) RecordFeedback(probeID, sessionID string, positive bool) (TagEvidence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	probe, ok := r.probes[probeID]
	if !ok {
		return TagEvidence{}, fmt.Errorf("%w: probe=%s", ErrProbeNotFound, probeID)
	}
	if probe.State != ProbeExposed {
		return TagEvidence{}, fmt.Errorf("%w: probe=%s state=%s", ErrProbeState, probeID, probe.State)
	}
	if sessionID != probe.SessionID {
		return TagEvidence{}, fmt.Errorf("%w: probe=%s session=%q feedback=%q",
			ErrSessionMismatch, probeID, probe.SessionID, sessionID)
	}

	now := r.nowLocked()
	evidence := r.ensureEvidenceLocked(probe.UserID, probe.Tag)
	if evidence.State == TagUnknown {
		evidence.State = TagProbing
	}

	if positive {
		evidence.Weak++
		evidence.Positive++
		if !containsString(evidence.Sessions, sessionID) {
			evidence.Sessions = append(evidence.Sessions, sessionID)
			if evidence.FirstPositiveAt.IsZero() {
				evidence.FirstPositiveAt = now
			}
		}
		evidence.LastPositiveAt = now

		// An explicit exclusion is a gated state; only Reopen/Select move it.
		if evidence.State == TagProbing && confirmationReady(evidence, r.cfg.SessionGap) {
			evidence.State = TagConfirmed
			evidence.ConfirmedAt = now
		}
	} else {
		evidence.Negative++
	}

	probe.State = ProbeResponded
	probe.FeedbackCount++
	return cloneEvidence(evidence), nil
}

// PromoteTag performs manual review promotion. It returns the current evidence
// when the tag is already confirmed or already meets the confirmation bar;
// otherwise it returns ErrEvidenceInsufficient.
func (r *RecommendColdstartProbeBudget) PromoteTag(userID, tag string) (TagEvidence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	evidence := r.lookupEvidenceLocked(userID, tag)
	if evidence == nil {
		return TagEvidence{}, fmt.Errorf("%w: user=%s tag=%s", ErrEvidenceInsufficient, userID, tag)
	}
	if evidence.State == TagConfirmed {
		return cloneEvidence(evidence), nil
	}
	if evidence.State == TagExcluded || !confirmationReady(evidence, r.cfg.SessionGap) {
		return cloneEvidence(evidence), fmt.Errorf("%w: user=%s tag=%s sessions=%d",
			ErrEvidenceInsufficient, userID, tag, len(evidence.Sessions))
	}

	now := r.nowLocked()
	evidence.State = TagConfirmed
	if evidence.ConfirmedAt.IsZero() {
		evidence.ConfirmedAt = now
	}
	return cloneEvidence(evidence), nil
}

// ExcludeTag marks a user/tag pair as excluded and starts the absolute cooldown.
func (r *RecommendColdstartProbeBudget) ExcludeTag(userID, tag, reason string) (TagEvidence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowLocked()
	evidence := r.ensureEvidenceLocked(userID, tag)
	evidence.State = TagExcluded
	evidence.ExcludedAt = now
	evidence.Reason = reason
	return cloneEvidence(evidence), nil
}

// ReopenTag returns an excluded tag to probing once its absolute cooldown elapsed,
// clearing the evidence rounds and the distinct-session registry.
func (r *RecommendColdstartProbeBudget) ReopenTag(userID, tag string) (TagEvidence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	evidence := r.lookupEvidenceLocked(userID, tag)
	if evidence == nil || evidence.State != TagExcluded {
		if evidence != nil {
			return cloneEvidence(evidence), fmt.Errorf("%w: user=%s tag=%s state=%s",
				ErrTagNotExcluded, userID, tag, evidence.State)
		}
		return TagEvidence{}, fmt.Errorf("%w: user=%s tag=%s", ErrTagNotExcluded, userID, tag)
	}

	now := r.nowLocked()
	cooldownUntil := evidence.ExcludedAt.Add(r.cfg.ExcludeCooldown)
	if now.Before(cooldownUntil) {
		return cloneEvidence(evidence), fmt.Errorf("%w: user=%s tag=%s excludedAt=%s until=%s now=%s",
			ErrCooldownActive, userID, tag, evidence.ExcludedAt, cooldownUntil, now)
	}

	evidence.State = TagProbing
	evidence.Weak = 0
	evidence.Positive = 0
	evidence.Negative = 0
	evidence.Sessions = nil
	evidence.FirstPositiveAt = time.Time{}
	evidence.LastPositiveAt = time.Time{}
	evidence.ConfirmedAt = time.Time{}
	return cloneEvidence(evidence), nil
}

// SelectTag confirms one unconfirmed tag through the annual active selection
// channel. Already-confirmed tags are rejected without consuming quota; the
// quota resets by calendar year. Excluded tags may be selected directly only
// after their cooldown elapsed, starting a fresh evidence round.
func (r *RecommendColdstartProbeBudget) SelectTag(userID, tag string) (TagEvidence, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowLocked()
	year := yearKey(now)
	evidence := r.lookupEvidenceLocked(userID, tag)

	if evidence != nil && evidence.State == TagConfirmed {
		return cloneEvidence(evidence), fmt.Errorf("%w: user=%s tag=%s", ErrTagConfirmed, userID, tag)
	}
	if evidence != nil && evidence.State == TagExcluded {
		cooldownUntil := evidence.ExcludedAt.Add(r.cfg.ExcludeCooldown)
		if now.Before(cooldownUntil) {
			return cloneEvidence(evidence), fmt.Errorf("%w: user=%s tag=%s until=%s now=%s",
				ErrCooldownActive, userID, tag, cooldownUntil, now)
		}
	}

	if r.annualSelectUsedLocked(userID, year) >= r.cfg.AnnualSelectLimit {
		return TagEvidence{}, fmt.Errorf("%w: user=%s year=%s used=%d limit=%d",
			ErrSelectQuotaExhausted, userID, year, r.annualSelectUsedLocked(userID, year), r.cfg.AnnualSelectLimit)
	}

	if evidence == nil {
		evidence = r.ensureEvidenceLocked(userID, tag)
	}

	// Direct active confirmation starts a new evidence round: drop negative and
	// all prior counters/sessions so the confirmed tag is clean.
	evidence.State = TagConfirmed
	evidence.Weak = 0
	evidence.Positive = 0
	evidence.Negative = 0
	evidence.Sessions = nil
	evidence.FirstPositiveAt = time.Time{}
	evidence.LastPositiveAt = time.Time{}
	evidence.SelectedAt = now
	if evidence.ConfirmedAt.IsZero() {
		evidence.ConfirmedAt = now
	}
	r.consumeAnnualSelectLocked(userID, year)
	return cloneEvidence(evidence), nil
}

// ReleaseBudget reclaims the daily and per-tag slots of an expired probe that
// never received a response, and marks the probe expired without creating any
// negative evidence.
func (r *RecommendColdstartProbeBudget) ReleaseBudget(probeID string) (Probe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	probe, ok := r.probes[probeID]
	if !ok {
		return Probe{}, fmt.Errorf("%w: probe=%s", ErrProbeNotFound, probeID)
	}

	switch probe.State {
	case ProbeExpired, ProbeRevoked:
		return *probe, fmt.Errorf("%w: probe=%s state=%s", ErrProbeState, probeID, probe.State)
	case ProbeResponded:
		return *probe, fmt.Errorf("%w: probe=%s already responded", ErrProbeState, probeID)
	}

	now := r.nowLocked()
	if now.Before(probe.ExpiresAt) {
		return *probe, fmt.Errorf("%w: probe=%s expiresAt=%s now=%s", ErrProbeActive, probeID, probe.ExpiresAt, now)
	}

	r.returnSlotLocked(probe)
	probe.State = ProbeExpired
	return *probe, nil
}

// RevokeProbe handles object delisting: the probe is revoked immediately and
// its daily/per-tag slots are returned, mirroring expired-budget reclamation.
func (r *RecommendColdstartProbeBudget) RevokeProbe(probeID string) (Probe, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	probe, ok := r.probes[probeID]
	if !ok {
		return Probe{}, fmt.Errorf("%w: probe=%s", ErrProbeNotFound, probeID)
	}

	switch probe.State {
	case ProbeRevoked:
		return *probe, fmt.Errorf("%w: probe=%s already revoked", ErrProbeState, probeID)
	case ProbeExpired:
		return *probe, fmt.Errorf("%w: probe=%s already released as expired", ErrProbeState, probeID)
	case ProbeResponded:
		return *probe, fmt.Errorf("%w: probe=%s already responded", ErrProbeState, probeID)
	}

	r.returnSlotLocked(probe)
	probe.State = ProbeRevoked
	return *probe, nil
}

// SnapshotInterest returns an independent read copy of one user's probes,
// evidence and today's consumed budget.
func (r *RecommendColdstartProbeBudget) SnapshotInterest(userID string) (InterestSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowLocked()
	day := dayKey(now)
	dailyUsed := 0
	if userDays := r.days[userID]; userDays != nil {
		if bucket := userDays[day]; bucket != nil {
			dailyUsed = bucket.Used
		}
	}

	probes := make([]Probe, 0)
	for _, probe := range r.probes {
		if probe.UserID == userID {
			probes = append(probes, *probe)
		}
	}
	sort.Slice(probes, func(i, j int) bool {
		if probes[i].IssuedAt.Equal(probes[j].IssuedAt) {
			return probes[i].ProbeID < probes[j].ProbeID
		}
		return probes[i].IssuedAt.Before(probes[j].IssuedAt)
	})

	evidence := make([]TagEvidence, 0)
	for _, ev := range r.evidence[userID] {
		evidence = append(evidence, cloneEvidence(ev))
	}
	sort.Slice(evidence, func(i, j int) bool {
		return evidence[i].Tag < evidence[j].Tag
	})

	return InterestSnapshot{
		UserID:    userID,
		DailyUsed: dailyUsed,
		Probes:    probes,
		Evidence:  evidence,
	}, nil
}

// ExplainProbe returns one probe, its tag evidence and the user's today budget.
func (r *RecommendColdstartProbeBudget) ExplainProbe(probeID string) (ProbeExplanation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	probe, ok := r.probes[probeID]
	if !ok {
		return ProbeExplanation{}, fmt.Errorf("%w: probe=%s", ErrProbeNotFound, probeID)
	}

	evidence := TagEvidence{UserID: probe.UserID, Tag: probe.Tag}
	if existing := r.lookupEvidenceLocked(probe.UserID, probe.Tag); existing != nil {
		evidence = cloneEvidence(existing)
	}

	budgetUsedToday := 0
	if userDays := r.days[probe.UserID]; userDays != nil {
		if bucket := userDays[dayKey(r.nowLocked())]; bucket != nil {
			budgetUsedToday = bucket.Used
		}
	}

	return ProbeExplanation{
		Probe:           *probe,
		Evidence:        evidence,
		BudgetUsedToday: budgetUsedToday,
	}, nil
}

// ProbeState returns one probe record as a value copy.
func (r *RecommendColdstartProbeBudget) ProbeState(probeID string) (Probe, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	probe, ok := r.probes[probeID]
	if !ok {
		return Probe{}, false
	}
	return *probe, true
}

// EvidenceState returns one user/tag evidence record as an independent copy.
func (r *RecommendColdstartProbeBudget) EvidenceState(userID, tag string) (TagEvidence, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	evidence := r.lookupEvidenceLocked(userID, tag)
	if evidence == nil {
		return TagEvidence{}, false
	}
	return cloneEvidence(evidence), true
}

// AccountPage builds the single-user ledger page: today's hard budget, every
// tag's evidence and absolute cooldown deadline, plus the probe detail list.
func (r *RecommendColdstartProbeBudget) AccountPage(userID string) (AccountPage, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.nowLocked()
	day := dayKey(now)
	year := yearKey(now)

	var todayBucket *dayUsage
	if userDays := r.days[userID]; userDays != nil {
		todayBucket = userDays[day]
	}
	dailyUsed := 0
	tagUsedToday := map[string]int{}
	if todayBucket != nil {
		dailyUsed = todayBucket.Used
		for tag, count := range todayBucket.TagUsed {
			tagUsedToday[tag] = count
		}
	}

	tagSet := make(map[string]struct{})
	for tag := range r.evidence[userID] {
		tagSet[tag] = struct{}{}
	}
	for tag := range tagUsedToday {
		tagSet[tag] = struct{}{}
	}
	for _, probe := range r.probes {
		if probe.UserID == userID {
			tagSet[probe.Tag] = struct{}{}
		}
	}
	tags := make([]string, 0, len(tagSet))
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	sort.Strings(tags)

	lines := make([]AccountTagLine, 0, len(tags))
	for _, tag := range tags {
		line := AccountTagLine{
			Tag:              tag,
			State:            TagUnknown,
			TagUsedToday:     tagUsedToday[tag],
			PerTagDailyLimit: r.cfg.PerTagDailyLimit,
			Sessions:         []string{},
		}
		if evidence := r.lookupEvidenceLocked(userID, tag); evidence != nil {
			line.State = evidence.State
			line.Weak = evidence.Weak
			line.Positive = evidence.Positive
			line.Negative = evidence.Negative
			line.Sessions = cloneSessions(evidence.Sessions)
			line.FirstPositiveAt = evidence.FirstPositiveAt
			line.LastPositiveAt = evidence.LastPositiveAt
			line.ConfirmedAt = evidence.ConfirmedAt
			line.ExcludedAt = evidence.ExcludedAt
			line.SelectedAt = evidence.SelectedAt
			line.Reason = evidence.Reason
			if evidence.State == TagExcluded && !evidence.ExcludedAt.IsZero() {
				line.CooldownUntil = evidence.ExcludedAt.Add(r.cfg.ExcludeCooldown)
				if remaining := line.CooldownUntil.Sub(now); remaining > 0 {
					line.CooldownRemaining = remaining
				}
			}
		}
		lines = append(lines, line)
	}

	probes := make([]Probe, 0)
	for _, probe := range r.probes {
		if probe.UserID == userID {
			probes = append(probes, *probe)
		}
	}
	sort.Slice(probes, func(i, j int) bool {
		if probes[i].IssuedAt.Equal(probes[j].IssuedAt) {
			return probes[i].ProbeID < probes[j].ProbeID
		}
		return probes[i].IssuedAt.Before(probes[j].IssuedAt)
	})

	dailyRemaining := r.cfg.DailyProbeBudget - dailyUsed
	if dailyRemaining < 0 {
		dailyRemaining = 0
	}

	return AccountPage{
		UserID:            userID,
		Now:               now,
		Day:               day,
		DailyBudget:       r.cfg.DailyProbeBudget,
		DailyUsed:         dailyUsed,
		DailyRemaining:    dailyRemaining,
		PerTagDailyLimit:  r.cfg.PerTagDailyLimit,
		AnnualSelectLimit: r.cfg.AnnualSelectLimit,
		AnnualSelectUsed:  r.annualSelectUsedLocked(userID, year),
		Tags:              lines,
		Probes:            probes,
	}, nil
}

// FormatAccountPage renders the account page as a plain-text ledger.
func FormatAccountPage(page AccountPage) string {
	const tsLayout = "2006-01-02 15:04:05 MST"
	var b strings.Builder
	fmt.Fprintf(&b, "单用户探针账页 user=%s now=%s day=%s\n", page.UserID, page.Now.Format(tsLayout), page.Day)
	fmt.Fprintf(&b, "当日预算: %d | 已用 %d | 剩余 %d (每日硬顶; 单标签上限 %d/日)\n",
		page.DailyBudget, page.DailyUsed, page.DailyRemaining, page.PerTagDailyLimit)
	fmt.Fprintf(&b, "年度主动选择: %d/%d (%s)\n", page.AnnualSelectUsed, page.AnnualSelectLimit, page.Day[:4])
	if len(page.Tags) == 0 {
		b.WriteString("标签证据: (无)\n")
	}
	for _, tag := range page.Tags {
		fmt.Fprintf(&b, "- tag=%s state=%s 弱=%d 正=%d 负=%d 会话数=%d %v | 当日名额=%d/%d\n",
			tag.Tag, tag.State, tag.Weak, tag.Positive, tag.Negative, len(tag.Sessions), tag.Sessions,
			tag.TagUsedToday, tag.PerTagDailyLimit)
		if !tag.FirstPositiveAt.IsZero() {
			fmt.Fprintf(&b, "    首次正反馈=%s 末次正反馈=%s\n",
				tag.FirstPositiveAt.Format(tsLayout), tag.LastPositiveAt.Format(tsLayout))
		}
		if !tag.ConfirmedAt.IsZero() {
			fmt.Fprintf(&b, "    确认时刻=%s\n", tag.ConfirmedAt.Format(tsLayout))
		}
		if tag.State == TagExcluded && !tag.CooldownUntil.IsZero() {
			fmt.Fprintf(&b, "    排除原因=%q 排除时刻=%s 冷却到期=%s 剩余=%s\n",
				tag.Reason, tag.ExcludedAt.Format(tsLayout), tag.CooldownUntil.Format(tsLayout), tag.CooldownRemaining)
		}
	}
	b.WriteString("探针明细:\n")
	if len(page.Probes) == 0 {
		b.WriteString("  (无)\n")
	}
	for _, probe := range page.Probes {
		fmt.Fprintf(&b, "  * %s tag=%s object=%s session=%s state=%s issued=%s expires=%s feedback=%d\n",
			probe.ProbeID, probe.Tag, probe.ObjectID, probe.SessionID, probe.State,
			probe.IssuedAt.Format(tsLayout), probe.ExpiresAt.Format(tsLayout), probe.FeedbackCount)
	}
	return b.String()
}

// Snapshot serialises probes, evidence, cooldowns, annual quota and daily usage.
func (r *RecommendColdstartProbeBudget) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	blob := snapshotBlob{
		Version:     snapshotVersion,
		Probes:      r.probes,
		Evidence:    r.evidence,
		Days:        r.days,
		SelectYears: r.selectYears,
	}
	data, err := json.Marshal(blob)
	if err != nil {
		return nil, fmt.Errorf("encode probe snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the ledger content with a snapshot payload. A corrupt
// payload returns ErrBadSnapshot and leaves the existing ledger untouched.
func (r *RecommendColdstartProbeBudget) Restore(data []byte) error {
	var blob snapshotBlob
	if err := json.Unmarshal(data, &blob); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if blob.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version=%d", ErrBadSnapshot, blob.Version)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if blob.Probes == nil {
		blob.Probes = make(map[string]*Probe)
	}
	if blob.Evidence == nil {
		blob.Evidence = make(map[string]map[string]*TagEvidence)
	}
	if blob.Days == nil {
		blob.Days = make(map[string]map[string]*dayUsage)
	}
	if blob.SelectYears == nil {
		blob.SelectYears = make(map[string]map[string]int)
	}
	for userID, userEvidence := range blob.Evidence {
		if userEvidence == nil {
			blob.Evidence[userID] = make(map[string]*TagEvidence)
		}
	}
	for userID, userDays := range blob.Days {
		if userDays == nil {
			blob.Days[userID] = make(map[string]*dayUsage)
			continue
		}
		for _, bucket := range userDays {
			if bucket != nil && bucket.TagUsed == nil {
				bucket.TagUsed = make(map[string]int)
			}
		}
	}

	r.probes = blob.Probes
	r.evidence = blob.Evidence
	r.days = blob.Days
	r.selectYears = blob.SelectYears
	return nil
}
