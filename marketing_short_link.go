package task

import "errors"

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

var (
	errNotImplemented = errors.New("not implemented")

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

// MarketingShortLink owns campaign short-link aliases, target versions and clicks.
type MarketingShortLink struct {
	cfg LinkConfig
}

// NewMarketingShortLink creates an empty short-link registry.
func NewMarketingShortLink(cfg LinkConfig) *MarketingShortLink {
	return &MarketingShortLink{cfg: cfg}
}

// ReserveAlias reserves an alias inside a campaign without making it resolvable.
func (m *MarketingShortLink) ReserveAlias(campaignID, alias, target string, at int64) error {
	return errNotImplemented
}

// Activate turns a reserved alias into a resolvable short link.
func (m *MarketingShortLink) Activate(campaignID, alias string, at int64) error {
	return errNotImplemented
}

// Retarget publishes a new target version for an active short link.
func (m *MarketingShortLink) Retarget(campaignID, alias, target string, at int64) error {
	return errNotImplemented
}

// Resolve reads the current target snapshot for a visitor.
func (m *MarketingShortLink) Resolve(campaignID, alias string, at int64) (ResolveResult, error) {
	return ResolveResult{}, errNotImplemented
}

// RecordClick records a click after window deduplication.
func (m *MarketingShortLink) RecordClick(campaignID, alias, visitorID string, at int64) (ClickResult, error) {
	return ClickResult{}, errNotImplemented
}

// Expire moves an active link into the expired state.
func (m *MarketingShortLink) Expire(campaignID, alias string, at int64) error {
	return errNotImplemented
}

// Recycle releases an expired alias and starts its cooldown.
func (m *MarketingShortLink) Recycle(campaignID, alias string, at int64) error {
	return errNotImplemented
}

// AliasState returns the lifecycle state of an alias.
func (m *MarketingShortLink) AliasState(campaignID, alias string) (string, error) {
	return "", errNotImplemented
}

// TargetVersion returns the current target version of a short link.
func (m *MarketingShortLink) TargetVersion(campaignID, alias string) (int, error) {
	return 0, errNotImplemented
}

// ClickCount returns the total counted clicks of a short link.
func (m *MarketingShortLink) ClickCount(campaignID, alias string) int {
	return 0
}

// ClickCountForTarget returns counted clicks that happened while a target was current.
func (m *MarketingShortLink) ClickCountForTarget(campaignID, alias, target string) int {
	return 0
}

// Freeze suspends an active short link after a report.
func (m *MarketingShortLink) Freeze(campaignID, alias string, at int64) error {
	return errNotImplemented
}

// Unfreeze restores a frozen short link.
func (m *MarketingShortLink) Unfreeze(campaignID, alias string, at int64) error {
	return errNotImplemented
}
