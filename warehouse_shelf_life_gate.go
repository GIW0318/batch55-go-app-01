package task

import (
	"errors"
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
	errNotImplemented     = errors.New("not implemented")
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
}

func NewWarehouseShelfLifeGate(cfg ShelfLifeConfig) *WarehouseShelfLifeGate {
	return &WarehouseShelfLifeGate{cfg: cfg}
}

func (g *WarehouseShelfLifeGate) RegisterBatch(id, zone string, quantity int, productionAt, expiresAt time.Time) (ShelfLifeBatch, error) {
	return ShelfLifeBatch{}, errNotImplemented
}

func (g *WarehouseShelfLifeGate) SplitBatch(batchID string, childIDs []string, quantities []int) ([]ShelfLifeBatch, error) {
	return nil, errNotImplemented
}

func (g *WarehouseShelfLifeGate) AdvanceTier(batchID string, at time.Time) (TierEvent, bool, error) {
	return TierEvent{}, false, errNotImplemented
}

func (g *WarehouseShelfLifeGate) ClaimEvents(zone string, now time.Time, limit int) []TierEvent {
	return nil
}

func (g *WarehouseShelfLifeGate) ConsumeEvent(eventID string, at time.Time) (ShelfLifeBatch, error) {
	return ShelfLifeBatch{}, errNotImplemented
}

func (g *WarehouseShelfLifeGate) RevokeEvent(eventID string, at time.Time) (TierEvent, error) {
	return TierEvent{}, errNotImplemented
}

func (g *WarehouseShelfLifeGate) RegisterConclusion(eventID, grade string, at time.Time) (QualityConclusion, error) {
	return QualityConclusion{}, errNotImplemented
}

func (g *WarehouseShelfLifeGate) IssueUnfreezeCredential(conclusionID string, ttl time.Duration, at time.Time) (UnfreezeCredential, error) {
	return UnfreezeCredential{}, errNotImplemented
}

func (g *WarehouseShelfLifeGate) Unfreeze(credentialID string, at time.Time) (ShelfLifeBatch, error) {
	return ShelfLifeBatch{}, errNotImplemented
}

func (g *WarehouseShelfLifeGate) Batch(batchID string) (ShelfLifeBatch, bool) {
	return ShelfLifeBatch{}, false
}

func (g *WarehouseShelfLifeGate) AllocatableBatches(zone string) []ShelfLifeBatch {
	return nil
}

func (g *WarehouseShelfLifeGate) LimitedBatches(zone string) []ShelfLifeBatch {
	return nil
}

func (g *WarehouseShelfLifeGate) ExportExpiring(zone string, now, horizon time.Time) (ExpiryManifest, error) {
	return ExpiryManifest{}, errNotImplemented
}
