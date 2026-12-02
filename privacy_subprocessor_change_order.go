package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidOrder        = errors.New("invalid change order")
	ErrOrderExists         = errors.New("change order already exists")
	ErrOrderNotFound       = errors.New("change order not found")
	ErrInvalidSubprocessor = errors.New("invalid subprocessor")
	ErrInvalidScope        = errors.New("invalid customer scope")
	ErrOrderState          = errors.New("change order state conflict")
	ErrWindowOpen          = errors.New("objection window still open")
	ErrCustomerNotInScope  = errors.New("customer not in change scope")
	ErrInvalidObjection    = errors.New("invalid customer objection")
	ErrObjectionExists     = errors.New("customer objection already raised")
	ErrObjectionNotFound   = errors.New("customer objection not found")
	ErrOrderNotEffective   = errors.New("change order is not effective")
	ErrOrderNotFrozen      = errors.New("change order is not frozen")
	ErrRemediationRequired = errors.New("remediation record required")
	ErrScopeNotInParent    = errors.New("child scope exceeds parent scope")
	ErrScopeOverlap        = errors.New("child scope overlaps existing child")
	ErrChildrenPending     = errors.New("children still unsettled")
	ErrOrderNotSplittable  = errors.New("change order cannot be split")
	ErrChildLimit          = errors.New("child order limit reached")
	ErrBadSnapshot         = errors.New("malformed privacy snapshot")
)

// Change order states.
const (
	OrderStateDraft          = "draft"
	OrderStateNotifying      = "notifying"
	OrderStateWindowSettling = "window_settling"
	OrderStateEffective      = "effective"
	OrderStateFrozen         = "frozen"
	OrderStatePendingClose   = "pending_close"
	OrderStateClosed         = "closed"
)

// Objection states.
const (
	ObjectionStateRaised   = "raised"
	ObjectionStateReleased = "released"
)

const privacySnapshotVersion = 1

// ChangeConfig carries the hard limits and the default objection window.
type ChangeConfig struct {
	ObjectionWindow time.Duration
	MaxChildren     int
	MaxCustomers    int
}

// ChangeOrder is one subprocessor change order, either a parent or a child.
type ChangeOrder struct {
	OrderID      string
	ParentID     string
	Subprocessor string
	State        string
	Customers    []string
	WindowEndsAt time.Time
	WindowRound  int
	Objections   []Objection
	Children     []string
	Remediation  *RemediationRecord
	EffectiveAt  time.Time
	Version      int
}

// Objection is one customer objection raised inside an objection window.
type Objection struct {
	ObjectionID string
	OrderID     string
	Customer    string
	Reason      string
	State       string
	RaisedAt    time.Time
	ReleasedAt  time.Time
}

// RemediationRecord is the approved plan that allows a frozen customer to resume.
type RemediationRecord struct {
	RecordID   string
	OrderID    string
	Customer   string
	Plan       string
	ApprovedBy string
	CreatedAt  time.Time
}

// Window describes one objection window of a change order.
type Window struct {
	OrderID  string
	Round    int
	OpenedAt time.Time
	EndsAt   time.Time
}

type orderRecord struct {
	order        ChangeOrder
	objectionIDs []string
}

// PrivacySubprocessorChangeOrder owns change orders, objections and windows.
type PrivacySubprocessorChangeOrder struct {
	mu              sync.Mutex
	cfg             ChangeConfig
	now             time.Time
	orders          map[string]*orderRecord
	objections      map[string]*Objection
	windows         map[string][]Window
	remediations    []RemediationRecord
	nextObjectionID int
}

// NewPrivacySubprocessorChangeOrder builds an empty change-order service.
func NewPrivacySubprocessorChangeOrder(cfg ChangeConfig) *PrivacySubprocessorChangeOrder {
	return &PrivacySubprocessorChangeOrder{
		cfg:        cfg,
		now:        time.Now(),
		orders:     make(map[string]*orderRecord),
		objections: make(map[string]*Objection),
		windows:    make(map[string][]Window),
	}
}

// Config returns the limits and window length the service was built with.
func (s *PrivacySubprocessorChangeOrder) Config() ChangeConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// SetNow sets the business clock used by window settlement and release.
func (s *PrivacySubprocessorChangeOrder) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// RegisterOrder creates a draft change order for one customer scope.
func (s *PrivacySubprocessorChangeOrder) RegisterOrder(orderID, subprocessor string, customers []string) (ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return ChangeOrder{}, ErrInvalidOrder
	}
	subprocessor = strings.TrimSpace(subprocessor)
	if subprocessor == "" {
		return ChangeOrder{}, ErrInvalidSubprocessor
	}
	if _, ok := s.orders[orderID]; ok {
		return ChangeOrder{}, ErrOrderExists
	}
	scope, err := normalizeCustomers(customers, s.cfg.MaxCustomers)
	if err != nil {
		return ChangeOrder{}, err
	}

	record := &orderRecord{order: ChangeOrder{
		OrderID:      orderID,
		Subprocessor: subprocessor,
		State:        OrderStateDraft,
		Customers:    scope,
		Version:      1,
	}}
	s.orders[orderID] = record
	return s.copyOrderLocked(record), nil
}

// Notify opens the objection window of a draft change order.
func (s *PrivacySubprocessorChangeOrder) Notify(orderID string) (ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return ChangeOrder{}, ErrOrderNotFound
	}
	if record.order.State != OrderStateDraft {
		return ChangeOrder{}, ErrOrderState
	}

	openedAt := s.now
	endsAt := openedAt.Add(windowDuration(s.cfg.ObjectionWindow))
	record.order.State = OrderStateNotifying
	record.order.WindowRound = 1
	record.order.WindowEndsAt = endsAt
	record.order.Version++
	s.windows[orderID] = append(s.windows[orderID], Window{
		OrderID:  orderID,
		Round:    1,
		OpenedAt: openedAt,
		EndsAt:   endsAt,
	})
	return s.copyOrderLocked(record), nil
}

// RaiseObjection records one customer objection inside the open window.
func (s *PrivacySubprocessorChangeOrder) RaiseObjection(orderID, customer, reason string) (Objection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return Objection{}, ErrOrderNotFound
	}
	if record.order.State != OrderStateNotifying {
		return Objection{}, ErrOrderState
	}
	if !s.now.Before(record.order.WindowEndsAt) {
		return Objection{}, ErrWindowOpen
	}

	customer = strings.TrimSpace(customer)
	if !containsCustomer(record.order.Customers, customer) {
		return Objection{}, ErrCustomerNotInScope
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Objection{}, ErrInvalidObjection
	}
	if s.findObjectionForCustomerLocked(record, customer) != nil {
		return Objection{}, ErrObjectionExists
	}

	s.nextObjectionID++
	objectionID := fmt.Sprintf("OBJ-%d", s.nextObjectionID)
	for {
		if _, exists := s.objections[objectionID]; !exists {
			break
		}
		s.nextObjectionID++
		objectionID = fmt.Sprintf("OBJ-%d", s.nextObjectionID)
	}

	objection := &Objection{
		ObjectionID: objectionID,
		OrderID:     record.order.OrderID,
		Customer:    customer,
		Reason:      reason,
		State:       ObjectionStateRaised,
		RaisedAt:    s.now,
	}
	s.objections[objectionID] = objection
	record.objectionIDs = append(record.objectionIDs, objectionID)
	record.order.Version++
	return cloneObjection(objection), nil
}

// SettleWindow settles the objection window into effective or frozen.
func (s *PrivacySubprocessorChangeOrder) SettleWindow(orderID string) (ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return ChangeOrder{}, ErrOrderNotFound
	}
	if record.order.State != OrderStateNotifying {
		return ChangeOrder{}, ErrOrderState
	}
	if s.now.Before(record.order.WindowEndsAt) {
		return ChangeOrder{}, ErrWindowOpen
	}

	frozen := false
	for _, objectionID := range record.objectionIDs {
		objection := s.objections[objectionID]
		if objection != nil && objection.State == ObjectionStateRaised {
			frozen = true
			break
		}
	}
	if frozen {
		record.order.State = OrderStateFrozen
		record.order.EffectiveAt = time.Time{}
	} else {
		record.order.State = OrderStateEffective
		record.order.EffectiveAt = s.now
	}
	record.order.Version++
	return s.copyOrderLocked(record), nil
}

// Split creates an explicit child change order from a parent order.
func (s *PrivacySubprocessorChangeOrder) Split(parentID, childID string, customers []string) (ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	parent, ok := s.orders[parentID]
	if !ok {
		return ChangeOrder{}, ErrOrderNotFound
	}
	if parent.order.ParentID != "" ||
		(parent.order.State != OrderStateNotifying && parent.order.State != OrderStatePendingClose) {
		return ChangeOrder{}, ErrOrderNotSplittable
	}

	childID = strings.TrimSpace(childID)
	if childID == "" {
		return ChangeOrder{}, ErrInvalidOrder
	}
	if _, exists := s.orders[childID]; exists {
		return ChangeOrder{}, ErrOrderExists
	}
	scope, err := normalizeCustomers(customers, s.cfg.MaxCustomers)
	if err != nil {
		return ChangeOrder{}, err
	}

	parentScope := customerSet(parent.order.Customers)
	for _, customer := range scope {
		if _, exists := parentScope[customer]; !exists {
			return ChangeOrder{}, ErrScopeNotInParent
		}
	}
	for _, siblingID := range parent.order.Children {
		sibling, exists := s.orders[siblingID]
		if !exists {
			continue
		}
		if scopesOverlap(scope, sibling.order.Customers) {
			return ChangeOrder{}, ErrScopeOverlap
		}
	}
	if s.cfg.MaxChildren > 0 && len(parent.order.Children) >= s.cfg.MaxChildren {
		return ChangeOrder{}, ErrChildLimit
	}

	openedAt := s.now
	endsAt := openedAt.Add(windowDuration(s.cfg.ObjectionWindow))
	child := &orderRecord{order: ChangeOrder{
		OrderID:      childID,
		ParentID:     parent.order.OrderID,
		Subprocessor: parent.order.Subprocessor,
		State:        OrderStateNotifying,
		Customers:    scope,
		WindowEndsAt: endsAt,
		WindowRound:  1,
		Version:      1,
	}}
	s.orders[childID] = child
	parent.order.Children = append(parent.order.Children, childID)
	parent.order.State = OrderStatePendingClose
	parent.order.Version++
	s.windows[childID] = append(s.windows[childID], Window{
		OrderID:  childID,
		Round:    1,
		OpenedAt: openedAt,
		EndsAt:   endsAt,
	})
	return s.copyOrderLocked(child), nil
}

// ApplyToCustomer introduces the subprocessor to one customer of an effective order.
func (s *PrivacySubprocessorChangeOrder) ApplyToCustomer(orderID, customer string) (ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return ChangeOrder{}, ErrOrderNotFound
	}
	customer = strings.TrimSpace(customer)
	if !containsCustomer(record.order.Customers, customer) {
		return ChangeOrder{}, ErrCustomerNotInScope
	}
	if record.order.State != OrderStateEffective {
		return ChangeOrder{}, ErrOrderNotEffective
	}
	return s.copyOrderLocked(record), nil
}

// ReleaseObjection releases a frozen customer with an approved remediation record.
func (s *PrivacySubprocessorChangeOrder) ReleaseObjection(objectionID string, record RemediationRecord) (Objection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	objection, ok := s.objections[objectionID]
	if !ok {
		return Objection{}, ErrObjectionNotFound
	}
	order, ok := s.orders[objection.OrderID]
	if !ok {
		return Objection{}, ErrObjectionNotFound
	}
	if objection.State != ObjectionStateRaised || order.order.State != OrderStateFrozen {
		return Objection{}, ErrOrderNotFrozen
	}
	if !validRemediation(record, objection.OrderID, objection.Customer) {
		return Objection{}, ErrRemediationRequired
	}

	objection.State = ObjectionStateReleased
	objection.ReleasedAt = s.now
	remediation := record
	order.order.Remediation = &remediation
	order.order.State = OrderStateNotifying
	order.order.WindowRound++
	order.order.WindowEndsAt = s.now.Add(windowDuration(s.cfg.ObjectionWindow))
	order.order.EffectiveAt = time.Time{}
	order.order.Version++
	s.remediations = append(s.remediations, remediation)
	s.windows[order.order.OrderID] = append(s.windows[order.order.OrderID], Window{
		OrderID:  order.order.OrderID,
		Round:    order.order.WindowRound,
		OpenedAt: s.now,
		EndsAt:   order.order.WindowEndsAt,
	})
	return cloneObjection(objection), nil
}

// Close closes a parent order after every child has settled.
func (s *PrivacySubprocessorChangeOrder) Close(orderID string) (ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return ChangeOrder{}, ErrOrderNotFound
	}
	if record.order.ParentID != "" || record.order.State != OrderStatePendingClose {
		return ChangeOrder{}, ErrOrderState
	}
	for _, childID := range record.order.Children {
		child, exists := s.orders[childID]
		if !exists {
			continue
		}
		if child.order.State != OrderStateEffective && child.order.State != OrderStateFrozen {
			return ChangeOrder{}, ErrChildrenPending
		}
	}
	record.order.State = OrderStateClosed
	record.order.Version++
	return s.copyOrderLocked(record), nil
}

// Objections returns every objection recorded on an order.
func (s *PrivacySubprocessorChangeOrder) Objections(orderID string) ([]Objection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return nil, ErrOrderNotFound
	}
	result := make([]Objection, 0, len(record.objectionIDs))
	for _, objectionID := range record.objectionIDs {
		if objection := s.objections[objectionID]; objection != nil {
			result = append(result, cloneObjection(objection))
		}
	}
	return result, nil
}

// Order returns a copy of one change order.
func (s *PrivacySubprocessorChangeOrder) Order(orderID string) (ChangeOrder, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return ChangeOrder{}, false
	}
	return s.copyOrderLocked(record), true
}

// Children returns the child orders of one parent.
func (s *PrivacySubprocessorChangeOrder) Children(orderID string) ([]ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	record, ok := s.orders[orderID]
	if !ok {
		return nil, ErrOrderNotFound
	}
	children := make([]ChangeOrder, 0, len(record.order.Children))
	for _, childID := range record.order.Children {
		if child, exists := s.orders[childID]; exists {
			children = append(children, s.copyOrderLocked(child))
		}
	}
	return children, nil
}

// WithdrawChild withdraws one child order before it settles.
func (s *PrivacySubprocessorChangeOrder) WithdrawChild(childID string) (ChangeOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	child, ok := s.orders[childID]
	if !ok {
		return ChangeOrder{}, ErrOrderNotFound
	}
	if child.order.ParentID == "" || child.order.State != OrderStateNotifying {
		return ChangeOrder{}, ErrOrderState
	}
	parent, ok := s.orders[child.order.ParentID]
	if !ok {
		return ChangeOrder{}, ErrOrderNotFound
	}

	withdrawn := s.copyOrderLocked(child)
	for _, objectionID := range child.objectionIDs {
		delete(s.objections, objectionID)
	}
	delete(s.orders, childID)
	delete(s.windows, childID)
	parent.order.Children = removeString(parent.order.Children, childID)
	parent.order.Version++
	return withdrawn, nil
}

// Snapshot serialises orders, objections, windows and remediation records.
func (s *PrivacySubprocessorChangeOrder) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLocked()

	orderIDs := make([]string, 0, len(s.orders))
	for orderID := range s.orders {
		orderIDs = append(orderIDs, orderID)
	}
	sort.Strings(orderIDs)

	snapshot := privacySnapshot{
		Version:         privacySnapshotVersion,
		Now:             s.now,
		Config:          s.cfg,
		NextObjectionID: s.nextObjectionID,
		Orders:          make([]ChangeOrder, 0, len(orderIDs)),
		Windows:         make([]Window, 0),
		Remediations:    append([]RemediationRecord(nil), s.remediations...),
	}
	for _, orderID := range orderIDs {
		snapshot.Orders = append(snapshot.Orders, s.copyOrderLocked(s.orders[orderID]))
	}

	windowOrderIDs := make([]string, 0, len(s.windows))
	for orderID := range s.windows {
		windowOrderIDs = append(windowOrderIDs, orderID)
	}
	sort.Strings(windowOrderIDs)
	for _, orderID := range windowOrderIDs {
		snapshot.Windows = append(snapshot.Windows, s.windows[orderID]...)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the service content with a snapshot payload.
func (s *PrivacySubprocessorChangeOrder) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot privacySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != privacySnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Config.ObjectionWindow < 0 || snapshot.Config.MaxChildren < 0 || snapshot.Config.MaxCustomers < 0 {
		return ErrBadSnapshot
	}

	orders := make(map[string]*orderRecord, len(snapshot.Orders))
	objections := make(map[string]*Objection)
	for _, rawOrder := range snapshot.Orders {
		orderID := strings.TrimSpace(rawOrder.OrderID)
		if orderID == "" || orderID != rawOrder.OrderID {
			return ErrBadSnapshot
		}
		if _, exists := orders[orderID]; exists {
			return ErrBadSnapshot
		}
		subprocessor := strings.TrimSpace(rawOrder.Subprocessor)
		if subprocessor == "" {
			return ErrBadSnapshot
		}
		if !validOrderState(rawOrder.State) {
			return ErrBadSnapshot
		}
		scope, err := normalizeCustomers(rawOrder.Customers, snapshot.Config.MaxCustomers)
		if err != nil {
			return ErrBadSnapshot
		}

		record := &orderRecord{order: rawOrder}
		record.order.OrderID = orderID
		record.order.Subprocessor = subprocessor
		record.order.Customers = scope
		record.order.Children = append([]string(nil), rawOrder.Children...)
		record.order.Objections = nil
		if rawOrder.Remediation != nil {
			remediation := *rawOrder.Remediation
			record.order.Remediation = &remediation
		}

		seenCustomers := make(map[string]struct{}, len(rawOrder.Objections))
		for _, rawObjection := range rawOrder.Objections {
			objectionID := strings.TrimSpace(rawObjection.ObjectionID)
			if objectionID == "" || objectionID != rawObjection.ObjectionID {
				return ErrBadSnapshot
			}
			if _, exists := objections[objectionID]; exists {
				return ErrBadSnapshot
			}
			if rawObjection.OrderID != orderID ||
				!containsCustomer(scope, rawObjection.Customer) ||
				strings.TrimSpace(rawObjection.Reason) == "" ||
				!validObjectionState(rawObjection.State) {
				return ErrBadSnapshot
			}
			if _, exists := seenCustomers[rawObjection.Customer]; exists {
				return ErrBadSnapshot
			}
			seenCustomers[rawObjection.Customer] = struct{}{}
			objection := rawObjection
			objections[objectionID] = &objection
			record.objectionIDs = append(record.objectionIDs, objectionID)
		}
		orders[orderID] = record
	}

	for orderID, record := range orders {
		seenChildren := make(map[string]struct{}, len(record.order.Children))
		for _, childID := range record.order.Children {
			if childID == "" {
				return ErrBadSnapshot
			}
			if _, exists := seenChildren[childID]; exists {
				return ErrBadSnapshot
			}
			seenChildren[childID] = struct{}{}
			child, exists := orders[childID]
			if !exists || child.order.ParentID != orderID {
				return ErrBadSnapshot
			}
		}
		if record.order.ParentID != "" {
			parent, exists := orders[record.order.ParentID]
			if !exists || !containsString(parent.order.Children, orderID) {
				return ErrBadSnapshot
			}
		}
		if snapshot.Config.MaxChildren > 0 && len(record.order.Children) > snapshot.Config.MaxChildren {
			return ErrBadSnapshot
		}
	}

	windows := make(map[string][]Window, len(snapshot.Windows))
	for _, window := range snapshot.Windows {
		if _, exists := orders[window.OrderID]; !exists || window.Round <= 0 {
			return ErrBadSnapshot
		}
		windows[window.OrderID] = append(windows[window.OrderID], window)
	}

	nextObjectionID := snapshot.NextObjectionID
	if nextObjectionID < len(objections) {
		nextObjectionID = len(objections)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = snapshot.Config
	s.now = snapshot.Now
	s.orders = orders
	s.objections = objections
	s.windows = windows
	s.remediations = append([]RemediationRecord(nil), snapshot.Remediations...)
	s.nextObjectionID = nextObjectionID
	return nil
}

type privacySnapshot struct {
	Version         int                 `json:"version"`
	Now             time.Time           `json:"now"`
	Config          ChangeConfig        `json:"config"`
	NextObjectionID int                 `json:"next_objection_id"`
	Orders          []ChangeOrder       `json:"orders"`
	Windows         []Window            `json:"windows"`
	Remediations    []RemediationRecord `json:"remediations"`
}

func (s *PrivacySubprocessorChangeOrder) ensureLocked() {
	if s.orders == nil {
		s.orders = make(map[string]*orderRecord)
	}
	if s.objections == nil {
		s.objections = make(map[string]*Objection)
	}
	if s.windows == nil {
		s.windows = make(map[string][]Window)
	}
	if s.now.IsZero() {
		s.now = time.Now()
	}
}

func (s *PrivacySubprocessorChangeOrder) copyOrderLocked(record *orderRecord) ChangeOrder {
	order := record.order
	order.Customers = append([]string(nil), record.order.Customers...)
	order.Children = append([]string(nil), record.order.Children...)
	order.Objections = make([]Objection, 0, len(record.objectionIDs))
	for _, objectionID := range record.objectionIDs {
		if objection := s.objections[objectionID]; objection != nil {
			order.Objections = append(order.Objections, cloneObjection(objection))
		}
	}
	if record.order.Remediation != nil {
		remediation := *record.order.Remediation
		order.Remediation = &remediation
	}
	return order
}

func (s *PrivacySubprocessorChangeOrder) findObjectionForCustomerLocked(record *orderRecord, customer string) *Objection {
	for _, objectionID := range record.objectionIDs {
		objection := s.objections[objectionID]
		if objection != nil && objection.Customer == customer {
			return objection
		}
	}
	return nil
}

func cloneObjection(objection *Objection) Objection {
	return *objection
}

func normalizeCustomers(customers []string, maxCustomers int) ([]string, error) {
	if len(customers) == 0 {
		return nil, ErrInvalidScope
	}
	normalized := make([]string, 0, len(customers))
	seen := make(map[string]struct{}, len(customers))
	for _, rawCustomer := range customers {
		customer := strings.TrimSpace(rawCustomer)
		if customer == "" {
			return nil, ErrInvalidScope
		}
		if _, exists := seen[customer]; exists {
			return nil, ErrInvalidScope
		}
		seen[customer] = struct{}{}
		normalized = append(normalized, customer)
	}
	if maxCustomers > 0 && len(normalized) > maxCustomers {
		return nil, ErrInvalidScope
	}
	return normalized, nil
}

func customerSet(customers []string) map[string]struct{} {
	set := make(map[string]struct{}, len(customers))
	for _, customer := range customers {
		set[customer] = struct{}{}
	}
	return set
}

func containsCustomer(customers []string, customer string) bool {
	for _, candidate := range customers {
		if candidate == customer {
			return true
		}
	}
	return false
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func scopesOverlap(left, right []string) bool {
	rightSet := customerSet(right)
	for _, customer := range left {
		if _, exists := rightSet[customer]; exists {
			return true
		}
	}
	return false
}

func removeString(values []string, value string) []string {
	result := values[:0]
	for _, candidate := range values {
		if candidate != value {
			result = append(result, candidate)
		}
	}
	return result
}

func windowDuration(duration time.Duration) time.Duration {
	if duration < 0 {
		return 0
	}
	return duration
}

func validRemediation(record RemediationRecord, orderID, customer string) bool {
	return strings.TrimSpace(record.OrderID) == orderID &&
		strings.TrimSpace(record.Customer) == customer &&
		strings.TrimSpace(record.Plan) != "" &&
		strings.TrimSpace(record.ApprovedBy) != ""
}

func validOrderState(state string) bool {
	switch state {
	case OrderStateDraft, OrderStateNotifying, OrderStateWindowSettling,
		OrderStateEffective, OrderStateFrozen, OrderStatePendingClose, OrderStateClosed:
		return true
	default:
		return false
	}
}

func validObjectionState(state string) bool {
	return state == ObjectionStateRaised || state == ObjectionStateReleased
}
