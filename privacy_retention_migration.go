package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPolicy      = errors.New("invalid retention policy")
	ErrVersionExists      = errors.New("retention policy version already published")
	ErrVersionOrder       = errors.New("retention policy version must increase")
	ErrVersionNotFound    = errors.New("retention policy version not found")
	ErrInvalidRule        = errors.New("invalid retention rule")
	ErrObjectExists       = errors.New("data object already registered")
	ErrObjectNotFound     = errors.New("data object not found")
	ErrObjectUnknownClass = errors.New("data object class is not covered by the current policy")
	ErrObjectMissingBasis = errors.New("data object has no basis date for its class")
	ErrPlanNotFound       = errors.New("migration plan not found")
	ErrPlanNotDraft       = errors.New("migration plan is not in draft state")
	ErrPlanFrozen         = errors.New("migration plan members are frozen")
	ErrPlanNotExecuting   = errors.New("migration plan is not executing")
	ErrPlanCompleted      = errors.New("migration plan already completed")
	ErrPlanReadOnly       = errors.New("migration plan belongs to an old generation and is read only")
	ErrMemberNotFound     = errors.New("object is not a member of the migration plan")
	ErrBadSnapshot        = errors.New("malformed retention migration snapshot")
)

// Retention basis values.
const (
	BasisCreated = "created"
	BasisClosed  = "closed"
)

// Policy states.
const (
	PolicyStatePublished  = "published"
	PolicyStateSuperseded = "superseded"
)

// Migration plan states.
const (
	PlanStateDraft     = "draft"
	PlanStateFrozen    = "frozen"
	PlanStateExecuting = "executing"
	PlanStateCompleted = "completed"
	PlanStateVoided    = "voided"
	PlanStateReadOnly  = "read_only"
)

// RetentionRule is the retention length and expiry basis of one data class.
type RetentionRule struct {
	Class           string
	RetentionMonths int
	Basis           string
}

// RetentionPolicy is one published version of the retention rules.
type RetentionPolicy struct {
	Version     int
	Rules       []RetentionRule
	State       string
	PublishedAt time.Time
}

// DataObject is one object whose expiry follows a policy version.
type DataObject struct {
	ID            string
	Class         string
	CreatedAt     time.Time
	ClosedAt      time.Time
	PolicyVersion int
	Expiry        time.Time
	LegalHold     bool
}

// ClassDiff is the retention difference of one data class between two versions.
type ClassDiff struct {
	Class     string
	OldMonths int
	NewMonths int
	OldBasis  string
	NewBasis  string
	Changed   bool
}

// MigrationPlan is the frozen member set moving from one policy version to another.
type MigrationPlan struct {
	ID          string
	FromVersion int
	ToVersion   int
	State       string
	Generation  int
	Members     []string
	Skipped     []string
	Migrated    []string
	CreatedAt   time.Time
	FrozenAt    time.Time
	CompletedAt time.Time
}

// MigrationResult reports the outcome of executing one migration plan.
type MigrationResult struct {
	PlanID    string
	Migrated  int
	Skipped   int
	Remaining int
	State     string
}

// PrivacyRetentionMigration owns policy version differences, frozen migration
// plans and generation advancement.
type PrivacyRetentionMigration struct {
	mu         sync.Mutex
	policies   map[int]*RetentionPolicy
	latest     int
	generation int
	objects    map[string]*DataObject
	plans      map[string]*MigrationPlan
	seq        int
}

// NewPrivacyRetentionMigration builds an empty retention migration module.
func NewPrivacyRetentionMigration() *PrivacyRetentionMigration {
	return &PrivacyRetentionMigration{
		policies: make(map[int]*RetentionPolicy),
		objects:  make(map[string]*DataObject),
		plans:    make(map[string]*MigrationPlan),
	}
}

// PublishPolicy publishes one increasing retention policy version.
func (m *PrivacyRetentionMigration) PublishPolicy(version int, rules []RetentionRule, at time.Time) error {
	return errNotImplemented
}

// Policy returns one retention policy version.
func (m *PrivacyRetentionMigration) Policy(version int) (RetentionPolicy, bool) {
	return RetentionPolicy{}, false
}

// LatestPolicy returns the current retention policy version.
func (m *PrivacyRetentionMigration) LatestPolicy() (RetentionPolicy, bool) {
	return RetentionPolicy{}, false
}

// Generation returns the current policy generation.
func (m *PrivacyRetentionMigration) Generation() int {
	return 0
}

// AddObject registers one data object under the latest policy.
func (m *PrivacyRetentionMigration) AddObject(obj DataObject) error {
	return errNotImplemented
}

// ObjectState returns the current policy version and expiry of one object.
func (m *PrivacyRetentionMigration) ObjectState(objectID string) (DataObject, bool) {
	return DataObject{}, false
}

// Diff compares the data class rules of two policy versions.
func (m *PrivacyRetentionMigration) Diff(fromVersion, toVersion int) ([]ClassDiff, error) {
	return nil, errNotImplemented
}

// CreatePlan builds a draft migration plan from the version difference.
func (m *PrivacyRetentionMigration) CreatePlan(fromVersion, toVersion int, at time.Time) (string, error) {
	return "", errNotImplemented
}

// AddMember adds one object to a draft migration plan.
func (m *PrivacyRetentionMigration) AddMember(planID, objectID string) error {
	return errNotImplemented
}

// FreezePlan freezes the member set of one draft migration plan.
func (m *PrivacyRetentionMigration) FreezePlan(planID string, at time.Time) error {
	return errNotImplemented
}

// StartPlan moves one frozen plan into execution.
func (m *PrivacyRetentionMigration) StartPlan(planID string) error {
	return errNotImplemented
}

// ExecutePlan migrates the frozen members of one executing plan.
func (m *PrivacyRetentionMigration) ExecutePlan(planID string, at time.Time) (MigrationResult, error) {
	return MigrationResult{}, errNotImplemented
}

// VoidPlan voids one plan before it completes.
func (m *PrivacyRetentionMigration) VoidPlan(planID, reason string) error {
	return errNotImplemented
}

// PlanInfo returns one migration plan.
func (m *PrivacyRetentionMigration) PlanInfo(planID string) (MigrationPlan, bool) {
	return MigrationPlan{}, false
}

// Snapshot serialises policies, objects, plans and the generation counter.
func (m *PrivacyRetentionMigration) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (m *PrivacyRetentionMigration) Restore(data []byte) error {
	return errNotImplemented
}
