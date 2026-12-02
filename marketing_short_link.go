package task

import (
	"errors"
	"sync"
)

// LinkConfig carries the campaign-level limits used by MarketingShortLink.
type LinkConfig struct {
	AliasLimitPerCampaign  int
	ClickWindowLimit       int
	DedupeWindowSeconds    int64
	RecycleCooldownSeconds int64
}

// ResolveResult is the snapshot returned to a visitor when a short link is resolved.
type ResolveResult struct {
	CampaignID    string
	Alias         string
	Target        string
	TargetVersion int
}

// ClickResult reports whether a click was counted and why.
type ClickResult struct {
	Counted bool
	Reason  string
	Total   int
}

// Alias lifecycle states.
const (
	AliasStateReserved = "reserved"
	AliasStateActive   = "active"
	AliasStateExpired  = "expired"
	AliasStateRecycled = "recycled"
	AliasStateFrozen   = "frozen"
)

// Reasons reported by ClickResult when a click is not counted.
const (
	clickReasonDuplicate = "duplicate"
	clickReasonLimited   = "limit"
)

var (
	ErrAliasTaken       = errors.New("alias already taken")
	ErrAliasNotFound    = errors.New("alias not found")
	ErrAliasNotReserved = errors.New("alias not reserved")
	ErrAliasNotActive   = errors.New("alias not active")
	ErrLinkExpired      = errors.New("link expired")
	ErrLinkRecycled     = errors.New("link recycled")
	ErrLinkFrozen       = errors.New("link frozen")
	ErrAliasCooldown    = errors.New("alias in cooldown")
	ErrAliasLimit       = errors.New("campaign alias limit reached")
	ErrInvalidArgument  = errors.New("invalid argument")
)

// aliasKey identifies an alias within the scope of a single campaign.
type aliasKey struct {
	campaignID string
	alias      string
}

// dedupeKey is the full deduplication key: short link scope is provided by the
// owning alias entry, and the key combines the visitor identifier with the
// dedupe window the click timestamp falls into.
type dedupeKey struct {
	visitorID string
	window    int64
}

// clickRecord is one counted click, permanently attributed to the target
// version that was current when the click happened.
type clickRecord struct {
	visitorID string
	window    int64
	target    string
	at        int64
}

// aliasEntry is the complete mutable snapshot of one short link. Every field is
// guarded by MarketingShortLink.mu so readers always observe a coherent state.
type aliasEntry struct {
	campaignID    string
	alias         string
	state         string
	target        string
	currentTarget string
	version       int
	clicks        []clickRecord
	seen          map[dedupeKey]struct{}
	cooldownUntil int64
	priorState    string
}

// MarketingShortLink owns campaign short-link aliases, target versions and clicks.
type MarketingShortLink struct {
	mu      sync.RWMutex
	cfg     LinkConfig
	entries map[aliasKey]*aliasEntry
}

// NewMarketingShortLink creates an empty short-link registry.
func NewMarketingShortLink(cfg LinkConfig) *MarketingShortLink {
	return &MarketingShortLink{
		cfg:     cfg,
		entries: make(map[aliasKey]*aliasEntry),
	}
}

func (m *MarketingShortLink) lookupLocked(campaignID, alias string) (*aliasEntry, error) {
	entry, ok := m.entries[aliasKey{campaignID: campaignID, alias: alias}]
	if !ok {
		return nil, ErrAliasNotFound
	}
	return entry, nil
}

// campaignAliasCountLocked counts aliases currently occupying a campaign slot.
// Recycled aliases have released their slot and start a fresh lifecycle once
// the cooldown elapses, so they are excluded.
func (m *MarketingShortLink) campaignAliasCountLocked(campaignID string) int {
	count := 0
	for key, entry := range m.entries {
		if key.campaignID == campaignID && entry.state != AliasStateRecycled {
			count++
		}
	}
	return count
}

func (m *MarketingShortLink) dedupeWindow(at int64) int64 {
	window := m.cfg.DedupeWindowSeconds
	if window <= 0 {
		return at
	}
	if at < 0 {
		return at / window
	}
	return at / window
}

// ReserveAlias reserves an alias inside a campaign without making it resolvable.
func (m *MarketingShortLink) ReserveAlias(campaignID, alias, target string, at int64) error {
	if campaignID == "" || alias == "" {
		return ErrInvalidArgument
	}
	key := aliasKey{campaignID: campaignID, alias: alias}

	m.mu.Lock()
	defer m.mu.Unlock()

	if entry, ok := m.entries[key]; ok {
		if entry.state == AliasStateRecycled {
			if at < entry.cooldownUntil {
				return ErrAliasCooldown
			}
			if m.cfg.AliasLimitPerCampaign > 0 &&
				m.campaignAliasCountLocked(campaignID) >= m.cfg.AliasLimitPerCampaign {
				return ErrAliasLimit
			}
			entry.reset(campaignID, alias, target)
			return nil
		}
		return ErrAliasTaken
	}

	if m.cfg.AliasLimitPerCampaign > 0 &&
		m.campaignAliasCountLocked(campaignID) >= m.cfg.AliasLimitPerCampaign {
		return ErrAliasLimit
	}

	m.entries[key] = newAliasEntry(campaignID, alias, target)
	return nil
}

func newAliasEntry(campaignID, alias, target string) *aliasEntry {
	return &aliasEntry{
		campaignID:    campaignID,
		alias:         alias,
		state:         AliasStateReserved,
		target:        target,
		currentTarget: target,
		version:       0,
		clicks:        make([]clickRecord, 0),
		seen:          make(map[dedupeKey]struct{}),
	}
}

func (e *aliasEntry) reset(campaignID, alias, target string) {
	e.campaignID = campaignID
	e.alias = alias
	e.state = AliasStateReserved
	e.target = target
	e.currentTarget = target
	e.version = 0
	e.clicks = make([]clickRecord, 0)
	e.seen = make(map[dedupeKey]struct{})
	e.cooldownUntil = 0
	e.priorState = ""
}

// Activate turns a reserved alias into a resolvable short link.
func (m *MarketingShortLink) Activate(campaignID, alias string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return err
	}
	switch entry.state {
	case AliasStateFrozen:
		return ErrLinkFrozen
	case AliasStateReserved:
		entry.state = AliasStateActive
		entry.version = 1
		return nil
	case AliasStateExpired:
		return ErrLinkExpired
	case AliasStateRecycled:
		return ErrLinkRecycled
	default:
		return ErrAliasNotReserved
	}
}

// Retarget publishes a new target version for an active short link.
func (m *MarketingShortLink) Retarget(campaignID, alias, target string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return err
	}
	switch entry.state {
	case AliasStateFrozen:
		return ErrLinkFrozen
	case AliasStateActive:
		entry.version++
		entry.target = target
		entry.currentTarget = target
		return nil
	case AliasStateExpired:
		return ErrLinkExpired
	case AliasStateRecycled:
		return ErrLinkRecycled
	default:
		return ErrAliasNotActive
	}
}

// Resolve reads the current target snapshot for a visitor.
func (m *MarketingShortLink) Resolve(campaignID, alias string, at int64) (ResolveResult, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return ResolveResult{}, err
	}
	switch entry.state {
	case AliasStateFrozen:
		return ResolveResult{}, ErrLinkFrozen
	case AliasStateActive:
		return ResolveResult{
			CampaignID:    entry.campaignID,
			Alias:         entry.alias,
			Target:        entry.currentTarget,
			TargetVersion: entry.version,
		}, nil
	case AliasStateExpired:
		return ResolveResult{}, ErrLinkExpired
	case AliasStateRecycled:
		return ResolveResult{}, ErrLinkRecycled
	default:
		return ResolveResult{}, ErrAliasNotActive
	}
}

// RecordClick records a click after window deduplication.
func (m *MarketingShortLink) RecordClick(campaignID, alias, visitorID string, at int64) (ClickResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return ClickResult{}, err
	}
	switch entry.state {
	case AliasStateFrozen:
		return ClickResult{}, ErrLinkFrozen
	case AliasStateExpired:
		return ClickResult{}, ErrLinkExpired
	case AliasStateRecycled:
		return ClickResult{}, ErrLinkRecycled
	case AliasStateActive:
	default:
		return ClickResult{}, ErrAliasNotActive
	}

	key := dedupeKey{visitorID: visitorID, window: m.dedupeWindow(at)}
	if _, ok := entry.seen[key]; ok {
		return ClickResult{Counted: false, Reason: clickReasonDuplicate, Total: len(entry.clicks)}, nil
	}
	if m.cfg.ClickWindowLimit > 0 && len(entry.clicks) >= m.cfg.ClickWindowLimit {
		return ClickResult{Counted: false, Reason: clickReasonLimited, Total: len(entry.clicks)}, nil
	}

	entry.clicks = append(entry.clicks, clickRecord{
		visitorID: visitorID,
		window:    key.window,
		target:    entry.currentTarget,
		at:        at,
	})
	entry.seen[key] = struct{}{}
	return ClickResult{Counted: true, Total: len(entry.clicks)}, nil
}

// Expire moves an active link into the expired state.
func (m *MarketingShortLink) Expire(campaignID, alias string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return err
	}
	switch entry.state {
	case AliasStateFrozen:
		return ErrLinkFrozen
	case AliasStateActive:
		entry.state = AliasStateExpired
		return nil
	case AliasStateExpired:
		return ErrLinkExpired
	case AliasStateRecycled:
		return ErrLinkRecycled
	default:
		return ErrAliasNotActive
	}
}

// Recycle releases an expired alias and starts its cooldown.
func (m *MarketingShortLink) Recycle(campaignID, alias string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return err
	}
	switch entry.state {
	case AliasStateFrozen:
		return ErrLinkFrozen
	case AliasStateExpired:
		entry.state = AliasStateRecycled
		entry.cooldownUntil = at + m.cfg.RecycleCooldownSeconds
		return nil
	case AliasStateRecycled:
		return ErrLinkRecycled
	default:
		return ErrAliasNotActive
	}
}

// AliasState returns the lifecycle state of an alias.
func (m *MarketingShortLink) AliasState(campaignID, alias string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return "", err
	}
	return entry.state, nil
}

// TargetVersion returns the current target version of a short link.
func (m *MarketingShortLink) TargetVersion(campaignID, alias string) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return 0, err
	}
	return entry.version, nil
}

// ClickCount returns the total counted clicks of a short link.
func (m *MarketingShortLink) ClickCount(campaignID, alias string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return 0
	}
	return len(entry.clicks)
}

// ClickCountForTarget returns counted clicks that happened while a target was current.
func (m *MarketingShortLink) ClickCountForTarget(campaignID, alias, target string) int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return 0
	}
	count := 0
	for _, record := range entry.clicks {
		if record.target == target {
			count++
		}
	}
	return count
}

// Freeze suspends an active short link after a report.
func (m *MarketingShortLink) Freeze(campaignID, alias string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return err
	}
	switch entry.state {
	case AliasStateFrozen:
		return ErrLinkFrozen
	case AliasStateActive:
		entry.priorState = entry.state
		entry.state = AliasStateFrozen
		return nil
	case AliasStateExpired:
		return ErrLinkExpired
	case AliasStateRecycled:
		return ErrLinkRecycled
	default:
		return ErrAliasNotActive
	}
}

// Unfreeze restores a frozen short link.
func (m *MarketingShortLink) Unfreeze(campaignID, alias string, at int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry, err := m.lookupLocked(campaignID, alias)
	if err != nil {
		return err
	}
	if entry.state != AliasStateFrozen {
		return ErrLinkFrozen
	}
	restored := entry.priorState
	if restored == "" {
		restored = AliasStateActive
	}
	entry.state = restored
	entry.priorState = ""
	return nil
}
