package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Exported sentinel errors reported by OrgRoleConsolidationMigrator.
var (
	ErrInvalidArgument      = errors.New("org role consolidation: invalid argument")
	ErrRoleExists           = errors.New("org role consolidation: role already registered")
	ErrRoleNotFound         = errors.New("org role consolidation: role not found")
	ErrHolderExists         = errors.New("org role consolidation: holder already registered")
	ErrHolderNotFound       = errors.New("org role consolidation: holder not found")
	ErrHolderNotInPlan      = errors.New("org role consolidation: holder not in plan source role")
	ErrPlanNotFound         = errors.New("org role consolidation: plan not found")
	ErrPlanState            = errors.New("org role consolidation: invalid plan state transition")
	ErrRoleReadOnly         = errors.New("org role consolidation: old role is read-only")
	ErrRoleRetired          = errors.New("org role consolidation: role already retired")
	ErrHoldersRemain        = errors.New("org role consolidation: old role still has holders")
	ErrExclusionGroupExists = errors.New("org role consolidation: exclusion group already registered")
	ErrInvalidExclude       = errors.New("org role consolidation: exclude is not part of the permission union")
)

// Role states.
const (
	RoleStatusActive   = "active"
	RoleStatusReadOnly = "readonly"
	RoleStatusRetired  = "retired"
)

// Plan states.
const (
	PlanStatusDraft       = "draft"
	PlanStatusPrechecking = "prechecking"
	PlanStatusMigratable  = "migratable"
	PlanStatusMerged      = "merged"
	PlanStatusAborted     = "aborted"
	PlanStatusRetired     = "retired"
)

// Holder migration states.
const (
	HolderStatePending  = "pending"
	HolderStateMigrated = "migrated"
	HolderStateConflict = "conflict"
	HolderStateExempt   = "exempt"
)

// RoleDefinition is one role and its permission set.
type RoleDefinition struct {
	ID          string
	Name        string
	Permissions []string
	Status      string
}

// HolderBinding assigns roles to one holder.
type HolderBinding struct {
	HolderID string
	Roles    []string
}

// ExclusionGroup lists permissions that must not appear together.
type ExclusionGroup struct {
	ID          string
	Permissions []string
}

// ConsolidationPlan is one source-to-target role merge plan.
type ConsolidationPlan struct {
	ID           string
	SourceRoleID string
	TargetRoleID string
	Excludes     []string
	Status       string
	Version      int
}

// HolderDiff groups holders for a plan.
type HolderDiff struct {
	Migratable []string
	Conflicts  []string
	Exemptions []string
}

// MigrationItem is the outcome of one holder in a migration batch.
type MigrationItem struct {
	HolderID string
	State    string
	Reason   string
}

// MigrationResult summarizes one migration batch.
type MigrationResult struct {
	Migrated   int
	Conflicts  int
	Exemptions int
	Items      []MigrationItem
}

// RetireResult reports the holders still blocking retirement.
type RetireResult struct {
	RoleID   string
	Blockers []string
}

// ConflictFinding is one per-holder, per-exclusion-group verdict that makes
// a conflict conclusion traceable to concrete permissions and groups.
type ConflictFinding struct {
	HolderID              string
	GroupID               string
	GroupPermissions      []string
	CoPresentPermissions  []string
	PreviouslyCoPresent   []string
	IntroducedPermissions []string
	NewlyIntroduced       bool
	Explanation           string
}

// OrgRoleConsolidationMigrator owns roles, holders and consolidation plans.
type OrgRoleConsolidationMigrator struct {
	mu       sync.Mutex
	roles    map[string]*RoleDefinition
	holders  map[string]*HolderBinding
	groups   map[string]*ExclusionGroup
	plans    map[string]*ConsolidationPlan
	exempt   map[string]map[string]string
	states   map[string]map[string]string
	findings map[string]map[string][]ConflictFinding
	planSeq  int
}

// NewOrgRoleConsolidationMigrator builds an empty consolidation store.
func NewOrgRoleConsolidationMigrator() *OrgRoleConsolidationMigrator {
	return &OrgRoleConsolidationMigrator{
		roles:    make(map[string]*RoleDefinition),
		holders:  make(map[string]*HolderBinding),
		groups:   make(map[string]*ExclusionGroup),
		plans:    make(map[string]*ConsolidationPlan),
		exempt:   make(map[string]map[string]string),
		states:   make(map[string]map[string]string),
		findings: make(map[string]map[string][]ConflictFinding),
	}
}

func (m *OrgRoleConsolidationMigrator) ensureLocked() {
	if m.roles == nil {
		m.roles = make(map[string]*RoleDefinition)
	}
	if m.holders == nil {
		m.holders = make(map[string]*HolderBinding)
	}
	if m.groups == nil {
		m.groups = make(map[string]*ExclusionGroup)
	}
	if m.plans == nil {
		m.plans = make(map[string]*ConsolidationPlan)
	}
	if m.exempt == nil {
		m.exempt = make(map[string]map[string]string)
	}
	if m.states == nil {
		m.states = make(map[string]map[string]string)
	}
	if m.findings == nil {
		m.findings = make(map[string]map[string][]ConflictFinding)
	}
}

func sortedUniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func dedupePreserve(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func stringSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

func hasString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func sortedKeys(set map[string]struct{}) []string {
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func (m *OrgRoleConsolidationMigrator) planLocked(planID string) (*ConsolidationPlan, error) {
	plan, ok := m.plans[planID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
	}
	return plan, nil
}

func (m *OrgRoleConsolidationMigrator) roleLocked(roleID string) (*RoleDefinition, error) {
	role, ok := m.roles[roleID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrRoleNotFound, roleID)
	}
	return role, nil
}

func (m *OrgRoleConsolidationMigrator) holderLocked(holderID string) (*HolderBinding, error) {
	holder, ok := m.holders[holderID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrHolderNotFound, holderID)
	}
	return holder, nil
}

// holdersOfRoleLocked returns the distinct holder IDs currently bound to
// roleID, sorted by holder ID. The count is always derived from live
// bindings, never from a cached counter.
func (m *OrgRoleConsolidationMigrator) holdersOfRoleLocked(roleID string) []string {
	holders := make([]string, 0)
	for holderID, binding := range m.holders {
		if hasString(binding.Roles, roleID) {
			holders = append(holders, holderID)
		}
	}
	sort.Strings(holders)
	return holders
}

func (m *OrgRoleConsolidationMigrator) rawPermissionsLocked(binding *HolderBinding) []string {
	permissions := make(map[string]struct{})
	for _, roleID := range binding.Roles {
		role, ok := m.roles[roleID]
		if !ok {
			continue
		}
		for _, permission := range role.Permissions {
			permissions[permission] = struct{}{}
		}
	}
	return sortedKeys(permissions)
}

// mergedPermissionSetLocked computes the plan merged permission set: the
// union of the source and target role permissions minus explicit excludes,
// sorted and de-duplicated. It is a pure calculation.
func (m *OrgRoleConsolidationMigrator) mergedPermissionSetLocked(plan *ConsolidationPlan) []string {
	union := make(map[string]struct{})
	for _, roleID := range []string{plan.SourceRoleID, plan.TargetRoleID} {
		role, ok := m.roles[roleID]
		if !ok {
			continue
		}
		for _, permission := range role.Permissions {
			union[permission] = struct{}{}
		}
	}
	for _, exclude := range plan.Excludes {
		delete(union, exclude)
	}
	return sortedKeys(union)
}

// postMigrationPermissionsLocked projects the complete permission set a
// source-role holder would hold after the batch: the source binding is
// removed, the target binding is (possibly already) present and contributes
// the plan merged set, while every other bound role contributes its own
// permissions unchanged.
func (m *OrgRoleConsolidationMigrator) postMigrationPermissionsLocked(plan *ConsolidationPlan, binding *HolderBinding) []string {
	merged := stringSet(m.mergedPermissionSetLocked(plan))
	projected := make(map[string]struct{})
	targetAlreadyBound := false
	for _, roleID := range binding.Roles {
		if roleID == plan.SourceRoleID {
			continue
		}
		if roleID == plan.TargetRoleID {
			targetAlreadyBound = true
			for permission := range merged {
				projected[permission] = struct{}{}
			}
			continue
		}
		role, ok := m.roles[roleID]
		if !ok {
			continue
		}
		for _, permission := range role.Permissions {
			projected[permission] = struct{}{}
		}
	}
	if !targetAlreadyBound {
		for permission := range merged {
			projected[permission] = struct{}{}
		}
	}
	return sortedKeys(projected)
}

// migrateBindings performs the per-holder binding swap: the source role is
// removed and the target role is present exactly once.
func migrateBindings(roles []string, sourceRoleID, targetRoleID string) []string {
	next := make([]string, 0, len(roles)+1)
	targetPresent := false
	for _, roleID := range roles {
		if roleID == sourceRoleID {
			continue
		}
		if roleID == targetRoleID {
			targetPresent = true
		}
		next = append(next, roleID)
	}
	if !targetPresent {
		next = append(next, targetRoleID)
	}
	return next
}

func conflictReason(findings []ConflictFinding) string {
	parts := make([]string, 0, len(findings))
	for _, finding := range findings {
		parts = append(parts, finding.Explanation)
	}
	return strings.Join(parts, "; ")
}

func explainConflict(holderID, planID, groupID string, coPresent, before, introduced []string, newlyIntroduced bool) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "holder %s would co-hold mutually exclusive permissions [%s] from exclusion group %s after plan %s",
		holderID, strings.Join(coPresent, ","), groupID, planID)
	if newlyIntroduced {
		fmt.Fprintf(&builder, "; merge newly introduces [%s] (already held within group: [%s])",
			strings.Join(introduced, ","), strings.Join(before, ","))
	} else {
		fmt.Fprintf(&builder, "; the same combination already existed before the merge (already held within group: [%s]), so this plan introduces no new conflict",
			strings.Join(before, ","))
	}
	return builder.String()
}

// classifyLocked evaluates every holder currently bound to the plan source
// role against every registered exclusion group using the holder complete
// post-migration permission set. Only combinations newly introduced by the
// merge land in Conflicts; exempt holders are reported separately.
func (m *OrgRoleConsolidationMigrator) classifyLocked(plan *ConsolidationPlan) (HolderDiff, map[string][]ConflictFinding) {
	diff := HolderDiff{
		Migratable: make([]string, 0),
		Conflicts:  make([]string, 0),
		Exemptions: make([]string, 0),
	}
	findings := make(map[string][]ConflictFinding)

	groupIDs := make([]string, 0, len(m.groups))
	for groupID := range m.groups {
		groupIDs = append(groupIDs, groupID)
	}
	sort.Strings(groupIDs)

	for _, holderID := range m.holdersOfRoleLocked(plan.SourceRoleID) {
		binding := m.holders[holderID]
		if reason, exempted := m.exempt[plan.ID][holderID]; exempted {
			diff.Exemptions = append(diff.Exemptions, holderID)
			findings[holderID] = []ConflictFinding{{
				HolderID:    holderID,
				Explanation: fmt.Sprintf("holder %s is exempted for plan %s (reason: %s); source role %s binding is retained and the holder is not migrated", holderID, plan.ID, reason, plan.SourceRoleID),
			}}
			continue
		}

		currentSet := stringSet(m.rawPermissionsLocked(binding))
		postSet := stringSet(m.postMigrationPermissionsLocked(plan, binding))
		holderFindings := make([]ConflictFinding, 0)
		newConflict := false

		for _, groupID := range groupIDs {
			group := m.groups[groupID]
			groupPermissions := sortedUniqueStrings(group.Permissions)
			coPresent := make([]string, 0)
			for _, permission := range groupPermissions {
				if _, ok := postSet[permission]; ok {
					coPresent = append(coPresent, permission)
				}
			}
			if len(coPresent) < 2 {
				continue
			}
			before := make([]string, 0)
			introduced := make([]string, 0)
			for _, permission := range coPresent {
				if _, ok := currentSet[permission]; ok {
					before = append(before, permission)
				} else {
					introduced = append(introduced, permission)
				}
			}
			newlyIntroduced := len(introduced) > 0
			if newlyIntroduced {
				newConflict = true
			}
			holderFindings = append(holderFindings, ConflictFinding{
				HolderID:              holderID,
				GroupID:               groupID,
				GroupPermissions:      groupPermissions,
				CoPresentPermissions:  coPresent,
				PreviouslyCoPresent:   before,
				IntroducedPermissions: introduced,
				NewlyIntroduced:       newlyIntroduced,
				Explanation:           explainConflict(holderID, plan.ID, groupID, coPresent, before, introduced, newlyIntroduced),
			})
		}

		findings[holderID] = holderFindings
		if newConflict {
			diff.Conflicts = append(diff.Conflicts, holderID)
		} else {
			diff.Migratable = append(diff.Migratable, holderID)
		}
	}
	return diff, findings
}

func (m *OrgRoleConsolidationMigrator) targetHintLocked(sourceRoleID string) string {
	hint := ""
	for _, plan := range m.plans {
		if plan.SourceRoleID != sourceRoleID {
			continue
		}
		if plan.Status == PlanStatusAborted || plan.Status == PlanStatusRetired {
			continue
		}
		if plan.TargetRoleID != "" {
			hint = plan.TargetRoleID
		}
	}
	return hint
}

// RegisterRole registers a role definition in the active state.
func (m *OrgRoleConsolidationMigrator) RegisterRole(role RoleDefinition) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if strings.TrimSpace(role.ID) == "" {
		return fmt.Errorf("%w: role id is empty", ErrInvalidArgument)
	}
	if _, exists := m.roles[role.ID]; exists {
		return fmt.Errorf("%w: %s", ErrRoleExists, role.ID)
	}
	stored := role
	stored.Permissions = sortedUniqueStrings(role.Permissions)
	stored.Status = RoleStatusActive
	m.roles[role.ID] = &stored
	return nil
}

// AddExclusionGroup registers a set of mutually exclusive permissions.
func (m *OrgRoleConsolidationMigrator) AddExclusionGroup(group ExclusionGroup) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if strings.TrimSpace(group.ID) == "" {
		return fmt.Errorf("%w: exclusion group id is empty", ErrInvalidArgument)
	}
	if _, exists := m.groups[group.ID]; exists {
		return fmt.Errorf("%w: %s", ErrExclusionGroupExists, group.ID)
	}
	stored := ExclusionGroup{ID: group.ID, Permissions: sortedUniqueStrings(group.Permissions)}
	m.groups[group.ID] = &stored
	return nil
}

// RegisterHolder registers a holder and their role bindings.
func (m *OrgRoleConsolidationMigrator) RegisterHolder(binding HolderBinding) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if strings.TrimSpace(binding.HolderID) == "" {
		return fmt.Errorf("%w: holder id is empty", ErrInvalidArgument)
	}
	if _, exists := m.holders[binding.HolderID]; exists {
		return fmt.Errorf("%w: %s", ErrHolderExists, binding.HolderID)
	}
	roles := dedupePreserve(binding.Roles)
	m.holders[binding.HolderID] = &HolderBinding{HolderID: binding.HolderID, Roles: roles}
	return nil
}

// CreatePlan creates a draft consolidation plan. Every explicit exclude must
// be a member of the source/target permission union.
func (m *OrgRoleConsolidationMigrator) CreatePlan(sourceRoleID, targetRoleID string, excludes []string) (ConsolidationPlan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if strings.TrimSpace(sourceRoleID) == "" || strings.TrimSpace(targetRoleID) == "" {
		return ConsolidationPlan{}, fmt.Errorf("%w: source and target role ids are required", ErrInvalidArgument)
	}
	if _, err := m.roleLocked(sourceRoleID); err != nil {
		return ConsolidationPlan{}, err
	}
	if _, err := m.roleLocked(targetRoleID); err != nil {
		return ConsolidationPlan{}, err
	}
	union := make(map[string]struct{})
	for _, roleID := range []string{sourceRoleID, targetRoleID} {
		role := m.roles[roleID]
		for _, permission := range role.Permissions {
			union[permission] = struct{}{}
		}
	}
	for _, exclude := range excludes {
		if _, ok := union[exclude]; !ok {
			return ConsolidationPlan{}, fmt.Errorf("%w: %q", ErrInvalidExclude, exclude)
		}
	}
	m.planSeq++
	planID := fmt.Sprintf("plan-%d", m.planSeq)
	plan := &ConsolidationPlan{
		ID:           planID,
		SourceRoleID: sourceRoleID,
		TargetRoleID: targetRoleID,
		Excludes:     append([]string(nil), excludes...),
		Status:       PlanStatusDraft,
		Version:      0,
	}
	m.plans[planID] = plan
	m.exempt[planID] = make(map[string]string)
	m.states[planID] = make(map[string]string)
	m.findings[planID] = make(map[string][]ConflictFinding)
	return *plan, nil
}

// PreviewUnion returns the merged permission set after explicit excludes.
// It is read-only: it never touches roles, plan status or plan version.
func (m *OrgRoleConsolidationMigrator) PreviewUnion(planID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return nil, err
	}
	return m.mergedPermissionSetLocked(plan), nil
}

// HolderDiff returns the current holder grouping for a plan. It is a query
// and does not advance the plan state or version.
func (m *OrgRoleConsolidationMigrator) HolderDiff(planID string) (HolderDiff, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return HolderDiff{}, err
	}
	diff, _ := m.classifyLocked(plan)
	return diff, nil
}

// RecheckConflicts recomputes conflicts from the post-migration permission
// sets, records the per-person trace and moves the plan to migratable while
// bumping the plan version.
func (m *OrgRoleConsolidationMigrator) RecheckConflicts(planID string) (HolderDiff, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return HolderDiff{}, err
	}
	switch plan.Status {
	case PlanStatusMigratable, PlanStatusDraft, PlanStatusPrechecking:
	default:
		return HolderDiff{}, fmt.Errorf("%w: plan %s status %s", ErrPlanState, planID, plan.Status)
	}
	diff, findings := m.classifyLocked(plan)
	m.findings[planID] = findings
	plan.Status = PlanStatusMigratable
	plan.Version++
	return diff, nil
}

// ConflictTrace returns every exclusion-group evaluation for the holders of
// the plan source role, keyed by holder ID.
func (m *OrgRoleConsolidationMigrator) ConflictTrace(planID string) (map[string][]ConflictFinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return nil, err
	}
	_, findings := m.classifyLocked(plan)
	return findings, nil
}

// RegisterExemption records a source-role holder that must stay on the old
// role and sit in the exemption list instead of migrating.
func (m *OrgRoleConsolidationMigrator) RegisterExemption(planID, holderID, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return err
	}
	switch plan.Status {
	case PlanStatusDraft, PlanStatusPrechecking, PlanStatusMigratable:
	default:
		return fmt.Errorf("%w: plan %s status %s", ErrPlanState, planID, plan.Status)
	}
	binding, ok := m.holders[holderID]
	if !ok || !hasString(binding.Roles, plan.SourceRoleID) {
		return fmt.Errorf("%w: holder %s", ErrHolderNotInPlan, holderID)
	}
	if m.exempt[planID] == nil {
		m.exempt[planID] = make(map[string]string)
	}
	m.exempt[planID][holderID] = reason
	return nil
}

// strandPendingBatchLocked implements the read-only fence: when the old role
// is switched to read-only before the migration batch has committed, the
// unfinished batch is stranded as a whole; no binding is changed and every
// pending holder remains on the old role.
func (m *OrgRoleConsolidationMigrator) strandPendingBatchLocked(plan *ConsolidationPlan) (MigrationResult, error) {
	_, findings := m.classifyLocked(plan)
	m.findings[plan.ID] = findings
	result := MigrationResult{Items: make([]MigrationItem, 0)}
	for _, holderID := range m.holdersOfRoleLocked(plan.SourceRoleID) {
		if _, exempted := m.exempt[plan.ID][holderID]; exempted {
			m.states[plan.ID][holderID] = HolderStateExempt
			result.Exemptions++
			result.Items = append(result.Items, MigrationItem{
				HolderID: holderID,
				State:    HolderStateExempt,
				Reason:   fmt.Sprintf("holder %s is exempted for plan %s and retained on %s while the pending batch was stranded by the read-only switch", holderID, plan.ID, plan.SourceRoleID),
			})
			continue
		}
		m.states[plan.ID][holderID] = HolderStateConflict
		result.Conflicts++
		reason := fmt.Sprintf("unfinished migration batch for plan %s was stranded because role %s entered read-only before the batch committed; holder %s keeps its original bindings and permissions", plan.ID, plan.SourceRoleID, holderID)
		if detail := conflictReason(findings[holderID]); detail != "" {
			reason += " | " + detail
		}
		result.Items = append(result.Items, MigrationItem{HolderID: holderID, State: HolderStateConflict, Reason: reason})
	}
	return result, nil
}

// Migrate moves every non-conflicting, non-exempt holder in one serialized
// batch. The plan must have completed conflict recheck and be migratable.
// A second migration on the same plan is rejected by the state/version chain.
func (m *OrgRoleConsolidationMigrator) Migrate(planID string) (MigrationResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return MigrationResult{}, err
	}
	if plan.Status != PlanStatusMigratable {
		return MigrationResult{}, fmt.Errorf("%w: plan %s status %s", ErrPlanState, planID, plan.Status)
	}
	sourceRole, err := m.roleLocked(plan.SourceRoleID)
	if err != nil {
		return MigrationResult{}, err
	}
	if sourceRole.Status == RoleStatusReadOnly {
		return m.strandPendingBatchLocked(plan)
	}

	diff, findings := m.classifyLocked(plan)
	m.findings[plan.ID] = findings
	exemptions := stringSet(diff.Exemptions)
	conflicts := stringSet(diff.Conflicts)
	mergedPermissions := strings.Join(m.mergedPermissionSetLocked(plan), ",")
	excluded := strings.Join(sortedUniqueStrings(plan.Excludes), ",")

	result := MigrationResult{Items: make([]MigrationItem, 0)}
	for _, holderID := range m.holdersOfRoleLocked(plan.SourceRoleID) {
		_, isExempt := exemptions[holderID]
		_, isConflict := conflicts[holderID]
		switch {
		case isExempt:
			m.states[plan.ID][holderID] = HolderStateExempt
			result.Exemptions++
			result.Items = append(result.Items, MigrationItem{
				HolderID: holderID,
				State:    HolderStateExempt,
				Reason: fmt.Sprintf("holder %s exempted for plan %s (reason: %s); source role %s binding and permissions are retained",
					holderID, plan.ID, m.exempt[plan.ID][holderID], plan.SourceRoleID),
			})
		case isConflict:
			m.states[plan.ID][holderID] = HolderStateConflict
			result.Conflicts++
			result.Items = append(result.Items, MigrationItem{
				HolderID: holderID,
				State:    HolderStateConflict,
				Reason:   conflictReason(findings[holderID]),
			})
		default:
			binding := m.holders[holderID]
			binding.Roles = migrateBindings(binding.Roles, plan.SourceRoleID, plan.TargetRoleID)
			m.states[plan.ID][holderID] = HolderStateMigrated
			result.Migrated++
			result.Items = append(result.Items, MigrationItem{
				HolderID: holderID,
				State:    HolderStateMigrated,
				Reason: fmt.Sprintf("holder %s migrated under plan %s: binding %s removed and binding %s ensured exactly once; merged permissions [%s] with explicit excludes [%s]",
					holderID, plan.ID, plan.SourceRoleID, plan.TargetRoleID, mergedPermissions, excluded),
			})
		}
	}

	plan.Status = PlanStatusMerged
	plan.Version++
	return result, nil
}

// SetReadOnly switches the old role to read-only and reports the live number
// of holders still bound to it. Repeated calls are idempotent and do not
// advance the version again.
func (m *OrgRoleConsolidationMigrator) SetReadOnly(planID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return 0, err
	}
	if plan.Status == PlanStatusAborted {
		return 0, fmt.Errorf("%w: plan %s is aborted", ErrPlanState, planID)
	}
	if plan.Status == PlanStatusRetired {
		return 0, fmt.Errorf("%w: plan %s is retired", ErrPlanState, planID)
	}
	role, err := m.roleLocked(plan.SourceRoleID)
	if err != nil {
		return 0, err
	}
	if role.Status == RoleStatusRetired {
		return 0, fmt.Errorf("%w: role %s", ErrRoleRetired, role.ID)
	}
	if role.Status != RoleStatusReadOnly {
		role.Status = RoleStatusReadOnly
		plan.Version++
	}
	return len(m.holdersOfRoleLocked(plan.SourceRoleID)), nil
}

// GrantRole grants a role to an existing holder. Read-only and retired roles
// reject every new grant; the read-only error hints at the consolidation
// target role.
func (m *OrgRoleConsolidationMigrator) GrantRole(holderID, roleID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if _, err := m.holderLocked(holderID); err != nil {
		return err
	}
	role, err := m.roleLocked(roleID)
	if err != nil {
		return err
	}
	switch role.Status {
	case RoleStatusRetired:
		return fmt.Errorf("%w: role %s", ErrRoleRetired, roleID)
	case RoleStatusReadOnly:
		if target := m.targetHintLocked(roleID); target != "" {
			return fmt.Errorf("%w: role %s is read-only; grant the consolidation target role %s instead", ErrRoleReadOnly, roleID, target)
		}
		return fmt.Errorf("%w: role %s is read-only", ErrRoleReadOnly, roleID)
	}
	binding := m.holders[holderID]
	if hasString(binding.Roles, roleID) {
		return nil
	}
	binding.Roles = append(append([]string(nil), binding.Roles...), roleID)
	return nil
}

// RetireOldRole retires the source role only when it is read-only and no
// holder remains bound. Otherwise it returns ErrHoldersRemain together with
// the live blocker list and leaves the role read-only.
func (m *OrgRoleConsolidationMigrator) RetireOldRole(planID string) (RetireResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return RetireResult{}, err
	}
	if plan.Status == PlanStatusAborted {
		return RetireResult{RoleID: plan.SourceRoleID}, fmt.Errorf("%w: plan %s is aborted", ErrPlanState, planID)
	}
	if plan.Status == PlanStatusRetired {
		return RetireResult{RoleID: plan.SourceRoleID}, fmt.Errorf("%w: plan %s is already retired", ErrPlanState, planID)
	}
	role, err := m.roleLocked(plan.SourceRoleID)
	if err != nil {
		return RetireResult{}, err
	}
	blockers := m.holdersOfRoleLocked(plan.SourceRoleID)
	if role.Status != RoleStatusReadOnly {
		return RetireResult{RoleID: role.ID, Blockers: blockers},
			fmt.Errorf("%w: role %s must be switched to read-only before retirement", ErrPlanState, role.ID)
	}
	if len(blockers) > 0 {
		return RetireResult{RoleID: role.ID, Blockers: blockers},
			fmt.Errorf("%w: %d holder(s) still bound to %s: %s", ErrHoldersRemain, len(blockers), role.ID, strings.Join(blockers, ","))
	}
	role.Status = RoleStatusRetired
	plan.Status = PlanStatusRetired
	plan.Version++
	return RetireResult{RoleID: role.ID, Blockers: make([]string, 0)}, nil
}

// PlanStatus returns the current plan state.
func (m *OrgRoleConsolidationMigrator) PlanStatus(planID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return "", err
	}
	return plan.Status, nil
}

// PlanVersion returns the current plan version.
func (m *OrgRoleConsolidationMigrator) PlanVersion(planID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return 0, err
	}
	return plan.Version, nil
}

// HolderState returns the per-plan migration state of a holder. Holders that
// belong to the plan source role but have not been processed yet report
// pending.
func (m *OrgRoleConsolidationMigrator) HolderState(planID, holderID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return "", err
	}
	if state, ok := m.states[planID][holderID]; ok {
		return state, nil
	}
	binding, ok := m.holders[holderID]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrHolderNotFound, holderID)
	}
	if hasString(binding.Roles, plan.SourceRoleID) {
		return HolderStatePending, nil
	}
	if _, exempted := m.exempt[planID][holderID]; exempted {
		return HolderStatePending, nil
	}
	return "", fmt.Errorf("%w: holder %s", ErrHolderNotInPlan, holderID)
}

// PermissionsOf returns the sorted, de-duplicated effective permission set
// of a holder. Completed plan migrations project the plan merged set onto
// the target binding so explicit excludes never leak through the target
// role definition.
func (m *OrgRoleConsolidationMigrator) PermissionsOf(holderID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	binding, err := m.holderLocked(holderID)
	if err != nil {
		return nil, err
	}
	projectedTargets := make(map[string]map[string]struct{})
	for planID, holderStates := range m.states {
		if holderStates[holderID] != HolderStateMigrated {
			continue
		}
		plan := m.plans[planID]
		if plan == nil {
			continue
		}
		if _, exists := projectedTargets[plan.TargetRoleID]; !exists {
			projectedTargets[plan.TargetRoleID] = stringSet(m.mergedPermissionSetLocked(plan))
		}
	}
	permissions := make(map[string]struct{})
	for _, roleID := range binding.Roles {
		if projected, managed := projectedTargets[roleID]; managed {
			for permission := range projected {
				permissions[permission] = struct{}{}
			}
			continue
		}
		role, ok := m.roles[roleID]
		if !ok {
			continue
		}
		for _, permission := range role.Permissions {
			permissions[permission] = struct{}{}
		}
	}
	return sortedKeys(permissions), nil
}

// AbortPlan aborts a plan that has not been merged yet. An aborted plan can
// never migrate; a fresh plan is required for a new consolidation.
func (m *OrgRoleConsolidationMigrator) AbortPlan(planID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	plan, err := m.planLocked(planID)
	if err != nil {
		return err
	}
	switch plan.Status {
	case PlanStatusAborted:
		return nil
	case PlanStatusMerged, PlanStatusRetired:
		return fmt.Errorf("%w: plan %s status %s", ErrPlanState, planID, plan.Status)
	default:
		plan.Status = PlanStatusAborted
		return nil
	}
}

// RoleStatus returns the current state of a role.
func (m *OrgRoleConsolidationMigrator) RoleStatus(roleID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	role, err := m.roleLocked(roleID)
	if err != nil {
		return "", err
	}
	return role.Status, nil
}

// HoldersOf returns the sorted holder IDs currently bound to a role.
func (m *OrgRoleConsolidationMigrator) HoldersOf(roleID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()
	if _, err := m.roleLocked(roleID); err != nil {
		return nil, err
	}
	return m.holdersOfRoleLocked(roleID), nil
}
