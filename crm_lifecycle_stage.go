package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCustomer         = errors.New("invalid customer")
	ErrCaseNotFound            = errors.New("lifecycle case not found")
	ErrCaseExists              = errors.New("lifecycle case already exists")
	ErrCaseClosed              = errors.New("lifecycle case is closed")
	ErrInvalidEvidence         = errors.New("invalid stage evidence")
	ErrEvidenceExpired         = errors.New("stage evidence already expired")
	ErrEvidenceLimit           = errors.New("open evidence limit reached")
	ErrInvalidStage            = errors.New("invalid lifecycle stage")
	ErrStageNotNext            = errors.New("stage is not the next lifecycle stage")
	ErrEvidenceInsufficient    = errors.New("stage evidence is insufficient")
	ErrEvidenceVersionMismatch = errors.New("evidence bundle version mismatch")
	ErrRollbackPending         = errors.New("rollback request already pending")
	ErrRollbackNotFound        = errors.New("rollback request not found")
	ErrInvalidRollback         = errors.New("invalid rollback request")
	ErrNoRollbackTarget        = errors.New("stage cannot roll back")
	ErrBadSnapshot             = errors.New("malformed lifecycle snapshot")
)

// Lifecycle stages in advancing order.
const (
	StagePotential = "potential"
	StageActive    = "active"
	StageMature    = "mature"
	StageAtRisk    = "at_risk"
	StageChurn     = "churn"
	StageRegained  = "regained"
)

// Case statuses.
const (
	CaseStatusActive = "active"
	CaseStatusClosed = "closed"
)

// Stage change kinds.
const (
	ChangeAdvance  = "advance"
	ChangeRollback = "rollback"
)

// Rollback request states.
const (
	RollbackPending = "pending"
	RollbackApplied = "applied"
	RollbackMerged  = "merged"
)

// StageConfig carries the hard limits and cooldown of the module.
type StageConfig struct {
	MaxOpenEvidence  int
	MaxHistory       int
	RequiredEvidence int
	RollbackCooldown time.Duration
}

// StageEvidence is one piece of evidence bound to a target stage and version.
type StageEvidence struct {
	EvidenceID  string
	CustomerID  string
	TargetStage string
	Version     int
	ValidFrom   time.Time
	ValidUntil  time.Time
	Note        string
}

// LifecycleStageCase is the per-customer stage record.
type LifecycleStageCase struct {
	CustomerID            string
	CurrentStage          string
	Status                string
	OpenedAt              time.Time
	LastChangedAt         time.Time
	ClosedReason          string
	RollbackCooldownUntil time.Time
	LastRollbackRequestID string
}

// Evaluation is the evidence snapshot used by one advance judgment.
type Evaluation struct {
	CustomerID      string
	CurrentStage    string
	TargetStage     string
	Ready           bool
	Required        int
	ValidEvidence   []string
	ExpiredEvidence []string
	BundleVersion   int
	Missing         int
}

// AdvanceResult reports one stage advance attempt.
type AdvanceResult struct {
	CustomerID    string
	FromStage     string
	ToStage       string
	BundleVersion int
	Applied       bool
	Same          bool
}

// RollbackRequest is a one-step rollback ticket.
type RollbackRequest struct {
	RequestID       string
	CustomerID      string
	FromStage       string
	ToStage         string
	Reason          string
	State           string
	Merged          bool
	EvidenceVersion int
	RequestedAt     time.Time
	AppliedAt       time.Time
}

// StageChange is one entry of the append-only stage history.
type StageChange struct {
	Seq           int
	CustomerID    string
	Kind          string
	FromStage     string
	ToStage       string
	BundleVersion int
	RequestID     string
	At            time.Time
}

// CrmLifecycleStage owns lifecycle cases, evidence and stage history.
type CrmLifecycleStage struct {
	mu sync.RWMutex

	cfg StageConfig
	now time.Time

	cases            map[string]LifecycleStageCase
	evidence         map[string][]StageEvidence
	history          map[string][]StageChange
	archived         map[string][]StageChange
	rollbackRequests map[string]RollbackRequest
	pendingRollbacks map[string]string
	idempotent       map[advanceIdempotencyKey]AdvanceResult

	nextSeq       int
	nextRequestID int
}

type advanceIdempotencyKey struct {
	CustomerID      string
	TargetStage     string
	EvidenceVersion int
}

var lifecycleStageOrder = []string{
	StagePotential,
	StageActive,
	StageMature,
	StageAtRisk,
	StageChurn,
	StageRegained,
}

// NewCrmLifecycleStage builds an empty module with the given limits.
func NewCrmLifecycleStage(cfg StageConfig) *CrmLifecycleStage {
	return &CrmLifecycleStage{
		cfg:              cfg,
		cases:            make(map[string]LifecycleStageCase),
		evidence:         make(map[string][]StageEvidence),
		history:          make(map[string][]StageChange),
		archived:         make(map[string][]StageChange),
		rollbackRequests: make(map[string]RollbackRequest),
		pendingRollbacks: make(map[string]string),
		idempotent:       make(map[advanceIdempotencyKey]AdvanceResult),
	}
}

// Config returns the limits the module was built with.
func (c *CrmLifecycleStage) Config() StageConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

// SetNow moves the module clock used by evidence and cooldown judgments.
func (c *CrmLifecycleStage) SetNow(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = now
}

// OpenCase registers a customer at the potential stage.
func (c *CrmLifecycleStage) OpenCase(customerID string) (LifecycleStageCase, error) {
	if strings.TrimSpace(customerID) == "" {
		return LifecycleStageCase{}, ErrInvalidCustomer
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.ensureMapsLocked()
	if _, ok := c.cases[customerID]; ok {
		return LifecycleStageCase{}, ErrCaseExists
	}

	opened := LifecycleStageCase{
		CustomerID:    customerID,
		CurrentStage:  StagePotential,
		Status:        CaseStatusActive,
		OpenedAt:      c.now,
		LastChangedAt: c.now,
	}
	c.cases[customerID] = opened
	return opened, nil
}

// CloseCase closes an active lifecycle case.
func (c *CrmLifecycleStage) CloseCase(customerID, reason string) (LifecycleStageCase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	current, ok := c.cases[customerID]
	if !ok {
		return LifecycleStageCase{}, ErrCaseNotFound
	}
	if current.Status == CaseStatusClosed {
		return LifecycleStageCase{}, ErrCaseClosed
	}

	current.Status = CaseStatusClosed
	current.ClosedReason = reason
	current.LastChangedAt = c.now
	c.cases[customerID] = current
	return current, nil
}

// ReactivateCase reopens a closed case and keeps its stage and cooldown.
func (c *CrmLifecycleStage) ReactivateCase(customerID string) (LifecycleStageCase, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	current, ok := c.cases[customerID]
	if !ok {
		return LifecycleStageCase{}, ErrCaseNotFound
	}
	if current.Status == CaseStatusActive {
		return current, nil
	}

	current.Status = CaseStatusActive
	current.ClosedReason = ""
	current.LastChangedAt = c.now
	c.cases[customerID] = current
	return current, nil
}

// QueryCase returns one lifecycle case.
func (c *CrmLifecycleStage) QueryCase(customerID string) (LifecycleStageCase, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	current, ok := c.cases[customerID]
	return current, ok
}

// AttachEvidence stores one evidence record with its own validity window.
func (c *CrmLifecycleStage) AttachEvidence(customerID string, ev StageEvidence) (StageEvidence, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	current, ok := c.cases[customerID]
	if !ok {
		return StageEvidence{}, ErrCaseNotFound
	}
	if current.Status == CaseStatusClosed {
		return StageEvidence{}, ErrCaseClosed
	}
	if strings.TrimSpace(ev.EvidenceID) == "" || ev.Version < 1 {
		return StageEvidence{}, ErrInvalidEvidence
	}

	currentIndex, currentOK := lifecycleStageIndex(current.CurrentStage)
	targetIndex, targetOK := lifecycleStageIndex(ev.TargetStage)
	if !currentOK || !targetOK || targetIndex <= currentIndex {
		return StageEvidence{}, ErrInvalidStage
	}
	if !c.now.Before(ev.ValidUntil) {
		return StageEvidence{}, ErrEvidenceExpired
	}

	ledger := c.evidence[customerID]
	for _, existing := range ledger {
		if existing.EvidenceID == ev.EvidenceID {
			return StageEvidence{}, ErrInvalidEvidence
		}
	}
	if len(ledger) >= c.cfg.MaxOpenEvidence {
		return StageEvidence{}, ErrEvidenceLimit
	}

	ev.CustomerID = customerID
	c.evidence[customerID] = append(ledger, ev)
	return ev, nil
}

// Evidence returns the evidence ledger of one customer by evidence identifier.
func (c *CrmLifecycleStage) Evidence(customerID string) ([]StageEvidence, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if _, ok := c.cases[customerID]; !ok {
		return nil, ErrCaseNotFound
	}
	return cloneEvidence(c.evidence[customerID]), nil
}

// Evaluate reads the evidence snapshot for one target stage.
func (c *CrmLifecycleStage) Evaluate(customerID, targetStage string) (Evaluation, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.evaluateLocked(customerID, targetStage)
}

// Advance moves the case exactly one stage when the evidence bundle holds.
func (c *CrmLifecycleStage) Advance(customerID, targetStage string, evidenceVersion int) (AdvanceResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	current, ok := c.cases[customerID]
	if !ok {
		return AdvanceResult{}, ErrCaseNotFound
	}

	key := advanceIdempotencyKey{
		CustomerID:      customerID,
		TargetStage:     targetStage,
		EvidenceVersion: evidenceVersion,
	}
	if previous, ok := c.idempotent[key]; ok {
		previous.Applied = false
		previous.Same = true
		return previous, nil
	}
	if current.Status == CaseStatusClosed {
		return AdvanceResult{}, ErrCaseClosed
	}

	if _, ok := lifecycleStageIndex(targetStage); !ok {
		return AdvanceResult{}, ErrInvalidStage
	}
	if nextStage(current.CurrentStage) != targetStage {
		return AdvanceResult{}, ErrStageNotNext
	}

	evaluation, err := c.evaluateLocked(customerID, targetStage)
	if err != nil {
		return AdvanceResult{}, err
	}
	if evidenceVersion != evaluation.BundleVersion {
		return AdvanceResult{}, ErrEvidenceVersionMismatch
	}
	if !evaluation.Ready {
		return AdvanceResult{}, ErrEvidenceInsufficient
	}

	fromStage := current.CurrentStage
	current.CurrentStage = targetStage
	current.LastChangedAt = c.now
	c.cases[customerID] = current

	c.appendChangeLocked(StageChange{
		CustomerID:    customerID,
		Kind:          ChangeAdvance,
		FromStage:     fromStage,
		ToStage:       targetStage,
		BundleVersion: evidenceVersion,
		At:            c.now,
	})

	result := AdvanceResult{
		CustomerID:    customerID,
		FromStage:     fromStage,
		ToStage:       targetStage,
		BundleVersion: evidenceVersion,
		Applied:       true,
	}
	c.idempotent[key] = result
	return result, nil
}

// RequestRollback opens a one-step rollback ticket.
func (c *CrmLifecycleStage) RequestRollback(customerID, reason string) (RollbackRequest, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	current, ok := c.cases[customerID]
	if !ok {
		return RollbackRequest{}, ErrCaseNotFound
	}
	if current.Status == CaseStatusClosed {
		return RollbackRequest{}, ErrCaseClosed
	}

	if pendingID, ok := c.pendingRollbacks[customerID]; ok {
		if _, exists := c.rollbackRequests[pendingID]; exists {
			return RollbackRequest{}, ErrRollbackPending
		}
		delete(c.pendingRollbacks, customerID)
	}

	if c.now.Before(current.RollbackCooldownUntil) && current.LastRollbackRequestID != "" {
		original, ok := c.rollbackRequests[current.LastRollbackRequestID]
		if ok {
			original.Merged = true
			c.rollbackRequests[original.RequestID] = original
			return original, nil
		}
	}

	previous, ok := previousStage(current.CurrentStage)
	if !ok {
		return RollbackRequest{}, ErrNoRollbackTarget
	}

	request := RollbackRequest{
		RequestID:       c.newRollbackRequestIDLocked(),
		CustomerID:      customerID,
		FromStage:       current.CurrentStage,
		ToStage:         previous,
		Reason:          reason,
		State:           RollbackPending,
		EvidenceVersion: bundleVersion(customerID, current.CurrentStage, c.evidence[customerID]),
		RequestedAt:     c.now,
	}
	c.rollbackRequests[request.RequestID] = request
	c.pendingRollbacks[customerID] = request.RequestID
	return request, nil
}

// ConfirmRollback applies a pending rollback ticket.
func (c *CrmLifecycleStage) ConfirmRollback(customerID, requestID string) (RollbackRequest, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	current, ok := c.cases[customerID]
	if !ok {
		return RollbackRequest{}, ErrCaseNotFound
	}
	if strings.TrimSpace(requestID) == "" {
		return RollbackRequest{}, ErrInvalidRollback
	}

	request, ok := c.rollbackRequests[requestID]
	if !ok || request.CustomerID != customerID {
		return RollbackRequest{}, ErrRollbackNotFound
	}
	if request.State == RollbackApplied {
		return request, nil
	}
	if current.Status == CaseStatusClosed {
		return RollbackRequest{}, ErrCaseClosed
	}
	if request.State != RollbackPending {
		return RollbackRequest{}, ErrInvalidRollback
	}
	previous, hasPrevious := previousStage(current.CurrentStage)
	if !hasPrevious || current.CurrentStage != request.FromStage || previous != request.ToStage {
		return RollbackRequest{}, ErrInvalidRollback
	}

	current.CurrentStage = request.ToStage
	current.LastChangedAt = c.now
	current.RollbackCooldownUntil = c.now.Add(c.cfg.RollbackCooldown)
	current.LastRollbackRequestID = request.RequestID
	c.cases[customerID] = current

	request.State = RollbackApplied
	request.AppliedAt = c.now
	c.rollbackRequests[requestID] = request
	if c.pendingRollbacks[customerID] == requestID {
		delete(c.pendingRollbacks, customerID)
	}

	c.appendChangeLocked(StageChange{
		CustomerID:    customerID,
		Kind:          ChangeRollback,
		FromStage:     request.FromStage,
		ToStage:       request.ToStage,
		BundleVersion: request.EvidenceVersion,
		RequestID:     request.RequestID,
		At:            c.now,
	})
	return request, nil
}

// History returns the retained stage history in sequence order.
func (c *CrmLifecycleStage) History(customerID string) ([]StageChange, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if _, ok := c.cases[customerID]; !ok {
		return nil, ErrCaseNotFound
	}
	return cloneChanges(c.history[customerID]), nil
}

// ArchivedChanges returns stage history moved out of the retention window.
func (c *CrmLifecycleStage) ArchivedChanges(customerID string) ([]StageChange, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if _, ok := c.cases[customerID]; !ok {
		return nil, ErrCaseNotFound
	}
	return cloneChanges(c.archived[customerID]), nil
}

// Snapshot serialises cases, evidence, history and cooldowns for recovery.
func (c *CrmLifecycleStage) Snapshot() ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	payload := lifecycleSnapshot{
		Format:           lifecycleSnapshotFormat,
		Config:           c.cfg,
		Now:              c.now,
		Cases:            make([]LifecycleStageCase, 0, len(c.cases)),
		Evidence:         make(map[string][]StageEvidence, len(c.evidence)),
		History:          make(map[string][]StageChange, len(c.history)),
		Archived:         make(map[string][]StageChange, len(c.archived)),
		RollbackRequests: make(map[string]RollbackRequest, len(c.rollbackRequests)),
		Idempotent:       make([]snapshotIdempotency, 0, len(c.idempotent)),
		NextSeq:          c.nextSeq,
		NextRequestID:    c.nextRequestID,
	}
	for _, current := range c.cases {
		payload.Cases = append(payload.Cases, current)
	}
	sort.Slice(payload.Cases, func(i, j int) bool {
		return payload.Cases[i].CustomerID < payload.Cases[j].CustomerID
	})
	for customerID, ledger := range c.evidence {
		payload.Evidence[customerID] = cloneEvidence(ledger)
	}
	for customerID, changes := range c.history {
		payload.History[customerID] = cloneChanges(changes)
	}
	for customerID, changes := range c.archived {
		payload.Archived[customerID] = cloneChanges(changes)
	}
	for requestID, request := range c.rollbackRequests {
		payload.RollbackRequests[requestID] = request
	}
	for key, result := range c.idempotent {
		payload.Idempotent = append(payload.Idempotent, snapshotIdempotency{Key: key, Result: result})
	}
	sort.Slice(payload.Idempotent, func(i, j int) bool {
		left, right := payload.Idempotent[i].Key, payload.Idempotent[j].Key
		if left.CustomerID != right.CustomerID {
			return left.CustomerID < right.CustomerID
		}
		if left.TargetStage != right.TargetStage {
			return left.TargetStage < right.TargetStage
		}
		return left.EvidenceVersion < right.EvidenceVersion
	})
	return json.Marshal(payload)
}

// Restore replaces the module content with a snapshot payload.
func (c *CrmLifecycleStage) Restore(data []byte) error {
	var payload lifecycleSnapshot
	if err := json.Unmarshal(data, &payload); err != nil || payload.Format != lifecycleSnapshotFormat {
		return ErrBadSnapshot
	}

	restored, err := c.buildRestoredState(payload)
	if err != nil {
		return ErrBadSnapshot
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = restored.cfg
	c.now = restored.now
	c.cases = restored.cases
	c.evidence = restored.evidence
	c.history = restored.history
	c.archived = restored.archived
	c.rollbackRequests = restored.rollbackRequests
	c.pendingRollbacks = restored.pendingRollbacks
	c.idempotent = restored.idempotent
	c.nextSeq = restored.nextSeq
	c.nextRequestID = restored.nextRequestID
	return nil
}

const lifecycleSnapshotFormat = 1

type lifecycleSnapshot struct {
	Format           int                        `json:"format"`
	Config           StageConfig                `json:"config"`
	Now              time.Time                  `json:"now"`
	Cases            []LifecycleStageCase       `json:"cases"`
	Evidence         map[string][]StageEvidence `json:"evidence"`
	History          map[string][]StageChange   `json:"history"`
	Archived         map[string][]StageChange   `json:"archived"`
	RollbackRequests map[string]RollbackRequest `json:"rollback_requests"`
	Idempotent       []snapshotIdempotency      `json:"idempotent"`
	NextSeq          int                        `json:"next_seq"`
	NextRequestID    int                        `json:"next_request_id"`
}

type snapshotIdempotency struct {
	Key    advanceIdempotencyKey `json:"key"`
	Result AdvanceResult         `json:"result"`
}

func (c *CrmLifecycleStage) ensureMapsLocked() {
	if c.cases == nil {
		c.cases = make(map[string]LifecycleStageCase)
	}
	if c.evidence == nil {
		c.evidence = make(map[string][]StageEvidence)
	}
	if c.history == nil {
		c.history = make(map[string][]StageChange)
	}
	if c.archived == nil {
		c.archived = make(map[string][]StageChange)
	}
	if c.rollbackRequests == nil {
		c.rollbackRequests = make(map[string]RollbackRequest)
	}
	if c.pendingRollbacks == nil {
		c.pendingRollbacks = make(map[string]string)
	}
	if c.idempotent == nil {
		c.idempotent = make(map[advanceIdempotencyKey]AdvanceResult)
	}
}

func (c *CrmLifecycleStage) evaluateLocked(customerID, targetStage string) (Evaluation, error) {
	current, ok := c.cases[customerID]
	if !ok {
		return Evaluation{}, ErrCaseNotFound
	}
	currentIndex, currentOK := lifecycleStageIndex(current.CurrentStage)
	targetIndex, targetOK := lifecycleStageIndex(targetStage)
	if !currentOK || !targetOK || targetIndex <= currentIndex {
		return Evaluation{}, ErrInvalidStage
	}

	evaluation := Evaluation{
		CustomerID:   customerID,
		CurrentStage: current.CurrentStage,
		TargetStage:  targetStage,
		Required:     c.cfg.RequiredEvidence,
	}
	allValid := true
	for _, ev := range c.evidence[customerID] {
		if ev.TargetStage != targetStage {
			continue
		}
		switch {
		case c.now.Before(ev.ValidFrom):
			allValid = false
		case !c.now.Before(ev.ValidUntil):
			allValid = false
			evaluation.ExpiredEvidence = append(evaluation.ExpiredEvidence, ev.EvidenceID)
		default:
			evaluation.ValidEvidence = append(evaluation.ValidEvidence, ev.EvidenceID)
		}
	}

	evaluation.Missing = evaluation.Required - len(evaluation.ValidEvidence)
	if evaluation.Missing < 0 {
		evaluation.Missing = 0
	}
	evaluation.Ready = allValid && len(evaluation.ExpiredEvidence) == 0 && len(evaluation.ValidEvidence) >= evaluation.Required
	evaluation.BundleVersion = bundleVersion(customerID, targetStage, c.evidence[customerID])
	return evaluation, nil
}

func (c *CrmLifecycleStage) appendChangeLocked(change StageChange) {
	c.nextSeq++
	change.Seq = c.nextSeq

	retained := append(c.history[change.CustomerID], change)
	if c.cfg.MaxHistory <= 0 {
		c.archived[change.CustomerID] = append(c.archived[change.CustomerID], retained...)
		retained = nil
	} else if len(retained) > c.cfg.MaxHistory {
		archiveCount := len(retained) - c.cfg.MaxHistory
		c.archived[change.CustomerID] = append(c.archived[change.CustomerID], retained[:archiveCount]...)
		retained = append([]StageChange(nil), retained[archiveCount:]...)
	}
	c.history[change.CustomerID] = retained
}

func (c *CrmLifecycleStage) newRollbackRequestIDLocked() string {
	for {
		c.nextRequestID++
		requestID := fmt.Sprintf("rollback-%d", c.nextRequestID)
		if _, exists := c.rollbackRequests[requestID]; !exists {
			return requestID
		}
	}
}

func bundleVersion(customerID, targetStage string, ledger []StageEvidence) int {
	hasEvidence := false
	h := fnv.New64a()
	for _, ev := range ledger {
		if ev.TargetStage != targetStage {
			continue
		}
		hasEvidence = true
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00%d\x00%d\x00", customerID, targetStage, ev.EvidenceID, ev.Version, ev.ValidFrom.UnixNano(), ev.ValidUntil.UnixNano())
	}
	if !hasEvidence {
		return 0
	}
	version := int(h.Sum64() & uint64(^uint(0)>>1))
	if version == 0 {
		version = 1
	}
	return version
}

func lifecycleStageIndex(stage string) (int, bool) {
	for index, candidate := range lifecycleStageOrder {
		if candidate == stage {
			return index, true
		}
	}
	return 0, false
}

func nextStage(stage string) string {
	index, ok := lifecycleStageIndex(stage)
	if !ok || index+1 >= len(lifecycleStageOrder) {
		return ""
	}
	return lifecycleStageOrder[index+1]
}

func previousStage(stage string) (string, bool) {
	index, ok := lifecycleStageIndex(stage)
	if !ok || index == 0 {
		return "", false
	}
	return lifecycleStageOrder[index-1], true
}

func cloneEvidence(ledger []StageEvidence) []StageEvidence {
	if ledger == nil {
		return nil
	}
	return append([]StageEvidence(nil), ledger...)
}

func cloneChanges(changes []StageChange) []StageChange {
	if changes == nil {
		return nil
	}
	return append([]StageChange(nil), changes...)
}

type restoredState struct {
	cfg              StageConfig
	now              time.Time
	cases            map[string]LifecycleStageCase
	evidence         map[string][]StageEvidence
	history          map[string][]StageChange
	archived         map[string][]StageChange
	rollbackRequests map[string]RollbackRequest
	pendingRollbacks map[string]string
	idempotent       map[advanceIdempotencyKey]AdvanceResult
	nextSeq          int
	nextRequestID    int
}

func (c *CrmLifecycleStage) buildRestoredState(payload lifecycleSnapshot) (*restoredState, error) {
	restored := &restoredState{
		cfg:              payload.Config,
		now:              payload.Now,
		cases:            make(map[string]LifecycleStageCase, len(payload.Cases)),
		evidence:         make(map[string][]StageEvidence, len(payload.Evidence)),
		history:          make(map[string][]StageChange, len(payload.History)),
		archived:         make(map[string][]StageChange, len(payload.Archived)),
		rollbackRequests: make(map[string]RollbackRequest, len(payload.RollbackRequests)),
		pendingRollbacks: make(map[string]string),
		idempotent:       make(map[advanceIdempotencyKey]AdvanceResult, len(payload.Idempotent)),
		nextSeq:          payload.NextSeq,
		nextRequestID:    payload.NextRequestID,
	}

	for _, current := range payload.Cases {
		if strings.TrimSpace(current.CustomerID) == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := restored.cases[current.CustomerID]; exists {
			return nil, ErrBadSnapshot
		}
		if _, ok := lifecycleStageIndex(current.CurrentStage); !ok {
			return nil, ErrBadSnapshot
		}
		if current.Status != CaseStatusActive && current.Status != CaseStatusClosed {
			return nil, ErrBadSnapshot
		}
		restored.cases[current.CustomerID] = current
	}

	for customerID, ledger := range payload.Evidence {
		if _, ok := restored.cases[customerID]; !ok || len(ledger) > restored.cfg.MaxOpenEvidence {
			return nil, ErrBadSnapshot
		}
		seenIDs := make(map[string]struct{}, len(ledger))
		for _, ev := range ledger {
			if ev.CustomerID != customerID || strings.TrimSpace(ev.EvidenceID) == "" || ev.Version < 1 {
				return nil, ErrBadSnapshot
			}
			if _, ok := lifecycleStageIndex(ev.TargetStage); !ok {
				return nil, ErrBadSnapshot
			}
			if _, duplicate := seenIDs[ev.EvidenceID]; duplicate {
				return nil, ErrBadSnapshot
			}
			seenIDs[ev.EvidenceID] = struct{}{}
		}
		restored.evidence[customerID] = cloneEvidence(ledger)
	}

	seenSequences := make(map[int]struct{})
	maxSequence := 0
	validateChanges := func(customerID string, changes []StageChange) error {
		if _, ok := restored.cases[customerID]; !ok {
			return ErrBadSnapshot
		}
		for _, change := range changes {
			if change.CustomerID != customerID || change.Seq <= 0 {
				return ErrBadSnapshot
			}
			if change.Kind != ChangeAdvance && change.Kind != ChangeRollback {
				return ErrBadSnapshot
			}
			if _, ok := lifecycleStageIndex(change.FromStage); !ok {
				return ErrBadSnapshot
			}
			if _, ok := lifecycleStageIndex(change.ToStage); !ok {
				return ErrBadSnapshot
			}
			if _, duplicate := seenSequences[change.Seq]; duplicate {
				return ErrBadSnapshot
			}
			seenSequences[change.Seq] = struct{}{}
			if change.Seq > maxSequence {
				maxSequence = change.Seq
			}
		}
		return nil
	}
	for customerID, changes := range payload.History {
		if err := validateChanges(customerID, changes); err != nil {
			return nil, err
		}
		restored.history[customerID] = cloneChanges(changes)
	}
	for customerID, changes := range payload.Archived {
		if err := validateChanges(customerID, changes); err != nil {
			return nil, err
		}
		restored.archived[customerID] = cloneChanges(changes)
	}
	if restored.nextSeq < maxSequence {
		return nil, ErrBadSnapshot
	}

	for requestID, request := range payload.RollbackRequests {
		if requestID == "" || request.RequestID != requestID {
			return nil, ErrBadSnapshot
		}
		if _, ok := restored.cases[request.CustomerID]; !ok {
			return nil, ErrBadSnapshot
		}
		if _, ok := lifecycleStageIndex(request.FromStage); !ok {
			return nil, ErrBadSnapshot
		}
		if _, ok := lifecycleStageIndex(request.ToStage); !ok {
			return nil, ErrBadSnapshot
		}
		switch request.State {
		case RollbackPending:
			if _, exists := restored.pendingRollbacks[request.CustomerID]; exists {
				return nil, ErrBadSnapshot
			}
			restored.pendingRollbacks[request.CustomerID] = requestID
		case RollbackApplied, RollbackMerged:
		default:
			return nil, ErrBadSnapshot
		}
		restored.rollbackRequests[requestID] = request
	}

	for _, entry := range payload.Idempotent {
		if _, ok := restored.cases[entry.Key.CustomerID]; !ok {
			return nil, ErrBadSnapshot
		}
		if _, ok := lifecycleStageIndex(entry.Key.TargetStage); !ok {
			return nil, ErrBadSnapshot
		}
		if _, duplicate := restored.idempotent[entry.Key]; duplicate {
			return nil, ErrBadSnapshot
		}
		restored.idempotent[entry.Key] = entry.Result
	}
	if restored.nextRequestID < 0 {
		return nil, ErrBadSnapshot
	}
	return restored, nil
}
