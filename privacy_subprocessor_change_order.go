package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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

// PrivacySubprocessorChangeOrder owns change orders, objections and windows.
type PrivacySubprocessorChangeOrder struct {
	cfg ChangeConfig
	now time.Time
}

// NewPrivacySubprocessorChangeOrder builds an empty change-order service.
func NewPrivacySubprocessorChangeOrder(cfg ChangeConfig) *PrivacySubprocessorChangeOrder {
	return &PrivacySubprocessorChangeOrder{cfg: cfg}
}

// Config returns the limits and window length the service was built with.
func (s *PrivacySubprocessorChangeOrder) Config() ChangeConfig {
	return s.cfg
}

// SetNow sets the business clock used by window settlement and release.
func (s *PrivacySubprocessorChangeOrder) SetNow(now time.Time) {
	s.now = now
}

// RegisterOrder creates a draft change order for one customer scope.
func (s *PrivacySubprocessorChangeOrder) RegisterOrder(orderID, subprocessor string, customers []string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// Notify opens the objection window of a draft change order.
func (s *PrivacySubprocessorChangeOrder) Notify(orderID string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// RaiseObjection records one customer objection inside the open window.
func (s *PrivacySubprocessorChangeOrder) RaiseObjection(orderID, customer, reason string) (Objection, error) {
	return Objection{}, errNotImplemented
}

// SettleWindow settles the objection window into effective or frozen.
func (s *PrivacySubprocessorChangeOrder) SettleWindow(orderID string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// Split creates an explicit child change order from a parent order.
func (s *PrivacySubprocessorChangeOrder) Split(parentID, childID string, customers []string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// ApplyToCustomer introduces the subprocessor to one customer of an effective order.
func (s *PrivacySubprocessorChangeOrder) ApplyToCustomer(orderID, customer string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// ReleaseObjection releases a frozen customer with an approved remediation record.
func (s *PrivacySubprocessorChangeOrder) ReleaseObjection(objectionID string, record RemediationRecord) (Objection, error) {
	return Objection{}, errNotImplemented
}

// Close closes a parent order after every child has settled.
func (s *PrivacySubprocessorChangeOrder) Close(orderID string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// Objections returns every objection recorded on an order.
func (s *PrivacySubprocessorChangeOrder) Objections(orderID string) ([]Objection, error) {
	return nil, errNotImplemented
}

// Order returns a copy of one change order.
func (s *PrivacySubprocessorChangeOrder) Order(orderID string) (ChangeOrder, bool) {
	return ChangeOrder{}, false
}

// Children returns the child orders of one parent.
func (s *PrivacySubprocessorChangeOrder) Children(orderID string) ([]ChangeOrder, error) {
	return nil, errNotImplemented
}

// WithdrawChild withdraws one child order before it settles.
func (s *PrivacySubprocessorChangeOrder) WithdrawChild(childID string) (ChangeOrder, error) {
	return ChangeOrder{}, errNotImplemented
}

// Snapshot serialises orders, objections, windows and remediation records.
func (s *PrivacySubprocessorChangeOrder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (s *PrivacySubprocessorChangeOrder) Restore(data []byte) error {
	return errNotImplemented
}
