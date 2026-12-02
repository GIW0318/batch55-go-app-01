package task

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func chainMustRegister(t *testing.T, m *OrgRoleConsolidationMigrator, role RoleDefinition) {
	t.Helper()
	if err := m.RegisterRole(role); err != nil {
		t.Fatalf("register role %s: %v", role.ID, err)
	}
}

func chainAssertStrings(t *testing.T, got, want []string, label string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s = %v (len %d), want %v (len %d)", label, got, len(got), want, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s[%d] = %q, want %q (full got %v)", label, i, got[i], want[i], got)
		}
	}
}

// chainSetup mirrors the audit scenario: h2 would newly co-hold approve+write.
func chainSetup(t *testing.T) *OrgRoleConsolidationMigrator {
	t.Helper()
	m := NewOrgRoleConsolidationMigrator()
	chainMustRegister(t, m, RoleDefinition{ID: "legacy-reviewer", Name: "旧审核", Permissions: []string{"read", "comment"}, Status: RoleStatusActive})
	chainMustRegister(t, m, RoleDefinition{ID: "reviewer", Name: "审核", Permissions: []string{"read", "comment", "approve", "export"}, Status: RoleStatusActive})
	chainMustRegister(t, m, RoleDefinition{ID: "writer", Name: "写入", Permissions: []string{"write"}, Status: RoleStatusActive})
	if err := m.AddExclusionGroup(ExclusionGroup{ID: "sod-1", Permissions: []string{"approve", "write"}}); err != nil {
		t.Fatalf("add group: %v", err)
	}
	for _, binding := range []HolderBinding{
		{HolderID: "h1", Roles: []string{"legacy-reviewer"}},
		{HolderID: "h2", Roles: []string{"legacy-reviewer", "writer"}},
		{HolderID: "h3", Roles: []string{"legacy-reviewer"}},
	} {
		if err := m.RegisterHolder(binding); err != nil {
			t.Fatalf("register holder %s: %v", binding.HolderID, err)
		}
	}
	return m
}

func chainPlan(t *testing.T, m *OrgRoleConsolidationMigrator) ConsolidationPlan {
	t.Helper()
	plan, err := m.CreatePlan("legacy-reviewer", "reviewer", []string{"export"})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}
	return plan
}

func TestChainPreviewIsSortedDedupedAndPure(t *testing.T) {
	m := NewOrgRoleConsolidationMigrator()
	chainMustRegister(t, m, RoleDefinition{ID: "src", Permissions: []string{"zeta", "alpha", "alpha"}})
	chainMustRegister(t, m, RoleDefinition{ID: "dst", Permissions: []string{"mid", "alpha", "beta"}})
	if err := m.RegisterHolder(HolderBinding{HolderID: "target-only", Roles: []string{"dst"}}); err != nil {
		t.Fatalf("register target-only holder: %v", err)
	}
	plan, err := m.CreatePlan("src", "dst", []string{"mid"})
	if err != nil {
		t.Fatalf("create plan: %v", err)
	}

	union, err := m.PreviewUnion(plan.ID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	chainAssertStrings(t, union, []string{"alpha", "beta", "zeta"}, "preview union")

	again, err := m.PreviewUnion(plan.ID)
	if err != nil {
		t.Fatalf("preview again: %v", err)
	}
	chainAssertStrings(t, again, union, "preview repeat")

	status, err := m.PlanStatus(plan.ID)
	if err != nil {
		t.Fatalf("plan status: %v", err)
	}
	if status != PlanStatusDraft {
		t.Fatalf("preview changed status to %q", status)
	}
	version, err := m.PlanVersion(plan.ID)
	if err != nil {
		t.Fatalf("plan version: %v", err)
	}
	if version != 0 {
		t.Fatalf("preview bumped version to %d", version)
	}
	targetPerms, err := m.PermissionsOf("target-only")
	if err != nil {
		t.Fatalf("permissions target-only: %v", err)
	}
	if !containsString(targetPerms, "mid") {
		t.Fatalf("preview mutated role projection: target-only perms = %v, want mid retained", targetPerms)
	}
	if _, err := m.PreviewUnion("missing-plan"); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("preview missing plan err = %v, want ErrPlanNotFound", err)
	}
	if _, err := m.CreatePlan("src", "dst", []string{"not-a-permission"}); !errors.Is(err, ErrInvalidExclude) {
		t.Fatalf("bad exclude err = %v, want ErrInvalidExclude", err)
	}
	if err := m.AddExclusionGroup(ExclusionGroup{ID: "g1", Permissions: []string{"a"}}); err != nil {
		t.Fatalf("add group: %v", err)
	}
	if err := m.AddExclusionGroup(ExclusionGroup{ID: "g1", Permissions: []string{"b"}}); !errors.Is(err, ErrExclusionGroupExists) {
		t.Fatalf("dup group err = %v, want ErrExclusionGroupExists", err)
	}
}

func TestChainConflictConclusionTracesToGroupAndPermissions(t *testing.T) {
	m := chainSetup(t)
	plan := chainPlan(t, m)

	diff, err := m.RecheckConflicts(plan.ID)
	if err != nil {
		t.Fatalf("recheck: %v", err)
	}
	chainAssertStrings(t, diff.Conflicts, []string{"h2"}, "conflicts")
	chainAssertStrings(t, diff.Migratable, []string{"h1", "h3"}, "migratable")
	chainAssertStrings(t, diff.Exemptions, []string{}, "exemptions")

	trace, err := m.ConflictTrace(plan.ID)
	if err != nil {
		t.Fatalf("conflict trace: %v", err)
	}
	var h2Finding *ConflictFinding
	for i := range trace["h2"] {
		finding := trace["h2"][i]
		if finding.GroupID == "sod-1" && finding.NewlyIntroduced {
			h2Finding = &finding
		}
	}
	if h2Finding == nil {
		t.Fatalf("h2 trace = %+v, want newly-introduced sod-1 finding", trace["h2"])
	}
	chainAssertStrings(t, h2Finding.GroupPermissions, []string{"approve", "write"}, "group permissions")
	chainAssertStrings(t, h2Finding.CoPresentPermissions, []string{"approve", "write"}, "co-present")
	chainAssertStrings(t, h2Finding.PreviouslyCoPresent, []string{"write"}, "previously co-present")
	chainAssertStrings(t, h2Finding.IntroducedPermissions, []string{"approve"}, "introduced")
	for _, token := range []string{"sod-1", "approve", "write", plan.ID} {
		if !strings.Contains(h2Finding.Explanation, token) {
			t.Fatalf("explanation %q missing trace token %q", h2Finding.Explanation, token)
		}
	}
	for _, holderID := range []string{"h1", "h3"} {
		for _, finding := range trace[holderID] {
			if finding.NewlyIntroduced {
				t.Fatalf("%s has unexpected introduced conflict: %+v", holderID, finding)
			}
		}
	}

	result, err := m.Migrate(plan.ID)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if len(result.Items) != 3 {
		t.Fatalf("items = %d, want 3: %+v", len(result.Items), result.Items)
	}
	chainAssertStrings(t, itemHolders(result.Items), []string{"h1", "h2", "h3"}, "item order")
	var conflictItem *MigrationItem
	for i := range result.Items {
		if result.Items[i].HolderID == "h2" {
			conflictItem = &result.Items[i]
		}
	}
	if conflictItem == nil || conflictItem.State != HolderStateConflict {
		t.Fatalf("h2 item = %+v, want conflict", conflictItem)
	}
	for _, token := range []string{"sod-1", "approve", "write"} {
		if !strings.Contains(conflictItem.Reason, token) {
			t.Fatalf("h2 reason %q missing %q", conflictItem.Reason, token)
		}
	}
}

func TestChainDualRoleHolderKeepsOneTargetBinding(t *testing.T) {
	m := NewOrgRoleConsolidationMigrator()
	chainMustRegister(t, m, RoleDefinition{ID: "legacy", Permissions: []string{"read", "comment"}})
	chainMustRegister(t, m, RoleDefinition{ID: "target", Permissions: []string{"read", "comment", "approve", "export"}})
	chainMustRegister(t, m, RoleDefinition{ID: "writer", Permissions: []string{"write"}})
	if err := m.AddExclusionGroup(ExclusionGroup{ID: "sod", Permissions: []string{"approve", "write"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.RegisterHolder(HolderBinding{HolderID: "dual-clean", Roles: []string{"legacy", "target"}}); err != nil {
		t.Fatal(err)
	}
	if err := m.RegisterHolder(HolderBinding{HolderID: "dual-existing-sod", Roles: []string{"legacy", "target", "writer"}}); err != nil {
		t.Fatal(err)
	}
	plan, err := m.CreatePlan("legacy", "target", []string{"export"})
	if err != nil {
		t.Fatal(err)
	}
	diff, err := m.RecheckConflicts(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	chainAssertStrings(t, diff.Conflicts, []string{}, "conflicts for dual holders")
	chainAssertStrings(t, diff.Migratable, []string{"dual-clean", "dual-existing-sod"}, "migratable dual holders")

	result, err := m.Migrate(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Migrated != 2 || result.Conflicts != 0 {
		t.Fatalf("result = %+v, want 2 migrated", result)
	}

	m.mu.Lock()
	for holderID, wantRoles := range map[string][]string{
		"dual-clean":        {"target"},
		"dual-existing-sod": {"target", "writer"},
	} {
		binding := m.holders[holderID]
		if binding == nil {
			t.Fatalf("holder %s missing", holderID)
		}
		chainAssertStrings(t, binding.Roles, wantRoles, holderID+" roles")
		if countOccurrences(binding.Roles, "target") != 1 {
			t.Fatalf("%s has duplicate target binding: %v", holderID, binding.Roles)
		}
	}
	m.mu.Unlock()

	perms, err := m.PermissionsOf("dual-clean")
	if err != nil {
		t.Fatal(err)
	}
	chainAssertStrings(t, perms, []string{"approve", "comment", "read"}, "dual-clean permissions")
	permsSod, err := m.PermissionsOf("dual-existing-sod")
	if err != nil {
		t.Fatal(err)
	}
	chainAssertStrings(t, permsSod, []string{"approve", "comment", "read", "write"}, "dual-existing-sod permissions")

	remaining, err := m.SetReadOnly(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("remaining on legacy = %d, want 0", remaining)
	}
	retire, err := m.RetireOldRole(plan.ID)
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if len(retire.Blockers) != 0 {
		t.Fatalf("blockers = %v, want empty", retire.Blockers)
	}
}

func TestChainVersionAdvancesPerStageAndRejectsReplay(t *testing.T) {
	m := NewOrgRoleConsolidationMigrator()
	chainMustRegister(t, m, RoleDefinition{ID: "old", Permissions: []string{"read"}})
	chainMustRegister(t, m, RoleDefinition{ID: "new", Permissions: []string{"read", "approve"}})
	if err := m.RegisterHolder(HolderBinding{HolderID: "solo", Roles: []string{"old"}}); err != nil {
		t.Fatal(err)
	}
	plan, err := m.CreatePlan("old", "new", nil)
	if err != nil {
		t.Fatal(err)
	}
	version := func() int {
		v, err := m.PlanVersion(plan.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if version() != 0 {
		t.Fatalf("initial version = %d, want 0", version())
	}
	if _, err := m.Migrate(plan.ID); !errors.Is(err, ErrPlanState) {
		t.Fatalf("migrate before recheck err = %v, want ErrPlanState", err)
	}
	if version() != 0 {
		t.Fatalf("rejected migrate bumped version to %d", version())
	}
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatal(err)
	}
	if version() != 1 {
		t.Fatalf("after recheck version = %d, want 1", version())
	}
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if version() != 2 {
		t.Fatalf("after migrate version = %d, want 2", version())
	}
	if _, err := m.Migrate(plan.ID); !errors.Is(err, ErrPlanState) {
		t.Fatalf("replay migrate err = %v, want ErrPlanState", err)
	}
	if version() != 2 {
		t.Fatalf("replay migrate changed version to %d", version())
	}
	remaining, err := m.SetReadOnly(plan.ID)
	if err != nil || remaining != 0 {
		t.Fatalf("set readonly remaining=%d err=%v, want 0,nil", remaining, err)
	}
	if version() != 3 {
		t.Fatalf("after readonly version = %d, want 3", version())
	}
	if _, err := m.SetReadOnly(plan.ID); err != nil {
		t.Fatalf("repeat readonly: %v", err)
	}
	if version() != 3 {
		t.Fatalf("repeat readonly bumped version to %d", version())
	}
	if _, err := m.RetireOldRole(plan.ID); err != nil {
		t.Fatalf("retire: %v", err)
	}
	if version() != 4 {
		t.Fatalf("after retire version = %d, want 4", version())
	}
	if _, err := m.RetireOldRole(plan.ID); !errors.Is(err, ErrPlanState) {
		t.Fatalf("replay retire err = %v, want ErrPlanState", err)
	}
	if err := m.GrantRole("solo", "old"); !errors.Is(err, ErrRoleRetired) {
		t.Fatalf("grant retired role err = %v, want ErrRoleRetired", err)
	}
}

func TestChainReadOnlyFenceStrandsPendingBatchThenRetryRetire(t *testing.T) {
	m := chainSetup(t)
	plan := chainPlan(t, m)
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatal(err)
	}
	remaining, err := m.SetReadOnly(plan.ID)
	if err != nil {
		t.Fatalf("set readonly: %v", err)
	}
	if remaining != 3 {
		t.Fatalf("readonly remaining = %d, want 3", remaining)
	}

	result, err := m.Migrate(plan.ID)
	if err != nil {
		t.Fatalf("fenced migrate should report stranding, got err %v", err)
	}
	if result.Migrated != 0 || result.Conflicts != 3 || result.Exemptions != 0 {
		t.Fatalf("fenced result = %+v, want 0 migrated / 3 stranded", result)
	}
	for _, item := range result.Items {
		if item.State != HolderStateConflict || !strings.Contains(item.Reason, "stranded") {
			t.Fatalf("fenced item %+v not marked stranded", item)
		}
	}

	m.mu.Lock()
	for _, holderID := range []string{"h1", "h2", "h3"} {
		binding := m.holders[holderID]
		if !hasString(binding.Roles, "legacy-reviewer") {
			t.Fatalf("%s lost old binding after strand: %v", holderID, binding.Roles)
		}
		if hasString(binding.Roles, "reviewer") {
			t.Fatalf("%s gained target binding during strand: %v", holderID, binding.Roles)
		}
	}
	m.mu.Unlock()

	h1Perms, err := m.PermissionsOf("h1")
	if err != nil {
		t.Fatal(err)
	}
	chainAssertStrings(t, h1Perms, []string{"comment", "read"}, "stranded h1 permissions unchanged")

	retire, err := m.RetireOldRole(plan.ID)
	if !errors.Is(err, ErrHoldersRemain) {
		t.Fatalf("retire with stranded holders err = %v, want ErrHoldersRemain", err)
	}
	chainAssertStrings(t, retire.Blockers, []string{"h1", "h2", "h3"}, "stranded blockers")
	status, err := m.RoleStatus("legacy-reviewer")
	if err != nil || status != RoleStatusReadOnly {
		t.Fatalf("old role status = %q err=%v, want readonly", status, err)
	}

	// Operational clearance of the stranded population (no public unbind API):
	// retire must re-check live bindings and succeed on retry once zero.
	m.mu.Lock()
	for _, holderID := range []string{"h1", "h2", "h3"} {
		m.holders[holderID].Roles = []string{}
	}
	m.mu.Unlock()
	retire, err = m.RetireOldRole(plan.ID)
	if err != nil {
		t.Fatalf("retry retire after clearance: %v", err)
	}
	if len(retire.Blockers) != 0 {
		t.Fatalf("retry blockers = %v, want empty", retire.Blockers)
	}
	status, err = m.RoleStatus("legacy-reviewer")
	if err != nil || status != RoleStatusRetired {
		t.Fatalf("old role status = %q err=%v, want retired", status, err)
	}
}

func TestConcurrentMigrateCompletesExactlyOneBatch(t *testing.T) {
	m := NewOrgRoleConsolidationMigrator()
	chainMustRegister(t, m, RoleDefinition{ID: "old", Permissions: []string{"read"}})
	chainMustRegister(t, m, RoleDefinition{ID: "new", Permissions: []string{"read", "approve"}})
	const holders = 24
	for i := 0; i < holders; i++ {
		if err := m.RegisterHolder(HolderBinding{HolderID: chainHolderID(i), Roles: []string{"old"}}); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := m.CreatePlan("old", "new", nil)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := m.RecheckConflicts(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Migratable) != holders {
		t.Fatalf("migratable = %d, want %d", len(diff.Migratable), holders)
	}

	const workers = 16
	var wg sync.WaitGroup
	var outcomeMu sync.Mutex
	successes := 0
	stateErrors := 0
	otherErrors := 0
	var successfulMigrated int
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := m.Migrate(plan.ID)
			outcomeMu.Lock()
			defer outcomeMu.Unlock()
			if err == nil {
				successes++
				successfulMigrated += result.Migrated
				return
			}
			if errors.Is(err, ErrPlanState) {
				stateErrors++
				return
			}
			otherErrors++
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("successful migrate batches = %d, want 1 (stateErrors=%d other=%d)", successes, stateErrors, otherErrors)
	}
	if successfulMigrated != holders {
		t.Fatalf("migrated holders across success = %d, want %d", successfulMigrated, holders)
	}
	if stateErrors != workers-1 || otherErrors != 0 {
		t.Fatalf("losers stateErrors=%d otherErrors=%d, want %d/0", stateErrors, otherErrors, workers-1)
	}
	oldHolders, err := m.HoldersOf("old")
	if err != nil {
		t.Fatal(err)
	}
	if len(oldHolders) != 0 {
		t.Fatalf("old holders = %v, want empty", oldHolders)
	}
	newHolders, err := m.HoldersOf("new")
	if err != nil {
		t.Fatal(err)
	}
	if len(newHolders) != holders {
		t.Fatalf("new holders = %d, want %d (%v)", len(newHolders), holders, newHolders)
	}
	m.mu.Lock()
	for i := 0; i < holders; i++ {
		holderID := chainHolderID(i)
		binding := m.holders[holderID]
		chainAssertStrings(t, binding.Roles, []string{"new"}, holderID+" binding")
		if countOccurrences(binding.Roles, "new") != 1 {
			t.Fatalf("%s target binding duplicated: %v", holderID, binding.Roles)
		}
	}
	m.mu.Unlock()
	for i := 0; i < holders; i++ {
		perms, err := m.PermissionsOf(chainHolderID(i))
		if err != nil {
			t.Fatal(err)
		}
		chainAssertStrings(t, perms, []string{"approve", "read"}, chainHolderID(i)+" permissions")
	}
}

func TestConcurrentRetireCompletesExactlyOne(t *testing.T) {
	m := NewOrgRoleConsolidationMigrator()
	chainMustRegister(t, m, RoleDefinition{ID: "legacy-a", Permissions: []string{"read"}})
	chainMustRegister(t, m, RoleDefinition{ID: "target-a", Permissions: []string{"read", "approve"}})
	if err := m.RegisterHolder(HolderBinding{HolderID: "solo", Roles: []string{"legacy-a"}}); err != nil {
		t.Fatal(err)
	}
	plan, err := m.CreatePlan("legacy-a", "target-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetReadOnly(plan.ID); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	failures := 0
	var successBlockers int
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := m.RetireOldRole(plan.ID)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
				successBlockers = len(result.Blockers)
				return
			}
			failures++
		}()
	}
	wg.Wait()

	if successes != 1 || failures != workers-1 {
		t.Fatalf("concurrent retire success=%d failure=%d, want 1/%d", successes, failures, workers-1)
	}
	if successBlockers != 0 {
		t.Fatalf("successful retire blockers = %d, want 0", successBlockers)
	}
	status, err := m.RoleStatus("legacy-a")
	if err != nil || status != RoleStatusRetired {
		t.Fatalf("role status = %q err=%v, want retired", status, err)
	}
	planStatus, err := m.PlanStatus(plan.ID)
	if err != nil || planStatus != PlanStatusRetired {
		t.Fatalf("plan status = %q err=%v, want retired", planStatus, err)
	}
	if err := m.GrantRole("solo", "legacy-a"); !errors.Is(err, ErrRoleRetired) {
		t.Fatalf("grant after concurrent retire err = %v, want ErrRoleRetired", err)
	}
}

func TestConcurrentSetReadOnlyReportsStableLiveCount(t *testing.T) {
	m := chainSetup(t)
	plan := chainPlan(t, m)
	if _, err := m.RecheckConflicts(plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Migrate(plan.ID); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	counts := make(map[int]int)
	errs := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			count, err := m.SetReadOnly(plan.ID)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs++
				return
			}
			counts[count]++
		}()
	}
	wg.Wait()
	if errs != 0 {
		t.Fatalf("set readonly errors = %d, want 0", errs)
	}
	if len(counts) != 1 || counts[1] != workers {
		t.Fatalf("count distribution = %v, want all 1", counts)
	}
	status, err := m.RoleStatus("legacy-reviewer")
	if err != nil || status != RoleStatusReadOnly {
		t.Fatalf("status = %q err=%v, want readonly", status, err)
	}
	holders, err := m.HoldersOf("legacy-reviewer")
	if err != nil {
		t.Fatal(err)
	}
	chainAssertStrings(t, holders, []string{"h2"}, "old holders after concurrent readonly")
	version, err := m.PlanVersion(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if version != 3 {
		t.Fatalf("version after fan-out = %d, want exactly 3 (recheck+migrate+one readonly)", version)
	}
}

func TestConcurrentMixedMigrationReadOnlyRetireInvariants(t *testing.T) {
	m := chainSetup(t)
	plan := chainPlan(t, m)
	diff, err := m.RecheckConflicts(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	chainAssertStrings(t, diff.Migratable, []string{"h1", "h3"}, "precheck migratable")
	chainAssertStrings(t, diff.Conflicts, []string{"h2"}, "precheck conflicts")

	const migrators, readOnlys, retirers, granters = 8, 6, 6, 4
	var wg sync.WaitGroup
	var retireMu sync.Mutex
	retireOutcomes := make([]error, 0, retirers)

	for i := 0; i < migrators; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = m.Migrate(plan.ID)
		}()
	}
	for i := 0; i < readOnlys; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = m.SetReadOnly(plan.ID)
		}()
	}
	for i := 0; i < retirers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := m.RetireOldRole(plan.ID)
			retireMu.Lock()
			retireOutcomes = append(retireOutcomes, err)
			retireMu.Unlock()
		}()
	}
	for i := 0; i < granters; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = m.GrantRole("h2", "legacy-reviewer")
			_ = m.GrantRole("h1", "reviewer")
		}()
	}
	wg.Wait()

	for _, err := range retireOutcomes {
		if err != nil && !errors.Is(err, ErrHoldersRemain) && !errors.Is(err, ErrPlanState) {
			t.Fatalf("unexpected concurrent retire error: %v", err)
		}
	}

	m.mu.Lock()
	for holderID, binding := range m.holders {
		counts := map[string]int{}
		for _, roleID := range binding.Roles {
			counts[roleID]++
			if counts[roleID] > 1 {
				t.Fatalf("holder %s has duplicate role binding %s: %v", holderID, roleID, binding.Roles)
			}
		}
	}
	if !hasString(m.holders["h2"].Roles, "legacy-reviewer") {
		t.Fatalf("conflict h2 must stay on old role: %v", m.holders["h2"].Roles)
	}
	for _, holderID := range []string{"h1", "h3"} {
		state := m.states[plan.ID][holderID]
		roles := m.holders[holderID].Roles
		switch state {
		case HolderStateMigrated:
			if !hasString(roles, "reviewer") || hasString(roles, "legacy-reviewer") {
				t.Fatalf("%s migrated but bindings = %v", holderID, roles)
			}
		case HolderStateConflict:
			if !hasString(roles, "legacy-reviewer") {
				t.Fatalf("%s stranded but lost old binding: %v", holderID, roles)
			}
		default:
			t.Fatalf("%s final plan state = %q, want migrated or conflict-stranded", holderID, state)
		}
	}
	roleStatus := m.roles["legacy-reviewer"].Status
	planStatus := m.plans[plan.ID].Status
	m.mu.Unlock()

	if roleStatus != RoleStatusReadOnly {
		t.Fatalf("old role status after fan-out = %q, want readonly", roleStatus)
	}
	if planStatus != PlanStatusMerged && planStatus != PlanStatusMigratable {
		t.Fatalf("plan status after fan-out = %q, want merged or migratable", planStatus)
	}

	result, err := m.RetireOldRole(plan.ID)
	if !errors.Is(err, ErrHoldersRemain) {
		t.Fatalf("final retire err = %v, want ErrHoldersRemain", err)
	}
	liveHolders, err := m.HoldersOf("legacy-reviewer")
	if err != nil {
		t.Fatal(err)
	}
	chainAssertStrings(t, result.Blockers, liveHolders, "retire blockers vs live holders")
	if err := m.GrantRole("h2", "legacy-reviewer"); !errors.Is(err, ErrRoleReadOnly) {
		t.Fatalf("grant to readonly old role err = %v, want ErrRoleReadOnly", err)
	}
}

func TestChainHolderDiffQueryIsCurrentAndDoesNotAdvance(t *testing.T) {
	m := chainSetup(t)
	plan := chainPlan(t, m)

	diff, err := m.HolderDiff(plan.ID)
	if err != nil {
		t.Fatalf("holder diff before recheck: %v", err)
	}
	chainAssertStrings(t, diff.Conflicts, []string{"h2"}, "holder diff conflicts")
	chainAssertStrings(t, diff.Migratable, []string{"h1", "h3"}, "holder diff migratable")

	if err := m.RegisterExemption(plan.ID, "h3", "legal hold"); err != nil {
		t.Fatalf("register exemption: %v", err)
	}
	diff, err = m.HolderDiff(plan.ID)
	if err != nil {
		t.Fatalf("holder diff after exemption: %v", err)
	}
	chainAssertStrings(t, diff.Exemptions, []string{"h3"}, "holder diff exemptions")
	chainAssertStrings(t, diff.Migratable, []string{"h1"}, "holder diff migratable after exemption")

	version, err := m.PlanVersion(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if version != 0 {
		t.Fatalf("query/exemption bumped version to %d, want 0", version)
	}
	status, err := m.PlanStatus(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status != PlanStatusDraft {
		t.Fatalf("HolderDiff advanced status to %q, want draft", status)
	}
	if _, err := m.HolderDiff("missing-plan"); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("HolderDiff missing plan err = %v, want ErrPlanNotFound", err)
	}
	if _, err := m.PermissionsOf("ghost"); !errors.Is(err, ErrHolderNotFound) {
		t.Fatalf("PermissionsOf unknown holder err = %v, want ErrHolderNotFound", err)
	}
	if err := m.GrantRole("ghost", "reviewer"); !errors.Is(err, ErrHolderNotFound) {
		t.Fatalf("GrantRole unknown holder err = %v, want ErrHolderNotFound", err)
	}
	if err := m.GrantRole("h1", "ghost-role"); !errors.Is(err, ErrRoleNotFound) {
		t.Fatalf("GrantRole unknown role err = %v, want ErrRoleNotFound", err)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func itemHolders(items []MigrationItem) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.HolderID)
	}
	return out
}

func countOccurrences(values []string, want string) int {
	count := 0
	for _, value := range values {
		if value == want {
			count++
		}
	}
	return count
}

func chainHolderID(i int) string {
	return "w" + strconv.Itoa(i)
}
