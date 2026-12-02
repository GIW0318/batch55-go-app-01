package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-09"
)

var orgBase = time.Date(2026, 4, 6, 9, 0, 0, 0, time.UTC)

func newOrg() *impl.OrgOffboardingRevocation {
	o := impl.NewOrgOffboardingRevocation(impl.OffboardingConfig{
		ConfirmTimeout:  48 * time.Hour,
		MaxEntitlements: 20,
	})
	o.SetNow(orgBase)
	return o
}

func defaultEntitlements() []impl.Entitlement {
	return []impl.Entitlement{
		{ID: "ent-mail", System: "mail", OwnerID: "owner-mail"},
		{ID: "ent-vpn", System: "vpn", OwnerID: "owner-vpn"},
		{ID: "ent-repo", System: "repo", OwnerID: "owner-repo"},
	}
}

func initiateCase(t *testing.T, o *impl.OrgOffboardingRevocation) impl.OffboardingCase {
	t.Helper()
	c, err := o.Initiate("emp-1", defaultEntitlements(), orgBase)
	if err != nil {
		t.Fatalf("Initiate failed: %v", err)
	}
	if c == nil {
		t.Fatal("Initiate returned a nil case")
	}
	return *c
}

func initiateWith(t *testing.T, o *impl.OrgOffboardingRevocation, employeeID string, entitlements []impl.Entitlement) impl.OffboardingCase {
	t.Helper()
	c, err := o.Initiate(employeeID, entitlements, orgBase)
	if err != nil {
		t.Fatalf("Initiate(%q) failed: %v", employeeID, err)
	}
	if c == nil {
		t.Fatalf("Initiate(%q) returned a nil case", employeeID)
	}
	return *c
}

func expandCase(t *testing.T, o *impl.OrgOffboardingRevocation, caseID string) []impl.RevocationItem {
	t.Helper()
	items, err := o.Expand(caseID)
	if err != nil {
		t.Fatalf("Expand(%q) failed: %v", caseID, err)
	}
	return items
}

func itemIDFor(t *testing.T, o *impl.OrgOffboardingRevocation, caseID, entitlementID string) string {
	t.Helper()
	for _, item := range expandCase(t, o, caseID) {
		if item.EntitlementID == entitlementID {
			return item.ID
		}
	}
	t.Fatalf("entitlement %q has no revocation item in case %q", entitlementID, caseID)
	return ""
}

func itemStatus(t *testing.T, o *impl.OrgOffboardingRevocation, caseID, entitlementID string) string {
	t.Helper()
	itemID := itemIDFor(t, o, caseID, entitlementID)
	state, ok := o.ItemState(caseID, itemID)
	if !ok {
		t.Fatalf("ItemState(%q, %q) not found", caseID, itemID)
	}
	return state
}

func caseOf(t *testing.T, o *impl.OrgOffboardingRevocation, caseID string) impl.OffboardingCase {
	t.Helper()
	c, ok := o.Case(caseID)
	if !ok {
		t.Fatalf("Case(%q) not found", caseID)
	}
	return c
}

func TestInitiateExpandsEveryEntitlement(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)

	if c.EmployeeID != "emp-1" || c.Status != impl.CaseRevoking {
		t.Fatalf("case = employee %q status %q, want emp-1/revoking", c.EmployeeID, c.Status)
	}
	items := expandCase(t, o, c.ID)
	if len(items) != 3 {
		t.Fatalf("expanded %d revocation items, want 3", len(items))
	}
	bySystem := map[string]impl.RevocationItem{}
	for _, item := range items {
		bySystem[item.System] = item
		if item.Status != impl.ItemPendingConfirmation {
			t.Fatalf("item %q status = %q, want %q", item.ID, item.Status, impl.ItemPendingConfirmation)
		}
		if !item.AssignedAt.Equal(orgBase) {
			t.Fatalf("item %q assigned at %v, want %v", item.ID, item.AssignedAt, orgBase)
		}
	}
	for _, system := range []string{"mail", "vpn", "repo"} {
		if _, ok := bySystem[system]; !ok {
			t.Fatalf("system %q has no revocation item", system)
		}
	}
	if bySystem["mail"].OwnerID != "owner-mail" || bySystem["vpn"].OwnerID != "owner-vpn" {
		t.Fatalf("owners = mail %q vpn %q", bySystem["mail"].OwnerID, bySystem["vpn"].OwnerID)
	}
}

func TestInitiateRejectsDuplicateEntitlement(t *testing.T) {
	o := newOrg()
	entitlements := []impl.Entitlement{
		{ID: "ent-mail", System: "mail", OwnerID: "owner-mail"},
		{ID: "ent-mail", System: "mail-archive", OwnerID: "owner-mail"},
	}
	_, err := o.Initiate("emp-1", entitlements, orgBase)
	if !errors.Is(err, impl.ErrDuplicateEntitlement) {
		t.Fatalf("duplicate entitlement error = %v, want ErrDuplicateEntitlement", err)
	}
}

func TestConfirmByAssignedOwnerRevokes(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	itemID := itemIDFor(t, o, c.ID, "ent-mail")

	if err := o.ConfirmRevoked(c.ID, itemID, "owner-mail"); err != nil {
		t.Fatalf("ConfirmRevoked failed: %v", err)
	}
	if got := itemStatus(t, o, c.ID, "ent-mail"); got != impl.ItemRevoked {
		t.Fatalf("item status = %q, want %q", got, impl.ItemRevoked)
	}
}

func TestConfirmRejectsWrongOwner(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	itemID := itemIDFor(t, o, c.ID, "ent-mail")

	err := o.ConfirmRevoked(c.ID, itemID, "owner-vpn")
	if !errors.Is(err, impl.ErrWrongOwner) {
		t.Fatalf("wrong owner confirmation error = %v, want ErrWrongOwner", err)
	}
	if got := itemStatus(t, o, c.ID, "ent-mail"); got != impl.ItemPendingConfirmation {
		t.Fatalf("item status = %q, want %q", got, impl.ItemPendingConfirmation)
	}
}

func TestEscalateBeforeTimeoutRejected(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	itemID := itemIDFor(t, o, c.ID, "ent-vpn")

	err := o.Escalate(c.ID, itemID)
	if !errors.Is(err, impl.ErrNotDue) {
		t.Fatalf("early escalation error = %v, want ErrNotDue", err)
	}
	if got := itemStatus(t, o, c.ID, "ent-vpn"); got != impl.ItemPendingConfirmation {
		t.Fatalf("item status = %q, want %q", got, impl.ItemPendingConfirmation)
	}
}

func TestEscalateAfterTimeoutMarksEscalated(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	itemID := itemIDFor(t, o, c.ID, "ent-vpn")

	o.SetNow(orgBase.Add(48 * time.Hour))
	if err := o.Escalate(c.ID, itemID); err != nil {
		t.Fatalf("Escalate after timeout failed: %v", err)
	}
	if got := itemStatus(t, o, c.ID, "ent-vpn"); got != impl.ItemEscalated {
		t.Fatalf("item status = %q, want %q", got, impl.ItemEscalated)
	}
}

func TestReassignReturnsEscalatedToPending(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	itemID := itemIDFor(t, o, c.ID, "ent-vpn")
	o.SetNow(orgBase.Add(48 * time.Hour))
	if err := o.Escalate(c.ID, itemID); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}

	o.SetNow(orgBase.Add(49 * time.Hour))
	if err := o.Reassign(c.ID, itemID, "owner-backup"); err != nil {
		t.Fatalf("Reassign failed: %v", err)
	}
	if got := itemStatus(t, o, c.ID, "ent-vpn"); got != impl.ItemPendingConfirmation {
		t.Fatalf("item status after reassign = %q, want %q", got, impl.ItemPendingConfirmation)
	}
	if err := o.ConfirmRevoked(c.ID, itemID, "owner-vpn"); !errors.Is(err, impl.ErrWrongOwner) {
		t.Fatalf("old owner confirmation error = %v, want ErrWrongOwner", err)
	}
	if err := o.ConfirmRevoked(c.ID, itemID, "owner-backup"); err != nil {
		t.Fatalf("new owner confirmation failed: %v", err)
	}
	if got := itemStatus(t, o, c.ID, "ent-vpn"); got != impl.ItemRevoked {
		t.Fatalf("item status = %q, want %q", got, impl.ItemRevoked)
	}
}

func TestCloseRejectedWithUnconfirmedItems(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	if err := o.ConfirmRevoked(c.ID, itemIDFor(t, o, c.ID, "ent-mail"), "owner-mail"); err != nil {
		t.Fatalf("ConfirmRevoked failed: %v", err)
	}

	check, err := o.CheckClosure(c.ID)
	if err != nil {
		t.Fatalf("CheckClosure failed: %v", err)
	}
	if check.CanClose {
		t.Fatal("closure allowed with two unconfirmed items")
	}
	if len(check.Missing) != 2 {
		t.Fatalf("missing items = %v, want two entries", check.Missing)
	}
	if err := o.Close(c.ID); !errors.Is(err, impl.ErrUnconfirmedItems) {
		t.Fatalf("Close error = %v, want ErrUnconfirmedItems", err)
	}
	if got := caseOf(t, o, c.ID).Status; got != impl.CaseRevoking {
		t.Fatalf("case status after rejected close = %q, want %q", got, impl.CaseRevoking)
	}
}

func TestCloseAllowedWhenAllItemsRevoked(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	for _, entitlement := range defaultEntitlements() {
		itemID := itemIDFor(t, o, c.ID, entitlement.ID)
		if err := o.ConfirmRevoked(c.ID, itemID, entitlement.OwnerID); err != nil {
			t.Fatalf("ConfirmRevoked(%q) failed: %v", entitlement.ID, err)
		}
	}

	check, err := o.CheckClosure(c.ID)
	if err != nil {
		t.Fatalf("CheckClosure failed: %v", err)
	}
	if !check.CanClose || len(check.Missing) != 0 {
		t.Fatalf("closure check = can_close %v missing %v, want true/[]", check.CanClose, check.Missing)
	}
	if err := o.Close(c.ID); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if got := caseOf(t, o, c.ID).Status; got != impl.CaseClosedState {
		t.Fatalf("case status = %q, want %q", got, impl.CaseClosedState)
	}
}

func TestIsolateRequiresFutureExpiry(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	itemID := itemIDFor(t, o, c.ID, "ent-repo")

	err := o.Isolate(c.ID, itemID, orgBase.Add(-time.Hour))
	if !errors.Is(err, impl.ErrInvalidIsolation) {
		t.Fatalf("isolation with past expiry error = %v, want ErrInvalidIsolation", err)
	}
	if got := itemStatus(t, o, c.ID, "ent-repo"); got != impl.ItemPendingConfirmation {
		t.Fatalf("item status = %q, want %q", got, impl.ItemPendingConfirmation)
	}
}

func TestIsolatedItemCountsForClosure(t *testing.T) {
	o := newOrg()
	entitlements := []impl.Entitlement{
		{ID: "ent-mail", System: "mail", OwnerID: "owner-mail"},
		{ID: "ent-repo", System: "repo", OwnerID: "owner-repo"},
	}
	c := initiateWith(t, o, "emp-2", entitlements)
	if err := o.ConfirmRevoked(c.ID, itemIDFor(t, o, c.ID, "ent-mail"), "owner-mail"); err != nil {
		t.Fatalf("ConfirmRevoked failed: %v", err)
	}
	repoItem := itemIDFor(t, o, c.ID, "ent-repo")
	if err := o.Isolate(c.ID, repoItem, orgBase.Add(72*time.Hour)); err != nil {
		t.Fatalf("Isolate failed: %v", err)
	}

	check, err := o.CheckClosure(c.ID)
	if err != nil {
		t.Fatalf("CheckClosure failed: %v", err)
	}
	if !check.CanClose {
		t.Fatalf("closure rejected with isolated item, missing %v", check.Missing)
	}
	if len(check.Isolated) != 1 || check.Isolated[0] != repoItem {
		t.Fatalf("isolated items = %v, want [%q]", check.Isolated, repoItem)
	}
	if err := o.Close(c.ID); err != nil {
		t.Fatalf("Close with isolated item failed: %v", err)
	}
}

func TestIsolationBeforeExpiryStaysIsolated(t *testing.T) {
	o := newOrg()
	entitlements := []impl.Entitlement{
		{ID: "ent-repo", System: "repo", OwnerID: "owner-repo"},
	}
	c := initiateWith(t, o, "emp-3", entitlements)
	itemID := itemIDFor(t, o, c.ID, "ent-repo")
	if err := o.Isolate(c.ID, itemID, orgBase.Add(24*time.Hour)); err != nil {
		t.Fatalf("Isolate failed: %v", err)
	}

	o.SetNow(orgBase.Add(time.Hour))
	revoked, err := o.ProcessIsolationExpiry()
	if err != nil {
		t.Fatalf("ProcessIsolationExpiry failed: %v", err)
	}
	if len(revoked) != 0 {
		t.Fatalf("premature isolation expiry revoked %v", revoked)
	}
	if got := itemStatus(t, o, c.ID, "ent-repo"); got != impl.ItemIsolated {
		t.Fatalf("item status = %q, want %q", got, impl.ItemIsolated)
	}
	check, err := o.CheckClosure(c.ID)
	if err != nil {
		t.Fatalf("CheckClosure failed: %v", err)
	}
	if !check.CanClose {
		t.Fatalf("dated isolation does not count for closure, missing %v", check.Missing)
	}
}

func TestGrantRejectedAfterOffboarding(t *testing.T) {
	o := newOrg()
	initiateCase(t, o)

	err := o.Grant("emp-1", "ent-new")
	if !errors.Is(err, impl.ErrEmployeeOffboarded) {
		t.Fatalf("grant after offboarding error = %v, want ErrEmployeeOffboarded", err)
	}
}

func TestGrantAllowedForActiveEmployee(t *testing.T) {
	o := newOrg()
	if err := o.Grant("emp-active", "ent-new"); err != nil {
		t.Fatalf("grant for active employee failed: %v", err)
	}
}

func TestEscalatedItemBlocksClosure(t *testing.T) {
	o := newOrg()
	c := initiateCase(t, o)
	for _, entitlement := range defaultEntitlements() {
		if entitlement.ID == "ent-vpn" {
			continue
		}
		if err := o.ConfirmRevoked(c.ID, itemIDFor(t, o, c.ID, entitlement.ID), entitlement.OwnerID); err != nil {
			t.Fatalf("ConfirmRevoked(%q) failed: %v", entitlement.ID, err)
		}
	}
	vpnItem := itemIDFor(t, o, c.ID, "ent-vpn")
	o.SetNow(orgBase.Add(48 * time.Hour))
	if err := o.Escalate(c.ID, vpnItem); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}

	check, err := o.CheckClosure(c.ID)
	if err != nil {
		t.Fatalf("CheckClosure failed: %v", err)
	}
	if check.CanClose {
		t.Fatal("closure allowed with an escalated item")
	}
	if len(check.Missing) != 1 || check.Missing[0] != vpnItem {
		t.Fatalf("missing items = %v, want [%q]", check.Missing, vpnItem)
	}
}
