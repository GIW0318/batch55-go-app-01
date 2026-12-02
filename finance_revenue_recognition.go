package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

var (
	ErrInvalidContract        = errors.New("invalid contract")
	ErrContractExists         = errors.New("contract already exists")
	ErrContractNotFound       = errors.New("contract not found")
	ErrInvalidObligation      = errors.New("invalid performance obligation")
	ErrObligationExists       = errors.New("performance obligation already exists")
	ErrObligationNotFound     = errors.New("performance obligation not found")
	ErrInvalidAmount          = errors.New("invalid amount")
	ErrInvalidPeriod          = errors.New("invalid accounting period")
	ErrPeriodClosed           = errors.New("accounting period closed")
	ErrPlanNotFound           = errors.New("allocation plan not found")
	ErrPlanExists             = errors.New("allocation plan already exists")
	ErrPlanNotDraft           = errors.New("allocation plan is not a draft")
	ErrPlanState              = errors.New("allocation plan state does not allow this operation")
	ErrNoActivePlan           = errors.New("no active allocation plan")
	ErrNoOpenObligation       = errors.New("no obligation with an open balance")
	ErrAlreadyRecognized      = errors.New("obligation already recognized in period")
	ErrOverRecognize          = errors.New("amount exceeds the unconfirmed allocation")
	ErrContractBelowConfirmed = errors.New("contract total is below confirmed revenue")
	ErrAdjustmentExists       = errors.New("adjustment note already exists")
	ErrAdjustmentNotFound     = errors.New("adjustment note not found")
	ErrAdjustmentState        = errors.New("adjustment note state does not allow this operation")
)

// ContractStateRegistered marks a contract that has been registered.
const ContractStateRegistered = "registered"

// Performance obligation states.
const (
	ObligationStateNotStarted = "not_started"
	ObligationStateInProgress = "in_progress"
	ObligationStateFulfilled  = "fulfilled"
	ObligationStateRecognized = "recognized"
)

// Allocation plan states.
const (
	PlanStateDraft      = "draft"
	PlanStateActive     = "active"
	PlanStateSuperseded = "superseded"
)

// Adjustment note states.
const (
	AdjustmentStatePending  = "pending"
	AdjustmentStateApproved = "approved"
	AdjustmentStatePosted   = "posted"
)

// Contract is one customer contract with a total transaction price.
type Contract struct {
	ID    string
	Total int64
	State string
}

// Obligation is one performance obligation inside a contract.
type Obligation struct {
	ID              string
	ContractID      string
	StandalonePrice int64
	State           string
	Progress        int
	Confirmed       int64
}

// Allocation is the amount assigned to one obligation in a plan version.
type Allocation struct {
	ObligationID string
	Amount       int64
}

// AllocationPlan is one frozen allocation of a contract.
type AllocationPlan struct {
	ContractID  string
	Version     int
	Total       int64
	Allocations []Allocation
	State       string
}

// RecognitionRecord is one posted revenue recognition entry.
type RecognitionRecord struct {
	ID           string
	ContractID   string
	ObligationID string
	Period       string
	Amount       int64
	PlanVersion  int
}

// AdjustmentNote is one correction request against posted revenue.
type AdjustmentNote struct {
	ID           string
	ContractID   string
	ObligationID string
	Period       string
	Amount       int64
	State        string
}

// FinanceRevenueRecognition owns contracts, plans, recognition and adjustments.
//
// A single mutex serializes every ledger operation for every contract, so
// recognition, contract changes and adjustment posting are applied in one
// deterministic version order and period exports never observe a half-updated
// ledger. Plan versions are immutable once created: a contract change appends
// a new active version and only flips the previous version to superseded.
type FinanceRevenueRecognition struct {
	mu sync.Mutex

	contracts      map[string]*Contract
	obligations    map[string]*Obligation
	contractOblIDs map[string][]string
	plans          map[string]map[int]*AllocationPlan
	activeVersion  map[string]int
	periodClosed   map[string]bool

	records         []RecognitionRecord
	recognitionKeys map[string]struct{}
	adjustments     map[string]*AdjustmentNote

	recordSeq int64
}

// NewFinanceRevenueRecognition builds an empty revenue recognition ledger.
func NewFinanceRevenueRecognition() *FinanceRevenueRecognition {
	return &FinanceRevenueRecognition{
		contracts:       map[string]*Contract{},
		obligations:     map[string]*Obligation{},
		contractOblIDs:  map[string][]string{},
		plans:           map[string]map[int]*AllocationPlan{},
		activeVersion:   map[string]int{},
		periodClosed:    map[string]bool{},
		recognitionKeys: map[string]struct{}{},
		adjustments:     map[string]*AdjustmentNote{},
	}
}

// RegisterContract registers one contract with its total transaction price.
// A blank identifier is invalid, a non-positive total is an invalid amount and
// a repeated identifier already exists.
func (f *FinanceRevenueRecognition) RegisterContract(contractID string, total int64) (Contract, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if strings.TrimSpace(contractID) == "" {
		return Contract{}, ErrInvalidContract
	}
	if total <= 0 {
		return Contract{}, ErrInvalidAmount
	}
	if _, exists := f.contracts[contractID]; exists {
		return Contract{}, ErrContractExists
	}

	contract := &Contract{ID: contractID, Total: total, State: ContractStateRegistered}
	f.contracts[contractID] = contract
	f.contractOblIDs[contractID] = []string{}
	f.plans[contractID] = map[int]*AllocationPlan{}
	return *contract, nil
}

// Contract returns one registered contract.
func (f *FinanceRevenueRecognition) Contract(contractID string) (Contract, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	contract, ok := f.contracts[contractID]
	if !ok {
		return Contract{}, false
	}
	return *contract, true
}

// AddObligation adds one performance obligation to a registered contract.
// Obligation identifiers are globally unique because recognition addresses an
// obligation by its identifier alone.
func (f *FinanceRevenueRecognition) AddObligation(contractID, obligationID string, standalonePrice int64) (Obligation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.contracts[contractID]; !ok {
		return Obligation{}, ErrContractNotFound
	}
	if strings.TrimSpace(obligationID) == "" {
		return Obligation{}, ErrInvalidObligation
	}
	if standalonePrice <= 0 {
		return Obligation{}, ErrInvalidAmount
	}
	if _, exists := f.obligations[obligationID]; exists {
		return Obligation{}, ErrObligationExists
	}

	obligation := &Obligation{
		ID:              obligationID,
		ContractID:      contractID,
		StandalonePrice: standalonePrice,
		State:           ObligationStateNotStarted,
		Progress:        0,
		Confirmed:       0,
	}
	f.obligations[obligationID] = obligation
	f.contractOblIDs[contractID] = append(f.contractOblIDs[contractID], obligationID)
	return *obligation, nil
}

// Obligation returns one performance obligation.
func (f *FinanceRevenueRecognition) Obligation(obligationID string) (Obligation, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	obligation, ok := f.obligations[obligationID]
	if !ok {
		return Obligation{}, false
	}
	return *obligation, true
}

// GeneratePlan creates the first allocation plan (version 1, draft) from the
// standalone prices of the obligations currently attached to the contract.
// A second generation is rejected; later re-allocations go through
// ChangeContract which appends a new version.
func (f *FinanceRevenueRecognition) GeneratePlan(contractID string) (AllocationPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	contract, ok := f.contracts[contractID]
	if !ok {
		return AllocationPlan{}, ErrContractNotFound
	}
	if len(f.plans[contractID]) > 0 {
		return AllocationPlan{}, ErrPlanExists
	}
	obligations, err := f.obligationsForContractLocked(contractID)
	if err != nil {
		return AllocationPlan{}, err
	}

	plan := &AllocationPlan{
		ContractID:  contractID,
		Version:     1,
		Total:       contract.Total,
		Allocations: allocateByStandalonePrice(contract.Total, obligations),
		State:       PlanStateDraft,
	}
	f.plans[contractID][plan.Version] = plan
	return clonePlan(plan), nil
}

// ActivatePlan activates the draft plan of a contract. The first activation
// makes version 1 active; activating again (no draft remains) is a state
// error. A contract with no plan version has nothing to activate.
func (f *FinanceRevenueRecognition) ActivatePlan(contractID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.contracts[contractID]; !ok {
		return ErrContractNotFound
	}
	planVersions := f.plans[contractID]
	if len(planVersions) == 0 {
		return ErrPlanNotFound
	}

	var draft *AllocationPlan
	for version, plan := range planVersions {
		if plan.State == PlanStateDraft && (draft == nil || version > draft.Version) {
			draft = plan
		}
	}
	if draft == nil {
		return ErrPlanState
	}

	for _, plan := range planVersions {
		if plan.State == PlanStateActive {
			plan.State = PlanStateSuperseded
		}
	}
	draft.State = PlanStateActive
	f.activeVersion[contractID] = draft.Version
	return nil
}

// ActivePlan returns the active allocation plan of a contract.
func (f *FinanceRevenueRecognition) ActivePlan(contractID string) (AllocationPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	plan, err := f.activePlanLocked(contractID)
	if err != nil {
		return AllocationPlan{}, err
	}
	return clonePlan(plan), nil
}

// Plan returns one immutable allocation plan version.
func (f *FinanceRevenueRecognition) Plan(contractID string, version int) (AllocationPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.contracts[contractID]; !ok {
		return AllocationPlan{}, ErrContractNotFound
	}
	plan, ok := f.plans[contractID][version]
	if !ok {
		return AllocationPlan{}, ErrPlanNotFound
	}
	return clonePlan(plan), nil
}

// PlanVersions lists plan versions of a contract in ascending order.
func (f *FinanceRevenueRecognition) PlanVersions(contractID string) []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	versions := make([]int, 0, len(f.plans[contractID]))
	for version := range f.plans[contractID] {
		versions = append(versions, version)
	}
	sort.Ints(versions)
	return versions
}

// RegisterProgress records the latest fulfilment progress of one obligation.
// Progress is an operational estimate only: it updates the progress value and
// the derived fulfilment state and never creates a recognition record or
// touches confirmed revenue. A later lower percentage replaces the previous
// value (last write wins, so progress may roll back); confirmed revenue can
// never roll back through this path. Once revenue fully covers the active
// allocation the obligation stays in the recognized state, which takes
// precedence over the progress-derived state.
func (f *FinanceRevenueRecognition) RegisterProgress(obligationID string, percent int) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	obligation, ok := f.obligations[obligationID]
	if !ok {
		return ErrObligationNotFound
	}
	if percent < 0 || percent > 100 {
		return ErrInvalidObligation
	}

	obligation.Progress = percent
	allocation := int64(0)
	if plan, err := f.activePlanLocked(obligation.ContractID); err == nil {
		if amount, found := allocationAmount(plan, obligationID); found {
			allocation = amount
		}
	}

	switch {
	case allocation > 0 && obligation.Confirmed >= allocation:
		obligation.State = ObligationStateRecognized
	case percent >= 100:
		obligation.State = ObligationStateFulfilled
	case percent > 0:
		obligation.State = ObligationStateInProgress
	default:
		obligation.State = ObligationStateNotStarted
	}
	return nil
}

// Recognize posts revenue for one obligation and period against the active
// plan. The period must be open, the amount positive, the obligation must not
// already have a plain recognition entry for that period and the amount must
// not exceed the obligation's remaining allocation.
func (f *FinanceRevenueRecognition) Recognize(obligationID, period string, amount int64) (RecognitionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	obligation, ok := f.obligations[obligationID]
	if !ok {
		return RecognitionRecord{}, ErrObligationNotFound
	}
	plan, err := f.activePlanLocked(obligation.ContractID)
	if err != nil {
		return RecognitionRecord{}, err
	}
	if strings.TrimSpace(period) == "" {
		return RecognitionRecord{}, ErrInvalidPeriod
	}
	if amount <= 0 {
		return RecognitionRecord{}, ErrInvalidAmount
	}
	if f.periodClosed[period] {
		return RecognitionRecord{}, ErrPeriodClosed
	}

	recognitionKey := obligationID + "\x00" + period
	if _, duplicated := f.recognitionKeys[recognitionKey]; duplicated {
		return RecognitionRecord{}, ErrAlreadyRecognized
	}

	allocation, found := allocationAmount(plan, obligationID)
	if !found {
		allocation = 0
	}
	if amount > allocation-obligation.Confirmed {
		return RecognitionRecord{}, ErrOverRecognize
	}

	f.recordSeq++
	record := RecognitionRecord{
		ID:           fmt.Sprintf("REC-%06d", f.recordSeq),
		ContractID:   obligation.ContractID,
		ObligationID: obligationID,
		Period:       period,
		Amount:       amount,
		PlanVersion:  plan.Version,
	}
	f.records = append(f.records, record)
	f.recognitionKeys[recognitionKey] = struct{}{}

	obligation.Confirmed += amount
	f.refreshObligationStateLocked(obligation, allocation)
	return record, nil
}

// Confirmed returns the confirmed revenue of one obligation, including posted
// adjustment amounts.
func (f *FinanceRevenueRecognition) Confirmed(obligationID string) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	obligation, ok := f.obligations[obligationID]
	if !ok {
		return 0
	}
	return obligation.Confirmed
}

// ChangeContract applies a price delta to a contract and appends a new active
// plan version.
//
// Deterministic ordering of the recomputation (the mixed add/reduce case is
// handled by netting the change before any allocation):
//  1. Validate the contract, its active plan and the solvency floor: the new
//     total must not be below the sum of confirmed amounts.
//  2. Freeze the confirmed vector and the previous immutable plan (which
//     holds the frozen unconfirmed snapshot). Confirmed amounts never enter
//     the recomputation.
//  3. Compute the single reallocatable open pool
//     P = newTotal - sum(confirmed) = sum(frozen open balances) + delta.
//  4. Split P in one pass across every obligation currently attached to the
//     contract by standalone-price ratio, using the same tail rule as the
//     first plan (whole rounding tail to the largest price, tie by smallest
//     identifier). Newly added obligations participate with their price; a
//     negative delta shrinks the same pool rather than being split into a
//     separate side.
//  5. Assemble each new allocation as frozen confirmed plus its open share.
//     The totals therefore always equal the new contract total with no drift.
//
// The new version is active immediately; the previous version becomes
// superseded and remains queryable with its original allocations.
func (f *FinanceRevenueRecognition) ChangeContract(contractID string, delta int64) (AllocationPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	contract, ok := f.contracts[contractID]
	if !ok {
		return AllocationPlan{}, ErrContractNotFound
	}
	currentPlan, err := f.activePlanLocked(contractID)
	if err != nil {
		return AllocationPlan{}, err
	}
	obligations, err := f.obligationsForContractLocked(contractID)
	if err != nil {
		return AllocationPlan{}, err
	}

	var confirmedTotal int64
	for _, obligation := range obligations {
		confirmedTotal += obligation.Confirmed
	}

	newTotal := contract.Total + delta
	if newTotal < confirmedTotal {
		return AllocationPlan{}, ErrContractBelowConfirmed
	}

	openPool := newTotal - confirmedTotal
	openShares := allocateByStandalonePrice(openPool, obligations)
	openShareByID := make(map[string]int64, len(openShares))
	for _, share := range openShares {
		openShareByID[share.ObligationID] = share.Amount
	}

	nextVersion := 1
	for version := range f.plans[contractID] {
		if version >= nextVersion {
			nextVersion = version + 1
		}
	}

	allocations := make([]Allocation, 0, len(obligations))
	for _, obligation := range obligations {
		allocations = append(allocations, Allocation{
			ObligationID: obligation.ID,
			Amount:       obligation.Confirmed + openShareByID[obligation.ID],
		})
	}

	plan := &AllocationPlan{
		ContractID:  contractID,
		Version:     nextVersion,
		Total:       newTotal,
		Allocations: allocations,
		State:       PlanStateActive,
	}

	currentPlan.State = PlanStateSuperseded
	f.plans[contractID][nextVersion] = plan
	f.activeVersion[contractID] = nextVersion
	contract.Total = newTotal

	return clonePlan(plan), nil
}

// OpenPeriod marks one accounting period as open. Periods default to open.
func (f *FinanceRevenueRecognition) OpenPeriod(period string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.periodClosed[period] = false
	return nil
}

// ClosePeriod marks one accounting period as closed. Closed periods reject
// new recognition and new adjustment submissions.
func (f *FinanceRevenueRecognition) ClosePeriod(period string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.periodClosed[period] = true
	return nil
}

// SubmitAdjustment registers one correction note in pending state. It validates
// the contract, the obligation (including contract membership) and that the
// adjustment period is open; a repeated note identifier is rejected.
func (f *FinanceRevenueRecognition) SubmitAdjustment(note AdjustmentNote) (AdjustmentNote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, ok := f.contracts[note.ContractID]; !ok {
		return AdjustmentNote{}, ErrContractNotFound
	}
	obligation, ok := f.obligations[note.ObligationID]
	if !ok || obligation.ContractID != note.ContractID {
		return AdjustmentNote{}, ErrObligationNotFound
	}
	if strings.TrimSpace(note.Period) == "" {
		return AdjustmentNote{}, ErrInvalidPeriod
	}
	if f.periodClosed[note.Period] {
		return AdjustmentNote{}, ErrPeriodClosed
	}
	if _, exists := f.adjustments[note.ID]; exists {
		return AdjustmentNote{}, ErrAdjustmentExists
	}

	stored := note
	stored.State = AdjustmentStatePending
	f.adjustments[note.ID] = &stored
	return stored, nil
}

// ApproveAdjustment approves one pending adjustment note.
func (f *FinanceRevenueRecognition) ApproveAdjustment(noteID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	note, ok := f.adjustments[noteID]
	if !ok {
		return ErrAdjustmentNotFound
	}
	if note.State != AdjustmentStatePending {
		return ErrAdjustmentState
	}
	note.State = AdjustmentStateApproved
	return nil
}

// PostAdjustment posts one approved adjustment as a brand new recognition
// record in the adjustment period. The original recognition records are never
// rewritten; the signed adjustment amount is added to the obligation's
// confirmed total.
func (f *FinanceRevenueRecognition) PostAdjustment(noteID string) (RecognitionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	note, ok := f.adjustments[noteID]
	if !ok {
		return RecognitionRecord{}, ErrAdjustmentNotFound
	}
	if note.State != AdjustmentStateApproved {
		return RecognitionRecord{}, ErrAdjustmentState
	}
	obligation, ok := f.obligations[note.ObligationID]
	if !ok || obligation.ContractID != note.ContractID {
		return RecognitionRecord{}, ErrObligationNotFound
	}

	planVersion := 0
	allocation := int64(0)
	if plan, err := f.activePlanLocked(note.ContractID); err == nil {
		planVersion = plan.Version
		if amount, found := allocationAmount(plan, note.ObligationID); found {
			allocation = amount
		}
	}

	f.recordSeq++
	record := RecognitionRecord{
		ID:           fmt.Sprintf("REC-%06d", f.recordSeq),
		ContractID:   note.ContractID,
		ObligationID: note.ObligationID,
		Period:       note.Period,
		Amount:       note.Amount,
		PlanVersion:  planVersion,
	}
	f.records = append(f.records, record)

	obligation.Confirmed += note.Amount
	f.refreshObligationStateLocked(obligation, allocation)

	note.State = AdjustmentStatePosted
	return record, nil
}

// Adjustment returns one adjustment note.
func (f *FinanceRevenueRecognition) Adjustment(noteID string) (AdjustmentNote, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	note, ok := f.adjustments[noteID]
	if !ok {
		return AdjustmentNote{}, false
	}
	return *note, true
}

// RecordsForPeriod lists recognition records of one period sorted stably by
// obligation identifier. Equal identifiers keep append order, so an original
// recognition and a later adjustment for the same obligation and period both
// remain visible in audit order. An empty period returns an empty list.
func (f *FinanceRevenueRecognition) RecordsForPeriod(period string) []RecognitionRecord {
	f.mu.Lock()
	defer f.mu.Unlock()

	records := make([]RecognitionRecord, 0)
	for _, record := range f.records {
		if record.Period == period {
			records = append(records, record)
		}
	}
	sort.SliceStable(records, func(i, j int) bool {
		return records[i].ObligationID < records[j].ObligationID
	})
	return records
}

// obligationsForContractLocked returns the contract obligations in their
// registration order. The caller must hold f.mu.
func (f *FinanceRevenueRecognition) obligationsForContractLocked(contractID string) ([]*Obligation, error) {
	obligationIDs := f.contractOblIDs[contractID]
	obligations := make([]*Obligation, 0, len(obligationIDs))
	for _, obligationID := range obligationIDs {
		obligation, ok := f.obligations[obligationID]
		if !ok {
			return nil, ErrObligationNotFound
		}
		obligations = append(obligations, obligation)
	}
	if len(obligations) == 0 {
		return nil, ErrInvalidObligation
	}
	return obligations, nil
}

// activePlanLocked returns the currently active plan of a contract. The
// caller must hold f.mu.
func (f *FinanceRevenueRecognition) activePlanLocked(contractID string) (*AllocationPlan, error) {
	version, ok := f.activeVersion[contractID]
	if !ok || version == 0 {
		return nil, ErrNoActivePlan
	}
	plan, ok := f.plans[contractID][version]
	if !ok {
		return nil, ErrPlanNotFound
	}
	return plan, nil
}

// allocationAmount looks up the allocated amount of one obligation in a plan.
func allocationAmount(plan *AllocationPlan, obligationID string) (int64, bool) {
	for _, allocation := range plan.Allocations {
		if allocation.ObligationID == obligationID {
			return allocation.Amount, true
		}
	}
	return 0, false
}

// clonePlan returns a copy of a plan including its allocation slice so callers
// cannot mutate the frozen stored version through the returned value.
func clonePlan(plan *AllocationPlan) AllocationPlan {
	cloned := *plan
	cloned.Allocations = append(make([]Allocation, 0, len(plan.Allocations)), plan.Allocations...)
	return cloned
}

// refreshObligationStateLocked derives the revenue-driven obligation state
// from the confirmed total against the active allocation. The caller must
// hold f.mu.
func (f *FinanceRevenueRecognition) refreshObligationStateLocked(obligation *Obligation, allocation int64) {
	switch {
	case allocation > 0 && obligation.Confirmed >= allocation:
		obligation.State = ObligationStateRecognized
	case obligation.Confirmed > 0:
		obligation.State = ObligationStateInProgress
	default:
		obligation.State = ObligationStateNotStarted
	}
}

// allocateByStandalonePrice splits total across obligations proportional to
// their standalone prices using floor shares. The non-negative rounding tail
// (total minus the sum of floor shares) is assigned in full to the single
// obligation with the largest standalone price; when prices tie, the
// lexicographically smallest obligation identifier wins. The returned slice
// follows the order of the input obligations and its amounts always sum to
// total.
func allocateByStandalonePrice(total int64, obligations []*Obligation) []Allocation {
	allocations := make([]Allocation, 0, len(obligations))

	var priceSum int64
	for _, obligation := range obligations {
		priceSum += obligation.StandalonePrice
	}

	shares := make([]int64, len(obligations))
	var allocated int64
	for index, obligation := range obligations {
		share := total * obligation.StandalonePrice / priceSum
		shares[index] = share
		allocated += share
	}
	remainder := total - allocated

	holder := -1
	for index, obligation := range obligations {
		switch {
		case holder == -1:
			holder = index
		case obligation.StandalonePrice > obligations[holder].StandalonePrice:
			holder = index
		case obligation.StandalonePrice == obligations[holder].StandalonePrice && obligation.ID < obligations[holder].ID:
			holder = index
		}
	}
	if remainder > 0 && holder >= 0 {
		shares[holder] += remainder
	}

	for index, obligation := range obligations {
		allocations = append(allocations, Allocation{
			ObligationID: obligation.ID,
			Amount:       shares[index],
		})
	}
	return allocations
}
