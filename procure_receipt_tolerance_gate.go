package task

import "errors"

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

type PurchaseLine struct {
	ID           string
	OrderQty     int
	TolerancePct int
	Received     int
	Closed       bool
}

type ProcureReceiptToleranceGate struct {
	defaultTolerance int
	lines            map[string]*PurchaseLine
	receipts         map[string]ReceiptResult
	rejections       map[string][]Rejection
}

func NewProcureReceiptToleranceGate(defaultTolerancePct int) (*ProcureReceiptToleranceGate, error) {
	return nil, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) SetToleranceConfig(pct int) error {
	return ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) IssueLine(lineID string, orderQty int) (int, error) {
	return 0, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) ToleranceSnapshot(lineID string) (int, error) {
	return 0, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) Receive(lineID, receiptKey string, qty int) (ReceiptResult, error) {
	return ReceiptResult{}, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) ReceiptByKey(receiptKey string) (ReceiptResult, bool) {
	return ReceiptResult{}, false
}

func (g *ProcureReceiptToleranceGate) CloseLine(lineID string) error {
	return ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) LineCumulative(lineID string) (int, error) {
	return 0, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) LineLimit(lineID string) (int, error) {
	return 0, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) LineClosed(lineID string) (bool, error) {
	return false, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) Rejections(lineID string) []Rejection {
	return nil
}

func (g *ProcureReceiptToleranceGate) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (g *ProcureReceiptToleranceGate) Restore(data []byte) error {
	return ErrNotImplemented
}
