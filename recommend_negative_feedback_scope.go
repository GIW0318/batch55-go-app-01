package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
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
	mu                sync.RWMutex
	objects           map[string]CatalogObject
	suppressions      []*Suppression
	sessions          map[string][]*Suppression
	nextSuppressionID int
	nextVersion       int
}

// NewRecommendNegativeFeedbackScope builds an empty suppression registry.
func NewRecommendNegativeFeedbackScope() *RecommendNegativeFeedbackScope {
	return &RecommendNegativeFeedbackScope{
		objects:           make(map[string]CatalogObject),
		sessions:          make(map[string][]*Suppression),
		nextSuppressionID: 1,
		nextVersion:       1,
	}
}

// RegisterObject records the current brand and category of a catalog object.
func (r *RecommendNegativeFeedbackScope) RegisterObject(objectID, brandID, categoryID string) error {
	if objectID == "" || brandID == "" || categoryID == "" {
		return ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.objects[objectID] = CatalogObject{ID: objectID, BrandID: brandID, CategoryID: categoryID}
	return nil
}

// MoveObject changes the current brand and category of an existing object.
// Already registered suppressions keep their frozen attribution.
func (r *RecommendNegativeFeedbackScope) MoveObject(objectID, brandID, categoryID string) error {
	if objectID == "" || brandID == "" || categoryID == "" {
		return ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.objects[objectID]; !ok {
		return ErrObjectNotFound
	}
	r.objects[objectID] = CatalogObject{ID: objectID, BrandID: brandID, CategoryID: categoryID}
	return nil
}

func (r *RecommendNegativeFeedbackScope) nextIDLocked() string {
	id := fmt.Sprintf("sup-%d", r.nextSuppressionID)
	r.nextSuppressionID++
	return id
}

func findActiveSuppression(list []*Suppression, match func(*Suppression) bool) *Suppression {
	for _, sup := range list {
		if sup.State == SuppressionActive && match(sup) {
			return sup
		}
	}
	return nil
}

// SuppressItem registers a permanent item-level suppression. The object's
// brand and category at registration time are frozen into the record.
func (r *RecommendNegativeFeedbackScope) SuppressItem(userID, objectID string, at time.Time) (Suppression, error) {
	if userID == "" || objectID == "" {
		return Suppression{}, ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	obj, ok := r.objects[objectID]
	if !ok {
		return Suppression{}, ErrObjectNotFound
	}
	if existing := findActiveSuppression(r.suppressions, func(s *Suppression) bool {
		return s.UserID == userID && s.Scope == ScopeItem && s.ObjectID == objectID
	}); existing != nil {
		return *existing, nil
	}
	sup := &Suppression{
		ID:                 r.nextIDLocked(),
		UserID:             userID,
		Scope:              ScopeItem,
		ObjectID:           objectID,
		BrandID:            obj.BrandID,
		CategoryID:         obj.CategoryID,
		RegisteredBrand:    obj.BrandID,
		RegisteredCategory: obj.CategoryID,
		State:              SuppressionActive,
		CreatedAt:          at,
	}
	r.suppressions = append(r.suppressions, sup)
	return *sup, nil
}

// SuppressBrand registers a time-limited brand suppression.
func (r *RecommendNegativeFeedbackScope) SuppressBrand(userID, brandID string, days int, at time.Time) (Suppression, error) {
	if userID == "" || brandID == "" {
		return Suppression{}, ErrInvalidInput
	}
	if days <= 0 {
		return Suppression{}, ErrInvalidInput
	}
	if days > MaxBrandDays {
		return Suppression{}, ErrScopeLimit
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing := findActiveSuppression(r.suppressions, func(s *Suppression) bool {
		return s.UserID == userID && s.Scope == ScopeBrand && s.BrandID == brandID
	}); existing != nil {
		return *existing, nil
	}
	sup := &Suppression{
		ID:              r.nextIDLocked(),
		UserID:          userID,
		Scope:           ScopeBrand,
		BrandID:         brandID,
		RegisteredBrand: brandID,
		State:           SuppressionActive,
		CreatedAt:       at,
		ExpiresAt:       at.Add(time.Duration(days) * 24 * time.Hour),
	}
	r.suppressions = append(r.suppressions, sup)
	return *sup, nil
}

// SuppressCategory registers a time-limited category suppression.
func (r *RecommendNegativeFeedbackScope) SuppressCategory(userID, categoryID string, days int, at time.Time) (Suppression, error) {
	if userID == "" || categoryID == "" {
		return Suppression{}, ErrInvalidInput
	}
	if days <= 0 {
		return Suppression{}, ErrInvalidInput
	}
	if days > MaxCategoryDays {
		return Suppression{}, ErrScopeLimit
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if existing := findActiveSuppression(r.suppressions, func(s *Suppression) bool {
		return s.UserID == userID && s.Scope == ScopeCategory && s.CategoryID == categoryID
	}); existing != nil {
		return *existing, nil
	}
	sup := &Suppression{
		ID:                 r.nextIDLocked(),
		UserID:             userID,
		Scope:              ScopeCategory,
		CategoryID:         categoryID,
		RegisteredCategory: categoryID,
		State:              SuppressionActive,
		CreatedAt:          at,
		ExpiresAt:          at.Add(time.Duration(days) * 24 * time.Hour),
	}
	r.suppressions = append(r.suppressions, sup)
	return *sup, nil
}

// RevokeItem revokes only the item-level suppression of one object.
func (r *RecommendNegativeFeedbackScope) RevokeItem(userID, objectID string, at time.Time) (Suppression, error) {
	if userID == "" || objectID == "" {
		return Suppression{}, ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	existing := findActiveSuppression(r.suppressions, func(s *Suppression) bool {
		return s.UserID == userID && s.Scope == ScopeItem && s.ObjectID == objectID
	})
	if existing == nil {
		return Suppression{}, ErrSuppressionNotFound
	}
	existing.State = SuppressionRevoked
	return *existing, nil
}

// SnapshotForRequest seals one suppression view for all recall sources of a
// request. Once sealed, the snapshot is a read-only copy: suppressions
// registered afterwards never leak into it.
func (r *RecommendNegativeFeedbackScope) SnapshotForRequest(userID, sessionID string, at time.Time) (FeedbackSnapshot, error) {
	if userID == "" && sessionID == "" {
		return FeedbackSnapshot{}, ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	snap := FeedbackSnapshot{
		UserID:    userID,
		SessionID: sessionID,
		Version:   r.nextVersion,
		SealedAt:  at,
		State:     SnapshotSealed,
	}
	snap.ID = fmt.Sprintf("snap-%d", snap.Version)
	r.nextVersion++
	collect := func(sup *Suppression) {
		copied := *sup
		switch sup.Scope {
		case ScopeItem:
			snap.Items = append(snap.Items, copied)
		case ScopeBrand:
			snap.Brands = append(snap.Brands, copied)
		case ScopeCategory:
			snap.Categories = append(snap.Categories, copied)
		}
	}
	for _, sup := range r.suppressions {
		if sup.State == SuppressionActive && sup.UserID == userID {
			collect(sup)
		}
	}
	if sessionID != "" {
		for _, sup := range r.sessions[sessionID] {
			if sup.State == SuppressionActive {
				collect(sup)
			}
		}
	}
	return snap, nil
}

// FilterWithSnapshot filters candidates against one sealed snapshot. The
// snapshot is only read, never mutated, and the candidate order is kept.
func (r *RecommendNegativeFeedbackScope) FilterWithSnapshot(snapshot FeedbackSnapshot, candidates []Candidate) ([]Candidate, error) {
	if snapshot.State != SnapshotSealed {
		return nil, ErrSnapshotNotSealed
	}
	items := make(map[string]struct{}, len(snapshot.Items))
	for _, sup := range snapshot.Items {
		items[sup.ObjectID] = struct{}{}
	}
	brands := make(map[string]struct{}, len(snapshot.Brands))
	for _, sup := range snapshot.Brands {
		brands[sup.BrandID] = struct{}{}
	}
	categories := make(map[string]struct{}, len(snapshot.Categories))
	for _, sup := range snapshot.Categories {
		categories[sup.CategoryID] = struct{}{}
	}
	kept := make([]Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if _, hit := items[candidate.ObjectID]; hit {
			continue
		}
		if _, hit := brands[candidate.BrandID]; hit {
			continue
		}
		if _, hit := categories[candidate.CategoryID]; hit {
			continue
		}
		kept = append(kept, candidate)
	}
	return kept, nil
}

// Expire marks time-limited suppressions whose deadline passed. Item-level
// suppressions are permanent and never expire; expired records never revive.
func (r *RecommendNegativeFeedbackScope) Expire(now time.Time) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	expired := 0
	for _, sup := range r.suppressions {
		if sup.State != SuppressionActive {
			continue
		}
		if sup.Scope != ScopeBrand && sup.Scope != ScopeCategory {
			continue
		}
		if sup.ExpiresAt.IsZero() || now.Before(sup.ExpiresAt) {
			continue
		}
		sup.State = SuppressionExpired
		expired++
	}
	return expired, nil
}

// ActiveSuppressions lists the active suppressions of one user.
func (r *RecommendNegativeFeedbackScope) ActiveSuppressions(userID string) []Suppression {
	r.mu.RLock()
	defer r.mu.RUnlock()
	active := make([]Suppression, 0)
	for _, sup := range r.suppressions {
		if sup.State == SuppressionActive && sup.UserID == userID {
			active = append(active, *sup)
		}
	}
	return active
}

// SessionSuppressItem registers an item suppression scoped to one anonymous
// session. It only lands in snapshots sealed for that session and is never
// merged into any login account.
func (r *RecommendNegativeFeedbackScope) SessionSuppressItem(sessionID, objectID string, at time.Time) (Suppression, error) {
	if sessionID == "" || objectID == "" {
		return Suppression{}, ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	obj, ok := r.objects[objectID]
	if !ok {
		return Suppression{}, ErrObjectNotFound
	}
	list := r.sessions[sessionID]
	if existing := findActiveSuppression(list, func(s *Suppression) bool {
		return s.Scope == ScopeItem && s.ObjectID == objectID
	}); existing != nil {
		return *existing, nil
	}
	sup := &Suppression{
		ID:                 r.nextIDLocked(),
		SessionID:          sessionID,
		Scope:              ScopeItem,
		ObjectID:           objectID,
		BrandID:            obj.BrandID,
		CategoryID:         obj.CategoryID,
		RegisteredBrand:    obj.BrandID,
		RegisteredCategory: obj.CategoryID,
		State:              SuppressionActive,
		CreatedAt:          at,
	}
	r.sessions[sessionID] = append(list, sup)
	return *sup, nil
}

// EndSession invalidates every suppression scoped to one anonymous session.
func (r *RecommendNegativeFeedbackScope) EndSession(sessionID string, at time.Time) error {
	if sessionID == "" {
		return ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	list, ok := r.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	for _, sup := range list {
		if sup.State == SuppressionActive {
			sup.State = SuppressionRevoked
		}
	}
	delete(r.sessions, sessionID)
	return nil
}

// snapshotPayload is the serialised form of the whole registry.
type snapshotPayload struct {
	Objects           map[string]CatalogObject  `json:"objects"`
	Suppressions      []*Suppression            `json:"suppressions"`
	Sessions          map[string][]*Suppression `json:"sessions"`
	NextSuppressionID int                       `json:"next_suppression_id"`
	NextVersion       int                       `json:"next_version"`
}

// Snapshot serialises the suppression registry for recovery.
func (r *RecommendNegativeFeedbackScope) Snapshot() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	payload := snapshotPayload{
		Objects:           make(map[string]CatalogObject, len(r.objects)),
		Suppressions:      make([]*Suppression, 0, len(r.suppressions)),
		Sessions:          make(map[string][]*Suppression, len(r.sessions)),
		NextSuppressionID: r.nextSuppressionID,
		NextVersion:       r.nextVersion,
	}
	for id, obj := range r.objects {
		payload.Objects[id] = obj
	}
	for _, sup := range r.suppressions {
		copied := *sup
		payload.Suppressions = append(payload.Suppressions, &copied)
	}
	for sessionID, list := range r.sessions {
		copiedList := make([]*Suppression, 0, len(list))
		for _, sup := range list {
			copied := *sup
			copiedList = append(copiedList, &copied)
		}
		payload.Sessions[sessionID] = copiedList
	}
	return json.Marshal(payload)
}

func validScope(scope string) bool {
	return scope == ScopeItem || scope == ScopeBrand || scope == ScopeCategory
}

func validState(state string) bool {
	return state == SuppressionActive || state == SuppressionExpired || state == SuppressionRevoked
}

func validatePayload(payload *snapshotPayload) error {
	if payload.Objects == nil || payload.Suppressions == nil || payload.Sessions == nil {
		return ErrBadSnapshot
	}
	if payload.NextSuppressionID < 1 || payload.NextVersion < 1 {
		return ErrBadSnapshot
	}
	for _, sup := range payload.Suppressions {
		if sup == nil || sup.ID == "" || !validScope(sup.Scope) || !validState(sup.State) {
			return ErrBadSnapshot
		}
	}
	for _, list := range payload.Sessions {
		for _, sup := range list {
			if sup == nil || sup.ID == "" || !validScope(sup.Scope) || !validState(sup.State) {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}

// Restore replaces the suppression registry with a snapshot payload. A
// malformed payload leaves the current content untouched.
func (r *RecommendNegativeFeedbackScope) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validatePayload(&payload); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.objects = payload.Objects
	r.suppressions = payload.Suppressions
	r.sessions = payload.Sessions
	r.nextSuppressionID = payload.NextSuppressionID
	r.nextVersion = payload.NextVersion
	return nil
}
