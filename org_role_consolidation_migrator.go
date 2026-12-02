package task

import (
	"errors"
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

var errNotImplemented = errors.New("org role consolidation: not implemented")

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

// OrgRoleConsolidationMigrator owns roles, holders and consolidation plans.
type OrgRoleConsolidationMigrator struct {
	mu      sync.Mutex
	roles   map[string]*RoleDefinition
	holders map[string]*HolderBinding
	groups  map[string]*ExclusionGroup
	plans   map[string]*ConsolidationPlan
	exempt  map[string]map[string]string
	states  map[string]map[string]string
	planSeq int
}

// NewOrgRoleConsolidationMigrator builds an empty consolidation store.
func NewOrgRoleConsolidationMigrator() *OrgRoleConsolidationMigrator {
	return &OrgRoleConsolidationMigrator{
		roles:   make(map[string]*RoleDefinition),
		holders: make(map[string]*HolderBinding),
		groups:  make(map[string]*ExclusionGroup),
		plans:   make(map[string]*ConsolidationPlan),
		exempt:  make(map[string]map[string]string),
		states:  make(map[string]map[string]string),
	}
}

// RegisterRole registers a role definition in the active state.
func (m *OrgRoleConsolidationMigrator) RegisterRole(role RoleDefinition) error {
	return errNotImplemented
}

// AddExclusionGroup registers a set of mutually exclusive permissions.
func (m *OrgRoleConsolidationMigrator) AddExclusionGroup(group ExclusionGroup) error {
	return errNotImplemented
}

// RegisterHolder registers a holder and their role bindings.
func (m *OrgRoleConsolidationMigrator) RegisterHolder(binding HolderBinding) error {
	return errNotImplemented
}

// CreatePlan creates a draft consolidation plan.
func (m *OrgRoleConsolidationMigrator) CreatePlan(sourceRoleID, targetRoleID string, excludes []string) (ConsolidationPlan, error) {
	return ConsolidationPlan{}, errNotImplemented
}

// PreviewUnion returns the merged permission set after explicit excludes.
func (m *OrgRoleConsolidationMigrator) PreviewUnion(planID string) ([]string, error) {
	return nil, errNotImplemented
}

// HolderDiff returns the current holder grouping for a plan.
func (m *OrgRoleConsolidationMigrator) HolderDiff(planID string) (HolderDiff, error) {
	return HolderDiff{}, errNotImplemented
}

// RecheckConflicts recomputes conflicts and moves the plan to migratable.
func (m *OrgRoleConsolidationMigrator) RecheckConflicts(planID string) (HolderDiff, error) {
	return HolderDiff{}, errNotImplemented
}

// RegisterExemption records a holder that must stay on the old role.
func (m *OrgRoleConsolidationMigrator) RegisterExemption(planID, holderID, reason string) error {
	return errNotImplemented
}

// Migrate moves every non-conflicting, non-exempt holder in one batch.
func (m *OrgRoleConsolidationMigrator) Migrate(planID string) (MigrationResult, error) {
	return MigrationResult{}, errNotImplemented
}

// SetReadOnly switches the old role to read-only and reports remaining holders.
func (m *OrgRoleConsolidationMigrator) SetReadOnly(planID string) (int, error) {
	return 0, errNotImplemented
}

// GrantRole grants a role to an existing holder.
func (m *OrgRoleConsolidationMigrator) GrantRole(holderID, roleID string) error {
	return errNotImplemented
}

// RetireOldRole retires the old role when no holder remains.
func (m *OrgRoleConsolidationMigrator) RetireOldRole(planID string) (RetireResult, error) {
	return RetireResult{}, errNotImplemented
}

// PlanStatus returns the current plan state.
func (m *OrgRoleConsolidationMigrator) PlanStatus(planID string) (string, error) {
	return "", errNotImplemented
}

// PlanVersion returns the current plan version.
func (m *OrgRoleConsolidationMigrator) PlanVersion(planID string) (int, error) {
	return 0, errNotImplemented
}

// HolderState returns the state of a holder in a plan.
func (m *OrgRoleConsolidationMigrator) HolderState(planID, holderID string) (string, error) {
	return "", errNotImplemented
}

// PermissionsOf returns the effective permission set of a holder.
func (m *OrgRoleConsolidationMigrator) PermissionsOf(holderID string) ([]string, error) {
	return nil, errNotImplemented
}

// AbortPlan aborts a plan before it is merged.
func (m *OrgRoleConsolidationMigrator) AbortPlan(planID string) error {
	return errNotImplemented
}

// RoleStatus returns the current state of a role.
func (m *OrgRoleConsolidationMigrator) RoleStatus(roleID string) (string, error) {
	return "", errNotImplemented
}

// HoldersOf returns the holders bound to a role.
func (m *OrgRoleConsolidationMigrator) HoldersOf(roleID string) ([]string, error) {
	return nil, errNotImplemented
}
