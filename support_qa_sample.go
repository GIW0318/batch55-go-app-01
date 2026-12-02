package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	mu       sync.Mutex
	cycles   map[string]*cyclePlan
	samples  map[string]*QaSample
	order    []string
	tickets  map[string]string
	versions map[string][]QaScoreVersion
	appeals  map[string]*QaAppeal
	bySample map[string]string
	seq      int
}

type cyclePlan struct {
	id         string
	totalLimit int
	sampled    int
	quotas     []StratumQuota
	used       map[string]int
}

// NewSupportQaSample builds an empty QA sampling module.
func NewSupportQaSample() *SupportQaSample {
	return &SupportQaSample{
		cycles:   make(map[string]*cyclePlan),
		samples:  make(map[string]*QaSample),
		tickets:  make(map[string]string),
		versions: make(map[string][]QaScoreVersion),
		appeals:  make(map[string]*QaAppeal),
		bySample: make(map[string]string),
	}
}

// Plan registers the strata and hard sample limit of one QA cycle.
func (m *SupportQaSample) Plan(cycleID string, quotas []StratumQuota, totalLimit int) error {
	return errNotImplemented
}

// AdjustRatio recalculates the cycle sample limit and returns the new limit.
func (m *SupportQaSample) AdjustRatio(cycleID string, totalLimit int) (int, error) {
	return 0, errNotImplemented
}

// Sample draws one ticket from its stratum inside the cycle.
func (m *SupportQaSample) Sample(cycleID string, ticket Ticket) (string, error) {
	return "", errNotImplemented
}

// SampleState returns the current state of one sample.
func (m *SupportQaSample) SampleState(sampleID string) (string, error) {
	return "", errNotImplemented
}

// SampleInfo returns the sample record.
func (m *SupportQaSample) SampleInfo(sampleID string) (QaSample, error) {
	return QaSample{}, errNotImplemented
}

// FreezeSnapshot stores the immutable ticket content of one sample.
func (m *SupportQaSample) FreezeSnapshot(sampleID string, snap QaSnapshot) error {
	return errNotImplemented
}

// Snapshot returns the frozen ticket content of one sample.
func (m *SupportQaSample) Snapshot(sampleID string) (QaSnapshot, error) {
	return QaSnapshot{}, errNotImplemented
}

// Score appends one immutable score version to the sample.
func (m *SupportQaSample) Score(sampleID, scorer string, points int, reason string, at time.Time) (QaScoreVersion, error) {
	return QaScoreVersion{}, errNotImplemented
}

// Versions returns all score versions of one sample in submission order.
func (m *SupportQaSample) Versions(sampleID string) []QaScoreVersion {
	return nil
}

// Appeal opens the single appeal of one scored sample.
func (m *SupportQaSample) Appeal(sampleID, submittedBy string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// AppealInfo returns the appeal record.
func (m *SupportQaSample) AppealInfo(appealID string) (QaAppeal, error) {
	return QaAppeal{}, errNotImplemented
}

// Review closes the appeal with an uphold or an overturn decision.
func (m *SupportQaSample) Review(appealID, reviewer string, upheld bool, points int, reason string, at time.Time) (QaScoreVersion, error) {
	return QaScoreVersion{}, errNotImplemented
}

// Result returns the final or current sample state.
func (m *SupportQaSample) Result(sampleID string) (string, error) {
	return "", errNotImplemented
}

// CycleSamples returns the sample identifiers of one cycle in sampling order.
func (m *SupportQaSample) CycleSamples(cycleID string) []string {
	return nil
}
