package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRule         = errors.New("invalid segment rule")
	ErrRuleState           = errors.New("segment rule state conflict")
	ErrRuleNotPublished    = errors.New("segment rule not published")
	ErrRuleVersionNotFound = errors.New("segment rule version not found")
	ErrInvalidCustomer     = errors.New("invalid customer")
	ErrGenerationNotFound  = errors.New("membership generation not found")
	ErrGenerationState     = errors.New("membership generation state conflict")
	ErrGenerationSealed    = errors.New("membership generation sealed")
	ErrGenerationNotSealed = errors.New("membership generation not sealed")
	ErrSegmentMismatch     = errors.New("membership generation segment mismatch")
	ErrBadSnapshot         = errors.New("malformed membership snapshot")
)

// Rule version states.
const (
	RuleStateDraft     = "draft"
	RuleStatePublished = "published"
)

// Membership generation states.
const (
	GenerationBuilding = "building"
	GenerationSealed   = "sealed"
	GenerationActive   = "active"
	GenerationArchived = "archived"
)

// Difference categories returned by Diff.
const (
	ChangeEntered   = "entered"
	ChangeExited    = "exited"
	ChangeAttribute = "attribute"
)

// CustomerAttributes is the attribute snapshot of one customer.
type CustomerAttributes struct {
	CustomerID string
	Tags       []string
	Values     map[string]string
}

// SegmentRule describes the membership conditions of one segment.
type SegmentRule struct {
	RuleID        string
	IncludeTags   []string
	ExcludeTags   []string
	RequiredAttrs map[string]string
}

// SegmentRuleVersion is one immutable published or draft rule version.
type SegmentRuleVersion struct {
	SegmentID   string
	Version     int
	Rule        SegmentRule
	State       string
	PublishedAt time.Time
}

// Membership is one customer captured inside a generation.
type Membership struct {
	CustomerID  string
	Tags        []string
	Values      map[string]string
	RuleVersion int
}

// MembershipGeneration is one generation of segment membership.
type MembershipGeneration struct {
	GenerationID       string
	SegmentID          string
	RuleVersion        int
	AttributeWatermark int64
	State              string
	Members            []Membership
	MemberCount        int
	SealedAt           time.Time
}

// MembershipExit explains why a customer left a generation.
type MembershipExit struct {
	CustomerID  string
	RuleVersion int
	ExcludedBy  string
}

// MembershipChange is one attribute difference of a retained customer.
type MembershipChange struct {
	CustomerID string
	Field      string
	From       string
	To         string
}

// MembershipDiff is the three-way result of comparing two sealed generations.
type MembershipDiff struct {
	Entered []string
	Exited  []MembershipExit
	Changed []MembershipChange
}

// CrmMembershipGeneration owns rule versions, membership generations and diffs.
type CrmMembershipGeneration struct {
	mu  sync.Mutex
	now time.Time
}

// NewCrmMembershipGeneration builds an empty generation store.
func NewCrmMembershipGeneration() *CrmMembershipGeneration {
	return &CrmMembershipGeneration{}
}

// SetNow moves the store clock used for version and seal timestamps.
func (c *CrmMembershipGeneration) SetNow(now time.Time) {
	c.now = now
}

// UpsertCustomer stores the latest attribute snapshot of one customer.
func (c *CrmMembershipGeneration) UpsertCustomer(customerID string, tags []string, values map[string]string) (int64, error) {
	return 0, errNotImplemented
}

// DraftRule creates the next draft version of a segment rule.
func (c *CrmMembershipGeneration) DraftRule(segmentID string, rule SegmentRule) (SegmentRuleVersion, error) {
	return SegmentRuleVersion{}, errNotImplemented
}

// PublishRule moves one draft version to the published state.
func (c *CrmMembershipGeneration) PublishRule(segmentID string, version int) (SegmentRuleVersion, error) {
	return SegmentRuleVersion{}, errNotImplemented
}

// RuleVersion returns one rule version of a segment.
func (c *CrmMembershipGeneration) RuleVersion(segmentID string, version int) (SegmentRuleVersion, bool) {
	return SegmentRuleVersion{}, false
}

// StartGeneration pins the latest published rule and builds a new generation.
func (c *CrmMembershipGeneration) StartGeneration(segmentID string) (MembershipGeneration, error) {
	return MembershipGeneration{}, errNotImplemented
}

// SealGeneration freezes members and member count as one unit.
func (c *CrmMembershipGeneration) SealGeneration(generationID string) (MembershipGeneration, error) {
	return MembershipGeneration{}, errNotImplemented
}

// Activate makes one sealed generation the active generation of its segment.
func (c *CrmMembershipGeneration) Activate(generationID string) (MembershipGeneration, error) {
	return MembershipGeneration{}, errNotImplemented
}

// Archive retires one sealed or active generation from further use.
func (c *CrmMembershipGeneration) Archive(generationID string) (MembershipGeneration, error) {
	return MembershipGeneration{}, errNotImplemented
}

// Diff compares two sealed generations of the same segment.
func (c *CrmMembershipGeneration) Diff(leftID, rightID string) (MembershipDiff, error) {
	return MembershipDiff{}, errNotImplemented
}

// Members returns a copy of the members captured by one generation.
func (c *CrmMembershipGeneration) Members(generationID string) ([]Membership, error) {
	return nil, errNotImplemented
}

// Generation returns one generation record.
func (c *CrmMembershipGeneration) Generation(generationID string) (MembershipGeneration, bool) {
	return MembershipGeneration{}, false
}

// ActiveGeneration returns the active generation of one segment.
func (c *CrmMembershipGeneration) ActiveGeneration(segmentID string) (MembershipGeneration, bool) {
	return MembershipGeneration{}, false
}

// Snapshot serialises rule versions, generations and the attribute ledger.
func (c *CrmMembershipGeneration) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the store content with a snapshot payload.
func (c *CrmMembershipGeneration) Restore(data []byte) error {
	return errNotImplemented
}
