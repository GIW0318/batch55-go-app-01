package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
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
	mu      sync.RWMutex
	cfg     ReputationConfig
	now     time.Time
	domains map[string]*SenderDomain
}

const senderSnapshotVersion = 1

type senderSnapshot struct {
	Version int              `json:"version"`
	Config  ReputationConfig `json:"config"`
	Now     time.Time        `json:"now"`
	Domains []SenderDomain   `json:"domains"`
}

// NewMessagingSenderReputation builds an empty sender reputation desk.
func NewMessagingSenderReputation(cfg ReputationConfig) *MessagingSenderReputation {
	return &MessagingSenderReputation{
		cfg:     cloneConfig(cfg),
		now:     time.Now(),
		domains: make(map[string]*SenderDomain),
	}
}

// Config returns the configured quotas and thresholds.
func (m *MessagingSenderReputation) Config() ReputationConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneConfig(m.cfg)
}

// SetNow moves the sender reputation clock.
func (m *MessagingSenderReputation) SetNow(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
	m.rollAllLocked()
}

// RegisterDomain adds a new sending domain awaiting verification.
func (m *MessagingSenderReputation) RegisterDomain(domain, tenantID string) (SenderDomain, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SenderDomain{}, err
	}
	tenant, err := normalizeTenant(tenantID)
	if err != nil {
		return SenderDomain{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	if _, ok := m.domains[normalized]; ok {
		return SenderDomain{}, ErrDomainExists
	}

	d := &SenderDomain{
		Domain:        normalized,
		TenantIDs:     []string{tenant},
		State:         DomainStatePendingVerification,
		LastQuotaDate: startOfDay(m.now),
	}
	m.domains[normalized] = d
	return cloneSenderDomain(d), nil
}

// AttachTenant associates another tenant with the domain reputation.
func (m *MessagingSenderReputation) AttachTenant(domain, tenantID string) error {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return err
	}
	tenant, err := normalizeTenant(tenantID)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return ErrDomainNotFound
	}
	for _, existing := range d.TenantIDs {
		if existing == tenant {
			return nil
		}
	}
	d.TenantIDs = append(d.TenantIDs, tenant)
	sort.Strings(d.TenantIDs)
	return nil
}

// Tenants returns the tenants sharing one domain reputation.
func (m *MessagingSenderReputation) Tenants(domain string) []string {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.domains[normalized]
	if !ok {
		return nil
	}
	return append([]string(nil), d.TenantIDs...)
}

// VerifyDomain moves a pending domain into warm-up.
func (m *MessagingSenderReputation) VerifyDomain(domain string) (SenderDomain, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SenderDomain{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return SenderDomain{}, ErrDomainNotFound
	}
	if d.State != DomainStatePendingVerification {
		return SenderDomain{}, ErrDomainNotVerified
	}
	if err := validateConfig(m.cfg); err != nil {
		return SenderDomain{}, err
	}
	quota, err := m.quotaForTierLocked(1)
	if err != nil {
		return SenderDomain{}, err
	}

	d.State = DomainStateWarming
	d.Tier = 1
	d.WarmupDay = 1
	d.DailyQuota = quota
	d.UsedToday = 0
	d.LastQuotaDate = startOfDay(m.now)
	d.Frozen = false
	d.FrozenReason = ""
	d.VerifiedAt = m.now
	d.ObservationStart = time.Time{}
	d.ObservationSent = 0
	d.ObservationBounced = 0
	d.ObservationComplained = 0
	return cloneSenderDomain(d), nil
}

// PlanWarmup rolls the day and reports the current warm-up quota.
func (m *MessagingSenderReputation) PlanWarmup(domain string) (WarmupPlan, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return WarmupPlan{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return WarmupPlan{}, ErrDomainNotFound
	}
	return WarmupPlan{
		Domain:     d.Domain,
		Day:        d.WarmupDay,
		Tier:       d.Tier,
		DailyQuota: d.DailyQuota,
		Remaining:  m.remainingQuotaLocked(d),
	}, nil
}

// AdmitSend applies the daily quota to one send request.
func (m *MessagingSenderReputation) AdmitSend(domain string, count int) (SendDecision, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SendDecision{}, err
	}
	if count < 0 {
		return SendDecision{}, ErrInvalidOutcome
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return SendDecision{}, ErrDomainNotFound
	}
	if d.State == DomainStatePendingVerification || d.Tier == 0 {
		return SendDecision{}, ErrDomainNotVerified
	}
	if d.State == DomainStatePaused {
		return SendDecision{}, ErrDomainPaused
	}
	if d.State == DomainStateLimited {
		return SendDecision{
			Domain:    d.Domain,
			Allowed:   0,
			Remaining: 0,
			Tier:      d.Tier,
			Frozen:    d.Frozen,
			Reason:    d.FrozenReason,
		}, nil
	}
	if d.State != DomainStateWarming && d.State != DomainStateStable && d.State != DomainStateObserving {
		return SendDecision{}, ErrDomainNotVerified
	}
	if err := validateConfig(m.cfg); err != nil {
		return SendDecision{}, err
	}

	quota, err := m.quotaForTierLocked(d.Tier)
	if err != nil {
		return SendDecision{}, err
	}
	d.DailyQuota = quota
	remaining := m.remainingQuotaLocked(d)
	allowed := count
	if allowed > remaining {
		allowed = remaining
	}
	d.UsedToday += allowed
	remaining -= allowed
	reason := ""
	if d.Frozen {
		reason = d.FrozenReason
	}
	return SendDecision{
		Domain:    d.Domain,
		Allowed:   allowed,
		Remaining: remaining,
		Tier:      d.Tier,
		Frozen:    d.Frozen,
		Reason:    reason,
	}, nil
}

// RecordOutcome records delivery results and evaluates reputation rates.
func (m *MessagingSenderReputation) RecordOutcome(domain string, sent, bounced, complained int) (ReputationState, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return ReputationState{}, err
	}
	if err := validateOutcome(sent, bounced, complained); err != nil {
		return ReputationState{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return ReputationState{}, ErrDomainNotFound
	}
	if d.State == DomainStatePendingVerification || d.Tier == 0 {
		return ReputationState{}, ErrDomainNotVerified
	}
	if err := validateConfig(m.cfg); err != nil {
		return ReputationState{}, err
	}

	bounceRate := 0
	complaintRate := 0
	if sent > 0 {
		bounceRate = int(int64(bounced) * 1000 / int64(sent))
		complaintRate = int(int64(complained) * 1000 / int64(sent))
	}
	breachedBounce := bounceRate > m.cfg.BounceRatePerMille
	breachedComplaint := complaintRate > m.cfg.ComplaintRatePerMille
	if breachedBounce || breachedComplaint {
		reason := breachReason(breachedBounce, breachedComplaint)
		if err := m.degradeLocked(d, reason); err != nil {
			return ReputationState{}, err
		}
	} else {
		if d.State == DomainStateObserving {
			d.ObservationSent += sent
			d.ObservationBounced += bounced
			d.ObservationComplained += complained
		}
	}

	return ReputationState{
		Domain:                d.Domain,
		State:                 d.State,
		Tier:                  d.Tier,
		BounceRatePerMille:    bounceRate,
		ComplaintRatePerMille: complaintRate,
		Frozen:                d.Frozen,
	}, nil
}

// Degrade lowers the domain one tier and freezes the rest of the day.
func (m *MessagingSenderReputation) Degrade(domain, reason string) (SenderDomain, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SenderDomain{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return SenderDomain{}, ErrDomainNotFound
	}
	if d.State == DomainStatePendingVerification || d.Tier == 0 {
		return SenderDomain{}, ErrDomainNotVerified
	}
	if err := m.degradeLocked(d, reason); err != nil {
		return SenderDomain{}, err
	}
	return cloneSenderDomain(d), nil
}

// Pause immediately stops all sending for the domain.
func (m *MessagingSenderReputation) Pause(domain, reason string) (SenderDomain, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SenderDomain{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return SenderDomain{}, ErrDomainNotFound
	}
	if d.State == DomainStatePendingVerification || d.Tier == 0 {
		return SenderDomain{}, ErrDomainNotVerified
	}
	d.State = DomainStatePaused
	d.Frozen = true
	d.FrozenReason = reason
	d.ObservationStart = time.Time{}
	d.ObservationSent = 0
	d.ObservationBounced = 0
	d.ObservationComplained = 0
	return cloneSenderDomain(d), nil
}

// BeginObservation opens one recovery observation window from limited state.
func (m *MessagingSenderReputation) BeginObservation(domain string) (SenderDomain, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SenderDomain{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return SenderDomain{}, ErrDomainNotFound
	}
	if d.State != DomainStateLimited {
		return SenderDomain{}, ErrObservationNotAllowed
	}
	d.State = DomainStateObserving
	d.ObservationStart = m.now
	d.ObservationSent = 0
	d.ObservationBounced = 0
	d.ObservationComplained = 0
	return cloneSenderDomain(d), nil
}

// FinishObservation closes the observation and raises at most one tier.
func (m *MessagingSenderReputation) FinishObservation(domain string) (SenderDomain, error) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SenderDomain{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return SenderDomain{}, ErrDomainNotFound
	}
	if d.State != DomainStateObserving || d.ObservationStart.IsZero() {
		return SenderDomain{}, ErrNoObservation
	}
	elapsed := m.now.Sub(d.ObservationStart)
	if elapsed < m.cfg.ObservationWindow {
		return SenderDomain{}, ErrObservationWindow
	}
	if err := validateConfig(m.cfg); err != nil {
		return SenderDomain{}, err
	}

	newTier := d.Tier + 1
	if newTier > m.cfg.StableTier {
		newTier = m.cfg.StableTier
	}
	quota, err := m.quotaForTierLocked(newTier)
	if err != nil {
		return SenderDomain{}, err
	}
	d.Tier = newTier
	d.DailyQuota = quota
	d.Frozen = false
	d.FrozenReason = ""
	d.ObservationStart = time.Time{}
	d.ObservationSent = 0
	d.ObservationBounced = 0
	d.ObservationComplained = 0
	if newTier >= m.cfg.StableTier {
		d.State = DomainStateStable
		d.WarmupDay = m.cfg.StableTier
	} else {
		d.State = DomainStateWarming
		d.WarmupDay = newTier
	}
	d.LastQuotaDate = startOfDay(m.now)
	return cloneSenderDomain(d), nil
}

// DomainState returns a copy of one sending domain record.
func (m *MessagingSenderReputation) DomainState(domain string) (SenderDomain, bool) {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return SenderDomain{}, false
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return SenderDomain{}, false
	}
	return cloneSenderDomain(d), true
}

// RemainingQuota returns the messages still allowed today.
func (m *MessagingSenderReputation) RemainingQuota(domain string) int {
	normalized, err := normalizeDomain(domain)
	if err != nil {
		return 0
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.rollAllLocked()
	d, ok := m.domains[normalized]
	if !ok {
		return 0
	}
	return m.remainingQuotaLocked(d)
}

// Snapshot serialises the sender reputation desk for recovery.
func (m *MessagingSenderReputation) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if err := validateConfig(m.cfg); err != nil {
		return nil, err
	}

	domains := make([]SenderDomain, 0, len(m.domains))
	for _, d := range m.domains {
		domains = append(domains, cloneSenderDomain(d))
	}
	sort.Slice(domains, func(i, j int) bool {
		return domains[i].Domain < domains[j].Domain
	})

	payload, err := json.Marshal(senderSnapshot{
		Version: senderSnapshotVersion,
		Config:  cloneConfig(m.cfg),
		Now:     m.now,
		Domains: domains,
	})
	if err != nil {
		return nil, err
	}
	return payload, nil
}

// Restore replaces the sender reputation desk content with a snapshot payload.
func (m *MessagingSenderReputation) Restore(data []byte) error {
	var snap senderSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != senderSnapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateConfig(snap.Config); err != nil {
		return ErrBadSnapshot
	}

	restored := make(map[string]*SenderDomain, len(snap.Domains))
	for i := range snap.Domains {
		candidateCopy := cloneSenderDomain(&snap.Domains[i])
		candidate := &candidateCopy
		normalized, err := normalizeDomain(candidate.Domain)
		if err != nil || normalized != candidate.Domain {
			return ErrBadSnapshot
		}
		if _, exists := restored[normalized]; exists {
			return ErrBadSnapshot
		}
		if err := validateSnapshotDomain(candidate, snap.Config); err != nil {
			return ErrBadSnapshot
		}
		restored[normalized] = candidate
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = cloneConfig(snap.Config)
	m.now = snap.Now
	m.domains = restored
	return nil
}

func cloneConfig(cfg ReputationConfig) ReputationConfig {
	cloned := cfg
	if cfg.TierQuotas == nil {
		cloned.TierQuotas = nil
		return cloned
	}
	cloned.TierQuotas = make(map[int]int, len(cfg.TierQuotas))
	for tier, quota := range cfg.TierQuotas {
		cloned.TierQuotas[tier] = quota
	}
	return cloned
}

func cloneSenderDomain(d *SenderDomain) SenderDomain {
	cloned := *d
	cloned.TenantIDs = append([]string(nil), d.TenantIDs...)
	return cloned
}

func validateConfig(cfg ReputationConfig) error {
	if cfg.StableTier < 1 {
		return ErrInvalidTierConfig
	}
	for tier := 1; tier <= cfg.StableTier; tier++ {
		quota, ok := cfg.TierQuotas[tier]
		if !ok || quota <= 0 {
			return ErrInvalidTierConfig
		}
	}
	return nil
}

func (m *MessagingSenderReputation) quotaForTierLocked(tier int) (int, error) {
	if tier < 1 || tier > m.cfg.StableTier {
		return 0, ErrInvalidTierConfig
	}
	quota, ok := m.cfg.TierQuotas[tier]
	if !ok || quota <= 0 {
		return 0, ErrInvalidTierConfig
	}
	return quota, nil
}

func (m *MessagingSenderReputation) rollAllLocked() {
	for _, d := range m.domains {
		m.rollDomainLocked(d)
	}
}

func (m *MessagingSenderReputation) rollDomainLocked(d *SenderDomain) {
	day := startOfDay(m.now)
	if d.LastQuotaDate.IsZero() {
		d.LastQuotaDate = day
		return
	}
	lastDay := dayInUTC(d.LastQuotaDate)
	currentDay := dayInUTC(m.now)
	if !lastDay.Before(currentDay) {
		return
	}

	days := int(currentDay.Sub(lastDay) / (24 * time.Hour))
	d.UsedToday = 0
	d.Frozen = false
	d.LastQuotaDate = day

	if d.State == DomainStateWarming {
		d.WarmupDay += days
		d.Tier += days
		if d.Tier > m.cfg.StableTier {
			d.Tier = m.cfg.StableTier
		}
		if d.Tier >= m.cfg.StableTier {
			d.State = DomainStateStable
			d.WarmupDay = m.cfg.StableTier
		} else if d.WarmupDay > m.cfg.StableTier {
			d.WarmupDay = m.cfg.StableTier
		}
	}
	if d.Tier > 0 {
		if quota, err := m.quotaForTierLocked(d.Tier); err == nil {
			d.DailyQuota = quota
		}
	}
}

func (m *MessagingSenderReputation) remainingQuotaLocked(d *SenderDomain) int {
	switch d.State {
	case DomainStatePendingVerification, DomainStatePaused, DomainStateLimited:
		return 0
	}
	if d.Frozen || d.DailyQuota <= d.UsedToday {
		return 0
	}
	return d.DailyQuota - d.UsedToday
}

func (m *MessagingSenderReputation) degradeLocked(d *SenderDomain, reason string) error {
	newTier := d.Tier - 1
	if newTier < 1 {
		newTier = 1
	}
	quota, err := m.quotaForTierLocked(newTier)
	if err != nil {
		return err
	}
	d.Tier = newTier
	d.DailyQuota = quota
	d.Frozen = true
	d.FrozenReason = reason
	if d.State != DomainStatePaused {
		d.State = DomainStateLimited
	}
	d.ObservationStart = time.Time{}
	d.ObservationSent = 0
	d.ObservationBounced = 0
	d.ObservationComplained = 0
	return nil
}

func validateOutcome(sent, bounced, complained int) error {
	if sent < 0 || bounced < 0 || complained < 0 {
		return ErrInvalidOutcome
	}
	if int64(bounced)+int64(complained) > int64(sent) {
		return ErrInvalidOutcome
	}
	return nil
}

func breachReason(bounced, complained bool) string {
	switch {
	case bounced && complained:
		return "bounce rate exceeded; complaint rate exceeded"
	case bounced:
		return "bounce rate exceeded"
	default:
		return "complaint rate exceeded"
	}
}

func normalizeDomain(domain string) (string, error) {
	if domain != strings.TrimSpace(domain) || domain == "" {
		return "", ErrInvalidDomain
	}
	normalized := strings.ToLower(domain)
	if len(normalized) > 253 {
		return "", ErrInvalidDomain
	}
	for i := 0; i < len(normalized); i++ {
		if normalized[i] >= 0x80 || unicode.IsSpace(rune(normalized[i])) || unicode.IsControl(rune(normalized[i])) {
			return "", ErrInvalidDomain
		}
	}
	labels := strings.Split(normalized, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return "", ErrInvalidDomain
		}
		if label[0] == '-' || label[len(label)-1] == '-' {
			return "", ErrInvalidDomain
		}
		for i := 0; i < len(label); i++ {
			ch := label[i]
			if (ch < 'a' || ch > 'z') && (ch < '0' || ch > '9') && ch != '-' {
				return "", ErrInvalidDomain
			}
		}
	}
	return normalized, nil
}

func normalizeTenant(tenantID string) (string, error) {
	if tenantID != strings.TrimSpace(tenantID) || tenantID == "" {
		return "", ErrInvalidDomain
	}
	for _, r := range tenantID {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", ErrInvalidDomain
		}
	}
	return tenantID, nil
}

func validateSnapshotDomain(d *SenderDomain, cfg ReputationConfig) error {
	if len(d.TenantIDs) == 0 {
		return fmt.Errorf("%w: no tenants", ErrBadSnapshot)
	}
	seenTenants := make(map[string]struct{}, len(d.TenantIDs))
	previousTenant := ""
	for i, tenant := range d.TenantIDs {
		normalized, err := normalizeTenant(tenant)
		if err != nil || normalized != tenant {
			return ErrBadSnapshot
		}
		if _, exists := seenTenants[tenant]; exists {
			return ErrBadSnapshot
		}
		if i > 0 && tenant < previousTenant {
			return ErrBadSnapshot
		}
		seenTenants[tenant] = struct{}{}
		previousTenant = tenant
	}

	if d.Tier < 0 || d.WarmupDay < 0 || d.DailyQuota < 0 || d.UsedToday < 0 {
		return ErrBadSnapshot
	}
	if d.ObservationSent < 0 || d.ObservationBounced < 0 || d.ObservationComplained < 0 {
		return ErrBadSnapshot
	}

	switch d.State {
	case DomainStatePendingVerification:
		if d.Tier != 0 || d.WarmupDay != 0 || d.DailyQuota != 0 || d.UsedToday != 0 {
			return ErrBadSnapshot
		}
	case DomainStateWarming, DomainStateStable, DomainStateLimited, DomainStatePaused, DomainStateObserving:
		if d.Tier < 1 || d.Tier > cfg.StableTier {
			return ErrBadSnapshot
		}
		quota, ok := cfg.TierQuotas[d.Tier]
		if !ok || quota != d.DailyQuota {
			return ErrBadSnapshot
		}
	default:
		return ErrBadSnapshot
	}
	if d.State == DomainStateWarming {
		if d.WarmupDay < 1 || d.WarmupDay > cfg.StableTier {
			return ErrBadSnapshot
		}
	}
	if d.State == DomainStateStable && (d.Tier != cfg.StableTier || d.WarmupDay != cfg.StableTier) {
		return ErrBadSnapshot
	}
	if d.State == DomainStateObserving && d.ObservationStart.IsZero() {
		return ErrBadSnapshot
	}
	return nil
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func dayInUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
