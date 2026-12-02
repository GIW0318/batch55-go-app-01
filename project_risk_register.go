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

// Exported sentinel errors reported by ProjectRiskRegister.
var (
	ErrInvalidArgument         = errors.New("project risk register: invalid argument")
	ErrRiskNotFound            = errors.New("project risk register: risk not found")
	ErrInvalidGrade            = errors.New("project risk register: probability or impact out of range")
	ErrRiskState               = errors.New("project risk register: invalid risk state transition")
	ErrRiskFrozen              = errors.New("project risk register: risk grades are frozen")
	ErrAlreadyTriggered        = errors.New("project risk register: risk already triggered")
	ErrEventKeyConflict        = errors.New("project risk register: trigger event key already used")
	ErrResidualSignoffRequired = errors.New("project risk register: residual risk signoff required")
	ErrRiskClosed              = errors.New("project risk register: risk already closed")
	ErrTaskNotFound            = errors.New("project risk register: linked task not found")
)

// Risk states.
const (
	RiskStatusIdentified = "identified"
	RiskStatusAssessed   = "assessed"
	RiskStatusMonitoring = "monitoring"
	RiskStatusTriggered  = "triggered"
	RiskStatusClosed     = "closed"
	RiskStatusAccepted   = "accepted"
)

// Blocking case states.
const (
	CaseStatusOpen     = "open"
	CaseStatusResolved = "resolved"
)

// Exposure levels derived from the probability times impact score.
const (
	LevelLow      = "low"
	LevelMedium   = "medium"
	LevelHigh     = "high"
	LevelCritical = "critical"
)

// RiskRegistration is the request used to open a risk record.
type RiskRegistration struct {
	ID        string
	Title     string
	Owner     string
	ProjectID string
	CreatedAt time.Time
}

// RiskRecord is the current view of one registered risk.
type RiskRecord struct {
	ID          string
	Title       string
	Owner       string
	ProjectID   string
	Status      string
	Probability int
	Impact      int
	Exposure    int
	Level       string
	TriggeredAt time.Time
	ClosedAt    time.Time
	Tasks       []string
}

// ExposureSnapshot is one immutable grade version of a risk.
type ExposureSnapshot struct {
	RiskID      string
	Version     int
	Probability int
	Impact      int
	Exposure    int
	Level       string
	Reason      string
	At          time.Time
}

// BlockingCase is opened once when a risk is triggered.
type BlockingCase struct {
	ID         string
	RiskID     string
	EventKey   string
	Status     string
	Exposure   int
	OpenedAt   time.Time
	ResolvedAt time.Time
}

// RiskEvent records one state change in order.
type RiskEvent struct {
	Seq    int
	RiskID string
	Kind   string
	Detail string
	At     time.Time
}

// ProjectRiskRegister owns risk records, exposure snapshots and blocking cases.
type ProjectRiskRegister struct {
	mu        sync.Mutex
	risks     map[string]*RiskRecord
	snaps     map[string][]ExposureSnapshot
	cases     map[string]*BlockingCase
	caseByKey map[string]string
	events    []RiskEvent
	seq       int
	riskOrder []string
	caseOrder []string
}

// NewProjectRiskRegister builds an empty risk register.
func NewProjectRiskRegister() *ProjectRiskRegister {
	return &ProjectRiskRegister{
		risks:     make(map[string]*RiskRecord),
		snaps:     make(map[string][]ExposureSnapshot),
		cases:     make(map[string]*BlockingCase),
		caseByKey: make(map[string]string),
	}
}

// RegisterRisk opens a new risk in the identified state.
func (r *ProjectRiskRegister) RegisterRisk(reg RiskRegistration) (RiskRecord, error) {
	if strings.TrimSpace(reg.ID) == "" {
		return RiskRecord{}, ErrInvalidArgument
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initializeLocked()

	if _, exists := r.risks[reg.ID]; exists {
		return RiskRecord{}, ErrInvalidArgument
	}

	record := &RiskRecord{
		ID:        reg.ID,
		Title:     reg.Title,
		Owner:     reg.Owner,
		ProjectID: reg.ProjectID,
		Status:    RiskStatusIdentified,
	}
	r.risks[reg.ID] = record
	r.riskOrder = append(r.riskOrder, reg.ID)

	at := reg.CreatedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	r.appendEventLocked(reg.ID, "registered", reg.Title, at)
	return cloneRiskRecord(record), nil
}

// Risk returns the current record for a risk.
func (r *ProjectRiskRegister) Risk(riskID string) (RiskRecord, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return RiskRecord{}, ErrRiskNotFound
	}
	return cloneRiskRecord(record), nil
}

// Assess records probability and impact and appends an exposure snapshot.
func (r *ProjectRiskRegister) Assess(riskID string, probability, impact int) (ExposureSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return ExposureSnapshot{}, ErrRiskNotFound
	}

	switch record.Status {
	case RiskStatusClosed, RiskStatusAccepted:
		return ExposureSnapshot{}, ErrRiskClosed
	case RiskStatusTriggered:
		return ExposureSnapshot{}, ErrRiskFrozen
	case RiskStatusIdentified, RiskStatusAssessed, RiskStatusMonitoring:
	default:
		return ExposureSnapshot{}, ErrRiskState
	}

	if !validGrade(probability) || !validGrade(impact) {
		return ExposureSnapshot{}, ErrInvalidGrade
	}

	exposure := probability * impact
	now := time.Now().UTC()
	version := len(r.snaps[riskID]) + 1
	snapshot := ExposureSnapshot{
		RiskID:      riskID,
		Version:     version,
		Probability: probability,
		Impact:      impact,
		Exposure:    exposure,
		Level:       levelForExposure(exposure),
		Reason:      "assessment",
		At:          now,
	}

	r.snaps[riskID] = append(r.snaps[riskID], snapshot)
	record.Probability = probability
	record.Impact = impact
	record.Exposure = exposure
	record.Level = snapshot.Level
	if record.Status == RiskStatusIdentified {
		record.Status = RiskStatusAssessed
	}
	r.appendEventLocked(
		riskID,
		"assessed",
		fmt.Sprintf("probability=%d impact=%d exposure=%d level=%s", probability, impact, exposure, snapshot.Level),
		now,
	)
	return snapshot, nil
}

// LinkTask attaches a task to a risk.
func (r *ProjectRiskRegister) LinkTask(riskID, taskID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return ErrRiskNotFound
	}
	if record.Status == RiskStatusClosed || record.Status == RiskStatusAccepted {
		return ErrRiskClosed
	}
	if strings.TrimSpace(taskID) == "" {
		return ErrInvalidArgument
	}

	for _, linked := range record.Tasks {
		if linked == taskID {
			return nil
		}
	}
	record.Tasks = append(record.Tasks, taskID)
	return nil
}

// AdvanceToMonitoring moves an assessed risk into monitoring.
func (r *ProjectRiskRegister) AdvanceToMonitoring(riskID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return ErrRiskNotFound
	}
	if record.Status == RiskStatusClosed || record.Status == RiskStatusAccepted {
		return ErrRiskClosed
	}
	if record.Status != RiskStatusAssessed {
		return ErrRiskState
	}

	record.Status = RiskStatusMonitoring
	r.appendEventLocked(riskID, "monitoring", "", time.Now().UTC())
	return nil
}

// Trigger opens a blocking case and freezes the current exposure.
func (r *ProjectRiskRegister) Trigger(riskID, eventKey string) (BlockingCase, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return BlockingCase{}, ErrRiskNotFound
	}
	if record.Status == RiskStatusClosed || record.Status == RiskStatusAccepted {
		return BlockingCase{}, ErrRiskClosed
	}
	if strings.TrimSpace(eventKey) == "" {
		return BlockingCase{}, ErrInvalidArgument
	}

	if record.Status == RiskStatusTriggered {
		blockingCase, exists := r.cases[riskID]
		if !exists {
			return BlockingCase{}, ErrRiskState
		}
		if blockingCase.EventKey == eventKey {
			return *blockingCase, nil
		}
		return BlockingCase{}, ErrAlreadyTriggered
	}
	if record.Status != RiskStatusMonitoring {
		return BlockingCase{}, ErrRiskState
	}
	if _, exists := r.caseByKey[eventKey]; exists {
		return BlockingCase{}, ErrEventKeyConflict
	}

	now := time.Now().UTC()
	blockingCase := &BlockingCase{
		ID:       "case-" + riskID,
		RiskID:   riskID,
		EventKey: eventKey,
		Status:   CaseStatusOpen,
		Exposure: record.Exposure,
		OpenedAt: now,
	}

	record.Status = RiskStatusTriggered
	record.TriggeredAt = now
	r.cases[riskID] = blockingCase
	r.caseOrder = append(r.caseOrder, riskID)
	r.caseByKey[eventKey] = riskID
	r.appendEventLocked(riskID, "triggered", eventKey, now)
	return *blockingCase, nil
}

// ResolveCase closes the blocking case while the risk stays triggered.
func (r *ProjectRiskRegister) ResolveCase(riskID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return ErrRiskNotFound
	}
	if record.Status == RiskStatusClosed || record.Status == RiskStatusAccepted {
		return ErrRiskClosed
	}
	if record.Status != RiskStatusTriggered {
		return ErrRiskState
	}

	blockingCase, exists := r.cases[riskID]
	if !exists {
		return ErrRiskState
	}
	if blockingCase.Status == CaseStatusResolved {
		return nil
	}

	now := time.Now().UTC()
	blockingCase.Status = CaseStatusResolved
	blockingCase.ResolvedAt = now
	return nil
}

// Close closes a triggered risk after residual risk signoff.
func (r *ProjectRiskRegister) Close(riskID, signer string) error {
	return r.finishRisk(riskID, signer, RiskStatusClosed, "closed")
}

// Accept accepts a triggered risk after residual risk signoff.
func (r *ProjectRiskRegister) Accept(riskID, signer string) error {
	return r.finishRisk(riskID, signer, RiskStatusAccepted, "accepted")
}

// Exposure returns the current exposure score.
func (r *ProjectRiskRegister) Exposure(riskID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return 0, ErrRiskNotFound
	}
	return record.Exposure, nil
}

// Level returns the current exposure level.
func (r *ProjectRiskRegister) Level(riskID string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return "", ErrRiskNotFound
	}
	return record.Level, nil
}

// Snapshots returns the exposure snapshot chain in version order.
func (r *ProjectRiskRegister) Snapshots(riskID string) ([]ExposureSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.risks[riskID]; !ok {
		return nil, ErrRiskNotFound
	}
	return cloneSnapshots(r.snaps[riskID]), nil
}

// BlockingCaseOf returns the blocking case opened for a risk.
func (r *ProjectRiskRegister) BlockingCaseOf(riskID string) (BlockingCase, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.risks[riskID]; !ok {
		return BlockingCase{}, false, ErrRiskNotFound
	}
	blockingCase, ok := r.cases[riskID]
	if !ok {
		return BlockingCase{}, false, nil
	}
	return *blockingCase, true, nil
}

// BlockingCases returns all blocking cases in creation order.
func (r *ProjectRiskRegister) BlockingCases() []BlockingCase {
	r.mu.Lock()
	defer r.mu.Unlock()

	cases := make([]BlockingCase, 0, len(r.caseOrder))
	for _, riskID := range r.caseOrder {
		if blockingCase, ok := r.cases[riskID]; ok {
			cases = append(cases, *blockingCase)
		}
	}
	return cases
}

// Events returns the state change log for a risk.
func (r *ProjectRiskRegister) Events(riskID string) ([]RiskEvent, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.risks[riskID]; !ok {
		return nil, ErrRiskNotFound
	}
	events := make([]RiskEvent, 0)
	for _, event := range r.events {
		if event.RiskID == riskID {
			events = append(events, event)
		}
	}
	return events, nil
}

// CancelTask removes a task link from every risk without changing risk state.
func (r *ProjectRiskRegister) CancelTask(taskID string) ([]string, error) {
	if strings.TrimSpace(taskID) == "" {
		return nil, ErrInvalidArgument
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	affected := make([]string, 0)
	for _, riskID := range r.riskOrder {
		record, ok := r.risks[riskID]
		if !ok {
			continue
		}
		tasks := record.Tasks
		kept := tasks[:0]
		removed := false
		for _, linked := range tasks {
			if linked == taskID {
				removed = true
				continue
			}
			kept = append(kept, linked)
		}
		if !removed {
			continue
		}
		record.Tasks = kept
		affected = append(affected, riskID)
	}
	if len(affected) == 0 {
		return nil, ErrTaskNotFound
	}
	return affected, nil
}

// Export serializes the register state.
func (r *ProjectRiskRegister) Export() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	state := registerState{
		Version:   1,
		Risks:     make(map[string]RiskRecord, len(r.risks)),
		Snapshots: make(map[string][]ExposureSnapshot, len(r.snaps)),
		Cases:     make(map[string]BlockingCase, len(r.cases)),
		CaseByKey: make(map[string]string, len(r.caseByKey)),
		Events:    append([]RiskEvent(nil), r.events...),
		Seq:       r.seq,
		RiskOrder: append([]string(nil), r.riskOrder...),
		CaseOrder: append([]string(nil), r.caseOrder...),
	}
	for riskID, record := range r.risks {
		state.Risks[riskID] = cloneRiskRecord(record)
	}
	for riskID, snapshots := range r.snaps {
		state.Snapshots[riskID] = cloneSnapshots(snapshots)
	}
	for riskID, blockingCase := range r.cases {
		state.Cases[riskID] = *blockingCase
	}
	for eventKey, riskID := range r.caseByKey {
		state.CaseByKey[eventKey] = riskID
	}
	return json.Marshal(state)
}

// Restore replaces the register state from an exported snapshot.
func (r *ProjectRiskRegister) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrInvalidArgument
	}
	var state *registerState
	if err := json.Unmarshal(data, &state); err != nil || state == nil {
		return ErrInvalidArgument
	}

	restored, err := buildState(*state)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.risks = restored.risks
	r.snaps = restored.snaps
	r.cases = restored.cases
	r.caseByKey = restored.caseByKey
	r.events = restored.events
	r.seq = restored.seq
	r.riskOrder = restored.riskOrder
	r.caseOrder = restored.caseOrder
	return nil
}

type registerState struct {
	Version   int                           `json:"version"`
	Risks     map[string]RiskRecord         `json:"risks"`
	Snapshots map[string][]ExposureSnapshot `json:"snapshots"`
	Cases     map[string]BlockingCase       `json:"blocking_cases"`
	CaseByKey map[string]string             `json:"case_by_key"`
	Events    []RiskEvent                   `json:"events"`
	Seq       int                           `json:"seq"`
	RiskOrder []string                      `json:"risk_order"`
	CaseOrder []string                      `json:"case_order"`
}

func (r *ProjectRiskRegister) finishRisk(riskID, signer, status, eventKind string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, ok := r.risks[riskID]
	if !ok {
		return ErrRiskNotFound
	}
	if record.Status == RiskStatusClosed || record.Status == RiskStatusAccepted {
		return ErrRiskClosed
	}
	if record.Status != RiskStatusTriggered {
		return ErrRiskState
	}
	signer = strings.TrimSpace(signer)
	if signer == "" {
		return ErrResidualSignoffRequired
	}

	now := time.Now().UTC()
	record.Status = status
	record.ClosedAt = now
	r.appendEventLocked(riskID, eventKind, signer, now)
	return nil
}

func (r *ProjectRiskRegister) appendEventLocked(riskID, kind, detail string, at time.Time) {
	r.seq++
	r.events = append(r.events, RiskEvent{
		Seq:    r.seq,
		RiskID: riskID,
		Kind:   kind,
		Detail: detail,
		At:     at,
	})
}

func (r *ProjectRiskRegister) initializeLocked() {
	if r.risks == nil {
		r.risks = make(map[string]*RiskRecord)
	}
	if r.snaps == nil {
		r.snaps = make(map[string][]ExposureSnapshot)
	}
	if r.cases == nil {
		r.cases = make(map[string]*BlockingCase)
	}
	if r.caseByKey == nil {
		r.caseByKey = make(map[string]string)
	}
}

func validGrade(grade int) bool {
	return grade >= 1 && grade <= 5
}

func levelForExposure(exposure int) string {
	switch {
	case exposure <= 4:
		return LevelLow
	case exposure <= 9:
		return LevelMedium
	case exposure <= 15:
		return LevelHigh
	default:
		return LevelCritical
	}
}

func cloneRiskRecord(record *RiskRecord) RiskRecord {
	if record == nil {
		return RiskRecord{}
	}
	cloned := *record
	cloned.Tasks = append([]string(nil), record.Tasks...)
	return cloned
}

func cloneSnapshots(snapshots []ExposureSnapshot) []ExposureSnapshot {
	return append([]ExposureSnapshot(nil), snapshots...)
}

func buildState(state registerState) (*ProjectRiskRegister, error) {
	if state.Version != 0 && state.Version != 1 {
		return nil, ErrInvalidArgument
	}

	restored := NewProjectRiskRegister()
	for riskID, record := range state.Risks {
		if riskID == "" || record.ID != riskID {
			return nil, ErrInvalidArgument
		}
		cloned := cloneRiskRecord(&record)
		restored.risks[riskID] = &cloned
	}

	for riskID, snapshots := range state.Snapshots {
		if _, ok := restored.risks[riskID]; !ok {
			return nil, ErrInvalidArgument
		}
		if err := validateSnapshots(riskID, snapshots); err != nil {
			return nil, err
		}
		restored.snaps[riskID] = cloneSnapshots(snapshots)
	}

	for riskID, blockingCase := range state.Cases {
		record, ok := restored.risks[riskID]
		if !ok || blockingCase.RiskID != riskID {
			return nil, ErrInvalidArgument
		}
		if blockingCase.ID == "" || strings.TrimSpace(blockingCase.EventKey) == "" {
			return nil, ErrInvalidArgument
		}
		switch blockingCase.Status {
		case CaseStatusOpen:
			if !blockingCase.ResolvedAt.IsZero() {
				return nil, ErrInvalidArgument
			}
		case CaseStatusResolved:
			if blockingCase.ResolvedAt.IsZero() {
				return nil, ErrInvalidArgument
			}
		default:
			return nil, ErrInvalidArgument
		}
		if blockingCase.OpenedAt.IsZero() || blockingCase.Exposure != record.Exposure {
			return nil, ErrInvalidArgument
		}
		if record.Status != RiskStatusTriggered &&
			record.Status != RiskStatusClosed &&
			record.Status != RiskStatusAccepted {
			return nil, ErrInvalidArgument
		}
		if _, exists := restored.caseByKey[blockingCase.EventKey]; exists {
			return nil, ErrInvalidArgument
		}
		cloned := blockingCase
		restored.cases[riskID] = &cloned
		restored.caseByKey[blockingCase.EventKey] = riskID
	}

	for index, event := range state.Events {
		if event.Seq != index+1 || event.RiskID == "" {
			return nil, ErrInvalidArgument
		}
		if _, ok := restored.risks[event.RiskID]; !ok {
			return nil, ErrInvalidArgument
		}
		restored.events = append(restored.events, event)
	}
	if state.Seq != len(state.Events) {
		return nil, ErrInvalidArgument
	}
	restored.seq = len(state.Events)

	if err := restoreRiskOrder(state.RiskOrder, restored.risks, &restored.riskOrder); err != nil {
		return nil, err
	}
	if err := restoreCaseOrder(state.CaseOrder, restored.cases, state.Events, &restored.caseOrder); err != nil {
		return nil, err
	}

	for riskID, record := range restored.risks {
		if err := validateRiskRecord(riskID, record, restored.snaps[riskID], restored.cases[riskID]); err != nil {
			return nil, err
		}
	}

	return restored, nil
}

func validateSnapshots(riskID string, snapshots []ExposureSnapshot) error {
	for index, snapshot := range snapshots {
		if snapshot.RiskID != riskID || snapshot.Version != index+1 {
			return ErrInvalidArgument
		}
		if !validGrade(snapshot.Probability) || !validGrade(snapshot.Impact) {
			return ErrInvalidArgument
		}
		if snapshot.Exposure != snapshot.Probability*snapshot.Impact {
			return ErrInvalidArgument
		}
		if snapshot.Level != levelForExposure(snapshot.Exposure) || snapshot.At.IsZero() {
			return ErrInvalidArgument
		}
	}
	return nil
}

func validateRiskRecord(riskID string, record *RiskRecord, snapshots []ExposureSnapshot, blockingCase *BlockingCase) error {
	switch record.Status {
	case RiskStatusIdentified:
		if len(snapshots) != 0 || record.Probability != 0 || record.Impact != 0 ||
			record.Exposure != 0 || record.Level != "" ||
			!record.TriggeredAt.IsZero() || !record.ClosedAt.IsZero() || blockingCase != nil {
			return ErrInvalidArgument
		}
	case RiskStatusAssessed, RiskStatusMonitoring:
		if err := validateCurrentExposure(record, snapshots); err != nil {
			return err
		}
		if !record.TriggeredAt.IsZero() || !record.ClosedAt.IsZero() || blockingCase != nil {
			return ErrInvalidArgument
		}
	case RiskStatusTriggered:
		if err := validateCurrentExposure(record, snapshots); err != nil {
			return err
		}
		if record.TriggeredAt.IsZero() || !record.ClosedAt.IsZero() || blockingCase == nil {
			return ErrInvalidArgument
		}
	case RiskStatusClosed, RiskStatusAccepted:
		if err := validateCurrentExposure(record, snapshots); err != nil {
			return err
		}
		if record.TriggeredAt.IsZero() || record.ClosedAt.IsZero() || blockingCase == nil {
			return ErrInvalidArgument
		}
	default:
		return ErrInvalidArgument
	}
	if strings.TrimSpace(riskID) == "" {
		return ErrInvalidArgument
	}
	return nil
}

func validateCurrentExposure(record *RiskRecord, snapshots []ExposureSnapshot) error {
	if len(snapshots) == 0 {
		return ErrInvalidArgument
	}
	last := snapshots[len(snapshots)-1]
	if record.Probability != last.Probability ||
		record.Impact != last.Impact ||
		record.Exposure != last.Exposure ||
		record.Level != last.Level {
		return ErrInvalidArgument
	}
	return nil
}

func restoreRiskOrder(stored []string, risks map[string]*RiskRecord, order *[]string) error {
	if len(stored) == 0 {
		ids := make([]string, 0, len(risks))
		for riskID := range risks {
			ids = append(ids, riskID)
		}
		sort.Strings(ids)
		*order = ids
		return nil
	}
	return validateOrder("risk", stored, len(risks), risks, nil, order)
}

func restoreCaseOrder(stored []string, cases map[string]*BlockingCase, events []RiskEvent, order *[]string) error {
	if len(stored) == 0 {
		derived := make([]string, 0, len(cases))
		seen := make(map[string]bool, len(cases))
		for _, event := range events {
			if event.Kind != "triggered" {
				continue
			}
			if _, ok := cases[event.RiskID]; ok && !seen[event.RiskID] {
				derived = append(derived, event.RiskID)
				seen[event.RiskID] = true
			}
		}
		if len(derived) != len(cases) {
			return ErrInvalidArgument
		}
		*order = derived
		return nil
	}
	return validateOrder("case", stored, len(cases), nil, cases, order)
}

func validateOrder(
	kind string,
	stored []string,
	want int,
	risks map[string]*RiskRecord,
	cases map[string]*BlockingCase,
	order *[]string,
) error {
	if len(stored) != want {
		return ErrInvalidArgument
	}
	seen := make(map[string]bool, len(stored))
	for _, id := range stored {
		if seen[id] {
			return ErrInvalidArgument
		}
		seen[id] = true
		if kind == "risk" {
			if _, ok := risks[id]; !ok {
				return ErrInvalidArgument
			}
		} else if _, ok := cases[id]; !ok {
			return ErrInvalidArgument
		}
	}
	*order = append([]string(nil), stored...)
	return nil
}
