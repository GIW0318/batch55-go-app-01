package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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

// Migration record outcomes.
const (
	RecordOutcomeMigrated    = "migrated"
	RecordOutcomeSkippedHold = "skipped_legal_hold"
)

const snapshotKind = "gsb/batch55-go-app-privacy-07/snapshot"
const snapshotFormat = 1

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

// PublishBatch is one independent policy publication in the generation ledger.
type PublishBatch struct {
	BatchID     string    `json:"batch_id"`
	Version     int       `json:"version"`
	Generation  int       `json:"generation"`
	PublishedAt time.Time `json:"published_at"`
	ClassCount  int       `json:"class_count"`
}

// MigrationRecord is one per-object migration entry in the audit ledger.
type MigrationRecord struct {
	RecordID    string    `json:"record_id"`
	PlanID      string    `json:"plan_id"`
	Generation  int       `json:"generation"`
	ObjectID    string    `json:"object_id"`
	FromVersion int       `json:"from_version"`
	ToVersion   int       `json:"to_version"`
	Outcome     string    `json:"outcome"`
	FromExpiry  time.Time `json:"from_expiry"`
	ToExpiry    time.Time `json:"to_expiry"`
	At          time.Time `json:"at"`
	Reason      string    `json:"reason,omitempty"`
}

// snapshotEnvelope is the versioned payload produced by Snapshot.
type snapshotEnvelope struct {
	Kind        string            `json:"kind"`
	Format      int               `json:"format"`
	Generation  int               `json:"generation"`
	Latest      int               `json:"latest"`
	Seq         int               `json:"seq"`
	BatchSeq    int               `json:"batch_seq"`
	RecordSeq   int               `json:"record_seq"`
	Policies    []RetentionPolicy `json:"policies"`
	Objects     []DataObject      `json:"objects"`
	Plans       []MigrationPlan   `json:"plans"`
	Batches     []PublishBatch    `json:"batches"`
	Records     []MigrationRecord `json:"records"`
	VoidReasons map[string]string `json:"void_reasons,omitempty"`
}

// PrivacyRetentionMigration owns policy version differences, frozen migration
// plans and generation advancement. The three ledgers (class diffs, frozen
// plans and the generation/batch ledger) are kept strictly separate.
type PrivacyRetentionMigration struct {
	mu          sync.Mutex
	policies    map[int]*RetentionPolicy
	latest      int
	generation  int
	objects     map[string]*DataObject
	plans       map[string]*MigrationPlan
	seq         int
	batchSeq    int
	recordSeq   int
	batches     []PublishBatch
	records     []MigrationRecord
	voidReasons map[string]string
}

// NewPrivacyRetentionMigration builds an empty retention migration module.
func NewPrivacyRetentionMigration() *PrivacyRetentionMigration {
	return &PrivacyRetentionMigration{
		policies:    make(map[int]*RetentionPolicy),
		objects:     make(map[string]*DataObject),
		plans:       make(map[string]*MigrationPlan),
		voidReasons: make(map[string]string),
	}
}

// PublishPolicy publishes one increasing retention policy version. Each
// successful publication opens a new generation batch and turns every plan
// stamped with an older generation into a read-only old-generation plan.
func (m *PrivacyRetentionMigration) PublishPolicy(version int, rules []RetentionRule, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.policies[version]; exists {
		return fmt.Errorf("%w: version %d is already published", ErrVersionExists, version)
	}
	if version <= m.latest {
		return fmt.Errorf("%w: version %d must be greater than current %d", ErrVersionOrder, version, m.latest)
	}
	if len(rules) == 0 {
		return fmt.Errorf("%w: no retention rules", ErrInvalidPolicy)
	}
	if err := validateRules(rules); err != nil {
		return err
	}

	if previous, ok := m.policies[m.latest]; ok {
		previous.State = PolicyStateSuperseded
	}

	publishedRules := append([]RetentionRule(nil), rules...)
	policy := &RetentionPolicy{
		Version:     version,
		Rules:       publishedRules,
		State:       PolicyStatePublished,
		PublishedAt: at,
	}
	m.policies[version] = policy
	m.latest = version
	m.generation++

	m.batchSeq++
	m.batches = append(m.batches, PublishBatch{
		BatchID:     fmt.Sprintf("batch-%d", m.batchSeq),
		Version:     version,
		Generation:  m.generation,
		PublishedAt: at,
		ClassCount:  len(publishedRules),
	})

	m.supersedeOlderPlansLocked(m.generation)
	return nil
}

// Policy returns one retention policy version.
func (m *PrivacyRetentionMigration) Policy(version int) (RetentionPolicy, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	policy, ok := m.policies[version]
	if !ok {
		return RetentionPolicy{}, false
	}
	return clonePolicy(policy), true
}

// LatestPolicy returns the current retention policy version.
func (m *PrivacyRetentionMigration) LatestPolicy() (RetentionPolicy, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	policy, ok := m.policies[m.latest]
	if !ok {
		return RetentionPolicy{}, false
	}
	return clonePolicy(policy), true
}

// Generation returns the current policy generation counter. Each successful
// policy publication advances it by one and never moves backwards.
func (m *PrivacyRetentionMigration) Generation() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.generation
}

// AddObject registers one data object under the latest policy and computes its
// initial expiry from that policy's class rule.
func (m *PrivacyRetentionMigration) AddObject(obj DataObject) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if obj.ID == "" {
		return fmt.Errorf("%w: empty object id", ErrObjectNotFound)
	}
	if _, exists := m.objects[obj.ID]; exists {
		return fmt.Errorf("%w: %s", ErrObjectExists, obj.ID)
	}
	latest, ok := m.policies[m.latest]
	if !ok {
		return fmt.Errorf("%w: no published retention policy", ErrObjectUnknownClass)
	}
	rule, ok := findRule(latest, obj.Class)
	if !ok {
		return fmt.Errorf("%w: class %q", ErrObjectUnknownClass, obj.Class)
	}
	expiry, err := retentionExpiry(rule, obj)
	if err != nil {
		return err
	}

	stored := obj
	stored.PolicyVersion = m.latest
	stored.Expiry = expiry
	m.objects[obj.ID] = &stored
	return nil
}

// ObjectState returns the current policy version and expiry of one object.
func (m *PrivacyRetentionMigration) ObjectState(objectID string) (DataObject, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	obj, ok := m.objects[objectID]
	if !ok {
		return DataObject{}, false
	}
	return *obj, true
}

// Diff compares the data class rules of two policy versions. Every class from
// either version is returned; Changed marks whether months or basis moved.
func (m *PrivacyRetentionMigration) Diff(fromVersion, toVersion int) ([]ClassDiff, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	from, ok := m.policies[fromVersion]
	if !ok {
		return nil, fmt.Errorf("%w: from version %d", ErrVersionNotFound, fromVersion)
	}
	to, ok := m.policies[toVersion]
	if !ok {
		return nil, fmt.Errorf("%w: to version %d", ErrVersionNotFound, toVersion)
	}
	if fromVersion >= toVersion {
		return nil, fmt.Errorf("%w: %d -> %d", ErrVersionOrder, fromVersion, toVersion)
	}

	fromRules := ruleMap(from)
	toRules := ruleMap(to)
	classSet := make(map[string]struct{})
	for class := range fromRules {
		classSet[class] = struct{}{}
	}
	for class := range toRules {
		classSet[class] = struct{}{}
	}
	classes := make([]string, 0, len(classSet))
	for class := range classSet {
		classes = append(classes, class)
	}
	sort.Strings(classes)

	diffs := make([]ClassDiff, 0, len(classes))
	for _, class := range classes {
		diff := ClassDiff{Class: class}
		if oldRule, ok := fromRules[class]; ok {
			diff.OldMonths = oldRule.RetentionMonths
			diff.OldBasis = oldRule.Basis
		}
		if newRule, ok := toRules[class]; ok {
			diff.NewMonths = newRule.RetentionMonths
			diff.NewBasis = newRule.Basis
		}
		diff.Changed = diff.OldMonths != diff.NewMonths || diff.OldBasis != diff.NewBasis
		diffs = append(diffs, diff)
	}
	return diffs, nil
}

// CreatePlan builds a draft migration plan from the version difference. Only
// objects whose computed expiry differs between the two versions become
// members; members are ordered by object identifier.
func (m *PrivacyRetentionMigration) CreatePlan(fromVersion, toVersion int, at time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	from, ok := m.policies[fromVersion]
	if !ok {
		return "", fmt.Errorf("%w: from version %d", ErrVersionNotFound, fromVersion)
	}
	to, ok := m.policies[toVersion]
	if !ok {
		return "", fmt.Errorf("%w: to version %d", ErrVersionNotFound, toVersion)
	}
	if fromVersion >= toVersion {
		return "", fmt.Errorf("%w: %d -> %d", ErrVersionOrder, fromVersion, toVersion)
	}

	m.seq++
	planID := fmt.Sprintf("plan-%d", m.seq)
	plan := &MigrationPlan{
		ID:          planID,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		State:       PlanStateDraft,
		Generation:  m.generation,
		Members:     []string{},
		Skipped:     []string{},
		Migrated:    []string{},
		CreatedAt:   at,
	}
	plan.Members = m.selectMembersLocked(from, to)
	m.plans[planID] = plan
	return planID, nil
}

// AddMember supplements a draft plan before its member set is frozen. Once the
// plan is frozen or belongs to an old generation the member set is immutable.
func (m *PrivacyRetentionMigration) AddMember(planID, objectID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	plan, ok := m.plans[planID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
	}
	if err := m.guardWritablePlanLocked(plan); err != nil {
		return err
	}
	if _, ok := m.objects[objectID]; !ok {
		return fmt.Errorf("%w: %s", ErrObjectNotFound, objectID)
	}
	for _, member := range plan.Members {
		if member == objectID {
			return nil
		}
	}
	plan.Members = append(plan.Members, objectID)
	sort.Strings(plan.Members)
	return nil
}

// FreezePlan locks the member set of one draft plan. Freezing is allowed once.
func (m *PrivacyRetentionMigration) FreezePlan(planID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	plan, ok := m.plans[planID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
	}
	if m.isReadOnlyLocked(plan) {
		plan.State = PlanStateReadOnly
		return fmt.Errorf("%w: %s", ErrPlanReadOnly, planID)
	}
	if plan.State != PlanStateDraft {
		return fmt.Errorf("%w: plan %s is %s", ErrPlanNotDraft, planID, plan.State)
	}
	plan.State = PlanStateFrozen
	plan.FrozenAt = at
	return nil
}

// StartPlan moves one frozen plan into execution.
func (m *PrivacyRetentionMigration) StartPlan(planID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	plan, ok := m.plans[planID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
	}
	if m.isReadOnlyLocked(plan) {
		plan.State = PlanStateReadOnly
		return fmt.Errorf("%w: %s", ErrPlanReadOnly, planID)
	}
	if plan.State != PlanStateFrozen {
		return fmt.Errorf("%w: plan %s is %s", ErrPlanNotDraft, planID, plan.State)
	}
	plan.State = PlanStateExecuting
	return nil
}

// ExecutePlan migrates the frozen members of one executing plan one by one.
// Legal-hold objects are skipped and keep their policy version and expiry.
func (m *PrivacyRetentionMigration) ExecutePlan(planID string, at time.Time) (MigrationResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	plan, ok := m.plans[planID]
	if !ok {
		return MigrationResult{}, fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
	}
	if m.isReadOnlyLocked(plan) {
		plan.State = PlanStateReadOnly
		return MigrationResult{}, fmt.Errorf("%w: %s", ErrPlanReadOnly, planID)
	}
	if plan.State != PlanStateExecuting {
		return MigrationResult{}, fmt.Errorf("%w: plan %s is %s", ErrPlanNotExecuting, planID, plan.State)
	}
	targetPolicy, ok := m.policies[plan.ToVersion]
	if !ok {
		return MigrationResult{}, fmt.Errorf("%w: target version %d", ErrVersionNotFound, plan.ToVersion)
	}

	result := MigrationResult{PlanID: planID, State: PlanStateCompleted}
	for _, objectID := range plan.Members {
		obj, ok := m.objects[objectID]
		if !ok {
			m.appendRecordLocked(plan, objectID, 0, 0, RecordOutcomeSkippedHold, objExpiryOrZero(obj), time.Time{}, at, "object missing from registry")
			result.Skipped++
			plan.Skipped = appendUnique(plan.Skipped, objectID)
			continue
		}

		fromVersion := obj.PolicyVersion
		fromExpiry := obj.Expiry
		if obj.LegalHold {
			plan.Skipped = appendUnique(plan.Skipped, objectID)
			result.Skipped++
			m.appendRecordLocked(plan, objectID, fromVersion, plan.ToVersion, RecordOutcomeSkippedHold, fromExpiry, fromExpiry, at, "legal hold")
			continue
		}

		rule, covered := findRule(targetPolicy, obj.Class)
		if !covered {
			plan.Skipped = appendUnique(plan.Skipped, objectID)
			result.Skipped++
			m.appendRecordLocked(plan, objectID, fromVersion, plan.ToVersion, RecordOutcomeSkippedHold, fromExpiry, fromExpiry, at, "class not covered by target policy")
			continue
		}
		targetExpiry, err := retentionExpiry(rule, *obj)
		if err != nil {
			plan.Skipped = appendUnique(plan.Skipped, objectID)
			result.Skipped++
			m.appendRecordLocked(plan, objectID, fromVersion, plan.ToVersion, RecordOutcomeSkippedHold, fromExpiry, fromExpiry, at, err.Error())
			continue
		}

		obj.PolicyVersion = plan.ToVersion
		obj.Expiry = targetExpiry
		plan.Migrated = appendUnique(plan.Migrated, objectID)
		result.Migrated++
		m.appendRecordLocked(plan, objectID, fromVersion, plan.ToVersion, RecordOutcomeMigrated, fromExpiry, targetExpiry, at, "")
	}

	plan.State = PlanStateCompleted
	plan.CompletedAt = at
	result.Remaining = len(plan.Members) - result.Migrated - result.Skipped
	if result.Remaining < 0 {
		result.Remaining = 0
	}
	return result, nil
}

// VoidPlan voids one plan before it completes.
func (m *PrivacyRetentionMigration) VoidPlan(planID, reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	plan, ok := m.plans[planID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrPlanNotFound, planID)
	}
	switch plan.State {
	case PlanStateCompleted:
		return fmt.Errorf("%w: %s", ErrPlanCompleted, planID)
	case PlanStateVoided:
		return fmt.Errorf("%w: plan %s is already voided", ErrPlanNotDraft, planID)
	}
	plan.State = PlanStateVoided
	m.voidReasons[planID] = reason
	return nil
}

// PlanInfo returns one migration plan with defensive copies of its member lists.
func (m *PrivacyRetentionMigration) PlanInfo(planID string) (MigrationPlan, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	plan, ok := m.plans[planID]
	if !ok {
		return MigrationPlan{}, false
	}
	return clonePlan(plan), true
}

// ListPlans returns all plans ordered by identifier for audit reconciliation.
func (m *PrivacyRetentionMigration) ListPlans() []MigrationPlan {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.plans))
	for id := range m.plans {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	plans := make([]MigrationPlan, 0, len(ids))
	for _, id := range ids {
		plans = append(plans, clonePlan(m.plans[id]))
	}
	return plans
}

// PublishBatches returns the independent publication batches in generation order.
func (m *PrivacyRetentionMigration) PublishBatches() []PublishBatch {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]PublishBatch(nil), m.batches...)
}

// MigrationRecords returns the per-object migration/skip ledger in order.
func (m *PrivacyRetentionMigration) MigrationRecords() []MigrationRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]MigrationRecord(nil), m.records...)
}

// Snapshot serialises policies, objects, plans, the generation counter and the
// audit ledgers into a versioned JSON payload.
func (m *PrivacyRetentionMigration) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	envelope := snapshotEnvelope{
		Kind:        snapshotKind,
		Format:      snapshotFormat,
		Generation:  m.generation,
		Latest:      m.latest,
		Seq:         m.seq,
		BatchSeq:    m.batchSeq,
		RecordSeq:   m.recordSeq,
		VoidReasons: m.voidReasons,
	}

	policyVersions := make([]int, 0, len(m.policies))
	for version := range m.policies {
		policyVersions = append(policyVersions, version)
	}
	sort.Ints(policyVersions)
	envelope.Policies = make([]RetentionPolicy, 0, len(policyVersions))
	for _, version := range policyVersions {
		envelope.Policies = append(envelope.Policies, clonePolicy(m.policies[version]))
	}

	objectIDs := make([]string, 0, len(m.objects))
	for id := range m.objects {
		objectIDs = append(objectIDs, id)
	}
	sort.Strings(objectIDs)
	envelope.Objects = make([]DataObject, 0, len(objectIDs))
	for _, id := range objectIDs {
		envelope.Objects = append(envelope.Objects, *m.objects[id])
	}

	planIDs := make([]string, 0, len(m.plans))
	for id := range m.plans {
		planIDs = append(planIDs, id)
	}
	sort.Strings(planIDs)
	envelope.Plans = make([]MigrationPlan, 0, len(planIDs))
	for _, id := range planIDs {
		envelope.Plans = append(envelope.Plans, clonePlan(m.plans[id]))
	}

	envelope.Batches = append([]PublishBatch(nil), m.batches...)
	envelope.Records = append([]MigrationRecord(nil), m.records...)

	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the module content with a snapshot payload.
func (m *PrivacyRetentionMigration) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if envelope.Kind != snapshotKind || envelope.Format != snapshotFormat {
		return fmt.Errorf("%w: unsupported snapshot payload", ErrBadSnapshot)
	}
	if envelope.Generation < 0 || envelope.Latest < 0 || envelope.Seq < 0 {
		return fmt.Errorf("%w: invalid snapshot counters", ErrBadSnapshot)
	}

	policies := make(map[int]*RetentionPolicy, len(envelope.Policies))
	for i := range envelope.Policies {
		policy := envelope.Policies[i]
		policy.Rules = append([]RetentionRule(nil), policy.Rules...)
		policies[policy.Version] = &policy
	}
	objects := make(map[string]*DataObject, len(envelope.Objects))
	for i := range envelope.Objects {
		object := envelope.Objects[i]
		objects[object.ID] = &object
	}
	plans := make(map[string]*MigrationPlan, len(envelope.Plans))
	for i := range envelope.Plans {
		plan := envelope.Plans[i]
		plan.Members = append([]string(nil), plan.Members...)
		plan.Skipped = append([]string(nil), plan.Skipped...)
		plan.Migrated = append([]string(nil), plan.Migrated...)
		plans[plan.ID] = &plan
	}
	voidReasons := make(map[string]string, len(envelope.VoidReasons))
	for planID, reason := range envelope.VoidReasons {
		voidReasons[planID] = reason
	}

	m.policies = policies
	m.objects = objects
	m.plans = plans
	m.latest = envelope.Latest
	m.generation = envelope.Generation
	m.seq = envelope.Seq
	m.batchSeq = envelope.BatchSeq
	m.recordSeq = envelope.RecordSeq
	m.batches = append([]PublishBatch(nil), envelope.Batches...)
	m.records = append([]MigrationRecord(nil), envelope.Records...)
	m.voidReasons = voidReasons
	return nil
}

// validateRules checks every rule of a policy publication.
func validateRules(rules []RetentionRule) error {
	seenClasses := make(map[string]struct{}, len(rules))
	for _, rule := range rules {
		if rule.Class == "" {
			return fmt.Errorf("%w: rule class must not be empty", ErrInvalidRule)
		}
		if rule.RetentionMonths <= 0 {
			return fmt.Errorf("%w: class %q retention months must be positive", ErrInvalidRule, rule.Class)
		}
		if rule.Basis != BasisCreated && rule.Basis != BasisClosed {
			return fmt.Errorf("%w: class %q has unknown basis %q", ErrInvalidRule, rule.Class, rule.Basis)
		}
		if _, duplicate := seenClasses[rule.Class]; duplicate {
			return fmt.Errorf("%w: duplicate class %q", ErrInvalidRule, rule.Class)
		}
		seenClasses[rule.Class] = struct{}{}
	}
	return nil
}

// retentionExpiry computes the expiry instant of one object under one rule.
func retentionExpiry(rule RetentionRule, object DataObject) (time.Time, error) {
	if rule.RetentionMonths <= 0 || (rule.Basis != BasisCreated && rule.Basis != BasisClosed) {
		return time.Time{}, fmt.Errorf("%w: class %q", ErrInvalidRule, rule.Class)
	}
	basisDate := object.CreatedAt
	if rule.Basis == BasisClosed {
		basisDate = object.ClosedAt
	}
	if basisDate.IsZero() {
		return time.Time{}, fmt.Errorf("%w: class %q uses basis %q", ErrObjectMissingBasis, rule.Class, rule.Basis)
	}
	return basisDate.AddDate(0, rule.RetentionMonths, 0), nil
}

func findRule(policy *RetentionPolicy, class string) (RetentionRule, bool) {
	for _, rule := range policy.Rules {
		if rule.Class == class {
			return rule, true
		}
	}
	return RetentionRule{}, false
}

func ruleMap(policy *RetentionPolicy) map[string]RetentionRule {
	rules := make(map[string]RetentionRule, len(policy.Rules))
	for _, rule := range policy.Rules {
		rules[rule.Class] = rule
	}
	return rules
}

func clonePolicy(policy *RetentionPolicy) RetentionPolicy {
	cloned := *policy
	cloned.Rules = append([]RetentionRule(nil), policy.Rules...)
	return cloned
}

func clonePlan(plan *MigrationPlan) MigrationPlan {
	cloned := *plan
	cloned.Members = append([]string(nil), plan.Members...)
	cloned.Skipped = append([]string(nil), plan.Skipped...)
	cloned.Migrated = append([]string(nil), plan.Migrated...)
	return cloned
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

func objExpiryOrZero(obj *DataObject) time.Time {
	if obj == nil {
		return time.Time{}
	}
	return obj.Expiry
}

// selectMembersLocked returns the stable-sorted identifiers of objects whose
// actual expiry differs between the two plan versions. It applies each
// version's class rule to the object's own basis dates, so a same-month rule
// switch with a changed basis is judged by the per-object expiry rather than
// by comparing retention numbers or class-level flags.
func (m *PrivacyRetentionMigration) selectMembersLocked(from, to *RetentionPolicy) []string {
	ids := make([]string, 0, len(m.objects))
	for id := range m.objects {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	members := make([]string, 0)
	for _, id := range ids {
		object := m.objects[id]
		fromRule, fromCovered := findRule(from, object.Class)
		toRule, toCovered := findRule(to, object.Class)
		if !fromCovered || !toCovered {
			continue
		}
		fromExpiry, errFrom := retentionExpiry(fromRule, *object)
		toExpiry, errTo := retentionExpiry(toRule, *object)
		if errFrom != nil || errTo != nil {
			continue
		}
		if !fromExpiry.Equal(toExpiry) {
			members = append(members, id)
		}
	}
	return members
}

// isReadOnlyLocked reports whether a plan belongs to a superseded generation.
func (m *PrivacyRetentionMigration) isReadOnlyLocked(plan *MigrationPlan) bool {
	if plan.State == PlanStateReadOnly {
		return true
	}
	return plan.Generation > 0 && plan.Generation < m.generation
}

// guardWritablePlanLocked enforces the member-set mutation rules.
func (m *PrivacyRetentionMigration) guardWritablePlanLocked(plan *MigrationPlan) error {
	if m.isReadOnlyLocked(plan) {
		plan.State = PlanStateReadOnly
		return fmt.Errorf("%w: %s", ErrPlanReadOnly, plan.ID)
	}
	switch plan.State {
	case PlanStateDraft:
		return nil
	case PlanStateFrozen, PlanStateExecuting:
		return fmt.Errorf("%w: %s", ErrPlanFrozen, plan.ID)
	case PlanStateCompleted:
		return fmt.Errorf("%w: %s", ErrPlanCompleted, plan.ID)
	case PlanStateVoided:
		return fmt.Errorf("%w: plan %s is %s", ErrPlanNotDraft, plan.ID, plan.State)
	default:
		return fmt.Errorf("%w: plan %s is %s", ErrPlanNotDraft, plan.ID, plan.State)
	}
}

// supersedeOlderPlansLocked moves every non-terminal plan stamped before the
// current generation into the read-only old-generation ledger.
func (m *PrivacyRetentionMigration) supersedeOlderPlansLocked(currentGeneration int) {
	for _, plan := range m.plans {
		if plan.Generation >= currentGeneration {
			continue
		}
		switch plan.State {
		case PlanStateDraft, PlanStateFrozen, PlanStateExecuting:
			plan.State = PlanStateReadOnly
		}
	}
}

// appendRecordLocked appends one per-object audit record. Caller holds m.mu.
func (m *PrivacyRetentionMigration) appendRecordLocked(plan *MigrationPlan, objectID string, fromVersion, toVersion int, outcome string, fromExpiry, toExpiry time.Time, at time.Time, reason string) {
	m.recordSeq++
	m.records = append(m.records, MigrationRecord{
		RecordID:    fmt.Sprintf("record-%d", m.recordSeq),
		PlanID:      plan.ID,
		Generation:  plan.Generation,
		ObjectID:    objectID,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Outcome:     outcome,
		FromExpiry:  fromExpiry,
		ToExpiry:    toExpiry,
		At:          at,
		Reason:      reason,
	})
}
