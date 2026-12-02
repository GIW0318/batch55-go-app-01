package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
}

// NewRecommendRelatedEdgeComposer builds an empty module with the given limits.
func NewRecommendRelatedEdgeComposer(cfg RelatedEdgeConfig) *RecommendRelatedEdgeComposer {
	return &RecommendRelatedEdgeComposer{cfg: cfg}
}

// Config returns the limits the module was built with.
func (r *RecommendRelatedEdgeComposer) Config() RelatedEdgeConfig {
	return r.cfg
}

// SetNow moves the module clock used for evidence and editorial expiry.
func (r *RecommendRelatedEdgeComposer) SetNow(now time.Time) {
	r.now = now
}

// SubmitAlgorithmEdge records one direction of co-visit evidence.
func (r *RecommendRelatedEdgeComposer) SubmitAlgorithmEdge(sourceItem, targetItem string, visits int, observedAt time.Time) (AlgorithmEdge, error) {
	return AlgorithmEdge{}, errNotImplemented
}

// ConfirmDirection fills the missing opposite evidence of an existing pair.
func (r *RecommendRelatedEdgeComposer) ConfirmDirection(sourceItem, targetItem string, visits int, observedAt time.Time) (AlgorithmEdge, error) {
	return AlgorithmEdge{}, errNotImplemented
}

// UpsertEditorialEdge creates one manual relation with an absolute expiry.
func (r *RecommendRelatedEdgeComposer) UpsertEditorialEdge(sourceItem, targetItem string, expiresAt time.Time, editor string) (EditorialEdge, error) {
	return EditorialEdge{}, errNotImplemented
}

// RetireItem puts one item into the tombstone state.
func (r *RecommendRelatedEdgeComposer) RetireItem(itemID string) (ItemState, error) {
	return ItemState{}, errNotImplemented
}

// ResolveDisplay returns one fixed relation set for an item.
func (r *RecommendRelatedEdgeComposer) ResolveDisplay(itemID string) DisplayResult {
	return DisplayResult{}
}

// ExplainEdge explains one oriented relation query.
func (r *RecommendRelatedEdgeComposer) ExplainEdge(sourceItem, targetItem string) (EdgeExplanation, bool) {
	return EdgeExplanation{}, false
}

// ListEdges returns the canonical algorithm pairs involving one item.
func (r *RecommendRelatedEdgeComposer) ListEdges(itemID string) []AlgorithmEdge {
	return nil
}

// ItemStateOf returns one item state.
func (r *RecommendRelatedEdgeComposer) ItemStateOf(itemID string) (ItemState, bool) {
	return ItemState{}, false
}

// EditorialEdges returns the editorial records of one source item.
func (r *RecommendRelatedEdgeComposer) EditorialEdges(sourceItem string) []EditorialEdge {
	return nil
}
