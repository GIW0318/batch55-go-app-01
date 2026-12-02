package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrInvalidAmount             = errors.New("invalid amount")
	ErrDuplicateReceipt          = errors.New("receipt id already exists")
	ErrDuplicateInvoice          = errors.New("invoice id already exists")
	ErrReceiptNotFound           = errors.New("receipt not found")
	ErrInvoiceNotFound           = errors.New("invoice not found")
	ErrCustomerMismatch          = errors.New("customer mismatch")
	ErrCurrencyMismatch          = errors.New("currency mismatch")
	ErrReceiptExhausted          = errors.New("receipt remaining amount exceeded")
	ErrInvoiceOverpaid           = errors.New("invoice outstanding amount exceeded")
	ErrInvoicePaid               = errors.New("invoice already fully paid")
	ErrCreditExhausted           = errors.New("customer credit exhausted")
	ErrAllocationNotFound        = errors.New("allocation not found")
	ErrAllocationAlreadyReversed = errors.New("allocation already reversed")
	ErrReceiptAlreadyBounced     = errors.New("receipt already bounced")
)

// ReceiptState enumerates the lifecycle of a customer receipt.
type ReceiptState string

const (
	ReceiptStateReceived ReceiptState = "received"
	ReceiptStatePartial  ReceiptState = "partially_applied"
	ReceiptStateApplied  ReceiptState = "applied"
	ReceiptStateBounced  ReceiptState = "bounced"
)

// InvoiceState enumerates the collection state of an invoice.
type InvoiceState string

const (
	InvoiceStateOpen    InvoiceState = "open"
	InvoiceStatePartial InvoiceState = "partially_paid"
	InvoiceStatePaid    InvoiceState = "paid"
)

// Receipt is one bank receipt available for cash application.
type Receipt struct {
	ID         string
	CustomerID string
	Currency   string
	Amount     int64
	Applied    int64
	Remaining  int64
	Refunded   int64
	State      ReceiptState
}

// Invoice is one customer invoice with its outstanding balance.
type Invoice struct {
	ID         string
	CustomerID string
	Currency   string
	Amount     int64
	Paid       int64
	Version    int
	State      InvoiceState
}

// Allocation is one versioned application or reversal entry.
type Allocation struct {
	ID         string
	ReceiptID  string
	InvoiceID  string
	CustomerID string
	Amount     int64
	Period     string
	Version    int
	Reversed   bool
	ReversalOf string
}

// CreditBalance is the unapplied cash pool of one customer and currency.
type CreditBalance struct {
	CustomerID string
	Currency   string
	Available  int64
	Used       int64
	Refunded   int64
}

// MatchSuggestion is a non-binding invoice match proposal.
type MatchSuggestion struct {
	ReceiptID string
	InvoiceID string
	Amount    int64
	Score     int
}

// FinanceCashApplication owns the three ledgers of cash application:
// receipts, versioned allocation entries and per-customer credit balances.
//
// A single mutex serialises every mutation (and read of the mutable maps), so
// concurrent applications against the same receipt or invoice are linearised
// and integer amounts stay conserved. Reversals are append-only: the original
// entry is flagged and a negative entry pointing back at it is appended.
type FinanceCashApplication struct {
	mu            sync.Mutex
	receipts      map[string]*Receipt
	invoices      map[string]*Invoice
	allocations   map[string]*Allocation
	entries       []*Allocation
	receiptOrder  []string
	closedPeriods map[string]struct{}
	reasons       map[string]string
	allocSeq      int64
}

// NewFinanceCashApplication creates an empty cash application ledger.
func NewFinanceCashApplication() *FinanceCashApplication {
	return &FinanceCashApplication{
		receipts:      make(map[string]*Receipt),
		invoices:      make(map[string]*Invoice),
		allocations:   make(map[string]*Allocation),
		closedPeriods: make(map[string]struct{}),
		reasons:       make(map[string]string),
	}
}

// initLocked lazily initialises the maps so a zero-value
// FinanceCashApplication remains usable. The caller must hold mu.
func (f *FinanceCashApplication) initLocked() {
	if f.receipts == nil {
		f.receipts = make(map[string]*Receipt)
	}
	if f.invoices == nil {
		f.invoices = make(map[string]*Invoice)
	}
	if f.allocations == nil {
		f.allocations = make(map[string]*Allocation)
	}
	if f.closedPeriods == nil {
		f.closedPeriods = make(map[string]struct{})
	}
	if f.reasons == nil {
		f.reasons = make(map[string]string)
	}
}

func (f *FinanceCashApplication) nextAllocationIDLocked() string {
	f.allocSeq++
	return fmt.Sprintf("ALLOC-%06d", f.allocSeq)
}

// effectivePeriod routes entries posted into a closed period to the
// "<period>-ADJ" adjustment period.
func (f *FinanceCashApplication) effectivePeriod(period string) string {
	if _, closed := f.closedPeriods[period]; closed {
		return period + "-ADJ"
	}
	return period
}

func recomputeReceiptState(receipt *Receipt) {
	if receipt.State == ReceiptStateBounced {
		return
	}
	switch {
	case receipt.Applied <= 0:
		receipt.State = ReceiptStateReceived
	case receipt.Remaining <= 0:
		receipt.State = ReceiptStateApplied
	default:
		receipt.State = ReceiptStatePartial
	}
}

func recomputeInvoiceState(invoice *Invoice) {
	switch {
	case invoice.Paid >= invoice.Amount:
		invoice.State = InvoiceStatePaid
	case invoice.Paid > 0:
		invoice.State = InvoiceStatePartial
	default:
		invoice.State = InvoiceStateOpen
	}
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

// matchScore expresses amount agreement as a percentage in [0, 100];
// identical amounts score 100.
func matchScore(left, right int64) int {
	if left <= 0 || right <= 0 {
		return 0
	}
	smaller, larger := left, right
	if smaller > larger {
		smaller, larger = larger, smaller
	}
	return int(100 * smaller / larger)
}

// RegisterReceipt registers one received bank payment.
func (f *FinanceCashApplication) RegisterReceipt(id, customerID, currency string, amount int64) (Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	if amount <= 0 {
		return Receipt{}, ErrInvalidAmount
	}
	if _, exists := f.receipts[id]; exists {
		return Receipt{}, ErrDuplicateReceipt
	}

	receipt := &Receipt{
		ID:         id,
		CustomerID: customerID,
		Currency:   currency,
		Amount:     amount,
		Applied:    0,
		Remaining:  amount,
		Refunded:   0,
		State:      ReceiptStateReceived,
	}
	f.receipts[id] = receipt
	f.receiptOrder = append(f.receiptOrder, id)
	return *receipt, nil
}

// RegisterInvoice registers one open customer invoice.
func (f *FinanceCashApplication) RegisterInvoice(id, customerID, currency string, amount int64) (Invoice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	if amount <= 0 {
		return Invoice{}, ErrInvalidAmount
	}
	if _, exists := f.invoices[id]; exists {
		return Invoice{}, ErrDuplicateInvoice
	}

	invoice := &Invoice{
		ID:         id,
		CustomerID: customerID,
		Currency:   currency,
		Amount:     amount,
		Paid:       0,
		Version:    1,
		State:      InvoiceStateOpen,
	}
	f.invoices[id] = invoice
	return *invoice, nil
}

// SuggestMatch proposes allocations without reserving any balance. Only
// invoices sharing the receipt's customer and currency are candidates; they
// are ordered by amount closeness (closest first). No state is mutated.
func (f *FinanceCashApplication) SuggestMatch(receiptID string, invoiceIDs []string) ([]MatchSuggestion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	receipt, ok := f.receipts[receiptID]
	if !ok {
		return nil, ErrReceiptNotFound
	}

	type candidate struct {
		suggestion MatchSuggestion
		distance   int64
	}
	candidates := make([]candidate, 0, len(invoiceIDs))
	seen := make(map[string]struct{}, len(invoiceIDs))

	for _, invoiceID := range invoiceIDs {
		if _, duplicated := seen[invoiceID]; duplicated {
			continue
		}
		seen[invoiceID] = struct{}{}

		invoice, ok := f.invoices[invoiceID]
		if !ok {
			return nil, ErrInvoiceNotFound
		}
		if invoice.CustomerID != receipt.CustomerID || invoice.Currency != receipt.Currency {
			continue
		}

		candidates = append(candidates, candidate{
			suggestion: MatchSuggestion{
				ReceiptID: receipt.ID,
				InvoiceID: invoice.ID,
				Amount:    invoice.Amount,
				Score:     matchScore(invoice.Amount, receipt.Remaining),
			},
			distance: absInt64(invoice.Amount - receipt.Remaining),
		})
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].distance != candidates[j].distance {
			return candidates[i].distance < candidates[j].distance
		}
		return candidates[i].suggestion.InvoiceID < candidates[j].suggestion.InvoiceID
	})

	suggestions := make([]MatchSuggestion, 0, len(candidates))
	for _, candidate := range candidates {
		suggestions = append(suggestions, candidate.suggestion)
	}
	return suggestions, nil
}

// applyLocked validates and posts one application from receipt to invoice.
// The caller must hold f.mu. Amounts are integer minor units and every check
// happens before any state mutation, so a rejected application leaves no entry
// and no balance change.
func (f *FinanceCashApplication) applyLocked(receipt *Receipt, invoice *Invoice, amount int64, period string) (Allocation, error) {
	if amount <= 0 {
		return Allocation{}, ErrInvalidAmount
	}
	if receipt.CustomerID != invoice.CustomerID {
		return Allocation{}, ErrCustomerMismatch
	}
	if receipt.Currency != invoice.Currency {
		return Allocation{}, ErrCurrencyMismatch
	}
	if amount > receipt.Remaining {
		return Allocation{}, ErrReceiptExhausted
	}
	if invoice.Paid >= invoice.Amount {
		return Allocation{}, ErrInvoicePaid
	}
	if amount > invoice.Amount-invoice.Paid {
		return Allocation{}, ErrInvoiceOverpaid
	}

	entry := Allocation{
		ID:         f.nextAllocationIDLocked(),
		ReceiptID:  receipt.ID,
		InvoiceID:  invoice.ID,
		CustomerID: receipt.CustomerID,
		Amount:     amount,
		Period:     f.effectivePeriod(period),
		Version:    invoice.Version,
	}

	invoice.Paid += amount
	invoice.Version++
	recomputeInvoiceState(invoice)

	receipt.Applied += amount
	receipt.Remaining -= amount
	recomputeReceiptState(receipt)

	f.allocations[entry.ID] = &entry
	f.entries = append(f.entries, &entry)
	return entry, nil
}

// Apply applies part of a receipt to an invoice.
func (f *FinanceCashApplication) Apply(receiptID, invoiceID string, amount int64, period string) (Allocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	receipt, ok := f.receipts[receiptID]
	if !ok {
		return Allocation{}, ErrReceiptNotFound
	}
	invoice, ok := f.invoices[invoiceID]
	if !ok {
		return Allocation{}, ErrInvoiceNotFound
	}
	return f.applyLocked(receipt, invoice, amount, period)
}

// ApplyCredit applies the customer's isolated credit pool to an invoice. The
// cash is drawn from the earliest registered receipt of the customer and
// currency that still has an available balance, producing the same kind of
// versioned entry as Apply.
func (f *FinanceCashApplication) ApplyCredit(customerID, currency, invoiceID string, amount int64, period string) (Allocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	invoice, ok := f.invoices[invoiceID]
	if !ok {
		return Allocation{}, ErrInvoiceNotFound
	}
	if invoice.CustomerID != customerID {
		return Allocation{}, ErrCustomerMismatch
	}
	if invoice.Currency != currency {
		return Allocation{}, ErrCurrencyMismatch
	}

	var source *Receipt
	for _, receiptID := range f.receiptOrder {
		receipt := f.receipts[receiptID]
		if receipt.CustomerID == customerID && receipt.Currency == currency && receipt.Remaining > 0 {
			source = receipt
			break
		}
	}
	if source == nil {
		return Allocation{}, ErrCreditExhausted
	}

	return f.applyLocked(source, invoice, amount, period)
}

// appendReversalLocked appends a negative entry pointing at original and
// restores the invoice outstanding balance and the receipt available balance.
// The original entry is flagged reversed but never deleted. The caller must
// hold f.mu and has already confirmed the original is active.
func (f *FinanceCashApplication) appendReversalLocked(original *Allocation, reason string) Allocation {
	reversal := Allocation{
		ID:         f.nextAllocationIDLocked(),
		ReceiptID:  original.ReceiptID,
		InvoiceID:  original.InvoiceID,
		CustomerID: original.CustomerID,
		Amount:     -original.Amount,
		Period:     original.Period,
		Version:    f.currentInvoiceVersionLocked(original.InvoiceID),
		ReversalOf: original.ID,
	}

	original.Reversed = true

	if invoice := f.invoices[original.InvoiceID]; invoice != nil {
		invoice.Paid -= original.Amount
		invoice.Version++
		recomputeInvoiceState(invoice)
	}
	if receipt := f.receipts[original.ReceiptID]; receipt != nil {
		receipt.Applied -= original.Amount
		receipt.Remaining += original.Amount
		recomputeReceiptState(receipt)
	}

	f.allocations[reversal.ID] = &reversal
	f.entries = append(f.entries, &reversal)
	if reason != "" {
		f.reasons[reversal.ID] = reason
	}
	return reversal
}

func (f *FinanceCashApplication) currentInvoiceVersionLocked(invoiceID string) int {
	if invoice := f.invoices[invoiceID]; invoice != nil {
		return invoice.Version
	}
	return 0
}

// ReverseAllocation reverses one active allocation with a negative entry.
func (f *FinanceCashApplication) ReverseAllocation(allocationID, reason string) (Allocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	original, ok := f.allocations[allocationID]
	if !ok {
		return Allocation{}, ErrAllocationNotFound
	}
	if original.Reversed {
		return Allocation{}, ErrAllocationAlreadyReversed
	}
	return f.appendReversalLocked(original, reason), nil
}

// appendBounceReversalLocked reverses one active entry as part of a bounce.
// The invoice balance is restored exactly as in a manual reversal, and the
// receipt's applied total is cleared, but the released cash is not returned to
// the available balance: BounceReceipt sweeps the remaining unapplied balance
// into Refunded afterwards.
func (f *FinanceCashApplication) appendBounceReversalLocked(original *Allocation) {
	reversal := Allocation{
		ID:         f.nextAllocationIDLocked(),
		ReceiptID:  original.ReceiptID,
		InvoiceID:  original.InvoiceID,
		CustomerID: original.CustomerID,
		Amount:     -original.Amount,
		Period:     original.Period,
		Version:    f.currentInvoiceVersionLocked(original.InvoiceID),
		ReversalOf: original.ID,
	}

	original.Reversed = true

	if invoice := f.invoices[original.InvoiceID]; invoice != nil {
		invoice.Paid -= original.Amount
		invoice.Version++
		recomputeInvoiceState(invoice)
	}
	if receipt := f.receipts[original.ReceiptID]; receipt != nil {
		receipt.Applied -= original.Amount
	}

	f.allocations[reversal.ID] = &reversal
	f.entries = append(f.entries, &reversal)
}

// BounceReceipt reverses every active allocation of the receipt one by one,
// sweeps the still-unapplied balance into the receipt's Refunded bucket and
// marks the receipt bounced. Only negative reversal records are appended.
func (f *FinanceCashApplication) BounceReceipt(receiptID string) (Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	receipt, ok := f.receipts[receiptID]
	if !ok {
		return Receipt{}, ErrReceiptNotFound
	}
	if receipt.State == ReceiptStateBounced {
		return Receipt{}, ErrReceiptAlreadyBounced
	}

	active := make([]*Allocation, 0)
	for _, entry := range f.entries {
		if entry.ReceiptID == receipt.ID && !entry.Reversed && entry.ReversalOf == "" {
			active = append(active, entry)
		}
	}
	for _, original := range active {
		f.appendBounceReversalLocked(original)
	}

	receipt.Refunded += receipt.Remaining
	receipt.Remaining = 0
	receipt.State = ReceiptStateBounced
	return *receipt, nil
}

// ClosePeriod marks an accounting period as closed. New entries posted into a
// closed period are redirected to the period+"-ADJ" adjustment period.
func (f *FinanceCashApplication) ClosePeriod(period string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	f.closedPeriods[period] = struct{}{}
	return nil
}

// Receipt returns a receipt by id.
func (f *FinanceCashApplication) Receipt(id string) (Receipt, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	receipt, ok := f.receipts[id]
	if !ok {
		return Receipt{}, false
	}
	return *receipt, true
}

// Invoice returns an invoice by id.
func (f *FinanceCashApplication) Invoice(id string) (Invoice, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	invoice, ok := f.invoices[id]
	if !ok {
		return Invoice{}, false
	}
	return *invoice, true
}

// Credit returns the credit balance of one customer and currency. The balance
// is derived from that customer-currency receipt bucket: Available is the sum
// of unapplied remainders, Used is the sum of active applied amounts and
// Refunded is the sum of amounts swept in by bounces.
func (f *FinanceCashApplication) Credit(customerID, currency string) CreditBalance {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	balance := CreditBalance{CustomerID: customerID, Currency: currency}
	for _, receiptID := range f.receiptOrder {
		receipt := f.receipts[receiptID]
		if receipt.CustomerID != customerID || receipt.Currency != currency {
			continue
		}
		balance.Available += receipt.Remaining
		balance.Used += receipt.Applied
		balance.Refunded += receipt.Refunded
	}
	return balance
}

// Allocations returns all entries of a receipt in registration order,
// including reversal records.
func (f *FinanceCashApplication) Allocations(receiptID string) []Allocation {
	f.mu.Lock()
	defer f.mu.Unlock()

	entries := make([]Allocation, 0)
	for _, entry := range f.entries {
		if entry.ReceiptID == receiptID {
			entries = append(entries, *entry)
		}
	}
	return entries
}

// ExportAllocations returns every allocation of one customer in registration
// order, including reversal records.
func (f *FinanceCashApplication) ExportAllocations(customerID string) []Allocation {
	f.mu.Lock()
	defer f.mu.Unlock()

	entries := make([]Allocation, 0)
	for _, entry := range f.entries {
		if entry.CustomerID == customerID {
			entries = append(entries, *entry)
		}
	}
	return entries
}
