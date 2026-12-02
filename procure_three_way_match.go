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

	errInvalidResolution = errors.New("invalid exception resolution")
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

const procureSnapshotVersion = 1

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

type caseRecord struct {
	matchCase    MatchCase
	matched      bool
	credits      []CreditNote
	creditByLine map[int]int64
}

// ProcureThreeWayMatch owns purchase orders, receipts, invoices and match cases.
type ProcureThreeWayMatch struct {
	mu              sync.Mutex
	cfg             MatchConfig
	tolerances      map[string]Tolerance
	maxInvoiceLines int
	poLines         map[string]PurchaseOrderLine
	receipts        map[string]ReceiptLine
	invoices        map[string]Invoice
	cases           map[string]*caseRecord
	invToCase       map[string]string
	nextCase        int
}

// NewProcureThreeWayMatch builds an empty matcher with the given configuration.
func NewProcureThreeWayMatch(cfg MatchConfig) *ProcureThreeWayMatch {
	m := &ProcureThreeWayMatch{}
	m.configure(cfg)
	return m
}

func (m *ProcureThreeWayMatch) configure(cfg MatchConfig) {
	m.cfg = cloneMatchConfig(cfg)
	m.tolerances = make(map[string]Tolerance, len(cfg.Tolerances))
	for _, tolerance := range cfg.Tolerances {
		if tolerance.Quantity < 0 {
			tolerance.Quantity = 0
		}
		if tolerance.PriceBPS < 0 {
			tolerance.PriceBPS = 0
		}
		m.tolerances[tolerance.Category] = tolerance
	}
	m.maxInvoiceLines = cfg.MaxInvoiceLines
	if m.maxInvoiceLines <= 0 {
		m.maxInvoiceLines = DefaultMaxInvoiceLines
	}
}

func (m *ProcureThreeWayMatch) ensureInitializedLocked() {
	if m.poLines == nil {
		m.poLines = make(map[string]PurchaseOrderLine)
	}
	if m.receipts == nil {
		m.receipts = make(map[string]ReceiptLine)
	}
	if m.invoices == nil {
		m.invoices = make(map[string]Invoice)
	}
	if m.cases == nil {
		m.cases = make(map[string]*caseRecord)
	}
	if m.invToCase == nil {
		m.invToCase = make(map[string]string)
	}
	if m.tolerances == nil {
		m.tolerances = make(map[string]Tolerance, len(m.cfg.Tolerances))
		for _, tolerance := range m.cfg.Tolerances {
			if tolerance.Quantity < 0 {
				tolerance.Quantity = 0
			}
			if tolerance.PriceBPS < 0 {
				tolerance.PriceBPS = 0
			}
			m.tolerances[tolerance.Category] = tolerance
		}
	}
	if m.maxInvoiceLines <= 0 {
		m.maxInvoiceLines = m.cfg.MaxInvoiceLines
		if m.maxInvoiceLines <= 0 {
			m.maxInvoiceLines = DefaultMaxInvoiceLines
		}
	}
}

// Config returns the configuration the matcher was built with.
func (m *ProcureThreeWayMatch) Config() MatchConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneMatchConfig(m.cfg)
}

// AddPurchaseOrderLine registers one purchase order line.
func (m *ProcureThreeWayMatch) AddPurchaseOrderLine(line PurchaseOrderLine) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	if strings.TrimSpace(line.POLineID) == "" {
		return ErrInvalidLine
	}
	if _, ok := m.poLines[line.POLineID]; ok {
		return ErrLineExists
	}
	if strings.TrimSpace(line.POID) == "" || strings.TrimSpace(line.Category) == "" {
		return ErrInvalidLine
	}
	if line.OrderedQty <= 0 || line.UnitPriceCents < 0 {
		return ErrInvalidLine
	}
	if _, ok := m.tolerances[line.Category]; !ok {
		return ErrInvalidLine
	}
	m.poLines[line.POLineID] = line
	return nil
}

// AddReceiptLine registers one receipt against a purchase order line.
func (m *ProcureThreeWayMatch) AddReceiptLine(receipt ReceiptLine) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	if strings.TrimSpace(receipt.ReceiptID) == "" {
		return ErrInvalidReceipt
	}
	if existing, ok := m.receipts[receipt.ReceiptID]; ok {
		// A reversed quantity may be reported again for the same receipt. Treat
		// that as an in-place increase of the reversal, while still rejecting
		// ordinary duplicate receipt submissions.
		if receipt.POLineID == existing.POLineID &&
			receipt.ReceivedQty == existing.ReceivedQty &&
			receipt.ReversedQty > existing.ReversedQty &&
			receipt.ReversedQty <= receipt.ReceivedQty {
			m.receipts[receipt.ReceiptID] = receipt
			m.recheckReversedReceiptLocked(receipt.POLineID)
			return nil
		}
		return ErrInvalidReceipt
	}
	if receipt.ReceivedQty <= 0 || receipt.ReversedQty < 0 || receipt.ReversedQty > receipt.ReceivedQty {
		return ErrInvalidReceipt
	}
	if _, ok := m.poLines[receipt.POLineID]; !ok {
		return ErrInvalidReceipt
	}
	m.receipts[receipt.ReceiptID] = receipt
	return nil
}

// ReceiveInvoice records one invoice and returns its match case.
func (m *ProcureThreeWayMatch) ReceiveInvoice(invoice Invoice) (MatchCase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	if strings.TrimSpace(invoice.InvoiceKey) == "" {
		return MatchCase{}, ErrInvalidInvoice
	}
	if caseID, ok := m.invToCase[invoice.InvoiceKey]; ok {
		record := m.cases[caseID]
		if record == nil {
			return MatchCase{}, ErrCaseNotFound
		}
		return copyCase(record.matchCase, true), nil
	}
	if err := m.validateInvoiceLocked(invoice); err != nil {
		return MatchCase{}, err
	}

	stored := cloneInvoice(invoice)
	m.invoices[stored.InvoiceKey] = stored
	m.nextCase++
	caseID := fmt.Sprintf("CASE-%d", m.nextCase)
	lines := m.initialLineResultsLocked(stored)
	record := &caseRecord{
		matchCase: MatchCase{
			CaseID:           caseID,
			InvoiceKey:       stored.InvoiceKey,
			Supplier:         stored.Supplier,
			State:            CaseStateReceived,
			Lines:            lines,
			PaymentCandidate: false,
		},
		creditByLine: make(map[int]int64),
	}
	m.cases[caseID] = record
	m.invToCase[stored.InvoiceKey] = caseID
	return copyCase(record.matchCase, false), nil
}

func (m *ProcureThreeWayMatch) validateInvoiceLocked(invoice Invoice) error {
	if strings.TrimSpace(invoice.Supplier) == "" {
		return ErrInvalidInvoice
	}
	if len(invoice.Lines) == 0 {
		return ErrInvalidInvoice
	}
	if len(invoice.Lines) > m.maxInvoiceLines {
		return ErrInvoiceTooLarge
	}
	seenLineNos := make(map[int]struct{}, len(invoice.Lines))
	for _, line := range invoice.Lines {
		if _, ok := seenLineNos[line.LineNo]; ok {
			return ErrInvalidInvoice
		}
		seenLineNos[line.LineNo] = struct{}{}
		if line.Quantity <= 0 || line.UnitPriceCents < 0 {
			return ErrInvalidInvoice
		}
		if _, ok := m.poLines[line.POLineID]; !ok {
			return ErrInvalidInvoice
		}
	}
	return nil
}

func (m *ProcureThreeWayMatch) initialLineResultsLocked(invoice Invoice) []LineResult {
	lines := append([]InvoiceLine(nil), invoice.Lines...)
	sort.Slice(lines, func(i, j int) bool { return lines[i].LineNo < lines[j].LineNo })
	results := make([]LineResult, 0, len(lines))
	for _, line := range lines {
		po := m.poLines[line.POLineID]
		results = append(results, LineResult{
			LineNo:            line.LineNo,
			POLineID:          line.POLineID,
			Category:          po.Category,
			InvoicedQty:       line.Quantity,
			ReceivedQty:       m.cumulativeReceivedLocked(line.POLineID),
			InvoicePriceCents: line.UnitPriceCents,
			POPriceCents:      po.UnitPriceCents,
			State:             CaseStateReceived,
		})
	}
	return results
}

// Match runs the three-way comparison for one received invoice.
func (m *ProcureThreeWayMatch) Match(invoiceKey string) (MatchCase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	caseID, ok := m.invToCase[invoiceKey]
	if !ok {
		return MatchCase{}, ErrCaseNotFound
	}
	record := m.cases[caseID]
	if record == nil {
		return MatchCase{}, ErrCaseNotFound
	}
	if record.matched || record.matchCase.State != CaseStateReceived {
		return copyCase(record.matchCase, true), nil
	}
	inv := m.invoices[invoiceKey]
	m.runMatchLocked(record, inv)
	return copyCase(record.matchCase, false), nil
}

func (m *ProcureThreeWayMatch) runMatchLocked(record *caseRecord, invoice Invoice) {
	lines := append([]InvoiceLine(nil), invoice.Lines...)
	sort.Slice(lines, func(i, j int) bool { return lines[i].LineNo < lines[j].LineNo })

	results := make([]LineResult, 0, len(lines))
	exceptions := make([]ExceptionLine, 0)
	for _, line := range lines {
		po := m.poLines[line.POLineID]
		received := m.cumulativeReceivedLocked(line.POLineID)
		kind := matchExceptionKind(po, line, received, m.tolerances[po.Category])
		result := LineResult{
			LineNo:            line.LineNo,
			POLineID:          line.POLineID,
			Category:          po.Category,
			InvoicedQty:       line.Quantity,
			ReceivedQty:       received,
			InvoicePriceCents: line.UnitPriceCents,
			POPriceCents:      po.UnitPriceCents,
			PriceDeltaBPS:     priceDeltaBPS(po.UnitPriceCents, line.UnitPriceCents),
			State:             LineStateMatched,
		}
		if kind != "" {
			result.State = LineStateException
			result.Reason = kind
			exceptions = append(exceptions, newException(record.matchCase.CaseID, record.matchCase.InvoiceKey, line.LineNo, kind))
		}
		results = append(results, result)
	}

	record.matchCase.Lines = results
	record.matchCase.Exceptions = exceptions
	record.matched = true
	record.matchCase.Version++
	m.recalculateCaseLocked(record)
}

func matchExceptionKind(po PurchaseOrderLine, line InvoiceLine, received int, tolerance Tolerance) string {
	quantityBad := false
	if line.Quantity > received {
		quantityBad = true
	} else if received-line.Quantity > tolerance.Quantity {
		quantityBad = true
	}
	priceBad := priceDeltaBPS(po.UnitPriceCents, line.UnitPriceCents) > int64(tolerance.PriceBPS)
	switch {
	case quantityBad && priceBad:
		return ExceptionKindQuantityAndPrice
	case quantityBad:
		return ExceptionKindQuantity
	case priceBad:
		return ExceptionKindPrice
	default:
		return ""
	}
}

func priceDeltaBPS(poPrice, invoicePrice int64) int64 {
	if poPrice == 0 {
		if invoicePrice == 0 {
			return 0
		}
		return int64(^uint64(0) >> 1)
	}
	delta := invoicePrice - poPrice
	if delta < 0 {
		delta = -delta
	}
	return delta * 10000 / poPrice
}

func newException(caseID, invoiceKey string, lineNo int, kind string) ExceptionLine {
	return ExceptionLine{
		ExceptionID: fmt.Sprintf("EXC-%s-%d", caseID, lineNo),
		CaseID:      caseID,
		InvoiceKey:  invoiceKey,
		LineNo:      lineNo,
		Kind:        kind,
		State:       ExceptionStateOpen,
	}
}

// ResolveException records the disposition of one exception line.
func (m *ProcureThreeWayMatch) ResolveException(exceptionID, resolution string) (ExceptionLine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	resolution = strings.TrimSpace(resolution)
	if resolution != ExceptionResolutionAccept && resolution != ExceptionResolutionReject {
		return ExceptionLine{}, errInvalidResolution
	}
	for _, record := range m.cases {
		for i := range record.matchCase.Exceptions {
			exception := &record.matchCase.Exceptions[i]
			if exception.ExceptionID != exceptionID {
				continue
			}
			exception.State = ExceptionStateResolved
			exception.Resolution = resolution
			record.matchCase.Version++
			return *exception, nil
		}
	}
	return ExceptionLine{}, ErrExceptionMissing
}

// Rematch re-evaluates the exception lines of the original match case.
func (m *ProcureThreeWayMatch) Rematch(invoiceKey, caseID string) (MatchCase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	actualCaseID, ok := m.invToCase[invoiceKey]
	if !ok || actualCaseID != caseID {
		return MatchCase{}, ErrCaseNotFound
	}
	record := m.cases[caseID]
	if record == nil {
		return MatchCase{}, ErrCaseNotFound
	}
	if !record.matched {
		return MatchCase{}, ErrCaseState
	}
	if len(record.matchCase.Exceptions) == 0 {
		return copyCase(record.matchCase, true), nil
	}
	for _, exception := range record.matchCase.Exceptions {
		if exception.State == ExceptionStateOpen {
			return MatchCase{}, ErrExceptionOpen
		}
		if exception.Resolution != ExceptionResolutionAccept && exception.Resolution != ExceptionResolutionReject {
			return MatchCase{}, ErrCaseState
		}
	}

	remaining := make([]ExceptionLine, 0, len(record.matchCase.Exceptions))
	changed := false
	for _, exception := range record.matchCase.Exceptions {
		if exception.Resolution == ExceptionResolutionReject {
			remaining = append(remaining, exception)
			continue
		}
		for i := range record.matchCase.Lines {
			line := &record.matchCase.Lines[i]
			if line.LineNo != exception.LineNo {
				continue
			}
			line.State = LineStateMatched
			line.Reason = ""
			changed = true
			break
		}
	}
	if !changed {
		return copyCase(record.matchCase, true), nil
	}
	record.matchCase.Exceptions = remaining
	record.matchCase.Version++
	m.recalculateCaseLocked(record)
	return copyCase(record.matchCase, false), nil
}

// ApprovePayment releases all passing lines of a case to payment.
func (m *ProcureThreeWayMatch) ApprovePayment(caseID string) (MatchCase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	record := m.cases[caseID]
	if record == nil {
		return MatchCase{}, ErrCaseNotFound
	}
	alreadyApproved := make(map[int]struct{}, len(record.matchCase.ApprovedLines))
	for _, lineNo := range record.matchCase.ApprovedLines {
		alreadyApproved[lineNo] = struct{}{}
	}
	added := 0
	for i := range record.matchCase.Lines {
		line := &record.matchCase.Lines[i]
		if line.State != LineStateMatched {
			continue
		}
		if _, ok := alreadyApproved[line.LineNo]; ok {
			continue
		}
		if !m.linePayableLocked(record, line) {
			continue
		}
		line.State = LineStateApproved
		record.matchCase.ApprovedLines = append(record.matchCase.ApprovedLines, line.LineNo)
		alreadyApproved[line.LineNo] = struct{}{}
		added++
	}
	if added == 0 {
		return MatchCase{}, ErrNoPayableLines
	}
	sort.Ints(record.matchCase.ApprovedLines)
	record.matchCase.Version++
	m.recalculateCaseLocked(record)
	return copyCase(record.matchCase, false), nil
}

// LineResults returns the frozen line results of one case.
func (m *ProcureThreeWayMatch) LineResults(caseID string) ([]LineResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	record := m.cases[caseID]
	if record == nil {
		return nil, ErrCaseNotFound
	}
	return append([]LineResult(nil), record.matchCase.Lines...), nil
}

// Exceptions returns the exception lines of one case.
func (m *ProcureThreeWayMatch) Exceptions(caseID string) ([]ExceptionLine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	record := m.cases[caseID]
	if record == nil {
		return nil, ErrCaseNotFound
	}
	return append([]ExceptionLine(nil), record.matchCase.Exceptions...), nil
}

// CaseFor returns the match case of one invoice key.
func (m *ProcureThreeWayMatch) CaseFor(invoiceKey string) (MatchCase, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	caseID, ok := m.invToCase[invoiceKey]
	if !ok {
		return MatchCase{}, false
	}
	record := m.cases[caseID]
	if record == nil {
		return MatchCase{}, false
	}
	return copyCase(record.matchCase, false), true
}

// PaymentCandidates returns invoice keys with at least one payable line.
func (m *ProcureThreeWayMatch) PaymentCandidates() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	candidates := make([]string, 0)
	for invoiceKey, caseID := range m.invToCase {
		record := m.cases[caseID]
		if record == nil || !record.matched {
			continue
		}
		if m.hasPayableLineLocked(record) {
			candidates = append(candidates, invoiceKey)
		}
	}
	sort.Strings(candidates)
	return candidates
}

// ApplyCreditNote offsets a matched invoice with a supplier credit note.
func (m *ProcureThreeWayMatch) ApplyCreditNote(note CreditNote) (MatchCase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	if strings.TrimSpace(note.NoteID) == "" ||
		strings.TrimSpace(note.InvoiceKey) == "" ||
		note.AmountCents <= 0 {
		return MatchCase{}, ErrInvalidCredit
	}
	caseID, ok := m.invToCase[note.InvoiceKey]
	if !ok {
		return MatchCase{}, ErrCaseNotFound
	}
	record := m.cases[caseID]
	if record == nil {
		return MatchCase{}, ErrCaseNotFound
	}
	if !record.matched || len(record.matchCase.Exceptions) != 0 {
		return MatchCase{}, ErrCaseState
	}
	for _, existing := range record.credits {
		if existing.NoteID == note.NoteID {
			return MatchCase{}, ErrInvalidCredit
		}
	}

	lineNos := append([]int(nil), note.LineNos...)
	if len(lineNos) == 0 {
		for _, line := range record.matchCase.Lines {
			lineNos = append(lineNos, line.LineNo)
		}
	}
	sort.Ints(lineNos)
	seen := make(map[int]struct{}, len(lineNos))
	for _, lineNo := range lineNos {
		if _, ok := seen[lineNo]; ok {
			return MatchCase{}, ErrInvalidCredit
		}
		seen[lineNo] = struct{}{}
		line, ok := findLine(record.matchCase.Lines, lineNo)
		if !ok || line.State == LineStateException {
			return MatchCase{}, ErrInvalidCredit
		}
	}

	allocations := make(map[int]int64, len(lineNos))
	remaining := note.AmountCents
	for _, lineNo := range lineNos {
		line, _ := findLine(record.matchCase.Lines, lineNo)
		gross := lineGrossCents(line)
		available := gross - record.creditByLine[lineNo]
		if available < 0 {
			available = 0
		}
		if remaining > available {
			remaining -= available
			allocations[lineNo] = available
			continue
		}
		allocations[lineNo] = remaining
		remaining = 0
		break
	}
	if remaining > 0 {
		return MatchCase{}, ErrInvalidCredit
	}
	for lineNo, amount := range allocations {
		record.creditByLine[lineNo] += amount
	}
	storedNote := note
	storedNote.LineNos = append([]int(nil), note.LineNos...)
	record.credits = append(record.credits, storedNote)
	record.matchCase.Version++
	m.recalculateCaseLocked(record)
	return copyCase(record.matchCase, false), nil
}

// Snapshot serialises purchase lines, receipts, invoices and match cases.
func (m *ProcureThreeWayMatch) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	snapshot := procureSnapshot{
		Version:            procureSnapshotVersion,
		Config:             cloneMatchConfig(m.cfg),
		PurchaseOrderLines: make([]PurchaseOrderLine, 0, len(m.poLines)),
		ReceiptLines:       make([]ReceiptLine, 0, len(m.receipts)),
		Invoices:           make([]Invoice, 0, len(m.invoices)),
		Cases:              make([]snapshotCase, 0, len(m.cases)),
		InvoiceCases:       make(map[string]string, len(m.invToCase)),
		NextCase:           m.nextCase,
	}
	for _, line := range m.poLines {
		snapshot.PurchaseOrderLines = append(snapshot.PurchaseOrderLines, line)
	}
	sort.Slice(snapshot.PurchaseOrderLines, func(i, j int) bool {
		return snapshot.PurchaseOrderLines[i].POLineID < snapshot.PurchaseOrderLines[j].POLineID
	})
	for _, receipt := range m.receipts {
		snapshot.ReceiptLines = append(snapshot.ReceiptLines, receipt)
	}
	sort.Slice(snapshot.ReceiptLines, func(i, j int) bool {
		return snapshot.ReceiptLines[i].ReceiptID < snapshot.ReceiptLines[j].ReceiptID
	})
	for _, invoice := range m.invoices {
		snapshot.Invoices = append(snapshot.Invoices, cloneInvoice(invoice))
	}
	sort.Slice(snapshot.Invoices, func(i, j int) bool {
		return snapshot.Invoices[i].InvoiceKey < snapshot.Invoices[j].InvoiceKey
	})
	for _, record := range m.cases {
		creditByLine := make(map[int]int64, len(record.creditByLine))
		for lineNo, amount := range record.creditByLine {
			creditByLine[lineNo] = amount
		}
		snapshot.Cases = append(snapshot.Cases, snapshotCase{
			MatchCase:    copyCase(record.matchCase, false),
			Matched:      record.matched,
			Credits:      append([]CreditNote(nil), record.credits...),
			CreditByLine: creditByLine,
		})
	}
	sort.Slice(snapshot.Cases, func(i, j int) bool {
		return snapshot.Cases[i].MatchCase.CaseID < snapshot.Cases[j].MatchCase.CaseID
	})
	for invoiceKey, caseID := range m.invToCase {
		snapshot.InvoiceCases[invoiceKey] = caseID
	}
	return json.Marshal(snapshot)
}

// Restore replaces the matcher content with a snapshot payload.
func (m *ProcureThreeWayMatch) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var snapshot procureSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != procureSnapshotVersion {
		return ErrBadSnapshot
	}

	cfg := cloneMatchConfig(snapshot.Config)
	tolerances := make(map[string]Tolerance, len(cfg.Tolerances))
	for _, tolerance := range cfg.Tolerances {
		if tolerance.Quantity < 0 {
			tolerance.Quantity = 0
		}
		if tolerance.PriceBPS < 0 {
			tolerance.PriceBPS = 0
		}
		tolerances[tolerance.Category] = tolerance
	}
	maxInvoiceLines := cfg.MaxInvoiceLines
	if maxInvoiceLines <= 0 {
		maxInvoiceLines = DefaultMaxInvoiceLines
	}

	poLines := make(map[string]PurchaseOrderLine, len(snapshot.PurchaseOrderLines))
	for _, line := range snapshot.PurchaseOrderLines {
		if strings.TrimSpace(line.POLineID) == "" {
			return ErrBadSnapshot
		}
		if _, ok := poLines[line.POLineID]; ok {
			return ErrBadSnapshot
		}
		if strings.TrimSpace(line.POID) == "" || strings.TrimSpace(line.Category) == "" ||
			line.OrderedQty <= 0 || line.UnitPriceCents < 0 {
			return ErrBadSnapshot
		}
		if _, ok := tolerances[line.Category]; !ok {
			return ErrBadSnapshot
		}
		poLines[line.POLineID] = line
	}

	receipts := make(map[string]ReceiptLine, len(snapshot.ReceiptLines))
	for _, receipt := range snapshot.ReceiptLines {
		if strings.TrimSpace(receipt.ReceiptID) == "" || receipt.ReceivedQty <= 0 ||
			receipt.ReversedQty < 0 || receipt.ReversedQty > receipt.ReceivedQty {
			return ErrBadSnapshot
		}
		if _, ok := receipts[receipt.ReceiptID]; ok {
			return ErrBadSnapshot
		}
		if _, ok := poLines[receipt.POLineID]; !ok {
			return ErrBadSnapshot
		}
		receipts[receipt.ReceiptID] = receipt
	}

	invoices := make(map[string]Invoice, len(snapshot.Invoices))
	for _, invoice := range snapshot.Invoices {
		if strings.TrimSpace(invoice.InvoiceKey) == "" || strings.TrimSpace(invoice.Supplier) == "" ||
			len(invoice.Lines) == 0 || len(invoice.Lines) > maxInvoiceLines {
			return ErrBadSnapshot
		}
		if _, ok := invoices[invoice.InvoiceKey]; ok {
			return ErrBadSnapshot
		}
		seenLineNos := make(map[int]struct{}, len(invoice.Lines))
		for _, line := range invoice.Lines {
			if _, ok := seenLineNos[line.LineNo]; ok || line.Quantity <= 0 || line.UnitPriceCents < 0 {
				return ErrBadSnapshot
			}
			seenLineNos[line.LineNo] = struct{}{}
			if _, ok := poLines[line.POLineID]; !ok {
				return ErrBadSnapshot
			}
		}
		invoices[invoice.InvoiceKey] = cloneInvoice(invoice)
	}

	cases := make(map[string]*caseRecord, len(snapshot.Cases))
	invToCase := make(map[string]string, len(snapshot.InvoiceCases))
	for _, persisted := range snapshot.Cases {
		recordCase := copyCase(persisted.MatchCase, false)
		if strings.TrimSpace(recordCase.CaseID) == "" {
			return ErrBadSnapshot
		}
		if _, ok := cases[recordCase.CaseID]; ok {
			return ErrBadSnapshot
		}
		for _, line := range recordCase.Lines {
			if _, ok := poLines[line.POLineID]; !ok {
				return ErrBadSnapshot
			}
			switch line.State {
			case CaseStateReceived, LineStateMatched, LineStateException, LineStateApproved:
			default:
				return ErrBadSnapshot
			}
		}
		seenLineNos := make(map[int]struct{}, len(recordCase.Lines))
		for _, line := range recordCase.Lines {
			if _, ok := seenLineNos[line.LineNo]; ok {
				return ErrBadSnapshot
			}
			seenLineNos[line.LineNo] = struct{}{}
		}
		seenExceptions := make(map[string]struct{}, len(recordCase.Exceptions))
		for _, exception := range recordCase.Exceptions {
			if exception.CaseID != recordCase.CaseID || exception.InvoiceKey != recordCase.InvoiceKey {
				return ErrBadSnapshot
			}
			if _, ok := seenExceptions[exception.ExceptionID]; ok {
				return ErrBadSnapshot
			}
			seenExceptions[exception.ExceptionID] = struct{}{}
			if _, ok := seenLineNos[exception.LineNo]; !ok {
				return ErrBadSnapshot
			}
			if exception.State != ExceptionStateOpen && exception.State != ExceptionStateResolved {
				return ErrBadSnapshot
			}
			if exception.State == ExceptionStateResolved &&
				(exception.Resolution != ExceptionResolutionAccept && exception.Resolution != ExceptionResolutionReject) {
				return ErrBadSnapshot
			}
		}
		seenApproved := make(map[int]struct{}, len(recordCase.ApprovedLines))
		for _, lineNo := range recordCase.ApprovedLines {
			if _, ok := seenApproved[lineNo]; ok {
				return ErrBadSnapshot
			}
			seenApproved[lineNo] = struct{}{}
			if _, ok := seenLineNos[lineNo]; !ok {
				return ErrBadSnapshot
			}
		}
		creditByLine := make(map[int]int64, len(persisted.CreditByLine))
		var creditTotal int64
		for lineNo, amount := range persisted.CreditByLine {
			if amount < 0 {
				return ErrBadSnapshot
			}
			line, ok := findLine(recordCase.Lines, lineNo)
			if !ok || amount > lineGrossCents(line) {
				return ErrBadSnapshot
			}
			creditByLine[lineNo] = amount
			creditTotal += amount
		}
		seenNotes := make(map[string]struct{}, len(persisted.Credits))
		for _, note := range persisted.Credits {
			if note.NoteID == "" || note.InvoiceKey != recordCase.InvoiceKey || note.AmountCents <= 0 {
				return ErrBadSnapshot
			}
			if _, ok := seenNotes[note.NoteID]; ok {
				return ErrBadSnapshot
			}
			seenNotes[note.NoteID] = struct{}{}
			for _, lineNo := range note.LineNos {
				if _, ok := findLine(recordCase.Lines, lineNo); !ok {
					return ErrBadSnapshot
				}
			}
		}
		if creditTotal > caseGrossCents(recordCase.Lines) {
			return ErrBadSnapshot
		}
		record := &caseRecord{
			matchCase:    recordCase,
			matched:      persisted.Matched,
			credits:      append([]CreditNote(nil), persisted.Credits...),
			creditByLine: creditByLine,
		}
		if !record.matched && record.matchCase.State != CaseStateReceived {
			return ErrBadSnapshot
		}
		if record.matched {
			m.recalculateCaseLocked(record)
		} else {
			record.matchCase.PaymentCandidate = false
			record.matchCase.State = CaseStateReceived
		}
		cases[recordCase.CaseID] = record
	}

	for invoiceKey, caseID := range snapshot.InvoiceCases {
		record, ok := cases[caseID]
		if !ok || record.matchCase.InvoiceKey != invoiceKey {
			return ErrBadSnapshot
		}
		if _, ok := invoices[invoiceKey]; ok {
			invToCase[invoiceKey] = caseID
		} else {
			return ErrBadSnapshot
		}
	}
	for _, record := range cases {
		if _, ok := invoices[record.matchCase.InvoiceKey]; !ok {
			return ErrBadSnapshot
		}
		if mappedCaseID, ok := invToCase[record.matchCase.InvoiceKey]; !ok || mappedCaseID != record.matchCase.CaseID {
			return ErrBadSnapshot
		}
	}
	for invoiceKey, invoice := range invoices {
		if mappedCaseID, ok := invToCase[invoiceKey]; !ok {
			return ErrBadSnapshot
		} else if record := cases[mappedCaseID]; record == nil || record.matchCase.Supplier != invoice.Supplier {
			return ErrBadSnapshot
		}
	}

	nextCase := snapshot.NextCase
	if nextCase < 0 {
		return ErrBadSnapshot
	}
	for _, record := range cases {
		var caseNumber int
		if _, err := fmt.Sscanf(record.matchCase.CaseID, "CASE-%d", &caseNumber); err == nil && caseNumber > nextCase {
			nextCase = caseNumber
		}
	}

	m.cfg = cfg
	m.tolerances = tolerances
	m.maxInvoiceLines = maxInvoiceLines
	m.poLines = poLines
	m.receipts = receipts
	m.invoices = invoices
	m.cases = cases
	m.invToCase = invToCase
	m.nextCase = nextCase
	return nil
}

func (m *ProcureThreeWayMatch) cumulativeReceivedLocked(polineID string) int {
	total := 0
	for _, receipt := range m.receipts {
		if receipt.POLineID == polineID {
			total += receipt.ReceivedQty - receipt.ReversedQty
		}
	}
	return total
}

func (m *ProcureThreeWayMatch) recheckReversedReceiptLocked(polineID string) {
	tolerance, hasTolerance := Tolerance{}, false
	if po, ok := m.poLines[polineID]; ok {
		tolerance, hasTolerance = m.tolerances[po.Category]
	}
	received := m.cumulativeReceivedLocked(polineID)
	for _, record := range m.cases {
		if !record.matched {
			continue
		}
		changed := false
		for i := range record.matchCase.Lines {
			line := &record.matchCase.Lines[i]
			if line.POLineID != polineID || (line.State != LineStateMatched && line.State != LineStateApproved) {
				continue
			}
			line.ReceivedQty = received
			quantityBad := line.InvoicedQty > received
			if !quantityBad && hasTolerance && received-line.InvoicedQty > tolerance.Quantity {
				quantityBad = true
			}
			if !quantityBad {
				continue
			}
			line.State = LineStateException
			line.Reason = ExceptionKindQuantity
			record.matchCase.ApprovedLines = removeInt(record.matchCase.ApprovedLines, line.LineNo)
			if !hasException(record.matchCase.Exceptions, line.LineNo) {
				record.matchCase.Exceptions = append(record.matchCase.Exceptions,
					newException(record.matchCase.CaseID, record.matchCase.InvoiceKey, line.LineNo, ExceptionKindQuantity))
			}
			changed = true
		}
		if changed {
			sort.Slice(record.matchCase.Exceptions, func(i, j int) bool {
				return record.matchCase.Exceptions[i].LineNo < record.matchCase.Exceptions[j].LineNo
			})
			record.matchCase.Version++
			m.recalculateCaseLocked(record)
		}
	}
}

func (m *ProcureThreeWayMatch) recalculateCaseLocked(record *caseRecord) {
	sort.Slice(record.matchCase.Exceptions, func(i, j int) bool {
		return record.matchCase.Exceptions[i].LineNo < record.matchCase.Exceptions[j].LineNo
	})
	sort.Ints(record.matchCase.ApprovedLines)
	record.matchCase.PaymentCandidate = m.hasPayableLineLocked(record)
	if len(record.matchCase.Exceptions) > 0 {
		record.matchCase.State = CaseStateException
		return
	}
	allPayableApproved := record.matchCase.PaymentCandidate
	for _, line := range record.matchCase.Lines {
		if m.linePayableLocked(record, &line) && line.State != LineStateApproved {
			allPayableApproved = false
			break
		}
	}
	if allPayableApproved {
		record.matchCase.State = CaseStatePaymentCandidate
		return
	}
	record.matchCase.State = CaseStateMatched
}

func (m *ProcureThreeWayMatch) hasPayableLineLocked(record *caseRecord) bool {
	for _, line := range record.matchCase.Lines {
		if m.linePayableLocked(record, &line) {
			return true
		}
	}
	return false
}

func (m *ProcureThreeWayMatch) linePayableLocked(record *caseRecord, line *LineResult) bool {
	if line.State != LineStateMatched && line.State != LineStateApproved {
		return false
	}
	gross := lineGrossCents(*line)
	credited := record.creditByLine[line.LineNo]
	if gross == 0 && credited == 0 {
		return true
	}
	return gross-credited > 0
}

func lineGrossCents(line LineResult) int64 {
	return int64(line.InvoicedQty) * line.InvoicePriceCents
}

func caseGrossCents(lines []LineResult) int64 {
	var total int64
	for _, line := range lines {
		total += lineGrossCents(line)
	}
	return total
}

func findLine(lines []LineResult, lineNo int) (LineResult, bool) {
	for _, line := range lines {
		if line.LineNo == lineNo {
			return line, true
		}
	}
	return LineResult{}, false
}

func hasException(exceptions []ExceptionLine, lineNo int) bool {
	for _, exception := range exceptions {
		if exception.LineNo == lineNo {
			return true
		}
	}
	return false
}

func removeInt(values []int, target int) []int {
	result := values[:0]
	for _, value := range values {
		if value != target {
			result = append(result, value)
		}
	}
	return result
}

func cloneMatchConfig(cfg MatchConfig) MatchConfig {
	result := MatchConfig{
		Tolerances:      append([]Tolerance(nil), cfg.Tolerances...),
		MaxInvoiceLines: cfg.MaxInvoiceLines,
	}
	return result
}

func cloneInvoice(invoice Invoice) Invoice {
	result := invoice
	result.Lines = append([]InvoiceLine(nil), invoice.Lines...)
	return result
}

func copyCase(matchCase MatchCase, duplicate bool) MatchCase {
	result := matchCase
	result.Lines = append([]LineResult(nil), matchCase.Lines...)
	result.Exceptions = append([]ExceptionLine(nil), matchCase.Exceptions...)
	result.ApprovedLines = append([]int(nil), matchCase.ApprovedLines...)
	result.Duplicate = duplicate
	return result
}

type procureSnapshot struct {
	Version            int                 `json:"version"`
	Config             MatchConfig         `json:"config"`
	PurchaseOrderLines []PurchaseOrderLine `json:"purchase_order_lines"`
	ReceiptLines       []ReceiptLine       `json:"receipt_lines"`
	Invoices           []Invoice           `json:"invoices"`
	Cases              []snapshotCase      `json:"cases"`
	InvoiceCases       map[string]string   `json:"invoice_cases"`
	NextCase           int                 `json:"next_case"`
}

type snapshotCase struct {
	MatchCase    MatchCase     `json:"match_case"`
	Matched      bool          `json:"matched"`
	Credits      []CreditNote  `json:"credits,omitempty"`
	CreditByLine map[int]int64 `json:"credit_by_line,omitempty"`
}
