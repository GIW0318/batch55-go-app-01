package task

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidCycle    = errors.New("invalid churn cycle")
	ErrCycleExists     = errors.New("churn cycle already exists")
	ErrCycleOpen       = errors.New("customer already has an open churn cycle")
	ErrCycleNotFound   = errors.New("churn cycle not found")
	ErrCycleClosed     = errors.New("churn cycle is closed")
	ErrCooldownActive  = errors.New("winback cooldown is still active")
	ErrSnapshotMissing = errors.New("contract terms snapshot is missing")
	ErrQuoteNotFound   = errors.New("winback quote not found")
	ErrQuoteClosed     = errors.New("winback quote is already closed")
	ErrInvalidPolicy   = errors.New("invalid policy version")
	ErrBadSnapshot     = errors.New("malformed winback snapshot")
)

// Churn cycle states.
const (
	CycleStateCooling   = "cooling"
	CycleStateEligible  = "eligible"
	CycleStateWonBack   = "won_back"
	CycleStateAbandoned = "abandoned"
)

// Cooldown reason codes returned by eligibility queries.
const (
	ReasonCooldown        = "cooldown"
	ReasonEligible        = "eligible"
	ReasonSnapshotMissing = "snapshot_missing"
	ReasonCycleClosed     = "cycle_closed"
	ReasonWonBack         = "won_back"
	ReasonAbandoned       = "abandoned"
)

// WinbackCooldownDays is the fixed churn-to-winback waiting period.
const WinbackCooldownDays = 90

const (
	snapshotFormat  = "gsb/batch55-go-app-success-10/winback-snapshot"
	snapshotVersion = 1
)

// Terms snapshot states.
const (
	SnapshotStateFrozen  = "frozen"
	SnapshotStateMissing = "missing"
)

// Winback quote states.
const (
	QuoteStateDraft    = "draft"
	QuoteStateAccepted = "accepted"
	QuoteStateRejected = "rejected"
)

// WinbackConfig carries the cooling period.
type WinbackConfig struct {
	CoolingDays int
}

// ContractTerms is one customer contract's commercial terms.
type ContractTerms struct {
	Segment         string
	MonthlyPrice    int
	TermMonths      int
	DiscountPercent int
	PolicyVersion   int
}

// Policy is one published commercial policy version.
type Policy struct {
	ID              string
	Segment         string
	Version         int
	MonthlyPrice    int
	TermMonths      int
	DiscountPercent int
}

// TermsSnapshot is the read-only contract snapshot frozen at churn time.
type TermsSnapshot struct {
	State         string
	CapturedAt    time.Time
	Terms         ContractTerms
	PolicyVersion int
}

// ChurnCycle is one customer churn episode.
type ChurnCycle struct {
	CycleID     string
	CustomerID  string
	ChurnedAt   time.Time
	State       string
	Snapshot    TermsSnapshot
	WonBackAt   time.Time
	ClosedAt    time.Time
	CloseReason string
	ContractID  string
}

// WinbackQuote is a winback offer generated from a churn snapshot.
type WinbackQuote struct {
	QuoteID         string
	CycleID         string
	CustomerID      string
	Terms           ContractTerms
	SnapshotState   string
	CreatedAt       time.Time
	State           string
	RejectionReason string
}

// Contract is the new contract produced by a successful winback.
type Contract struct {
	ContractID      string
	CustomerID      string
	Terms           ContractTerms
	EffectiveFrom   time.Time
	PreviousCycleID string
}

// WinbackResult is the atomic outcome of accepting a winback quote.
type WinbackResult struct {
	Cycle    ChurnCycle
	Quote    WinbackQuote
	Contract Contract
}

// Eligibility reports whether one customer's churn cycle can be won back now.
type Eligibility struct {
	CustomerID     string
	CycleID        string
	Eligible       bool
	CooldownEndsAt time.Time
	SnapshotState  string
	Reason         string
}

// EligibilityExplanation explains cooldown, snapshot and unavailability reasons.
type EligibilityExplanation struct {
	CustomerID string
	Cycles     []Eligibility
	Reason     string
}

// SuccessWinbackEligibility governs churn snapshots, cooldown and winback closure.
type SuccessWinbackEligibility struct {
	mu sync.RWMutex

	cfg             WinbackConfig
	clock           time.Time
	clockConfigured bool

	cycles               map[string]ChurnCycle
	cycleOrder           []string
	cyclesByCustomer     map[string][]string
	quotes               map[string]WinbackQuote
	quoteOrder           []string
	latestQuoteByCycle   map[string]string
	acceptedQuoteByCycle map[string]string
	contractsByCycle     map[string]Contract
	policies             map[string]Policy
	policyOrder          []string

	nextCycleSeq    uint64
	nextQuoteSeq    uint64
	nextContractSeq uint64
}

// NewSuccessWinbackEligibility builds an empty winback desk.
func NewSuccessWinbackEligibility(cfg WinbackConfig) *SuccessWinbackEligibility {
	return &SuccessWinbackEligibility{
		cfg:                  cfg,
		cycles:               make(map[string]ChurnCycle),
		cyclesByCustomer:     make(map[string][]string),
		quotes:               make(map[string]WinbackQuote),
		latestQuoteByCycle:   make(map[string]string),
		acceptedQuoteByCycle: make(map[string]string),
		contractsByCycle:     make(map[string]Contract),
		policies:             make(map[string]Policy),
	}
}

// Config returns the configured cooling period.
func (s *SuccessWinbackEligibility) Config() WinbackConfig {
	return s.cfg
}

// SetNow moves the winback clock.
func (s *SuccessWinbackEligibility) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = now
	s.clockConfigured = true
}

func (s *SuccessWinbackEligibility) nowLocked() time.Time {
	if s.clockConfigured {
		return s.clock
	}
	return time.Now()
}

func (s *SuccessWinbackEligibility) coolingDuration() time.Duration {
	days := s.cfg.CoolingDays
	if days <= 0 {
		days = WinbackCooldownDays
	}
	return time.Duration(days) * 24 * time.Hour
}

func validCustomerID(customerID string) bool {
	return customerID != ""
}

func (s *SuccessWinbackEligibility) newCycleIDLocked() string {
	s.nextCycleSeq++
	return fmt.Sprintf("cycle-%d", s.nextCycleSeq)
}

func (s *SuccessWinbackEligibility) newQuoteIDLocked() string {
	s.nextQuoteSeq++
	return fmt.Sprintf("quote-%d", s.nextQuoteSeq)
}

func (s *SuccessWinbackEligibility) newContractIDLocked() string {
	s.nextContractSeq++
	return fmt.Sprintf("contract-%d", s.nextContractSeq)
}

func policyKey(policy Policy) string {
	if policy.ID != "" {
		return "id:" + policy.ID
	}
	return fmt.Sprintf("segment:%s:version:%d", policy.Segment, policy.Version)
}

// evaluateCycleLocked derives the current eligibility view and lazily moves a
// cooling cycle to eligible when the boundary has been reached.
func (s *SuccessWinbackEligibility) evaluateCycleLocked(cycle *ChurnCycle, now time.Time) Eligibility {
	cooldownEndsAt := cycle.ChurnedAt.Add(s.coolingDuration())
	eligibility := Eligibility{
		CustomerID:     cycle.CustomerID,
		CycleID:        cycle.CycleID,
		CooldownEndsAt: cooldownEndsAt,
		SnapshotState:  cycle.Snapshot.State,
	}

	switch cycle.State {
	case CycleStateWonBack:
		eligibility.Eligible = false
		eligibility.Reason = ReasonWonBack
		return eligibility
	case CycleStateAbandoned:
		eligibility.Eligible = false
		eligibility.Reason = ReasonAbandoned
		return eligibility
	}

	if now.Before(cooldownEndsAt) {
		if cycle.State != CycleStateCooling {
			cycle.State = CycleStateCooling
		}
		eligibility.Eligible = false
		eligibility.Reason = ReasonCooldown
		return eligibility
	}

	if cycle.State == CycleStateCooling {
		cycle.State = CycleStateEligible
	}

	if cycle.Snapshot.State == SnapshotStateMissing {
		eligibility.Eligible = false
		eligibility.Reason = ReasonSnapshotMissing
		return eligibility
	}

	eligibility.Eligible = true
	eligibility.Reason = ReasonEligible
	return eligibility
}

func (s *SuccessWinbackEligibility) refreshCycleLocked(cycleID string) (ChurnCycle, bool) {
	cycle, ok := s.cycles[cycleID]
	if !ok {
		return ChurnCycle{}, false
	}
	updated := cycle
	s.evaluateCycleLocked(&updated, s.nowLocked())
	if updated != cycle {
		s.cycles[cycleID] = updated
		cycle = updated
	}
	return cycle, true
}

// MarkChurn opens a churn cycle and freezes the contract terms snapshot.
func (s *SuccessWinbackEligibility) MarkChurn(customerID string, terms *ContractTerms) (ChurnCycle, error) {
	if !validCustomerID(customerID) {
		return ChurnCycle{}, fmt.Errorf("%w: customerID is required", ErrInvalidCycle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, cycleID := range s.cyclesByCustomer[customerID] {
		cycle := s.cycles[cycleID]
		if cycle.State == CycleStateCooling || cycle.State == CycleStateEligible {
			return ChurnCycle{}, fmt.Errorf("%w: customer %q has open cycle %q", ErrCycleOpen, customerID, cycleID)
		}
	}

	now := s.nowLocked()
	cycleID := s.newCycleIDLocked()
	cycle := ChurnCycle{
		CycleID:    cycleID,
		CustomerID: customerID,
		ChurnedAt:  now,
		State:      CycleStateCooling,
	}

	if terms != nil {
		frozenTerms := *terms
		cycle.Snapshot = TermsSnapshot{
			State:         SnapshotStateFrozen,
			CapturedAt:    now,
			Terms:         frozenTerms,
			PolicyVersion: frozenTerms.PolicyVersion,
		}
	} else {
		cycle.Snapshot = TermsSnapshot{
			State:      SnapshotStateMissing,
			CapturedAt: now,
		}
	}

	s.cycles[cycleID] = cycle
	s.cycleOrder = append(s.cycleOrder, cycleID)
	s.cyclesByCustomer[customerID] = append(s.cyclesByCustomer[customerID], cycleID)
	return cycle, nil
}

// PublishPolicy records one commercial policy version.
func (s *SuccessWinbackEligibility) PublishPolicy(policy Policy) (Policy, error) {
	if policy.Version < 1 {
		return Policy{}, fmt.Errorf("%w: policy version must be at least 1, got %d", ErrInvalidPolicy, policy.Version)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := policyKey(policy)
	if _, exists := s.policies[key]; !exists {
		s.policyOrder = append(s.policyOrder, key)
	}
	stored := policy
	s.policies[key] = stored
	return stored, nil
}

// CheckCooldown reports whether the customer's churn cycle can be won back.
func (s *SuccessWinbackEligibility) CheckCooldown(customerID string) (Eligibility, error) {
	if !validCustomerID(customerID) {
		return Eligibility{}, fmt.Errorf("%w: customerID is required", ErrInvalidCycle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cycleIDs := s.cyclesByCustomer[customerID]
	if len(cycleIDs) == 0 {
		return Eligibility{}, fmt.Errorf("%w: customer %q", ErrCycleNotFound, customerID)
	}

	cycleID := cycleIDs[len(cycleIDs)-1]
	cycle, ok := s.cycles[cycleID]
	if !ok {
		return Eligibility{}, fmt.Errorf("%w: cycle %q", ErrCycleNotFound, cycleID)
	}
	eligibility := s.evaluateCycleLocked(&cycle, s.nowLocked())
	s.cycles[cycleID] = cycle
	return eligibility, nil
}

// QuoteFromSnapshot creates a winback quote from the frozen churn snapshot.
func (s *SuccessWinbackEligibility) QuoteFromSnapshot(cycleID string) (WinbackQuote, error) {
	if cycleID == "" {
		return WinbackQuote{}, fmt.Errorf("%w: cycleID is required", ErrInvalidCycle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cycle, ok := s.cycles[cycleID]
	if !ok {
		return WinbackQuote{}, fmt.Errorf("%w: cycle %q", ErrCycleNotFound, cycleID)
	}

	now := s.nowLocked()
	s.evaluateCycleLocked(&cycle, now)
	s.cycles[cycleID] = cycle

	if cycle.State == CycleStateWonBack || cycle.State == CycleStateAbandoned {
		return WinbackQuote{}, fmt.Errorf("%w: cycle %q is %s", ErrCycleClosed, cycleID, cycle.State)
	}

	cooldownEndsAt := cycle.ChurnedAt.Add(s.coolingDuration())
	if now.Before(cooldownEndsAt) {
		return WinbackQuote{}, fmt.Errorf("%w: cycle %q ends at %s", ErrCooldownActive, cycleID, cooldownEndsAt.Format(time.RFC3339))
	}

	if cycle.Snapshot.State != SnapshotStateFrozen {
		return WinbackQuote{}, fmt.Errorf("%w: cycle %q", ErrSnapshotMissing, cycleID)
	}

	quoteID := s.newQuoteIDLocked()
	quote := WinbackQuote{
		QuoteID:       quoteID,
		CycleID:       cycle.CycleID,
		CustomerID:    cycle.CustomerID,
		Terms:         cycle.Snapshot.Terms,
		SnapshotState: cycle.Snapshot.State,
		CreatedAt:     now,
		State:         QuoteStateDraft,
	}
	s.quotes[quoteID] = quote
	s.quoteOrder = append(s.quoteOrder, quoteID)
	s.latestQuoteByCycle[cycleID] = quoteID
	return quote, nil
}

// AcceptWinback accepts a quote, creates a contract and closes the cycle.
func (s *SuccessWinbackEligibility) AcceptWinback(quoteID string) (WinbackResult, error) {
	if quoteID == "" {
		return WinbackResult{}, fmt.Errorf("%w: quoteID is required", ErrInvalidCycle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	quote, ok := s.quotes[quoteID]
	if !ok {
		return WinbackResult{}, fmt.Errorf("%w: quote %q", ErrQuoteNotFound, quoteID)
	}

	cycle, ok := s.cycles[quote.CycleID]
	if !ok {
		return WinbackResult{}, fmt.Errorf("%w: cycle %q", ErrCycleNotFound, quote.CycleID)
	}

	now := s.nowLocked()
	s.evaluateCycleLocked(&cycle, now)

	if cycle.State == CycleStateWonBack || cycle.State == CycleStateAbandoned {
		return WinbackResult{}, fmt.Errorf("%w: cycle %q is %s", ErrCycleClosed, cycle.CycleID, cycle.State)
	}

	cooldownEndsAt := cycle.ChurnedAt.Add(s.coolingDuration())
	if now.Before(cooldownEndsAt) {
		return WinbackResult{}, fmt.Errorf("%w: cycle %q ends at %s", ErrCooldownActive, cycle.CycleID, cooldownEndsAt.Format(time.RFC3339))
	}

	if cycle.Snapshot.State != SnapshotStateFrozen {
		return WinbackResult{}, fmt.Errorf("%w: cycle %q", ErrSnapshotMissing, cycle.CycleID)
	}

	if quote.State != QuoteStateDraft {
		return WinbackResult{}, fmt.Errorf("%w: quote %q is %s", ErrQuoteClosed, quoteID, quote.State)
	}

	contractID := s.newContractIDLocked()
	contract := Contract{
		ContractID:      contractID,
		CustomerID:      cycle.CustomerID,
		Terms:           quote.Terms,
		EffectiveFrom:   now,
		PreviousCycleID: cycle.CycleID,
	}

	quote.State = QuoteStateAccepted
	cycle.State = CycleStateWonBack
	cycle.WonBackAt = now
	cycle.ClosedAt = now
	cycle.ContractID = contractID

	s.quotes[quoteID] = quote
	s.cycles[cycle.CycleID] = cycle
	s.contractsByCycle[cycle.CycleID] = contract
	s.acceptedQuoteByCycle[cycle.CycleID] = quoteID
	s.latestQuoteByCycle[cycle.CycleID] = quoteID

	return WinbackResult{Cycle: cycle, Quote: quote, Contract: contract}, nil
}

// RejectQuote rejects only the current quote and leaves the cycle open.
func (s *SuccessWinbackEligibility) RejectQuote(quoteID, reason string) (WinbackQuote, error) {
	if quoteID == "" {
		return WinbackQuote{}, fmt.Errorf("%w: quoteID is required", ErrInvalidCycle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	quote, ok := s.quotes[quoteID]
	if !ok {
		return WinbackQuote{}, fmt.Errorf("%w: quote %q", ErrQuoteNotFound, quoteID)
	}
	if quote.State != QuoteStateDraft {
		return WinbackQuote{}, fmt.Errorf("%w: quote %q is %s", ErrQuoteClosed, quoteID, quote.State)
	}

	quote.State = QuoteStateRejected
	quote.RejectionReason = reason
	s.quotes[quoteID] = quote
	return quote, nil
}

// CloseCycle abandons an open churn cycle.
func (s *SuccessWinbackEligibility) CloseCycle(cycleID, reason string) (ChurnCycle, error) {
	if cycleID == "" {
		return ChurnCycle{}, fmt.Errorf("%w: cycleID is required", ErrInvalidCycle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cycle, ok := s.cycles[cycleID]
	if !ok {
		return ChurnCycle{}, fmt.Errorf("%w: cycle %q", ErrCycleNotFound, cycleID)
	}
	if cycle.State == CycleStateWonBack || cycle.State == CycleStateAbandoned {
		return ChurnCycle{}, fmt.Errorf("%w: cycle %q is %s", ErrCycleClosed, cycleID, cycle.State)
	}

	cycle.State = CycleStateAbandoned
	cycle.ClosedAt = s.nowLocked()
	cycle.CloseReason = reason
	s.cycles[cycleID] = cycle
	return cycle, nil
}

// ExplainEligibility explains cooldown, snapshot state and reasons.
func (s *SuccessWinbackEligibility) ExplainEligibility(customerID string) (EligibilityExplanation, error) {
	if !validCustomerID(customerID) {
		return EligibilityExplanation{}, fmt.Errorf("%w: customerID is required", ErrInvalidCycle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cycleIDs := s.cyclesByCustomer[customerID]
	if len(cycleIDs) == 0 {
		return EligibilityExplanation{}, fmt.Errorf("%w: customer %q", ErrCycleNotFound, customerID)
	}

	explanation := EligibilityExplanation{
		CustomerID: customerID,
		Cycles:     make([]Eligibility, 0, len(cycleIDs)),
	}
	for _, cycleID := range cycleIDs {
		cycle, ok := s.cycles[cycleID]
		if !ok {
			return EligibilityExplanation{}, fmt.Errorf("%w: cycle %q", ErrCycleNotFound, cycleID)
		}
		view := s.evaluateCycleLocked(&cycle, s.nowLocked())
		s.cycles[cycleID] = cycle
		explanation.Cycles = append(explanation.Cycles, view)
		explanation.Reason = view.Reason
	}
	return explanation, nil
}

// CycleState returns a copy of one churn cycle.
func (s *SuccessWinbackEligibility) CycleState(cycleID string) (ChurnCycle, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refreshCycleLocked(cycleID)
}

// CyclesForCustomer returns the customer's churn cycles in creation order.
func (s *SuccessWinbackEligibility) CyclesForCustomer(customerID string) []ChurnCycle {
	s.mu.Lock()
	defer s.mu.Unlock()

	cycleIDs := s.cyclesByCustomer[customerID]
	cycles := make([]ChurnCycle, 0, len(cycleIDs))
	for _, cycleID := range cycleIDs {
		cycle, ok := s.refreshCycleLocked(cycleID)
		if ok {
			cycles = append(cycles, cycle)
		}
	}
	return cycles
}

// ContractFor returns the winback contract generated for a churn cycle.
func (s *SuccessWinbackEligibility) ContractFor(cycleID string) (Contract, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	contract, ok := s.contractsByCycle[cycleID]
	return contract, ok
}

// Snapshot serialises the winback desk for recovery.
func (s *SuccessWinbackEligibility) Snapshot() ([]byte, error) {
	s.mu.RLock()
	payload := snapshotPayload{
		Format:          snapshotFormat,
		Version:         snapshotVersion,
		Now:             s.clock,
		ClockConfigured: s.clockConfigured,
		NextCycleSeq:    s.nextCycleSeq,
		NextQuoteSeq:    s.nextQuoteSeq,
		NextContractSeq: s.nextContractSeq,
		Cycles:          make([]ChurnCycle, 0, len(s.cycleOrder)),
		Quotes:          make([]WinbackQuote, 0, len(s.quoteOrder)),
		Contracts:       make([]Contract, 0, len(s.cycleOrder)),
		Policies:        make([]Policy, 0, len(s.policyOrder)),
	}
	for _, cycleID := range s.cycleOrder {
		payload.Cycles = append(payload.Cycles, s.cycles[cycleID])
		if contract, ok := s.contractsByCycle[cycleID]; ok {
			payload.Contracts = append(payload.Contracts, contract)
		}
	}
	for _, quoteID := range s.quoteOrder {
		payload.Quotes = append(payload.Quotes, s.quotes[quoteID])
	}
	for _, policyKey := range s.policyOrder {
		payload.Policies = append(payload.Policies, s.policies[policyKey])
	}
	s.mu.RUnlock()

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal winback snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the winback desk content with a snapshot payload.
func (s *SuccessWinbackEligibility) Restore(data []byte) error {
	payload, err := decodeSnapshotPayload(data)
	if err != nil {
		return err
	}
	restored, err := buildRestoredState(payload)
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.clock = payload.Now
	s.clockConfigured = payload.ClockConfigured
	s.cycles = restored.cycles
	s.cycleOrder = restored.cycleOrder
	s.cyclesByCustomer = restored.cyclesByCustomer
	s.quotes = restored.quotes
	s.quoteOrder = restored.quoteOrder
	s.latestQuoteByCycle = restored.latestQuoteByCycle
	s.acceptedQuoteByCycle = restored.acceptedQuoteByCycle
	s.contractsByCycle = restored.contractsByCycle
	s.policies = restored.policies
	s.policyOrder = restored.policyOrder
	s.nextCycleSeq = restored.nextCycleSeq
	s.nextQuoteSeq = restored.nextQuoteSeq
	s.nextContractSeq = restored.nextContractSeq
	return nil
}

// ChurnCycleLedgerRow is one audit row for one churn cycle.
type ChurnCycleLedgerRow struct {
	CycleID               string    `json:"cycle_id"`
	CustomerID            string    `json:"customer_id"`
	ChurnedAt             time.Time `json:"churned_at"`
	CycleState            string    `json:"cycle_state"`
	StatusReason          string    `json:"status_reason"`
	SnapshotState         string    `json:"snapshot_state"`
	SnapshotPolicyVersion int       `json:"snapshot_policy_version"`
	SnapshotSegment       string    `json:"snapshot_segment"`
	SnapshotMonthlyPrice  int       `json:"snapshot_monthly_price"`
	SnapshotTermMonths    int       `json:"snapshot_term_months"`
	SnapshotDiscountPct   int       `json:"snapshot_discount_percent"`
	CooldownEndsAt        time.Time `json:"cooldown_ends_at"`
	QuoteID               string    `json:"quote_id"`
	QuoteIDs              []string  `json:"quote_ids"`
	QuoteState            string    `json:"quote_state"`
	QuotePolicyVersion    int       `json:"quote_policy_version"`
	QuoteSegment          string    `json:"quote_segment"`
	QuoteMonthlyPrice     int       `json:"quote_monthly_price"`
	QuoteTermMonths       int       `json:"quote_term_months"`
	QuoteDiscountPct      int       `json:"quote_discount_percent"`
	WinbackResult         string    `json:"winback_result"`
	ContractID            string    `json:"contract_id"`
	ContractEffectiveAt   time.Time `json:"contract_effective_at"`
	CloseReason           string    `json:"close_reason"`
}

// Ledger returns exactly one row per churn cycle in registration order.
func (s *SuccessWinbackEligibility) Ledger() []ChurnCycleLedgerRow {
	s.mu.Lock()
	defer s.mu.Unlock()

	rows := make([]ChurnCycleLedgerRow, 0, len(s.cycleOrder))
	for _, cycleID := range s.cycleOrder {
		cycle, ok := s.refreshCycleLocked(cycleID)
		if !ok {
			continue
		}
		rows = append(rows, s.ledgerRowLocked(cycle))
	}
	return rows
}

// LedgerCSV renders the cycle ledger as one CSV row per churn cycle.
func (s *SuccessWinbackEligibility) LedgerCSV() ([]byte, error) {
	rows := s.Ledger()
	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)
	header := []string{
		"cycle_id", "customer_id", "churned_at", "cycle_state",
		"status_reason", "snapshot_state", "snapshot_policy_version", "snapshot_segment",
		"snapshot_monthly_price", "snapshot_term_months", "snapshot_discount_percent",
		"cooldown_ends_at", "quote_id", "quote_ids", "quote_state",
		"quote_policy_version", "quote_segment", "quote_monthly_price",
		"quote_term_months", "quote_discount_percent",
		"winback_result", "contract_id", "contract_effective_at", "close_reason",
	}
	if err := writer.Write(header); err != nil {
		return nil, fmt.Errorf("write ledger header: %w", err)
	}
	for _, row := range rows {
		record := []string{
			row.CycleID, row.CustomerID, formatLedgerTime(row.ChurnedAt), row.CycleState,
			row.StatusReason, row.SnapshotState, strconv.Itoa(row.SnapshotPolicyVersion), row.SnapshotSegment,
			strconv.Itoa(row.SnapshotMonthlyPrice), strconv.Itoa(row.SnapshotTermMonths),
			strconv.Itoa(row.SnapshotDiscountPct), formatLedgerTime(row.CooldownEndsAt),
			row.QuoteID, strings.Join(row.QuoteIDs, "|"), row.QuoteState,
			strconv.Itoa(row.QuotePolicyVersion), row.QuoteSegment,
			strconv.Itoa(row.QuoteMonthlyPrice), strconv.Itoa(row.QuoteTermMonths),
			strconv.Itoa(row.QuoteDiscountPct), row.WinbackResult, row.ContractID,
			formatLedgerTime(row.ContractEffectiveAt), row.CloseReason,
		}
		if err := writer.Write(record); err != nil {
			return nil, fmt.Errorf("write ledger row %q: %w", row.CycleID, err)
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, fmt.Errorf("flush ledger CSV: %w", err)
	}
	return buffer.Bytes(), nil
}

func (s *SuccessWinbackEligibility) ledgerRowLocked(cycle ChurnCycle) ChurnCycleLedgerRow {
	view := s.evaluateCycleLocked(&cycle, s.nowLocked())
	row := ChurnCycleLedgerRow{
		CycleID:               cycle.CycleID,
		CustomerID:            cycle.CustomerID,
		ChurnedAt:             cycle.ChurnedAt,
		CycleState:            cycle.State,
		StatusReason:          view.Reason,
		SnapshotState:         cycle.Snapshot.State,
		SnapshotPolicyVersion: cycle.Snapshot.PolicyVersion,
		SnapshotSegment:       cycle.Snapshot.Terms.Segment,
		SnapshotMonthlyPrice:  cycle.Snapshot.Terms.MonthlyPrice,
		SnapshotTermMonths:    cycle.Snapshot.Terms.TermMonths,
		SnapshotDiscountPct:   cycle.Snapshot.Terms.DiscountPercent,
		CooldownEndsAt:        cycle.ChurnedAt.Add(s.coolingDuration()),
		CloseReason:           cycle.CloseReason,
		QuoteIDs:              make([]string, 0),
	}

	for _, quoteID := range s.quoteOrder {
		quote := s.quotes[quoteID]
		if quote.CycleID == cycle.CycleID {
			row.QuoteIDs = append(row.QuoteIDs, quoteID)
		}
	}

	quoteID := s.acceptedQuoteByCycle[cycle.CycleID]
	if quoteID == "" {
		for index := len(s.quoteOrder) - 1; index >= 0; index-- {
			candidate := s.quotes[s.quoteOrder[index]]
			if candidate.CycleID == cycle.CycleID && candidate.State == QuoteStateDraft {
				quoteID = candidate.QuoteID
				break
			}
		}
	}
	if quoteID == "" {
		quoteID = s.latestQuoteByCycle[cycle.CycleID]
	}
	if quote, ok := s.quotes[quoteID]; ok && quote.CycleID == cycle.CycleID {
		row.QuoteID = quote.QuoteID
		row.QuoteState = quote.State
		row.QuotePolicyVersion = quote.Terms.PolicyVersion
		row.QuoteSegment = quote.Terms.Segment
		row.QuoteMonthlyPrice = quote.Terms.MonthlyPrice
		row.QuoteTermMonths = quote.Terms.TermMonths
		row.QuoteDiscountPct = quote.Terms.DiscountPercent
	}

	if contract, ok := s.contractsByCycle[cycle.CycleID]; ok {
		row.ContractID = contract.ContractID
		row.ContractEffectiveAt = contract.EffectiveFrom
	}

	switch cycle.State {
	case CycleStateWonBack:
		row.WinbackResult = CycleStateWonBack
	case CycleStateAbandoned:
		row.WinbackResult = CycleStateAbandoned
	default:
		switch view.Reason {
		case ReasonCooldown:
			row.WinbackResult = "in_cooldown"
		case ReasonSnapshotMissing:
			row.WinbackResult = "blocked_snapshot_missing"
		default:
			row.WinbackResult = "eligible_pending"
		}
	}
	return row
}

func formatLedgerTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

type snapshotPayload struct {
	Format          string         `json:"format"`
	Version         int            `json:"version"`
	Now             time.Time      `json:"now"`
	ClockConfigured bool           `json:"clock_configured"`
	NextCycleSeq    uint64         `json:"next_cycle_seq"`
	NextQuoteSeq    uint64         `json:"next_quote_seq"`
	NextContractSeq uint64         `json:"next_contract_seq"`
	Cycles          []ChurnCycle   `json:"cycles"`
	Quotes          []WinbackQuote `json:"quotes"`
	Contracts       []Contract     `json:"contracts"`
	Policies        []Policy       `json:"policies"`
}

type restoredSnapshot struct {
	cycles               map[string]ChurnCycle
	cycleOrder           []string
	cyclesByCustomer     map[string][]string
	quotes               map[string]WinbackQuote
	quoteOrder           []string
	latestQuoteByCycle   map[string]string
	acceptedQuoteByCycle map[string]string
	contractsByCycle     map[string]Contract
	policies             map[string]Policy
	policyOrder          []string
	nextCycleSeq         uint64
	nextQuoteSeq         uint64
	nextContractSeq      uint64
}

func badSnapshot(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrBadSnapshot, fmt.Sprintf(format, args...))
}

func decodeSnapshotPayload(data []byte) (snapshotPayload, error) {
	var payload snapshotPayload
	if len(data) == 0 {
		return payload, badSnapshot("empty payload")
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return payload, fmt.Errorf("%w: cannot decode snapshot: %v", ErrBadSnapshot, err)
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return payload, badSnapshot("unsupported snapshot format or version")
	}
	if err := validateSnapshotPayload(&payload); err != nil {
		return payload, err
	}
	return payload, nil
}

func validateSnapshotPayload(payload *snapshotPayload) error {
	cycleIDs := make(map[string]struct{}, len(payload.Cycles))
	for index := range payload.Cycles {
		cycle := &payload.Cycles[index]
		if cycle.CycleID == "" || cycle.CustomerID == "" {
			return badSnapshot("cycle %d has empty identity", index)
		}
		if _, exists := cycleIDs[cycle.CycleID]; exists {
			return badSnapshot("duplicate cycle id %q", cycle.CycleID)
		}
		cycleIDs[cycle.CycleID] = struct{}{}
		if cycle.ChurnedAt.IsZero() {
			return badSnapshot("cycle %q has zero churn time", cycle.CycleID)
		}
		switch cycle.State {
		case CycleStateCooling, CycleStateEligible, CycleStateWonBack, CycleStateAbandoned:
		default:
			return badSnapshot("cycle %q has invalid state %q", cycle.CycleID, cycle.State)
		}
		if cycle.Snapshot.State != SnapshotStateFrozen && cycle.Snapshot.State != SnapshotStateMissing {
			return badSnapshot("cycle %q has invalid snapshot state %q", cycle.CycleID, cycle.Snapshot.State)
		}
		if cycle.Snapshot.State == SnapshotStateFrozen && cycle.Snapshot.CapturedAt.IsZero() {
			return badSnapshot("frozen cycle %q has zero captured time", cycle.CycleID)
		}
	}

	quoteIDs := make(map[string]struct{}, len(payload.Quotes))
	for index := range payload.Quotes {
		quote := &payload.Quotes[index]
		if quote.QuoteID == "" || quote.CycleID == "" {
			return badSnapshot("quote %d has empty identity", index)
		}
		if _, exists := quoteIDs[quote.QuoteID]; exists {
			return badSnapshot("duplicate quote id %q", quote.QuoteID)
		}
		quoteIDs[quote.QuoteID] = struct{}{}
		if _, ok := cycleIDs[quote.CycleID]; !ok {
			return badSnapshot("quote %q references unknown cycle %q", quote.QuoteID, quote.CycleID)
		}
		if quote.CreatedAt.IsZero() {
			return badSnapshot("quote %q has zero creation time", quote.QuoteID)
		}
		switch quote.State {
		case QuoteStateDraft, QuoteStateAccepted, QuoteStateRejected:
		default:
			return badSnapshot("quote %q has invalid state %q", quote.QuoteID, quote.State)
		}
	}

	contractCycleIDs := make(map[string]struct{}, len(payload.Contracts))
	contractIDs := make(map[string]struct{}, len(payload.Contracts))
	for index := range payload.Contracts {
		contract := &payload.Contracts[index]
		if contract.ContractID == "" || contract.PreviousCycleID == "" {
			return badSnapshot("contract %d has empty identity", index)
		}
		if _, exists := contractIDs[contract.ContractID]; exists {
			return badSnapshot("duplicate contract id %q", contract.ContractID)
		}
		contractIDs[contract.ContractID] = struct{}{}
		if _, exists := contractCycleIDs[contract.PreviousCycleID]; exists {
			return badSnapshot("cycle %q has multiple contracts", contract.PreviousCycleID)
		}
		contractCycleIDs[contract.PreviousCycleID] = struct{}{}

		cycle, ok := findSnapshotCycle(payload.Cycles, contract.PreviousCycleID)
		if !ok {
			return badSnapshot("contract %q references unknown cycle %q", contract.ContractID, contract.PreviousCycleID)
		}
		if contract.CustomerID != cycle.CustomerID {
			return badSnapshot("contract %q customer does not match cycle %q", contract.ContractID, cycle.CycleID)
		}
		if contract.EffectiveFrom.IsZero() {
			return badSnapshot("contract %q has zero effective time", contract.ContractID)
		}
		if cycle.State != CycleStateWonBack || cycle.ContractID != contract.ContractID {
			return badSnapshot("contract %q is not linked to a won-back cycle", contract.ContractID)
		}
	}

	for _, cycle := range payload.Cycles {
		if cycle.State == CycleStateWonBack {
			if cycle.ContractID == "" {
				return badSnapshot("won-back cycle %q has no contract id", cycle.CycleID)
			}
			if _, ok := contractCycleIDs[cycle.CycleID]; !ok {
				return badSnapshot("won-back cycle %q has no contract payload", cycle.CycleID)
			}
		}
	}

	policyKeys := make(map[string]struct{}, len(payload.Policies))
	for _, policy := range payload.Policies {
		if policy.Version < 1 {
			return badSnapshot("policy %q has invalid version %d", policy.ID, policy.Version)
		}
		key := policyKey(policy)
		if _, exists := policyKeys[key]; exists {
			return badSnapshot("duplicate policy %q", key)
		}
		policyKeys[key] = struct{}{}
	}
	return nil
}

func findSnapshotCycle(cycles []ChurnCycle, cycleID string) (ChurnCycle, bool) {
	for _, cycle := range cycles {
		if cycle.CycleID == cycleID {
			return cycle, true
		}
	}
	return ChurnCycle{}, false
}

func buildRestoredState(payload snapshotPayload) (restoredSnapshot, error) {
	state := restoredSnapshot{
		cycles:               make(map[string]ChurnCycle, len(payload.Cycles)),
		cycleOrder:           make([]string, 0, len(payload.Cycles)),
		cyclesByCustomer:     make(map[string][]string),
		quotes:               make(map[string]WinbackQuote, len(payload.Quotes)),
		quoteOrder:           make([]string, 0, len(payload.Quotes)),
		latestQuoteByCycle:   make(map[string]string),
		acceptedQuoteByCycle: make(map[string]string),
		contractsByCycle:     make(map[string]Contract, len(payload.Contracts)),
		policies:             make(map[string]Policy, len(payload.Policies)),
		policyOrder:          make([]string, 0, len(payload.Policies)),
		nextCycleSeq:         payload.NextCycleSeq,
		nextQuoteSeq:         payload.NextQuoteSeq,
		nextContractSeq:      payload.NextContractSeq,
	}

	for _, cycle := range payload.Cycles {
		state.cycles[cycle.CycleID] = cycle
		state.cycleOrder = append(state.cycleOrder, cycle.CycleID)
		state.cyclesByCustomer[cycle.CustomerID] = append(state.cyclesByCustomer[cycle.CustomerID], cycle.CycleID)
		state.nextCycleSeq = maxUint64(state.nextCycleSeq, numericIDSuffix(cycle.CycleID))
	}
	for _, quote := range payload.Quotes {
		state.quotes[quote.QuoteID] = quote
		state.quoteOrder = append(state.quoteOrder, quote.QuoteID)
		state.latestQuoteByCycle[quote.CycleID] = quote.QuoteID
		if quote.State == QuoteStateAccepted {
			state.acceptedQuoteByCycle[quote.CycleID] = quote.QuoteID
		}
		state.nextQuoteSeq = maxUint64(state.nextQuoteSeq, numericIDSuffix(quote.QuoteID))
	}
	for _, contract := range payload.Contracts {
		state.contractsByCycle[contract.PreviousCycleID] = contract
		state.nextContractSeq = maxUint64(state.nextContractSeq, numericIDSuffix(contract.ContractID))
	}
	for _, policy := range payload.Policies {
		key := policyKey(policy)
		state.policies[key] = policy
		state.policyOrder = append(state.policyOrder, key)
	}
	return state, nil
}

func numericIDSuffix(id string) uint64 {
	separator := strings.LastIndex(id, "-")
	if separator < 0 || separator == len(id)-1 {
		return 0
	}
	var value uint64
	for _, char := range id[separator+1:] {
		if char < '0' || char > '9' {
			return 0
		}
		value = value*10 + uint64(char-'0')
	}
	return value
}

func maxUint64(left, right uint64) uint64 {
	if left > right {
		return left
	}
	return right
}
