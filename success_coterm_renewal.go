package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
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
	mu            sync.RWMutex
	cfg           CotermConfig
	now           time.Time
	subscriptions map[string]Subscription
	orders        map[string]CotermOrder
	quotes        map[string]ProrationQuote
	owners        map[string]string
	refunds       map[string]string
}

// NewSuccessCotermRenewal builds an empty coterm renewal service.
func NewSuccessCotermRenewal(cfg CotermConfig) *SuccessCotermRenewal {
	return &SuccessCotermRenewal{
		cfg:           cfg,
		subscriptions: make(map[string]Subscription),
		orders:        make(map[string]CotermOrder),
		quotes:        make(map[string]ProrationQuote),
		owners:        make(map[string]string),
		refunds:       make(map[string]string),
	}
}

// Config returns the merge limit and currency the service was built with.
func (s *SuccessCotermRenewal) Config() CotermConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// SetNow sets the business clock used for remaining-day proration.
func (s *SuccessCotermRenewal) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// RegisterSubscription records one independent subscription.
func (s *SuccessCotermRenewal) RegisterSubscription(sub Subscription) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !nonBlank(sub.SubscriptionID) || !nonBlank(sub.Customer) || !nonBlank(sub.Product) ||
		!sub.ExpiresAt.After(s.now) || sub.DailyPriceCents <= 0 {
		return Subscription{}, ErrInvalidSubscription
	}
	if _, exists := s.subscriptions[sub.SubscriptionID]; exists {
		return Subscription{}, ErrSubscriptionExists
	}

	sub.State = SubscriptionStateIndependent
	sub.Version = 1
	s.subscriptions[sub.SubscriptionID] = sub
	return sub, nil
}

// Draft creates a coterm order with its initial subscription set.
func (s *SuccessCotermRenewal) Draft(orderID, customer string, commonEnd time.Time, subscriptionIDs []string) (CotermOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !nonBlank(orderID) || !nonBlank(customer) || commonEnd.IsZero() {
		return CotermOrder{}, ErrInvalidOrder
	}
	if _, exists := s.orders[orderID]; exists {
		return CotermOrder{}, ErrOrderExists
	}
	if len(subscriptionIDs) == 0 {
		return CotermOrder{}, ErrNoSubscriptions
	}
	if len(subscriptionIDs) > s.subscriptionLimit() {
		return CotermOrder{}, ErrTooManySubscriptions
	}

	seen := make(map[string]struct{}, len(subscriptionIDs))
	var latest time.Time
	for _, subscriptionID := range subscriptionIDs {
		if _, duplicate := seen[subscriptionID]; duplicate {
			return CotermOrder{}, ErrInvalidOrder
		}
		seen[subscriptionID] = struct{}{}

		sub, ok := s.subscriptions[subscriptionID]
		if !ok {
			return CotermOrder{}, ErrSubscriptionNotFound
		}
		if sub.Customer != customer {
			return CotermOrder{}, ErrCustomerMismatch
		}
		if sub.State != SubscriptionStateIndependent {
			if sub.State == SubscriptionStateMerged {
				return CotermOrder{}, mergedSubscriptionError()
			}
			return CotermOrder{}, ErrNotIndependent
		}
		if _, claimed := s.owners[subscriptionID]; claimed {
			return CotermOrder{}, mergedSubscriptionError()
		}
		if sub.ExpiresAt.After(latest) {
			latest = sub.ExpiresAt
		}
	}
	if commonEnd.Before(latest) {
		return CotermOrder{}, ErrCommonEndTooEarly
	}

	order := CotermOrder{
		OrderID:         orderID,
		Customer:        customer,
		CommonEnd:       commonEnd,
		State:           OrderStateDraft,
		SubscriptionIDs: append([]string(nil), subscriptionIDs...),
		Version:         1,
	}
	items, total, err := s.buildItemsLocked(order)
	if err != nil {
		return CotermOrder{}, err
	}
	order.Items = items
	order.TotalCents = total

	for _, subscriptionID := range subscriptionIDs {
		sub := s.subscriptions[subscriptionID]
		sub.State = SubscriptionStateMerged
		sub.Version++
		s.subscriptions[subscriptionID] = sub
		s.owners[subscriptionID] = orderID
	}
	s.orders[orderID] = order
	s.quotes[orderID] = quoteFromOrder(order, s.cfg.Currency)
	return cloneOrder(order), nil
}

// AddSubscription adds one independent subscription to a draft order.
func (s *SuccessCotermRenewal) AddSubscription(orderID, subscriptionID string) (CotermOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	order, ok := s.orders[orderID]
	if !ok {
		return CotermOrder{}, ErrOrderNotFound
	}
	if order.State != OrderStateDraft {
		return CotermOrder{}, ErrOrderState
	}

	sub, ok := s.subscriptions[subscriptionID]
	if !ok {
		return CotermOrder{}, ErrSubscriptionNotFound
	}
	if sub.State != SubscriptionStateIndependent {
		if sub.State == SubscriptionStateMerged {
			return CotermOrder{}, mergedSubscriptionError()
		}
		return CotermOrder{}, ErrNotIndependent
	}
	if owner, claimed := s.owners[subscriptionID]; claimed && owner != orderID {
		return CotermOrder{}, mergedSubscriptionError()
	}
	if sub.Customer != order.Customer {
		return CotermOrder{}, ErrCustomerMismatch
	}
	if contains(order.SubscriptionIDs, subscriptionID) {
		return CotermOrder{}, ErrNotIndependent
	}
	if len(order.SubscriptionIDs) >= s.subscriptionLimit() {
		return CotermOrder{}, ErrTooManySubscriptions
	}
	if order.CommonEnd.Before(sub.ExpiresAt) {
		return CotermOrder{}, ErrCommonEndTooEarly
	}

	order.SubscriptionIDs = append(order.SubscriptionIDs, subscriptionID)
	order.ExcludedIDs = removeString(order.ExcludedIDs, subscriptionID)
	if err := s.refreshOrderLocked(&order); err != nil {
		return CotermOrder{}, err
	}
	order.Version++
	sub.State = SubscriptionStateMerged
	sub.Version++
	s.subscriptions[subscriptionID] = sub
	s.owners[subscriptionID] = orderID
	s.orders[orderID] = order
	return cloneOrder(order), nil
}

// ExcludeSubscription keeps one subscription independent and out of proration.
func (s *SuccessCotermRenewal) ExcludeSubscription(orderID, subscriptionID string) (CotermOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	order, ok := s.orders[orderID]
	if !ok {
		return CotermOrder{}, ErrOrderNotFound
	}
	if order.State == OrderStateEffective {
		return CotermOrder{}, ErrAlreadyEffective
	}
	if order.State != OrderStateDraft {
		return CotermOrder{}, ErrOrderState
	}
	sub, ok := s.subscriptions[subscriptionID]
	if !ok {
		return CotermOrder{}, ErrSubscriptionNotFound
	}
	if !contains(order.SubscriptionIDs, subscriptionID) {
		return CotermOrder{}, ErrSubscriptionNotInOrder
	}

	order.SubscriptionIDs = removeString(order.SubscriptionIDs, subscriptionID)
	if !contains(order.ExcludedIDs, subscriptionID) {
		order.ExcludedIDs = append(order.ExcludedIDs, subscriptionID)
	}
	sub.State = SubscriptionStateIndependent
	sub.Version++
	s.subscriptions[subscriptionID] = sub
	delete(s.owners, subscriptionID)
	if err := s.refreshOrderLocked(&order); err != nil {
		return CotermOrder{}, err
	}
	order.Version++
	s.orders[orderID] = order
	return cloneOrder(order), nil
}

// QuoteProration computes the per-day proration quote of a coterm order.
func (s *SuccessCotermRenewal) QuoteProration(orderID string) (ProrationQuote, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.quoteLocked(orderID)
}

// Confirm freezes the subscription set and quote of a coterm order.
func (s *SuccessCotermRenewal) Confirm(orderID string) (CotermOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	order, ok := s.orders[orderID]
	if !ok {
		return CotermOrder{}, ErrOrderNotFound
	}
	if order.State != OrderStateDraft {
		return CotermOrder{}, ErrOrderState
	}
	if len(order.SubscriptionIDs) == 0 {
		return CotermOrder{}, ErrOrderState
	}
	var latest time.Time
	for _, subscriptionID := range order.SubscriptionIDs {
		sub, exists := s.subscriptions[subscriptionID]
		if !exists {
			return CotermOrder{}, ErrSubscriptionNotFound
		}
		if sub.ExpiresAt.After(latest) {
			latest = sub.ExpiresAt
		}
	}
	if order.CommonEnd.Before(latest) {
		return CotermOrder{}, ErrCommonEndTooEarly
	}

	items, total, err := s.buildItemsLocked(order)
	if err != nil {
		return CotermOrder{}, err
	}
	order.Items = items
	order.TotalCents = total
	order.State = OrderStateConfirmed
	order.Version++
	s.orders[orderID] = order
	s.quotes[orderID] = quoteFromOrder(order, s.cfg.Currency)
	return cloneOrder(order), nil
}

// Withdraw withdraws a whole coterm order before it takes effect.
func (s *SuccessCotermRenewal) Withdraw(orderID string) (CotermOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	order, ok := s.orders[orderID]
	if !ok {
		return CotermOrder{}, ErrOrderNotFound
	}
	if order.State == OrderStateEffective {
		return CotermOrder{}, ErrAlreadyEffective
	}
	if order.State == OrderStateWithdrawn {
		return CotermOrder{}, ErrOrderState
	}

	for _, subscriptionID := range order.SubscriptionIDs {
		sub, exists := s.subscriptions[subscriptionID]
		if !exists {
			continue
		}
		sub.State = SubscriptionStateIndependent
		sub.Version++
		s.subscriptions[subscriptionID] = sub
		delete(s.owners, subscriptionID)
	}
	for _, subscriptionID := range order.ExcludedIDs {
		sub, exists := s.subscriptions[subscriptionID]
		if !exists {
			continue
		}
		sub.State = SubscriptionStateIndependent
		s.subscriptions[subscriptionID] = sub
		delete(s.owners, subscriptionID)
	}

	order.State = OrderStateWithdrawn
	order.WithdrawnAt = s.now
	order.Version++
	s.orders[orderID] = order
	return cloneOrder(order), nil
}

// Activate makes a confirmed coterm order effective and terminates subscriptions.
func (s *SuccessCotermRenewal) Activate(orderID string) (CotermOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	order, ok := s.orders[orderID]
	if !ok {
		return CotermOrder{}, ErrOrderNotFound
	}
	if order.State != OrderStateConfirmed {
		return CotermOrder{}, ErrOrderState
	}
	if len(order.SubscriptionIDs) == 0 {
		return CotermOrder{}, ErrOrderState
	}

	for _, subscriptionID := range order.SubscriptionIDs {
		sub, exists := s.subscriptions[subscriptionID]
		if !exists {
			return CotermOrder{}, ErrSubscriptionNotFound
		}
		sub.State = SubscriptionStateTerminated
		sub.Version++
		s.subscriptions[subscriptionID] = sub
		s.owners[subscriptionID] = orderID
	}
	order.State = OrderStateEffective
	order.EffectiveAt = s.now
	order.Version++
	s.orders[orderID] = order
	return cloneOrder(order), nil
}

// ExplainBreakdown lists the remaining days and amount of every merged subscription.
func (s *SuccessCotermRenewal) ExplainBreakdown(orderID string) ([]BreakdownItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	quote, err := s.quoteLocked(orderID)
	if err != nil {
		return nil, err
	}
	return cloneItems(quote.Items), nil
}

// Order returns a copy of one coterm order.
func (s *SuccessCotermRenewal) Order(orderID string) (CotermOrder, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	order, ok := s.orders[orderID]
	if !ok {
		return CotermOrder{}, false
	}
	return cloneOrder(order), true
}

// Subscription returns a copy of one subscription.
func (s *SuccessCotermRenewal) Subscription(subscriptionID string) (Subscription, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sub, ok := s.subscriptions[subscriptionID]
	return sub, ok
}

// UpgradeSubscription changes a subscription price and expiry before proration.
func (s *SuccessCotermRenewal) UpgradeSubscription(subscriptionID string, dailyPriceCents int64, expiresAt time.Time) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if dailyPriceCents <= 0 || !expiresAt.After(s.now) {
		return Subscription{}, ErrInvalidSubscription
	}
	sub, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Subscription{}, ErrSubscriptionNotFound
	}
	if sub.State == SubscriptionStateTerminated {
		return Subscription{}, ErrOrderState
	}

	owner, merged := s.owners[subscriptionID]
	if merged {
		order, exists := s.orders[owner]
		if !exists {
			return Subscription{}, ErrOrderState
		}
		if order.State == OrderStateEffective {
			return Subscription{}, ErrOrderState
		}
		if order.State == OrderStateWithdrawn {
			return Subscription{}, ErrOrderState
		}

		sub.DailyPriceCents = dailyPriceCents
		sub.ExpiresAt = expiresAt
		sub.Version++
		s.subscriptions[subscriptionID] = sub

		if order.State != OrderStateDraft {
			order.State = OrderStateDraft
			delete(s.quotes, owner)
		}
		if err := s.refreshOrderLocked(&order); err != nil {
			return Subscription{}, err
		}
		order.Version++
		s.orders[owner] = order
		return sub, nil
	}

	sub.DailyPriceCents = dailyPriceCents
	sub.ExpiresAt = expiresAt
	sub.Version++
	s.subscriptions[subscriptionID] = sub
	return sub, nil
}

// RefundSubscription removes a refunded subscription from its coterm order.
func (s *SuccessCotermRenewal) RefundSubscription(subscriptionID, refundID string) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !nonBlank(refundID) {
		return Subscription{}, ErrInvalidRefund
	}
	if _, duplicate := s.refunds[refundID]; duplicate {
		return Subscription{}, ErrInvalidRefund
	}
	sub, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Subscription{}, ErrSubscriptionNotFound
	}
	owner, merged := s.owners[subscriptionID]
	if !merged {
		return Subscription{}, ErrInvalidRefund
	}
	order, exists := s.orders[owner]
	if !exists {
		return Subscription{}, ErrInvalidRefund
	}
	if !contains(order.SubscriptionIDs, subscriptionID) {
		return Subscription{}, ErrInvalidRefund
	}

	if order.State == OrderStateEffective {
		sub.State = SubscriptionStateTerminated
		sub.Version++
		s.subscriptions[subscriptionID] = sub
		s.refunds[refundID] = subscriptionID
		return sub, nil
	}
	if order.State == OrderStateWithdrawn {
		return Subscription{}, ErrInvalidRefund
	}

	order.SubscriptionIDs = removeString(order.SubscriptionIDs, subscriptionID)
	order.Version++
	sub.State = SubscriptionStateIndependent
	sub.Version++
	s.subscriptions[subscriptionID] = sub
	delete(s.owners, subscriptionID)
	if err := s.refreshOrderLocked(&order); err != nil {
		return Subscription{}, err
	}
	s.orders[owner] = order
	s.refunds[refundID] = subscriptionID
	return sub, nil
}

// MoveCustomer moves a subscription to another customer account.
func (s *SuccessCotermRenewal) MoveCustomer(subscriptionID, newCustomer string) (Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !nonBlank(newCustomer) {
		return Subscription{}, ErrInvalidSubscription
	}
	sub, ok := s.subscriptions[subscriptionID]
	if !ok {
		return Subscription{}, ErrSubscriptionNotFound
	}
	if sub.State == SubscriptionStateTerminated {
		return Subscription{}, ErrOrderState
	}
	if owner, merged := s.owners[subscriptionID]; merged {
		if order, exists := s.orders[owner]; exists && order.State == OrderStateEffective {
			return Subscription{}, ErrOrderState
		}
	}

	sub.Customer = newCustomer
	sub.Version++
	s.subscriptions[subscriptionID] = sub
	return sub, nil
}

// Snapshot serialises subscriptions, coterm orders and proration quotes.
func (s *SuccessCotermRenewal) Snapshot() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snapshot := cotermSnapshot{
		Version:       cotermSnapshotVersion,
		Config:        s.cfg,
		Now:           s.now,
		Orders:        make([]CotermOrder, 0, len(s.orders)),
		Quotes:        make([]ProrationQuote, 0, len(s.quotes)),
		RefundRecords: make([]refundRecord, 0, len(s.refunds)),
	}
	for _, sub := range s.subscriptions {
		snapshot.Subscriptions = append(snapshot.Subscriptions, sub)
	}
	for _, order := range s.orders {
		snapshot.Orders = append(snapshot.Orders, cloneOrder(order))
	}
	for _, quote := range s.quotes {
		snapshot.Quotes = append(snapshot.Quotes, cloneQuote(quote))
	}
	for refundID, subscriptionID := range s.refunds {
		snapshot.RefundRecords = append(snapshot.RefundRecords, refundRecord{
			RefundID:       refundID,
			SubscriptionID: subscriptionID,
		})
	}
	sort.Slice(snapshot.Subscriptions, func(i, j int) bool {
		return snapshot.Subscriptions[i].SubscriptionID < snapshot.Subscriptions[j].SubscriptionID
	})
	sort.Slice(snapshot.Orders, func(i, j int) bool {
		return snapshot.Orders[i].OrderID < snapshot.Orders[j].OrderID
	})
	sort.Slice(snapshot.Quotes, func(i, j int) bool {
		return snapshot.Quotes[i].OrderID < snapshot.Quotes[j].OrderID
	})
	sort.Slice(snapshot.RefundRecords, func(i, j int) bool {
		return snapshot.RefundRecords[i].RefundID < snapshot.RefundRecords[j].RefundID
	})
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the service content with a snapshot payload.
func (s *SuccessCotermRenewal) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot cotermSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != cotermSnapshotVersion {
		return ErrBadSnapshot
	}

	subscriptions := make(map[string]Subscription, len(snapshot.Subscriptions))
	for _, sub := range snapshot.Subscriptions {
		if !validStoredSubscription(sub) {
			return ErrBadSnapshot
		}
		if _, duplicate := subscriptions[sub.SubscriptionID]; duplicate {
			return ErrBadSnapshot
		}
		subscriptions[sub.SubscriptionID] = sub
	}

	orders := make(map[string]CotermOrder, len(snapshot.Orders))
	for _, order := range snapshot.Orders {
		if !validStoredOrder(order) {
			return ErrBadSnapshot
		}
		if _, duplicate := orders[order.OrderID]; duplicate {
			return ErrBadSnapshot
		}
		orders[order.OrderID] = cloneOrder(order)
	}

	quotes := make(map[string]ProrationQuote, len(snapshot.Quotes))
	for _, quote := range snapshot.Quotes {
		if !validStoredQuote(quote, orders) {
			return ErrBadSnapshot
		}
		if _, duplicate := quotes[quote.OrderID]; duplicate {
			return ErrBadSnapshot
		}
		quotes[quote.OrderID] = cloneQuote(quote)
	}
	for orderID, order := range orders {
		if _, exists := quotes[orderID]; exists || len(order.Items) == 0 {
			continue
		}
		quotes[orderID] = ProrationQuote{
			OrderID:    orderID,
			Currency:   snapshot.Config.Currency,
			TotalCents: order.TotalCents,
			Items:      cloneItems(order.Items),
		}
	}

	refunds := make(map[string]string, len(snapshot.RefundRecords))
	for _, record := range snapshot.RefundRecords {
		if !nonBlank(record.RefundID) {
			return ErrBadSnapshot
		}
		if _, duplicate := refunds[record.RefundID]; duplicate {
			return ErrBadSnapshot
		}
		if _, exists := subscriptions[record.SubscriptionID]; !exists {
			return ErrBadSnapshot
		}
		refunds[record.RefundID] = record.SubscriptionID
	}

	owners := make(map[string]string)
	for orderID, order := range orders {
		if order.State == OrderStateWithdrawn {
			continue
		}
		for _, subscriptionID := range order.SubscriptionIDs {
			sub, exists := subscriptions[subscriptionID]
			if !exists {
				return ErrBadSnapshot
			}
			if _, duplicate := owners[subscriptionID]; duplicate {
				return ErrBadSnapshot
			}
			owners[subscriptionID] = orderID
			switch order.State {
			case OrderStateEffective:
				if sub.State != SubscriptionStateTerminated {
					return ErrBadSnapshot
				}
			default:
				if sub.State != SubscriptionStateMerged {
					return ErrBadSnapshot
				}
			}
		}
		for _, subscriptionID := range order.ExcludedIDs {
			sub, exists := subscriptions[subscriptionID]
			if !exists || sub.State != SubscriptionStateIndependent {
				return ErrBadSnapshot
			}
		}
	}
	for subscriptionID, sub := range subscriptions {
		_, owned := owners[subscriptionID]
		switch sub.State {
		case SubscriptionStateIndependent:
			if owned {
				return ErrBadSnapshot
			}
		case SubscriptionStateMerged:
			if !owned {
				return ErrBadSnapshot
			}
		case SubscriptionStateTerminated:
			if !owned {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}
	}
	for orderID, order := range orders {
		if order.State != OrderStateWithdrawn {
			continue
		}
		for _, subscriptionID := range order.SubscriptionIDs {
			sub, exists := subscriptions[subscriptionID]
			if !exists || sub.State != SubscriptionStateIndependent {
				return ErrBadSnapshot
			}
		}
		if len(order.SubscriptionIDs) > s.subscriptionLimitForConfig(snapshot.Config) {
			return ErrBadSnapshot
		}
		_ = orderID
	}
	for orderID, order := range orders {
		if len(order.SubscriptionIDs) > s.subscriptionLimitForConfig(snapshot.Config) {
			return ErrBadSnapshot
		}
		if err := validateOrderItems(order, subscriptions); err != nil {
			return ErrBadSnapshot
		}
		_ = orderID
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = snapshot.Config
	s.now = snapshot.Now
	s.subscriptions = subscriptions
	s.orders = orders
	s.quotes = quotes
	s.owners = owners
	s.refunds = refunds
	return nil
}

const cotermSnapshotVersion = 1

type cotermSnapshot struct {
	Version       int              `json:"version"`
	Config        CotermConfig     `json:"config"`
	Now           time.Time        `json:"now"`
	Subscriptions []Subscription   `json:"subscriptions"`
	Orders        []CotermOrder    `json:"orders"`
	Quotes        []ProrationQuote `json:"quotes"`
	RefundRecords []refundRecord   `json:"refunds,omitempty"`
}

type refundRecord struct {
	RefundID       string `json:"refund_id"`
	SubscriptionID string `json:"subscription_id"`
}

func nonBlank(value string) bool {
	return strings.TrimSpace(value) != ""
}

func mergedSubscriptionError() error {
	return errors.Join(ErrNotIndependent, ErrSubscriptionMerged)
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func removeString(values []string, target string) []string {
	for i, value := range values {
		if value == target {
			return append(values[:i], values[i+1:]...)
		}
	}
	return values
}

func cloneItems(items []BreakdownItem) []BreakdownItem {
	if items == nil {
		return nil
	}
	return append([]BreakdownItem(nil), items...)
}

func cloneOrder(order CotermOrder) CotermOrder {
	order.SubscriptionIDs = append([]string(nil), order.SubscriptionIDs...)
	order.ExcludedIDs = append([]string(nil), order.ExcludedIDs...)
	order.Items = cloneItems(order.Items)
	return order
}

func cloneQuote(quote ProrationQuote) ProrationQuote {
	quote.Items = cloneItems(quote.Items)
	return quote
}

func quoteFromOrder(order CotermOrder, currency string) ProrationQuote {
	return ProrationQuote{
		OrderID:    order.OrderID,
		Currency:   currency,
		TotalCents: order.TotalCents,
		Items:      cloneItems(order.Items),
	}
}

func (s *SuccessCotermRenewal) subscriptionLimit() int {
	return s.subscriptionLimitForConfig(s.cfg)
}

func (s *SuccessCotermRenewal) subscriptionLimitForConfig(cfg CotermConfig) int {
	if cfg.MaxSubscriptions > 0 && cfg.MaxSubscriptions < 20 {
		return cfg.MaxSubscriptions
	}
	return 20
}

func (s *SuccessCotermRenewal) remainingDays(expiresAt time.Time) int {
	if !expiresAt.After(s.now) {
		return 0
	}
	days := expiresAt.Sub(s.now) / (24 * time.Hour)
	if days < 0 {
		return 0
	}
	return int(days)
}

func (s *SuccessCotermRenewal) buildItemsLocked(order CotermOrder) ([]BreakdownItem, int64, error) {
	if len(order.SubscriptionIDs) == 0 {
		return nil, 0, ErrNoSubscriptions
	}
	items := make([]BreakdownItem, 0, len(order.SubscriptionIDs))
	var total int64
	for _, subscriptionID := range order.SubscriptionIDs {
		sub, ok := s.subscriptions[subscriptionID]
		if !ok {
			return nil, 0, ErrSubscriptionNotFound
		}
		remainingDays := s.remainingDays(sub.ExpiresAt)
		proratedCents := sub.DailyPriceCents * int64(remainingDays)
		item := BreakdownItem{
			SubscriptionID:  subscriptionID,
			Product:         sub.Product,
			RemainingDays:   remainingDays,
			DailyPriceCents: sub.DailyPriceCents,
			ProratedCents:   proratedCents,
		}
		items = append(items, item)
		total += proratedCents
	}
	return items, total, nil
}

func (s *SuccessCotermRenewal) refreshOrderLocked(order *CotermOrder) error {
	items, total, err := s.buildItemsLocked(*order)
	if errors.Is(err, ErrNoSubscriptions) {
		order.Items = nil
		order.TotalCents = 0
		delete(s.quotes, order.OrderID)
		return nil
	}
	if err != nil {
		return err
	}
	order.Items = items
	order.TotalCents = total
	s.quotes[order.OrderID] = quoteFromOrder(*order, s.cfg.Currency)
	return nil
}

func (s *SuccessCotermRenewal) quoteLocked(orderID string) (ProrationQuote, error) {
	order, ok := s.orders[orderID]
	if !ok {
		return ProrationQuote{}, ErrOrderNotFound
	}
	if order.State == OrderStateDraft {
		items, total, err := s.buildItemsLocked(order)
		if err != nil {
			return ProrationQuote{}, err
		}
		order.Items = items
		order.TotalCents = total
		s.orders[orderID] = order
		quote := quoteFromOrder(order, s.cfg.Currency)
		s.quotes[orderID] = quote
		return cloneQuote(quote), nil
	}
	if quote, exists := s.quotes[orderID]; exists {
		return cloneQuote(quote), nil
	}
	if len(order.SubscriptionIDs) == 0 {
		return ProrationQuote{}, ErrNoSubscriptions
	}
	return quoteFromOrder(order, s.cfg.Currency), nil
}

func validStoredSubscription(sub Subscription) bool {
	if !nonBlank(sub.SubscriptionID) || !nonBlank(sub.Customer) || !nonBlank(sub.Product) ||
		sub.ExpiresAt.IsZero() || sub.DailyPriceCents <= 0 {
		return false
	}
	switch sub.State {
	case SubscriptionStateIndependent, SubscriptionStateMerged, SubscriptionStateTerminated:
		return true
	default:
		return false
	}
}

func validStoredOrder(order CotermOrder) bool {
	if !nonBlank(order.OrderID) || !nonBlank(order.Customer) || order.CommonEnd.IsZero() {
		return false
	}
	switch order.State {
	case OrderStateDraft, OrderStatePendingConfirm, OrderStateConfirmed,
		OrderStateEffective, OrderStateWithdrawn:
	default:
		return false
	}
	seen := make(map[string]struct{}, len(order.SubscriptionIDs)+len(order.ExcludedIDs))
	for _, subscriptionID := range order.SubscriptionIDs {
		if !nonBlank(subscriptionID) {
			return false
		}
		if _, duplicate := seen[subscriptionID]; duplicate {
			return false
		}
		seen[subscriptionID] = struct{}{}
	}
	for _, subscriptionID := range order.ExcludedIDs {
		if !nonBlank(subscriptionID) {
			return false
		}
		if _, duplicate := seen[subscriptionID]; duplicate {
			return false
		}
		seen[subscriptionID] = struct{}{}
	}
	return true
}

func validStoredQuote(quote ProrationQuote, orders map[string]CotermOrder) bool {
	order, exists := orders[quote.OrderID]
	if !exists || quote.TotalCents != order.TotalCents {
		return false
	}
	return validBreakdown(quote.Items, quote.TotalCents) == nil && sameItems(quote.Items, order.Items)
}

func sameItems(left, right []BreakdownItem) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func validateOrderItems(order CotermOrder, subscriptions map[string]Subscription) error {
	if err := validBreakdown(order.Items, order.TotalCents); err != nil {
		return err
	}
	if order.State == OrderStateConfirmed || order.State == OrderStateEffective {
		for _, subscriptionID := range order.SubscriptionIDs {
			sub := subscriptions[subscriptionID]
			if order.CommonEnd.Before(sub.ExpiresAt) {
				return ErrBadSnapshot
			}
		}
	}
	if len(order.SubscriptionIDs) != len(order.Items) {
		return ErrBadSnapshot
	}
	for index, subscriptionID := range order.SubscriptionIDs {
		item := order.Items[index]
		sub, exists := subscriptions[subscriptionID]
		if !exists || item.SubscriptionID != subscriptionID || item.Product != sub.Product ||
			item.DailyPriceCents != sub.DailyPriceCents {
			return ErrBadSnapshot
		}
	}
	return nil
}

func validBreakdown(items []BreakdownItem, total int64) error {
	var sum int64
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if !nonBlank(item.SubscriptionID) || !nonBlank(item.Product) || item.RemainingDays < 0 ||
			item.DailyPriceCents <= 0 || item.ProratedCents != item.DailyPriceCents*int64(item.RemainingDays) {
			return ErrBadSnapshot
		}
		if _, duplicate := seen[item.SubscriptionID]; duplicate {
			return ErrBadSnapshot
		}
		seen[item.SubscriptionID] = struct{}{}
		sum += item.ProratedCents
	}
	if sum != total {
		return ErrBadSnapshot
	}
	return nil
}
