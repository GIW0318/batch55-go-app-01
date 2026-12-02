package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidItem       = errors.New("invalid item")
	ErrItemNotFound      = errors.New("item not found")
	ErrItemRetired       = errors.New("item already retired")
	ErrInvalidEvidence   = errors.New("invalid algorithm evidence")
	ErrEdgeNotFound      = errors.New("algorithm edge not found")
	ErrDirectionExists   = errors.New("direction evidence already present")
	ErrEdgeCapacity      = errors.New("out edge capacity reached")
	ErrEditorialExists   = errors.New("active editorial edge already exists")
	ErrEditorialCapacity = errors.New("editorial edge capacity reached")
	ErrInvalidEditorial  = errors.New("invalid editorial edge")
)

// Algorithm edge states.
const (
	EdgeCandidate     = "candidate"
	EdgePendingMutual = "pending_mutual"
	EdgeDisplayable   = "displayable"
	EdgeExpired       = "expired"
	EdgeWithdrawn     = "withdrawn"
)

// Item states.
const (
	ItemOnSale    = "on_sale"
	ItemTombstone = "tombstone"
)

// Editorial edge states.
const (
	EditorialActive  = "active"
	EditorialExpired = "expired"
)

// Display kinds.
const (
	DisplayEditorial = "editorial"
	DisplayAlgorithm = "algorithm"
)

// Explanation reasons.
const (
	ReasonEditorialOverride = "editorial_override"
	ReasonAlgorithmMutual   = "algorithm_mutual"
	ReasonReverseMissing    = "reverse_evidence_missing"
	ReasonEvidenceExpired   = "evidence_expired"
	ReasonNoRelation        = "no_relation"
	ReasonItemTombstoned    = "item_tombstoned"
	ReasonEditorialFallback = "editorial_expired_fallback"
)

// RelatedEdgeConfig carries the hard limits of the relation set.
type RelatedEdgeConfig struct {
	MaxOutEdges       int
	MaxEditorialEdges int
	MinCoVisits       int
	EvidenceWindow    time.Duration
}

// AlgorithmEdge is one canonical unordered pair with two-direction evidence.
type AlgorithmEdge struct {
	PairKey           string
	LowItem           string
	HighItem          string
	ForwardVisits     int
	ReverseVisits     int
	ForwardObservedAt time.Time
	ReverseObservedAt time.Time
	State             string
	Version           int
}

// EditorialEdge is one manual relation with an absolute expiry.
type EditorialEdge struct {
	ID         string
	SourceItem string
	TargetItem string
	Editor     string
	ExpiresAt  time.Time
	State      string
	Version    int
}

// ItemState is one item's sale or tombstone state.
type ItemState struct {
	ItemID    string
	State     string
	RetiredAt time.Time
	Version   int
}

// DisplayTarget is one related item in a resolved display set.
type DisplayTarget struct {
	ItemID             string
	Kind               string
	Reason             string
	EditorialExpiresAt time.Time
	AlgorithmPairKey   string
}

// DisplayResult is one fixed relation set snapshot for an item.
type DisplayResult struct {
	ItemID          string
	RelationVersion int
	GeneratedAt     time.Time
	Targets         []DisplayTarget
	Tombstoned      bool
}

// EdgeExplanation describes why one relation is visible or hidden.
type EdgeExplanation struct {
	SourceItem         string
	TargetItem         string
	State              string
	ForwardVisits      int
	ReverseVisits      int
	ForwardInWindow    bool
	ReverseInWindow    bool
	EditorialActive    bool
	EditorialExpiresAt time.Time
	Displayable        bool
	Reason             string
	RelationVersion    int
}

// RecommendRelatedEdgeComposer owns algorithm pairs, editorial edges,
// tombstones and resolved display sets.
type RecommendRelatedEdgeComposer struct {
	cfg RelatedEdgeConfig
	now time.Time
	mu  sync.Mutex

	relationVersion  int
	editorialSeq     int
	items            map[string]*ItemState
	algorithmPairs   map[string]*algorithmPairRecord
	editorialRecords map[string][]*EditorialEdge
}

// NewRecommendRelatedEdgeComposer builds an empty module with the given limits.
func NewRecommendRelatedEdgeComposer(cfg RelatedEdgeConfig) *RecommendRelatedEdgeComposer {
	return &RecommendRelatedEdgeComposer{
		cfg:              normalizeRelatedEdgeConfig(cfg),
		now:              time.Now(),
		items:            make(map[string]*ItemState),
		algorithmPairs:   make(map[string]*algorithmPairRecord),
		editorialRecords: make(map[string][]*EditorialEdge),
	}
}

// Config returns the limits the module was built with.
func (r *RecommendRelatedEdgeComposer) Config() RelatedEdgeConfig {
	return r.cfg
}

// SetNow moves the module clock used for evidence and editorial expiry.
func (r *RecommendRelatedEdgeComposer) SetNow(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

const (
	defaultMaxOutEdges       = 50
	defaultMaxEditorialEdges = 10
	defaultMinCoVisits       = 1
	defaultEvidenceWindow    = 14 * 24 * time.Hour
)

func normalizeRelatedEdgeConfig(cfg RelatedEdgeConfig) RelatedEdgeConfig {
	if cfg.MaxOutEdges <= 0 {
		cfg.MaxOutEdges = defaultMaxOutEdges
	}
	if cfg.MaxEditorialEdges <= 0 {
		cfg.MaxEditorialEdges = defaultMaxEditorialEdges
	}
	if cfg.MinCoVisits <= 0 {
		cfg.MinCoVisits = defaultMinCoVisits
	}
	if cfg.EvidenceWindow <= 0 {
		cfg.EvidenceWindow = defaultEvidenceWindow
	}
	return cfg
}

type algorithmEvidenceRecord struct {
	visits     int
	observedAt time.Time
	present    bool
}

type algorithmPairRecord struct {
	pairKey   string
	lowItem   string
	highItem  string
	forward   algorithmEvidenceRecord
	reverse   algorithmEvidenceRecord
	withdrawn bool
	version   int
}

type pairEvaluation struct {
	state           string
	forwardInWindow bool
	reverseInWindow bool
	forwardValid    bool
	reverseValid    bool
	tombstoned      bool
}

func canonicalPair(sourceItem, targetItem string) (string, string, string) {
	lowItem, highItem := sourceItem, targetItem
	if sourceItem > targetItem {
		lowItem, highItem = targetItem, sourceItem
	}
	return lowItem, highItem, lowItem + "|" + highItem
}

func validateItemPair(sourceItem, targetItem string) error {
	if sourceItem == "" || targetItem == "" || sourceItem == targetItem {
		return fmt.Errorf("%w: source and target must be distinct non-empty item IDs", ErrInvalidItem)
	}
	return nil
}

func validateAlgorithmEvidence(sourceItem, targetItem string, visits int, observedAt time.Time) error {
	if err := validateItemPair(sourceItem, targetItem); err != nil {
		return err
	}
	if visits <= 0 {
		return fmt.Errorf("%w: co-visit count must be positive", ErrInvalidEvidence)
	}
	if observedAt.IsZero() {
		return fmt.Errorf("%w: observedAt is required", ErrInvalidEvidence)
	}
	return nil
}

func (r *RecommendRelatedEdgeComposer) currentTimeLocked() time.Time {
	if r.now.IsZero() {
		return time.Now()
	}
	return r.now
}

func (r *RecommendRelatedEdgeComposer) isTombstonedLocked(itemID string) bool {
	item, ok := r.items[itemID]
	return ok && item.State == ItemTombstone
}

func (r *RecommendRelatedEdgeComposer) ensureItemLocked(itemID string) *ItemState {
	item, ok := r.items[itemID]
	if !ok {
		item = &ItemState{ItemID: itemID, State: ItemOnSale, Version: 1}
		r.items[itemID] = item
	}
	return item
}

func evidenceInWindow(observedAt, now time.Time, window time.Duration) bool {
	if observedAt.IsZero() || window <= 0 {
		return false
	}
	elapsed := now.Sub(observedAt)
	return elapsed >= 0 && elapsed <= window
}

func editorialIsActive(edge *EditorialEdge, now time.Time) bool {
	return edge != nil && !now.After(edge.ExpiresAt)
}

func (r *RecommendRelatedEdgeComposer) evaluatePairLocked(pair *algorithmPairRecord, now time.Time) pairEvaluation {
	forwardInWindow := evidenceInWindow(pair.forward.observedAt, now, r.cfg.EvidenceWindow)
	reverseInWindow := evidenceInWindow(pair.reverse.observedAt, now, r.cfg.EvidenceWindow)
	forwardValid := pair.forward.present && forwardInWindow && pair.forward.visits >= r.cfg.MinCoVisits
	reverseValid := pair.reverse.present && reverseInWindow && pair.reverse.visits >= r.cfg.MinCoVisits
	tombstoned := pair.withdrawn || r.isTombstonedLocked(pair.lowItem) || r.isTombstonedLocked(pair.highItem)

	evaluation := pairEvaluation{
		forwardInWindow: forwardInWindow,
		reverseInWindow: reverseInWindow,
		forwardValid:    forwardValid,
		reverseValid:    reverseValid,
		tombstoned:      tombstoned,
	}
	switch {
	case tombstoned:
		evaluation.state = EdgeWithdrawn
	case forwardValid && reverseValid:
		evaluation.state = EdgeDisplayable
	case pair.forward.present && pair.reverse.present && !forwardInWindow && !reverseInWindow:
		evaluation.state = EdgeExpired
	default:
		evaluation.state = EdgePendingMutual
	}
	return evaluation
}

func (r *RecommendRelatedEdgeComposer) algorithmEdgeSnapshotLocked(pair *algorithmPairRecord, now time.Time) AlgorithmEdge {
	evaluation := r.evaluatePairLocked(pair, now)
	return AlgorithmEdge{
		PairKey:           pair.pairKey,
		LowItem:           pair.lowItem,
		HighItem:          pair.highItem,
		ForwardVisits:     pair.forward.visits,
		ReverseVisits:     pair.reverse.visits,
		ForwardObservedAt: pair.forward.observedAt,
		ReverseObservedAt: pair.reverse.observedAt,
		State:             evaluation.state,
		Version:           pair.version,
	}
}

func (r *RecommendRelatedEdgeComposer) algorithmPairCountLocked(itemID string) int {
	count := 0
	for _, pair := range r.algorithmPairs {
		if pair.lowItem == itemID || pair.highItem == itemID {
			count++
		}
	}
	return count
}

func (r *RecommendRelatedEdgeComposer) activeEditorialCountLocked(sourceItem string, now time.Time) int {
	count := 0
	for _, edge := range r.editorialRecords[sourceItem] {
		if editorialIsActive(edge, now) {
			count++
		}
	}
	return count
}

func editorialSnapshot(edge *EditorialEdge, now time.Time) EditorialEdge {
	snapshot := *edge
	if editorialIsActive(edge, now) {
		snapshot.State = EditorialActive
	} else {
		snapshot.State = EditorialExpired
	}
	return snapshot
}

func (r *RecommendRelatedEdgeComposer) latestEditorialLocked(sourceItem, targetItem string, now time.Time) (EditorialEdge, bool) {
	records := r.editorialRecords[sourceItem]
	var latest *EditorialEdge
	for _, edge := range records {
		if edge.TargetItem == targetItem {
			latest = edge
		}
	}
	if latest == nil {
		return EditorialEdge{}, false
	}
	return editorialSnapshot(latest, now), true
}

// SubmitAlgorithmEdge records one direction of co-visit evidence.
func (r *RecommendRelatedEdgeComposer) SubmitAlgorithmEdge(sourceItem, targetItem string, visits int, observedAt time.Time) (AlgorithmEdge, error) {
	if err := validateAlgorithmEvidence(sourceItem, targetItem, visits, observedAt); err != nil {
		return AlgorithmEdge{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.currentTimeLocked()
	if r.isTombstonedLocked(sourceItem) || r.isTombstonedLocked(targetItem) {
		return AlgorithmEdge{}, fmt.Errorf("%w: cannot write relations involving a tombstoned item", ErrItemRetired)
	}

	lowItem, highItem, pairKey := canonicalPair(sourceItem, targetItem)
	pair, exists := r.algorithmPairs[pairKey]
	if !exists {
		if r.algorithmPairCountLocked(sourceItem) >= r.cfg.MaxOutEdges ||
			r.algorithmPairCountLocked(targetItem) >= r.cfg.MaxOutEdges {
			return AlgorithmEdge{}, fmt.Errorf("%w: item %q has reached its out-edge limit", ErrEdgeCapacity, sourceItem)
		}
		pair = &algorithmPairRecord{
			pairKey:  pairKey,
			lowItem:  lowItem,
			highItem: highItem,
		}
		r.algorithmPairs[pairKey] = pair
	}

	evidence := algorithmEvidenceRecord{visits: visits, observedAt: observedAt, present: true}
	if sourceItem == lowItem && targetItem == highItem {
		pair.forward = evidence
	} else {
		pair.reverse = evidence
	}

	r.relationVersion++
	pair.version = r.relationVersion
	r.ensureItemLocked(sourceItem)
	r.ensureItemLocked(targetItem)
	return r.algorithmEdgeSnapshotLocked(pair, now), nil
}

// ConfirmDirection fills the missing opposite evidence of an existing pair.
func (r *RecommendRelatedEdgeComposer) ConfirmDirection(sourceItem, targetItem string, visits int, observedAt time.Time) (AlgorithmEdge, error) {
	if err := validateAlgorithmEvidence(sourceItem, targetItem, visits, observedAt); err != nil {
		return AlgorithmEdge{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.currentTimeLocked()
	if r.isTombstonedLocked(sourceItem) || r.isTombstonedLocked(targetItem) {
		return AlgorithmEdge{}, fmt.Errorf("%w: cannot confirm a relation involving a tombstoned item", ErrItemRetired)
	}

	lowItem, highItem, pairKey := canonicalPair(sourceItem, targetItem)
	pair, exists := r.algorithmPairs[pairKey]
	if !exists {
		return AlgorithmEdge{}, fmt.Errorf("%w: %s", ErrEdgeNotFound, pairKey)
	}

	evidence := algorithmEvidenceRecord{visits: visits, observedAt: observedAt, present: true}
	if sourceItem == lowItem && targetItem == highItem {
		if pair.forward.present {
			return AlgorithmEdge{}, fmt.Errorf("%w: forward direction for %s already exists", ErrDirectionExists, pairKey)
		}
		pair.forward = evidence
	} else {
		if pair.reverse.present {
			return AlgorithmEdge{}, fmt.Errorf("%w: reverse direction for %s already exists", ErrDirectionExists, pairKey)
		}
		pair.reverse = evidence
	}

	r.relationVersion++
	pair.version = r.relationVersion
	r.ensureItemLocked(sourceItem)
	r.ensureItemLocked(targetItem)
	return r.algorithmEdgeSnapshotLocked(pair, now), nil
}

// UpsertEditorialEdge creates one manual relation with an absolute expiry.
func (r *RecommendRelatedEdgeComposer) UpsertEditorialEdge(sourceItem, targetItem string, expiresAt time.Time, editor string) (EditorialEdge, error) {
	if err := validateItemPair(sourceItem, targetItem); err != nil {
		return EditorialEdge{}, err
	}
	if expiresAt.IsZero() {
		return EditorialEdge{}, fmt.Errorf("%w: expiresAt is required", ErrInvalidEditorial)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.currentTimeLocked()
	if r.isTombstonedLocked(sourceItem) || r.isTombstonedLocked(targetItem) {
		return EditorialEdge{}, fmt.Errorf("%w: cannot create an editorial relation involving a tombstoned item", ErrItemRetired)
	}
	if expiresAt.Before(now) {
		return EditorialEdge{}, fmt.Errorf("%w: expiresAt must not be before the current clock", ErrInvalidEditorial)
	}

	for _, edge := range r.editorialRecords[sourceItem] {
		if edge.TargetItem == targetItem && editorialIsActive(edge, now) {
			return EditorialEdge{}, fmt.Errorf("%w: %s -> %s", ErrEditorialExists, sourceItem, targetItem)
		}
	}
	if r.activeEditorialCountLocked(sourceItem, now) >= r.cfg.MaxEditorialEdges {
		return EditorialEdge{}, fmt.Errorf("%w: item %q has reached its active editorial limit", ErrEditorialCapacity, sourceItem)
	}

	r.editorialSeq++
	r.relationVersion++
	edge := &EditorialEdge{
		ID:         fmt.Sprintf("editorial-%d", r.editorialSeq),
		SourceItem: sourceItem,
		TargetItem: targetItem,
		Editor:     editor,
		ExpiresAt:  expiresAt,
		State:      EditorialActive,
		Version:    r.relationVersion,
	}
	r.editorialRecords[sourceItem] = append(r.editorialRecords[sourceItem], edge)
	r.ensureItemLocked(sourceItem)
	r.ensureItemLocked(targetItem)
	return editorialSnapshot(edge, now), nil
}

// RetireItem puts one item into the tombstone state.
func (r *RecommendRelatedEdgeComposer) RetireItem(itemID string) (ItemState, error) {
	if itemID == "" {
		return ItemState{}, fmt.Errorf("%w: item ID is required", ErrInvalidItem)
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	item, exists := r.items[itemID]
	if !exists {
		return ItemState{}, fmt.Errorf("%w: %s", ErrItemNotFound, itemID)
	}
	if item.State == ItemTombstone {
		return *item, nil
	}

	now := r.currentTimeLocked()
	item.State = ItemTombstone
	item.RetiredAt = now
	item.Version++
	r.relationVersion++
	for _, pair := range r.algorithmPairs {
		if pair.lowItem == itemID || pair.highItem == itemID {
			pair.withdrawn = true
			pair.version = r.relationVersion
		}
	}
	return *item, nil
}

// ResolveDisplay returns one fixed relation set for an item.
func (r *RecommendRelatedEdgeComposer) ResolveDisplay(itemID string) DisplayResult {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.currentTimeLocked()
	result := DisplayResult{
		ItemID:          itemID,
		RelationVersion: r.relationVersion,
		GeneratedAt:     now,
		Targets:         make([]DisplayTarget, 0),
	}
	if r.isTombstonedLocked(itemID) {
		result.Tombstoned = true
		return result
	}

	seenTargets := make(map[string]struct{})
	addTarget := func(target DisplayTarget) {
		if _, exists := seenTargets[target.ItemID]; exists {
			return
		}
		seenTargets[target.ItemID] = struct{}{}
		result.Targets = append(result.Targets, target)
	}

	for _, edge := range r.editorialRecords[itemID] {
		editorial := editorialSnapshot(edge, now)
		if editorial.State != EditorialActive || r.isTombstonedLocked(editorial.TargetItem) {
			continue
		}
		target := DisplayTarget{
			ItemID:             editorial.TargetItem,
			Kind:               DisplayEditorial,
			Reason:             ReasonEditorialOverride,
			EditorialExpiresAt: editorial.ExpiresAt,
		}
		_, _, pairKey := canonicalPair(itemID, editorial.TargetItem)
		if pair, ok := r.algorithmPairs[pairKey]; ok {
			target.AlgorithmPairKey = pair.pairKey
		}
		addTarget(target)
	}

	for _, pair := range r.algorithmPairs {
		if pair.lowItem != itemID && pair.highItem != itemID {
			continue
		}
		evaluation := r.evaluatePairLocked(pair, now)
		if evaluation.state != EdgeDisplayable {
			continue
		}
		targetItem := pair.highItem
		if pair.highItem == itemID {
			targetItem = pair.lowItem
		}
		if evaluation.tombstoned || r.isTombstonedLocked(targetItem) {
			continue
		}
		if r.activeEditorialForPairLocked(itemID, targetItem, now) != nil {
			continue
		}

		reason := ReasonAlgorithmMutual
		if r.hasExpiredEditorialForPairLocked(itemID, targetItem, now) {
			reason = ReasonEditorialFallback
		}
		addTarget(DisplayTarget{
			ItemID:           targetItem,
			Kind:             DisplayAlgorithm,
			Reason:           reason,
			AlgorithmPairKey: pair.pairKey,
		})
	}

	sort.SliceStable(result.Targets, func(i, j int) bool {
		return result.Targets[i].ItemID < result.Targets[j].ItemID
	})
	return result
}

// ExplainEdge explains one oriented relation query.
func (r *RecommendRelatedEdgeComposer) ExplainEdge(sourceItem, targetItem string) (EdgeExplanation, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.currentTimeLocked()
	_, _, pairKey := canonicalPair(sourceItem, targetItem)
	pair, pairExists := r.algorithmPairs[pairKey]
	editorial, editorialExists := r.latestEditorialLocked(sourceItem, targetItem, now)
	if !pairExists && !editorialExists {
		return EdgeExplanation{}, false
	}

	explanation := EdgeExplanation{
		SourceItem:      sourceItem,
		TargetItem:      targetItem,
		RelationVersion: r.relationVersion,
	}
	var evaluation pairEvaluation
	if pairExists {
		evaluation = r.evaluatePairLocked(pair, now)
		explanation.State = evaluation.state
		explanation.ForwardVisits = pair.forward.visits
		explanation.ReverseVisits = pair.reverse.visits
		explanation.ForwardInWindow = evaluation.forwardInWindow
		explanation.ReverseInWindow = evaluation.reverseInWindow
	}
	if editorialExists {
		explanation.EditorialActive = editorial.State == EditorialActive
		explanation.EditorialExpiresAt = editorial.ExpiresAt
		if !pairExists {
			explanation.State = editorial.State
		}
	}

	sourceTombstoned := r.isTombstonedLocked(sourceItem)
	targetTombstoned := r.isTombstonedLocked(targetItem)
	if sourceTombstoned || targetTombstoned || (pairExists && evaluation.tombstoned) {
		explanation.Displayable = false
		explanation.Reason = ReasonItemTombstoned
		if pairExists {
			explanation.State = EdgeWithdrawn
		}
		return explanation, true
	}

	if editorialExists && explanation.EditorialActive {
		explanation.Displayable = true
		explanation.Reason = ReasonEditorialOverride
		return explanation, true
	}

	if !pairExists {
		explanation.Displayable = false
		explanation.Reason = ReasonNoRelation
		return explanation, true
	}

	if evaluation.state == EdgeDisplayable {
		explanation.Displayable = true
		explanation.Reason = ReasonAlgorithmMutual
		return explanation, true
	}
	if evaluation.state == EdgeExpired {
		explanation.Reason = ReasonEvidenceExpired
	} else {
		explanation.Reason = ReasonReverseMissing
	}
	explanation.Displayable = false
	return explanation, true
}

// ListEdges returns the canonical algorithm pairs involving one item.
func (r *RecommendRelatedEdgeComposer) ListEdges(itemID string) []AlgorithmEdge {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.currentTimeLocked()
	edges := make([]AlgorithmEdge, 0)
	for _, pair := range r.algorithmPairs {
		if pair.lowItem == itemID || pair.highItem == itemID {
			edges = append(edges, r.algorithmEdgeSnapshotLocked(pair, now))
		}
	}
	sort.SliceStable(edges, func(i, j int) bool {
		return edges[i].PairKey < edges[j].PairKey
	})
	return edges
}

// ItemStateOf returns one item state.
func (r *RecommendRelatedEdgeComposer) ItemStateOf(itemID string) (ItemState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	item, exists := r.items[itemID]
	if !exists {
		return ItemState{}, false
	}
	return *item, true
}

// EditorialEdges returns the editorial records of one source item.
func (r *RecommendRelatedEdgeComposer) EditorialEdges(sourceItem string) []EditorialEdge {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := r.currentTimeLocked()
	records := r.editorialRecords[sourceItem]
	edges := make([]EditorialEdge, 0, len(records))
	for _, edge := range records {
		edges = append(edges, editorialSnapshot(edge, now))
	}
	return edges
}

func (r *RecommendRelatedEdgeComposer) activeEditorialForPairLocked(sourceItem, targetItem string, now time.Time) *EditorialEdge {
	records := r.editorialRecords[sourceItem]
	for index := len(records) - 1; index >= 0; index-- {
		edge := records[index]
		if edge.TargetItem == targetItem && editorialIsActive(edge, now) {
			return edge
		}
	}
	return nil
}

func (r *RecommendRelatedEdgeComposer) hasExpiredEditorialForPairLocked(sourceItem, targetItem string, now time.Time) bool {
	for _, edge := range r.editorialRecords[sourceItem] {
		if edge.TargetItem == targetItem && !editorialIsActive(edge, now) {
			return true
		}
	}
	return false
}
