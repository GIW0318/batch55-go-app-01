// Package task contains the emergency procurement ratification contract.
package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// OrderState describes the lifecycle of an emergency purchase order.
type OrderState string

const (
	OrderProvisional       OrderState = "provisional"
	OrderNormal            OrderState = "normal"
	OrderPendingRevocation OrderState = "pending_revocation"
	OrderReversed          OrderState = "reversed"
)

// RatificationState describes the lifecycle of the ratification record.
type RatificationState string

const (
	RatificationPending  RatificationState = "pending"
	RatificationApproved RatificationState = "approved"
	RatificationRejected RatificationState = "rejected"
	RatificationExpired  RatificationState = "expired"
)

// Errors returned by the emergency procurement module.
var (
	ErrNotImplemented        = errors.New("procure emergency ratification: not implemented")
	ErrUnknownOrder          = errors.New("procure emergency ratification: unknown order")
	ErrInvalidOrderState     = errors.New("procure emergency ratification: invalid order state")
	ErrRatificationWindow    = errors.New("procure emergency ratification: ratification window closed")
	ErrNoRatification        = errors.New("procure emergency ratification: no ratification record")
	ErrRatificationDecided   = errors.New("procure emergency ratification: ratification already decided")
	ErrReceiptBlocked        = errors.New("procure emergency ratification: receipts are blocked")
	ErrQuantityExceeded      = errors.New("procure emergency ratification: received quantity exceeds ordered quantity")
	ErrReversalNotAllowed    = errors.New("procure emergency ratification: reversal is not allowed")
	ErrUnknownExceptionEntry = errors.New("procure emergency ratification: unknown exception entry")
)

// ratificationWindow is the fixed forty-eight hour provisional window.
const ratificationWindow = 48 * time.Hour

// EmergencyOrder is a purchase order created under provisional approval.
type EmergencyOrder struct {
	ID            string
	Key           string
	SKU           string
	Quantity      int
	Received      int
	State         OrderState
	ProvisionalAt time.Time
	Deadline      time.Time
}

// Ratification is the single formal approval record of one order.
type Ratification struct {
	ID          string
	OrderID     string
	Actor       string
	State       RatificationState
	SubmittedAt time.Time
	DecidedAt   time.Time
	Decider     string
	Reason      string
}

// Reversal records the quantity written back by a disposal action.
type Reversal struct {
	ID       string
	OrderID  string
	Quantity int
	Reason   string
	At       time.Time
}

// ExceptionEntry keeps the already received quantity after a reversal.
type ExceptionEntry struct {
	OrderID    string
	Quantity   int
	Reason     string
	At         time.Time
	Resolution string
}

// Snapshot is the restorable view of orders, ratifications and ledgers.
type Snapshot struct {
	Orders        map[string]EmergencyOrder
	Ratifications map[string]Ratification
	Reversals     []Reversal
	Exceptions    []ExceptionEntry
}

// ProcureEmergencyRatification owns provisional orders and their ratification.
type ProcureEmergencyRatification struct {
	mu            sync.Mutex
	orders        map[string]*EmergencyOrder
	orderIDs      []string
	keyIndex      map[string]string
	ratifications map[string]*Ratification
	reversals     map[string]*Reversal
	exceptions    []ExceptionEntry
	orderSeq      int
	ratSeq        int
	revSeq        int
}

// NewProcureEmergencyRatification creates an empty emergency procurement service.
func NewProcureEmergencyRatification() *ProcureEmergencyRatification {
	return &ProcureEmergencyRatification{
		orders:        make(map[string]*EmergencyOrder),
		keyIndex:      make(map[string]string),
		ratifications: make(map[string]*Ratification),
		reversals:     make(map[string]*Reversal),
	}
}

// CreateProvisional creates or returns the provisional order identified by key.
func (m *ProcureEmergencyRatification) CreateProvisional(key, sku string, quantity int, at time.Time) (*EmergencyOrder, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if id, ok := m.keyIndex[key]; ok {
		order := m.orders[id]
		dup := *order
		return &dup, nil
	}

	m.orderSeq++
	order := &EmergencyOrder{
		ID:            fmt.Sprintf("ORD-%06d", m.orderSeq),
		Key:           key,
		SKU:           sku,
		Quantity:      quantity,
		State:         OrderProvisional,
		ProvisionalAt: at,
		Deadline:      at.Add(ratificationWindow),
	}
	m.orders[order.ID] = order
	m.orderIDs = append(m.orderIDs, order.ID)
	m.keyIndex[key] = order.ID

	dup := *order
	return &dup, nil
}

// Order places the purchase order while it is provisionally approved.
func (m *ProcureEmergencyRatification) Order(orderID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return err
	}
	switch order.State {
	case OrderProvisional, OrderNormal:
		return nil
	default:
		return ErrInvalidOrderState
	}
}

// Receive books an inbound quantity against the order.
func (m *ProcureEmergencyRatification) Receive(orderID string, quantity int, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return err
	}
	switch order.State {
	case OrderProvisional, OrderNormal:
	case OrderPendingRevocation:
		return ErrReceiptBlocked
	default:
		return ErrInvalidOrderState
	}
	if order.Received+quantity > order.Quantity {
		return ErrQuantityExceeded
	}
	order.Received += quantity
	return nil
}

// SubmitRatification submits the formal approval inside the ratification window.
func (m *ProcureEmergencyRatification) SubmitRatification(orderID, actor string, at time.Time) (*Ratification, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return nil, err
	}
	switch order.State {
	case OrderReversed:
		return nil, ErrInvalidOrderState
	case OrderPendingRevocation:
		return nil, ErrRatificationWindow
	}
	if rat, ok := m.ratifications[orderID]; ok {
		dup := *rat
		return &dup, nil
	}
	if order.State == OrderProvisional && !at.Before(order.Deadline) {
		return nil, ErrRatificationWindow
	}

	m.ratSeq++
	rat := &Ratification{
		ID:          fmt.Sprintf("RAT-%06d", m.ratSeq),
		OrderID:     orderID,
		Actor:       actor,
		State:       RatificationPending,
		SubmittedAt: at,
	}
	m.ratifications[orderID] = rat

	dup := *rat
	return &dup, nil
}

// ApproveRatification approves the pending ratification record.
func (m *ProcureEmergencyRatification) ApproveRatification(orderID, approver string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return err
	}
	rat, err := m.getRatification(orderID)
	if err != nil {
		return err
	}
	if rat.State != RatificationPending {
		return ErrRatificationDecided
	}
	if order.State == OrderPendingRevocation {
		return ErrRatificationWindow
	}
	if order.State != OrderProvisional {
		return ErrInvalidOrderState
	}

	rat.State = RatificationApproved
	rat.DecidedAt = at
	rat.Decider = approver
	order.State = OrderNormal
	return nil
}

// RejectRatification rejects the pending record and reverses the unreceived quantity.
func (m *ProcureEmergencyRatification) RejectRatification(orderID, reason string, at time.Time) (*Reversal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return nil, err
	}
	rat, err := m.getRatification(orderID)
	if err != nil {
		return nil, err
	}
	if rat.State != RatificationPending {
		return nil, ErrRatificationDecided
	}
	if order.State != OrderProvisional {
		return nil, ErrInvalidOrderState
	}

	rat.State = RatificationRejected
	rat.DecidedAt = at
	rat.Reason = reason

	reversal := m.executeReversal(order, reason, at)
	dup := *reversal
	return &dup, nil
}

// ExpireScan moves overdue provisional orders to pending revocation.
func (m *ProcureEmergencyRatification) ExpireScan(now time.Time) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var moved []string
	for _, id := range m.orderIDs {
		order := m.orders[id]
		if order.State != OrderProvisional {
			continue
		}
		if now.Before(order.Deadline) {
			continue
		}
		order.State = OrderPendingRevocation
		moved = append(moved, id)
	}
	return moved, nil
}

// StartReversal reverses the unreceived quantity of a pending revocation order.
func (m *ProcureEmergencyRatification) StartReversal(orderID, reason string, at time.Time) (*Reversal, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return nil, err
	}
	if reversal, ok := m.reversals[orderID]; ok {
		dup := *reversal
		return &dup, nil
	}
	if order.State != OrderPendingRevocation {
		return nil, ErrReversalNotAllowed
	}

	reversal := m.executeReversal(order, reason, at)
	dup := *reversal
	return &dup, nil
}

// executeReversal writes back the unreceived quantity and parks the received
// quantity in the exception ledger. The caller must hold the lock.
func (m *ProcureEmergencyRatification) executeReversal(order *EmergencyOrder, reason string, at time.Time) *Reversal {
	m.revSeq++
	reversal := &Reversal{
		ID:       fmt.Sprintf("REV-%06d", m.revSeq),
		OrderID:  order.ID,
		Quantity: order.Quantity - order.Received,
		Reason:   reason,
		At:       at,
	}
	m.reversals[order.ID] = reversal
	if order.Received > 0 {
		m.exceptions = append(m.exceptions, ExceptionEntry{
			OrderID:  order.ID,
			Quantity: order.Received,
			Reason:   reason,
			At:       at,
		})
	}
	order.State = OrderReversed
	return reversal
}

// OrderState reports the lifecycle state of one order.
func (m *ProcureEmergencyRatification) OrderState(orderID string) (OrderState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return "", err
	}
	return order.State, nil
}

// RatificationState reports the lifecycle state of one ratification record.
func (m *ProcureEmergencyRatification) RatificationState(orderID string) (RatificationState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := m.getOrder(orderID); err != nil {
		return "", err
	}
	rat, err := m.getRatification(orderID)
	if err != nil {
		return "", err
	}
	return rat.State, nil
}

// QuantitySummary reports ordered, received and reversed quantities.
func (m *ProcureEmergencyRatification) QuantitySummary(orderID string) (ordered, received, reversed int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	order, err := m.getOrder(orderID)
	if err != nil {
		return 0, 0, 0, err
	}
	ordered = order.Quantity
	received = order.Received
	if reversal, ok := m.reversals[orderID]; ok {
		reversed = reversal.Quantity
	}
	return ordered, received, reversed, nil
}

// OrderCount reports how many distinct orders are stored.
func (m *ProcureEmergencyRatification) OrderCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.orders)
}

// Ratifications returns the stored ratification records.
func (m *ProcureEmergencyRatification) Ratifications() []Ratification {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]Ratification, 0, len(m.ratifications))
	for _, rat := range m.ratifications {
		out = append(out, *rat)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ExceptionLedger returns the received quantities that stay after reversal.
func (m *ProcureEmergencyRatification) ExceptionLedger() []ExceptionEntry {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]ExceptionEntry, len(m.exceptions))
	copy(out, m.exceptions)
	return out
}

// DisposeException records how a reversed order's exception quantity is handled.
func (m *ProcureEmergencyRatification) DisposeException(orderID, resolution string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i := range m.exceptions {
		if m.exceptions[i].OrderID == orderID {
			m.exceptions[i].Resolution = resolution
			return nil
		}
	}
	return ErrUnknownExceptionEntry
}

// Snapshot captures orders, ratifications, reversals and exception entries.
func (m *ProcureEmergencyRatification) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := Snapshot{
		Orders:        make(map[string]EmergencyOrder, len(m.orders)),
		Ratifications: make(map[string]Ratification, len(m.ratifications)),
		Reversals:     make([]Reversal, 0, len(m.reversals)),
		Exceptions:    make([]ExceptionEntry, len(m.exceptions)),
	}
	for id, order := range m.orders {
		snap.Orders[id] = *order
	}
	for orderID, rat := range m.ratifications {
		snap.Ratifications[orderID] = *rat
	}
	for _, id := range m.orderIDs {
		if reversal, ok := m.reversals[id]; ok {
			snap.Reversals = append(snap.Reversals, *reversal)
		}
	}
	copy(snap.Exceptions, m.exceptions)
	return snap
}

// Restore replaces the current state with a previously captured snapshot.
func (m *ProcureEmergencyRatification) Restore(snapshot Snapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	orders := make(map[string]*EmergencyOrder, len(snapshot.Orders))
	orderIDs := make([]string, 0, len(snapshot.Orders))
	keyIndex := make(map[string]string, len(snapshot.Orders))
	for id, order := range snapshot.Orders {
		dup := order
		orders[id] = &dup
		orderIDs = append(orderIDs, id)
		keyIndex[order.Key] = id
	}
	sort.Strings(orderIDs)

	ratifications := make(map[string]*Ratification, len(snapshot.Ratifications))
	for orderID, rat := range snapshot.Ratifications {
		dup := rat
		ratifications[orderID] = &dup
	}

	reversals := make(map[string]*Reversal, len(snapshot.Reversals))
	for _, reversal := range snapshot.Reversals {
		dup := reversal
		reversals[reversal.OrderID] = &dup
	}

	exceptions := make([]ExceptionEntry, len(snapshot.Exceptions))
	copy(exceptions, snapshot.Exceptions)

	m.orders = orders
	m.orderIDs = orderIDs
	m.keyIndex = keyIndex
	m.ratifications = ratifications
	m.reversals = reversals
	m.exceptions = exceptions
	m.orderSeq = maxIDSeq(orderIDs)
	m.ratSeq = maxIDSeq(ratificationIDs(ratifications))
	m.revSeq = maxIDSeq(reversalIDs(snapshot.Reversals))
	return nil
}

// getOrder looks up an order by id. The caller must hold the lock.
func (m *ProcureEmergencyRatification) getOrder(orderID string) (*EmergencyOrder, error) {
	order, ok := m.orders[orderID]
	if !ok {
		return nil, ErrUnknownOrder
	}
	return order, nil
}

// getRatification looks up the ratification of an order. The caller must hold the lock.
func (m *ProcureEmergencyRatification) getRatification(orderID string) (*Ratification, error) {
	rat, ok := m.ratifications[orderID]
	if !ok {
		return nil, ErrNoRatification
	}
	return rat, nil
}

// maxIDSeq returns the highest numeric suffix among formatted ids.
func maxIDSeq(ids []string) int {
	max := 0
	for _, id := range ids {
		var seq int
		if _, err := fmt.Sscanf(id, "%*3s-%d", &seq); err == nil && seq > max {
			max = seq
		}
	}
	return max
}

func ratificationIDs(ratifications map[string]*Ratification) []string {
	ids := make([]string, 0, len(ratifications))
	for _, rat := range ratifications {
		ids = append(ids, rat.ID)
	}
	return ids
}

func reversalIDs(reversals []Reversal) []string {
	ids := make([]string, 0, len(reversals))
	for _, reversal := range reversals {
		ids = append(ids, reversal.ID)
	}
	return ids
}
