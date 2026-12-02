package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-org-05"
)

func newGrantUnit(t *testing.T) *impl.OrgUnitGrantRevocation {
	t.Helper()
	o := impl.NewOrgUnitGrantRevocation()
	if err := o.AddUnit("u1"); err != nil {
		t.Fatalf("AddUnit(u1): %v", err)
	}
	return o
}

func addUnitGrant(t *testing.T, o *impl.OrgUnitGrantRevocation, grantID, unitID, holderID, sourceID string) {
	t.Helper()
	if err := o.Grant(grantID, unitID, holderID, sourceID); err != nil {
		t.Fatalf("Grant(%s): %v", grantID, err)
	}
}

func submitRevocationOrder(t *testing.T, o *impl.OrgUnitGrantRevocation, orderID, unitID string) {
	t.Helper()
	if err := o.DraftOrder(orderID, unitID); err != nil {
		t.Fatalf("DraftOrder(%s): %v", orderID, err)
	}
	if err := o.SubmitOrder(orderID); err != nil {
		t.Fatalf("SubmitOrder(%s): %v", orderID, err)
	}
}

func activateRevocationOrder(t *testing.T, o *impl.OrgUnitGrantRevocation, orderID string) {
	t.Helper()
	if err := o.ActivateOrder(orderID); err != nil {
		t.Fatalf("ActivateOrder(%s): %v", orderID, err)
	}
}

func grantState(t *testing.T, o *impl.OrgUnitGrantRevocation, grantID string) impl.GrantState {
	t.Helper()
	state, err := o.GrantState(grantID)
	if err != nil {
		t.Fatalf("GrantState(%s): %v", grantID, err)
	}
	return state
}

func grantScope(t *testing.T, o *impl.OrgUnitGrantRevocation, grantID string) impl.Scope {
	t.Helper()
	scope, err := o.GrantScope(grantID)
	if err != nil {
		t.Fatalf("GrantScope(%s): %v", grantID, err)
	}
	return scope
}

func TestUnitGrantStartsValid(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	if state := grantState(t, o, "g-1"); state != impl.GrantValid {
		t.Fatalf("initial grant state = %v, want GrantValid", state)
	}
	if scope := grantScope(t, o, "g-1"); scope != impl.ScopeUnit {
		t.Fatalf("initial grant scope = %v, want ScopeUnit", scope)
	}
	allowed, err := o.CheckAccess("h-1", "u1")
	if err != nil {
		t.Fatalf("CheckAccess: %v", err)
	}
	if !allowed {
		t.Fatalf("CheckAccess before revocation = false, want true")
	}
}

func TestActivationDeniesBeforePropagationConverges(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	addUnitGrant(t, o, "g-2", "u1", "h-2", "")
	submitRevocationOrder(t, o, "o-1", "u1")
	activateRevocationOrder(t, o, "o-1")

	allowed, err := o.CheckAccess("h-1", "u1")
	if err != nil {
		t.Fatalf("CheckAccess after activation: %v", err)
	}
	if allowed {
		t.Fatalf("CheckAccess after activation = true, want false even before propagation converges")
	}
	for _, grantID := range []string{"g-1", "g-2"} {
		if state := grantState(t, o, grantID); state != impl.GrantPropagating {
			t.Fatalf("grant %s state after activation = %v, want GrantPropagating", grantID, state)
		}
	}
	if _, err := o.Propagate("o-1"); err != nil {
		t.Fatalf("Propagate: %v", err)
	}
	for _, grantID := range []string{"g-1", "g-2"} {
		if state := grantState(t, o, grantID); state != impl.GrantInvalid {
			t.Fatalf("grant %s state after propagation = %v, want GrantInvalid", grantID, state)
		}
	}
}

func TestPropagationInvalidatesDerivedBeforeSource(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "s", "u1", "h-1", "")
	addUnitGrant(t, o, "d1", "u1", "h-2", "s")
	addUnitGrant(t, o, "d2", "u1", "h-3", "d1")
	submitRevocationOrder(t, o, "o-1", "u1")
	activateRevocationOrder(t, o, "o-1")

	trace, err := o.Propagate("o-1")
	if err != nil {
		t.Fatalf("Propagate: %v", err)
	}
	if len(trace) != 3 {
		t.Fatalf("propagation trace = %v, want three grant identifiers", trace)
	}
	position := make(map[string]int, len(trace))
	for i, grantID := range trace {
		position[grantID] = i
	}
	if position["d2"] >= position["d1"] {
		t.Fatalf("trace = %v, want d2 before d1", trace)
	}
	if position["d1"] >= position["s"] {
		t.Fatalf("trace = %v, want d1 before source s", trace)
	}
	for _, grantID := range []string{"s", "d1", "d2"} {
		if state := grantState(t, o, grantID); state != impl.GrantInvalid {
			t.Fatalf("grant %s state = %v, want GrantInvalid", grantID, state)
		}
	}
}

func TestExemptGrantBecomesPersonalScope(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "s", "u1", "h-source", "")
	addUnitGrant(t, o, "e", "u1", "h-exempt", "s")
	if err := o.DraftOrder("o-1", "u1"); err != nil {
		t.Fatalf("DraftOrder: %v", err)
	}
	if err := o.AddExemption("o-1", "e"); err != nil {
		t.Fatalf("AddExemption: %v", err)
	}
	if err := o.SubmitOrder("o-1"); err != nil {
		t.Fatalf("SubmitOrder: %v", err)
	}
	activateRevocationOrder(t, o, "o-1")

	if state := grantState(t, o, "e"); state != impl.GrantExemptPersonal {
		t.Fatalf("exempt grant state = %v, want GrantExemptPersonal", state)
	}
	if scope := grantScope(t, o, "e"); scope != impl.ScopePersonal {
		t.Fatalf("exempt grant scope = %v, want ScopePersonal", scope)
	}
	allowed, err := o.CheckAccess("h-exempt", "u1")
	if err != nil {
		t.Fatalf("CheckAccess exempt holder: %v", err)
	}
	if allowed {
		t.Fatalf("personal-scope exemption still grants unit access, want false")
	}
	if state := grantState(t, o, "s"); state != impl.GrantPropagating {
		t.Fatalf("source grant state = %v, want GrantPropagating", state)
	}
}

func TestExemptionSurvivesSourceInvalidation(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "s", "u1", "h-source", "")
	addUnitGrant(t, o, "e", "u1", "h-exempt", "s")
	if err := o.DraftOrder("o-1", "u1"); err != nil {
		t.Fatalf("DraftOrder: %v", err)
	}
	if err := o.AddExemption("o-1", "e"); err != nil {
		t.Fatalf("AddExemption: %v", err)
	}
	if err := o.SubmitOrder("o-1"); err != nil {
		t.Fatalf("SubmitOrder: %v", err)
	}
	activateRevocationOrder(t, o, "o-1")
	if _, err := o.Propagate("o-1"); err != nil {
		t.Fatalf("Propagate: %v", err)
	}

	if state := grantState(t, o, "s"); state != impl.GrantInvalid {
		t.Fatalf("source grant state = %v, want GrantInvalid", state)
	}
	if state := grantState(t, o, "e"); state != impl.GrantExemptPersonal {
		t.Fatalf("exempt grant state after source invalidation = %v, want GrantExemptPersonal", state)
	}
	if scope := grantScope(t, o, "e"); scope != impl.ScopePersonal {
		t.Fatalf("exempt grant scope = %v, want ScopePersonal", scope)
	}
}

func TestInvalidatedGrantCannotBeRestoredInPlace(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	submitRevocationOrder(t, o, "o-1", "u1")
	activateRevocationOrder(t, o, "o-1")
	if _, err := o.Propagate("o-1"); err != nil {
		t.Fatalf("Propagate: %v", err)
	}
	if state := grantState(t, o, "g-1"); state != impl.GrantInvalid {
		t.Fatalf("grant state before regrant = %v, want GrantInvalid", state)
	}
	if err := o.Regrant("g-1", "g-1"); !errors.Is(err, impl.ErrGrantExists) {
		t.Fatalf("Regrant onto the invalidated identifier error = %v, want ErrGrantExists", err)
	}
	if state := grantState(t, o, "g-1"); state != impl.GrantInvalid {
		t.Fatalf("grant state after rejected regrant = %v, want GrantInvalid", state)
	}
}

func TestRegrantUsesANewIdentifier(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	submitRevocationOrder(t, o, "o-1", "u1")
	activateRevocationOrder(t, o, "o-1")
	if _, err := o.Propagate("o-1"); err != nil {
		t.Fatalf("Propagate: %v", err)
	}
	if err := o.Regrant("g-1", "g-2"); err != nil {
		t.Fatalf("Regrant: %v", err)
	}
	if state := grantState(t, o, "g-1"); state != impl.GrantInvalid {
		t.Fatalf("old grant state = %v, want GrantInvalid", state)
	}
	if state := grantState(t, o, "g-2"); state != impl.GrantValid {
		t.Fatalf("new grant state = %v, want GrantValid", state)
	}
	allowed, err := o.CheckAccess("h-1", "u1")
	if err != nil {
		t.Fatalf("CheckAccess after regrant: %v", err)
	}
	if !allowed {
		t.Fatalf("CheckAccess after regrant = false, want true through the new identifier")
	}
}

func TestSecondPendingOrderIsRejected(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	submitRevocationOrder(t, o, "o-1", "u1")
	if err := o.DraftOrder("o-2", "u1"); !errors.Is(err, impl.ErrOrderConflict) {
		t.Fatalf("second DraftOrder error = %v, want ErrOrderConflict", err)
	}
}

func TestWithdrawnOrderLeavesGrantsValid(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	submitRevocationOrder(t, o, "o-1", "u1")
	if err := o.WithdrawOrder("o-1"); err != nil {
		t.Fatalf("WithdrawOrder: %v", err)
	}
	if state, err := o.OrderState("o-1"); err != nil || state != impl.OrderWithdrawn {
		t.Fatalf("order state after withdrawal = %v, %v; want OrderWithdrawn", state, err)
	}
	if state := grantState(t, o, "g-1"); state != impl.GrantValid {
		t.Fatalf("grant state after withdrawal = %v, want GrantValid", state)
	}
	allowed, err := o.CheckAccess("h-1", "u1")
	if err != nil {
		t.Fatalf("CheckAccess after withdrawal: %v", err)
	}
	if !allowed {
		t.Fatalf("CheckAccess after withdrawal = false, want true")
	}
}

func TestOtherUnitGrantStaysValid(t *testing.T) {
	o := newGrantUnit(t)
	if err := o.AddUnit("u2"); err != nil {
		t.Fatalf("AddUnit(u2): %v", err)
	}
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	addUnitGrant(t, o, "g-2", "u2", "h-2", "")
	submitRevocationOrder(t, o, "o-1", "u1")
	activateRevocationOrder(t, o, "o-1")
	if _, err := o.Propagate("o-1"); err != nil {
		t.Fatalf("Propagate: %v", err)
	}

	if state := grantState(t, o, "g-2"); state != impl.GrantValid {
		t.Fatalf("other unit grant state = %v, want GrantValid", state)
	}
	allowed, err := o.CheckAccess("h-2", "u2")
	if err != nil {
		t.Fatalf("CheckAccess for other unit: %v", err)
	}
	if !allowed {
		t.Fatalf("CheckAccess for other unit = false, want true")
	}
}

func TestPersonalGrantStaysValidAndPersonal(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	if err := o.AddPersonalGrant("p-1", "h-1"); err != nil {
		t.Fatalf("AddPersonalGrant: %v", err)
	}
	submitRevocationOrder(t, o, "o-1", "u1")
	activateRevocationOrder(t, o, "o-1")
	if _, err := o.Propagate("o-1"); err != nil {
		t.Fatalf("Propagate: %v", err)
	}

	if state := grantState(t, o, "p-1"); state != impl.GrantValid {
		t.Fatalf("personal grant state = %v, want GrantValid", state)
	}
	if scope := grantScope(t, o, "p-1"); scope != impl.ScopePersonal {
		t.Fatalf("personal grant scope = %v, want ScopePersonal", scope)
	}
	allowed, err := o.CheckAccess("h-1", "u1")
	if err != nil {
		t.Fatalf("CheckAccess: %v", err)
	}
	if allowed {
		t.Fatalf("unit access still allowed after revocation, want false")
	}
}

func TestOrderStateTransitionsAreGuarded(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "g-1", "u1", "h-1", "")
	if err := o.DraftOrder("o-1", "u1"); err != nil {
		t.Fatalf("DraftOrder: %v", err)
	}
	if err := o.ActivateOrder("o-1"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("ActivateOrder on draft error = %v, want ErrOrderState", err)
	}
	if err := o.SubmitOrder("o-1"); err != nil {
		t.Fatalf("SubmitOrder: %v", err)
	}
	activateRevocationOrder(t, o, "o-1")
	if err := o.ActivateOrder("o-1"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("second ActivateOrder error = %v, want ErrOrderState", err)
	}
	if err := o.WithdrawOrder("o-1"); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("WithdrawOrder after activation error = %v, want ErrOrderState", err)
	}
	if state, err := o.OrderState("o-1"); err != nil || state != impl.OrderEffective {
		t.Fatalf("final order state = %v, %v; want OrderEffective", state, err)
	}
}

func TestExemptionFromAnotherUnitIsRejected(t *testing.T) {
	o := newGrantUnit(t)
	if err := o.AddUnit("u2"); err != nil {
		t.Fatalf("AddUnit(u2): %v", err)
	}
	addUnitGrant(t, o, "g-2", "u2", "h-2", "")
	if err := o.DraftOrder("o-1", "u1"); err != nil {
		t.Fatalf("DraftOrder: %v", err)
	}
	if err := o.AddExemption("o-1", "g-2"); !errors.Is(err, impl.ErrExemptionScope) {
		t.Fatalf("AddExemption for another unit error = %v, want ErrExemptionScope", err)
	}
}

func TestActivationLeavesNoUnitGrantValid(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "a", "u1", "h-1", "")
	addUnitGrant(t, o, "b", "u1", "h-2", "a")
	addUnitGrant(t, o, "c", "u1", "h-3", "")
	addUnitGrant(t, o, "e", "u1", "h-4", "a")
	if err := o.DraftOrder("o-1", "u1"); err != nil {
		t.Fatalf("DraftOrder: %v", err)
	}
	if err := o.AddExemption("o-1", "e"); err != nil {
		t.Fatalf("AddExemption: %v", err)
	}
	if err := o.SubmitOrder("o-1"); err != nil {
		t.Fatalf("SubmitOrder: %v", err)
	}
	activateRevocationOrder(t, o, "o-1")

	grants := o.GrantsInUnit("u1")
	if len(grants) != 4 {
		t.Fatalf("grants in unit = %v, want four identifiers", grants)
	}
	for _, grantID := range grants {
		state := grantState(t, o, grantID)
		if grantID == "e" {
			if state != impl.GrantExemptPersonal {
				t.Fatalf("exempt grant %s state = %v, want GrantExemptPersonal", grantID, state)
			}
			continue
		}
		if state != impl.GrantPropagating {
			t.Fatalf("grant %s state after activation = %v, want GrantPropagating", grantID, state)
		}
	}
	allowed, err := o.CheckAccess("h-1", "u1")
	if err != nil {
		t.Fatalf("CheckAccess: %v", err)
	}
	if allowed {
		t.Fatalf("CheckAccess after activation = true, want false")
	}
}

func TestPropagationIsIdempotentAndTerminal(t *testing.T) {
	o := newGrantUnit(t)
	addUnitGrant(t, o, "a", "u1", "h-1", "")
	addUnitGrant(t, o, "b", "u1", "h-2", "a")
	submitRevocationOrder(t, o, "o-1", "u1")
	activateRevocationOrder(t, o, "o-1")

	first, err := o.Propagate("o-1")
	if err != nil {
		t.Fatalf("first Propagate: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("first propagation trace = %v, want two grants", first)
	}
	second, err := o.Propagate("o-1")
	if err != nil {
		t.Fatalf("second Propagate: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("second propagation trace = %v, want empty", second)
	}
	for _, grantID := range []string{"a", "b"} {
		if state := grantState(t, o, grantID); state != impl.GrantInvalid {
			t.Fatalf("grant %s state = %v, want GrantInvalid", grantID, state)
		}
	}
	if state, err := o.OrderState("o-1"); err != nil || state != impl.OrderEffective {
		t.Fatalf("order state = %v, %v; want OrderEffective", state, err)
	}
	allowed, err := o.CheckAccess("h-1", "u1")
	if err != nil {
		t.Fatalf("CheckAccess: %v", err)
	}
	if allowed {
		t.Fatalf("CheckAccess after propagation = true, want false")
	}
}
