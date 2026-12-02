package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInput        = errors.New("invalid input")
	ErrObjectNotFound      = errors.New("catalog object not found")
	ErrSuppressionNotFound = errors.New("suppression not found")
	ErrScopeLimit          = errors.New("suppression duration exceeds the scope limit")
	ErrSnapshotNotSealed   = errors.New("feedback snapshot is not sealed")
	ErrSessionNotFound     = errors.New("anonymous session not found")
	ErrBadSnapshot         = errors.New("malformed feedback snapshot payload")
)

// Suppression scopes.
const (
	ScopeItem     = "item"
	ScopeBrand    = "brand"
	ScopeCategory = "category"
)

// Suppression states.
const (
	SuppressionActive  = "active"
	SuppressionExpired = "expired"
	SuppressionRevoked = "revoked"
)

// Snapshot states.
const (
	SnapshotBuilding = "building"
	SnapshotSealed   = "sealed"
)

// Hard scope durations.
const (
	MaxBrandDays    = 60
	MaxCategoryDays = 90
)

// CatalogObject is the current brand and category assignment of an object.
type CatalogObject struct {
	ID         string
	BrandID    string
	CategoryID string
}

// Suppression is one negative feedback record.
type Suppression struct {
	ID                 string
	UserID             string
	SessionID          string
	Scope              string
	ObjectID           string
	BrandID            string
	CategoryID         string
	RegisteredBrand    string
	RegisteredCategory string
	State              string
	CreatedAt          time.Time
	ExpiresAt          time.Time
}

// Candidate is one recalled object offered for presentation.
type Candidate struct {
	ObjectID   string
	BrandID    string
	CategoryID string
}

// FeedbackSnapshot is one sealed suppression view used by a single request.
type FeedbackSnapshot struct {
	ID         string
	UserID     string
	SessionID  string
	Version    int
	SealedAt   time.Time
	State      string
	Items      []Suppression
	Brands     []Suppression
	Categories []Suppression
}

// RecommendNegativeFeedbackScope owns suppression records and request
// snapshots.
type RecommendNegativeFeedbackScope struct {
	nextVersion int
}

// NewRecommendNegativeFeedbackScope builds an empty suppression registry.
func NewRecommendNegativeFeedbackScope() *RecommendNegativeFeedbackScope {
	return &RecommendNegativeFeedbackScope{}
}

// RegisterObject records the current brand and category of a catalog object.
func (r *RecommendNegativeFeedbackScope) RegisterObject(objectID, brandID, categoryID string) error {
	return errNotImplemented
}

// MoveObject changes the current brand and category of an existing object.
func (r *RecommendNegativeFeedbackScope) MoveObject(objectID, brandID, categoryID string) error {
	return errNotImplemented
}

// SuppressItem registers a permanent item-level suppression.
func (r *RecommendNegativeFeedbackScope) SuppressItem(userID, objectID string, at time.Time) (Suppression, error) {
	return Suppression{}, errNotImplemented
}

// SuppressBrand registers a time-limited brand suppression.
func (r *RecommendNegativeFeedbackScope) SuppressBrand(userID, brandID string, days int, at time.Time) (Suppression, error) {
	return Suppression{}, errNotImplemented
}

// SuppressCategory registers a time-limited category suppression.
func (r *RecommendNegativeFeedbackScope) SuppressCategory(userID, categoryID string, days int, at time.Time) (Suppression, error) {
	return Suppression{}, errNotImplemented
}

// RevokeItem revokes only the item-level suppression of one object.
func (r *RecommendNegativeFeedbackScope) RevokeItem(userID, objectID string, at time.Time) (Suppression, error) {
	return Suppression{}, errNotImplemented
}

// SnapshotForRequest seals one suppression view for all recall sources of a
// request.
func (r *RecommendNegativeFeedbackScope) SnapshotForRequest(userID, sessionID string, at time.Time) (FeedbackSnapshot, error) {
	return FeedbackSnapshot{}, errNotImplemented
}

// FilterWithSnapshot filters candidates against one sealed snapshot.
func (r *RecommendNegativeFeedbackScope) FilterWithSnapshot(snapshot FeedbackSnapshot, candidates []Candidate) ([]Candidate, error) {
	return nil, errNotImplemented
}

// Expire marks time-limited suppressions whose deadline passed.
func (r *RecommendNegativeFeedbackScope) Expire(now time.Time) (int, error) {
	return 0, errNotImplemented
}

// ActiveSuppressions lists the active suppressions of one user.
func (r *RecommendNegativeFeedbackScope) ActiveSuppressions(userID string) []Suppression {
	return nil
}

// SessionSuppressItem registers an item suppression scoped to one anonymous
// session.
func (r *RecommendNegativeFeedbackScope) SessionSuppressItem(sessionID, objectID string, at time.Time) (Suppression, error) {
	return Suppression{}, errNotImplemented
}

// EndSession invalidates every suppression scoped to one anonymous session.
func (r *RecommendNegativeFeedbackScope) EndSession(sessionID string, at time.Time) error {
	return errNotImplemented
}

// Snapshot serialises the suppression registry for recovery.
func (r *RecommendNegativeFeedbackScope) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the suppression registry with a snapshot payload.
func (r *RecommendNegativeFeedbackScope) Restore(data []byte) error {
	return errNotImplemented
}
