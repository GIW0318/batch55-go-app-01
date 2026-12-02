package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-org-10"
)

func orgContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func orgSetup(t *testing.T) *impl.OrgRoleConsolidationMigrator {
	t.Helper()
	m := impl.NewOrgRoleConsolidationMigrator()
	roles := []impl.RoleDefinition{
		{ID: "legacy-reviewer", Name: "旧审核", Permissions: []string{"read", "comment"}, Status: impl.RoleStatusActive},
		{ID: "reviewer", Name: "审核", Permissions: []string{"read", "comment", "approve", "export"}, Status: impl.RoleStatusActive},
		{ID: "writer", Name: "写入", Permissions: []string{"write"}, Status: impl.RoleStatusActive},
	}
	for _, role := range roles {
		if err := m.RegisterRole(role); err != nil {
			t.Fatalf("register role %s: %v", role.ID, err)
		}
	}
	if err := m.AddExclusionGroup(impl.ExclusionGroup{ID: "sod-1", Permissions: []string{"approve", "write"}}); err != nil {
		t.Fatalf("add exclusion group: %v", err)
	}
	holders := []impl.HolderBinding{
		{HolderID: "h1", Roles: []string{"legacy-reviewer"}},
		{HolderID: "h2", Roles: []string{"legacy-reviewer", "writer"}},
		{HolderID: "h3", Roles: []string{"legacy-reviewer"}},
	}
	for _, binding := range holders {
		if err := m.RegisterHolder(binding); err != nil {
			t.Fatalf("register holder %s: %v", binding.HolderID, err)
		}
	}
	return m
}

func orgPlan(t *testing.T, m *impl.OrgRoleConsolidationMigrator) impl.ConsolidationPlan {
	t.Helper()
	plan, err := m.CreatePlan("legacy-reviewer", "reviewer", []string{"export"})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	return plan
}

func orgPrechecked(t *testing.T, m *impl.OrgRoleConsolidationMigrator) impl.ConsolidationPlan {
	t.Helper()
	plan := orgPlan(t, m)
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatalf("recheck conflicts: %v", err)
	}
	return plan
}

func TestRegisterRoleRejectsDuplicate(t *testing.T) {
	m := impl.NewOrgRoleConsolidationMigrator()
	role := impl.RoleDefinition{ID: "r1", Name: "读取", Permissions: []string{"read"}, Status: impl.RoleStatusActive}
	if err := m.RegisterRole(role); err != nil {
		t.Fatalf("register role: %v", err)
	}
	if err := m.RegisterRole(role); !errors.Is(err, impl.ErrRoleExists) {
		t.Fatalf("duplicate role error = %v, want ErrRoleExists", err)
	}
}

func TestCreatePlanRequiresBothRoles(t *testing.T) {
	m := impl.NewOrgRoleConsolidationMigrator()
	if err := m.RegisterRole(impl.RoleDefinition{ID: "legacy", Permissions: []string{"read"}, Status: impl.RoleStatusActive}); err != nil {
		t.Fatalf("register role: %v", err)
	}
	if _, err := m.CreatePlan("legacy", "missing", nil); !errors.Is(err, impl.ErrRoleNotFound) {
		t.Fatalf("create plan error = %v, want ErrRoleNotFound", err)
	}
}

func TestPreviewUnionSubtractsExcludes(t *testing.T) {
	m := orgSetup(t)
	plan := orgPlan(t, m)
	union, err := m.PreviewUnion(plan.ID)
	if err != nil {
		t.Fatalf("preview union: %v", err)
	}
	want := []string{"approve", "comment", "read"}
	if len(union) != len(want) {
		t.Fatalf("union = %v, want %v", union, want)
	}
	for i, permission := range want {
		if union[i] != permission {
			t.Fatalf("union[%d] = %q, want %q", i, union[i], permission)
		}
	}
}

func TestRecheckClassifiesConflictingHolder(t *testing.T) {
	m := orgSetup(t)
	plan := orgPlan(t, m)
	diff, err := m.RecheckConflicts(plan.ID)
	if err != nil {
		t.Fatalf("recheck conflicts: %v", err)
	}
	if !orgContains(diff.Conflicts, "h2") {
		t.Fatalf("conflicts = %v, want h2", diff.Conflicts)
	}
	if !orgContains(diff.Migratable, "h1") || !orgContains(diff.Migratable, "h3") {
		t.Fatalf("migratable = %v, want h1 and h3", diff.Migratable)
	}
	if len(diff.Conflicts) != 1 {
		t.Fatalf("conflict count = %d, want 1", len(diff.Conflicts))
	}
}

func TestRecheckMakesPlanMigratable(t *testing.T) {
	m := orgSetup(t)
	plan := orgPlan(t, m)
	if plan.Status != impl.PlanStatusDraft {
		t.Fatalf("initial status = %q, want draft", plan.Status)
	}
	if plan.Version != 0 {
		t.Fatalf("initial version = %d, want 0", plan.Version)
	}
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatalf("recheck: %v", err)
	}
	status, err := m.PlanStatus(plan.ID)
	if err != nil {
		t.Fatalf("plan status: %v", err)
	}
	if status != impl.PlanStatusMigratable {
		t.Fatalf("status = %q, want %q", status, impl.PlanStatusMigratable)
	}
	version, err := m.PlanVersion(plan.ID)
	if err != nil {
		t.Fatalf("plan version: %v", err)
	}
	if version < 1 {
		t.Fatalf("version = %d, want at least 1", version)
	}
}

func TestMigrateRequiresPrecheck(t *testing.T) {
	m := orgSetup(t)
	plan := orgPlan(t, m)
	if _, err := m.Migrate(plan.ID); !errors.Is(err, impl.ErrPlanState) {
		t.Fatalf("migrate error = %v, want ErrPlanState", err)
	}
}

func TestMigrateMovesCleanHolders(t *testing.T) {
	m := orgSetup(t)
	plan := orgPrechecked(t, m)
	result, err := m.Migrate(plan.ID)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if result.Migrated != 2 || result.Conflicts != 1 || result.Exemptions != 0 {
		t.Fatalf("result = %+v, want 2 migrated, 1 conflict, 0 exempt", result)
	}
	state, err := m.HolderState(plan.ID, "h1")
	if err != nil {
		t.Fatalf("holder state: %v", err)
	}
	if state != impl.HolderStateMigrated {
		t.Fatalf("h1 state = %q, want migrated", state)
	}
	oldHolders, err := m.HoldersOf("legacy-reviewer")
	if err != nil {
		t.Fatalf("holders of old role: %v", err)
	}
	if len(oldHolders) != 1 || oldHolders[0] != "h2" {
		t.Fatalf("old holders = %v, want [h2]", oldHolders)
	}
	newHolders, err := m.HoldersOf("reviewer")
	if err != nil {
		t.Fatalf("holders of new role: %v", err)
	}
	if !orgContains(newHolders, "h1") || !orgContains(newHolders, "h3") {
		t.Fatalf("new holders = %v, want h1 and h3", newHolders)
	}
	permissions, err := m.PermissionsOf("h1")
	if err != nil {
		t.Fatalf("permissions of h1: %v", err)
	}
	if len(permissions) != 3 || !orgContains(permissions, "approve") {
		t.Fatalf("h1 permissions = %v, want the merged three-permission set", permissions)
	}
	if orgContains(permissions, "export") {
		t.Fatalf("h1 permissions = %v, excluded export leaked in", permissions)
	}
}

func TestConflictHolderStaysOnOldRole(t *testing.T) {
	m := orgSetup(t)
	plan := orgPrechecked(t, m)
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	state, err := m.HolderState(plan.ID, "h2")
	if err != nil {
		t.Fatalf("holder state: %v", err)
	}
	if state != impl.HolderStateConflict {
		t.Fatalf("h2 state = %q, want conflict", state)
	}
	oldHolders, err := m.HoldersOf("legacy-reviewer")
	if err != nil {
		t.Fatalf("holders: %v", err)
	}
	if !orgContains(oldHolders, "h2") {
		t.Fatalf("old holders = %v, want h2 retained", oldHolders)
	}
	permissions, err := m.PermissionsOf("h2")
	if err != nil {
		t.Fatalf("permissions: %v", err)
	}
	if orgContains(permissions, "approve") {
		t.Fatalf("h2 permissions = %v, conflicting approve permission leaked in", permissions)
	}
	if !orgContains(permissions, "write") {
		t.Fatalf("h2 permissions = %v, want existing write permission", permissions)
	}
}

func TestExemptHolderStaysOnOldRole(t *testing.T) {
	m := orgSetup(t)
	plan := orgPlan(t, m)
	if err := m.RegisterExemption(plan.ID, "h3", "legal hold"); err != nil {
		t.Fatalf("register exemption: %v", err)
	}
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatalf("recheck: %v", err)
	}
	result, err := m.Migrate(plan.ID)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if result.Exemptions != 1 {
		t.Fatalf("exemptions = %d, want 1", result.Exemptions)
	}
	state, err := m.HolderState(plan.ID, "h3")
	if err != nil {
		t.Fatalf("holder state: %v", err)
	}
	if state != impl.HolderStateExempt {
		t.Fatalf("h3 state = %q, want exempt", state)
	}
	oldHolders, err := m.HoldersOf("legacy-reviewer")
	if err != nil {
		t.Fatalf("holders: %v", err)
	}
	if !orgContains(oldHolders, "h3") {
		t.Fatalf("old holders = %v, want h3 retained", oldHolders)
	}
	permissions, err := m.PermissionsOf("h3")
	if err != nil {
		t.Fatalf("permissions: %v", err)
	}
	if orgContains(permissions, "approve") {
		t.Fatalf("h3 permissions = %v, want unchanged old permissions", permissions)
	}
}

func TestRegisterExemptionRejectsUnknownHolder(t *testing.T) {
	m := orgSetup(t)
	plan := orgPlan(t, m)
	if err := m.RegisterExemption(plan.ID, "ghost", "legal hold"); !errors.Is(err, impl.ErrHolderNotInPlan) {
		t.Fatalf("exemption error = %v, want ErrHolderNotInPlan", err)
	}
}

func TestReadOnlyRejectsGrantOnOldRole(t *testing.T) {
	m := orgSetup(t)
	plan := orgPrechecked(t, m)
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := m.RegisterHolder(impl.HolderBinding{HolderID: "h4", Roles: []string{"reviewer"}}); err != nil {
		t.Fatalf("register h4: %v", err)
	}
	remaining, err := m.SetReadOnly(plan.ID)
	if err != nil {
		t.Fatalf("set read-only: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("remaining holders = %d, want 1", remaining)
	}
	if err := m.GrantRole("h4", "legacy-reviewer"); !errors.Is(err, impl.ErrRoleReadOnly) {
		t.Fatalf("grant old role error = %v, want ErrRoleReadOnly", err)
	}
}

func TestReadOnlyStillAllowsTargetGrant(t *testing.T) {
	m := orgSetup(t)
	plan := orgPrechecked(t, m)
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := m.RegisterHolder(impl.HolderBinding{HolderID: "h5", Roles: []string{"writer"}}); err != nil {
		t.Fatalf("register h5: %v", err)
	}
	if _, err := m.SetReadOnly(plan.ID); err != nil {
		t.Fatalf("set read-only: %v", err)
	}
	if err := m.GrantRole("h5", "reviewer"); err != nil {
		t.Fatalf("grant target role: %v", err)
	}
	permissions, err := m.PermissionsOf("h5")
	if err != nil {
		t.Fatalf("permissions: %v", err)
	}
	if !orgContains(permissions, "approve") {
		t.Fatalf("h5 permissions = %v, want approve from new role", permissions)
	}
}

func TestRetireBlockedByRemainingHolders(t *testing.T) {
	m := orgSetup(t)
	plan := orgPlan(t, m)
	if err := m.RegisterExemption(plan.ID, "h3", "legal hold"); err != nil {
		t.Fatalf("register exemption: %v", err)
	}
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatalf("recheck: %v", err)
	}
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := m.SetReadOnly(plan.ID); err != nil {
		t.Fatalf("set read-only: %v", err)
	}
	result, err := m.RetireOldRole(plan.ID)
	if !errors.Is(err, impl.ErrHoldersRemain) {
		t.Fatalf("retire error = %v, want ErrHoldersRemain", err)
	}
	if !orgContains(result.Blockers, "h2") || !orgContains(result.Blockers, "h3") {
		t.Fatalf("blockers = %v, want h2 and h3", result.Blockers)
	}
	status, err := m.RoleStatus("legacy-reviewer")
	if err != nil {
		t.Fatalf("role status: %v", err)
	}
	if status != impl.RoleStatusReadOnly {
		t.Fatalf("role status = %q, want readonly", status)
	}
}

func TestRetireSucceedsAndRetiredRoleRejectsGrant(t *testing.T) {
	m := impl.NewOrgRoleConsolidationMigrator()
	if err := m.RegisterRole(impl.RoleDefinition{ID: "legacy-a", Permissions: []string{"read"}, Status: impl.RoleStatusActive}); err != nil {
		t.Fatalf("register source role: %v", err)
	}
	if err := m.RegisterRole(impl.RoleDefinition{ID: "target-a", Permissions: []string{"read", "approve"}, Status: impl.RoleStatusActive}); err != nil {
		t.Fatalf("register target role: %v", err)
	}
	if err := m.RegisterHolder(impl.HolderBinding{HolderID: "solo", Roles: []string{"legacy-a"}}); err != nil {
		t.Fatalf("register holder: %v", err)
	}
	plan, err := m.CreatePlan("legacy-a", "target-a", nil)
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatalf("recheck: %v", err)
	}
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := m.SetReadOnly(plan.ID); err != nil {
		t.Fatalf("set read-only: %v", err)
	}
	result, err := m.RetireOldRole(plan.ID)
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if len(result.Blockers) != 0 {
		t.Fatalf("blockers = %v, want none", result.Blockers)
	}
	status, err := m.RoleStatus("legacy-a")
	if err != nil {
		t.Fatalf("role status: %v", err)
	}
	if status != impl.RoleStatusRetired {
		t.Fatalf("role status = %q, want retired", status)
	}
	if err := m.GrantRole("solo", "legacy-a"); !errors.Is(err, impl.ErrRoleRetired) {
		t.Fatalf("grant retired role error = %v, want ErrRoleRetired", err)
	}
}

func TestAbortPlanBlocksMigration(t *testing.T) {
	m := orgSetup(t)
	plan := orgPrechecked(t, m)
	if err := m.AbortPlan(plan.ID); err != nil {
		t.Fatalf("abort plan: %v", err)
	}
	status, err := m.PlanStatus(plan.ID)
	if err != nil {
		t.Fatalf("plan status: %v", err)
	}
	if status != impl.PlanStatusAborted {
		t.Fatalf("status = %q, want aborted", status)
	}
	if _, err := m.Migrate(plan.ID); !errors.Is(err, impl.ErrPlanState) {
		t.Fatalf("migrate after abort error = %v, want ErrPlanState", err)
	}
}
