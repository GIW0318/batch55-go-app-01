package task

import (
	"errors"
	"sync"
)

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

	reversalReasonReturn   = "return"
	reversalReasonRecovery = "recovery"

	basisPointsTotal = 10000
)

var (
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

// orderState is the per-order ledger; all access is serialized by FinanceCommissionAccrual.mu.
type orderState struct {
	ownerID   string
	paid      Cents
	entries   map[string]*CommissionEntry
	linePlan  map[string]string
	reversals []ReversalEntry
}

// FinanceCommissionAccrual owns commission plans, accruals, payments and reversals.
type FinanceCommissionAccrual struct {
	mu    sync.Mutex
	plans map[string]CommissionPlan
	order map[string]*orderState
}

// NewFinanceCommissionAccrual creates an empty commission ledger.
func NewFinanceCommissionAccrual() *FinanceCommissionAccrual {
	return &FinanceCommissionAccrual{
		plans: make(map[string]CommissionPlan),
		order: make(map[string]*orderState),
	}
}

func entryKey(lineID, planID string) string {
	return lineID + "|" + planID
}

// RegisterPlan publishes a new plan version. Versions only move forward; a
// rollback or re-registration at the current version is rejected.
func (f *FinanceCommissionAccrual) RegisterPlan(plan CommissionPlan) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if current, ok := f.plans[plan.ID]; ok && plan.Version <= current.Version {
		return ErrPlanVersionStale
	}
	f.plans[plan.ID] = plan
	return nil
}

// BindOwner binds the sales owner to an order before accrual.
func (f *FinanceCommissionAccrual) BindOwner(orderID, ownerID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	order := f.order[orderID]
	if order == nil {
		order = &orderState{
			entries:  make(map[string]*CommissionEntry),
			linePlan: make(map[string]string),
		}
		f.order[orderID] = order
	}
	order.ownerID = ownerID
	return nil
}

// Accrue creates a commission entry from an order line and the current plan
// version. The plan version and rate in effect at accrual time are snapshotted
// onto the entry and never change on later plan upgrades.
func (f *FinanceCommissionAccrual) Accrue(orderID, lineID, planID string, orderAmount Cents) (CommissionEntry, error) {
	if orderAmount <= 0 {
		return CommissionEntry{}, ErrInvalidAmount
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	plan, ok := f.plans[planID]
	if !ok {
		return CommissionEntry{}, ErrPlanNotFound
	}
	order := f.order[orderID]
	if order == nil || order.ownerID == "" {
		return CommissionEntry{}, ErrOwnerNotBound
	}
	key := entryKey(lineID, planID)
	if existing, ok := order.entries[key]; ok {
		return *existing, ErrAlreadyAccrued
	}
	entry := &CommissionEntry{
		OrderID:         orderID,
		LineID:          lineID,
		PlanID:          planID,
		PlanVersion:     plan.Version,
		RateBasisPoints: plan.RateBasisPoints,
		OwnerID:         order.ownerID,
		OrderAmount:     orderAmount,
		Accrued:         orderAmount * Cents(plan.RateBasisPoints) / basisPointsTotal,
		Status:          EntryStatusAccrued,
	}
	order.entries[key] = entry
	order.linePlan[lineID] = planID
	return *entry, nil
}

// RegisterPayment records a payment received for an order. Payments may be
// registered in batches and accumulate against the order amount.
func (f *FinanceCommissionAccrual) RegisterPayment(orderID string, amount Cents) (PaymentResult, error) {
	if amount <= 0 {
		return PaymentResult{}, ErrInvalidAmount
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	order := f.order[orderID]
	if order == nil || len(order.entries) == 0 {
		return PaymentResult{}, ErrOrderNotFound
	}
	order.paid += amount
	return PaymentResult{OrderID: orderID, Paid: amount, TotalPaid: order.paid}, nil
}

// MoveToSettleable moves net accrued commission into the settleable bucket
// according to cumulative payment progress. Repeated calls only move the
// incremental progress, so the same commission is never transferred twice.
func (f *FinanceCommissionAccrual) MoveToSettleable(orderID string) (Cents, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	order := f.order[orderID]
	if order == nil || len(order.entries) == 0 {
		return 0, ErrOrderNotFound
	}
	if order.paid <= 0 {
		return 0, ErrPaymentMissing
	}
	var moved Cents
	for _, entry := range order.entries {
		netAccrued := entry.Accrued - entry.Reversed
		if netAccrued <= 0 {
			continue
		}
		paidBase := order.paid
		if paidBase > entry.OrderAmount {
			paidBase = entry.OrderAmount
		}
		transferable := paidBase * netAccrued / entry.OrderAmount
		already := entry.Settleable + entry.Settled
		increment := transferable - already
		if increment <= 0 {
			continue
		}
		entry.Settleable += increment
		moved += increment
		if entry.Settled == 0 {
			entry.Status = EntryStatusSettleable
		}
	}
	return moved, nil
}

// Settle pays out settleable commission and marks the entry read-only.
func (f *FinanceCommissionAccrual) Settle(orderID string, amount Cents) (Cents, error) {
	if amount <= 0 {
		return 0, ErrInvalidAmount
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	order := f.order[orderID]
	if order == nil || len(order.entries) == 0 {
		return 0, ErrOrderNotFound
	}
	var totalSettleable Cents
	for _, entry := range order.entries {
		totalSettleable += entry.Settleable
	}
	if amount > totalSettleable {
		return 0, ErrSettleExceedsSettleable
	}
	remaining := amount
	for _, entry := range order.entries {
		if remaining <= 0 {
			break
		}
		part := entry.Settleable
		if part > remaining {
			part = remaining
		}
		entry.Settleable -= part
		entry.Settled += part
		remaining -= part
	}
	var stillSettleable Cents
	for _, entry := range order.entries {
		stillSettleable += entry.Settleable
		if entry.Settled > 0 && entry.Settleable == 0 {
			entry.Status = EntryStatusSettled
		}
	}
	return stillSettleable, nil
}

// RegisterReturn creates a negative entry at the original accrual rate. The
// reversal is capped at the commission that remains un-settled. A request past
// the cap is applied up to the cap and reported with an error.
func (f *FinanceCommissionAccrual) RegisterReturn(orderID, lineID string, returnAmount Cents, period string) (ReversalEntry, error) {
	if returnAmount <= 0 {
		return ReversalEntry{}, ErrInvalidAmount
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, err := f.lookupEntry(orderID, lineID)
	if err != nil {
		return ReversalEntry{}, err
	}
	if entry.Settled > 0 {
		return ReversalEntry{}, ErrEntrySettled
	}
	available := entry.Accrued - entry.Reversed
	commission := returnAmount * Cents(entry.RateBasisPoints) / basisPointsTotal
	capped := false
	if commission > available {
		commission = available
		capped = true
	}
	if commission <= 0 {
		return ReversalEntry{}, ErrReversalExceedsAccrued
	}
	entry.Reversed += commission
	if entry.Settleable >= commission {
		entry.Settleable -= commission
	} else {
		entry.Settleable = 0
	}
	if entry.Accrued-entry.Reversed == 0 {
		entry.Status = EntryStatusReversed
	}
	reversal := ReversalEntry{
		OrderID: orderID,
		LineID:  lineID,
		Amount:  -commission,
		Period:  period,
		Reason:  reversalReasonReturn,
	}
	f.order[orderID].reversals = append(f.order[orderID].reversals, reversal)
	if capped {
		return reversal, ErrReversalExceedsAccrued
	}
	return reversal, nil
}

// RegisterRecovery creates a negative entry against an already settled amount.
// Recovery never exceeds the settled portion; over-cap requests are rejected
// without changing any balance.
func (f *FinanceCommissionAccrual) RegisterRecovery(orderID, lineID string, recoveryAmount Cents, period string) (ReversalEntry, error) {
	if recoveryAmount <= 0 {
		return ReversalEntry{}, ErrInvalidAmount
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, err := f.lookupEntry(orderID, lineID)
	if err != nil {
		return ReversalEntry{}, err
	}
	if recoveryAmount > entry.Settled {
		return ReversalEntry{}, ErrRecoveryExceedsSettled
	}
	entry.Settled -= recoveryAmount
	entry.Reversed += recoveryAmount
	if entry.Settled == 0 {
		switch {
		case entry.Settleable > 0:
			entry.Status = EntryStatusSettleable
		case entry.Accrued-entry.Reversed == 0:
			entry.Status = EntryStatusReversed
		}
	}
	reversal := ReversalEntry{
		OrderID: orderID,
		LineID:  lineID,
		Amount:  -recoveryAmount,
		Period:  period,
		Reason:  reversalReasonRecovery,
	}
	f.order[orderID].reversals = append(f.order[orderID].reversals, reversal)
	return reversal, nil
}

// TransferOwner hands an order's commission entries to a new owner without
// changing any amount, rate, version or reversal.
func (f *FinanceCommissionAccrual) TransferOwner(orderID, newOwner string) (TransferResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	order := f.order[orderID]
	if order == nil || len(order.entries) == 0 {
		return TransferResult{}, ErrOrderNotFound
	}
	fromOwner := order.ownerID
	var amount Cents
	for _, entry := range order.entries {
		entry.OwnerID = newOwner
		amount += entry.Accrued - entry.Reversed
	}
	order.ownerID = newOwner
	return TransferResult{
		OrderID:   orderID,
		FromOwner: fromOwner,
		ToOwner:   newOwner,
		Amount:    amount,
		Status:    TransferStatusTransferred,
	}, nil
}

// Balance returns the commission totals for an order, computed from the
// individual entries and reversal entries rather than a separate aggregate.
func (f *FinanceCommissionAccrual) Balance(orderID string) (Balance, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	order := f.order[orderID]
	if order == nil || len(order.entries) == 0 {
		return Balance{}, ErrOrderNotFound
	}
	var balance Balance
	for _, entry := range order.entries {
		balance.Accrued += entry.Accrued
		balance.Reversed += entry.Reversed
		balance.Settleable += entry.Settleable
		balance.Settled += entry.Settled
	}
	balance.Outstanding = balance.Accrued - balance.Reversed - balance.Settleable - balance.Settled
	return balance, nil
}

// Entry returns one commission entry.
func (f *FinanceCommissionAccrual) Entry(orderID, lineID, planID string) (CommissionEntry, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	order := f.order[orderID]
	if order == nil {
		return CommissionEntry{}, false
	}
	entry, ok := order.entries[entryKey(lineID, planID)]
	if !ok {
		return CommissionEntry{}, false
	}
	return *entry, true
}

// PlanSnapshot returns the currently effective plan.
func (f *FinanceCommissionAccrual) PlanSnapshot(planID string) (CommissionPlan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	plan, ok := f.plans[planID]
	if !ok {
		return CommissionPlan{}, ErrPlanNotFound
	}
	return plan, nil
}

// lookupEntry resolves the single plan entry for an order line. The caller
// must hold f.mu.
func (f *FinanceCommissionAccrual) lookupEntry(orderID, lineID string) (*CommissionEntry, error) {
	order := f.order[orderID]
	if order == nil {
		return nil, ErrOrderNotFound
	}
	planID, ok := order.linePlan[lineID]
	if !ok {
		return nil, ErrEntryNotFound
	}
	entry, ok := order.entries[entryKey(lineID, planID)]
	if !ok {
		return nil, ErrEntryNotFound
	}
	return entry, nil
}
