package task

import (
	"errors"
	"sort"
	"sync"
	"time"
)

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

	snapshot   []string
	trace      []string
	propagated bool
}

// OrgUnitGrantRevocation owns org units, scoped grants, revocation orders and
// the grant reference graph.
type OrgUnitGrantRevocation struct {
	mu     sync.Mutex
	units  map[string]struct{}
	grants map[string]*ScopedGrant
	orders map[string]*UnitRevocationOrder
}

// NewOrgUnitGrantRevocation creates an empty grant registry.
func NewOrgUnitGrantRevocation() *OrgUnitGrantRevocation {
	return &OrgUnitGrantRevocation{
		units:  make(map[string]struct{}),
		grants: make(map[string]*ScopedGrant),
		orders: make(map[string]*UnitRevocationOrder),
	}
}

// AddUnit registers an org unit.
func (o *OrgUnitGrantRevocation) AddUnit(unitID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if unitID == "" {
		return ErrUnitNotFound
	}
	if _, exists := o.units[unitID]; exists {
		return ErrUnitExists
	}
	o.units[unitID] = struct{}{}
	return nil
}

// Grant creates a unit-scope grant, optionally derived from sourceID.
func (o *OrgUnitGrantRevocation) Grant(grantID, unitID, holderID, sourceID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if grantID == "" {
		return ErrGrantExists
	}
	if _, exists := o.grants[grantID]; exists {
		return ErrGrantExists
	}
	if _, ok := o.units[unitID]; !ok {
		return ErrUnitNotFound
	}
	if o.hasActiveRevocationLocked(unitID) {
		return ErrOrderState
	}
	if sourceID != "" {
		if _, ok := o.grants[sourceID]; !ok {
			return ErrGrantSource
		}
	}

	o.grants[grantID] = &ScopedGrant{
		ID:       grantID,
		UnitID:   unitID,
		HolderID: holderID,
		Scope:    ScopeUnit,
		SourceID: sourceID,
		State:    GrantValid,
	}
	return nil
}

// AddPersonalGrant creates a holder's personal grant outside unit scopes.
func (o *OrgUnitGrantRevocation) AddPersonalGrant(grantID, holderID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if grantID == "" {
		return ErrGrantExists
	}
	if _, exists := o.grants[grantID]; exists {
		return ErrGrantExists
	}
	o.grants[grantID] = &ScopedGrant{
		ID:       grantID,
		HolderID: holderID,
		Scope:    ScopePersonal,
		State:    GrantValid,
	}
	return nil
}

// DraftOrder opens a draft revocation order for one unit.
func (o *OrgUnitGrantRevocation) DraftOrder(orderID, unitID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if orderID == "" {
		return ErrOrderConflict
	}
	if _, exists := o.orders[orderID]; exists {
		return ErrOrderConflict
	}
	if _, ok := o.units[unitID]; !ok {
		return ErrUnitNotFound
	}
	for _, order := range o.orders {
		if order.UnitID == unitID && (order.State == OrderDraft || order.State == OrderPending) {
			return ErrOrderConflict
		}
	}

	o.orders[orderID] = &UnitRevocationOrder{
		ID:     orderID,
		UnitID: unitID,
		State:  OrderDraft,
	}
	return nil
}

// AddExemption adds one grant to the order's exemption list.
func (o *OrgUnitGrantRevocation) AddExemption(orderID, grantID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	order, ok := o.orders[orderID]
	if !ok {
		return ErrOrderNotFound
	}
	if order.State != OrderDraft && order.State != OrderPending {
		return ErrOrderState
	}
	grant, ok := o.grants[grantID]
	if !ok {
		return ErrGrantNotFound
	}
	if grant.UnitID != order.UnitID || grant.Scope != ScopeUnit {
		return ErrExemptionScope
	}
	if grant.State != GrantValid {
		return ErrExemptionState
	}
	for _, exemptID := range order.Exemptions {
		if exemptID == grantID {
			return nil
		}
	}
	order.Exemptions = append(order.Exemptions, grantID)
	return nil
}

// SubmitOrder moves a draft order to the pending effective state.
func (o *OrgUnitGrantRevocation) SubmitOrder(orderID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	order, ok := o.orders[orderID]
	if !ok {
		return ErrOrderNotFound
	}
	if order.State != OrderDraft {
		return ErrOrderState
	}
	order.State = OrderPending
	return nil
}

// ActivateOrder makes the order effective for all grants of its unit.
func (o *OrgUnitGrantRevocation) ActivateOrder(orderID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	order, ok := o.orders[orderID]
	if !ok {
		return ErrOrderNotFound
	}
	if order.State != OrderPending {
		return ErrOrderState
	}

	exemptions := make(map[string]struct{}, len(order.Exemptions))
	for _, exemptID := range order.Exemptions {
		grant, exists := o.grants[exemptID]
		if !exists {
			return ErrGrantNotFound
		}
		if grant.UnitID != order.UnitID || grant.Scope != ScopeUnit {
			return ErrExemptionScope
		}
		if grant.State != GrantValid {
			return ErrExemptionState
		}
		exemptions[exemptID] = struct{}{}
	}

	snapshot := make([]string, 0)
	for grantID, grant := range o.grants {
		if grant.UnitID == order.UnitID && grant.Scope == ScopeUnit {
			snapshot = append(snapshot, grantID)
		}
	}
	sort.Strings(snapshot)

	order.State = OrderEffective
	order.ActivatedAt = time.Now().Unix()
	order.snapshot = snapshot
	order.trace = nil
	order.propagated = false

	for _, grantID := range snapshot {
		grant := o.grants[grantID]
		if _, exempt := exemptions[grantID]; exempt {
			grant.Scope = ScopePersonal
			grant.State = GrantExemptPersonal
			continue
		}
		if grant.State == GrantValid {
			grant.State = GrantPropagating
		}
	}
	return nil
}

// WithdrawOrder withdraws an unactivated order.
func (o *OrgUnitGrantRevocation) WithdrawOrder(orderID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	order, ok := o.orders[orderID]
	if !ok {
		return ErrOrderNotFound
	}
	if order.State != OrderPending {
		return ErrOrderState
	}
	order.State = OrderWithdrawn
	return nil
}

// Propagate converges grant invalidation from derived grants to sources and
// returns the invalidation trace.
func (o *OrgUnitGrantRevocation) Propagate(orderID string) ([]string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	order, ok := o.orders[orderID]
	if !ok {
		return nil, ErrOrderNotFound
	}
	if order.State != OrderEffective {
		return nil, ErrOrderState
	}
	if order.propagated {
		return []string{}, nil
	}

	pending := make(map[string]*ScopedGrant)
	for _, grantID := range order.snapshot {
		grant := o.grants[grantID]
		if grant != nil && grant.State == GrantPropagating {
			pending[grantID] = grant
		}
	}

	trace := make([]string, 0, len(pending))
	for len(pending) > 0 {
		progressed := false
		candidates := make([]string, 0, len(pending))
		for grantID := range pending {
			candidates = append(candidates, grantID)
		}
		sort.Strings(candidates)

		for _, grantID := range candidates {
			grant := pending[grantID]
			if grant == nil || grant.State != GrantPropagating {
				delete(pending, grantID)
				continue
			}
			if !o.descendantsConvergedLocked(grantID) {
				continue
			}
			grant.State = GrantInvalid
			trace = append(trace, grantID)
			delete(pending, grantID)
			progressed = true
		}

		if !progressed {
			return nil, ErrPropagationPending
		}
	}

	order.trace = trace
	order.propagated = true
	return append([]string(nil), trace...), nil
}

// GrantState returns the lifecycle state of one grant.
func (o *OrgUnitGrantRevocation) GrantState(grantID string) (GrantState, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	grant, ok := o.grants[grantID]
	if !ok {
		return GrantValid, ErrGrantNotFound
	}
	return grant.State, nil
}

// GrantScope returns the effective scope of one grant.
func (o *OrgUnitGrantRevocation) GrantScope(grantID string) (Scope, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	grant, ok := o.grants[grantID]
	if !ok {
		return ScopeUnit, ErrGrantNotFound
	}
	return grant.Scope, nil
}

// CheckAccess reports whether a holder has an active unit-scope grant.
func (o *OrgUnitGrantRevocation) CheckAccess(holderID, unitID string) (bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	for _, grant := range o.grants {
		if grant.HolderID == holderID &&
			grant.UnitID == unitID &&
			grant.Scope == ScopeUnit &&
			grant.State == GrantValid {
			return true, nil
		}
	}
	return false, nil
}

// Regrant issues a new grant identifier after an old grant was invalidated.
func (o *OrgUnitGrantRevocation) Regrant(oldGrantID, newGrantID string) error {
	o.mu.Lock()
	defer o.mu.Unlock()

	old, ok := o.grants[oldGrantID]
	if !ok {
		return ErrGrantNotFound
	}
	if old.State != GrantInvalid {
		return ErrGrantState
	}
	if newGrantID == "" {
		return ErrGrantExists
	}
	if _, exists := o.grants[newGrantID]; exists {
		return ErrGrantExists
	}

	o.grants[newGrantID] = &ScopedGrant{
		ID:       newGrantID,
		UnitID:   old.UnitID,
		HolderID: old.HolderID,
		Scope:    ScopeUnit,
		SourceID: old.SourceID,
		State:    GrantValid,
	}
	return nil
}

// OrderState returns the lifecycle state of one revocation order.
func (o *OrgUnitGrantRevocation) OrderState(orderID string) (OrderState, error) {
	o.mu.Lock()
	defer o.mu.Unlock()

	order, ok := o.orders[orderID]
	if !ok {
		return OrderDraft, ErrOrderNotFound
	}
	return order.State, nil
}

// GrantsInUnit returns every grant identifier bound to a unit, sorted.
func (o *OrgUnitGrantRevocation) GrantsInUnit(unitID string) []string {
	o.mu.Lock()
	defer o.mu.Unlock()

	grantIDs := make([]string, 0)
	for grantID, grant := range o.grants {
		if grant.UnitID == unitID {
			grantIDs = append(grantIDs, grantID)
		}
	}
	sort.Strings(grantIDs)
	return grantIDs
}

func (o *OrgUnitGrantRevocation) hasActiveRevocationLocked(unitID string) bool {
	for _, order := range o.orders {
		if order.UnitID == unitID && order.State == OrderEffective {
			return true
		}
	}
	return false
}

// descendantsConvergedLocked reports whether every same-unit descendant in
// the reference graph has reached a terminal invalidation/exemption state.
func (o *OrgUnitGrantRevocation) descendantsConvergedLocked(rootID string) bool {
	visited := make(map[string]struct{})
	queue := []string{rootID}
	for len(queue) > 0 {
		parentID := queue[0]
		queue = queue[1:]

		for childID, child := range o.grants {
			if child.SourceID != parentID {
				continue
			}
			if _, seen := visited[childID]; seen {
				continue
			}
			if child.UnitID != o.grants[parentID].UnitID {
				continue
			}
			if child.State != GrantInvalid && child.State != GrantExemptPersonal {
				return false
			}
			visited[childID] = struct{}{}
			queue = append(queue, childID)
		}
	}
	return true
}
