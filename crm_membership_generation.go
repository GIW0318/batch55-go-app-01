package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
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

type customerRecord struct {
	CustomerID string            `json:"customer_id"`
	Tags       []string          `json:"tags,omitempty"`
	Values     map[string]string `json:"values,omitempty"`
	Watermark  int64             `json:"watermark"`
}

type customerChange struct {
	CustomerID string            `json:"customer_id"`
	Tags       []string          `json:"tags,omitempty"`
	Values     map[string]string `json:"values,omitempty"`
	Watermark  int64             `json:"watermark"`
}

// CrmMembershipGeneration owns rule versions, membership generations and diffs.
type CrmMembershipGeneration struct {
	mu sync.Mutex

	now time.Time

	customers map[string]customerRecord
	history   []customerChange

	rules            map[string]map[int]SegmentRuleVersion
	nextRuleVersions map[string]int

	generations       map[string]MembershipGeneration
	nextGenerationSeq int64

	active     map[string]string
	mergedInto map[string]string

	nextWatermark int64
}

// NewCrmMembershipGeneration builds an empty generation store.
func NewCrmMembershipGeneration() *CrmMembershipGeneration {
	c := &CrmMembershipGeneration{}
	c.initLocked()
	return c
}

// SetNow moves the store clock used for version and seal timestamps.
func (c *CrmMembershipGeneration) SetNow(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()
	c.now = now
}

// UpsertCustomer stores the latest attribute snapshot of one customer.
func (c *CrmMembershipGeneration) UpsertCustomer(customerID string, tags []string, values map[string]string) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	customerID = strings.TrimSpace(customerID)
	if customerID == "" {
		return 0, ErrInvalidCustomer
	}

	mergeFrom, mergeTo, cleanTags, cleanValues := parseMergeHints(customerID, tags, values)
	if mergeTo != "" && mergeTo != customerID {
		target := strings.TrimSpace(mergeTo)
		if target == "" {
			return 0, ErrInvalidCustomer
		}
		target = c.resolveCustomerLocked(target)
		if target == customerID || target == "" {
			return 0, ErrInvalidCustomer
		}
		c.mergeCustomerRecordLocked(target, customerID)
		c.mergedInto[customerID] = target
		c.nextWatermark++
		c.storeCustomerSnapshotLocked(target, cleanTags, cleanValues, c.nextWatermark, true)
		return c.nextWatermark, nil
	}

	target := c.resolveCustomerLocked(customerID)
	if target == "" {
		target = customerID
	}

	if mergeFrom != "" && mergeFrom != target {
		from := strings.TrimSpace(mergeFrom)
		if from == "" {
			return 0, ErrInvalidCustomer
		}
		from = c.resolveCustomerLocked(from)
		if from == target {
			mergeFrom = ""
		} else if c.wouldCreateMergeCycleLocked(from, target) {
			return 0, ErrInvalidCustomer
		} else {
			c.mergedInto[from] = target
		}
	}

	c.nextWatermark++
	c.storeCustomerSnapshotLocked(target, cleanTags, cleanValues, c.nextWatermark, mergeFrom != "")
	if mergeFrom != "" {
		c.mergeCustomerRecordLocked(target, mergeFrom)
	}
	return c.nextWatermark, nil
}

// DraftRule creates the next draft version of a segment rule.
func (c *CrmMembershipGeneration) DraftRule(segmentID string, rule SegmentRule) (SegmentRuleVersion, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	segmentID = strings.TrimSpace(segmentID)
	rule.RuleID = strings.TrimSpace(rule.RuleID)
	if segmentID == "" || rule.RuleID == "" {
		return SegmentRuleVersion{}, ErrInvalidRule
	}

	version := c.nextRuleVersionLocked(segmentID)
	c.nextRuleVersions[segmentID] = version + 1
	versioned := SegmentRuleVersion{
		SegmentID: segmentID,
		Version:   version,
		Rule:      cloneRule(rule),
		State:     RuleStateDraft,
	}
	if c.rules[segmentID] == nil {
		c.rules[segmentID] = make(map[int]SegmentRuleVersion)
	}
	c.rules[segmentID][version] = versioned
	return cloneRuleVersion(versioned), nil
}

// PublishRule moves one draft version to the published state.
func (c *CrmMembershipGeneration) PublishRule(segmentID string, version int) (SegmentRuleVersion, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	segmentID = strings.TrimSpace(segmentID)
	versions := c.rules[segmentID]
	rule, ok := versions[version]
	if !ok {
		return SegmentRuleVersion{}, ErrRuleVersionNotFound
	}
	if rule.State != RuleStateDraft {
		return SegmentRuleVersion{}, ErrRuleState
	}
	rule.State = RuleStatePublished
	rule.PublishedAt = c.now
	versions[version] = rule
	return cloneRuleVersion(rule), nil
}

// RuleVersion returns one rule version of a segment.
func (c *CrmMembershipGeneration) RuleVersion(segmentID string, version int) (SegmentRuleVersion, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	rule, ok := c.rules[strings.TrimSpace(segmentID)][version]
	if !ok {
		return SegmentRuleVersion{}, false
	}
	return cloneRuleVersion(rule), true
}

// StartGeneration pins the latest published rule and builds a new generation.
func (c *CrmMembershipGeneration) StartGeneration(segmentID string) (MembershipGeneration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	segmentID = strings.TrimSpace(segmentID)
	rule, ok := c.latestPublishedRuleLocked(segmentID)
	if !ok {
		return MembershipGeneration{}, ErrRuleNotPublished
	}

	members := c.buildMembersLocked(rule.Rule, rule.Version)
	c.nextGenerationSeq++
	generation := MembershipGeneration{
		GenerationID:       fmt.Sprintf("generation-%d", c.nextGenerationSeq),
		SegmentID:          segmentID,
		RuleVersion:        rule.Version,
		AttributeWatermark: c.nextWatermark,
		State:              GenerationBuilding,
		Members:            members,
		MemberCount:        len(members),
	}
	c.generations[generation.GenerationID] = cloneGeneration(generation)
	return cloneGeneration(generation), nil
}

// SealGeneration freezes members and member count as one unit.
func (c *CrmMembershipGeneration) SealGeneration(generationID string) (MembershipGeneration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	generation, ok := c.generations[generationID]
	if !ok {
		return MembershipGeneration{}, ErrGenerationNotFound
	}
	if generation.State != GenerationBuilding {
		return MembershipGeneration{}, ErrGenerationSealed
	}

	generation.Members = cloneMembers(generation.Members)
	generation.MemberCount = len(generation.Members)
	generation.State = GenerationSealed
	generation.SealedAt = c.now
	c.generations[generationID] = cloneGeneration(generation)
	return cloneGeneration(generation), nil
}

// Activate makes one sealed generation the active generation of its segment.
func (c *CrmMembershipGeneration) Activate(generationID string) (MembershipGeneration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	generation, ok := c.generations[generationID]
	if !ok {
		return MembershipGeneration{}, ErrGenerationNotFound
	}
	if generation.State != GenerationSealed {
		return MembershipGeneration{}, ErrGenerationState
	}

	if oldID, ok := c.active[generation.SegmentID]; ok && oldID != generationID {
		if old, exists := c.generations[oldID]; exists && old.State == GenerationActive {
			old.State = GenerationArchived
			c.generations[oldID] = cloneGeneration(old)
		}
	}

	generation.State = GenerationActive
	c.generations[generationID] = cloneGeneration(generation)
	c.active[generation.SegmentID] = generationID
	return cloneGeneration(generation), nil
}

// Archive retires one sealed or active generation from further use.
func (c *CrmMembershipGeneration) Archive(generationID string) (MembershipGeneration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	generation, ok := c.generations[generationID]
	if !ok {
		return MembershipGeneration{}, ErrGenerationNotFound
	}
	if generation.State != GenerationSealed && generation.State != GenerationActive {
		return MembershipGeneration{}, ErrGenerationState
	}

	wasActive := generation.State == GenerationActive
	generation.State = GenerationArchived
	c.generations[generationID] = cloneGeneration(generation)
	if wasActive || c.active[generation.SegmentID] == generationID {
		delete(c.active, generation.SegmentID)
	}
	return cloneGeneration(generation), nil
}

// Diff compares two sealed generations of the same segment.
func (c *CrmMembershipGeneration) Diff(leftID, rightID string) (MembershipDiff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	left, leftOK := c.generations[leftID]
	right, rightOK := c.generations[rightID]
	if !leftOK || !rightOK {
		return MembershipDiff{}, ErrGenerationNotFound
	}
	if left.SegmentID != right.SegmentID {
		return MembershipDiff{}, ErrSegmentMismatch
	}
	if !isSealedContent(left.State) || !isSealedContent(right.State) {
		return MembershipDiff{}, ErrGenerationNotSealed
	}

	leftMembers := c.canonicalMembersLocked(left.Members)
	rightMembers := c.canonicalMembersLocked(right.Members)

	entered := make([]string, 0)
	for id := range rightMembers {
		if _, ok := leftMembers[id]; !ok {
			entered = append(entered, id)
		}
	}
	sort.Strings(entered)

	rightRule := c.ruleForGenerationLocked(right)
	exited := make([]MembershipExit, 0)
	for id, member := range leftMembers {
		if _, ok := rightMembers[id]; ok {
			continue
		}
		tags := member.Tags
		if snapshot, ok := c.customerAtWatermarkLocked(id, right.AttributeWatermark); ok {
			tags = snapshot.Tags
		}
		exited = append(exited, MembershipExit{
			CustomerID:  id,
			RuleVersion: right.RuleVersion,
			ExcludedBy:  firstMatchingExclude(rightRule.ExcludeTags, tags),
		})
	}
	sort.Slice(exited, func(i, j int) bool {
		if exited[i].CustomerID == exited[j].CustomerID {
			return exited[i].ExcludedBy < exited[j].ExcludedBy
		}
		return exited[i].CustomerID < exited[j].CustomerID
	})

	changed := make([]MembershipChange, 0)
	for id, leftMember := range leftMembers {
		rightMember, ok := rightMembers[id]
		if !ok {
			continue
		}
		for _, field := range changedValueFields(leftMember.Values, rightMember.Values) {
			changed = append(changed, MembershipChange{
				CustomerID: id,
				Field:      field,
				From:       leftMember.Values[field],
				To:         rightMember.Values[field],
			})
		}
		if !sameTags(leftMember.Tags, rightMember.Tags) {
			changed = append(changed, MembershipChange{
				CustomerID: id,
				Field:      "tags",
				From:       strings.Join(sortedUniqueTags(leftMember.Tags), ","),
				To:         strings.Join(sortedUniqueTags(rightMember.Tags), ","),
			})
		}
	}
	sort.Slice(changed, func(i, j int) bool {
		if changed[i].CustomerID == changed[j].CustomerID {
			return changed[i].Field < changed[j].Field
		}
		return changed[i].CustomerID < changed[j].CustomerID
	})

	return MembershipDiff{Entered: entered, Exited: exited, Changed: changed}, nil
}

// Members returns a copy of the members captured by one generation.
func (c *CrmMembershipGeneration) Members(generationID string) ([]Membership, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	generation, ok := c.generations[generationID]
	if !ok {
		return nil, ErrGenerationNotFound
	}
	return cloneMembers(generation.Members), nil
}

// Generation returns one generation record.
func (c *CrmMembershipGeneration) Generation(generationID string) (MembershipGeneration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	generation, ok := c.generations[generationID]
	if !ok {
		return MembershipGeneration{}, false
	}
	return cloneGeneration(generation), true
}

// ActiveGeneration returns the active generation of one segment.
func (c *CrmMembershipGeneration) ActiveGeneration(segmentID string) (MembershipGeneration, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	generationID, ok := c.active[strings.TrimSpace(segmentID)]
	if !ok {
		return MembershipGeneration{}, false
	}
	generation, ok := c.generations[generationID]
	if !ok || generation.State != GenerationActive {
		return MembershipGeneration{}, false
	}
	return cloneGeneration(generation), true
}

// Snapshot serialises rule versions, generations and the attribute ledger.
func (c *CrmMembershipGeneration) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	snapshot := membershipSnapshot{
		Format:            membershipSnapshotFormat,
		FormatVersion:     membershipSnapshotVersion,
		Now:               c.now,
		NextWatermark:     c.nextWatermark,
		NextGenerationSeq: c.nextGenerationSeq,
		NextRuleVersions:  cloneIntMap(c.nextRuleVersions),
		Active:            cloneStringMap(c.active),
		MergedInto:        cloneStringMap(c.mergedInto),
	}

	customerIDs := make([]string, 0, len(c.customers))
	for id := range c.customers {
		customerIDs = append(customerIDs, id)
	}
	sort.Strings(customerIDs)
	for _, id := range customerIDs {
		snapshot.Customers = append(snapshot.Customers, cloneCustomerRecord(c.customers[id]))
	}
	for _, change := range c.history {
		snapshot.History = append(snapshot.History, cloneCustomerChange(change))
	}

	segmentIDs := make([]string, 0, len(c.rules))
	for id := range c.rules {
		segmentIDs = append(segmentIDs, id)
	}
	sort.Strings(segmentIDs)
	for _, segmentID := range segmentIDs {
		versions := make([]int, 0, len(c.rules[segmentID]))
		for version := range c.rules[segmentID] {
			versions = append(versions, version)
		}
		sort.Ints(versions)
		for _, version := range versions {
			snapshot.Rules = append(snapshot.Rules, cloneRuleVersion(c.rules[segmentID][version]))
		}
	}

	generationIDs := make([]string, 0, len(c.generations))
	for id := range c.generations {
		generationIDs = append(generationIDs, id)
	}
	sort.Strings(generationIDs)
	for _, id := range generationIDs {
		snapshot.Generations = append(snapshot.Generations, cloneGeneration(c.generations[id]))
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the store content with a snapshot payload.
func (c *CrmMembershipGeneration) Restore(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	var snapshot membershipSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != membershipSnapshotFormat || snapshot.FormatVersion != membershipSnapshotVersion {
		return ErrBadSnapshot
	}
	state, err := c.snapshotStateLocked(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	c.now = state.now
	c.customers = state.customers
	c.history = state.history
	c.rules = state.rules
	c.nextRuleVersions = state.nextRuleVersions
	c.generations = state.generations
	c.nextGenerationSeq = state.nextGenerationSeq
	c.active = state.active
	c.mergedInto = state.mergedInto
	c.nextWatermark = state.nextWatermark
	return nil
}

const (
	membershipSnapshotFormat  = "crm-membership-generation"
	membershipSnapshotVersion = 1
)

type membershipSnapshot struct {
	Format            string                 `json:"format"`
	FormatVersion     int                    `json:"format_version"`
	Now               time.Time              `json:"now"`
	NextWatermark     int64                  `json:"next_watermark"`
	NextGenerationSeq int64                  `json:"next_generation_seq"`
	NextRuleVersions  map[string]int         `json:"next_rule_versions"`
	Active            map[string]string      `json:"active"`
	MergedInto        map[string]string      `json:"merged_into"`
	Customers         []customerRecord       `json:"customers"`
	History           []customerChange       `json:"history"`
	Rules             []SegmentRuleVersion   `json:"rules"`
	Generations       []MembershipGeneration `json:"generations"`
}

type restoredState struct {
	now               time.Time
	nextWatermark     int64
	nextGenerationSeq int64
	nextRuleVersions  map[string]int
	active            map[string]string
	mergedInto        map[string]string
	customers         map[string]customerRecord
	history           []customerChange
	rules             map[string]map[int]SegmentRuleVersion
	generations       map[string]MembershipGeneration
}

func (c *CrmMembershipGeneration) snapshotStateLocked(snapshot membershipSnapshot) (restoredState, error) {
	state := restoredState{
		now:               snapshot.Now,
		nextWatermark:     snapshot.NextWatermark,
		nextGenerationSeq: snapshot.NextGenerationSeq,
		nextRuleVersions:  cloneIntMap(snapshot.NextRuleVersions),
		active:            cloneStringMap(snapshot.Active),
		mergedInto:        cloneStringMap(snapshot.MergedInto),
		customers:         make(map[string]customerRecord),
		history:           make([]customerChange, 0, len(snapshot.History)),
		rules:             make(map[string]map[int]SegmentRuleVersion),
		generations:       make(map[string]MembershipGeneration),
	}
	if state.nextRuleVersions == nil {
		state.nextRuleVersions = make(map[string]int)
	}
	if state.active == nil {
		state.active = make(map[string]string)
	}
	if state.mergedInto == nil {
		state.mergedInto = make(map[string]string)
	}
	if state.nextWatermark < 0 || state.nextGenerationSeq < 0 {
		return restoredState{}, ErrBadSnapshot
	}

	for _, customer := range snapshot.Customers {
		customer.CustomerID = strings.TrimSpace(customer.CustomerID)
		if customer.CustomerID == "" || customer.Watermark <= 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if _, exists := state.customers[customer.CustomerID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		if customer.Watermark > state.nextWatermark {
			return restoredState{}, ErrBadSnapshot
		}
		customer.Tags = cloneStrings(customer.Tags)
		customer.Values = cloneMap(customer.Values)
		state.customers[customer.CustomerID] = customer
	}
	for _, change := range snapshot.History {
		change.CustomerID = strings.TrimSpace(change.CustomerID)
		if change.CustomerID == "" || change.Watermark <= 0 || change.Watermark > state.nextWatermark {
			return restoredState{}, ErrBadSnapshot
		}
		change.Tags = cloneStrings(change.Tags)
		change.Values = cloneMap(change.Values)
		state.history = append(state.history, change)
	}

	for _, rule := range snapshot.Rules {
		rule.SegmentID = strings.TrimSpace(rule.SegmentID)
		rule.Rule.RuleID = strings.TrimSpace(rule.Rule.RuleID)
		if rule.SegmentID == "" || rule.Rule.RuleID == "" || rule.Version <= 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if rule.State != RuleStateDraft && rule.State != RuleStatePublished {
			return restoredState{}, ErrBadSnapshot
		}
		if state.rules[rule.SegmentID] == nil {
			state.rules[rule.SegmentID] = make(map[int]SegmentRuleVersion)
		}
		if _, exists := state.rules[rule.SegmentID][rule.Version]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		rule = cloneRuleVersion(rule)
		state.rules[rule.SegmentID][rule.Version] = rule
	}
	for segmentID, versions := range state.rules {
		maxVersion := 0
		for version := range versions {
			if version > maxVersion {
				maxVersion = version
			}
		}
		next, ok := state.nextRuleVersions[segmentID]
		if !ok || next <= maxVersion {
			state.nextRuleVersions[segmentID] = maxVersion + 1
		}
	}

	activeCounts := make(map[string]int)
	for _, generation := range snapshot.Generations {
		generation.GenerationID = strings.TrimSpace(generation.GenerationID)
		generation.SegmentID = strings.TrimSpace(generation.SegmentID)
		if generation.GenerationID == "" || generation.SegmentID == "" || generation.RuleVersion <= 0 {
			return restoredState{}, ErrBadSnapshot
		}
		if !validGenerationState(generation.State) {
			return restoredState{}, ErrBadSnapshot
		}
		if generation.AttributeWatermark < 0 || generation.AttributeWatermark > state.nextWatermark {
			return restoredState{}, ErrBadSnapshot
		}
		rule, ruleOK := state.rules[generation.SegmentID][generation.RuleVersion]
		if !ruleOK || rule.State != RuleStatePublished {
			return restoredState{}, ErrBadSnapshot
		}
		if generation.MemberCount != len(generation.Members) {
			return restoredState{}, ErrBadSnapshot
		}
		seenMembers := make(map[string]struct{}, len(generation.Members))
		for i := range generation.Members {
			member := &generation.Members[i]
			member.CustomerID = strings.TrimSpace(member.CustomerID)
			if member.CustomerID == "" || member.RuleVersion != generation.RuleVersion {
				return restoredState{}, ErrBadSnapshot
			}
			if _, exists := seenMembers[member.CustomerID]; exists {
				return restoredState{}, ErrBadSnapshot
			}
			seenMembers[member.CustomerID] = struct{}{}
			member.Tags = cloneStrings(member.Tags)
			member.Values = cloneMap(member.Values)
		}
		if _, exists := state.generations[generation.GenerationID]; exists {
			return restoredState{}, ErrBadSnapshot
		}
		generation = cloneGeneration(generation)
		state.generations[generation.GenerationID] = generation
		if generation.State == GenerationActive {
			activeCounts[generation.SegmentID]++
			if activeCounts[generation.SegmentID] > 1 {
				return restoredState{}, ErrBadSnapshot
			}
		}
	}

	for segmentID, generationID := range state.active {
		segmentID = strings.TrimSpace(segmentID)
		if segmentID == "" || generationID == "" {
			return restoredState{}, ErrBadSnapshot
		}
		generation, ok := state.generations[generationID]
		if !ok || generation.State != GenerationActive || generation.SegmentID != segmentID {
			return restoredState{}, ErrBadSnapshot
		}
	}
	if len(state.active) != countActiveGenerations(state.generations) {
		return restoredState{}, ErrBadSnapshot
	}

	for from, to := range state.mergedInto {
		from = strings.TrimSpace(from)
		to = strings.TrimSpace(to)
		if from == "" || to == "" || from == to {
			return restoredState{}, ErrBadSnapshot
		}
		state.mergedInto[from] = to
	}
	for from := range state.mergedInto {
		seen := make(map[string]struct{})
		current := from
		for {
			if _, exists := seen[current]; exists {
				return restoredState{}, ErrBadSnapshot
			}
			seen[current] = struct{}{}
			next, ok := state.mergedInto[current]
			if !ok {
				break
			}
			current = next
		}
	}

	maxWatermark := snapshot.NextWatermark
	for _, customer := range state.customers {
		if customer.Watermark > maxWatermark {
			maxWatermark = customer.Watermark
		}
	}
	for _, change := range state.history {
		if change.Watermark > maxWatermark {
			maxWatermark = change.Watermark
		}
	}
	state.nextWatermark = maxWatermark

	maxGenerationSeq := state.nextGenerationSeq
	for generationID := range state.generations {
		var sequence int64
		if _, err := fmt.Sscanf(generationID, "generation-%d", &sequence); err == nil && sequence > maxGenerationSeq {
			maxGenerationSeq = sequence
		}
	}
	state.nextGenerationSeq = maxGenerationSeq

	return state, nil
}

func (c *CrmMembershipGeneration) initLocked() {
	if c.customers == nil {
		c.customers = make(map[string]customerRecord)
	}
	if c.rules == nil {
		c.rules = make(map[string]map[int]SegmentRuleVersion)
	}
	if c.nextRuleVersions == nil {
		c.nextRuleVersions = make(map[string]int)
	}
	if c.generations == nil {
		c.generations = make(map[string]MembershipGeneration)
	}
	if c.active == nil {
		c.active = make(map[string]string)
	}
	if c.mergedInto == nil {
		c.mergedInto = make(map[string]string)
	}
}

func (c *CrmMembershipGeneration) nextRuleVersionLocked(segmentID string) int {
	next := c.nextRuleVersions[segmentID]
	maxVersion := 0
	for version := range c.rules[segmentID] {
		if version > maxVersion {
			maxVersion = version
		}
	}
	if next <= maxVersion {
		next = maxVersion + 1
	}
	if next < 1 {
		next = 1
	}
	return next
}

func (c *CrmMembershipGeneration) latestPublishedRuleLocked(segmentID string) (SegmentRuleVersion, bool) {
	var latest SegmentRuleVersion
	found := false
	for version, rule := range c.rules[segmentID] {
		if rule.State != RuleStatePublished {
			continue
		}
		if !found || version > latest.Version {
			latest = rule
			found = true
		}
	}
	if !found {
		return SegmentRuleVersion{}, false
	}
	return cloneRuleVersion(latest), true
}

func (c *CrmMembershipGeneration) ruleForGenerationLocked(generation MembershipGeneration) SegmentRule {
	rule, ok := c.rules[generation.SegmentID][generation.RuleVersion]
	if !ok {
		return SegmentRule{}
	}
	return cloneRule(rule.Rule)
}

func (c *CrmMembershipGeneration) buildMembersLocked(rule SegmentRule, ruleVersion int) []Membership {
	ids := make([]string, 0, len(c.customers))
	for id := range c.customers {
		if c.resolveCustomerLocked(id) != id {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)

	members := make([]Membership, 0)
	seen := make(map[string]struct{})
	for _, id := range ids {
		if _, exists := seen[id]; exists {
			continue
		}
		customer := c.customers[id]
		if !matchesRule(customer, rule) {
			continue
		}
		seen[id] = struct{}{}
		members = append(members, Membership{
			CustomerID:  id,
			Tags:        cloneStrings(customer.Tags),
			Values:      cloneMap(customer.Values),
			RuleVersion: ruleVersion,
		})
	}
	sort.Slice(members, func(i, j int) bool { return members[i].CustomerID < members[j].CustomerID })
	return members
}

func (c *CrmMembershipGeneration) canonicalMembersLocked(members []Membership) map[string]Membership {
	ordered := cloneMembers(members)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].CustomerID < ordered[j].CustomerID })
	result := make(map[string]Membership, len(ordered))
	for _, member := range ordered {
		canonical := c.resolveCustomerLocked(member.CustomerID)
		if canonical == "" {
			canonical = member.CustomerID
		}
		if existing, ok := result[canonical]; ok {
			if existing.CustomerID != canonical && member.CustomerID == canonical {
				member.CustomerID = canonical
				result[canonical] = member
			}
			continue
		}
		member.CustomerID = canonical
		result[canonical] = member
	}
	return result
}

func (c *CrmMembershipGeneration) resolveCustomerLocked(customerID string) string {
	current := strings.TrimSpace(customerID)
	if current == "" {
		return ""
	}
	seen := make(map[string]struct{})
	for {
		if _, exists := seen[current]; exists {
			return current
		}
		seen[current] = struct{}{}
		next, ok := c.mergedInto[current]
		if !ok || next == "" || next == current {
			return current
		}
		current = next
	}
}

func (c *CrmMembershipGeneration) wouldCreateMergeCycleLocked(from, to string) bool {
	if from == "" || to == "" || from == to {
		return true
	}
	current := to
	seen := make(map[string]struct{})
	for {
		if current == from {
			return true
		}
		if _, exists := seen[current]; exists {
			return true
		}
		seen[current] = struct{}{}
		next, ok := c.mergedInto[current]
		if !ok || next == "" {
			return false
		}
		current = next
	}
}

func (c *CrmMembershipGeneration) storeCustomerSnapshotLocked(customerID string, tags []string, values map[string]string, watermark int64, mergeExisting bool) {
	record := customerRecord{CustomerID: customerID, Watermark: watermark}
	existing, exists := c.customers[customerID]
	if mergeExisting && exists {
		record.Tags = unionTags(existing.Tags, tags)
		record.Values = cloneMap(existing.Values)
		if record.Values == nil {
			record.Values = make(map[string]string)
		}
		for key, value := range values {
			record.Values[key] = value
		}
	} else {
		record.Tags = uniqueTags(tags)
		record.Values = cloneMap(values)
	}
	c.customers[customerID] = record
	c.history = append(c.history, customerChange{
		CustomerID: customerID,
		Tags:       cloneStrings(record.Tags),
		Values:     cloneMap(record.Values),
		Watermark:  watermark,
	})
}

func (c *CrmMembershipGeneration) mergeCustomerRecordLocked(target, sourceID string) {
	sourceID = c.resolveCustomerLocked(sourceID)
	if sourceID == "" || sourceID == target {
		return
	}
	source, ok := c.customers[sourceID]
	if !ok {
		return
	}
	targetRecord, ok := c.customers[target]
	if !ok {
		targetRecord = customerRecord{CustomerID: target, Watermark: source.Watermark}
	}
	targetRecord.Tags = unionTags(targetRecord.Tags, source.Tags)
	targetRecord.Values = cloneMap(targetRecord.Values)
	if targetRecord.Values == nil {
		targetRecord.Values = make(map[string]string)
	}
	for key, value := range source.Values {
		if _, exists := targetRecord.Values[key]; !exists {
			targetRecord.Values[key] = value
		}
	}
	if source.Watermark > targetRecord.Watermark {
		targetRecord.Watermark = source.Watermark
	}
	c.customers[target] = targetRecord
}

func (c *CrmMembershipGeneration) customerAtWatermarkLocked(customerID string, watermark int64) (customerRecord, bool) {
	canonical := c.resolveCustomerLocked(customerID)
	if canonical == "" {
		canonical = customerID
	}
	var selected customerRecord
	found := false
	for _, change := range c.history {
		if change.Watermark > watermark {
			continue
		}
		resolved := c.resolveCustomerLocked(change.CustomerID)
		if change.CustomerID != customerID && resolved != canonical {
			continue
		}
		if !found || change.Watermark >= selected.Watermark {
			selected = customerRecord{
				CustomerID: canonical,
				Tags:       cloneStrings(change.Tags),
				Values:     cloneMap(change.Values),
				Watermark:  change.Watermark,
			}
			found = true
		}
	}
	if found {
		return selected, true
	}
	if customer, ok := c.customers[canonical]; ok && customer.Watermark <= watermark {
		return cloneCustomerRecord(customer), true
	}
	return customerRecord{}, false
}

// MergeCustomers records that all future activity of fromID belongs to toID.
func (c *CrmMembershipGeneration) MergeCustomers(fromID, toID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.initLocked()

	fromID = strings.TrimSpace(fromID)
	toID = strings.TrimSpace(toID)
	if fromID == "" || toID == "" {
		return ErrInvalidCustomer
	}
	fromID = c.resolveCustomerLocked(fromID)
	toID = c.resolveCustomerLocked(toID)
	if fromID == toID {
		return nil
	}
	if c.wouldCreateMergeCycleLocked(fromID, toID) {
		return ErrInvalidCustomer
	}

	c.mergedInto[fromID] = toID
	if _, ok := c.customers[toID]; !ok {
		if source, exists := c.customers[fromID]; exists {
			source.CustomerID = toID
			c.customers[toID] = source
		}
	}
	c.mergeCustomerRecordLocked(toID, fromID)
	return nil
}

// MergeCustomer is an alias for MergeCustomers.
func (c *CrmMembershipGeneration) MergeCustomer(fromID, toID string) error {
	return c.MergeCustomers(fromID, toID)
}

func parseMergeHints(customerID string, tags []string, values map[string]string) (from, to string, cleanTags []string, cleanValues map[string]string) {
	cleanValues = cloneMap(values)
	if cleanValues == nil {
		cleanValues = make(map[string]string)
	}
	cleanTags = make([]string, 0, len(tags))
	for _, tag := range tags {
		trimmed := strings.TrimSpace(tag)
		lower := strings.ToLower(trimmed)
		switch {
		case strings.HasPrefix(lower, "merged_into:"):
			if to == "" {
				to = strings.TrimSpace(trimmed[len("merged_into:"):])
			}
		case strings.HasPrefix(lower, "merged-into:"):
			if to == "" {
				to = strings.TrimSpace(trimmed[len("merged-into:"):])
			}
		case strings.HasPrefix(lower, "merged_from:"):
			if from == "" {
				from = strings.TrimSpace(trimmed[len("merged_from:"):])
			}
		case strings.HasPrefix(lower, "merged-from:"):
			if from == "" {
				from = strings.TrimSpace(trimmed[len("merged-from:"):])
			}
		default:
			cleanTags = append(cleanTags, tag)
		}
	}
	for key, value := range cleanValues {
		normalized := normalizeMergeKey(key)
		if isMergeTargetKey(normalized) {
			if to == "" {
				to = strings.TrimSpace(value)
			}
			delete(cleanValues, key)
			continue
		}
		if isMergeSourceKey(normalized) {
			if from == "" {
				from = strings.TrimSpace(value)
			}
			delete(cleanValues, key)
			continue
		}
	}
	if from == customerID {
		from = ""
	}
	if to == customerID {
		to = ""
	}
	return from, to, cleanTags, cleanValues
}

func normalizeMergeKey(key string) string {
	key = strings.ToLower(strings.TrimSpace(key))
	replacer := strings.NewReplacer("_", "", "-", "", " ", "")
	return replacer.Replace(key)
}

func isMergeTargetKey(key string) bool {
	switch key {
	case "mergedinto", "mergeto", "successor", "successorid", "mergedcustomer", "mergedcustomerid", "targetcustomerid", "newcustomerid":
		return true
	default:
		return false
	}
}

func isMergeSourceKey(key string) bool {
	switch key {
	case "mergedfrom", "previouscustomer", "previouscustomerid", "oldcustomerid", "sourcecustomerid":
		return true
	default:
		return false
	}
}

func matchesRule(customer customerRecord, rule SegmentRule) bool {
	tags := make(map[string]struct{}, len(customer.Tags))
	for _, tag := range customer.Tags {
		tags[tag] = struct{}{}
	}
	for _, tag := range rule.IncludeTags {
		if _, ok := tags[tag]; !ok {
			return false
		}
	}
	for _, tag := range rule.ExcludeTags {
		if _, ok := tags[tag]; ok {
			return false
		}
	}
	for key, want := range rule.RequiredAttrs {
		got, ok := customer.Values[key]
		if !ok || got != want {
			return false
		}
	}
	return true
}

func firstMatchingExclude(excludes, tags []string) string {
	if len(excludes) == 0 || len(tags) == 0 {
		return ""
	}
	present := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		present[tag] = struct{}{}
	}
	for _, exclude := range excludes {
		if _, ok := present[exclude]; ok {
			return exclude
		}
	}
	return ""
}

func changedValueFields(left, right map[string]string) []string {
	fields := make([]string, 0)
	seen := make(map[string]struct{}, len(left)+len(right))
	for field := range left {
		seen[field] = struct{}{}
	}
	for field := range right {
		seen[field] = struct{}{}
	}
	for field := range seen {
		leftValue, leftOK := left[field]
		rightValue, rightOK := right[field]
		if leftOK != rightOK || leftValue != rightValue {
			fields = append(fields, field)
		}
	}
	sort.Strings(fields)
	return fields
}

func sameTags(left, right []string) bool {
	leftTags := sortedUniqueTags(left)
	rightTags := sortedUniqueTags(right)
	if len(leftTags) != len(rightTags) {
		return false
	}
	for i := range leftTags {
		if leftTags[i] != rightTags[i] {
			return false
		}
	}
	return true
}

func unionTags(left, right []string) []string {
	combined := make([]string, 0, len(left)+len(right))
	combined = append(combined, left...)
	combined = append(combined, right...)
	return uniqueTags(combined)
}

func uniqueTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	result := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		if _, exists := seen[tag]; exists {
			continue
		}
		seen[tag] = struct{}{}
		result = append(result, tag)
	}
	return result
}

func sortedUniqueTags(tags []string) []string {
	result := uniqueTags(tags)
	sort.Strings(result)
	return result
}

func isSealedContent(state string) bool {
	return state == GenerationSealed || state == GenerationActive || state == GenerationArchived
}

func validGenerationState(state string) bool {
	return state == GenerationBuilding || isSealedContent(state)
}

func countActiveGenerations(generations map[string]MembershipGeneration) int {
	count := 0
	for _, generation := range generations {
		if generation.State == GenerationActive {
			count++
		}
	}
	return count
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneIntMap(values map[string]int) map[string]int {
	if values == nil {
		return nil
	}
	cloned := make(map[string]int, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}

func cloneStringMap(values map[string]string) map[string]string {
	return cloneMap(values)
}

func cloneRule(rule SegmentRule) SegmentRule {
	rule.IncludeTags = cloneStrings(rule.IncludeTags)
	rule.ExcludeTags = cloneStrings(rule.ExcludeTags)
	rule.RequiredAttrs = cloneMap(rule.RequiredAttrs)
	return rule
}

func cloneRuleVersion(version SegmentRuleVersion) SegmentRuleVersion {
	version.Rule = cloneRule(version.Rule)
	return version
}

func cloneMembership(member Membership) Membership {
	member.Tags = cloneStrings(member.Tags)
	member.Values = cloneMap(member.Values)
	return member
}

func cloneMembers(members []Membership) []Membership {
	if members == nil {
		return nil
	}
	cloned := make([]Membership, len(members))
	for i, member := range members {
		cloned[i] = cloneMembership(member)
	}
	return cloned
}

func cloneGeneration(generation MembershipGeneration) MembershipGeneration {
	generation.Members = cloneMembers(generation.Members)
	return generation
}

func cloneCustomerRecord(customer customerRecord) customerRecord {
	customer.Tags = cloneStrings(customer.Tags)
	customer.Values = cloneMap(customer.Values)
	return customer
}

func cloneCustomerChange(change customerChange) customerChange {
	change.Tags = cloneStrings(change.Tags)
	change.Values = cloneMap(change.Values)
	return change
}
