// Package task contains the emergency procurement ratification contract.
package task

import (
	"errors"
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
type ProcureEmergencyRatification struct{}

// NewProcureEmergencyRatification creates an empty emergency procurement service.
func NewProcureEmergencyRatification() *ProcureEmergencyRatification {
	return &ProcureEmergencyRatification{}
}

// CreateProvisional creates or returns the provisional order identified by key.
func (m *ProcureEmergencyRatification) CreateProvisional(key, sku string, quantity int, at time.Time) (*EmergencyOrder, error) {
	return nil, ErrNotImplemented
}

// Order places the purchase order while it is provisionally approved.
func (m *ProcureEmergencyRatification) Order(orderID string, at time.Time) error {
	return ErrNotImplemented
}

// Receive books an inbound quantity against the order.
func (m *ProcureEmergencyRatification) Receive(orderID string, quantity int, at time.Time) error {
	return ErrNotImplemented
}

// SubmitRatification submits the formal approval inside the ratification window.
func (m *ProcureEmergencyRatification) SubmitRatification(orderID, actor string, at time.Time) (*Ratification, error) {
	return nil, ErrNotImplemented
}

// ApproveRatification approves the pending ratification record.
func (m *ProcureEmergencyRatification) ApproveRatification(orderID, approver string, at time.Time) error {
	return ErrNotImplemented
}

// RejectRatification rejects the pending record and reverses the unreceived quantity.
func (m *ProcureEmergencyRatification) RejectRatification(orderID, reason string, at time.Time) (*Reversal, error) {
	return nil, ErrNotImplemented
}

// ExpireScan moves overdue provisional orders to pending revocation.
func (m *ProcureEmergencyRatification) ExpireScan(now time.Time) ([]string, error) {
	return nil, ErrNotImplemented
}

// StartReversal reverses the unreceived quantity of a pending revocation order.
func (m *ProcureEmergencyRatification) StartReversal(orderID, reason string, at time.Time) (*Reversal, error) {
	return nil, ErrNotImplemented
}

// OrderState reports the lifecycle state of one order.
func (m *ProcureEmergencyRatification) OrderState(orderID string) (OrderState, error) {
	return "", ErrNotImplemented
}

// RatificationState reports the lifecycle state of one ratification record.
func (m *ProcureEmergencyRatification) RatificationState(orderID string) (RatificationState, error) {
	return "", ErrNotImplemented
}

// QuantitySummary reports ordered, received and reversed quantities.
func (m *ProcureEmergencyRatification) QuantitySummary(orderID string) (ordered, received, reversed int, err error) {
	return 0, 0, 0, ErrNotImplemented
}

// OrderCount reports how many distinct orders are stored.
func (m *ProcureEmergencyRatification) OrderCount() int {
	return 0
}

// Ratifications returns the stored ratification records.
func (m *ProcureEmergencyRatification) Ratifications() []Ratification {
	return nil
}

// ExceptionLedger returns the received quantities that stay after reversal.
func (m *ProcureEmergencyRatification) ExceptionLedger() []ExceptionEntry {
	return nil
}

// DisposeException records how a reversed order's exception quantity is handled.
func (m *ProcureEmergencyRatification) DisposeException(orderID, resolution string, at time.Time) error {
	return ErrNotImplemented
}

// Snapshot captures orders, ratifications, reversals and exception entries.
func (m *ProcureEmergencyRatification) Snapshot() Snapshot {
	return Snapshot{}
}

// Restore replaces the current state with a previously captured snapshot.
func (m *ProcureEmergencyRatification) Restore(snapshot Snapshot) error {
	return ErrNotImplemented
}
