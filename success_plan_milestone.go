package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidPlan          = errors.New("invalid success plan")
	ErrPlanExists           = errors.New("success plan already exists")
	ErrPlanNotFound         = errors.New("success plan not found")
	ErrInvalidMilestone     = errors.New("invalid milestone")
	ErrMilestoneExists      = errors.New("milestone already exists")
	ErrMilestoneNotFound    = errors.New("milestone not found")
	ErrMilestoneLimit       = errors.New("milestone limit reached")
	ErrPlanState            = errors.New("success plan state conflict")
	ErrDependencyPending    = errors.New("preceding milestone is not achieved")
	ErrEvidenceInsufficient = errors.New("evidence does not satisfy the milestone")
	ErrAlreadyAchieved      = errors.New("milestone already achieved")
	ErrStateConflict        = errors.New("milestone state conflict")
	ErrBadSnapshot          = errors.New("malformed success plan snapshot")
)

// Success plan lifecycle states.
const (
	PlanDraft        = "draft"
	PlanActive       = "active"
	PlanRebaselining = "rebaselining"
	PlanEnded        = "ended"
)

// Milestone lifecycle states.
const (
	MilestoneNotStarted           = "not_started"
	MilestoneInProgress           = "in_progress"
	MilestoneAwaitingConfirmation = "awaiting_confirmation"
	MilestoneAchieved             = "achieved"
	MilestoneSlipped              = "slipped"
)

const (
	defaultMaxMilestones = 12
	snapshotFormat       = 1
)

// PlanConfig carries the hard limits of the module.
type PlanConfig struct {
	MaxMilestones int
}

// MilestoneSpec is the creation payload of one milestone.
type MilestoneSpec struct {
	MilestoneID   string
	DependsOn     []string
	TargetValue   int64
	EvidenceStart time.Time
	EvidenceEnd   time.Time
	PlannedAt     time.Time
}

// Milestone is one ordered success criterion of a plan.
type Milestone struct {
	MilestoneID      string
	PlanID           string
	DependsOn        []string
	TargetValue      int64
	EvidenceStart    time.Time
	EvidenceEnd      time.Time
	PlannedAt        time.Time
	Status           string
	EvidenceValue    int64
	EvidenceAt       time.Time
	EvidenceValid    bool
	Confirmed        bool
	ConfirmationNote string
	SlipDays         int
}

// Evidence is one customer outcome submitted for a milestone.
type Evidence struct {
	Value int64
	At    time.Time
}

// Plan is one customer success plan and its current baseline pointer.
type Plan struct {
	PlanID          string
	AccountID       string
	State           string
	BaselineID      string
	BaselineVersion int
}

// Baseline is one immutable milestone baseline of a plan.
type Baseline struct {
	BaselineID   string
	PlanID       string
	Version      int
	CreatedAt    time.Time
	Reason       string
	ReadOnly     bool
	MilestoneIDs []string
}

// PlanSnapshot is the full milestone view of one plan.
type PlanSnapshot struct {
	Plan       Plan
	Baseline   Baseline
	Milestones []Milestone
	Baselines  []Baseline
}

type planRecord struct {
	plan       Plan
	milestones []Milestone
	baselines  []Baseline
}

// SuccessPlanMilestone advances milestone-based customer success plans.
type SuccessPlanMilestone struct {
	mu    sync.RWMutex
	cfg   PlanConfig
	now   time.Time
	plans map[string]*planRecord
}

type snapshotPayload struct {
	Version    int         `json:"version"`
	Plans      []Plan      `json:"plans"`
	Milestones []Milestone `json:"milestones"`
	Baselines  []Baseline  `json:"baselines"`
}

// NewSuccessPlanMilestone builds an empty module with the given limits.
func NewSuccessPlanMilestone(cfg PlanConfig) *SuccessPlanMilestone {
	return &SuccessPlanMilestone{
		cfg:   cfg,
		plans: make(map[string]*planRecord),
	}
}

// Config returns the limits of the module.
func (m *SuccessPlanMilestone) Config() PlanConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// SetNow moves the module clock used for confirmations and snapshots.
func (m *SuccessPlanMilestone) SetNow(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

// CreatePlan registers one draft success plan.
func (m *SuccessPlanMilestone) CreatePlan(planID, accountID string) (Plan, error) {
	if isBlank(planID) || isBlank(accountID) {
		return Plan{}, ErrInvalidPlan
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	m.ensurePlans()
	if _, ok := m.plans[planID]; ok {
		return Plan{}, ErrPlanExists
	}

	plan := Plan{
		PlanID:    planID,
		AccountID: accountID,
		State:     PlanDraft,
	}
	m.plans[planID] = &planRecord{plan: plan}
	return plan, nil
}

// AddMilestone appends one milestone to a draft plan.
func (m *SuccessPlanMilestone) AddMilestone(planID string, spec MilestoneSpec) (Milestone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Milestone{}, ErrPlanNotFound
	}
	if record.plan.State != PlanDraft {
		return Milestone{}, ErrPlanState
	}

	milestoneID := strings.TrimSpace(spec.MilestoneID)
	if isBlank(spec.MilestoneID) || milestoneID != spec.MilestoneID {
		return Milestone{}, ErrInvalidMilestone
	}
	if record.hasMilestone(milestoneID) {
		return Milestone{}, ErrMilestoneExists
	}
	if len(record.milestones) >= m.maxMilestones() {
		return Milestone{}, ErrMilestoneLimit
	}
	if err := validateMilestoneSpec(record, spec); err != nil {
		return Milestone{}, err
	}

	milestone := Milestone{
		MilestoneID:   milestoneID,
		PlanID:        planID,
		DependsOn:     append([]string(nil), spec.DependsOn...),
		TargetValue:   spec.TargetValue,
		EvidenceStart: spec.EvidenceStart,
		EvidenceEnd:   spec.EvidenceEnd,
		PlannedAt:     spec.PlannedAt,
		Status:        MilestoneNotStarted,
	}
	record.milestones = append(record.milestones, milestone)
	return cloneMilestone(milestone), nil
}

// ActivatePlan freezes the first baseline and starts the milestones.
func (m *SuccessPlanMilestone) ActivatePlan(planID string) (Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Plan{}, ErrPlanNotFound
	}
	if record.plan.State != PlanDraft || len(record.milestones) == 0 {
		return Plan{}, ErrPlanState
	}

	baseline := m.newBaseline(record, 1, "plan activated")
	record.baselines = append(record.baselines, baseline)
	record.plan.State = PlanActive
	record.plan.BaselineID = baseline.BaselineID
	record.plan.BaselineVersion = baseline.Version
	for i := range record.milestones {
		record.milestones[i].Status = MilestoneInProgress
	}

	return record.plan, nil
}

// SubmitEvidence records one evidence value for a milestone.
func (m *SuccessPlanMilestone) SubmitEvidence(planID, milestoneID string, ev Evidence) (Milestone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Milestone{}, ErrPlanNotFound
	}
	milestone, ok := record.milestone(milestoneID)
	if !ok {
		return Milestone{}, ErrMilestoneNotFound
	}
	if record.plan.State != PlanActive {
		return Milestone{}, ErrPlanState
	}
	switch milestone.Status {
	case MilestoneAchieved:
		return Milestone{}, ErrAlreadyAchieved
	case MilestoneInProgress, MilestoneSlipped:
		// Evidence may be replaced while the milestone is still in progress.
	default:
		return Milestone{}, ErrStateConflict
	}

	milestone.EvidenceValue = ev.Value
	milestone.EvidenceAt = ev.At
	milestone.EvidenceValid = evidenceInWindow(milestone, ev.At)
	return cloneMilestone(*milestone), nil
}

// AdvanceMilestone checks dependencies and evidence and moves to confirmation.
func (m *SuccessPlanMilestone) AdvanceMilestone(planID, milestoneID string) (Milestone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Milestone{}, ErrPlanNotFound
	}
	milestone, ok := record.milestone(milestoneID)
	if !ok {
		return Milestone{}, ErrMilestoneNotFound
	}
	if milestone.Status == MilestoneAchieved {
		return Milestone{}, ErrAlreadyAchieved
	}
	if record.plan.State != PlanActive {
		return Milestone{}, ErrPlanState
	}
	if milestone.Status != MilestoneInProgress {
		return Milestone{}, ErrStateConflict
	}

	for _, dependencyID := range milestone.DependsOn {
		dependency, exists := record.milestone(dependencyID)
		if !exists || dependency.Status != MilestoneAchieved {
			return Milestone{}, ErrDependencyPending
		}
	}
	if !milestone.EvidenceValid || milestone.EvidenceValue < milestone.TargetValue {
		return Milestone{}, ErrEvidenceInsufficient
	}

	milestone.Status = MilestoneAwaitingConfirmation
	milestone.Confirmed = false
	return cloneMilestone(*milestone), nil
}

// ConfirmMilestone records the customer decision of one pending milestone.
func (m *SuccessPlanMilestone) ConfirmMilestone(planID, milestoneID string, confirmed bool, note string) (Milestone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Milestone{}, ErrPlanNotFound
	}
	milestone, ok := record.milestone(milestoneID)
	if !ok {
		return Milestone{}, ErrMilestoneNotFound
	}
	if milestone.Status == MilestoneAchieved {
		return Milestone{}, ErrAlreadyAchieved
	}
	if record.plan.State != PlanActive {
		return Milestone{}, ErrPlanState
	}
	if milestone.Status != MilestoneAwaitingConfirmation {
		return Milestone{}, ErrStateConflict
	}

	milestone.ConfirmationNote = note
	if confirmed {
		milestone.Status = MilestoneAchieved
		milestone.Confirmed = true
	} else {
		// A rejected confirmation returns the milestone to execution so that
		// fresh evidence can be submitted and advanced again.
		milestone.Status = MilestoneInProgress
		milestone.Confirmed = false
	}
	return cloneMilestone(*milestone), nil
}

// SlipMilestone rebaselines the milestone and later unfinished milestones.
func (m *SuccessPlanMilestone) SlipMilestone(planID, milestoneID string, days int) (Milestone, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Milestone{}, ErrPlanNotFound
	}
	index, ok := record.milestoneIndex(milestoneID)
	if !ok {
		return Milestone{}, ErrMilestoneNotFound
	}
	if record.plan.State != PlanActive {
		return Milestone{}, ErrPlanState
	}
	if days <= 0 {
		return Milestone{}, ErrInvalidMilestone
	}
	milestone := &record.milestones[index]
	if milestone.Status == MilestoneAchieved {
		return Milestone{}, ErrAlreadyAchieved
	}
	if milestone.Status != MilestoneInProgress {
		return Milestone{}, ErrStateConflict
	}

	for i := index; i < len(record.milestones); i++ {
		current := &record.milestones[i]
		if current.Status == MilestoneAchieved || current.Status == MilestoneAwaitingConfirmation {
			continue
		}
		current.PlannedAt = current.PlannedAt.AddDate(0, 0, days)
		current.SlipDays += days
		if current.Status == MilestoneNotStarted {
			current.Status = MilestoneInProgress
		}
	}

	return cloneMilestone(*milestone), nil
}

// RebaselinePlan creates a new baseline version and freezes the old one.
func (m *SuccessPlanMilestone) RebaselinePlan(planID, reason string) (Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Plan{}, ErrPlanNotFound
	}
	if record.plan.State != PlanActive || record.plan.BaselineVersion < 1 {
		return Plan{}, ErrPlanState
	}

	if current, ok := record.baseline(record.plan.BaselineID); ok {
		current.ReadOnly = true
	} else {
		return Plan{}, ErrPlanState
	}
	baseline := m.newBaseline(record, record.plan.BaselineVersion+1, reason)
	record.baselines = append(record.baselines, baseline)
	record.plan.BaselineID = baseline.BaselineID
	record.plan.BaselineVersion = baseline.Version

	return record.plan, nil
}

// PlanState returns one plan record.
func (m *SuccessPlanMilestone) PlanState(planID string) (Plan, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Plan{}, false
	}
	return record.plan, true
}

// Milestones returns the milestones of one plan in addition order.
func (m *SuccessPlanMilestone) Milestones(planID string) []Milestone {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return nil
	}
	if len(record.milestones) == 0 {
		return nil
	}
	return cloneMilestones(record.milestones)
}

// Baseline returns the current baseline of one plan.
func (m *SuccessPlanMilestone) Baseline(planID string) (Baseline, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Baseline{}, false
	}
	baseline, ok := record.baseline(record.plan.BaselineID)
	if !ok {
		return Baseline{}, false
	}
	return cloneBaseline(*baseline), true
}

// Baselines returns every baseline of one plan in version order.
func (m *SuccessPlanMilestone) Baselines(planID string) []Baseline {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return nil
	}
	if len(record.baselines) == 0 {
		return nil
	}
	return cloneBaselines(record.baselines)
}

// MilestoneState returns one milestone record.
func (m *SuccessPlanMilestone) MilestoneState(planID, milestoneID string) (Milestone, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return Milestone{}, false
	}
	milestone, ok := record.milestone(milestoneID)
	if !ok {
		return Milestone{}, false
	}
	return cloneMilestone(*milestone), true
}

// SnapshotPlan returns the plan, current baseline and milestone evidence state.
func (m *SuccessPlanMilestone) SnapshotPlan(planID string) (PlanSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	record, ok := m.planRecord(planID)
	if !ok {
		return PlanSnapshot{}, ErrPlanNotFound
	}

	result := PlanSnapshot{
		Plan:       record.plan,
		Milestones: cloneMilestones(record.milestones),
		Baselines:  cloneBaselines(record.baselines),
	}
	if record.plan.BaselineID != "" {
		baseline, ok := record.baseline(record.plan.BaselineID)
		if !ok {
			return PlanSnapshot{}, ErrBadSnapshot
		}
		result.Baseline = cloneBaseline(*baseline)
	}
	return result, nil
}

// Snapshot serialises every plan, baseline and milestone.
func (m *SuccessPlanMilestone) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	payload := snapshotPayload{Version: snapshotFormat}
	planIDs := make([]string, 0, len(m.plans))
	for planID := range m.plans {
		planIDs = append(planIDs, planID)
	}
	sort.Strings(planIDs)
	for _, planID := range planIDs {
		record := m.plans[planID]
		payload.Plans = append(payload.Plans, record.plan)
		payload.Milestones = append(payload.Milestones, cloneMilestones(record.milestones)...)
		payload.Baselines = append(payload.Baselines, cloneBaselines(record.baselines)...)
	}
	return json.Marshal(payload)
}

// Restore replaces the module content with a snapshot payload.
func (m *SuccessPlanMilestone) Restore(data []byte) error {
	restored, err := m.decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.plans = restored
	return nil
}

func (m *SuccessPlanMilestone) decodeSnapshot(data []byte) (map[string]*planRecord, error) {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	if payload.Version != snapshotFormat {
		return nil, ErrBadSnapshot
	}

	records := make(map[string]*planRecord, len(payload.Plans))
	for _, plan := range payload.Plans {
		if isBlank(plan.PlanID) || isBlank(plan.AccountID) {
			return nil, ErrBadSnapshot
		}
		if _, exists := records[plan.PlanID]; exists {
			return nil, ErrBadSnapshot
		}
		if !validPlanState(plan.State) || plan.BaselineVersion < 0 {
			return nil, ErrBadSnapshot
		}
		if plan.State == PlanDraft {
			if plan.BaselineID != "" || plan.BaselineVersion != 0 {
				return nil, ErrBadSnapshot
			}
		} else if plan.BaselineID == "" || plan.BaselineVersion < 1 {
			return nil, ErrBadSnapshot
		}
		records[plan.PlanID] = &planRecord{plan: plan}
	}

	for _, milestone := range payload.Milestones {
		record, exists := records[milestone.PlanID]
		if !exists || isBlank(milestone.MilestoneID) {
			return nil, ErrBadSnapshot
		}
		milestone = cloneMilestone(milestone)
		if !record.hasMilestone(milestone.MilestoneID) {
			if len(record.milestones) >= m.maxMilestones() {
				return nil, ErrBadSnapshot
			}
			if err := validateStoredMilestone(record, &milestone); err != nil {
				return nil, err
			}
			if record.plan.State == PlanDraft && milestone.Status != MilestoneNotStarted {
				return nil, ErrBadSnapshot
			}
			record.milestones = append(record.milestones, milestone)
			continue
		}
		return nil, ErrBadSnapshot
	}

	for _, baseline := range payload.Baselines {
		record, exists := records[baseline.PlanID]
		if !exists || isBlank(baseline.BaselineID) || baseline.Version < 1 || len(baseline.MilestoneIDs) == 0 {
			return nil, ErrBadSnapshot
		}
		for _, milestoneID := range baseline.MilestoneIDs {
			if _, exists := record.milestone(milestoneID); !exists {
				return nil, ErrBadSnapshot
			}
		}
		for _, existing := range record.baselines {
			if existing.BaselineID == baseline.BaselineID || existing.Version == baseline.Version {
				return nil, ErrBadSnapshot
			}
		}
		record.baselines = append(record.baselines, cloneBaseline(baseline))
	}

	for planID, record := range records {
		if err := validateBaselineSet(record); err != nil {
			return nil, err
		}
		sort.Slice(record.baselines, func(i, j int) bool {
			return record.baselines[i].Version < record.baselines[j].Version
		})
		if record.plan.State == PlanDraft && len(record.baselines) != 0 {
			return nil, fmt.Errorf("%w: draft plan %s has baselines", ErrBadSnapshot, planID)
		}
	}

	return records, nil
}

func validateBaselineSet(record *planRecord) error {
	if record.plan.State == PlanDraft {
		return nil
	}
	if record.plan.BaselineID == "" || record.plan.BaselineVersion < 1 || len(record.baselines) == 0 {
		return ErrBadSnapshot
	}

	currentIndex := -1
	nonReadOnly := 0
	for i, baseline := range record.baselines {
		if baseline.Version != i+1 {
			return ErrBadSnapshot
		}
		if baseline.PlanID != record.plan.PlanID {
			return ErrBadSnapshot
		}
		if !baseline.ReadOnly {
			nonReadOnly++
		}
		if baseline.BaselineID == record.plan.BaselineID {
			if baseline.Version != record.plan.BaselineVersion || baseline.ReadOnly {
				return ErrBadSnapshot
			}
			currentIndex = i
		}
	}
	if currentIndex < 0 || nonReadOnly != 1 {
		return ErrBadSnapshot
	}

	for i, baseline := range record.baselines {
		if i != currentIndex && !baseline.ReadOnly {
			return ErrBadSnapshot
		}
	}
	current := record.baselines[currentIndex]
	if len(current.MilestoneIDs) != len(record.milestones) {
		return ErrBadSnapshot
	}
	for i, milestone := range record.milestones {
		if current.MilestoneIDs[i] != milestone.MilestoneID {
			return ErrBadSnapshot
		}
	}
	return nil
}

func validateMilestoneSpec(record *planRecord, spec MilestoneSpec) error {
	if !isBlank(spec.MilestoneID) && strings.TrimSpace(spec.MilestoneID) != spec.MilestoneID {
		return ErrInvalidMilestone
	}
	if spec.TargetValue <= 0 {
		return ErrInvalidMilestone
	}
	if spec.EvidenceStart.IsZero() || spec.EvidenceEnd.IsZero() ||
		!spec.EvidenceStart.Before(spec.EvidenceEnd) {
		return ErrInvalidMilestone
	}
	if spec.PlannedAt.IsZero() || spec.PlannedAt.Before(spec.EvidenceStart) {
		return ErrInvalidMilestone
	}

	dependencies := make(map[string]struct{}, len(spec.DependsOn))
	for _, dependencyID := range spec.DependsOn {
		if isBlank(dependencyID) || strings.TrimSpace(dependencyID) != dependencyID {
			return ErrInvalidMilestone
		}
		if dependencyID == strings.TrimSpace(spec.MilestoneID) {
			return ErrInvalidMilestone
		}
		if _, exists := dependencies[dependencyID]; exists {
			return ErrInvalidMilestone
		}
		if _, exists := record.milestone(dependencyID); !exists {
			return ErrInvalidMilestone
		}
		dependencies[dependencyID] = struct{}{}
	}
	return nil
}

func validateStoredMilestone(record *planRecord, milestone *Milestone) error {
	if strings.TrimSpace(milestone.MilestoneID) != milestone.MilestoneID || milestone.PlanID != record.plan.PlanID {
		return ErrBadSnapshot
	}
	if milestone.TargetValue <= 0 || milestone.EvidenceStart.IsZero() || milestone.EvidenceEnd.IsZero() ||
		!milestone.EvidenceStart.Before(milestone.EvidenceEnd) {
		return ErrBadSnapshot
	}
	if milestone.PlannedAt.IsZero() || milestone.PlannedAt.Before(milestone.EvidenceStart) || milestone.SlipDays < 0 {
		return ErrBadSnapshot
	}
	if !validMilestoneStatus(milestone.Status) {
		return ErrBadSnapshot
	}

	dependencies := make(map[string]struct{}, len(milestone.DependsOn))
	for _, dependencyID := range milestone.DependsOn {
		if isBlank(dependencyID) || dependencyID == milestone.MilestoneID {
			return ErrBadSnapshot
		}
		if _, exists := dependencies[dependencyID]; exists {
			return ErrBadSnapshot
		}
		dependency, exists := record.milestone(dependencyID)
		if !exists {
			return ErrBadSnapshot
		}
		if (milestone.Status == MilestoneAwaitingConfirmation || milestone.Status == MilestoneAchieved) &&
			dependency.Status != MilestoneAchieved {
			return ErrBadSnapshot
		}
		dependencies[dependencyID] = struct{}{}
	}

	if milestone.EvidenceValid != evidenceInWindow(milestone, milestone.EvidenceAt) {
		return ErrBadSnapshot
	}
	if milestone.Status == MilestoneAchieved {
		if !milestone.Confirmed || !milestone.EvidenceValid || milestone.EvidenceValue < milestone.TargetValue {
			return ErrBadSnapshot
		}
	} else if milestone.Confirmed {
		return ErrBadSnapshot
	}
	if milestone.Status == MilestoneAwaitingConfirmation &&
		(!milestone.EvidenceValid || milestone.EvidenceValue < milestone.TargetValue) {
		return ErrBadSnapshot
	}
	return nil
}

func validPlanState(state string) bool {
	switch state {
	case PlanDraft, PlanActive, PlanRebaselining, PlanEnded:
		return true
	default:
		return false
	}
}

func validMilestoneStatus(status string) bool {
	switch status {
	case MilestoneNotStarted, MilestoneInProgress, MilestoneAwaitingConfirmation, MilestoneAchieved, MilestoneSlipped:
		return true
	default:
		return false
	}
}

func evidenceInWindow(milestone *Milestone, at time.Time) bool {
	return !at.Before(milestone.EvidenceStart) && !at.After(milestone.EvidenceEnd)
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func (m *SuccessPlanMilestone) maxMilestones() int {
	limit := m.cfg.MaxMilestones
	if limit <= 0 || limit > defaultMaxMilestones {
		return defaultMaxMilestones
	}
	return limit
}

func (m *SuccessPlanMilestone) ensurePlans() {
	if m.plans == nil {
		m.plans = make(map[string]*planRecord)
	}
}

func (m *SuccessPlanMilestone) planRecord(planID string) (*planRecord, bool) {
	if m.plans == nil {
		return nil, false
	}
	record, ok := m.plans[planID]
	return record, ok
}

func (m *SuccessPlanMilestone) newBaseline(record *planRecord, version int, reason string) Baseline {
	return Baseline{
		BaselineID:   fmt.Sprintf("%s/baseline/%d", record.plan.PlanID, version),
		PlanID:       record.plan.PlanID,
		Version:      version,
		CreatedAt:    m.now,
		Reason:       reason,
		ReadOnly:     false,
		MilestoneIDs: record.milestoneIDs(),
	}
}

func (r *planRecord) hasMilestone(milestoneID string) bool {
	_, ok := r.milestone(milestoneID)
	return ok
}

func (r *planRecord) milestone(milestoneID string) (*Milestone, bool) {
	index, ok := r.milestoneIndex(milestoneID)
	if !ok {
		return nil, false
	}
	return &r.milestones[index], true
}

func (r *planRecord) milestoneIndex(milestoneID string) (int, bool) {
	for i := range r.milestones {
		if r.milestones[i].MilestoneID == milestoneID {
			return i, true
		}
	}
	return 0, false
}

func (r *planRecord) milestoneIDs() []string {
	ids := make([]string, len(r.milestones))
	for i := range r.milestones {
		ids[i] = r.milestones[i].MilestoneID
	}
	return ids
}

func (r *planRecord) baseline(baselineID string) (*Baseline, bool) {
	for i := range r.baselines {
		if r.baselines[i].BaselineID == baselineID {
			return &r.baselines[i], true
		}
	}
	return nil, false
}

func cloneMilestone(milestone Milestone) Milestone {
	milestone.DependsOn = append([]string(nil), milestone.DependsOn...)
	return milestone
}

func cloneMilestones(milestones []Milestone) []Milestone {
	if milestones == nil {
		return nil
	}
	result := make([]Milestone, len(milestones))
	for i := range milestones {
		result[i] = cloneMilestone(milestones[i])
	}
	return result
}

func cloneBaseline(baseline Baseline) Baseline {
	baseline.MilestoneIDs = append([]string(nil), baseline.MilestoneIDs...)
	return baseline
}

func cloneBaselines(baselines []Baseline) []Baseline {
	if baselines == nil {
		return nil
	}
	result := make([]Baseline, len(baselines))
	for i := range baselines {
		result[i] = cloneBaseline(baselines[i])
	}
	return result
}
