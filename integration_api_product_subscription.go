package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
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
	ErrCredentialExpired     = errors.New("credential expired")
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
	RetiredAt   time.Time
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
	RejectedAt     time.Time
	RejectReason   string
	IssuedAt       time.Time
	UnsubscribedAt time.Time
}

// Credential is the consumer credential issued for an approved subscription.
type Credential struct {
	ID             string
	SubscriptionID string
	State          string
	IssuedAt       time.Time
	ExpiresAt      time.Time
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
//
// Every state transition and call check is serialized by mu. This makes
// Unsubscribe (stop new calls first, then reclaim the credential) linearizable
// with concurrent CheckCall invocations: once the reclaim commits, no later
// call judgment can observe the credential as valid.
type IntegrationApiProductSubscription struct {
	mu sync.Mutex

	plans         map[string]Plan
	versions      map[string]ProductVersion
	subscriptions map[string]Subscription
	credentials   map[string]Credential
	changes       map[string]PlanChange
	history       map[string][]string

	credentialBySubscription map[string]string

	subSeq  int
	credSeq int
}

func versionKey(productID, version string) string {
	return productID + "\x00" + version
}

func historyKey(appID, productID string) string {
	return appID + "\x00" + productID
}

// NewIntegrationApiProductSubscription returns an empty subscription ledger.
func NewIntegrationApiProductSubscription() *IntegrationApiProductSubscription {
	return &IntegrationApiProductSubscription{
		plans:                    make(map[string]Plan),
		versions:                 make(map[string]ProductVersion),
		subscriptions:            make(map[string]Subscription),
		credentials:              make(map[string]Credential),
		changes:                  make(map[string]PlanChange),
		history:                  make(map[string][]string),
		credentialBySubscription: make(map[string]string),
	}
}

func activeSubscriptionState(state string) bool {
	switch state {
	case SubscriptionPending, SubscriptionApproved, SubscriptionIssued:
		return true
	default:
		return false
	}
}

// activeSubscriptionIDLocked returns the ledger ID of the single live
// subscription for an app/product, if one exists. The caller holds mu.
func (s *IntegrationApiProductSubscription) activeSubscriptionIDLocked(appID, productID string) string {
	for _, id := range s.history[historyKey(appID, productID)] {
		if subscription, ok := s.subscriptions[id]; ok && activeSubscriptionState(subscription.State) {
			return id
		}
	}
	return ""
}

// RegisterPlan registers a rate plan with a positive quota and a unique ID.
func (s *IntegrationApiProductSubscription) RegisterPlan(planID string, quotaPerPeriod int) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if planID == "" {
		return Plan{}, fmt.Errorf("%w: plan id must not be empty", ErrInvalidInput)
	}
	if quotaPerPeriod <= 0 {
		return Plan{}, fmt.Errorf("%w: quota for plan %q must be positive, got %d", ErrInvalidInput, planID, quotaPerPeriod)
	}
	if _, exists := s.plans[planID]; exists {
		return Plan{}, fmt.Errorf("%w: %q", ErrDuplicatePlan, planID)
	}

	plan := Plan{ID: planID, QuotaPerPeriod: quotaPerPeriod}
	s.plans[planID] = plan
	return plan, nil
}

// PublishProductVersion publishes an active version of an API product.
func (s *IntegrationApiProductSubscription) PublishProductVersion(productID, version string, at time.Time) (ProductVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if productID == "" || version == "" {
		return ProductVersion{}, fmt.Errorf("%w: product id and version must not be empty", ErrInvalidInput)
	}
	key := versionKey(productID, version)
	if _, exists := s.versions[key]; exists {
		return ProductVersion{}, fmt.Errorf("%w: %s/%s", ErrDuplicateVersion, productID, version)
	}

	published := ProductVersion{
		ProductID:   productID,
		Version:     version,
		State:       VersionActive,
		PublishedAt: at,
	}
	s.versions[key] = published
	return published, nil
}

// RetireProductVersion retires a previously published product version so it can
// no longer be referenced by new subscriptions or used to issue credentials.
func (s *IntegrationApiProductSubscription) RetireProductVersion(productID, version string, at time.Time) (ProductVersion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := versionKey(productID, version)
	published, ok := s.versions[key]
	if !ok {
		return ProductVersion{}, fmt.Errorf("%w: version %s/%s", ErrNotFound, productID, version)
	}
	if published.State == VersionRetired {
		return ProductVersion{}, fmt.Errorf("%w: version %s/%s is already retired", ErrInvalidState, productID, version)
	}

	published.State = VersionRetired
	published.RetiredAt = at
	s.versions[key] = published
	return published, nil
}

// ApplySubscription creates a pending subscription bound to an active product
// version and a registered plan for a legal billing period. A repeated
// application for the same app/product while a live subscription exists is
// handled as the existing record: no second pending entry and no plan or
// period change.
func (s *IntegrationApiProductSubscription) ApplySubscription(appID, productID, version, planID string, periodStart, periodEnd time.Time) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if appID == "" || productID == "" || version == "" || planID == "" {
		return Subscription{}, fmt.Errorf("%w: app, product, version and plan are required", ErrInvalidInput)
	}
	if !periodEnd.After(periodStart) {
		return Subscription{}, fmt.Errorf("%w: billing period end must be after start", ErrInvalidInput)
	}

	if existingID := s.activeSubscriptionIDLocked(appID, productID); existingID != "" {
		return s.subscriptions[existingID], nil
	}

	if _, ok := s.plans[planID]; !ok {
		return Subscription{}, fmt.Errorf("%w: rate plan %q is not registered", ErrNotFound, planID)
	}
	published, ok := s.versions[versionKey(productID, version)]
	if !ok || published.State != VersionActive {
		return Subscription{}, fmt.Errorf("%w: %s/%s", ErrVersionInactive, productID, version)
	}

	s.subSeq++
	subscription := Subscription{
		ID:          fmt.Sprintf("SUB-%06d", s.subSeq),
		AppID:       appID,
		ProductID:   productID,
		Version:     version,
		PlanID:      planID,
		State:       SubscriptionPending,
		PeriodStart: periodStart,
		PeriodEnd:   periodEnd,
		CreatedAt:   time.Now().UTC(),
	}
	s.subscriptions[subscription.ID] = subscription
	historyKey := historyKey(appID, productID)
	s.history[historyKey] = append(s.history[historyKey], subscription.ID)
	return subscription, nil
}

// ApproveSubscription approves a pending subscription and records the approval
// time. Only pending subscriptions can be approved.
func (s *IntegrationApiProductSubscription) ApproveSubscription(subscriptionID string, at time.Time) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subscription, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Subscription{}, fmt.Errorf("%w: subscription %s", ErrNotFound, subscriptionID)
	}
	if subscription.State != SubscriptionPending {
		return Subscription{}, fmt.Errorf("%w: subscription %s is %s; only pending subscriptions can be approved", ErrInvalidState, subscriptionID, subscription.State)
	}

	subscription.State = SubscriptionApproved
	subscription.ApprovedAt = at
	s.subscriptions[subscriptionID] = subscription
	return subscription, nil
}

// RejectSubscription rejects a pending subscription and keeps the rejection
// reason and time on the record. Approved subscriptions cannot be re-judged.
func (s *IntegrationApiProductSubscription) RejectSubscription(subscriptionID, reason string, at time.Time) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subscription, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Subscription{}, fmt.Errorf("%w: subscription %s", ErrNotFound, subscriptionID)
	}
	if strings.TrimSpace(reason) == "" {
		return Subscription{}, fmt.Errorf("%w: rejection reason must be recorded", ErrInvalidInput)
	}
	if subscription.State != SubscriptionPending {
		return Subscription{}, fmt.Errorf("%w: subscription %s is %s; only pending subscriptions can be rejected", ErrInvalidState, subscriptionID, subscription.State)
	}

	subscription.State = SubscriptionRejected
	subscription.RejectReason = reason
	subscription.RejectedAt = at
	s.subscriptions[subscriptionID] = subscription
	return subscription, nil
}

// IssueCredential issues the single consumer credential of an approved
// subscription. Issuance re-validates that the product version is still active:
// retiring the version after approval blocks issuance while leaving the
// approval in place. The credential validity window follows the billing period.
func (s *IntegrationApiProductSubscription) IssueCredential(subscriptionID string, at time.Time) (Credential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subscription, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Credential{}, fmt.Errorf("%w: subscription %s", ErrNotFound, subscriptionID)
	}
	if credentialID, exists := s.credentialBySubscription[subscriptionID]; exists {
		return Credential{}, fmt.Errorf("%w: subscription %s already has credential %s", ErrAlreadyIssued, subscriptionID, credentialID)
	}

	switch subscription.State {
	case SubscriptionPending:
		return Credential{}, fmt.Errorf("%w: subscription %s is still pending approval", ErrNotApproved, subscriptionID)
	case SubscriptionRejected:
		return Credential{}, fmt.Errorf("%w: subscription %s was rejected", ErrNotApproved, subscriptionID)
	case SubscriptionUnsubscribed:
		return Credential{}, fmt.Errorf("%w: subscription %s was unsubscribed", ErrSubscriptionInactive, subscriptionID)
	case SubscriptionIssued:
		return Credential{}, fmt.Errorf("%w: subscription %s already issued its credential", ErrAlreadyIssued, subscriptionID)
	case SubscriptionApproved:
		published, ok := s.versions[versionKey(subscription.ProductID, subscription.Version)]
		if !ok || published.State != VersionActive {
			return Credential{}, fmt.Errorf("%w: version %s/%s of subscription %s is no longer active", ErrVersionInactive, subscription.ProductID, subscription.Version, subscriptionID)
		}
	default:
		return Credential{}, fmt.Errorf("%w: subscription %s in state %s cannot issue credentials", ErrInvalidState, subscriptionID, subscription.State)
	}

	s.credSeq++
	credential := Credential{
		ID:             fmt.Sprintf("CRED-%06d", s.credSeq),
		SubscriptionID: subscriptionID,
		State:          CredentialValid,
		IssuedAt:       at,
		ExpiresAt:      subscription.PeriodEnd,
	}
	s.credentials[credential.ID] = credential
	s.credentialBySubscription[subscriptionID] = credential.ID

	subscription.State = SubscriptionIssued
	subscription.IssuedAt = at
	s.subscriptions[subscriptionID] = subscription
	return credential, nil
}

// ChangePlan schedules a rate-plan switch at the end of the current billing
// period. The plan and quota in force inside the current period stay unchanged,
// so a downgrade never cuts the quota already approved for the running period.
func (s *IntegrationApiProductSubscription) ChangePlan(subscriptionID, planID string) (PlanChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subscription, ok := s.subscriptions[subscriptionID]
	if !ok {
		return PlanChange{}, fmt.Errorf("%w: subscription %s", ErrNotFound, subscriptionID)
	}
	if _, ok := s.plans[planID]; !ok {
		return PlanChange{}, fmt.Errorf("%w: rate plan %q is not registered", ErrNotFound, planID)
	}
	if !activeSubscriptionState(subscription.State) {
		return PlanChange{}, fmt.Errorf("%w: cannot change plan for subscription %s in state %s", ErrInvalidState, subscriptionID, subscription.State)
	}

	change := PlanChange{
		SubscriptionID: subscriptionID,
		FromPlan:       subscription.PlanID,
		ToPlan:         planID,
		EffectiveAt:    subscription.PeriodEnd,
	}
	s.changes[subscriptionID] = change
	return change, nil
}

// Unsubscribe stops new calls for a subscription and reclaims its credential.
// The subscription is closed first and the credential revoked second inside the
// same critical section, so the reclaim is committed before any subsequent
// call judgment. No new credential can be issued after unsubscribe.
func (s *IntegrationApiProductSubscription) Unsubscribe(subscriptionID string, at time.Time) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subscription, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Subscription{}, fmt.Errorf("%w: subscription %s", ErrNotFound, subscriptionID)
	}
	if subscription.State == SubscriptionUnsubscribed {
		return Subscription{}, fmt.Errorf("%w: subscription %s is already unsubscribed", ErrInvalidState, subscriptionID)
	}
	if subscription.State == SubscriptionRejected {
		return Subscription{}, fmt.Errorf("%w: subscription %s was rejected and cannot be unsubscribed", ErrInvalidState, subscriptionID)
	}

	// Step 1 (ordering constraint): stop new calls by closing the subscription.
	subscription.State = SubscriptionUnsubscribed
	subscription.UnsubscribedAt = at
	s.subscriptions[subscriptionID] = subscription

	// Step 2: reclaim the credential bound to the subscription.
	if credentialID, exists := s.credentialBySubscription[subscriptionID]; exists {
		credential := s.credentials[credentialID]
		if credential.State != CredentialRevoked {
			credential.State = CredentialRevoked
			credential.RevokedAt = at
			s.credentials[credentialID] = credential
		}
	}

	return subscription, nil
}

// SubscriptionState returns one subscription record.
func (s *IntegrationApiProductSubscription) SubscriptionState(subscriptionID string) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	subscription, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Subscription{}, fmt.Errorf("%w: subscription %s", ErrNotFound, subscriptionID)
	}
	return subscription, nil
}

// CredentialState returns one credential record, including its validity window.
func (s *IntegrationApiProductSubscription) CredentialState(credentialID string) (Credential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	credential, ok := s.credentials[credentialID]
	if !ok {
		return Credential{}, fmt.Errorf("%w: credential %s", ErrNotFound, credentialID)
	}
	return credential, nil
}

// CheckCall decides whether a credential may call at the given time. The
// judgment is made at call time. Credential-side failures surface as
// ErrCredentialRevoked or ErrCredentialExpired; subscription-side failures
// surface as ErrSubscriptionInactive, distinguishing a key problem from a
// subscription problem.
func (s *IntegrationApiProductSubscription) CheckCall(credentialID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	credential, ok := s.credentials[credentialID]
	if !ok {
		return fmt.Errorf("%w: credential %s", ErrNotFound, credentialID)
	}
	subscription, ok := s.subscriptions[credential.SubscriptionID]
	if !ok {
		return fmt.Errorf("%w: subscription %s for credential %s", ErrNotFound, credential.SubscriptionID, credentialID)
	}

	// Credential state first: revocation is immediate and absolute.
	if credential.State == CredentialRevoked {
		return fmt.Errorf("%w: credential %s was revoked at %s", ErrCredentialRevoked, credentialID, credential.RevokedAt)
	}
	if credential.State != CredentialValid {
		return fmt.Errorf("%w: credential %s is in state %s", ErrCredentialRevoked, credentialID, credential.State)
	}

	// Credential validity follows the billing period, half-open [PeriodStart, PeriodEnd).
	if at.Before(subscription.PeriodStart) || !at.Before(subscription.PeriodEnd) {
		return fmt.Errorf("%w: credential %s valid from %s until %s, call at %s", ErrCredentialExpired, credentialID, subscription.PeriodStart, subscription.PeriodEnd, at)
	}

	// The subscription must be in issued state.
	if subscription.State != SubscriptionIssued {
		return fmt.Errorf("%w: subscription %s is in state %s", ErrSubscriptionInactive, subscription.ID, subscription.State)
	}

	return nil
}

// activePlanLocked returns the plan ID in force at at. A scheduled change
// switches exactly at the period-end boundary; earlier times keep the original
// plan. The caller holds mu.
func (s *IntegrationApiProductSubscription) activePlanLocked(subscriptionID string, at time.Time) (string, error) {
	subscription, ok := s.subscriptions[subscriptionID]
	if !ok {
		return "", fmt.Errorf("%w: subscription %s", ErrNotFound, subscriptionID)
	}
	if change, ok := s.changes[subscriptionID]; ok && !at.Before(change.EffectiveAt) {
		return change.ToPlan, nil
	}
	return subscription.PlanID, nil
}

// ActivePlan returns the plan in force at the given time.
func (s *IntegrationApiProductSubscription) ActivePlan(subscriptionID string, at time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activePlanLocked(subscriptionID, at)
}

// QuotaAt returns the quota of the plan in force at the given time.
func (s *IntegrationApiProductSubscription) QuotaAt(subscriptionID string, at time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	planID, err := s.activePlanLocked(subscriptionID, at)
	if err != nil {
		return 0, err
	}
	plan, ok := s.plans[planID]
	if !ok {
		return 0, fmt.Errorf("%w: rate plan %q", ErrNotFound, planID)
	}
	return plan.QuotaPerPeriod, nil
}

// History returns all subscriptions of an app and product in append order.
// Records are never deleted or overwritten: each (re)application adds a new
// ledger entry, while the approval, credential and reclaim states of older
// records remain queryable.
func (s *IntegrationApiProductSubscription) History(appID, productID string) []Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()

	ids := s.history[historyKey(appID, productID)]
	if len(ids) == 0 {
		return nil
	}
	history := make([]Subscription, 0, len(ids))
	for _, id := range ids {
		if subscription, ok := s.subscriptions[id]; ok {
			history = append(history, subscription)
		}
	}
	return history
}
