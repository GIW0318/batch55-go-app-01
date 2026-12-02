package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Exported sentinel errors reported by RecommendUserCorrectionSuppression.
var (
	ErrInvalidArgument    = errors.New("recommend user correction: invalid argument")
	ErrAssertionExists    = errors.New("recommend user correction: assertion already registered")
	ErrAssertionNotFound  = errors.New("recommend user correction: assertion not found")
	ErrAssertionState     = errors.New("recommend user correction: invalid assertion state")
	ErrCorrectionNotFound = errors.New("recommend user correction: correction not found")
	ErrCorrectionState    = errors.New("recommend user correction: invalid correction state")
	ErrNotYetExpired      = errors.New("recommend user correction: correction has not expired yet")
)

// Assertion states.
const (
	AssertionStatusActive  = "active"
	AssertionStatusExpired = "expired"
	AssertionStatusRemoved = "removed"
)

// Correction states.
const (
	CorrectionStatusActive   = "active"
	CorrectionStatusExpired  = "expired"
	CorrectionStatusRevoked  = "revoked"
	CorrectionStatusReplaced = "replaced"
)

// Assertion is one profile assertion for a user and dimension.
type Assertion struct {
	ID        string
	UserID    string
	Dimension string
	Source    string
	Value     string
	CreatedAt time.Time
	Status    string
}

// Correction is one user correction declaration with its suppression set.
type Correction struct {
	ID             string
	UserID         string
	Dimension      string
	CorrectedValue string
	Suppressed     []string
	DeclaredAt     time.Time
	ExpiresAt      time.Time
	Status         string
	SupersededBy   string
}

type scopeKey struct {
	userID    string
	dimension string
}

type correctionRecord struct {
	Correction
	replacedAt time.Time
	revokedAt  time.Time
	expiredAt  time.Time
}

// RecommendUserCorrectionSuppression owns assertions and user corrections.
type RecommendUserCorrectionSuppression struct {
	mu               sync.Mutex
	assertions       map[string]*Assertion
	order            map[scopeKey][]string
	corrections      map[string]*correctionRecord
	history          map[scopeKey][]string
	activeCorrection map[scopeKey]string
	excluded         map[string]bool
	exclusionOrder   []string
	corrSeq          int
}

// NewRecommendUserCorrectionSuppression builds an empty correction store.
func NewRecommendUserCorrectionSuppression() *RecommendUserCorrectionSuppression {
	return &RecommendUserCorrectionSuppression{
		assertions:       make(map[string]*Assertion),
		order:            make(map[scopeKey][]string),
		corrections:      make(map[string]*correctionRecord),
		history:          make(map[scopeKey][]string),
		activeCorrection: make(map[scopeKey]string),
		excluded:         make(map[string]bool),
	}
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func validateAssertion(a Assertion) error {
	if blank(a.ID) || blank(a.UserID) || blank(a.Dimension) ||
		blank(a.Source) || blank(a.Value) || a.CreatedAt.IsZero() {
		return fmt.Errorf("%w: assertion requires id, user, dimension, source, value and created-at", ErrInvalidArgument)
	}
	return nil
}

func validateCorrection(c Correction) error {
	if blank(c.ID) || blank(c.UserID) || blank(c.Dimension) ||
		blank(c.CorrectedValue) || c.DeclaredAt.IsZero() || c.ExpiresAt.IsZero() ||
		!c.ExpiresAt.After(c.DeclaredAt) {
		return fmt.Errorf("%w: correction requires id, user, dimension, value and a valid time range", ErrInvalidArgument)
	}
	return nil
}

func cloneStringSlice(values []string) []string {
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneCorrection(record *correctionRecord) Correction {
	correction := record.Correction
	correction.Suppressed = cloneStringSlice(record.Suppressed)
	return correction
}

func mergeSuppressionSets(sets ...[]string) []string {
	merged := make([]string, 0)
	seen := make(map[string]struct{})
	for _, set := range sets {
		for _, assertionID := range set {
			if assertionID == "" {
				continue
			}
			if _, exists := seen[assertionID]; exists {
				continue
			}
			seen[assertionID] = struct{}{}
			merged = append(merged, assertionID)
		}
	}
	return merged
}

func (s *RecommendUserCorrectionSuppression) snapshotSuppressionLocked(key scopeKey, declaredAt time.Time) []string {
	snapshot := make([]string, 0)
	for _, assertionID := range s.order[key] {
		assertion := s.assertions[assertionID]
		if assertion == nil {
			continue
		}
		if assertion.Status == AssertionStatusActive && !assertion.CreatedAt.After(declaredAt) {
			snapshot = append(snapshot, assertionID)
		}
	}
	return snapshot
}

func (s *RecommendUserCorrectionSuppression) correctionAtLocked(key scopeKey, at time.Time) (*correctionRecord, bool) {
	var selected *correctionRecord
	for _, correctionID := range s.history[key] {
		record := s.corrections[correctionID]
		if record == nil {
			continue
		}
		if at.Before(record.DeclaredAt) || !at.Before(record.ExpiresAt) {
			continue
		}
		switch record.Status {
		case CorrectionStatusActive:
		case CorrectionStatusRevoked:
			if record.revokedAt.IsZero() || !at.Before(record.revokedAt) {
				continue
			}
		case CorrectionStatusReplaced:
			replacedAt := record.replacedAt
			if replacedAt.IsZero() && record.SupersededBy != "" {
				if successor, ok := s.corrections[record.SupersededBy]; ok {
					replacedAt = successor.DeclaredAt
				}
			}
			if replacedAt.IsZero() || !at.Before(replacedAt) {
				continue
			}
		case CorrectionStatusExpired:
		default:
			continue
		}
		selected = record
	}
	return selected, selected != nil
}

// SubmitAssertion registers one profile assertion.
func (s *RecommendUserCorrectionSuppression) SubmitAssertion(a Assertion) error {
	if err := validateAssertion(a); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.assertions[a.ID]; exists {
		return fmt.Errorf("%w: %s", ErrAssertionExists, a.ID)
	}

	stored := a
	stored.Status = AssertionStatusActive
	s.assertions[a.ID] = &stored
	key := scopeKey{userID: a.UserID, dimension: a.Dimension}
	s.order[key] = append(s.order[key], a.ID)
	return nil
}

// ExpireAssertion marks one assertion as expired.
func (s *RecommendUserCorrectionSuppression) ExpireAssertion(assertionID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	assertion, exists := s.assertions[assertionID]
	if !exists {
		return fmt.Errorf("%w: %s", ErrAssertionNotFound, assertionID)
	}
	switch assertion.Status {
	case AssertionStatusActive:
		assertion.Status = AssertionStatusExpired
		return nil
	case AssertionStatusExpired:
		return fmt.Errorf("%w: %s is already expired", ErrAssertionState, assertionID)
	case AssertionStatusRemoved:
		return fmt.Errorf("%w: %s is removed", ErrAssertionState, assertionID)
	default:
		return fmt.Errorf("%w: %s has unknown status %q", ErrAssertionState, assertionID, assertion.Status)
	}
}

// RemoveAssertion marks one assertion as removed.
func (s *RecommendUserCorrectionSuppression) RemoveAssertion(assertionID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	assertion, exists := s.assertions[assertionID]
	if !exists {
		return fmt.Errorf("%w: %s", ErrAssertionNotFound, assertionID)
	}
	if assertion.Status == AssertionStatusRemoved {
		return fmt.Errorf("%w: %s is already removed", ErrAssertionState, assertionID)
	}
	assertion.Status = AssertionStatusRemoved
	return nil
}

// DeclareCorrection declares a correction and captures its suppression set.
func (s *RecommendUserCorrectionSuppression) DeclareCorrection(c Correction) (Correction, error) {
	if err := validateCorrection(c); err != nil {
		return Correction{}, err
	}

	key := scopeKey{userID: c.UserID, dimension: c.Dimension}
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.corrections[c.ID]; exists {
		return Correction{}, fmt.Errorf("%w: correction id %s", ErrInvalidArgument, c.ID)
	}

	captured := s.snapshotSuppressionLocked(key, c.DeclaredAt)

	var previous *correctionRecord
	if previousID := s.activeCorrection[key]; previousID != "" {
		if record, exists := s.corrections[previousID]; exists && record.Status == CorrectionStatusActive {
			previous = record
		}
	}

	suppressed := captured
	if previous != nil {
		previous.Status = CorrectionStatusReplaced
		previous.SupersededBy = c.ID
		previous.replacedAt = c.DeclaredAt
		suppressed = mergeSuppressionSets(previous.Suppressed, captured)
	}

	stored := c
	stored.Suppressed = suppressed
	stored.Status = CorrectionStatusActive
	stored.SupersededBy = ""
	record := &correctionRecord{Correction: stored}

	s.corrections[c.ID] = record
	s.history[key] = append(s.history[key], c.ID)
	s.activeCorrection[key] = c.ID
	s.corrSeq++

	return cloneCorrection(record), nil
}

// SuppressionSet returns the assertion IDs captured by a correction.
func (s *RecommendUserCorrectionSuppression) SuppressionSet(correctionID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, exists := s.corrections[correctionID]
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrCorrectionNotFound, correctionID)
	}
	return cloneStringSlice(record.Suppressed), nil
}

// ActiveCorrection returns the active correction for a user and dimension.
func (s *RecommendUserCorrectionSuppression) ActiveCorrection(userID, dimension string) (Correction, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := scopeKey{userID: userID, dimension: dimension}
	correctionID := s.activeCorrection[key]
	if correctionID == "" {
		return Correction{}, false, nil
	}
	record, exists := s.corrections[correctionID]
	if !exists || record.Status != CorrectionStatusActive {
		return Correction{}, false, nil
	}
	return cloneCorrection(record), true, nil
}

// VisibleAssertions returns the assertion IDs that may be shown at one instant.
func (s *RecommendUserCorrectionSuppression) VisibleAssertions(userID, dimension string, at time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := scopeKey{userID: userID, dimension: dimension}
	if _, suppressed := s.correctionAtLocked(key, at); suppressed {
		return []string{}, nil
	}

	visible := make([]string, 0)
	for _, assertionID := range s.order[key] {
		assertion := s.assertions[assertionID]
		if assertion == nil || assertion.Status != AssertionStatusActive {
			continue
		}
		if assertion.CreatedAt.After(at) {
			continue
		}
		if s.excluded[assertionID] {
			continue
		}
		visible = append(visible, assertionID)
	}

	sort.SliceStable(visible, func(i, j int) bool {
		return s.assertions[visible[i]].CreatedAt.Before(s.assertions[visible[j]].CreatedAt)
	})
	return visible, nil
}

// CorrectedValue returns the correction value in force at one instant.
func (s *RecommendUserCorrectionSuppression) CorrectedValue(userID, dimension string, at time.Time) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := scopeKey{userID: userID, dimension: dimension}
	record, exists := s.correctionAtLocked(key, at)
	if !exists {
		return "", false, nil
	}
	return record.CorrectedValue, true, nil
}

// ExpireCorrection expires a correction and permanently excludes its set.
func (s *RecommendUserCorrectionSuppression) ExpireCorrection(correctionID string, at time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, exists := s.corrections[correctionID]
	if !exists {
		return 0, fmt.Errorf("%w: %s", ErrCorrectionNotFound, correctionID)
	}
	if record.Status != CorrectionStatusActive {
		return 0, fmt.Errorf("%w: %s has status %s", ErrCorrectionState, correctionID, record.Status)
	}
	if at.Before(record.ExpiresAt) {
		return 0, fmt.Errorf("%w: %s expires at %s", ErrNotYetExpired, correctionID, record.ExpiresAt)
	}

	record.Status = CorrectionStatusExpired
	record.expiredAt = at

	excludedCount := len(record.Suppressed)
	for _, assertionID := range record.Suppressed {
		if s.excluded[assertionID] {
			continue
		}
		s.excluded[assertionID] = true
		s.exclusionOrder = append(s.exclusionOrder, assertionID)
	}

	key := scopeKey{userID: record.UserID, dimension: record.Dimension}
	if s.activeCorrection[key] == correctionID {
		delete(s.activeCorrection, key)
	}
	return excludedCount, nil
}

// RevokeCorrection revokes an active correction and lifts all suppression.
func (s *RecommendUserCorrectionSuppression) RevokeCorrection(correctionID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, exists := s.corrections[correctionID]
	if !exists {
		return fmt.Errorf("%w: %s", ErrCorrectionNotFound, correctionID)
	}
	if record.Status != CorrectionStatusActive {
		return fmt.Errorf("%w: %s has status %s", ErrCorrectionState, correctionID, record.Status)
	}

	record.Status = CorrectionStatusRevoked
	record.revokedAt = at

	key := scopeKey{userID: record.UserID, dimension: record.Dimension}
	if s.activeCorrection[key] == correctionID {
		delete(s.activeCorrection, key)
	}
	return nil
}

// PermanentExclusions returns the assertion IDs permanently excluded.
func (s *RecommendUserCorrectionSuppression) PermanentExclusions(userID, dimension string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exclusions := make([]string, 0)
	for _, assertionID := range s.exclusionOrder {
		assertion := s.assertions[assertionID]
		if assertion == nil {
			continue
		}
		if assertion.UserID == userID && assertion.Dimension == dimension {
			exclusions = append(exclusions, assertionID)
		}
	}
	return exclusions, nil
}

// CorrectionHistory returns the corrections of a user and dimension in order.
func (s *RecommendUserCorrectionSuppression) CorrectionHistory(userID, dimension string) ([]Correction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := scopeKey{userID: userID, dimension: dimension}
	history := make([]Correction, 0, len(s.history[key]))
	for _, correctionID := range s.history[key] {
		if record, exists := s.corrections[correctionID]; exists {
			history = append(history, cloneCorrection(record))
		}
	}
	return history, nil
}

// Assertions returns the assertions of a user and dimension in creation order.
func (s *RecommendUserCorrectionSuppression) Assertions(userID, dimension string) ([]Assertion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := scopeKey{userID: userID, dimension: dimension}
	assertions := make([]Assertion, 0, len(s.order[key]))
	for _, assertionID := range s.order[key] {
		if assertion, exists := s.assertions[assertionID]; exists {
			assertions = append(assertions, *assertion)
		}
	}
	sort.SliceStable(assertions, func(i, j int) bool {
		return assertions[i].CreatedAt.Before(assertions[j].CreatedAt)
	})
	return assertions, nil
}

// AssertionStatus returns the current state of one assertion.
func (s *RecommendUserCorrectionSuppression) AssertionStatus(assertionID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	assertion, exists := s.assertions[assertionID]
	if !exists {
		return "", fmt.Errorf("%w: %s", ErrAssertionNotFound, assertionID)
	}
	return assertion.Status, nil
}

// IsExcluded reports whether an assertion has been permanently excluded.
func (s *RecommendUserCorrectionSuppression) IsExcluded(assertionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.excluded[assertionID]
}
