package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidLine      = errors.New("invalid purchase order line")
	ErrLineExists       = errors.New("purchase order line already exists")
	ErrPOLineNotFound   = errors.New("purchase order line not found")
	ErrInvalidReceipt   = errors.New("invalid receipt line")
	ErrInvalidInvoice   = errors.New("invalid invoice")
	ErrInvoiceTooLarge  = errors.New("invoice exceeds line limit")
	ErrCaseNotFound     = errors.New("match case not found")
	ErrCaseState        = errors.New("match case state conflict")
	ErrExceptionMissing = errors.New("exception line not found")
	ErrExceptionOpen    = errors.New("exception line still open")
	ErrNoPayableLines   = errors.New("no payable invoice line")
	ErrInvalidCredit    = errors.New("invalid credit note")
	ErrBadSnapshot      = errors.New("malformed procure snapshot")
)

// Match case states.
const (
	CaseStateReceived         = "received"
	CaseStateMatching         = "matching"
	CaseStateMatched          = "matched"
	CaseStateException        = "exception"
	CaseStatePaymentCandidate = "payment_candidate"
)

// Line result states.
const (
	LineStateMatched   = "matched"
	LineStateException = "exception"
	LineStateApproved  = "approved"
)

// Exception states.
const (
	ExceptionStateOpen     = "open"
	ExceptionStateResolved = "resolved"
)

// Exception kinds.
const (
	ExceptionKindQuantity           = "quantity"
	ExceptionKindPrice              = "price"
	ExceptionKindQuantityAndPrice   = "quantity_and_price"
	ExceptionResolutionAccept       = "accept"
	ExceptionResolutionReject       = "reject"
	DefaultMaxInvoiceLines          = 1000
	DefaultPriceToleranceBasisPoint = 0
)

// Tolerance is the per-category quantity and price allowance.
type Tolerance struct {
	Category string
	Quantity int
	PriceBPS int
}

// MatchConfig carries per-category tolerances and the invoice line hard limit.
type MatchConfig struct {
	Tolerances      []Tolerance
	MaxInvoiceLines int
}

// PurchaseOrderLine is one anchored purchase order line.
type PurchaseOrderLine struct {
	POLineID       string
	POID           string
	Category       string
	OrderedQty     int
	UnitPriceCents int64
}

// ReceiptLine is one receipt against a purchase order line.
type ReceiptLine struct {
	ReceiptID   string
	POLineID    string
	ReceivedQty int
	ReversedQty int
	ReceivedAt  time.Time
}

// InvoiceLine is one line submitted on an invoice.
type InvoiceLine struct {
	LineNo         int
	POLineID       string
	Category       string
	Quantity       int
	UnitPriceCents int64
}

// Invoice is one submitted supplier invoice.
type Invoice struct {
	InvoiceKey string
	Supplier   string
	Lines      []InvoiceLine
	CreditOf   string
}

// LineResult is the frozen match result of one invoice line.
type LineResult struct {
	LineNo            int
	POLineID          string
	Category          string
	InvoicedQty       int
	ReceivedQty       int
	InvoicePriceCents int64
	POPriceCents      int64
	PriceDeltaBPS     int64
	State             string
	Reason            string
}

// ExceptionLine is one suspended line that needs disposition.
type ExceptionLine struct {
	ExceptionID string
	CaseID      string
	InvoiceKey  string
	LineNo      int
	Kind        string
	State       string
	Resolution  string
}

// MatchCase is the matching file of one invoice.
type MatchCase struct {
	CaseID           string
	InvoiceKey       string
	Supplier         string
	State            string
	Lines            []LineResult
	Exceptions       []ExceptionLine
	PaymentCandidate bool
	ApprovedLines    []int
	Duplicate        bool
	Version          int
}

// CreditNote is a supplier credit note against an invoice.
type CreditNote struct {
	NoteID      string
	InvoiceKey  string
	AmountCents int64
	LineNos     []int
}

// ProcureThreeWayMatch owns purchase orders, receipts, invoices and match cases.
type ProcureThreeWayMatch struct {
	cfg MatchConfig
}

// NewProcureThreeWayMatch builds an empty matcher with the given configuration.
func NewProcureThreeWayMatch(cfg MatchConfig) *ProcureThreeWayMatch {
	return &ProcureThreeWayMatch{cfg: cfg}
}

// Config returns the configuration the matcher was built with.
func (m *ProcureThreeWayMatch) Config() MatchConfig {
	return m.cfg
}

// AddPurchaseOrderLine registers one purchase order line.
func (m *ProcureThreeWayMatch) AddPurchaseOrderLine(line PurchaseOrderLine) error {
	return errNotImplemented
}

// AddReceiptLine registers one receipt against a purchase order line.
func (m *ProcureThreeWayMatch) AddReceiptLine(receipt ReceiptLine) error {
	return errNotImplemented
}

// ReceiveInvoice records one invoice and returns its match case.
func (m *ProcureThreeWayMatch) ReceiveInvoice(invoice Invoice) (MatchCase, error) {
	return MatchCase{}, errNotImplemented
}

// Match runs the three-way comparison for one received invoice.
func (m *ProcureThreeWayMatch) Match(invoiceKey string) (MatchCase, error) {
	return MatchCase{}, errNotImplemented
}

// ResolveException records the disposition of one exception line.
func (m *ProcureThreeWayMatch) ResolveException(exceptionID, resolution string) (ExceptionLine, error) {
	return ExceptionLine{}, errNotImplemented
}

// Rematch re-evaluates the exception lines of the original match case.
func (m *ProcureThreeWayMatch) Rematch(invoiceKey, caseID string) (MatchCase, error) {
	return MatchCase{}, errNotImplemented
}

// ApprovePayment releases all passing lines of a case to payment.
func (m *ProcureThreeWayMatch) ApprovePayment(caseID string) (MatchCase, error) {
	return MatchCase{}, errNotImplemented
}

// LineResults returns the frozen line results of one case.
func (m *ProcureThreeWayMatch) LineResults(caseID string) ([]LineResult, error) {
	return nil, errNotImplemented
}

// Exceptions returns the exception lines of one case.
func (m *ProcureThreeWayMatch) Exceptions(caseID string) ([]ExceptionLine, error) {
	return nil, errNotImplemented
}

// CaseFor returns the match case of one invoice key.
func (m *ProcureThreeWayMatch) CaseFor(invoiceKey string) (MatchCase, bool) {
	return MatchCase{}, false
}

// PaymentCandidates returns invoice keys with at least one payable line.
func (m *ProcureThreeWayMatch) PaymentCandidates() []string {
	return nil
}

// ApplyCreditNote offsets a matched invoice with a supplier credit note.
func (m *ProcureThreeWayMatch) ApplyCreditNote(note CreditNote) (MatchCase, error) {
	return MatchCase{}, errNotImplemented
}

// Snapshot serialises purchase lines, receipts, invoices and match cases.
func (m *ProcureThreeWayMatch) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the matcher content with a snapshot payload.
func (m *ProcureThreeWayMatch) Restore(data []byte) error {
	return errNotImplemented
}
