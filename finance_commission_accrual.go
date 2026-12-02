package task

import "errors"

// Cents is an amount in cents.
type Cents int64

// CommissionPlan is one version of a sales commission plan.
type CommissionPlan struct {
	ID              string
	Version         int
	RateBasisPoints int
}

// CommissionEntry is the immutable accrual snapshot for one order line.
type CommissionEntry struct {
	OrderID         string
	LineID          string
	PlanID          string
	PlanVersion     int
	RateBasisPoints int
	OwnerID         string
	OrderAmount     Cents
	Accrued         Cents
	Reversed        Cents
	Settleable      Cents
	Settled         Cents
	Status          string
}

// ReversalEntry is a negative commission entry created by a return or recovery.
type ReversalEntry struct {
	OrderID string
	LineID  string
	Amount  Cents
	Period  string
	Reason  string
}

// Balance aggregates one order's commission figures.
type Balance struct {
	Accrued     Cents
	Reversed    Cents
	Outstanding Cents
	Settleable  Cents
	Settled     Cents
}

// PaymentResult reports registered payment progress for one order.
type PaymentResult struct {
	OrderID   string
	Paid      Cents
	TotalPaid Cents
}

// TransferResult reports an owner handover for one order.
type TransferResult struct {
	OrderID   string
	FromOwner string
	ToOwner   string
	Amount    Cents
	Status    string
}

// Commission entry states.
const (
	EntryStatusAccrued    = "accrued"
	EntryStatusSettleable = "settleable"
	EntryStatusSettled    = "settled"
	EntryStatusReversed   = "reversed"

	TransferStatusTransferred = "transferred"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrPlanNotFound            = errors.New("plan not found")
	ErrPlanVersionStale        = errors.New("plan version not newer than current")
	ErrOwnerNotBound           = errors.New("owner not bound to order")
	ErrEntryNotFound           = errors.New("commission entry not found")
	ErrAlreadyAccrued          = errors.New("commission already accrued for order line and plan")
	ErrPaymentMissing          = errors.New("no payment registered for order")
	ErrSettleExceedsSettleable = errors.New("settle amount exceeds settleable balance")
	ErrReversalExceedsAccrued  = errors.New("reversal exceeds remaining accrued amount")
	ErrEntrySettled            = errors.New("settled entry can only be reduced by recovery")
	ErrRecoveryExceedsSettled  = errors.New("recovery exceeds settled amount")
	ErrOrderNotFound           = errors.New("order not found")
	ErrInvalidAmount           = errors.New("invalid amount")
)

// FinanceCommissionAccrual owns commission plans, accruals, payments and reversals.
type FinanceCommissionAccrual struct{}

// NewFinanceCommissionAccrual creates an empty commission ledger.
func NewFinanceCommissionAccrual() *FinanceCommissionAccrual {
	return &FinanceCommissionAccrual{}
}

// RegisterPlan publishes a new plan version.
func (f *FinanceCommissionAccrual) RegisterPlan(plan CommissionPlan) error {
	return errNotImplemented
}

// BindOwner binds the sales owner to an order before accrual.
func (f *FinanceCommissionAccrual) BindOwner(orderID, ownerID string) error {
	return errNotImplemented
}

// Accrue creates a commission entry from an order line and the current plan version.
func (f *FinanceCommissionAccrual) Accrue(orderID, lineID, planID string, orderAmount Cents) (CommissionEntry, error) {
	return CommissionEntry{}, errNotImplemented
}

// RegisterPayment records a payment received for an order.
func (f *FinanceCommissionAccrual) RegisterPayment(orderID string, amount Cents) (PaymentResult, error) {
	return PaymentResult{}, errNotImplemented
}

// MoveToSettleable moves paid commission into the settleable bucket.
func (f *FinanceCommissionAccrual) MoveToSettleable(orderID string) (Cents, error) {
	return 0, errNotImplemented
}

// Settle pays out settleable commission.
func (f *FinanceCommissionAccrual) Settle(orderID string, amount Cents) (Cents, error) {
	return 0, errNotImplemented
}

// RegisterReturn creates a negative entry at the original accrual rate.
func (f *FinanceCommissionAccrual) RegisterReturn(orderID, lineID string, returnAmount Cents, period string) (ReversalEntry, error) {
	return ReversalEntry{}, errNotImplemented
}

// RegisterRecovery creates a negative entry against an already settled amount.
func (f *FinanceCommissionAccrual) RegisterRecovery(orderID, lineID string, recoveryAmount Cents, period string) (ReversalEntry, error) {
	return ReversalEntry{}, errNotImplemented
}

// TransferOwner hands an order's commission entry to a new owner without changing amounts.
func (f *FinanceCommissionAccrual) TransferOwner(orderID, newOwner string) (TransferResult, error) {
	return TransferResult{}, errNotImplemented
}

// Balance returns the commission totals for an order.
func (f *FinanceCommissionAccrual) Balance(orderID string) (Balance, error) {
	return Balance{}, errNotImplemented
}

// Entry returns one commission entry.
func (f *FinanceCommissionAccrual) Entry(orderID, lineID, planID string) (CommissionEntry, bool) {
	return CommissionEntry{}, false
}

// PlanSnapshot returns the currently effective plan.
func (f *FinanceCommissionAccrual) PlanSnapshot(planID string) (CommissionPlan, error) {
	return CommissionPlan{}, errNotImplemented
}
