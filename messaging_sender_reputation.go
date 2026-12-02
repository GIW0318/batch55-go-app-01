package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidDomain         = errors.New("invalid sending domain")
	ErrDomainExists          = errors.New("sending domain already exists")
	ErrDomainNotFound        = errors.New("sending domain not found")
	ErrDomainNotVerified     = errors.New("sending domain is not verified")
	ErrDomainPaused          = errors.New("sending domain is paused")
	ErrInvalidOutcome        = errors.New("invalid sending outcome")
	ErrInvalidTierConfig     = errors.New("sender tier quotas are not configured")
	ErrObservationNotAllowed = errors.New("recovery observation is not allowed from this state")
	ErrObservationWindow     = errors.New("recovery observation window has not elapsed")
	ErrNoObservation         = errors.New("no recovery observation is open")
	ErrBadSnapshot           = errors.New("malformed sender reputation snapshot")
)

// Sending domain states.
const (
	DomainStatePendingVerification = "pending_verification"
	DomainStateWarming             = "warming"
	DomainStateStable              = "stable"
	DomainStateLimited             = "limited"
	DomainStatePaused              = "paused"
	DomainStateObserving           = "observing"
)

// ReputationConfig carries daily tier quotas and breach thresholds.
type ReputationConfig struct {
	StableTier            int
	TierQuotas            map[int]int
	BounceRatePerMille    int
	ComplaintRatePerMille int
	ObservationWindow     time.Duration
}

// SenderDomain is one sending domain and its current reputation state.
type SenderDomain struct {
	Domain                string
	TenantIDs             []string
	State                 string
	Tier                  int
	WarmupDay             int
	DailyQuota            int
	UsedToday             int
	LastQuotaDate         time.Time
	Frozen                bool
	FrozenReason          string
	VerifiedAt            time.Time
	ObservationStart      time.Time
	ObservationSent       int
	ObservationBounced    int
	ObservationComplained int
}

// WarmupPlan reports the current warm-up day and quota.
type WarmupPlan struct {
	Domain     string
	Day        int
	Tier       int
	DailyQuota int
	Remaining  int
}

// SendDecision reports how many messages the domain may send now.
type SendDecision struct {
	Domain    string
	Allowed   int
	Remaining int
	Tier      int
	Frozen    bool
	Reason    string
}

// ReputationState reports the latest rates and state after an outcome.
type ReputationState struct {
	Domain                string
	State                 string
	Tier                  int
	BounceRatePerMille    int
	ComplaintRatePerMille int
	Frozen                bool
}

// MessagingSenderReputation governs warm-up quotas and domain reputation.
type MessagingSenderReputation struct {
	cfg ReputationConfig
}

// NewMessagingSenderReputation builds an empty sender reputation desk.
func NewMessagingSenderReputation(cfg ReputationConfig) *MessagingSenderReputation {
	return &MessagingSenderReputation{cfg: cfg}
}

// Config returns the configured quotas and thresholds.
func (m *MessagingSenderReputation) Config() ReputationConfig {
	return m.cfg
}

// SetNow moves the sender reputation clock.
func (m *MessagingSenderReputation) SetNow(now time.Time) {
}

// RegisterDomain adds a new sending domain awaiting verification.
func (m *MessagingSenderReputation) RegisterDomain(domain, tenantID string) (SenderDomain, error) {
	return SenderDomain{}, errNotImplemented
}

// AttachTenant associates another tenant with the domain reputation.
func (m *MessagingSenderReputation) AttachTenant(domain, tenantID string) error {
	return errNotImplemented
}

// Tenants returns the tenants sharing one domain reputation.
func (m *MessagingSenderReputation) Tenants(domain string) []string {
	return nil
}

// VerifyDomain moves a pending domain into warm-up.
func (m *MessagingSenderReputation) VerifyDomain(domain string) (SenderDomain, error) {
	return SenderDomain{}, errNotImplemented
}

// PlanWarmup rolls the day and reports the current warm-up quota.
func (m *MessagingSenderReputation) PlanWarmup(domain string) (WarmupPlan, error) {
	return WarmupPlan{}, errNotImplemented
}

// AdmitSend applies the daily quota to one send request.
func (m *MessagingSenderReputation) AdmitSend(domain string, count int) (SendDecision, error) {
	return SendDecision{}, errNotImplemented
}

// RecordOutcome records delivery results and evaluates reputation rates.
func (m *MessagingSenderReputation) RecordOutcome(domain string, sent, bounced, complained int) (ReputationState, error) {
	return ReputationState{}, errNotImplemented
}

// Degrade lowers the domain one tier and freezes the rest of the day.
func (m *MessagingSenderReputation) Degrade(domain, reason string) (SenderDomain, error) {
	return SenderDomain{}, errNotImplemented
}

// Pause immediately stops all sending for the domain.
func (m *MessagingSenderReputation) Pause(domain, reason string) (SenderDomain, error) {
	return SenderDomain{}, errNotImplemented
}

// BeginObservation opens one recovery observation window from limited state.
func (m *MessagingSenderReputation) BeginObservation(domain string) (SenderDomain, error) {
	return SenderDomain{}, errNotImplemented
}

// FinishObservation closes the observation and raises at most one tier.
func (m *MessagingSenderReputation) FinishObservation(domain string) (SenderDomain, error) {
	return SenderDomain{}, errNotImplemented
}

// DomainState returns a copy of one sending domain record.
func (m *MessagingSenderReputation) DomainState(domain string) (SenderDomain, bool) {
	return SenderDomain{}, false
}

// RemainingQuota returns the messages still allowed today.
func (m *MessagingSenderReputation) RemainingQuota(domain string) int {
	return 0
}

// Snapshot serialises the sender reputation desk for recovery.
func (m *MessagingSenderReputation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the sender reputation desk content with a snapshot payload.
func (m *MessagingSenderReputation) Restore(data []byte) error {
	return errNotImplemented
}
