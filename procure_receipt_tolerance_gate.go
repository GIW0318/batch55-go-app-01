package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
	ErrNotImplemented   = errors.New("procure_receipt_tolerance_gate: not implemented")
	ErrInvalidTolerance = errors.New("procure_receipt_tolerance_gate: tolerance must be between 0 and 10 percent")
	ErrInvalidQuantity  = errors.New("procure_receipt_tolerance_gate: quantity must be positive")
	ErrLineExists       = errors.New("procure_receipt_tolerance_gate: purchase line already exists")
	ErrLineNotFound     = errors.New("procure_receipt_tolerance_gate: purchase line not found")
	ErrLineClosed       = errors.New("procure_receipt_tolerance_gate: purchase line is closed")
	ErrReceiptKeyEmpty  = errors.New("procure_receipt_tolerance_gate: receipt key is required")
)

const MaxTolerancePercent = 10

const snapshotVersion = 1

type ReceiptStatus string

const (
	ReceiptPosted   ReceiptStatus = "posted"
	ReceiptRejected ReceiptStatus = "rejected"
)

type ReceiptResult struct {
	ReceiptKey string
	LineID     string
	Accepted   bool
	Status     ReceiptStatus
	Quantity   int
	Cumulative int
	Overage    int
	Reason     string
}

type Rejection struct {
	ReceiptKey string
	LineID     string
	Quantity   int
	Cumulative int
	Overage    int
	Reason     string
}

// PurchaseLine is one purchase order line. Its tolerance is snapshotted at
// issue time and never changes when the gate configuration is adjusted.
type PurchaseLine struct {
	ID           string
	OrderQty     int
	TolerancePct int
	Received     int
	Closed       bool

	// mu serializes validation, posting and rejection for this line.
	mu sync.Mutex
}

// ProcureReceiptToleranceGate keeps the per-line cumulative ledger together
// with the global receipt-key registry. Receipt keys are idempotency tokens
// shared across all lines.
type ProcureReceiptToleranceGate struct {
	defaultTolerance int

	// mu guards lines and defaultTolerance.
	mu    sync.Mutex
	lines map[string]*PurchaseLine

	// keyMu guards receipts (receipt key -> first result) and rejections
	// (line id -> rejection log).
	keyMu      sync.Mutex
	receipts   map[string]ReceiptResult
	rejections map[string][]Rejection
}

func NewProcureReceiptToleranceGate(defaultTolerancePct int) (*ProcureReceiptToleranceGate, error) {
	if !validTolerancePercent(defaultTolerancePct) {
		return nil, ErrInvalidTolerance
	}
	return &ProcureReceiptToleranceGate{
		defaultTolerance: defaultTolerancePct,
		lines:            make(map[string]*PurchaseLine),
		receipts:         make(map[string]ReceiptResult),
		rejections:       make(map[string][]Rejection),
	}, nil
}

func validTolerancePercent(pct int) bool {
	return pct >= 0 && pct <= MaxTolerancePercent
}

// lineLimit returns the hard admission ceiling for a line using integer
// arithmetic only: floor(OrderQty * (100 + TolerancePct) / 100). The floor
// is deliberate: the cap is never rounded up to relax the tolerance.
func lineLimit(orderQty, tolerancePct int) int {
	return int(int64(orderQty) * int64(100+tolerancePct) / 100)
}

func (g *ProcureReceiptToleranceGate) SetToleranceConfig(pct int) error {
	if !validTolerancePercent(pct) {
		return ErrInvalidTolerance
	}
	g.mu.Lock()
	g.defaultTolerance = pct
	g.mu.Unlock()
	return nil
}

// IssueLine snapshots the current default tolerance onto the new line and
// returns that snapshot. Re-issuing an existing line is rejected and leaves
// the original order quantity, tolerance snapshot and cumulative untouched.
func (g *ProcureReceiptToleranceGate) IssueLine(lineID string, orderQty int) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.lines[lineID]; exists {
		return 0, ErrLineExists
	}
	snapshot := g.defaultTolerance
	g.lines[lineID] = &PurchaseLine{
		ID:           lineID,
		OrderQty:     orderQty,
		TolerancePct: snapshot,
	}
	return snapshot, nil
}

func (g *ProcureReceiptToleranceGate) getLine(lineID string) (*PurchaseLine, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	line, ok := g.lines[lineID]
	if !ok {
		return nil, ErrLineNotFound
	}
	return line, nil
}

func (g *ProcureReceiptToleranceGate) ToleranceSnapshot(lineID string) (int, error) {
	line, err := g.getLine(lineID)
	if err != nil {
		return 0, err
	}
	line.mu.Lock()
	defer line.mu.Unlock()
	return line.TolerancePct, nil
}

func (g *ProcureReceiptToleranceGate) LineCumulative(lineID string) (int, error) {
	line, err := g.getLine(lineID)
	if err != nil {
		return 0, err
	}
	line.mu.Lock()
	defer line.mu.Unlock()
	return line.Received, nil
}

func (g *ProcureReceiptToleranceGate) LineLimit(lineID string) (int, error) {
	line, err := g.getLine(lineID)
	if err != nil {
		return 0, err
	}
	line.mu.Lock()
	defer line.mu.Unlock()
	return lineLimit(line.OrderQty, line.TolerancePct), nil
}

func (g *ProcureReceiptToleranceGate) LineClosed(lineID string) (bool, error) {
	line, err := g.getLine(lineID)
	if err != nil {
		return false, err
	}
	line.mu.Lock()
	defer line.mu.Unlock()
	return line.Closed, nil
}

// CloseLine marks the line closed. The operation is idempotent and never
// rewrites posted quantities.
func (g *ProcureReceiptToleranceGate) CloseLine(lineID string) error {
	line, err := g.getLine(lineID)
	if err != nil {
		return err
	}
	line.mu.Lock()
	line.Closed = true
	line.mu.Unlock()
	return nil
}

// Receive adjudicates one receipt against the line ledger. The receipt key
// is a global idempotency token: a repeated key always replays the first
// terminal result (posted or rejected) without touching the ledger.
//
// Lock order is always line lock -> registry lock (keyMu); the snapshot path
// acquires every line lock in sorted id order before keyMu, so no lock cycle
// is possible and a snapshot never observes a half-committed line.
func (g *ProcureReceiptToleranceGate) Receive(lineID, receiptKey string, qty int) (ReceiptResult, error) {
	if receiptKey == "" {
		return ReceiptResult{}, ErrReceiptKeyEmpty
	}
	if qty <= 0 {
		return ReceiptResult{}, ErrInvalidQuantity
	}

	// Fast idempotency path for an already processed key.
	g.keyMu.Lock()
	if first, ok := g.receipts[receiptKey]; ok {
		g.keyMu.Unlock()
		return first, nil
	}
	g.keyMu.Unlock()

	line, err := g.getLine(lineID)
	if err != nil {
		return ReceiptResult{}, err
	}

	// The line-level serial lock covers validation, whole-line posting and
	// whole-line rejection for this receipt.
	line.mu.Lock()
	defer line.mu.Unlock()

	// Re-check the global key registry while holding the line lock so a
	// concurrent submission of the same key (even on another line) cannot
	// produce a second terminal decision.
	g.keyMu.Lock()
	defer g.keyMu.Unlock()

	if first, ok := g.receipts[receiptKey]; ok {
		return first, nil
	}

	if line.Closed {
		return ReceiptResult{}, ErrLineClosed
	}

	limit := lineLimit(line.OrderQty, line.TolerancePct)
	projected := int64(line.Received) + int64(qty)

	if projected <= int64(limit) {
		line.Received += qty
		result := ReceiptResult{
			ReceiptKey: receiptKey,
			LineID:     lineID,
			Accepted:   true,
			Status:     ReceiptPosted,
			Quantity:   qty,
			Cumulative: line.Received,
			Overage:    0,
			Reason:     "",
		}
		g.receipts[receiptKey] = result
		return result, nil
	}

	overage := int(projected - int64(limit))
	reason := fmt.Sprintf("receipt quantity %d would push cumulative to %d; line hard limit is %d (overage %d)",
		qty, line.Received+qty, limit, overage)
	result := ReceiptResult{
		ReceiptKey: receiptKey,
		LineID:     lineID,
		Accepted:   false,
		Status:     ReceiptRejected,
		Quantity:   qty,
		Cumulative: line.Received,
		Overage:    overage,
		Reason:     reason,
	}
	// Rejected keys are retained so replays return the identical first
	// rejection; only one rejection record is appended per distinct key.
	g.receipts[receiptKey] = result
	g.rejections[lineID] = append(g.rejections[lineID], Rejection{
		ReceiptKey: receiptKey,
		LineID:     lineID,
		Quantity:   qty,
		Cumulative: line.Received,
		Overage:    overage,
		Reason:     reason,
	})
	return result, nil
}

// Rejections returns a defensive copy of the line's whole-line rejection log.
// Accepted receipts never appear here.
func (g *ProcureReceiptToleranceGate) Rejections(lineID string) []Rejection {
	g.keyMu.Lock()
	defer g.keyMu.Unlock()
	source := g.rejections[lineID]
	if len(source) == 0 {
		return nil
	}
	copyList := make([]Rejection, len(source))
	copy(copyList, source)
	return copyList
}

// ReceiptByKey returns the first terminal result recorded for a receipt key.
func (g *ProcureReceiptToleranceGate) ReceiptByKey(receiptKey string) (ReceiptResult, bool) {
	g.keyMu.Lock()
	defer g.keyMu.Unlock()
	result, ok := g.receipts[receiptKey]
	return result, ok
}

type snapshotLine struct {
	ID           string `json:"id"`
	OrderQty     int    `json:"order_qty"`
	TolerancePct int    `json:"tolerance_pct"`
	Received     int    `json:"received"`
	Closed       bool   `json:"closed"`
}

type snapshotEnvelope struct {
	Version          int                      `json:"version"`
	DefaultTolerance int                      `json:"default_tolerance"`
	Lines            []snapshotLine           `json:"lines"`
	Receipts         map[string]ReceiptResult `json:"receipts"`
	Rejections       map[string][]Rejection   `json:"rejections"`
}

// Snapshot exports the ledger, per-line tolerance snapshots and closed flags
// together with every processed receipt-key result and rejection log. Each
// line is copied under its own serial lock, so the payload never contains a
// half-posted line.
func (g *ProcureReceiptToleranceGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	ids := make([]string, 0, len(g.lines))
	for lineID := range g.lines {
		ids = append(ids, lineID)
	}
	sort.Strings(ids)
	defaultTolerance := g.defaultTolerance
	lines := make([]*PurchaseLine, 0, len(ids))
	for _, lineID := range ids {
		lines = append(lines, g.lines[lineID])
	}
	g.mu.Unlock()

	// Acquire line locks in a fixed order to keep snapshot locking
	// deadlock-free against concurrent receives.
	for _, line := range lines {
		line.mu.Lock()
	}

	records := make([]snapshotLine, 0, len(lines))
	for _, line := range lines {
		records = append(records, snapshotLine{
			ID:           line.ID,
			OrderQty:     line.OrderQty,
			TolerancePct: line.TolerancePct,
			Received:     line.Received,
			Closed:       line.Closed,
		})
	}

	g.keyMu.Lock()
	receipts := make(map[string]ReceiptResult, len(g.receipts))
	for key, result := range g.receipts {
		receipts[key] = result
	}
	rejections := make(map[string][]Rejection, len(g.rejections))
	for lineID, list := range g.rejections {
		copied := make([]Rejection, len(list))
		copy(copied, list)
		rejections[lineID] = copied
	}
	g.keyMu.Unlock()

	for _, line := range lines {
		line.mu.Unlock()
	}

	payload, err := json.Marshal(snapshotEnvelope{
		Version:          snapshotVersion,
		DefaultTolerance: defaultTolerance,
		Lines:            records,
		Receipts:         receipts,
		Rejections:       rejections,
	})
	if err != nil {
		return nil, fmt.Errorf("procure_receipt_tolerance_gate: snapshot encode: %w", err)
	}
	return payload, nil
}

// Restore replaces the gate state with a previously produced snapshot. The
// restored receipt-key registry makes repeated submissions after recovery
// return the original first conclusion.
func (g *ProcureReceiptToleranceGate) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("procure_receipt_tolerance_gate: snapshot decode: %w", err)
	}
	if envelope.Version != snapshotVersion {
		return fmt.Errorf("procure_receipt_tolerance_gate: unsupported snapshot version %d", envelope.Version)
	}

	lines := make(map[string]*PurchaseLine, len(envelope.Lines))
	for _, record := range envelope.Lines {
		lines[record.ID] = &PurchaseLine{
			ID:           record.ID,
			OrderQty:     record.OrderQty,
			TolerancePct: record.TolerancePct,
			Received:     record.Received,
			Closed:       record.Closed,
		}
	}
	receipts := envelope.Receipts
	if receipts == nil {
		receipts = make(map[string]ReceiptResult)
	}
	rejections := envelope.Rejections
	if rejections == nil {
		rejections = make(map[string][]Rejection)
	}

	g.mu.Lock()
	g.keyMu.Lock()
	g.defaultTolerance = envelope.DefaultTolerance
	g.lines = lines
	g.receipts = receipts
	g.rejections = rejections
	g.keyMu.Unlock()
	g.mu.Unlock()
	return nil
}
