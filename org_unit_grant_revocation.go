package task

import "errors"

var errNotImplemented = errors.New("not implemented")

var (
	ErrUnitNotFound       = errors.New("org unit not found")
	ErrUnitExists         = errors.New("org unit already exists")
	ErrGrantNotFound      = errors.New("grant not found")
	ErrGrantExists        = errors.New("grant identifier already exists")
	ErrGrantState         = errors.New("grant state conflict")
	ErrGrantSource        = errors.New("invalid grant source")
	ErrOrderNotFound      = errors.New("revocation order not found")
	ErrOrderConflict      = errors.New("another unactivated order exists for the unit")
	ErrOrderState         = errors.New("revocation order state conflict")
	ErrExemptionScope     = errors.New("exemption grant is outside the order unit")
	ErrExemptionState     = errors.New("exemption grant is not active")
	ErrPropagationPending = errors.New("propagation has not converged")
)

// Scope is the authorization scope of one grant.
type Scope int

const (
	ScopeUnit Scope = iota
	ScopePersonal
)

// GrantState is the lifecycle state of one scoped grant.
type GrantState int

const (
	GrantValid GrantState = iota
	GrantPropagating
	GrantInvalid
	GrantExemptPersonal
)

// OrderState is the lifecycle state of one unit revocation order.
type OrderState int

const (
	OrderDraft OrderState = iota
	OrderPending
	OrderEffective
	OrderWithdrawn
)

// ScopedGrant is one authorization bound either to a unit scope or to a
// holder's personal scope.
type ScopedGrant struct {
	ID       string
	UnitID   string
	HolderID string
	Scope    Scope
	SourceID string
	State    GrantState
}

// UnitRevocationOrder is one revocation order of an org unit.
type UnitRevocationOrder struct {
	ID          string
	UnitID      string
	State       OrderState
	Exemptions  []string
	ActivatedAt int64
}

// OrgUnitGrantRevocation owns org units, scoped grants, revocation orders and
// the grant reference graph.
type OrgUnitGrantRevocation struct {
	units  map[string]bool
	grants map[string]*ScopedGrant
	orders map[string]*UnitRevocationOrder
}

// NewOrgUnitGrantRevocation creates an empty grant registry.
func NewOrgUnitGrantRevocation() *OrgUnitGrantRevocation {
	return &OrgUnitGrantRevocation{}
}

// AddUnit registers an org unit.
func (o *OrgUnitGrantRevocation) AddUnit(unitID string) error {
	return errNotImplemented
}

// Grant creates a unit-scope grant, optionally derived from sourceID.
func (o *OrgUnitGrantRevocation) Grant(grantID, unitID, holderID, sourceID string) error {
	return errNotImplemented
}

// AddPersonalGrant creates a holder's personal grant outside unit scopes.
func (o *OrgUnitGrantRevocation) AddPersonalGrant(grantID, holderID string) error {
	return errNotImplemented
}

// DraftOrder opens a draft revocation order for one unit.
func (o *OrgUnitGrantRevocation) DraftOrder(orderID, unitID string) error {
	return errNotImplemented
}

// AddExemption adds one grant to the order's exemption list.
func (o *OrgUnitGrantRevocation) AddExemption(orderID, grantID string) error {
	return errNotImplemented
}

// SubmitOrder moves a draft order to the pending effective state.
func (o *OrgUnitGrantRevocation) SubmitOrder(orderID string) error {
	return errNotImplemented
}

// ActivateOrder makes the order effective for all grants of its unit.
func (o *OrgUnitGrantRevocation) ActivateOrder(orderID string) error {
	return errNotImplemented
}

// WithdrawOrder withdraws an unactivated order.
func (o *OrgUnitGrantRevocation) WithdrawOrder(orderID string) error {
	return errNotImplemented
}

// Propagate converges grant invalidation from derived grants to sources and
// returns the invalidation trace.
func (o *OrgUnitGrantRevocation) Propagate(orderID string) ([]string, error) {
	return nil, errNotImplemented
}

// GrantState returns the lifecycle state of one grant.
func (o *OrgUnitGrantRevocation) GrantState(grantID string) (GrantState, error) {
	return GrantValid, errNotImplemented
}

// GrantScope returns the effective scope of one grant.
func (o *OrgUnitGrantRevocation) GrantScope(grantID string) (Scope, error) {
	return ScopeUnit, errNotImplemented
}

// CheckAccess reports whether a holder has an active unit-scope grant.
func (o *OrgUnitGrantRevocation) CheckAccess(holderID, unitID string) (bool, error) {
	return false, errNotImplemented
}

// Regrant issues a new grant identifier after an old grant was invalidated.
func (o *OrgUnitGrantRevocation) Regrant(oldGrantID, newGrantID string) error {
	return errNotImplemented
}

// OrderState returns the lifecycle state of one revocation order.
func (o *OrgUnitGrantRevocation) OrderState(orderID string) (OrderState, error) {
	return OrderDraft, errNotImplemented
}

// GrantsInUnit returns every grant identifier bound to a unit, sorted.
func (o *OrgUnitGrantRevocation) GrantsInUnit(unitID string) []string {
	return nil
}
