package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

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

// FinanceCashApplication owns receipts, invoices, allocations and credits.
type FinanceCashApplication struct {
}

// NewFinanceCashApplication creates an empty cash application ledger.
func NewFinanceCashApplication() *FinanceCashApplication {
	return &FinanceCashApplication{}
}

// RegisterReceipt registers one received bank payment.
func (f *FinanceCashApplication) RegisterReceipt(id, customerID, currency string, amount int64) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// RegisterInvoice registers one open customer invoice.
func (f *FinanceCashApplication) RegisterInvoice(id, customerID, currency string, amount int64) (Invoice, error) {
	return Invoice{}, errNotImplemented
}

// SuggestMatch proposes allocations without reserving any balance.
func (f *FinanceCashApplication) SuggestMatch(receiptID string, invoiceIDs []string) ([]MatchSuggestion, error) {
	return nil, errNotImplemented
}

// Apply applies part of a receipt to an invoice.
func (f *FinanceCashApplication) Apply(receiptID, invoiceID string, amount int64, period string) (Allocation, error) {
	return Allocation{}, errNotImplemented
}

// ApplyCredit applies customer credit to an invoice.
func (f *FinanceCashApplication) ApplyCredit(customerID, currency, invoiceID string, amount int64, period string) (Allocation, error) {
	return Allocation{}, errNotImplemented
}

// ReverseAllocation reverses one active allocation with a negative entry.
func (f *FinanceCashApplication) ReverseAllocation(allocationID, reason string) (Allocation, error) {
	return Allocation{}, errNotImplemented
}

// BounceReceipt reverses every active allocation and refunds unapplied cash.
func (f *FinanceCashApplication) BounceReceipt(receiptID string) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// ClosePeriod marks an accounting period as closed.
func (f *FinanceCashApplication) ClosePeriod(period string) error {
	return errNotImplemented
}

// Receipt returns a receipt by id.
func (f *FinanceCashApplication) Receipt(id string) (Receipt, bool) {
	return Receipt{}, false
}

// Invoice returns an invoice by id.
func (f *FinanceCashApplication) Invoice(id string) (Invoice, bool) {
	return Invoice{}, false
}

// Credit returns the credit balance of one customer and currency.
func (f *FinanceCashApplication) Credit(customerID, currency string) CreditBalance {
	return CreditBalance{}
}

// Allocations returns all entries of a receipt in registration order.
func (f *FinanceCashApplication) Allocations(receiptID string) []Allocation {
	return nil
}

// ExportAllocations returns every allocation of one customer.
func (f *FinanceCashApplication) ExportAllocations(customerID string) []Allocation {
	return nil
}
