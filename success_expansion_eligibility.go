package task

import (
	"errors"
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

type SuccessExpansionEligibility struct {
	evaluations     map[string]EligibilitySnapshot
	recommendations map[string]*Recommendation
	active          map[string]string
	quotes          map[string]Quote
	sequence        int
}

func NewSuccessExpansionEligibility() *SuccessExpansionEligibility {
	return &SuccessExpansionEligibility{
		evaluations:     make(map[string]EligibilitySnapshot),
		recommendations: make(map[string]*Recommendation),
		active:          make(map[string]string),
		quotes:          make(map[string]Quote),
	}
}

func (s *SuccessExpansionEligibility) Evaluate(accountID, productID string, usage, seatUtilization, featureAdoption float64, now time.Time) (EligibilitySnapshot, error) {
	return EligibilitySnapshot{}, ErrNotImplemented
}

func (s *SuccessExpansionEligibility) CreateRecommendation(accountID, productID string, quantity int, now time.Time) (string, error) {
	return "", ErrNotImplemented
}

func (s *SuccessExpansionEligibility) Accept(recommendationID string, now time.Time) (Quote, error) {
	return Quote{}, ErrNotImplemented
}

func (s *SuccessExpansionEligibility) Withdraw(recommendationID string, now time.Time) error {
	return ErrNotImplemented
}

func (s *SuccessExpansionEligibility) ExpireEligibility(accountID, productID string, usage, seatUtilization, featureAdoption float64, now time.Time) ([]string, error) {
	return nil, ErrNotImplemented
}

func (s *SuccessExpansionEligibility) ExplainBasis(recommendationID string) (EligibilitySnapshot, error) {
	return EligibilitySnapshot{}, ErrNotImplemented
}

func (s *SuccessExpansionEligibility) RecommendationStatus(recommendationID string) (RecommendationStatus, error) {
	return "", ErrNotImplemented
}

func (s *SuccessExpansionEligibility) ActiveRecommendation(accountID, productID string) (string, bool) {
	return "", false
}

func (s *SuccessExpansionEligibility) QuoteFor(recommendationID string) (Quote, bool) {
	return Quote{}, false
}

func (s *SuccessExpansionEligibility) ExpireDue(now time.Time) ([]string, error) {
	return nil, ErrNotImplemented
}

func (s *SuccessExpansionEligibility) RecommendationInfo(recommendationID string) (Recommendation, error) {
	return Recommendation{}, ErrNotImplemented
}

func (s *SuccessExpansionEligibility) EligibilityFor(accountID, productID string) (EligibilitySnapshot, error) {
	return EligibilitySnapshot{}, ErrNotImplemented
}
