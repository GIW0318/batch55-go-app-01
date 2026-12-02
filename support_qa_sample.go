package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
	ErrInvalidPlan           = errors.New("invalid qa sampling plan")
	ErrCycleExists           = errors.New("qa cycle already planned")
	ErrCycleNotFound         = errors.New("qa cycle not found")
	ErrInvalidTicket         = errors.New("invalid ticket")
	ErrTicketSampleDuplicate = errors.New("ticket already sampled in this cycle")
	ErrCycleQuotaExceeded    = errors.New("cycle sample quota exceeded")
	ErrStratumNotPlanned     = errors.New("ticket stratum is not planned")
	ErrStratumQuotaExceeded  = errors.New("stratum sample quota exceeded")
	ErrSampleNotFound        = errors.New("qa sample not found")
	ErrSnapshotMissing       = errors.New("ticket snapshot not frozen")
	ErrSnapshotFrozen        = errors.New("ticket snapshot already frozen")
	ErrSnapshotMismatch      = errors.New("snapshot does not belong to sample")
	ErrScoreOutOfRange       = errors.New("score outside 0 to 100")
	ErrScorerRequired        = errors.New("scorer is required")
	ErrSampleNotScored       = errors.New("sample has no submitted score")
	ErrScoreClosed           = errors.New("score is closed after appeal")
	ErrAppealAlreadyUsed     = errors.New("appeal already used for this sample")
	ErrAppealNotFound        = errors.New("appeal not found")
	ErrAppealClosed          = errors.New("appeal already closed")
	ErrReviewerRequired      = errors.New("reviewer is required")
	ErrReviewerIsScorer      = errors.New("reviewer must differ from original scorer")
)

// QA sample states.
const (
	SampleStateSampled    = "sampled"
	SampleStateScoring    = "scoring"
	SampleStateScored     = "scored"
	SampleStateAppealing  = "appealing"
	SampleStateUpheld     = "upheld"
	SampleStateOverturned = "overturned"
)

// Appeal states.
const (
	AppealStatePending    = "pending"
	AppealStateUpheld     = "upheld"
	AppealStateOverturned = "overturned"
)

// Ticket is one customer service ticket that can enter a QA cycle.
type Ticket struct {
	ID       string
	Agent    string
	Queue    string
	Window   string
	OpenedAt time.Time
	Reopened bool
}

// StratumQuota is the sampling quota of one agent, queue and time window stratum.
type StratumQuota struct {
	Agent  string
	Queue  string
	Window string
	Limit  int
}

// QaSample is one sampled ticket inside a QA cycle.
type QaSample struct {
	ID       string
	CycleID  string
	TicketID string
	Agent    string
	Queue    string
	Window   string
	State    string
	Frozen   bool
}

// QaSnapshot is the frozen ticket content used by every score version.
type QaSnapshot struct {
	TicketID string
	Agent    string
	Queue    string
	Body     string
	Reopened bool
	FrozenAt time.Time
}

// QaScoreVersion is one immutable score submission of a sample.
type QaScoreVersion struct {
	Version   int
	SampleID  string
	Scorer    string
	Points    int
	Reason    string
	CreatedAt time.Time
}

// QaAppeal is the single appeal of one sample.
type QaAppeal struct {
	ID          string
	SampleID    string
	SubmittedBy string
	SubmittedAt time.Time
	Reviewer    string
	State       string
}

// SupportQaSample owns stratified QA sampling, immutable score versions and
// the single appeal review of every sample.
type SupportQaSample struct {
	mu        sync.Mutex
	cycles    map[string]*cyclePlan
	samples   map[string]*QaSample
	snapshots map[string]QaSnapshot
	tickets   map[string]string
	versions  map[string][]QaScoreVersion
	appeals   map[string]*QaAppeal
	bySample  map[string]string
	reopened  map[string]bool
	seq       int
}

type cyclePlan struct {
	id         string
	totalLimit int
	sampled    int
	quotas     []StratumQuota
	limits     map[string]int
	used       map[string]int
	samples    []string
}

// NewSupportQaSample builds an empty QA sampling module.
func NewSupportQaSample() *SupportQaSample {
	return &SupportQaSample{
		cycles:    make(map[string]*cyclePlan),
		samples:   make(map[string]*QaSample),
		snapshots: make(map[string]QaSnapshot),
		tickets:   make(map[string]string),
		versions:  make(map[string][]QaScoreVersion),
		appeals:   make(map[string]*QaAppeal),
		bySample:  make(map[string]string),
		reopened:  make(map[string]bool),
	}
}

// Plan registers the strata and hard sample limit of one QA cycle.
func (m *SupportQaSample) Plan(cycleID string, quotas []StratumQuota, totalLimit int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if cycleID == "" {
		return ErrInvalidPlan
	}
	if _, exists := m.cycles[cycleID]; exists {
		return ErrCycleExists
	}
	if totalLimit <= 0 {
		return ErrInvalidPlan
	}

	registered := make([]StratumQuota, 0, len(quotas))
	seen := make(map[string]struct{}, len(quotas))
	for _, quota := range quotas {
		// A stratum is registered only when all three dimensions are present.
		if quota.Agent == "" || quota.Queue == "" || quota.Window == "" {
			continue
		}
		if quota.Limit < 0 {
			return ErrInvalidPlan
		}
		key := stratumKey(quota.Agent, quota.Queue, quota.Window)
		if _, exists := seen[key]; exists {
			return ErrInvalidPlan
		}
		seen[key] = struct{}{}
		registered = append(registered, quota)
	}

	limits := make(map[string]int, len(registered))
	used := make(map[string]int, len(registered))
	for _, quota := range registered {
		limits[stratumKey(quota.Agent, quota.Queue, quota.Window)] = quota.Limit
	}

	m.cycles[cycleID] = &cyclePlan{
		id:         cycleID,
		totalLimit: totalLimit,
		quotas:     registered,
		limits:     limits,
		used:       used,
	}
	return nil
}

// AdjustRatio recalculates the cycle sample limit and returns the new limit.
func (m *SupportQaSample) AdjustRatio(cycleID string, totalLimit int) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	cycle, ok := m.cycles[cycleID]
	if !ok {
		return 0, ErrCycleNotFound
	}
	if totalLimit < 0 {
		return 0, ErrInvalidPlan
	}

	cycle.totalLimit = totalLimit
	cycle.limits = rebalanceLimits(cycle.quotas, totalLimit, cycle.used)
	return totalLimit, nil
}

// Sample draws one ticket from its stratum inside the cycle.
func (m *SupportQaSample) Sample(cycleID string, ticket Ticket) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ticket.ID == "" {
		return "", ErrInvalidTicket
	}
	cycle, ok := m.cycles[cycleID]
	if !ok {
		return "", ErrCycleNotFound
	}

	ticketKey := cycleTicketKey(cycleID, ticket.ID)
	if _, exists := m.tickets[ticketKey]; exists {
		return "", ErrTicketSampleDuplicate
	}

	key := stratumKey(ticket.Agent, ticket.Queue, ticket.Window)
	if cycle.sampled >= cycle.totalLimit {
		return "", ErrCycleQuotaExceeded
	}
	if _, planned := cycle.limits[key]; !planned {
		return "", ErrStratumNotPlanned
	}
	if cycle.used[key] >= cycle.limits[key] {
		return "", ErrStratumQuotaExceeded
	}

	m.seq++
	sampleID := fmt.Sprintf("qa-sample-%d", m.seq)
	sample := &QaSample{
		ID:       sampleID,
		CycleID:  cycleID,
		TicketID: ticket.ID,
		Agent:    ticket.Agent,
		Queue:    ticket.Queue,
		Window:   ticket.Window,
		State:    SampleStateSampled,
	}

	m.samples[sampleID] = sample
	m.tickets[ticketKey] = sampleID
	m.reopened[sampleID] = ticket.Reopened
	cycle.sampled++
	cycle.used[key]++
	cycle.samples = append(cycle.samples, sampleID)
	return sampleID, nil
}

// SampleState returns the current state of one sample.
func (m *SupportQaSample) SampleState(sampleID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sample, ok := m.samples[sampleID]
	if !ok {
		return "", ErrSampleNotFound
	}
	return sample.State, nil
}

// SampleInfo returns the sample record.
func (m *SupportQaSample) SampleInfo(sampleID string) (QaSample, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sample, ok := m.samples[sampleID]
	if !ok {
		return QaSample{}, ErrSampleNotFound
	}
	return *sample, nil
}

// FreezeSnapshot stores the immutable ticket content of one sample.
func (m *SupportQaSample) FreezeSnapshot(sampleID string, snap QaSnapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	sample, ok := m.samples[sampleID]
	if !ok {
		return ErrSampleNotFound
	}
	if sample.Frozen {
		return ErrSnapshotFrozen
	}
	if snap.TicketID != sample.TicketID {
		return ErrSnapshotMismatch
	}
	if snap.Agent != "" && snap.Agent != sample.Agent {
		return ErrSnapshotMismatch
	}
	if snap.Queue != "" && snap.Queue != sample.Queue {
		return ErrSnapshotMismatch
	}

	if snap.Agent == "" {
		snap.Agent = sample.Agent
	}
	if snap.Queue == "" {
		snap.Queue = sample.Queue
	}
	snap.Reopened = snap.Reopened || m.reopened[sampleID]
	m.snapshots[sampleID] = snap
	sample.Frozen = true
	sample.State = SampleStateScoring
	return nil
}

// Snapshot returns the frozen ticket content of one sample.
func (m *SupportQaSample) Snapshot(sampleID string) (QaSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.samples[sampleID]; !ok {
		return QaSnapshot{}, ErrSampleNotFound
	}
	snap, ok := m.snapshots[sampleID]
	if !ok {
		return QaSnapshot{}, ErrSnapshotMissing
	}
	return snap, nil
}

// Score appends one immutable score version to the sample.
func (m *SupportQaSample) Score(sampleID, scorer string, points int, reason string, at time.Time) (QaScoreVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sample, ok := m.samples[sampleID]
	if !ok {
		return QaScoreVersion{}, ErrSampleNotFound
	}
	if _, appealed := m.bySample[sampleID]; appealed {
		return QaScoreVersion{}, ErrScoreClosed
	}
	if !sample.Frozen {
		return QaScoreVersion{}, ErrSnapshotMissing
	}
	if scorer == "" {
		return QaScoreVersion{}, ErrScorerRequired
	}
	if points < 0 || points > 100 {
		return QaScoreVersion{}, ErrScoreOutOfRange
	}

	version := QaScoreVersion{
		Version:   len(m.versions[sampleID]) + 1,
		SampleID:  sampleID,
		Scorer:    scorer,
		Points:    points,
		Reason:    reason,
		CreatedAt: at,
	}
	m.versions[sampleID] = append(m.versions[sampleID], version)
	sample.State = SampleStateScored
	return version, nil
}

// Versions returns all score versions of one sample in submission order.
func (m *SupportQaSample) Versions(sampleID string) []QaScoreVersion {
	m.mu.Lock()
	defer m.mu.Unlock()

	stored := m.versions[sampleID]
	if len(stored) == 0 {
		return nil
	}
	versions := make([]QaScoreVersion, len(stored))
	copy(versions, stored)
	return versions
}

// Appeal opens the single appeal of one scored sample.
func (m *SupportQaSample) Appeal(sampleID, submittedBy string, at time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sample, ok := m.samples[sampleID]
	if !ok {
		return "", ErrSampleNotFound
	}
	if _, exists := m.bySample[sampleID]; exists {
		return "", ErrAppealAlreadyUsed
	}
	if sample.State != SampleStateScored {
		return "", ErrSampleNotScored
	}

	m.seq++
	appealID := fmt.Sprintf("qa-appeal-%d", m.seq)
	appeal := &QaAppeal{
		ID:          appealID,
		SampleID:    sampleID,
		SubmittedBy: submittedBy,
		SubmittedAt: at,
		State:       AppealStatePending,
	}
	m.appeals[appealID] = appeal
	m.bySample[sampleID] = appealID
	sample.State = SampleStateAppealing
	return appealID, nil
}

// AppealInfo returns the appeal record.
func (m *SupportQaSample) AppealInfo(appealID string) (QaAppeal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	appeal, ok := m.appeals[appealID]
	if !ok {
		return QaAppeal{}, ErrAppealNotFound
	}
	return *appeal, nil
}

// Review closes the appeal with an uphold or an overturn decision.
func (m *SupportQaSample) Review(appealID, reviewer string, upheld bool, points int, reason string, at time.Time) (QaScoreVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	appeal, ok := m.appeals[appealID]
	if !ok {
		return QaScoreVersion{}, ErrAppealNotFound
	}
	if appeal.State != AppealStatePending {
		return QaScoreVersion{}, ErrAppealClosed
	}
	if reviewer == "" {
		return QaScoreVersion{}, ErrReviewerRequired
	}

	sample, ok := m.samples[appeal.SampleID]
	if !ok {
		return QaScoreVersion{}, ErrSampleNotFound
	}
	versions := m.versions[sample.ID]
	if len(versions) == 0 {
		return QaScoreVersion{}, ErrSampleNotScored
	}
	if reviewer == versions[0].Scorer {
		return QaScoreVersion{}, ErrReviewerIsScorer
	}

	if upheld {
		appeal.Reviewer = reviewer
		appeal.State = AppealStateUpheld
		sample.State = SampleStateUpheld
		return versions[len(versions)-1], nil
	}
	if points < 0 || points > 100 {
		return QaScoreVersion{}, ErrScoreOutOfRange
	}

	version := QaScoreVersion{
		Version:   len(versions) + 1,
		SampleID:  sample.ID,
		Scorer:    reviewer,
		Points:    points,
		Reason:    reason,
		CreatedAt: at,
	}
	m.versions[sample.ID] = append(versions, version)
	appeal.Reviewer = reviewer
	appeal.State = AppealStateOverturned
	sample.State = SampleStateOverturned
	return version, nil
}

// Result returns the final or current sample state.
func (m *SupportQaSample) Result(sampleID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sample, ok := m.samples[sampleID]
	if !ok {
		return "", ErrSampleNotFound
	}
	return sample.State, nil
}

// CycleSamples returns the sample identifiers of one cycle in sampling order.
func (m *SupportQaSample) CycleSamples(cycleID string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	cycle, ok := m.cycles[cycleID]
	if !ok || len(cycle.samples) == 0 {
		return nil
	}
	ids := make([]string, len(cycle.samples))
	copy(ids, cycle.samples)
	return ids
}

func stratumKey(agent, queue, window string) string {
	return agent + "\x00" + queue + "\x00" + window
}

func cycleTicketKey(cycleID, ticketID string) string {
	return cycleID + "\x00" + ticketID
}

func rebalanceLimits(quotas []StratumQuota, totalLimit int, used map[string]int) map[string]int {
	limits := make(map[string]int, len(quotas))
	if len(quotas) == 0 {
		return limits
	}

	var weightSum int64
	for _, quota := range quotas {
		weightSum += int64(quota.Limit)
	}
	if weightSum == 0 {
		for _, quota := range quotas {
			limits[stratumKey(quota.Agent, quota.Queue, quota.Window)] = 0
		}
		return limits
	}

	targets := make([]int, len(quotas))
	remainders := make([]int64, len(quotas))
	assigned := 0
	for i, quota := range quotas {
		numerator := int64(quota.Limit) * int64(totalLimit)
		targets[i] = int(numerator / weightSum)
		remainders[i] = numerator % weightSum
		assigned += targets[i]
	}

	left := totalLimit - assigned
	for left > 0 {
		best := -1
		for i := range quotas {
			if remainders[i] < 0 {
				continue
			}
			if best == -1 || remainders[i] > remainders[best] {
				best = i
			}
		}
		if best == -1 {
			break
		}
		targets[best]++
		remainders[best] = -1
		left--
	}

	for i, quota := range quotas {
		key := stratumKey(quota.Agent, quota.Queue, quota.Window)
		if used[key] > targets[i] {
			targets[i] = used[key]
		}
		limits[key] = targets[i]
	}
	return limits
}
