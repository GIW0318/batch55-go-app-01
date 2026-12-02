package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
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

// defaultWindowHours is the fixed rolling window required by the spec.
const defaultWindowHours = 168

// snapshotVersion marks the on-disk snapshot shape understood by Restore.
const snapshotVersion = 1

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

// StatementLine is one invoice row on the per-purchase-order window statement.
type StatementLine struct {
	SupplierID    string    `json:"supplier_id"`
	InvoiceNo     string    `json:"invoice_no"`
	PurchaseOrder string    `json:"purchase_order"`
	AmountCents   int64     `json:"amount_cents"`
	Currency      string    `json:"currency"`
	ReceivedAt    time.Time `json:"received_at"`
	InWindow      bool      `json:"in_window"`
	Status        string    `json:"status"`
	Merged        bool      `json:"merged"`
	BatchID       string    `json:"batch_id"`
}

// CreditStatementLine is one credit note row on the window statement.
type CreditStatementLine struct {
	SupplierID    string    `json:"supplier_id"`
	NoteNo        string    `json:"note_no"`
	PurchaseOrder string    `json:"purchase_order"`
	AmountCents   int64     `json:"amount_cents"`
	Currency      string    `json:"currency"`
	ReceivedAt    time.Time `json:"received_at"`
	InWindow      bool      `json:"in_window"`
}

// WindowStatement is the finance reconciliation sheet expanded per purchase order.
type WindowStatement struct {
	PurchaseOrder     string                `json:"purchase_order"`
	EvaluatedAt       time.Time             `json:"evaluated_at"`
	WindowStart       time.Time             `json:"window_start"`
	WindowEnd         time.Time             `json:"window_end"`
	WindowHours       int                   `json:"window_hours"`
	ThresholdCents    int64                 `json:"threshold_cents"`
	InvoiceTotalCents int64                 `json:"invoice_total_cents"`
	CreditTotalCents  int64                 `json:"credit_total_cents"`
	NetCents          int64                 `json:"net_cents"`
	InvoiceCount      int                   `json:"invoice_count"`
	CreditCount       int                   `json:"credit_count"`
	ThresholdMet      bool                  `json:"threshold_met"`
	Triggered         bool                  `json:"triggered"`
	BatchID           string                `json:"batch_id"`
	BatchState        string                `json:"batch_state"`
	Batches           []MergeBatch          `json:"batches"`
	Lines             []StatementLine       `json:"lines"`
	CreditLines       []CreditStatementLine `json:"credit_lines"`
}

// BatchStatementCheck cross-validates one batch against the statement rows.
type BatchStatementCheck struct {
	BatchID               string   `json:"batch_id"`
	State                 string   `json:"state"`
	BatchInvoiceCount     int      `json:"batch_invoice_count"`
	StatementInvoiceCount int      `json:"statement_invoice_count"`
	Matches               bool     `json:"matches"`
	MissingInStatement    []string `json:"missing_in_statement"`
	ExtraInStatement      []string `json:"extra_in_statement"`
}

// StatementCheck is the mutual cross-check result of a window statement.
type StatementCheck struct {
	PurchaseOrder string                `json:"purchase_order"`
	EvaluatedAt   time.Time             `json:"evaluated_at"`
	OK            bool                  `json:"ok"`
	Issues        []string              `json:"issues"`
	BatchChecks   []BatchStatementCheck `json:"batch_checks"`
}

// snapshotFile is the durable shape of the whole ledger.
type snapshotFile struct {
	Version     int                 `json:"version"`
	Config      SplitBatchConfig    `json:"config"`
	BatchSeq    int                 `json:"batch_seq"`
	Invoices    []InvoiceRecord     `json:"invoices"`
	Credits     []CreditRecord      `json:"credits"`
	Batches     []MergeBatch        `json:"batches"`
	OpenBatches map[string]string   `json:"open_batches"`
	Decisions   map[string]Decision `json:"decisions"`
}

// ProcureInvoiceSplitBatch detects split purchases over a rolling window.
type ProcureInvoiceSplitBatch struct {
	mu  sync.Mutex
	cfg SplitBatchConfig
	now time.Time

	invoiceByKey map[string]*InvoiceRecord
	invoiceKeys  []string

	creditByKey map[string]*CreditRecord
	creditKeys  []string

	batches    map[string]*MergeBatch
	batchOrder []string

	openBatchByPO map[string]string
	batchesByPO   map[string][]string

	decisions map[string]Decision

	batchSeq int
}

// NewProcureInvoiceSplitBatch builds an empty ledger with the given limits.
func NewProcureInvoiceSplitBatch(cfg SplitBatchConfig) *ProcureInvoiceSplitBatch {
	return &ProcureInvoiceSplitBatch{
		cfg:           cfg,
		invoiceByKey:  make(map[string]*InvoiceRecord),
		creditByKey:   make(map[string]*CreditRecord),
		batches:       make(map[string]*MergeBatch),
		openBatchByPO: make(map[string]string),
		batchesByPO:   make(map[string][]string),
		decisions:     make(map[string]Decision),
	}
}

// Config returns the window, threshold and limits of the module.
func (m *ProcureInvoiceSplitBatch) Config() SplitBatchConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// SetNow moves the module clock used for default evaluation times.
func (m *ProcureInvoiceSplitBatch) SetNow(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.now = now
}

func invoiceUniqueKey(supplierID, invoiceNo string) string {
	return supplierID + "\x00" + invoiceNo
}

func creditUniqueKey(supplierID, noteNo string) string {
	return supplierID + "\x00" + noteNo
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func (m *ProcureInvoiceSplitBatch) windowHours() int {
	if m.cfg.WindowHours > 0 {
		return m.cfg.WindowHours
	}
	return defaultWindowHours
}

// effectiveTime falls back to the module clock (or wall clock) for a zero time.
func (m *ProcureInvoiceSplitBatch) effectiveTime(at time.Time) time.Time {
	if !at.IsZero() {
		return at
	}
	if !m.now.IsZero() {
		return m.now
	}
	return time.Now()
}

// withinWindow reports whether t lies in the inclusive [start, end] window.
func withinWindow(t, start, end time.Time) bool {
	return !t.Before(start) && !t.After(end)
}

func cloneBatch(batch *MergeBatch) MergeBatch {
	copyBatch := *batch
	if batch.InvoiceNos != nil {
		copyBatch.InvoiceNos = append([]string(nil), batch.InvoiceNos...)
	} else {
		copyBatch.InvoiceNos = nil
	}
	return copyBatch
}

func sortedStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

// RegisterInvoice checks the unique key and accumulates the invoice.
func (m *ProcureInvoiceSplitBatch) RegisterInvoice(inv Invoice) (InvoiceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if isBlank(inv.SupplierID) || isBlank(inv.InvoiceNo) || isBlank(inv.PurchaseOrder) ||
		isBlank(inv.Currency) || inv.AmountCents <= 0 || inv.ReceivedAt.IsZero() {
		return InvoiceRecord{}, ErrInvalidInvoice
	}

	key := invoiceUniqueKey(inv.SupplierID, inv.InvoiceNo)
	if _, exists := m.invoiceByKey[key]; exists {
		return InvoiceRecord{}, ErrDuplicateInvoice
	}

	record := &InvoiceRecord{
		SupplierID:    inv.SupplierID,
		InvoiceNo:     inv.InvoiceNo,
		PurchaseOrder: inv.PurchaseOrder,
		AmountCents:   inv.AmountCents,
		Currency:      inv.Currency,
		ReceivedAt:    inv.ReceivedAt,
		Status:        InvoiceStatusRegistered,
	}
	m.invoiceByKey[key] = record
	m.invoiceKeys = append(m.invoiceKeys, key)

	// Registration projects the ledger onto the rolling window at the invoice
	// receive instant so a crossing invoice opens the merge batch immediately.
	if _, err := m.evaluateLocked(inv.PurchaseOrder, inv.ReceivedAt); err != nil {
		return *record, err
	}
	return *record, nil
}

// RegisterCreditNote registers a credit note that offsets the net amount.
func (m *ProcureInvoiceSplitBatch) RegisterCreditNote(cn CreditNote) (CreditRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if isBlank(cn.SupplierID) || isBlank(cn.NoteNo) || isBlank(cn.PurchaseOrder) || cn.AmountCents <= 0 {
		return CreditRecord{}, ErrInvalidCreditNote
	}

	key := creditUniqueKey(cn.SupplierID, cn.NoteNo)
	if _, exists := m.creditByKey[key]; exists {
		return CreditRecord{}, ErrDuplicateCreditNote
	}

	record := &CreditRecord{
		SupplierID:    cn.SupplierID,
		NoteNo:        cn.NoteNo,
		PurchaseOrder: cn.PurchaseOrder,
		AmountCents:   cn.AmountCents,
		Currency:      cn.Currency,
		ReceivedAt:    cn.ReceivedAt,
		Status:        CreditStatusApplied,
	}
	m.creditByKey[key] = record
	m.creditKeys = append(m.creditKeys, key)
	return *record, nil
}

// LookupInvoice returns one invoice by supplier and invoice number.
func (m *ProcureInvoiceSplitBatch) LookupInvoice(supplierID, invoiceNo string) (InvoiceRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.invoiceByKey[invoiceUniqueKey(supplierID, invoiceNo)]
	if !ok {
		return InvoiceRecord{}, false
	}
	return *record, true
}

// LookupCreditNote returns one credit note by supplier and note number.
func (m *ProcureInvoiceSplitBatch) LookupCreditNote(supplierID, noteNo string) (CreditRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	record, ok := m.creditByKey[creditUniqueKey(supplierID, noteNo)]
	if !ok {
		return CreditRecord{}, false
	}
	return *record, true
}

// aggregateLocked sums the window net amount; caller holds m.mu.
func (m *ProcureInvoiceSplitBatch) aggregateLocked(purchaseOrder string, at time.Time) WindowAggregate {
	end := at
	start := at.Add(-time.Duration(m.windowHours()) * time.Hour)

	agg := WindowAggregate{
		PurchaseOrder: purchaseOrder,
		WindowStart:   start,
		WindowEnd:     end,
	}

	for _, key := range m.invoiceKeys {
		record := m.invoiceByKey[key]
		if record.PurchaseOrder != purchaseOrder {
			continue
		}
		if withinWindow(record.ReceivedAt, start, end) {
			agg.InvoiceTotalCents += record.AmountCents
			agg.InvoiceCount++
		}
	}

	for _, key := range m.creditKeys {
		record := m.creditByKey[key]
		if record.PurchaseOrder != purchaseOrder {
			continue
		}
		if withinWindow(record.ReceivedAt, start, end) {
			agg.CreditTotalCents += record.AmountCents
			agg.CreditCount++
		}
	}

	agg.NetCents = agg.InvoiceTotalCents - agg.CreditTotalCents
	return agg
}

// Aggregate sums the net amount of one purchase order in the window ending at at.
func (m *ProcureInvoiceSplitBatch) Aggregate(purchaseOrder string, at time.Time) (WindowAggregate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if isBlank(purchaseOrder) {
		return WindowAggregate{}, ErrInvalidPurchaseOrder
	}
	at = m.effectiveTime(at)
	return m.aggregateLocked(purchaseOrder, at), nil
}

// windowInvoicesLocked returns the purchase-order invoices inside the window.
// Caller holds m.mu; records are returned in receive-time order.
func (m *ProcureInvoiceSplitBatch) windowInvoicesLocked(purchaseOrder string, start, end time.Time) []*InvoiceRecord {
	records := make([]*InvoiceRecord, 0)
	for _, key := range m.invoiceKeys {
		record := m.invoiceByKey[key]
		if record.PurchaseOrder != purchaseOrder {
			continue
		}
		if withinWindow(record.ReceivedAt, start, end) {
			records = append(records, record)
		}
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].ReceivedAt.Equal(records[j].ReceivedAt) {
			return records[i].InvoiceNo < records[j].InvoiceNo
		}
		return records[i].ReceivedAt.Before(records[j].ReceivedAt)
	})
	return records
}

// ensureTriggerBatchLocked attaches the unmerged in-window invoices to the
// singleton open batch of the purchase order, creating one when needed.
// Caller holds m.mu.
func (m *ProcureInvoiceSplitBatch) ensureTriggerBatchLocked(purchaseOrder string, at time.Time, agg WindowAggregate) (*MergeBatch, error) {
	inWindow := m.windowInvoicesLocked(purchaseOrder, agg.WindowStart, agg.WindowEnd)

	candidates := make([]*InvoiceRecord, 0)
	for _, record := range inWindow {
		if record.BatchID == "" && record.Status != InvoiceStatusMerged {
			candidates = append(candidates, record)
		}
	}

	if openID := m.openBatchByPO[purchaseOrder]; openID != "" {
		batch := m.batches[openID]
		if batch != nil && batch.State == BatchOpen {
			for _, record := range candidates {
				if m.cfg.MaxInvoicesPerBatch > 0 && len(batch.InvoiceNos) >= m.cfg.MaxInvoicesPerBatch {
					return nil, ErrBatchFull
				}
				batch.InvoiceNos = append(batch.InvoiceNos, record.InvoiceNo)
				record.Status = InvoiceStatusMerged
				record.BatchID = batch.BatchID
			}
			batch.InvoiceNos = sortedStrings(batch.InvoiceNos)
			return batch, nil
		}
		delete(m.openBatchByPO, purchaseOrder)
	}

	if m.cfg.MaxBatchesPerPurchaseOrder > 0 && len(m.batchesByPO[purchaseOrder]) >= m.cfg.MaxBatchesPerPurchaseOrder {
		return nil, ErrBatchLimit
	}

	memberNos := make([]string, 0, len(candidates))
	for _, record := range candidates {
		memberNos = append(memberNos, record.InvoiceNo)
	}
	if m.cfg.MaxInvoicesPerBatch > 0 && len(memberNos) > m.cfg.MaxInvoicesPerBatch {
		return nil, ErrBatchFull
	}

	m.batchSeq++
	batchID := fmt.Sprintf("BATCH-%06d", m.batchSeq)
	batch := &MergeBatch{
		BatchID:       batchID,
		PurchaseOrder: purchaseOrder,
		State:         BatchOpen,
		InvoiceNos:    sortedStrings(memberNos),
		CreatedAt:     at,
	}
	m.batches[batchID] = batch
	m.batchOrder = append(m.batchOrder, batchID)
	m.batchesByPO[purchaseOrder] = append(m.batchesByPO[purchaseOrder], batchID)
	m.openBatchByPO[purchaseOrder] = batchID

	for _, record := range candidates {
		record.Status = InvoiceStatusMerged
		record.BatchID = batchID
	}
	return batch, nil
}

// evaluateLocked runs the threshold decision and projects it onto the batch
// ledger. Caller holds m.mu.
func (m *ProcureInvoiceSplitBatch) evaluateLocked(purchaseOrder string, at time.Time) (Decision, error) {
	agg := m.aggregateLocked(purchaseOrder, at)
	threshold := m.cfg.ThresholdCents
	triggered := agg.NetCents >= threshold

	decision := Decision{
		PurchaseOrder:  purchaseOrder,
		EvaluatedAt:    at,
		WindowStart:    agg.WindowStart,
		WindowEnd:      agg.WindowEnd,
		NetCents:       agg.NetCents,
		ThresholdCents: threshold,
		Triggered:      triggered,
		InvoiceNos:     []string{},
	}

	if triggered {
		batch, err := m.ensureTriggerBatchLocked(purchaseOrder, at, agg)
		if err != nil {
			return decision, err
		}
		decision.BatchID = batch.BatchID
		decision.InvoiceNos = append([]string(nil), batch.InvoiceNos...)
	}

	stored := decision
	stored.InvoiceNos = append([]string(nil), decision.InvoiceNos...)
	m.decisions[purchaseOrder] = stored
	return decision, nil
}

// Decide reports whether the window net amount reaches the threshold.
func (m *ProcureInvoiceSplitBatch) Decide(purchaseOrder string, at time.Time) (Decision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if isBlank(purchaseOrder) {
		return Decision{}, ErrInvalidPurchaseOrder
	}
	at = m.effectiveTime(at)
	return m.evaluateLocked(purchaseOrder, at)
}

// OpenBatch opens one merged approval batch for the purchase order.
func (m *ProcureInvoiceSplitBatch) OpenBatch(purchaseOrder string, at time.Time) (MergeBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if isBlank(purchaseOrder) {
		return MergeBatch{}, ErrInvalidPurchaseOrder
	}
	at = m.effectiveTime(at)

	// The singleton open batch is returned verbatim on repeated opens so the
	// batch id and the invoice list stay stable.
	if openID := m.openBatchByPO[purchaseOrder]; openID != "" {
		if batch := m.batches[openID]; batch != nil && batch.State == BatchOpen {
			return cloneBatch(batch), nil
		}
		delete(m.openBatchByPO, purchaseOrder)
	}

	agg := m.aggregateLocked(purchaseOrder, at)
	if agg.NetCents < m.cfg.ThresholdCents {
		return MergeBatch{}, ErrThresholdNotMet
	}

	if _, err := m.evaluateLocked(purchaseOrder, at); err != nil {
		return MergeBatch{}, err
	}
	if openID := m.openBatchByPO[purchaseOrder]; openID != "" {
		if batch := m.batches[openID]; batch != nil {
			return cloneBatch(batch), nil
		}
	}
	return MergeBatch{}, ErrThresholdNotMet
}

// CloseBatch closes one merge batch and freezes its invoice list.
func (m *ProcureInvoiceSplitBatch) CloseBatch(batchID string, at time.Time) (MergeBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch := m.batches[batchID]
	if batch == nil {
		return MergeBatch{}, ErrBatchNotFound
	}

	// Repeated close is idempotent and never rewrites the frozen close time
	// or the invoice list.
	if batch.State == BatchClosed {
		return cloneBatch(batch), nil
	}

	batch.State = BatchClosed
	batch.ClosedAt = m.effectiveTime(at)
	if openID := m.openBatchByPO[batch.PurchaseOrder]; openID == batchID {
		delete(m.openBatchByPO, batch.PurchaseOrder)
	}
	return cloneBatch(batch), nil
}

// BatchFor returns the open merge batch of one purchase order.
func (m *ProcureInvoiceSplitBatch) BatchFor(purchaseOrder string) (MergeBatch, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	openID, ok := m.openBatchByPO[purchaseOrder]
	if !ok {
		return MergeBatch{}, false
	}
	batch := m.batches[openID]
	if batch == nil || batch.State != BatchOpen {
		return MergeBatch{}, false
	}
	return cloneBatch(batch), true
}

// Batches returns every merge batch of one purchase order in creation order.
func (m *ProcureInvoiceSplitBatch) Batches(purchaseOrder string) []MergeBatch {
	m.mu.Lock()
	defer m.mu.Unlock()

	ids := m.batchesByPO[purchaseOrder]
	if len(ids) == 0 {
		return nil
	}
	result := make([]MergeBatch, 0, len(ids))
	for _, id := range ids {
		if batch := m.batches[id]; batch != nil {
			result = append(result, cloneBatch(batch))
		}
	}
	return result
}

// BatchInvoices returns the invoice numbers of one merge batch in ascending order.
func (m *ProcureInvoiceSplitBatch) BatchInvoices(batchID string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch := m.batches[batchID]
	if batch == nil {
		return nil
	}
	return sortedStrings(batch.InvoiceNos)
}

// DecisionFor returns the last recorded decision of one purchase order.
func (m *ProcureInvoiceSplitBatch) DecisionFor(purchaseOrder string) (Decision, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	decision, ok := m.decisions[purchaseOrder]
	if !ok {
		return Decision{}, false
	}
	decision.InvoiceNos = append([]string(nil), decision.InvoiceNos...)
	return decision, true
}

// Statement builds the per-purchase-order window reconciliation sheet at at.
// It is a read-only view: it never opens or mutates a batch.
func (m *ProcureInvoiceSplitBatch) Statement(purchaseOrder string, at time.Time) (WindowStatement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if isBlank(purchaseOrder) {
		return WindowStatement{}, ErrInvalidPurchaseOrder
	}
	at = m.effectiveTime(at)
	agg := m.aggregateLocked(purchaseOrder, at)

	statement := WindowStatement{
		PurchaseOrder:     purchaseOrder,
		EvaluatedAt:       at,
		WindowStart:       agg.WindowStart,
		WindowEnd:         agg.WindowEnd,
		WindowHours:       m.windowHours(),
		ThresholdCents:    m.cfg.ThresholdCents,
		InvoiceTotalCents: agg.InvoiceTotalCents,
		CreditTotalCents:  agg.CreditTotalCents,
		NetCents:          agg.NetCents,
		InvoiceCount:      agg.InvoiceCount,
		CreditCount:       agg.CreditCount,
		ThresholdMet:      agg.NetCents >= m.cfg.ThresholdCents,
		Triggered:         agg.NetCents >= m.cfg.ThresholdCents,
		Lines:             []StatementLine{},
		CreditLines:       []CreditStatementLine{},
		Batches:           []MergeBatch{},
	}

	allInvoices := make([]*InvoiceRecord, 0)
	for _, key := range m.invoiceKeys {
		record := m.invoiceByKey[key]
		if record.PurchaseOrder == purchaseOrder {
			allInvoices = append(allInvoices, record)
		}
	}
	sort.SliceStable(allInvoices, func(i, j int) bool {
		if allInvoices[i].ReceivedAt.Equal(allInvoices[j].ReceivedAt) {
			return allInvoices[i].InvoiceNo < allInvoices[j].InvoiceNo
		}
		return allInvoices[i].ReceivedAt.Before(allInvoices[j].ReceivedAt)
	})
	for _, record := range allInvoices {
		inWindow := withinWindow(record.ReceivedAt, agg.WindowStart, agg.WindowEnd)
		statement.Lines = append(statement.Lines, StatementLine{
			SupplierID:    record.SupplierID,
			InvoiceNo:     record.InvoiceNo,
			PurchaseOrder: record.PurchaseOrder,
			AmountCents:   record.AmountCents,
			Currency:      record.Currency,
			ReceivedAt:    record.ReceivedAt,
			InWindow:      inWindow,
			Status:        record.Status,
			Merged:        record.BatchID != "",
			BatchID:       record.BatchID,
		})
	}

	allCredits := make([]*CreditRecord, 0)
	for _, key := range m.creditKeys {
		record := m.creditByKey[key]
		if record.PurchaseOrder == purchaseOrder {
			allCredits = append(allCredits, record)
		}
	}
	sort.SliceStable(allCredits, func(i, j int) bool {
		if allCredits[i].ReceivedAt.Equal(allCredits[j].ReceivedAt) {
			return allCredits[i].NoteNo < allCredits[j].NoteNo
		}
		return allCredits[i].ReceivedAt.Before(allCredits[j].ReceivedAt)
	})
	for _, record := range allCredits {
		statement.CreditLines = append(statement.CreditLines, CreditStatementLine{
			SupplierID:    record.SupplierID,
			NoteNo:        record.NoteNo,
			PurchaseOrder: record.PurchaseOrder,
			AmountCents:   record.AmountCents,
			Currency:      record.Currency,
			ReceivedAt:    record.ReceivedAt,
			InWindow:      withinWindow(record.ReceivedAt, agg.WindowStart, agg.WindowEnd),
		})
	}

	for _, id := range m.batchesByPO[purchaseOrder] {
		if batch := m.batches[id]; batch != nil {
			statement.Batches = append(statement.Batches, cloneBatch(batch))
		}
	}

	if openID := m.openBatchByPO[purchaseOrder]; openID != "" {
		if batch := m.batches[openID]; batch != nil && batch.State == BatchOpen {
			statement.BatchID = batch.BatchID
			statement.BatchState = batch.State
		}
	}
	if statement.BatchID == "" && len(statement.Batches) > 0 {
		latest := statement.Batches[len(statement.Batches)-1]
		statement.BatchID = latest.BatchID
		statement.BatchState = latest.State
	}

	return statement, nil
}

// ReconciliationStatement is an alias of Statement for the finance vocabulary.
func (m *ProcureInvoiceSplitBatch) ReconciliationStatement(purchaseOrder string, at time.Time) (WindowStatement, error) {
	return m.Statement(purchaseOrder, at)
}

// VerifyStatement cross-checks the statement rows against every batch's invoice
// list and the window totals; it returns the per-batch reconciliation result.
func (m *ProcureInvoiceSplitBatch) VerifyStatement(purchaseOrder string, at time.Time) (StatementCheck, error) {
	statement, err := m.Statement(purchaseOrder, at)
	if err != nil {
		return StatementCheck{}, err
	}

	check := StatementCheck{
		PurchaseOrder: purchaseOrder,
		EvaluatedAt:   statement.EvaluatedAt,
		OK:            true,
		Issues:        []string{},
		BatchChecks:   []BatchStatementCheck{},
	}

	if statement.NetCents != statement.InvoiceTotalCents-statement.CreditTotalCents {
		check.OK = false
		check.Issues = append(check.Issues, "net amount does not equal invoice total minus credit total")
	}
	if want := statement.NetCents >= statement.ThresholdCents; want != statement.ThresholdMet {
		check.OK = false
		check.Issues = append(check.Issues, "threshold conclusion is inconsistent with net amount")
	}

	for _, batch := range statement.Batches {
		rowNumbers := make([]string, 0)
		for _, line := range statement.Lines {
			if line.BatchID == batch.BatchID {
				rowNumbers = append(rowNumbers, line.InvoiceNo)
			}
		}
		rowNumbers = sortedStrings(rowNumbers)
		batchNumbers := sortedStrings(batch.InvoiceNos)

		batchCheck := BatchStatementCheck{
			BatchID:               batch.BatchID,
			State:                 batch.State,
			BatchInvoiceCount:     len(batchNumbers),
			StatementInvoiceCount: len(rowNumbers),
			MissingInStatement:    []string{},
			ExtraInStatement:      []string{},
		}
		rowSet := make(map[string]bool, len(rowNumbers))
		for _, no := range rowNumbers {
			rowSet[no] = true
		}
		batchSet := make(map[string]bool, len(batchNumbers))
		for _, no := range batchNumbers {
			batchSet[no] = true
			if !rowSet[no] {
				batchCheck.MissingInStatement = append(batchCheck.MissingInStatement, no)
			}
		}
		for _, no := range rowNumbers {
			if !batchSet[no] {
				batchCheck.ExtraInStatement = append(batchCheck.ExtraInStatement, no)
			}
		}
		batchCheck.Matches = len(batchCheck.MissingInStatement) == 0 && len(batchCheck.ExtraInStatement) == 0
		if !batchCheck.Matches {
			check.OK = false
			check.Issues = append(check.Issues, fmt.Sprintf("batch %s invoice list does not match statement rows", batch.BatchID))
		}
		check.BatchChecks = append(check.BatchChecks, batchCheck)
	}

	return check, nil
}

// formatCents renders cents as a yuan amount with two decimals.
func formatCents(cents int64) string {
	negative := cents < 0
	if negative {
		cents = -cents
	}
	yuan := cents / 100
	rem := cents % 100
	sign := ""
	if negative {
		sign = "-"
	}
	return fmt.Sprintf("%s%d.%02d", sign, yuan, rem)
}

// RenderWindowStatement renders the reconciliation sheet as deterministic text.
func RenderWindowStatement(st WindowStatement) string {
	var builder strings.Builder
	builder.WriteString("窗口对账单 / Window Reconciliation Statement\n")
	fmt.Fprintf(&builder, "采购单 PurchaseOrder: %s\n", st.PurchaseOrder)
	fmt.Fprintf(&builder, "评估时刻 EvaluatedAt: %s\n", st.EvaluatedAt.UTC().Format(time.RFC3339Nano))
	fmt.Fprintf(&builder, "窗口 Window: %s .. %s (%dh, 闭区间)\n",
		st.WindowStart.UTC().Format(time.RFC3339Nano),
		st.WindowEnd.UTC().Format(time.RFC3339Nano), st.WindowHours)
	builder.WriteString("发票明细 Invoices:\n")
	fmt.Fprintf(&builder, "  %-10s %-12s %-24s %-14s %-5s %-6s %-10s\n",
		"票号", "供应商", "接收时刻", "金额(元)", "窗口内", "已并入", "批号")
	for _, line := range st.Lines {
		inWindow := "否"
		if line.InWindow {
			inWindow = "是"
		}
		merged := "否"
		batchID := "-"
		if line.Merged {
			merged = "是"
			if line.BatchID != "" {
				batchID = line.BatchID
			}
		}
		fmt.Fprintf(&builder, "  %-10s %-12s %-24s %-14s %-5s %-6s %-10s\n",
			line.InvoiceNo, line.SupplierID, line.ReceivedAt.UTC().Format(time.RFC3339Nano),
			formatCents(line.AmountCents)+" "+line.Currency, inWindow, merged, batchID)
	}
	if len(st.CreditLines) > 0 {
		builder.WriteString("贷项通知 Credit Notes:\n")
		for _, line := range st.CreditLines {
			inWindow := "否"
			if line.InWindow {
				inWindow = "是"
			}
			fmt.Fprintf(&builder, "  %-10s %-12s %-24s -%s %s 窗口内=%s\n",
				line.NoteNo, line.SupplierID, line.ReceivedAt.UTC().Format(time.RFC3339Nano),
				formatCents(line.AmountCents)+" "+line.Currency, "", inWindow)
		}
	}
	conclusion := "未触发(低于阈值)"
	if st.ThresholdMet {
		conclusion = "触发合并(净额≥阈值, 闭区间)"
	}
	batchLine := "-"
	if st.BatchID != "" {
		batchLine = fmt.Sprintf("%s [%s]", st.BatchID, st.BatchState)
	}
	builder.WriteString("表尾 Footer (窗口内口径 Window scope):\n")
	fmt.Fprintf(&builder, "  发票总额 InvoiceTotal: %s (%d 张, 表内共列 %d 张)\n", formatCents(st.InvoiceTotalCents), st.InvoiceCount, len(st.Lines))
	fmt.Fprintf(&builder, "  贷项总额 CreditTotal: %s (%d 笔, 表内共列 %d 笔)\n", formatCents(st.CreditTotalCents), st.CreditCount, len(st.CreditLines))
	fmt.Fprintf(&builder, "  净额 Net: %s\n", formatCents(st.NetCents))
	fmt.Fprintf(&builder, "  阈值 Threshold: %s (闭区间, 达到即触发)\n", formatCents(st.ThresholdCents))
	fmt.Fprintf(&builder, "  阈值结论 Conclusion: %s\n", conclusion)
	fmt.Fprintf(&builder, "  批号 BatchID: %s\n", batchLine)
	return builder.String()
}

// StatementText renders the per-purchase-order reconciliation sheet as text.
func (m *ProcureInvoiceSplitBatch) StatementText(purchaseOrder string, at time.Time) (string, error) {
	statement, err := m.Statement(purchaseOrder, at)
	if err != nil {
		return "", err
	}
	return RenderWindowStatement(statement), nil
}

// Snapshot serialises invoices, credit notes, batches and decisions.
func (m *ProcureInvoiceSplitBatch) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := snapshotFile{
		Version:     snapshotVersion,
		Config:      m.cfg,
		BatchSeq:    m.batchSeq,
		Invoices:    make([]InvoiceRecord, 0, len(m.invoiceKeys)),
		Credits:     make([]CreditRecord, 0, len(m.creditKeys)),
		Batches:     make([]MergeBatch, 0, len(m.batchOrder)),
		OpenBatches: make(map[string]string, len(m.openBatchByPO)),
		Decisions:   make(map[string]Decision, len(m.decisions)),
	}

	for _, key := range m.invoiceKeys {
		snap.Invoices = append(snap.Invoices, *m.invoiceByKey[key])
	}
	for _, key := range m.creditKeys {
		snap.Credits = append(snap.Credits, *m.creditByKey[key])
	}
	for _, id := range m.batchOrder {
		snap.Batches = append(snap.Batches, cloneBatch(m.batches[id]))
	}
	for po, id := range m.openBatchByPO {
		snap.OpenBatches[po] = id
	}
	for po, decision := range m.decisions {
		decision.InvoiceNos = append([]string(nil), decision.InvoiceNos...)
		snap.Decisions[po] = decision
	}

	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the module content with a snapshot payload. The payload is
// fully decoded and validated before the live ledger is touched, so a corrupt
// snapshot leaves the existing ledger intact.
func (m *ProcureInvoiceSplitBatch) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snap.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrBadSnapshot, snap.Version)
	}

	invoiceByKey := make(map[string]*InvoiceRecord, len(snap.Invoices))
	invoiceKeys := make([]string, 0, len(snap.Invoices))
	for index := range snap.Invoices {
		record := snap.Invoices[index]
		if isBlank(record.SupplierID) || isBlank(record.InvoiceNo) || isBlank(record.PurchaseOrder) ||
			isBlank(record.Currency) || record.AmountCents <= 0 || record.ReceivedAt.IsZero() {
			return fmt.Errorf("%w: invalid invoice record at %d", ErrBadSnapshot, index)
		}
		key := invoiceUniqueKey(record.SupplierID, record.InvoiceNo)
		if _, duplicate := invoiceByKey[key]; duplicate {
			return fmt.Errorf("%w: duplicate invoice key in snapshot", ErrBadSnapshot)
		}
		copyRecord := record
		invoiceByKey[key] = &copyRecord
		invoiceKeys = append(invoiceKeys, key)
	}

	creditByKey := make(map[string]*CreditRecord, len(snap.Credits))
	creditKeys := make([]string, 0, len(snap.Credits))
	for index := range snap.Credits {
		record := snap.Credits[index]
		if isBlank(record.SupplierID) || isBlank(record.NoteNo) || isBlank(record.PurchaseOrder) || record.AmountCents <= 0 {
			return fmt.Errorf("%w: invalid credit record at %d", ErrBadSnapshot, index)
		}
		key := creditUniqueKey(record.SupplierID, record.NoteNo)
		if _, duplicate := creditByKey[key]; duplicate {
			return fmt.Errorf("%w: duplicate credit key in snapshot", ErrBadSnapshot)
		}
		copyRecord := record
		creditByKey[key] = &copyRecord
		creditKeys = append(creditKeys, key)
	}

	batches := make(map[string]*MergeBatch, len(snap.Batches))
	batchOrder := make([]string, 0, len(snap.Batches))
	batchesByPO := make(map[string][]string)
	for index := range snap.Batches {
		batch := snap.Batches[index]
		if batch.BatchID == "" || batch.PurchaseOrder == "" ||
			(batch.State != BatchOpen && batch.State != BatchClosed) {
			return fmt.Errorf("%w: invalid batch at %d", ErrBadSnapshot, index)
		}
		if _, duplicate := batches[batch.BatchID]; duplicate {
			return fmt.Errorf("%w: duplicate batch id in snapshot", ErrBadSnapshot)
		}
		batch.InvoiceNos = sortedStrings(batch.InvoiceNos)
		copyBatch := batch
		batches[batch.BatchID] = &copyBatch
		batchOrder = append(batchOrder, batch.BatchID)
		batchesByPO[batch.PurchaseOrder] = append(batchesByPO[batch.PurchaseOrder], batch.BatchID)
	}

	openBatchByPO := make(map[string]string, len(snap.OpenBatches))
	for po, batchID := range snap.OpenBatches {
		batch, ok := batches[batchID]
		if !ok || batch.State != BatchOpen || batch.PurchaseOrder != po {
			return fmt.Errorf("%w: invalid open batch mapping for %s", ErrBadSnapshot, po)
		}
		if _, exists := openBatchByPO[po]; exists {
			return fmt.Errorf("%w: multiple open batches for %s", ErrBadSnapshot, po)
		}
		openBatchByPO[po] = batchID
	}

	for _, key := range invoiceKeys {
		record := invoiceByKey[key]
		if record.BatchID == "" {
			if record.Status == InvoiceStatusMerged {
				return fmt.Errorf("%w: merged invoice without batch", ErrBadSnapshot)
			}
			continue
		}
		batch, ok := batches[record.BatchID]
		if !ok {
			return fmt.Errorf("%w: invoice %s references missing batch %s", ErrBadSnapshot, record.InvoiceNo, record.BatchID)
		}
		if record.Status != InvoiceStatusMerged {
			return fmt.Errorf("%w: invoice %s has batch but status %q", ErrBadSnapshot, record.InvoiceNo, record.Status)
		}
		_ = batch
	}

	for _, batch := range batches {
		for _, invoiceNo := range batch.InvoiceNos {
			matched := false
			for _, key := range invoiceKeys {
				record := invoiceByKey[key]
				if record.InvoiceNo == invoiceNo && record.PurchaseOrder == batch.PurchaseOrder &&
					record.BatchID == batch.BatchID {
					matched = true
					break
				}
			}
			if !matched {
				return fmt.Errorf("%w: batch %s lists invoice %s without ledger linkage", ErrBadSnapshot, batch.BatchID, invoiceNo)
			}
		}
	}

	decisions := make(map[string]Decision, len(snap.Decisions))
	for po, decision := range snap.Decisions {
		decision.InvoiceNos = append([]string(nil), decision.InvoiceNos...)
		decisions[po] = decision
	}

	// All checks passed: atomically replace the live ledger.
	m.cfg = snap.Config
	m.batchSeq = snap.BatchSeq
	m.invoiceByKey = invoiceByKey
	m.invoiceKeys = invoiceKeys
	m.creditByKey = creditByKey
	m.creditKeys = creditKeys
	m.batches = batches
	m.batchOrder = batchOrder
	m.batchesByPO = batchesByPO
	m.openBatchByPO = openBatchByPO
	m.decisions = decisions
	return nil
}
