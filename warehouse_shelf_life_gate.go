package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	TierFresh      = "fresh"
	TierNearExpiry = "near_expiry"
	TierExpired    = "expired"

	BatchStatusAvailable       = "available"
	BatchStatusNearExpiry      = "near_expiry"
	BatchStatusFrozen          = "frozen"
	BatchStatusReleasedLimited = "released_limited"
	BatchStatusIsolated        = "isolated"

	EventStatusPending  = "pending"
	EventStatusConsumed = "consumed"
	EventStatusRevoked  = "revoked"

	CredentialStatusIssued = "issued"
	CredentialStatusUsed   = "used"

	GradePass   = "pass"
	GradeReject = "reject"
)

var (
	ErrBatchNotFound      = errors.New("shelf life batch not found")
	ErrDuplicateBatch     = errors.New("shelf life batch already exists")
	ErrInvalidQuantity    = errors.New("invalid batch quantity")
	ErrInvalidShelfLife   = errors.New("invalid shelf life window")
	ErrInvalidZone        = errors.New("shelf life zone must not be empty")
	ErrInvalidBatchID     = errors.New("shelf life batch id must not be empty")
	ErrInvalidSplit       = errors.New("invalid batch split")
	ErrEventNotFound      = errors.New("shelf life tier event not found")
	ErrEventNotPending    = errors.New("shelf life tier event is not pending")
	ErrEventExpired       = errors.New("shelf life tier event expired")
	ErrEventConsumed      = errors.New("shelf life tier event already consumed")
	ErrBatchAlreadyFrozen = errors.New("shelf life batch already frozen")
	ErrBatchNotFrozen     = errors.New("shelf life batch is not frozen")
	ErrConclusionNotFound = errors.New("quality conclusion not found")
	ErrInvalidGrade       = errors.New("invalid quality grade")
	ErrCredentialNotFound = errors.New("unfreeze credential not found")
	ErrCredentialExpired  = errors.New("unfreeze credential expired")
	ErrCredentialUsed     = errors.New("unfreeze credential already used")
	ErrGenerationMismatch = errors.New("unfreeze credential generation mismatch")
)

// ShelfLifeConfig carries the tier window, event lifetime and credential
// lifetime.
type ShelfLifeConfig struct {
	NearExpiryWindow time.Duration
	EventTTL         time.Duration
	CredentialTTL    time.Duration
}

// ShelfLifeBatch is one received batch under shelf-life control.
type ShelfLifeBatch struct {
	ID              string
	Zone            string
	Quantity        int
	ProductionAt    time.Time
	ExpiresAt       time.Time
	Tier            string
	Status          string
	Generation      int64
	FrozenByEventID string
	ParentBatchID   string
}

// TierEvent records one forward tier crossing of a batch.
type TierEvent struct {
	ID         string
	BatchID    string
	FromTier   string
	ToTier     string
	Generation int64
	CreatedAt  time.Time
	ExpiresAt  time.Time
	Status     string
	ConsumedAt time.Time
}

// QualityConclusion is a quality decision bound to one event generation.
type QualityConclusion struct {
	ID         string
	BatchID    string
	EventID    string
	Generation int64
	Grade      string
	At         time.Time
}

// UnfreezeCredential is the only proof accepted by Unfreeze.
type UnfreezeCredential struct {
	ID           string
	BatchID      string
	EventID      string
	Generation   int64
	ConclusionID string
	IssuedAt     time.Time
	ExpiresAt    time.Time
	Status       string
}

// ExpiryManifest is the per-zone near-expiry listing.
type ExpiryManifest struct {
	Zone        string
	GeneratedAt time.Time
	Batches     []ShelfLifeBatch
}

// WarehouseShelfLifeGate manages shelf-life tiers, freeze events and
// generation-bound unfreeze credentials.
type WarehouseShelfLifeGate struct {
	cfg ShelfLifeConfig
	mu  sync.RWMutex

	batchOrder []string
	batches    map[string]*ShelfLifeBatch

	eventOrder []string
	events     map[string]*TierEvent

	conclusionOrder []string
	conclusions     map[string]*QualityConclusion

	credentialOrder []string
	credentials     map[string]*UnfreezeCredential

	eventSeq      int64
	conclusionSeq int64
	credentialSeq int64
}

func NewWarehouseShelfLifeGate(cfg ShelfLifeConfig) *WarehouseShelfLifeGate {
	return &WarehouseShelfLifeGate{
		cfg:         cfg,
		batches:     make(map[string]*ShelfLifeBatch),
		events:      make(map[string]*TierEvent),
		conclusions: make(map[string]*QualityConclusion),
		credentials: make(map[string]*UnfreezeCredential),
	}
}

func snapshotBatch(batch *ShelfLifeBatch) ShelfLifeBatch {
	return *batch
}

func snapshotEvent(event *TierEvent) TierEvent {
	return *event
}

func snapshotConclusion(conclusion *QualityConclusion) QualityConclusion {
	return *conclusion
}

func snapshotCredential(credential *UnfreezeCredential) UnfreezeCredential {
	return *credential
}

// deadlineReached treats the deadline instant itself as expired, matching the
// absolute-time shelf-life rule.
func deadlineReached(at, deadline time.Time) bool {
	return !at.Before(deadline)
}

func shelfLifeTier(batch *ShelfLifeBatch, at time.Time, window time.Duration) string {
	if !at.Before(batch.ExpiresAt) {
		return TierExpired
	}
	if batch.ExpiresAt.Sub(at) <= window {
		return TierNearExpiry
	}
	return TierFresh
}

func tierRank(tier string) int {
	switch tier {
	case TierFresh:
		return 0
	case TierNearExpiry:
		return 1
	case TierExpired:
		return 2
	default:
		return -1
	}
}

func (g *WarehouseShelfLifeGate) RegisterBatch(id, zone string, quantity int, productionAt, expiresAt time.Time) (ShelfLifeBatch, error) {
	if quantity <= 0 {
		return ShelfLifeBatch{}, ErrInvalidQuantity
	}
	if !expiresAt.After(productionAt) {
		return ShelfLifeBatch{}, ErrInvalidShelfLife
	}
	if strings.TrimSpace(zone) == "" {
		return ShelfLifeBatch{}, ErrInvalidZone
	}
	if strings.TrimSpace(id) == "" {
		return ShelfLifeBatch{}, ErrInvalidBatchID
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.batches[id]; exists {
		return ShelfLifeBatch{}, ErrDuplicateBatch
	}

	batch := &ShelfLifeBatch{
		ID:           id,
		Zone:         zone,
		Quantity:     quantity,
		ProductionAt: productionAt,
		ExpiresAt:    expiresAt,
		Tier:         TierFresh,
		Status:       BatchStatusAvailable,
	}
	g.batches[id] = batch
	g.batchOrder = append(g.batchOrder, id)
	return snapshotBatch(batch), nil
}

func (g *WarehouseShelfLifeGate) SplitBatch(batchID string, childIDs []string, quantities []int) ([]ShelfLifeBatch, error) {
	if len(childIDs) == 0 || len(childIDs) != len(quantities) {
		return nil, fmt.Errorf("%w: child IDs and quantities must be non-empty and have the same length", ErrInvalidSplit)
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	parent, ok := g.batches[batchID]
	if !ok {
		return nil, ErrBatchNotFound
	}

	seenChildIDs := make(map[string]struct{}, len(childIDs))
	splitQuantity := 0
	for index, childID := range childIDs {
		if strings.TrimSpace(childID) == "" {
			return nil, fmt.Errorf("%w: child ID at index %d is empty", ErrInvalidSplit, index)
		}
		if _, duplicate := seenChildIDs[childID]; duplicate {
			return nil, fmt.Errorf("%w: duplicate child ID %q", ErrDuplicateBatch, childID)
		}
		seenChildIDs[childID] = struct{}{}
		if _, exists := g.batches[childID]; exists {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateBatch, childID)
		}
		if quantities[index] <= 0 {
			return nil, fmt.Errorf("%w: child %s quantity must be positive", ErrInvalidQuantity, childID)
		}
		splitQuantity += quantities[index]
	}
	if splitQuantity > parent.Quantity {
		return nil, fmt.Errorf("%w: split quantity %d exceeds parent quantity %d", ErrInvalidQuantity, splitQuantity, parent.Quantity)
	}

	children := make([]ShelfLifeBatch, 0, len(childIDs))
	for index, childID := range childIDs {
		child := *parent
		child.ID = childID
		child.Quantity = quantities[index]
		child.ParentBatchID = batchID
		g.batches[childID] = &child
		g.batchOrder = append(g.batchOrder, childID)
		children = append(children, snapshotBatch(&child))
	}

	parent.Quantity -= splitQuantity
	return children, nil
}

func (g *WarehouseShelfLifeGate) AdvanceTier(batchID string, at time.Time) (TierEvent, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	batch, ok := g.batches[batchID]
	if !ok {
		return TierEvent{}, false, ErrBatchNotFound
	}

	targetTier := shelfLifeTier(batch, at, g.cfg.NearExpiryWindow)
	if tierRank(targetTier) <= tierRank(batch.Tier) {
		return TierEvent{}, false, nil
	}

	g.eventSeq++
	generation := batch.Generation + 1
	event := &TierEvent{
		ID:         fmt.Sprintf("EVT-%06d", g.eventSeq),
		BatchID:    batch.ID,
		FromTier:   batch.Tier,
		ToTier:     targetTier,
		Generation: generation,
		CreatedAt:  at,
		ExpiresAt:  at.Add(g.cfg.EventTTL),
		Status:     EventStatusPending,
	}

	g.events[event.ID] = event
	g.eventOrder = append(g.eventOrder, event.ID)

	batch.Tier = targetTier
	batch.Generation = generation
	if targetTier == TierNearExpiry {
		batch.Status = BatchStatusNearExpiry
	}

	return snapshotEvent(event), true, nil
}

func (g *WarehouseShelfLifeGate) ClaimEvents(zone string, now time.Time, limit int) []TierEvent {
	if limit <= 0 {
		return []TierEvent{}
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	claimed := make([]TierEvent, 0)
	for _, eventID := range g.eventOrder {
		event := g.events[eventID]
		if event.Status != EventStatusPending {
			continue
		}
		batch := g.batches[event.BatchID]
		if batch == nil || batch.Zone != zone {
			continue
		}
		if deadlineReached(now, event.ExpiresAt) {
			continue
		}
		claimed = append(claimed, snapshotEvent(event))
		if len(claimed) == limit {
			break
		}
	}
	return claimed
}

func (g *WarehouseShelfLifeGate) ConsumeEvent(eventID string, at time.Time) (ShelfLifeBatch, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	event, ok := g.events[eventID]
	if !ok {
		return ShelfLifeBatch{}, ErrEventNotFound
	}
	if event.Status != EventStatusPending {
		return ShelfLifeBatch{}, ErrEventNotPending
	}
	if deadlineReached(at, event.ExpiresAt) {
		return ShelfLifeBatch{}, ErrEventExpired
	}

	batch, ok := g.batches[event.BatchID]
	if !ok {
		return ShelfLifeBatch{}, ErrBatchNotFound
	}
	if batch.Status == BatchStatusFrozen {
		return ShelfLifeBatch{}, ErrBatchAlreadyFrozen
	}

	event.Status = EventStatusConsumed
	event.ConsumedAt = at
	batch.Status = BatchStatusFrozen
	batch.FrozenByEventID = event.ID
	if event.Generation > batch.Generation {
		batch.Generation = event.Generation
	}

	return snapshotBatch(batch), nil
}

func (g *WarehouseShelfLifeGate) RevokeEvent(eventID string, at time.Time) (TierEvent, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	event, ok := g.events[eventID]
	if !ok {
		return TierEvent{}, ErrEventNotFound
	}
	if event.Status == EventStatusConsumed {
		return snapshotEvent(event), ErrEventConsumed
	}
	if event.Status != EventStatusPending {
		return snapshotEvent(event), ErrEventNotPending
	}
	if deadlineReached(at, event.ExpiresAt) {
		return snapshotEvent(event), ErrEventExpired
	}

	event.Status = EventStatusRevoked
	return snapshotEvent(event), nil
}

func (g *WarehouseShelfLifeGate) RegisterConclusion(eventID, grade string, at time.Time) (QualityConclusion, error) {
	if grade != GradePass && grade != GradeReject {
		return QualityConclusion{}, ErrInvalidGrade
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	event, ok := g.events[eventID]
	if !ok {
		return QualityConclusion{}, ErrEventNotFound
	}

	g.conclusionSeq++
	conclusion := &QualityConclusion{
		ID:         fmt.Sprintf("CONC-%06d", g.conclusionSeq),
		BatchID:    event.BatchID,
		EventID:    event.ID,
		Generation: event.Generation,
		Grade:      grade,
		At:         at,
	}
	g.conclusions[conclusion.ID] = conclusion
	g.conclusionOrder = append(g.conclusionOrder, conclusion.ID)

	if grade == GradeReject {
		if batch, exists := g.batches[conclusion.BatchID]; exists {
			batch.Status = BatchStatusIsolated
		}
	}

	return snapshotConclusion(conclusion), nil
}

func (g *WarehouseShelfLifeGate) IssueUnfreezeCredential(conclusionID string, ttl time.Duration, at time.Time) (UnfreezeCredential, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	conclusion, ok := g.conclusions[conclusionID]
	if !ok {
		return UnfreezeCredential{}, ErrConclusionNotFound
	}

	g.credentialSeq++
	credential := &UnfreezeCredential{
		ID:           fmt.Sprintf("CRED-%06d", g.credentialSeq),
		BatchID:      conclusion.BatchID,
		EventID:      conclusion.EventID,
		Generation:   conclusion.Generation,
		ConclusionID: conclusion.ID,
		IssuedAt:     at,
		ExpiresAt:    at.Add(ttl),
		Status:       CredentialStatusIssued,
	}
	g.credentials[credential.ID] = credential
	g.credentialOrder = append(g.credentialOrder, credential.ID)

	return snapshotCredential(credential), nil
}

func (g *WarehouseShelfLifeGate) Unfreeze(credentialID string, at time.Time) (ShelfLifeBatch, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	credential, ok := g.credentials[credentialID]
	if !ok {
		return ShelfLifeBatch{}, ErrCredentialNotFound
	}
	if credential.Status == CredentialStatusUsed {
		return ShelfLifeBatch{}, ErrCredentialUsed
	}
	if deadlineReached(at, credential.ExpiresAt) {
		return ShelfLifeBatch{}, ErrCredentialExpired
	}

	conclusion, ok := g.conclusions[credential.ConclusionID]
	if !ok {
		return ShelfLifeBatch{}, ErrConclusionNotFound
	}
	batch, ok := g.batches[credential.BatchID]
	if !ok {
		return ShelfLifeBatch{}, ErrBatchNotFound
	}
	currentFreezeGeneration := batch.Generation
	if batch.FrozenByEventID != "" {
		if frozenEvent, exists := g.events[batch.FrozenByEventID]; exists {
			currentFreezeGeneration = frozenEvent.Generation
		}
	}
	if credential.Generation != currentFreezeGeneration {
		return ShelfLifeBatch{}, ErrGenerationMismatch
	}

	if conclusion.Grade == GradeReject {
		credential.Status = CredentialStatusUsed
		batch.Status = BatchStatusIsolated
		return snapshotBatch(batch), nil
	}

	if batch.Status != BatchStatusFrozen {
		return ShelfLifeBatch{}, ErrBatchNotFrozen
	}

	credential.Status = CredentialStatusUsed
	batch.Status = BatchStatusReleasedLimited
	return snapshotBatch(batch), nil
}

func (g *WarehouseShelfLifeGate) Batch(batchID string) (ShelfLifeBatch, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	batch, ok := g.batches[batchID]
	if !ok {
		return ShelfLifeBatch{}, false
	}
	return snapshotBatch(batch), true
}

func (g *WarehouseShelfLifeGate) AllocatableBatches(zone string) []ShelfLifeBatch {
	g.mu.RLock()
	defer g.mu.RUnlock()

	batches := make([]ShelfLifeBatch, 0)
	for _, batchID := range g.batchOrder {
		batch := g.batches[batchID]
		if batch.Zone != zone {
			continue
		}
		if batch.Status != BatchStatusAvailable && batch.Status != BatchStatusNearExpiry {
			continue
		}
		batches = append(batches, snapshotBatch(batch))
	}
	return batches
}

func (g *WarehouseShelfLifeGate) LimitedBatches(zone string) []ShelfLifeBatch {
	g.mu.RLock()
	defer g.mu.RUnlock()

	batches := make([]ShelfLifeBatch, 0)
	for _, batchID := range g.batchOrder {
		batch := g.batches[batchID]
		if batch.Zone != zone || batch.Status != BatchStatusReleasedLimited {
			continue
		}
		batches = append(batches, snapshotBatch(batch))
	}
	return batches
}

func (g *WarehouseShelfLifeGate) ExportExpiring(zone string, now, horizon time.Time) (ExpiryManifest, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	manifest := ExpiryManifest{
		Zone:        zone,
		GeneratedAt: now,
		Batches:     make([]ShelfLifeBatch, 0),
	}

	for _, batchID := range g.batchOrder {
		batch := g.batches[batchID]
		if batch.Zone != zone || batch.Status == BatchStatusIsolated {
			continue
		}
		if batch.ExpiresAt.Before(now) || batch.ExpiresAt.After(horizon) {
			continue
		}
		manifest.Batches = append(manifest.Batches, snapshotBatch(batch))
	}

	sort.Slice(manifest.Batches, func(i, j int) bool {
		left := manifest.Batches[i]
		right := manifest.Batches[j]
		if left.ExpiresAt.Equal(right.ExpiresAt) {
			return left.ID < right.ID
		}
		return left.ExpiresAt.Before(right.ExpiresAt)
	})

	return manifest, nil
}
