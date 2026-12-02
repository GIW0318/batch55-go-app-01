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
	ErrAccountNotFound       = errors.New("risk account not found")
	ErrSignalNotFound        = errors.New("risk signal not found")
	ErrInvalidSignal         = errors.New("invalid risk signal")
	ErrSignalLimit           = errors.New("active signal limit exceeded")
	ErrThresholdNotMet       = errors.New("risk threshold not met")
	ErrCaseNotClosable       = errors.New("risk case not closable")
	ErrCaseTerminal          = errors.New("risk case in a terminal state")
	ErrFalsePositiveCooldown = errors.New("false positive cooldown active")
	ErrBadSnapshot           = errors.New("malformed risk case snapshot")
)

// MaxActiveSignals caps the active signals of one account case.
const MaxActiveSignals = 20

// FalsePositiveCooldown is the retry window after a false positive close.
const FalsePositiveCooldown = 30 * 24 * time.Hour

const snapshotKind = "success_risk_signal_case_snapshot"
const snapshotVersion = 1

// CaseState is the lifecycle state of one risk case.
type CaseState string

// RenewalOutcome is the recorded renewal result of one account.
type RenewalOutcome string

const (
	CaseStateObserving     CaseState = "observing"
	CaseStateOpen          CaseState = "open"
	CaseStateProcessing    CaseState = "processing"
	CaseStateResolved      CaseState = "resolved"
	CaseStateChurned       CaseState = "churned"
	CaseStateFalsePositive CaseState = "false_positive"
)

const (
	RenewalSuccess   RenewalOutcome = "success"
	RenewalFailure   RenewalOutcome = "failure"
	RenewalCancelled RenewalOutcome = "cancelled"
)

// RiskSignal is one weighted churn signal of an account.
type RiskSignal struct {
	SignalKey string
	AccountID string
	Type      string
	Source    string
	Weight    int
	Active    bool
	CreatedAt time.Time
	ExpiresAt time.Time
}

// RiskContribution is the explainable weight of one signal.
type RiskContribution struct {
	SignalKey string
	Type      string
	Source    string
	Weight    int
	Active    bool
}

// RiskCase is the accumulated risk view of one account.
type RiskCase struct {
	CaseID       string
	AccountID    string
	State        CaseState
	ActiveWeight int
	TotalWeight  int
	SignalCount  int
	OpenedAt     time.Time
	ClosedAt     time.Time
	CloseBasis   string
	Renewal      RenewalOutcome
}

type storedSignal struct {
	Signal  RiskSignal `json:"signal"`
	CaseID  string     `json:"case_id"`
	Retired bool       `json:"retired,omitempty"`
}

type cooldownRecord struct {
	AccountID  string    `json:"account_id"`
	SignalType string    `json:"signal_type"`
	CaseID     string    `json:"case_id"`
	StartedAt  time.Time `json:"started_at"`
	ExpiresAt  time.Time `json:"expires_at"`
}

type snapshotPayload struct {
	Kind             string            `json:"kind"`
	Version          int               `json:"version"`
	NextCaseSequence uint64            `json:"next_case_sequence"`
	Signals          []storedSignal    `json:"signals"`
	Cases            []RiskCase        `json:"cases"`
	CurrentCases     map[string]string `json:"current_cases"`
	Cooldowns        []cooldownRecord  `json:"cooldowns"`
}

// SuccessRiskSignalCase owns risk signals and their account case.
type SuccessRiskSignalCase struct {
	mu               sync.Mutex
	threshold        int
	nextCaseSequence uint64
	signals          map[string]storedSignal
	cases            map[string]*RiskCase
	currentCase      map[string]string
	cooldowns        []cooldownRecord
}

// NewSuccessRiskSignalCase builds an empty risk service.
func NewSuccessRiskSignalCase(threshold int) *SuccessRiskSignalCase {
	return &SuccessRiskSignalCase{
		threshold:   threshold,
		signals:     make(map[string]storedSignal),
		cases:       make(map[string]*RiskCase),
		currentCase: make(map[string]string),
	}
}

func signalActiveAt(signal RiskSignal, now time.Time) bool {
	return signal.Active && (signal.ExpiresAt.IsZero() || now.Before(signal.ExpiresAt))
}

func signalCountedAt(record storedSignal, now time.Time) bool {
	return !record.Retired && signalActiveAt(record.Signal, now)
}

func isLiveCaseState(state CaseState) bool {
	return state == CaseStateObserving || state == CaseStateOpen || state == CaseStateProcessing
}

func (s *SuccessRiskSignalCase) nextCaseIDLocked() string {
	s.nextCaseSequence++
	return fmt.Sprintf("risk-case-%d", s.nextCaseSequence)
}

func (s *SuccessRiskSignalCase) currentCaseLocked(accountID string) (*RiskCase, bool) {
	caseID, ok := s.currentCase[accountID]
	if !ok {
		return nil, false
	}
	riskCase, ok := s.cases[caseID]
	return riskCase, ok
}

func (s *SuccessRiskSignalCase) activeAggregateLocked(accountID string, now time.Time) (int, map[string]struct{}) {
	weight := 0
	types := make(map[string]struct{})
	for _, record := range s.signals {
		signal := record.Signal
		if signal.AccountID != accountID || !signalCountedAt(record, now) {
			continue
		}
		weight += signal.Weight
		types[signal.Type] = struct{}{}
	}
	return weight, types
}

func (s *SuccessRiskSignalCase) refreshCaseStatsLocked(riskCase *RiskCase, now time.Time) {
	signalCount := 0
	totalWeight := 0
	activeWeight := 0
	for _, record := range s.signals {
		if record.CaseID != riskCase.CaseID {
			continue
		}
		signal := record.Signal
		signalCount++
		totalWeight += signal.Weight
		if !record.Retired && signalActiveAt(signal, now) {
			activeWeight += signal.Weight
		}
	}
	riskCase.SignalCount = signalCount
	riskCase.TotalWeight = totalWeight
	riskCase.ActiveWeight = activeWeight
}

func (s *SuccessRiskSignalCase) retireCaseSignalsLocked(caseID string) {
	for signalKey, record := range s.signals {
		if record.CaseID != caseID || record.Retired {
			continue
		}
		record.Retired = true
		s.signals[signalKey] = record
	}
}

func (s *SuccessRiskSignalCase) blockedCooldownTypeLocked(accountID string, types map[string]struct{}, now time.Time) string {
	for _, cooldown := range s.cooldowns {
		if cooldown.AccountID != accountID {
			continue
		}
		if _, ok := types[cooldown.SignalType]; !ok {
			continue
		}
		if now.Before(cooldown.ExpiresAt) {
			return cooldown.SignalType
		}
	}
	return ""
}

// IngestSignal records one weighted signal; the signal key is idempotent.
func (s *SuccessRiskSignalCase) IngestSignal(accountID, signalKey, signalType, source string, weight int, expiresAt, at time.Time) (RiskSignal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if accountID == "" || signalKey == "" || weight <= 0 {
		return RiskSignal{}, ErrInvalidSignal
	}
	if existing, ok := s.signals[signalKey]; ok {
		return existing.Signal, nil
	}

	activeCount := 0
	for _, record := range s.signals {
		if record.Signal.AccountID == accountID && signalCountedAt(record, at) {
			activeCount++
		}
	}
	if activeCount >= MaxActiveSignals {
		return RiskSignal{}, ErrSignalLimit
	}

	signal := RiskSignal{
		SignalKey: signalKey,
		AccountID: accountID,
		Type:      signalType,
		Source:    source,
		Weight:    weight,
		Active:    true,
		CreatedAt: at,
		ExpiresAt: expiresAt,
	}
	record := storedSignal{Signal: signal}

	riskCase, hasCase := s.currentCaseLocked(accountID)
	if !hasCase {
		caseID := s.nextCaseIDLocked()
		riskCase = &RiskCase{
			CaseID:    caseID,
			AccountID: accountID,
			State:     CaseStateObserving,
		}
		s.cases[caseID] = riskCase
		s.currentCase[accountID] = caseID
		record.CaseID = caseID
	} else if isLiveCaseState(riskCase.State) {
		record.CaseID = riskCase.CaseID
	}

	s.signals[signalKey] = record
	if record.CaseID != "" {
		s.refreshCaseStatsLocked(riskCase, at)
	}
	return signal, nil
}

// Accumulate sums the active signal weights of one account.
func (s *SuccessRiskSignalCase) Accumulate(accountID string, now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.currentCase[accountID]; !ok {
		return 0, ErrAccountNotFound
	}
	weight, _ := s.activeAggregateLocked(accountID, now)
	return weight, nil
}

// OpenCase opens a risk case when the active weight reaches the threshold.
func (s *SuccessRiskSignalCase) OpenCase(accountID string, at time.Time) (RiskCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	current, ok := s.currentCaseLocked(accountID)
	if !ok {
		return RiskCase{}, ErrAccountNotFound
	}
	if current.State == CaseStateChurned {
		return RiskCase{}, ErrCaseTerminal
	}
	if current.State == CaseStateOpen || current.State == CaseStateProcessing {
		s.refreshCaseStatsLocked(current, at)
		return *current, nil
	}

	activeWeight, activeTypes := s.activeAggregateLocked(accountID, at)
	if activeWeight < s.threshold {
		if current.State == CaseStateObserving {
			s.refreshCaseStatsLocked(current, at)
		}
		return RiskCase{}, ErrThresholdNotMet
	}
	if blockedType := s.blockedCooldownTypeLocked(accountID, activeTypes, at); blockedType != "" {
		return RiskCase{}, ErrFalsePositiveCooldown
	}

	if current.State == CaseStateObserving {
		current.State = CaseStateOpen
		current.OpenedAt = at
		s.refreshCaseStatsLocked(current, at)
		return *current, nil
	}

	caseID := s.nextCaseIDLocked()
	opened := &RiskCase{
		CaseID:    caseID,
		AccountID: accountID,
		State:     CaseStateOpen,
		OpenedAt:  at,
	}
	s.cases[caseID] = opened
	s.currentCase[accountID] = caseID

	for signalKey, record := range s.signals {
		if record.Signal.AccountID == accountID && record.CaseID == "" {
			record.CaseID = caseID
			s.signals[signalKey] = record
		}
	}
	s.refreshCaseStatsLocked(opened, at)
	return *opened, nil
}

// ResolveSignal marks one signal inactive and reduces the case weight.
func (s *SuccessRiskSignalCase) ResolveSignal(signalKey string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.signals[signalKey]
	if !ok {
		return ErrSignalNotFound
	}
	if !record.Signal.Active {
		return nil
	}

	record.Signal.Active = false
	s.signals[signalKey] = record

	riskCase, ok := s.cases[record.CaseID]
	if !ok {
		riskCase, ok = s.currentCaseLocked(record.Signal.AccountID)
		if !ok {
			return nil
		}
	}
	s.refreshCaseStatsLocked(riskCase, at)
	if riskCase.State == CaseStateOpen {
		riskCase.State = CaseStateProcessing
	}
	return nil
}

// ExpireSignals marks every due signal of one account inactive.
func (s *SuccessRiskSignalCase) ExpireSignals(accountID string, now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.currentCase[accountID]; !ok {
		return nil, ErrAccountNotFound
	}

	expired := make([]string, 0)
	affectedCases := make(map[string]struct{})
	for signalKey, record := range s.signals {
		signal := record.Signal
		due := !signal.ExpiresAt.IsZero() && !now.Before(signal.ExpiresAt)
		if signal.AccountID != accountID || !signal.Active || !due {
			continue
		}
		signal.Active = false
		record.Signal = signal
		s.signals[signalKey] = record
		expired = append(expired, signalKey)
		if record.CaseID != "" {
			affectedCases[record.CaseID] = struct{}{}
		}
	}
	sort.Strings(expired)

	for caseID := range affectedCases {
		riskCase, ok := s.cases[caseID]
		if !ok {
			continue
		}
		s.refreshCaseStatsLocked(riskCase, now)
		if riskCase.State == CaseStateOpen {
			riskCase.State = CaseStateProcessing
		}
	}
	return expired, nil
}

// CloseCase closes a case whose active signal set is empty.
func (s *SuccessRiskSignalCase) CloseCase(accountID, basis string, at time.Time) (RiskCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	riskCase, ok := s.currentCaseLocked(accountID)
	if !ok {
		return RiskCase{}, ErrAccountNotFound
	}
	if riskCase.State == CaseStateChurned {
		return RiskCase{}, ErrCaseTerminal
	}
	if riskCase.State == CaseStateResolved || riskCase.State == CaseStateFalsePositive {
		return *riskCase, nil
	}

	activeWeight, _ := s.activeAggregateLocked(accountID, at)
	if activeWeight != 0 {
		return RiskCase{}, ErrCaseNotClosable
	}

	for signalKey, record := range s.signals {
		signal := record.Signal
		due := !signal.ExpiresAt.IsZero() && !at.Before(signal.ExpiresAt)
		if signal.AccountID == accountID && signal.Active && due {
			signal.Active = false
			record.Signal = signal
			s.signals[signalKey] = record
		}
	}

	riskCase.State = CaseStateResolved
	riskCase.CloseBasis = basis
	riskCase.ClosedAt = at
	s.refreshCaseStatsLocked(riskCase, at)
	return *riskCase, nil
}

// MarkFalsePositive closes a case and starts the false positive cooldown.
func (s *SuccessRiskSignalCase) MarkFalsePositive(accountID string, at time.Time) (RiskCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	riskCase, ok := s.currentCaseLocked(accountID)
	if !ok {
		return RiskCase{}, ErrAccountNotFound
	}
	if riskCase.State == CaseStateChurned {
		return RiskCase{}, ErrCaseTerminal
	}
	if riskCase.State == CaseStateFalsePositive {
		return *riskCase, nil
	}

	types := make(map[string]struct{})
	for _, record := range s.signals {
		if record.CaseID == riskCase.CaseID {
			types[record.Signal.Type] = struct{}{}
		}
	}

	s.retireCaseSignalsLocked(riskCase.CaseID)
	riskCase.State = CaseStateFalsePositive
	riskCase.CloseBasis = "false_positive"
	riskCase.ClosedAt = at
	s.refreshCaseStatsLocked(riskCase, at)

	signalTypes := make([]string, 0, len(types))
	for signalType := range types {
		signalTypes = append(signalTypes, signalType)
	}
	sort.Strings(signalTypes)
	for _, signalType := range signalTypes {
		s.cooldowns = append(s.cooldowns, cooldownRecord{
			AccountID:  accountID,
			SignalType: signalType,
			CaseID:     riskCase.CaseID,
			StartedAt:  at,
			ExpiresAt:  at.Add(FalsePositiveCooldown),
		})
	}
	return *riskCase, nil
}

// MarkChurned moves a case into the churned terminal state.
func (s *SuccessRiskSignalCase) MarkChurned(accountID, reason string, at time.Time) (RiskCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	riskCase, ok := s.currentCaseLocked(accountID)
	if !ok {
		return RiskCase{}, ErrAccountNotFound
	}

	riskCase.State = CaseStateChurned
	riskCase.CloseBasis = reason
	riskCase.ClosedAt = at
	s.refreshCaseStatsLocked(riskCase, at)
	return *riskCase, nil
}

// RecordRenewalOutcome records a renewal success, failure or cancellation.
func (s *SuccessRiskSignalCase) RecordRenewalOutcome(accountID string, outcome RenewalOutcome, at time.Time) (RiskCase, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	riskCase, ok := s.currentCaseLocked(accountID)
	if !ok {
		return RiskCase{}, ErrAccountNotFound
	}
	if riskCase.State == CaseStateChurned {
		return RiskCase{}, ErrCaseTerminal
	}

	riskCase.Renewal = outcome
	if outcome != RenewalSuccess {
		return *riskCase, nil
	}

	s.retireCaseSignalsLocked(riskCase.CaseID)
	riskCase.State = CaseStateResolved
	riskCase.CloseBasis = "renewal_success"
	riskCase.ClosedAt = at
	s.refreshCaseStatsLocked(riskCase, at)
	return *riskCase, nil
}

// Case returns the current risk case of one account.
func (s *SuccessRiskSignalCase) Case(accountID string) (RiskCase, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	riskCase, ok := s.currentCaseLocked(accountID)
	if !ok {
		return RiskCase{}, false
	}
	return *riskCase, true
}

// Signal returns one signal by key.
func (s *SuccessRiskSignalCase) Signal(signalKey string) (RiskSignal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.signals[signalKey]
	if !ok {
		return RiskSignal{}, false
	}
	return record.Signal, true
}

// ExplainRisk returns the sorted signal contributions and the close basis.
func (s *SuccessRiskSignalCase) ExplainRisk(accountID string) ([]RiskContribution, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	riskCase, ok := s.currentCaseLocked(accountID)
	if !ok {
		return nil, "", ErrAccountNotFound
	}

	contributions := make([]RiskContribution, 0, len(s.signals))
	for _, record := range s.signals {
		signal := record.Signal
		if signal.AccountID != accountID {
			continue
		}
		contributions = append(contributions, RiskContribution{
			SignalKey: signal.SignalKey,
			Type:      signal.Type,
			Source:    signal.Source,
			Weight:    signal.Weight,
			Active:    signal.Active,
		})
	}
	sort.SliceStable(contributions, func(i, j int) bool {
		if contributions[i].Weight != contributions[j].Weight {
			return contributions[i].Weight > contributions[j].Weight
		}
		return contributions[i].SignalKey < contributions[j].SignalKey
	})
	return contributions, riskCase.CloseBasis, nil
}

// Snapshot serialises signals, cases, renewals and cooldowns.
func (s *SuccessRiskSignalCase) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	signals := make([]storedSignal, 0, len(s.signals))
	for _, record := range s.signals {
		signals = append(signals, record)
	}
	sort.Slice(signals, func(i, j int) bool {
		return signals[i].Signal.SignalKey < signals[j].Signal.SignalKey
	})

	cases := make([]RiskCase, 0, len(s.cases))
	for _, riskCase := range s.cases {
		cases = append(cases, *riskCase)
	}
	sort.Slice(cases, func(i, j int) bool {
		return cases[i].CaseID < cases[j].CaseID
	})

	payload := snapshotPayload{
		Kind:             snapshotKind,
		Version:          snapshotVersion,
		NextCaseSequence: s.nextCaseSequence,
		Signals:          signals,
		Cases:            cases,
		CurrentCases:     make(map[string]string, len(s.currentCase)),
		Cooldowns:        append([]cooldownRecord(nil), s.cooldowns...),
	}
	for accountID, caseID := range s.currentCase {
		payload.CurrentCases[accountID] = caseID
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: snapshot encode failed: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the service content with a snapshot payload.
func (s *SuccessRiskSignalCase) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: snapshot decode failed: %v", ErrBadSnapshot, err)
	}
	if payload.Kind != snapshotKind || payload.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot format", ErrBadSnapshot)
	}

	cases := make(map[string]*RiskCase, len(payload.Cases))
	for index := range payload.Cases {
		riskCase := payload.Cases[index]
		if riskCase.CaseID == "" || riskCase.AccountID == "" {
			return fmt.Errorf("%w: invalid case record", ErrBadSnapshot)
		}
		if _, exists := cases[riskCase.CaseID]; exists {
			return fmt.Errorf("%w: duplicate case id", ErrBadSnapshot)
		}
		caseCopy := riskCase
		cases[riskCase.CaseID] = &caseCopy
	}

	currentCases := make(map[string]string, len(payload.CurrentCases))
	for accountID, caseID := range payload.CurrentCases {
		if accountID == "" || caseID == "" {
			return fmt.Errorf("%w: invalid current case reference", ErrBadSnapshot)
		}
		riskCase, exists := cases[caseID]
		if !exists || riskCase.AccountID != accountID {
			return fmt.Errorf("%w: broken current case reference", ErrBadSnapshot)
		}
		currentCases[accountID] = caseID
	}

	signals := make(map[string]storedSignal, len(payload.Signals))
	for _, record := range payload.Signals {
		signal := record.Signal
		if signal.SignalKey == "" || signal.AccountID == "" || signal.Weight <= 0 {
			return fmt.Errorf("%w: invalid signal record", ErrBadSnapshot)
		}
		if _, exists := signals[signal.SignalKey]; exists {
			return fmt.Errorf("%w: duplicate signal key", ErrBadSnapshot)
		}
		if record.CaseID != "" {
			if _, exists := cases[record.CaseID]; !exists {
				return fmt.Errorf("%w: broken signal case reference", ErrBadSnapshot)
			}
		}
		if _, exists := currentCases[signal.AccountID]; !exists {
			return fmt.Errorf("%w: signal account has no current case", ErrBadSnapshot)
		}
		signals[signal.SignalKey] = record
	}

	cooldowns := make([]cooldownRecord, 0, len(payload.Cooldowns))
	for _, cooldown := range payload.Cooldowns {
		if cooldown.AccountID == "" || cooldown.StartedAt.IsZero() || cooldown.ExpiresAt.IsZero() {
			return fmt.Errorf("%w: invalid cooldown record", ErrBadSnapshot)
		}
		cooldowns = append(cooldowns, cooldown)
	}

	s.signals = signals
	s.cases = cases
	s.currentCase = currentCases
	s.cooldowns = cooldowns
	s.nextCaseSequence = payload.NextCaseSequence
	return nil
}
