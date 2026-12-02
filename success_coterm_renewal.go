package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSubscription    = errors.New("invalid subscription")
	ErrSubscriptionExists     = errors.New("subscription already registered")
	ErrSubscriptionNotFound   = errors.New("subscription not found")
	ErrInvalidOrder           = errors.New("invalid coterm order")
	ErrOrderExists            = errors.New("coterm order already exists")
	ErrOrderNotFound          = errors.New("coterm order not found")
	ErrCustomerMismatch       = errors.New("subscription belongs to another customer")
	ErrNotIndependent         = errors.New("subscription is not independent")
	ErrCommonEndTooEarly      = errors.New("common end date earlier than a subscription expiry")
	ErrTooManySubscriptions   = errors.New("subscription limit reached")
	ErrNoSubscriptions        = errors.New("order has no subscriptions")
	ErrOrderState             = errors.New("coterm order state conflict")
	ErrAlreadyEffective       = errors.New("coterm order already effective")
	ErrSubscriptionNotInOrder = errors.New("subscription not in coterm order")
	ErrSubscriptionMerged     = errors.New("subscription already in another order")
	ErrInvalidRefund          = errors.New("invalid subscription refund")
	ErrBadSnapshot            = errors.New("malformed coterm snapshot")
)

// Order states.
const (
	OrderStateDraft          = "draft"
	OrderStatePendingConfirm = "pending_confirm"
	OrderStateConfirmed      = "confirmed"
	OrderStateEffective      = "effective"
	OrderStateWithdrawn      = "withdrawn"
)

// Subscription states.
const (
	SubscriptionStateIndependent = "independent"
	SubscriptionStateMerged      = "merged"
	SubscriptionStateTerminated  = "terminated"
)

// CotermConfig carries the merge limit and the billing currency.
type CotermConfig struct {
	MaxSubscriptions int
	Currency         string
}

// Subscription is one customer subscription with its own expiry date.
type Subscription struct {
	SubscriptionID  string
	Customer        string
	Product         string
	ExpiresAt       time.Time
	DailyPriceCents int64
	State           string
	Version         int
}

// BreakdownItem is one prorated subscription inside a coterm order.
type BreakdownItem struct {
	SubscriptionID  string
	Product         string
	RemainingDays   int
	DailyPriceCents int64
	ProratedCents   int64
}

// CotermOrder is one merged renewal order.
type CotermOrder struct {
	OrderID         string
	Customer        string
	CommonEnd       time.Time
	State           string
	SubscriptionIDs []string
	ExcludedIDs     []string
	Items           []BreakdownItem
	TotalCents      int64
	Version         int
	EffectiveAt     time.Time
	WithdrawnAt     time.Time
}

// ProrationQuote is the frozen amount breakdown of one coterm order.
type ProrationQuote struct {
	OrderID    string
	Currency   string
	TotalCents int64
	Items      []BreakdownItem
}

// SuccessCotermRenewal owns subscriptions, coterm orders and proration quotes.
type SuccessCotermRenewal struct {
	cfg CotermConfig
	now time.Time
}

// NewSuccessCotermRenewal builds an empty coterm renewal service.
func NewSuccessCotermRenewal(cfg CotermConfig) *SuccessCotermRenewal {
	return &SuccessCotermRenewal{cfg: cfg}
}

// Config returns the merge limit and currency the service was built with.
func (s *SuccessCotermRenewal) Config() CotermConfig {
	return s.cfg
}

// SetNow sets the business clock used for remaining-day proration.
func (s *SuccessCotermRenewal) SetNow(now time.Time) {
	s.now = now
}

// RegisterSubscription records one independent subscription.
func (s *SuccessCotermRenewal) RegisterSubscription(sub Subscription) (Subscription, error) {
	return Subscription{}, errNotImplemented
}

// Draft creates a coterm order with its initial subscription set.
func (s *SuccessCotermRenewal) Draft(orderID, customer string, commonEnd time.Time, subscriptionIDs []string) (CotermOrder, error) {
	return CotermOrder{}, errNotImplemented
}

// AddSubscription adds one independent subscription to a draft order.
func (s *SuccessCotermRenewal) AddSubscription(orderID, subscriptionID string) (CotermOrder, error) {
	return CotermOrder{}, errNotImplemented
}

// ExcludeSubscription keeps one subscription independent and out of proration.
func (s *SuccessCotermRenewal) ExcludeSubscription(orderID, subscriptionID string) (CotermOrder, error) {
	return CotermOrder{}, errNotImplemented
}

// QuoteProration computes the per-day proration quote of a coterm order.
func (s *SuccessCotermRenewal) QuoteProration(orderID string) (ProrationQuote, error) {
	return ProrationQuote{}, errNotImplemented
}

// Confirm freezes the subscription set and quote of a coterm order.
func (s *SuccessCotermRenewal) Confirm(orderID string) (CotermOrder, error) {
	return CotermOrder{}, errNotImplemented
}

// Withdraw withdraws a whole coterm order before it takes effect.
func (s *SuccessCotermRenewal) Withdraw(orderID string) (CotermOrder, error) {
	return CotermOrder{}, errNotImplemented
}

// Activate makes a confirmed coterm order effective and terminates subscriptions.
func (s *SuccessCotermRenewal) Activate(orderID string) (CotermOrder, error) {
	return CotermOrder{}, errNotImplemented
}

// ExplainBreakdown lists the remaining days and amount of every merged subscription.
func (s *SuccessCotermRenewal) ExplainBreakdown(orderID string) ([]BreakdownItem, error) {
	return nil, errNotImplemented
}

// Order returns a copy of one coterm order.
func (s *SuccessCotermRenewal) Order(orderID string) (CotermOrder, bool) {
	return CotermOrder{}, false
}

// Subscription returns a copy of one subscription.
func (s *SuccessCotermRenewal) Subscription(subscriptionID string) (Subscription, bool) {
	return Subscription{}, false
}

// UpgradeSubscription changes a subscription price and expiry before proration.
func (s *SuccessCotermRenewal) UpgradeSubscription(subscriptionID string, dailyPriceCents int64, expiresAt time.Time) (Subscription, error) {
	return Subscription{}, errNotImplemented
}

// RefundSubscription removes a refunded subscription from its coterm order.
func (s *SuccessCotermRenewal) RefundSubscription(subscriptionID, refundID string) (Subscription, error) {
	return Subscription{}, errNotImplemented
}

// MoveCustomer moves a subscription to another customer account.
func (s *SuccessCotermRenewal) MoveCustomer(subscriptionID, newCustomer string) (Subscription, error) {
	return Subscription{}, errNotImplemented
}

// Snapshot serialises subscriptions, coterm orders and proration quotes.
func (s *SuccessCotermRenewal) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (s *SuccessCotermRenewal) Restore(data []byte) error {
	return errNotImplemented
}
