package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-04"
)

var sodNow = time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)

func newSodGuard() *impl.OrgSodConflictGuard {
	g := impl.NewOrgSodConflictGuard(impl.SodConfig{MaxExceptionsPerHolder: 8})
	g.SetNow(sodNow)
	return g
}

func addSodPair(t *testing.T, g *impl.OrgSodConflictGuard, a, b string) {
	t.Helper()
	if err := g.AddConflictPair(a, b); err != nil {
		t.Fatalf("AddConflictPair(%q, %q) failed: %v", a, b, err)
	}
}

func grantSodRoles(t *testing.T, g *impl.OrgSodConflictGuard, holderID string, roles []string) impl.GrantResult {
	t.Helper()
	result, err := g.GrantRoles(holderID, roles)
	if err != nil {
		t.Fatalf("GrantRoles(%q, %v) failed: %v", holderID, roles, err)
	}
	return result
}

func precheckSodGrant(t *testing.T, g *impl.OrgSodConflictGuard, holderID string, roles []string) impl.PrecheckResult {
	t.Helper()
	result, err := g.PrecheckGrant(holderID, roles)
	if err != nil {
		t.Fatalf("PrecheckGrant(%q, %v) failed: %v", holderID, roles, err)
	}
	return result
}

func requestSodException(t *testing.T, g *impl.OrgSodConflictGuard, holderID, roleA, roleB, reason string, expiresAt time.Time) impl.SodException {
	t.Helper()
	exception, err := g.RequestException(holderID, roleA, roleB, reason, expiresAt)
	if err != nil {
		t.Fatalf("RequestException(%q, %q, %q) failed: %v", holderID, roleA, roleB, err)
	}
	return exception
}

func approveSodException(t *testing.T, g *impl.OrgSodConflictGuard, exceptionID, approver string) impl.SodException {
	t.Helper()
	exception, err := g.ApproveException(exceptionID, approver)
	if err != nil {
		t.Fatalf("ApproveException(%q) failed: %v", exceptionID, err)
	}
	return exception
}

func TestAddConflictPairSymmetric(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")

	if !g.IsConflictPair("role-a", "role-b") || !g.IsConflictPair("role-b", "role-a") {
		t.Fatal("conflict pair must hold in both directions")
	}
	if err := g.AddConflictPair("role-b", "role-a"); !errors.Is(err, impl.ErrDuplicatePair) {
		t.Fatalf("duplicate reverse pair error = %v, want ErrDuplicatePair", err)
	}
	if err := g.AddConflictPair("  ", "role-b"); !errors.Is(err, impl.ErrInvalidPair) {
		t.Fatalf("blank pair error = %v, want ErrInvalidPair", err)
	}
	if err := g.AddConflictPair("role-a", "role-a"); !errors.Is(err, impl.ErrInvalidPair) {
		t.Fatalf("self pair error = %v, want ErrInvalidPair", err)
	}
}

func TestRemoveConflictPair(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")

	if err := g.RemoveConflictPair("role-b", "role-a"); err != nil {
		t.Fatalf("RemoveConflictPair failed: %v", err)
	}
	if g.IsConflictPair("role-a", "role-b") || g.IsConflictPair("role-b", "role-a") {
		t.Fatal("removed conflict pair still reported")
	}
	if err := g.RemoveConflictPair("role-a", "role-b"); !errors.Is(err, impl.ErrPairNotFound) {
		t.Fatalf("second remove error = %v, want ErrPairNotFound", err)
	}
	if err := g.RemoveConflictPair("", "role-b"); !errors.Is(err, impl.ErrInvalidPair) {
		t.Fatalf("blank remove error = %v, want ErrInvalidPair", err)
	}
}

func TestPrecheckNoConflict(t *testing.T) {
	g := newSodGuard()

	result := precheckSodGrant(t, g, "holder-1", []string{"role-c", "role-a"})
	if !result.Allowed {
		t.Fatalf("conflict-free precheck = %+v, want allowed", result)
	}
	if len(result.Conflicts) != 0 {
		t.Fatalf("conflict-free precheck conflicts = %+v, want none", result.Conflicts)
	}
	if !sameSodRoleSet(result.FinalRoles, []string{"role-a", "role-c"}) {
		t.Fatalf("final roles = %v, want role-a and role-c", result.FinalRoles)
	}

	if _, err := g.PrecheckGrant("  ", []string{"role-a"}); !errors.Is(err, impl.ErrInvalidHolder) {
		t.Fatalf("blank holder error = %v, want ErrInvalidHolder", err)
	}
	if _, err := g.PrecheckGrant("holder-1", []string{"role-a", "  "}); !errors.Is(err, impl.ErrInvalidRoles) {
		t.Fatalf("blank role error = %v, want ErrInvalidRoles", err)
	}
}

func TestPrecheckExistingPlusNew(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	if result := grantSodRoles(t, g, "holder-1", []string{"role-a"}); result.Status != impl.GrantApplied {
		t.Fatalf("initial grant = %+v, want applied", result)
	}

	blocked := precheckSodGrant(t, g, "holder-1", []string{"role-b"})
	if blocked.Allowed {
		t.Fatalf("precheck adding conflicting role = %+v, want not allowed", blocked)
	}
	if len(blocked.Conflicts) != 1 || blocked.Conflicts[0].RoleA != "role-a" || blocked.Conflicts[0].RoleB != "role-b" {
		t.Fatalf("precheck conflicts = %+v, want role-a and role-b", blocked.Conflicts)
	}
	if hasSodRole(blocked.FinalRoles, "role-a") {
		t.Fatalf("final roles = %v, want role-a present", blocked.FinalRoles)
	}

	allowed := precheckSodGrant(t, g, "holder-1", []string{"role-c"})
	if !allowed.Allowed {
		t.Fatalf("precheck adding independent role = %+v, want allowed", allowed)
	}
}

func hasSodRole(roles []string, role string) bool {
	for _, item := range roles {
		if item == role {
			return true
		}
	}
	return false
}

// sameSodRoleSet compares role slices as multisets so tests do not depend on
// an ordering the task statement never promises.
func sameSodRoleSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	counts := make(map[string]int, len(want))
	for _, role := range want {
		counts[role]++
	}
	for _, role := range got {
		counts[role]--
		if counts[role] < 0 {
			return false
		}
	}
	for _, count := range counts {
		if count != 0 {
			return false
		}
	}
	return true
}

func TestGrantDeduplicatesRoles(t *testing.T) {
	g := newSodGuard()

	result := grantSodRoles(t, g, "holder-1", []string{"role-b", "role-a", "role-b"})
	if result.Status != impl.GrantApplied {
		t.Fatalf("grant status = %q, want applied", result.Status)
	}
	if !sameSodRoleSet(result.HeldRoles, []string{"role-a", "role-b"}) {
		t.Fatalf("held roles = %v, want role-a and role-b once each", result.HeldRoles)
	}
	if !sameSodRoleSet(result.AppliedRoles, []string{"role-a", "role-b"}) {
		t.Fatalf("applied roles = %v, want role-a and role-b once each", result.AppliedRoles)
	}

	view, err := g.HolderView("holder-1")
	if err != nil {
		t.Fatalf("HolderView failed: %v", err)
	}
	if !sameSodRoleSet(view.Roles, []string{"role-a", "role-b"}) {
		t.Fatalf("holder view roles = %v, want role-a and role-b", view.Roles)
	}
	if len(view.Conflicts) != 0 {
		t.Fatalf("holder view conflicts = %+v, want none", view.Conflicts)
	}
}

func TestBatchGrantConflictIsWhole(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	if result := grantSodRoles(t, g, "holder-1", []string{"role-a"}); result.Status != impl.GrantApplied {
		t.Fatalf("initial grant = %+v, want applied", result)
	}

	result := grantSodRoles(t, g, "holder-1", []string{"role-b", "role-c"})
	if result.Status != impl.GrantPendingConflict {
		t.Fatalf("batch grant status = %q, want conflict pending", result.Status)
	}
	if len(result.AppliedRoles) != 0 {
		t.Fatalf("batch grant applied roles = %v, want none", result.AppliedRoles)
	}
	if !sameSodRoleSet(result.HeldRoles, []string{"role-a"}) {
		t.Fatalf("held roles after conflict = %v, want only role-a", result.HeldRoles)
	}
	if len(result.Conflicts) != 1 || result.Conflicts[0].RoleB != "role-b" {
		t.Fatalf("batch conflicts = %+v, want role-a with role-b", result.Conflicts)
	}

	followUp := grantSodRoles(t, g, "holder-1", []string{"role-c"})
	if followUp.Status != impl.GrantApplied {
		t.Fatalf("follow-up grant = %+v, want applied for role-c", followUp)
	}
	view, err := g.HolderView("holder-1")
	if err != nil {
		t.Fatalf("HolderView failed: %v", err)
	}
	if !sameSodRoleSet(view.Roles, []string{"role-a", "role-c"}) {
		t.Fatalf("roles after follow-up = %v, want role-a and role-c", view.Roles)
	}
}

func TestExceptionRequestValidation(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	expiresAt := sodNow.Add(2 * time.Hour)

	if _, err := g.RequestException("  ", "role-a", "role-b", "urgent", expiresAt); !errors.Is(err, impl.ErrInvalidHolder) {
		t.Fatalf("blank holder error = %v, want ErrInvalidHolder", err)
	}
	if _, err := g.RequestException("holder-1", "role-a", "role-a", "urgent", expiresAt); !errors.Is(err, impl.ErrInvalidPair) {
		t.Fatalf("same role pair error = %v, want ErrInvalidPair", err)
	}
	if _, err := g.RequestException("holder-1", "role-a", "role-c", "urgent", expiresAt); !errors.Is(err, impl.ErrInvalidPair) {
		t.Fatalf("non conflict pair error = %v, want ErrInvalidPair", err)
	}
	if _, err := g.RequestException("holder-1", "role-a", "role-b", "  ", expiresAt); !errors.Is(err, impl.ErrInvalidException) {
		t.Fatalf("blank reason error = %v, want ErrInvalidException", err)
	}
	if _, err := g.RequestException("holder-1", "role-a", "role-b", "urgent", sodNow); !errors.Is(err, impl.ErrInvalidException) {
		t.Fatalf("expiry at now error = %v, want ErrInvalidException", err)
	}

	exception := requestSodException(t, g, "holder-1", "role-b", "role-a", "urgent migration", expiresAt)
	if exception.ExceptionID == "" || exception.State != impl.ExceptionPending {
		t.Fatalf("requested exception = %+v, want pending with identifier", exception)
	}
	if exception.HolderID != "holder-1" || exception.RoleA != "role-a" || exception.RoleB != "role-b" {
		t.Fatalf("requested exception binding = %+v, want holder and sorted pair", exception)
	}
	if !exception.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("requested expiry = %v, want %v", exception.ExpiresAt, expiresAt)
	}
}

func TestApproveExceptionEnablesGrant(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	requested := requestSodException(t, g, "holder-1", "role-a", "role-b", "temporary cover", sodNow.Add(2*time.Hour))

	approved := approveSodException(t, g, requested.ExceptionID, "auditor-1")
	if approved.State != impl.ExceptionActive || approved.Approver != "auditor-1" {
		t.Fatalf("approved exception = %+v, want active with approver", approved)
	}
	if !approved.ApprovedAt.Equal(sodNow) {
		t.Fatalf("approved at = %v, want %v", approved.ApprovedAt, sodNow)
	}

	result := grantSodRoles(t, g, "holder-1", []string{"role-b", "role-a"})
	if result.Status != impl.GrantApplied {
		t.Fatalf("grant under exception = %+v, want applied", result)
	}
	view, err := g.HolderView("holder-1")
	if err != nil {
		t.Fatalf("HolderView failed: %v", err)
	}
	if len(view.Roles) != 2 || len(view.ActiveExceptions) != 1 {
		t.Fatalf("holder view = %+v, want two roles and one active exception", view)
	}
	conflicts, err := g.Conflicts("holder-1")
	if err != nil {
		t.Fatalf("Conflicts failed: %v", err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("conflicts under active exception = %+v, want none", conflicts)
	}
}

func TestExceptionBoundToHolderAndPair(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	addSodPair(t, g, "role-a", "role-c")
	exception := requestSodException(t, g, "holder-1", "role-a", "role-b", "cover holder one", sodNow.Add(2*time.Hour))
	approveSodException(t, g, exception.ExceptionID, "auditor-1")

	otherHolder := grantSodRoles(t, g, "holder-2", []string{"role-a", "role-b"})
	if otherHolder.Status != impl.GrantPendingConflict {
		t.Fatalf("other holder grant = %+v, want conflict pending", otherHolder)
	}
	owner := grantSodRoles(t, g, "holder-1", []string{"role-a", "role-b", "role-d"})
	if owner.Status != impl.GrantApplied {
		t.Fatalf("covered holder grant = %+v, want applied", owner.Status)
	}

	thirdException := requestSodException(t, g, "holder-3", "role-a", "role-c", "cover different pair", sodNow.Add(2*time.Hour))
	approveSodException(t, g, thirdException.ExceptionID, "auditor-1")
	thirdGrant := grantSodRoles(t, g, "holder-3", []string{"role-a", "role-b"})
	if thirdGrant.Status != impl.GrantPendingConflict {
		t.Fatalf("exception for role-a/role-c covered role-a/role-b: %+v", thirdGrant)
	}
}

func TestExceptionExpiryRestoresConflict(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	requested := requestSodException(t, g, "holder-1", "role-a", "role-b", "cover", sodNow.Add(time.Hour))
	approveSodException(t, g, requested.ExceptionID, "auditor-1")
	if result := grantSodRoles(t, g, "holder-1", []string{"role-a", "role-b"}); result.Status != impl.GrantApplied {
		t.Fatalf("grant under exception = %+v, want applied", result)
	}

	g.SetNow(sodNow.Add(2 * time.Hour))
	expired, err := g.SweepExpired()
	if err != nil {
		t.Fatalf("SweepExpired failed: %v", err)
	}
	if expired != 1 {
		t.Fatalf("swept exceptions = %d, want 1", expired)
	}
	stored, ok := g.QueryException(requested.ExceptionID)
	if !ok || stored.State != impl.ExceptionExpired {
		t.Fatalf("exception after sweep = %+v, %v; want expired", stored, ok)
	}
	precheck := precheckSodGrant(t, g, "holder-1", nil)
	if precheck.Allowed {
		t.Fatalf("precheck after expiry = %+v, want blocked", precheck)
	}
	conflicts, err := g.Conflicts("holder-1")
	if err != nil {
		t.Fatalf("Conflicts failed: %v", err)
	}
	if len(conflicts) != 1 || conflicts[0].RoleA != "role-a" || conflicts[0].RoleB != "role-b" {
		t.Fatalf("conflicts after expiry = %+v, want role-a and role-b", conflicts)
	}
}

func TestSweepBeforeExpiryKeepsException(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	requested := requestSodException(t, g, "holder-1", "role-a", "role-b", "cover", sodNow.Add(time.Hour))
	approveSodException(t, g, requested.ExceptionID, "auditor-1")

	swept, err := g.SweepExpired()
	if err != nil {
		t.Fatalf("SweepExpired failed: %v", err)
	}
	if swept != 0 {
		t.Fatalf("swept exceptions before expiry = %d, want 0", swept)
	}
	stored, ok := g.QueryException(requested.ExceptionID)
	if !ok || stored.State != impl.ExceptionActive {
		t.Fatalf("exception before expiry = %+v, %v; want active", stored, ok)
	}
}

func TestRevokeRoleClearsConflict(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	requested := requestSodException(t, g, "holder-1", "role-a", "role-b", "cover", sodNow.Add(2*time.Hour))
	approveSodException(t, g, requested.ExceptionID, "auditor-1")
	if result := grantSodRoles(t, g, "holder-1", []string{"role-a", "role-b"}); result.Status != impl.GrantApplied {
		t.Fatalf("initial grant = %+v, want applied", result)
	}

	revoked, err := g.RevokeRoles("holder-1", []string{"role-a"})
	if err != nil {
		t.Fatalf("RevokeRoles failed: %v", err)
	}
	if len(revoked.RemovedRoles) != 1 || revoked.RemovedRoles[0] != "role-a" {
		t.Fatalf("removed roles = %v, want [role-a]", revoked.RemovedRoles)
	}
	if len(revoked.RemainingRoles) != 1 || revoked.RemainingRoles[0] != "role-b" {
		t.Fatalf("remaining roles = %v, want [role-b]", revoked.RemainingRoles)
	}
	if len(revoked.Conflicts) != 0 {
		t.Fatalf("conflicts after revoke = %+v, want none", revoked.Conflicts)
	}
	conflicts, err := g.Conflicts("holder-1")
	if err != nil {
		t.Fatalf("Conflicts failed: %v", err)
	}
	if len(conflicts) != 0 {
		t.Fatalf("holder conflicts after revoke = %+v, want none", conflicts)
	}
}

func TestConflictListAcrossHolders(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	for _, holder := range []string{"holder-1", "holder-2"} {
		exception := requestSodException(t, g, holder, "role-a", "role-b", "cover "+holder, sodNow.Add(time.Hour))
		approveSodException(t, g, exception.ExceptionID, "auditor-1")
		if result := grantSodRoles(t, g, holder, []string{"role-a", "role-b"}); result.Status != impl.GrantApplied {
			t.Fatalf("grant for %s = %+v, want applied", holder, result)
		}
	}

	g.SetNow(sodNow.Add(2 * time.Hour))
	if swept, err := g.SweepExpired(); err != nil || swept != 2 {
		t.Fatalf("SweepExpired = %d, %v; want 2", swept, err)
	}
	list, err := g.ConflictList()
	if err != nil {
		t.Fatalf("ConflictList failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("conflict list length = %d, want 2: %+v", len(list), list)
	}
	if list[0].HolderID != "holder-1" || list[1].HolderID != "holder-2" {
		t.Fatalf("conflict list order = %+v, want holder-1 then holder-2", list)
	}

	if _, err := g.RevokeRoles("holder-1", []string{"role-a"}); err != nil {
		t.Fatalf("RevokeRoles failed: %v", err)
	}
	list, err = g.ConflictList()
	if err != nil {
		t.Fatalf("ConflictList after revoke failed: %v", err)
	}
	if len(list) != 1 || list[0].HolderID != "holder-2" {
		t.Fatalf("conflict list after revoke = %+v, want only holder-2", list)
	}
}

func TestExceptionCoversOnlyOnePair(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	addSodPair(t, g, "role-c", "role-d")
	exception := requestSodException(t, g, "holder-1", "role-a", "role-b", "cover first pair", sodNow.Add(2*time.Hour))
	approveSodException(t, g, exception.ExceptionID, "auditor-1")

	result := grantSodRoles(t, g, "holder-1", []string{"role-a", "role-b", "role-c", "role-d"})
	if result.Status != impl.GrantPendingConflict {
		t.Fatalf("multi pair grant = %+v, want conflict pending", result)
	}
	if len(result.HeldRoles) != 0 {
		t.Fatalf("held roles after multi pair conflict = %v, want none", result.HeldRoles)
	}
	if len(result.Conflicts) != 1 || result.Conflicts[0].RoleA != "role-c" || result.Conflicts[0].RoleB != "role-d" {
		t.Fatalf("uncovered conflicts = %+v, want role-c and role-d", result.Conflicts)
	}

	covered := grantSodRoles(t, g, "holder-1", []string{"role-a", "role-b"})
	if covered.Status != impl.GrantApplied {
		t.Fatalf("covered pair grant = %+v, want applied", covered.Status)
	}
}

func TestSnapshotRestoreKeepsExceptions(t *testing.T) {
	g := newSodGuard()
	addSodPair(t, g, "role-a", "role-b")
	requested := requestSodException(t, g, "holder-1", "role-a", "role-b", "cover", sodNow.Add(2*time.Hour))
	approveSodException(t, g, requested.ExceptionID, "auditor-1")
	if result := grantSodRoles(t, g, "holder-1", []string{"role-a", "role-b"}); result.Status != impl.GrantApplied {
		t.Fatalf("initial grant = %+v, want applied", result)
	}

	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSodGuard()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	view, err := restored.HolderView("holder-1")
	if err != nil {
		t.Fatalf("restored HolderView failed: %v", err)
	}
	if !sameSodRoleSet(view.Roles, []string{"role-a", "role-b"}) {
		t.Fatalf("restored roles = %v, want role-a and role-b", view.Roles)
	}
	if len(view.ActiveExceptions) != 1 || view.ActiveExceptions[0].ExceptionID != requested.ExceptionID {
		t.Fatalf("restored exceptions = %+v, want the active exception", view.ActiveExceptions)
	}
	if precheck := precheckSodGrant(t, restored, "holder-1", nil); !precheck.Allowed {
		t.Fatalf("restored precheck = %+v, want allowed under exception", precheck)
	}

	if err := restored.Restore([]byte(`{"holders":[{"holder_id":"holder-1"`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if view, _ := restored.HolderView("holder-1"); len(view.Roles) != 2 {
		t.Fatalf("roles after malformed restore = %v, want 2", view.Roles)
	}
}
