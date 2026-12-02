package task

import (
	"errors"
	"time"
)

var (
	ErrNotImplemented        = errors.New("not implemented")
	ErrNotFound              = errors.New("not found")
	ErrDuplicatePlan         = errors.New("duplicate plan")
	ErrDuplicateVersion      = errors.New("duplicate product version")
	ErrInvalidInput          = errors.New("invalid input")
	ErrInvalidState          = errors.New("invalid state")
	ErrVersionInactive       = errors.New("product version is not active")
	ErrNotApproved           = errors.New("subscription is not approved")
	ErrAlreadyIssued         = errors.New("credential already issued")
	ErrSubscriptionInactive  = errors.New("subscription is not active")
	ErrCredentialRevoked     = errors.New("credential revoked")
	ErrDuplicateSubscription = errors.New("active subscription already exists")
)

const (
	SubscriptionDraft        = "draft"
	SubscriptionPending      = "pending"
	SubscriptionApproved     = "approved"
	SubscriptionIssued       = "issued"
	SubscriptionUnsubscribed = "unsubscribed"
	SubscriptionRejected     = "rejected"

	CredentialPending = "pending"
	CredentialValid   = "valid"
	CredentialRevoked = "revoked"

	VersionActive  = "active"
	VersionRetired = "retired"
)

// Plan is a rate plan with a per-period quota.
type Plan struct {
	ID             string
	QuotaPerPeriod int
}

// ProductVersion is a published API product version.
type ProductVersion struct {
	ProductID   string
	Version     string
	State       string
	PublishedAt time.Time
}

// Subscription binds an app to one product version and plan for a billing period.
type Subscription struct {
	ID             string
	AppID          string
	ProductID      string
	Version        string
	PlanID         string
	State          string
	PeriodStart    time.Time
	PeriodEnd      time.Time
	CreatedAt      time.Time
	ApprovedAt     time.Time
	IssuedAt       time.Time
	UnsubscribedAt time.Time
}

// Credential is the consumer credential issued for an approved subscription.
type Credential struct {
	ID             string
	SubscriptionID string
	State          string
	IssuedAt       time.Time
	RevokedAt      time.Time
}

// PlanChange records a plan switch scheduled for the end of the current period.
type PlanChange struct {
	SubscriptionID string
	FromPlan       string
	ToPlan         string
	EffectiveAt    time.Time
}

// IntegrationApiProductSubscription coordinates product subscriptions and credentials.
type IntegrationApiProductSubscription struct {
	plans         map[string]Plan
	versions      map[string]ProductVersion
	subscriptions map[string]Subscription
	credentials   map[string]Credential
	changes       map[string]PlanChange
	history       map[string][]string
	subSeq        int
	credSeq       int
}

// NewIntegrationApiProductSubscription returns an empty subscription ledger.
func NewIntegrationApiProductSubscription() *IntegrationApiProductSubscription {
	return &IntegrationApiProductSubscription{
		plans:         make(map[string]Plan),
		versions:      make(map[string]ProductVersion),
		subscriptions: make(map[string]Subscription),
		credentials:   make(map[string]Credential),
		changes:       make(map[string]PlanChange),
		history:       make(map[string][]string),
	}
}

// RegisterPlan registers a rate plan with a positive quota.
func (s *IntegrationApiProductSubscription) RegisterPlan(planID string, quotaPerPeriod int) (Plan, error) {
	return Plan{}, ErrNotImplemented
}

// PublishProductVersion publishes an active version of an API product.
func (s *IntegrationApiProductSubscription) PublishProductVersion(productID, version string, at time.Time) (ProductVersion, error) {
	return ProductVersion{}, ErrNotImplemented
}

// RetireProductVersion retires a previously published product version.
func (s *IntegrationApiProductSubscription) RetireProductVersion(productID, version string, at time.Time) (ProductVersion, error) {
	return ProductVersion{}, ErrNotImplemented
}

// ApplySubscription creates a pending subscription for an active product version.
func (s *IntegrationApiProductSubscription) ApplySubscription(appID, productID, version, planID string, periodStart, periodEnd time.Time) (Subscription, error) {
	return Subscription{}, ErrNotImplemented
}

// ApproveSubscription approves a pending subscription.
func (s *IntegrationApiProductSubscription) ApproveSubscription(subscriptionID string, at time.Time) (Subscription, error) {
	return Subscription{}, ErrNotImplemented
}

// RejectSubscription rejects a pending subscription.
func (s *IntegrationApiProductSubscription) RejectSubscription(subscriptionID, reason string, at time.Time) (Subscription, error) {
	return Subscription{}, ErrNotImplemented
}

// IssueCredential issues the single credential of an approved subscription.
func (s *IntegrationApiProductSubscription) IssueCredential(subscriptionID string, at time.Time) (Credential, error) {
	return Credential{}, ErrNotImplemented
}

// ChangePlan schedules a plan change at the end of the current billing period.
func (s *IntegrationApiProductSubscription) ChangePlan(subscriptionID, planID string) (PlanChange, error) {
	return PlanChange{}, ErrNotImplemented
}

// Unsubscribe stops new calls and revokes the active credential.
func (s *IntegrationApiProductSubscription) Unsubscribe(subscriptionID string, at time.Time) (Subscription, error) {
	return Subscription{}, ErrNotImplemented
}

// SubscriptionState returns one subscription.
func (s *IntegrationApiProductSubscription) SubscriptionState(subscriptionID string) (Subscription, error) {
	return Subscription{}, ErrNotImplemented
}

// CredentialState returns one credential.
func (s *IntegrationApiProductSubscription) CredentialState(credentialID string) (Credential, error) {
	return Credential{}, ErrNotImplemented
}

// CheckCall decides whether a credential may call at the given time.
func (s *IntegrationApiProductSubscription) CheckCall(credentialID string, at time.Time) error {
	return ErrNotImplemented
}

// ActivePlan returns the plan in force at the given time.
func (s *IntegrationApiProductSubscription) ActivePlan(subscriptionID string, at time.Time) (string, error) {
	return "", ErrNotImplemented
}

// QuotaAt returns the quota in force at the given time.
func (s *IntegrationApiProductSubscription) QuotaAt(subscriptionID string, at time.Time) (int, error) {
	return 0, ErrNotImplemented
}

// History returns all subscriptions of an app and product in append order.
func (s *IntegrationApiProductSubscription) History(appID, productID string) []Subscription {
	return nil
}
