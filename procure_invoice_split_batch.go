package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInvoice        = errors.New("invalid invoice")
	ErrDuplicateInvoice      = errors.New("invoice already registered")
	ErrInvoiceNotFound       = errors.New("invoice not found")
	ErrInvalidCreditNote     = errors.New("invalid credit note")
	ErrDuplicateCreditNote   = errors.New("credit note already registered")
	ErrCreditNoteNotFound    = errors.New("credit note not found")
	ErrInvalidPurchaseOrder  = errors.New("invalid purchase order")
	ErrThresholdNotMet       = errors.New("window net amount below threshold")
	ErrBatchNotFound         = errors.New("merge batch not found")
	ErrBatchLimit            = errors.New("merge batch limit reached")
	ErrBatchFull             = errors.New("merge batch invoice limit reached")
	ErrBadSnapshot           = errors.New("malformed invoice snapshot")
	ErrDecisionNotRegistered = errors.New("no decision recorded")
)

// Invoice lifecycle states.
const (
	InvoiceStatusRegistered = "registered"
	InvoiceStatusMerged     = "merged"
	InvoiceStatusReleased   = "released"
)

// Credit note lifecycle states.
const (
	CreditStatusApplied = "applied"
)

// Merge batch states.
const (
	BatchOpen   = "open"
	BatchClosed = "closed"
)

// SplitBatchConfig carries the window, the threshold and the hard limits.
type SplitBatchConfig struct {
	WindowHours                int
	ThresholdCents             int64
	MaxInvoicesPerBatch        int
	MaxBatchesPerPurchaseOrder int
}

// Invoice is one supplier invoice submitted for split detection.
type Invoice struct {
	SupplierID    string
	InvoiceNo     string
	PurchaseOrder string
	AmountCents   int64
	Currency      string
	ReceivedAt    time.Time
}

// InvoiceRecord is the ledger entry of one registered invoice.
type InvoiceRecord struct {
	SupplierID    string
	InvoiceNo     string
	PurchaseOrder string
	AmountCents   int64
	Currency      string
	ReceivedAt    time.Time
	Status        string
	BatchID       string
}

// CreditNote offsets the accumulated net amount of one purchase order.
type CreditNote struct {
	SupplierID    string
	NoteNo        string
	PurchaseOrder string
	AmountCents   int64
	Currency      string
	ReceivedAt    time.Time
}

// CreditRecord is the ledger entry of one registered credit note.
type CreditRecord struct {
	SupplierID    string
	NoteNo        string
	PurchaseOrder string
	AmountCents   int64
	Currency      string
	ReceivedAt    time.Time
	Status        string
}

// WindowAggregate is the net amount of one purchase order inside one window.
type WindowAggregate struct {
	PurchaseOrder     string
	WindowStart       time.Time
	WindowEnd         time.Time
	InvoiceTotalCents int64
	CreditTotalCents  int64
	NetCents          int64
	InvoiceCount      int
	CreditCount       int
}

// MergeBatch is one merged approval batch of invoices.
type MergeBatch struct {
	BatchID       string
	PurchaseOrder string
	State         string
	InvoiceNos    []string
	CreatedAt     time.Time
	ClosedAt      time.Time
}

// Decision is the split decision for one purchase order at one time.
type Decision struct {
	PurchaseOrder  string
	EvaluatedAt    time.Time
	WindowStart    time.Time
	WindowEnd      time.Time
	NetCents       int64
	ThresholdCents int64
	Triggered      bool
	BatchID        string
	InvoiceNos     []string
}

// ProcureInvoiceSplitBatch detects split purchases over a rolling window.
type ProcureInvoiceSplitBatch struct {
	cfg SplitBatchConfig
	now time.Time
}

// NewProcureInvoiceSplitBatch builds an empty ledger with the given limits.
func NewProcureInvoiceSplitBatch(cfg SplitBatchConfig) *ProcureInvoiceSplitBatch {
	return &ProcureInvoiceSplitBatch{cfg: cfg}
}

// Config returns the window, threshold and limits of the module.
func (m *ProcureInvoiceSplitBatch) Config() SplitBatchConfig {
	return m.cfg
}

// SetNow moves the module clock used for default evaluation times.
func (m *ProcureInvoiceSplitBatch) SetNow(now time.Time) {
	m.now = now
}

// RegisterInvoice checks the unique key and accumulates the invoice.
func (m *ProcureInvoiceSplitBatch) RegisterInvoice(inv Invoice) (InvoiceRecord, error) {
	return InvoiceRecord{}, errNotImplemented
}

// RegisterCreditNote registers a credit note that offsets the net amount.
func (m *ProcureInvoiceSplitBatch) RegisterCreditNote(cn CreditNote) (CreditRecord, error) {
	return CreditRecord{}, errNotImplemented
}

// LookupInvoice returns one invoice by supplier and invoice number.
func (m *ProcureInvoiceSplitBatch) LookupInvoice(supplierID, invoiceNo string) (InvoiceRecord, bool) {
	return InvoiceRecord{}, false
}

// LookupCreditNote returns one credit note by supplier and note number.
func (m *ProcureInvoiceSplitBatch) LookupCreditNote(supplierID, noteNo string) (CreditRecord, bool) {
	return CreditRecord{}, false
}

// Aggregate sums the net amount of one purchase order in the window ending at at.
func (m *ProcureInvoiceSplitBatch) Aggregate(purchaseOrder string, at time.Time) (WindowAggregate, error) {
	return WindowAggregate{}, errNotImplemented
}

// Decide reports whether the window net amount reaches the threshold.
func (m *ProcureInvoiceSplitBatch) Decide(purchaseOrder string, at time.Time) (Decision, error) {
	return Decision{}, errNotImplemented
}

// OpenBatch opens one merged approval batch for the purchase order.
func (m *ProcureInvoiceSplitBatch) OpenBatch(purchaseOrder string, at time.Time) (MergeBatch, error) {
	return MergeBatch{}, errNotImplemented
}

// CloseBatch closes one merge batch and freezes its invoice list.
func (m *ProcureInvoiceSplitBatch) CloseBatch(batchID string, at time.Time) (MergeBatch, error) {
	return MergeBatch{}, errNotImplemented
}

// BatchFor returns the open merge batch of one purchase order.
func (m *ProcureInvoiceSplitBatch) BatchFor(purchaseOrder string) (MergeBatch, bool) {
	return MergeBatch{}, false
}

// Batches returns every merge batch of one purchase order in creation order.
func (m *ProcureInvoiceSplitBatch) Batches(purchaseOrder string) []MergeBatch {
	return nil
}

// BatchInvoices returns the invoice numbers of one merge batch in ascending order.
func (m *ProcureInvoiceSplitBatch) BatchInvoices(batchID string) []string {
	return nil
}

// DecisionFor returns the last recorded decision of one purchase order.
func (m *ProcureInvoiceSplitBatch) DecisionFor(purchaseOrder string) (Decision, bool) {
	return Decision{}, false
}

// Snapshot serialises invoices, credit notes, batches and decisions.
func (m *ProcureInvoiceSplitBatch) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (m *ProcureInvoiceSplitBatch) Restore(data []byte) error {
	return errNotImplemented
}
