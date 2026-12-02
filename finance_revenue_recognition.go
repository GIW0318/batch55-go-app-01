package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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
type FinanceRevenueRecognition struct {
}

// NewFinanceRevenueRecognition builds an empty revenue recognition ledger.
func NewFinanceRevenueRecognition() *FinanceRevenueRecognition {
	return &FinanceRevenueRecognition{}
}

// RegisterContract registers one contract with its total transaction price.
func (f *FinanceRevenueRecognition) RegisterContract(contractID string, total int64) (Contract, error) {
	return Contract{}, errNotImplemented
}

// Contract returns one registered contract.
func (f *FinanceRevenueRecognition) Contract(contractID string) (Contract, bool) {
	return Contract{}, false
}

// AddObligation adds one performance obligation to a contract.
func (f *FinanceRevenueRecognition) AddObligation(contractID, obligationID string, standalonePrice int64) (Obligation, error) {
	return Obligation{}, errNotImplemented
}

// Obligation returns one performance obligation.
func (f *FinanceRevenueRecognition) Obligation(obligationID string) (Obligation, bool) {
	return Obligation{}, false
}

// GeneratePlan creates the first allocation plan from standalone prices.
func (f *FinanceRevenueRecognition) GeneratePlan(contractID string) (AllocationPlan, error) {
	return AllocationPlan{}, errNotImplemented
}

// ActivatePlan activates one draft allocation plan.
func (f *FinanceRevenueRecognition) ActivatePlan(contractID string) error {
	return errNotImplemented
}

// ActivePlan returns the active allocation plan of a contract.
func (f *FinanceRevenueRecognition) ActivePlan(contractID string) (AllocationPlan, error) {
	return AllocationPlan{}, errNotImplemented
}

// Plan returns one allocation plan version.
func (f *FinanceRevenueRecognition) Plan(contractID string, version int) (AllocationPlan, error) {
	return AllocationPlan{}, errNotImplemented
}

// PlanVersions lists plan versions of a contract in ascending order.
func (f *FinanceRevenueRecognition) PlanVersions(contractID string) []int {
	return nil
}

// RegisterProgress records the fulfilment progress of one obligation.
func (f *FinanceRevenueRecognition) RegisterProgress(obligationID string, percent int) error {
	return errNotImplemented
}

// Recognize posts revenue for one obligation and period.
func (f *FinanceRevenueRecognition) Recognize(obligationID, period string, amount int64) (RecognitionRecord, error) {
	return RecognitionRecord{}, errNotImplemented
}

// Confirmed returns the confirmed revenue of one obligation.
func (f *FinanceRevenueRecognition) Confirmed(obligationID string) int64 {
	return 0
}

// ChangeContract changes the contract price and reallocates open balances.
func (f *FinanceRevenueRecognition) ChangeContract(contractID string, delta int64) (AllocationPlan, error) {
	return AllocationPlan{}, errNotImplemented
}

// OpenPeriod marks one accounting period as open.
func (f *FinanceRevenueRecognition) OpenPeriod(period string) error {
	return errNotImplemented
}

// ClosePeriod marks one accounting period as closed.
func (f *FinanceRevenueRecognition) ClosePeriod(period string) error {
	return errNotImplemented
}

// SubmitAdjustment registers one adjustment note in a pending state.
func (f *FinanceRevenueRecognition) SubmitAdjustment(note AdjustmentNote) (AdjustmentNote, error) {
	return AdjustmentNote{}, errNotImplemented
}

// ApproveAdjustment approves one pending adjustment note.
func (f *FinanceRevenueRecognition) ApproveAdjustment(noteID string) error {
	return errNotImplemented
}

// PostAdjustment posts one approved adjustment into its own period.
func (f *FinanceRevenueRecognition) PostAdjustment(noteID string) (RecognitionRecord, error) {
	return RecognitionRecord{}, errNotImplemented
}

// Adjustment returns one adjustment note.
func (f *FinanceRevenueRecognition) Adjustment(noteID string) (AdjustmentNote, bool) {
	return AdjustmentNote{}, false
}

// RecordsForPeriod lists recognition records of one period in deterministic order.
func (f *FinanceRevenueRecognition) RecordsForPeriod(period string) []RecognitionRecord {
	return nil
}
