package task

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotImplemented          = errors.New("success_expansion_eligibility: not implemented")
	ErrInvalidArgument         = errors.New("success_expansion_eligibility: invalid argument")
	ErrInvalidEligibilityInput = errors.New("success_expansion_eligibility: eligibility inputs must be between 0 and 1")
	ErrNoEligibility           = errors.New("success_expansion_eligibility: no eligibility evaluation exists")
	ErrNotEligible             = errors.New("success_expansion_eligibility: all three eligibility floors must be met")
	ErrInvalidQuantity         = errors.New("success_expansion_eligibility: recommendation quantity must be positive")
	ErrRecommendationExists    = errors.New("success_expansion_eligibility: an active recommendation already exists for the account and product")
	ErrRecommendationNotFound  = errors.New("success_expansion_eligibility: recommendation not found")
	ErrRecommendationExpired   = errors.New("success_expansion_eligibility: recommendation validity has expired")
	ErrInvalidStatus           = errors.New("success_expansion_eligibility: recommendation is not in a valid status for this operation")
	ErrAlreadyAccepted         = errors.New("success_expansion_eligibility: accepted recommendation has been converted to a quote")
)

const (
	UsageFloor                 = 0.60
	SeatUtilizationFloor       = 0.70
	FeatureAdoptionFloor       = 0.50
	RecommendationValidityDays = 14

	recommendationValidity = RecommendationValidityDays * 24 * time.Hour
	marginalBand           = 0.05
)

type RecommendationStatus string

const (
	RecommendationEvaluating    RecommendationStatus = "evaluating"
	RecommendationRecommendable RecommendationStatus = "recommendable"
	RecommendationAccepted      RecommendationStatus = "accepted"
	RecommendationRejected      RecommendationStatus = "rejected"
	RecommendationExpired       RecommendationStatus = "expired"
	RecommendationWithdrawn     RecommendationStatus = "withdrawn"
)

type EligibilityLevel string

const (
	EligibilityEligible   EligibilityLevel = "eligible"
	EligibilityMarginal   EligibilityLevel = "marginal"
	EligibilityIneligible EligibilityLevel = "ineligible"
)

type EligibilitySnapshot struct {
	Usage           float64
	SeatUtilization float64
	FeatureAdoption float64
	FrozenAt        time.Time
	Level           EligibilityLevel
}

type Recommendation struct {
	ID          string
	AccountID   string
	ProductID   string
	Quantity    int
	Status      RecommendationStatus
	Snapshot    EligibilitySnapshot
	CreatedAt   time.Time
	ExpiresAt   time.Time
	QuoteID     string
	WithdrawnAt time.Time
}

type Quote struct {
	ID               string
	RecommendationID string
	AccountID        string
	ProductID        string
	Quantity         int
	CreatedAt        time.Time
}

type accountProductKey struct {
	accountID string
	productID string
}

type SuccessExpansionEligibility struct {
	mu                    sync.RWMutex
	evaluations           map[accountProductKey]EligibilitySnapshot
	recommendations       map[string]*Recommendation
	active                map[accountProductKey]string
	quotes                map[string]Quote
	quoteByRecommendation map[string]Quote
	nextRecommendation    int
	nextQuote             int
}

func NewSuccessExpansionEligibility() *SuccessExpansionEligibility {
	return &SuccessExpansionEligibility{
		evaluations:           make(map[accountProductKey]EligibilitySnapshot),
		recommendations:       make(map[string]*Recommendation),
		active:                make(map[accountProductKey]string),
		quotes:                make(map[string]Quote),
		quoteByRecommendation: make(map[string]Quote),
	}
}

func accountProductKeyFor(accountID, productID string) accountProductKey {
	return accountProductKey{accountID: accountID, productID: productID}
}

func validateAccountProduct(accountID, productID string) error {
	if accountID == "" || productID == "" {
		return fmt.Errorf("%w: accountID and productID are required", ErrInvalidArgument)
	}
	return nil
}

func validateEligibilityInputs(usage, seatUtilization, featureAdoption float64) error {
	values := []struct {
		name  string
		value float64
	}{
		{name: "usage", value: usage},
		{name: "seatUtilization", value: seatUtilization},
		{name: "featureAdoption", value: featureAdoption},
	}
	for _, item := range values {
		if math.IsNaN(item.value) || math.IsInf(item.value, 0) || item.value < 0 || item.value > 1 {
			return fmt.Errorf("%w: %s must be between 0 and 1, got %v", ErrInvalidEligibilityInput, item.name, item.value)
		}
	}
	return nil
}

func isNearFloor(value, floor float64) bool {
	return value < floor && value >= floor-marginalBand
}

func classifyEligibility(usage, seatUtilization, featureAdoption float64) EligibilityLevel {
	if usage >= UsageFloor &&
		seatUtilization >= SeatUtilizationFloor &&
		featureAdoption >= FeatureAdoptionFloor {
		return EligibilityEligible
	}

	if isNearFloor(usage, UsageFloor) &&
		isNearFloor(seatUtilization, SeatUtilizationFloor) &&
		isNearFloor(featureAdoption, FeatureAdoptionFloor) {
		return EligibilityMarginal
	}

	return EligibilityIneligible
}

func buildEligibilitySnapshot(usage, seatUtilization, featureAdoption float64, now time.Time) EligibilitySnapshot {
	return EligibilitySnapshot{
		Usage:           usage,
		SeatUtilization: seatUtilization,
		FeatureAdoption: featureAdoption,
		FrozenAt:        now,
		Level:           classifyEligibility(usage, seatUtilization, featureAdoption),
	}
}

func isDueToExpire(expiresAt, now time.Time) bool {
	return !now.Before(expiresAt)
}

func (s *SuccessExpansionEligibility) removeActiveLocked(key accountProductKey, recommendationID string) {
	if currentID, exists := s.active[key]; exists && currentID == recommendationID {
		delete(s.active, key)
	}
}

func (s *SuccessExpansionEligibility) Evaluate(accountID, productID string, usage, seatUtilization, featureAdoption float64, now time.Time) (EligibilitySnapshot, error) {
	if err := validateAccountProduct(accountID, productID); err != nil {
		return EligibilitySnapshot{}, err
	}
	if err := validateEligibilityInputs(usage, seatUtilization, featureAdoption); err != nil {
		return EligibilitySnapshot{}, err
	}

	key := accountProductKeyFor(accountID, productID)
	snapshot := buildEligibilitySnapshot(usage, seatUtilization, featureAdoption, now)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.evaluations[key] = snapshot
	return snapshot, nil
}

func (s *SuccessExpansionEligibility) CreateRecommendation(accountID, productID string, quantity int, now time.Time) (string, error) {
	if err := validateAccountProduct(accountID, productID); err != nil {
		return "", err
	}
	if quantity <= 0 {
		return "", fmt.Errorf("%w: quantity must be greater than zero", ErrInvalidQuantity)
	}

	key := accountProductKeyFor(accountID, productID)
	s.mu.Lock()
	defer s.mu.Unlock()

	snapshot, exists := s.evaluations[key]
	if !exists {
		return "", fmt.Errorf("%w for account %q product %q", ErrNoEligibility, accountID, productID)
	}
	if snapshot.Level != EligibilityEligible {
		return "", fmt.Errorf("%w: latest snapshot level is %q", ErrNotEligible, snapshot.Level)
	}

	if activeID, exists := s.active[key]; exists {
		if active, found := s.recommendations[activeID]; found && active.Status == RecommendationRecommendable {
			return "", fmt.Errorf("%w: %s", ErrRecommendationExists, activeID)
		}
		delete(s.active, key)
	}

	for _, recommendation := range s.recommendations {
		if recommendation.AccountID == accountID &&
			recommendation.ProductID == productID &&
			recommendation.Status == RecommendationRecommendable {
			return "", fmt.Errorf("%w: %s", ErrRecommendationExists, recommendation.ID)
		}
	}

	s.nextRecommendation++
	recommendationID := fmt.Sprintf("REC-%010d", s.nextRecommendation)
	recommendation := &Recommendation{
		ID:        recommendationID,
		AccountID: accountID,
		ProductID: productID,
		Quantity:  quantity,
		Status:    RecommendationRecommendable,
		Snapshot:  snapshot,
		CreatedAt: now,
		ExpiresAt: now.Add(recommendationValidity),
	}

	s.recommendations[recommendationID] = recommendation
	s.active[key] = recommendationID
	return recommendationID, nil
}

func (s *SuccessExpansionEligibility) Accept(recommendationID string, now time.Time) (Quote, error) {
	if recommendationID == "" {
		return Quote{}, fmt.Errorf("%w: recommendationID is required", ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	recommendation, exists := s.recommendations[recommendationID]
	if !exists {
		return Quote{}, fmt.Errorf("%w: %s", ErrRecommendationNotFound, recommendationID)
	}

	switch recommendation.Status {
	case RecommendationAccepted:
		if quote, found := s.quoteByRecommendation[recommendationID]; found {
			return Quote{}, fmt.Errorf("%w: quote %s", ErrAlreadyAccepted, quote.ID)
		}
		return Quote{}, fmt.Errorf("%w: %s", ErrAlreadyAccepted, recommendationID)
	case RecommendationWithdrawn, RecommendationRejected, RecommendationEvaluating:
		return Quote{}, fmt.Errorf("%w: status is %q", ErrInvalidStatus, recommendation.Status)
	case RecommendationExpired:
		return Quote{}, fmt.Errorf("%w: %s", ErrRecommendationExpired, recommendationID)
	case RecommendationRecommendable:
		if isDueToExpire(recommendation.ExpiresAt, now) {
			recommendation.Status = RecommendationExpired
			s.removeActiveLocked(accountProductKeyFor(recommendation.AccountID, recommendation.ProductID), recommendationID)
			return Quote{}, fmt.Errorf("%w: %s", ErrRecommendationExpired, recommendationID)
		}
	default:
		return Quote{}, fmt.Errorf("%w: status is %q", ErrInvalidStatus, recommendation.Status)
	}

	s.nextQuote++
	quote := Quote{
		ID:               fmt.Sprintf("QUOTE-%010d", s.nextQuote),
		RecommendationID: recommendationID,
		AccountID:        recommendation.AccountID,
		ProductID:        recommendation.ProductID,
		Quantity:         recommendation.Quantity,
		CreatedAt:        now,
	}

	s.quotes[quote.ID] = quote
	s.quoteByRecommendation[recommendationID] = quote
	recommendation.Status = RecommendationAccepted
	recommendation.QuoteID = quote.ID
	s.removeActiveLocked(accountProductKeyFor(recommendation.AccountID, recommendation.ProductID), recommendationID)
	return quote, nil
}

func (s *SuccessExpansionEligibility) Withdraw(recommendationID string, now time.Time) error {
	if recommendationID == "" {
		return fmt.Errorf("%w: recommendationID is required", ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	recommendation, exists := s.recommendations[recommendationID]
	if !exists {
		return fmt.Errorf("%w: %s", ErrRecommendationNotFound, recommendationID)
	}

	switch recommendation.Status {
	case RecommendationAccepted:
		return fmt.Errorf("%w: recommendation %s has quote %s", ErrAlreadyAccepted, recommendationID, recommendation.QuoteID)
	case RecommendationRecommendable:
		recommendation.Status = RecommendationWithdrawn
		recommendation.WithdrawnAt = now
		s.removeActiveLocked(accountProductKeyFor(recommendation.AccountID, recommendation.ProductID), recommendationID)
		return nil
	case RecommendationWithdrawn:
		return fmt.Errorf("%w: recommendation %s is already withdrawn", ErrInvalidStatus, recommendationID)
	case RecommendationExpired:
		return fmt.Errorf("%w: recommendation %s is already expired", ErrInvalidStatus, recommendationID)
	case RecommendationRejected:
		return fmt.Errorf("%w: recommendation %s is already rejected", ErrInvalidStatus, recommendationID)
	default:
		return fmt.Errorf("%w: status is %q", ErrInvalidStatus, recommendation.Status)
	}
}

func (s *SuccessExpansionEligibility) ExpireEligibility(accountID, productID string, usage, seatUtilization, featureAdoption float64, now time.Time) ([]string, error) {
	if err := validateAccountProduct(accountID, productID); err != nil {
		return nil, err
	}
	if err := validateEligibilityInputs(usage, seatUtilization, featureAdoption); err != nil {
		return nil, err
	}

	key := accountProductKeyFor(accountID, productID)
	snapshot := buildEligibilitySnapshot(usage, seatUtilization, featureAdoption, now)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.evaluations[key] = snapshot

	if snapshot.Level == EligibilityEligible {
		return []string{}, nil
	}

	withdrawn := make([]string, 0)
	for _, recommendation := range s.recommendations {
		if recommendation.AccountID != accountID || recommendation.ProductID != productID {
			continue
		}
		if recommendation.Status != RecommendationRecommendable {
			continue
		}

		recommendation.Status = RecommendationWithdrawn
		recommendation.WithdrawnAt = now
		s.removeActiveLocked(key, recommendation.ID)
		withdrawn = append(withdrawn, recommendation.ID)
	}

	sort.Strings(withdrawn)
	return withdrawn, nil
}

func (s *SuccessExpansionEligibility) ExplainBasis(recommendationID string) (EligibilitySnapshot, error) {
	if recommendationID == "" {
		return EligibilitySnapshot{}, fmt.Errorf("%w: recommendationID is required", ErrInvalidArgument)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	recommendation, exists := s.recommendations[recommendationID]
	if !exists {
		return EligibilitySnapshot{}, fmt.Errorf("%w: %s", ErrRecommendationNotFound, recommendationID)
	}
	return recommendation.Snapshot, nil
}

func (s *SuccessExpansionEligibility) RecommendationStatus(recommendationID string) (RecommendationStatus, error) {
	if recommendationID == "" {
		return "", fmt.Errorf("%w: recommendationID is required", ErrInvalidArgument)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	recommendation, exists := s.recommendations[recommendationID]
	if !exists {
		return "", fmt.Errorf("%w: %s", ErrRecommendationNotFound, recommendationID)
	}
	return recommendation.Status, nil
}

func (s *SuccessExpansionEligibility) ActiveRecommendation(accountID, productID string) (string, bool) {
	if accountID == "" || productID == "" {
		return "", false
	}

	key := accountProductKeyFor(accountID, productID)
	s.mu.RLock()
	defer s.mu.RUnlock()

	recommendationID, exists := s.active[key]
	if !exists {
		return "", false
	}
	recommendation, found := s.recommendations[recommendationID]
	if !found || recommendation.Status != RecommendationRecommendable {
		return "", false
	}
	return recommendationID, true
}

func (s *SuccessExpansionEligibility) QuoteFor(recommendationID string) (Quote, bool) {
	if recommendationID == "" {
		return Quote{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	quote, exists := s.quoteByRecommendation[recommendationID]
	return quote, exists
}

func (s *SuccessExpansionEligibility) ExpireDue(now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	expired := make([]string, 0)
	for _, recommendation := range s.recommendations {
		if recommendation.Status != RecommendationRecommendable {
			continue
		}
		if !isDueToExpire(recommendation.ExpiresAt, now) {
			continue
		}

		recommendation.Status = RecommendationExpired
		s.removeActiveLocked(accountProductKeyFor(recommendation.AccountID, recommendation.ProductID), recommendation.ID)
		expired = append(expired, recommendation.ID)
	}

	sort.Strings(expired)
	return expired, nil
}

func (s *SuccessExpansionEligibility) RecommendationInfo(recommendationID string) (Recommendation, error) {
	if recommendationID == "" {
		return Recommendation{}, fmt.Errorf("%w: recommendationID is required", ErrInvalidArgument)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	recommendation, exists := s.recommendations[recommendationID]
	if !exists {
		return Recommendation{}, fmt.Errorf("%w: %s", ErrRecommendationNotFound, recommendationID)
	}
	return *recommendation, nil
}

func (s *SuccessExpansionEligibility) EligibilityFor(accountID, productID string) (EligibilitySnapshot, error) {
	if err := validateAccountProduct(accountID, productID); err != nil {
		return EligibilitySnapshot{}, err
	}

	key := accountProductKeyFor(accountID, productID)
	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshot, exists := s.evaluations[key]
	if !exists {
		return EligibilitySnapshot{}, fmt.Errorf("%w for account %q product %q", ErrNoEligibility, accountID, productID)
	}
	return snapshot, nil
}
