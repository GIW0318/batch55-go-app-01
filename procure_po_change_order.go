package task

import "errors"

// Net-increase bands are expressed in cents.
const (
	BandOneMaxCents   int64 = 5_000_000  // 5 万元
	BandTwoMaxCents   int64 = 10_000_000 // 10 万元
	BandThreeMaxCents int64 = 20_000_000 // 20 万元
)

var (
	ErrPONotFound       = errors.New("procure: purchase order not found")
	ErrPODuplicate      = errors.New("procure: purchase order already exists")
	ErrPONotIssued      = errors.New("procure: purchase order is not issued")
	ErrLineNotFound     = errors.New("procure: purchase order line not found")
	ErrLineDuplicate    = errors.New("procure: purchase order line already exists")
	ErrLineLocked       = errors.New("procure: received line is locked")
	ErrChangeNotFound   = errors.New("procure: change order not found")
	ErrChangeOpen       = errors.New("procure: another change order is still open")
	ErrChangeNotDraft   = errors.New("procure: change order is not in draft")
	ErrNoChanges        = errors.New("procure: change order has no line changes")
	ErrChangeNotPending = errors.New("procure: change order is not awaiting approval")
	ErrChangeEffective  = errors.New("procure: change order is already effective")
	ErrSnapshotInvalid  = errors.New("procure: snapshot is invalid")
)

var errNotImplemented = errors.New("procure: not implemented")

// POLine is one purchase order line. ReceivedQty greater than zero locks the
// whole line against quantity and price changes.
type POLine struct {
	LineID         string
	SKU            string
	Quantity       int
	UnitPriceCents int64
	ReceivedQty    int
	Locked         bool
}

// PurchaseOrder is one version of a purchase order.
type PurchaseOrder struct {
	POID           string
	Version        int
	Status         string
	Lines          []POLine
	ApprovedLayers int
	TotalCents     int64
}

// LineChange declares a quantity and price change for an existing line, or a
// replacement line for a locked line.
type LineChange struct {
	LineID            string
	NewQuantity       int
	NewUnitPriceCents int64
	NewLine           bool
	SKU               string
}

// ChangeOrder is the only vehicle that may modify an issued purchase order.
type ChangeOrder struct {
	ChangeID         string
	POID             string
	BaseVersion      int
	Status           string
	Changes          []LineChange
	NetIncreaseCents int64
	AddedLayers      int
}

// ProcurePoChangeOrder owns purchase orders, their version chain and changes.
type ProcurePoChangeOrder struct {
}

// NewProcurePoChangeOrder creates an empty purchase order change service.
func NewProcurePoChangeOrder() *ProcurePoChangeOrder {
	return &ProcurePoChangeOrder{}
}

// CreatePurchaseOrder creates a draft purchase order and locks received lines.
func (s *ProcurePoChangeOrder) CreatePurchaseOrder(poID string, lines []POLine, approvedLayers int) (*PurchaseOrder, error) {
	return nil, errNotImplemented
}

// IssuePurchaseOrder moves a draft purchase order to issued.
func (s *ProcurePoChangeOrder) IssuePurchaseOrder(poID string) (*PurchaseOrder, error) {
	return nil, errNotImplemented
}

// OpenChangeOrder opens the single open change order of an issued PO.
func (s *ProcurePoChangeOrder) OpenChangeOrder(changeID, poID string) (*ChangeOrder, error) {
	return nil, errNotImplemented
}

// DeclareLineChange declares a quantity and unit price change on one line.
func (s *ProcurePoChangeOrder) DeclareLineChange(changeID, lineID string, newQuantity int, newUnitPriceCents int64) error {
	return errNotImplemented
}

// AddReplacementLine adds a new line instead of changing a locked line.
func (s *ProcurePoChangeOrder) AddReplacementLine(changeID, lockedLineID, newLineID, sku string, quantity int, unitPriceCents int64) error {
	return errNotImplemented
}

// ComputeNetIncrease returns the net increase of the unlocked line changes.
func (s *ProcurePoChangeOrder) ComputeNetIncrease(changeID string) (int64, error) {
	return 0, errNotImplemented
}

// SubmitChange validates line locks and moves the change into approval.
func (s *ProcurePoChangeOrder) SubmitChange(changeID string) (*ChangeOrder, error) {
	return nil, errNotImplemented
}

// ApproveChange moves a submitted change to supplier acknowledgment.
func (s *ProcurePoChangeOrder) ApproveChange(changeID string) (*ChangeOrder, error) {
	return nil, errNotImplemented
}

// AcknowledgeChange records the supplier receipt and switches the version.
func (s *ProcurePoChangeOrder) AcknowledgeChange(changeID string) (*ChangeOrder, error) {
	return nil, errNotImplemented
}

// WithdrawChange withdraws a change that has not taken effect yet.
func (s *ProcurePoChangeOrder) WithdrawChange(changeID string) (*ChangeOrder, error) {
	return nil, errNotImplemented
}

// Change returns the current change order view.
func (s *ProcurePoChangeOrder) Change(changeID string) (*ChangeOrder, error) {
	return nil, errNotImplemented
}

// EffectiveVersion returns the version currently effective for ordering.
func (s *ProcurePoChangeOrder) EffectiveVersion(poID string) (*PurchaseOrder, error) {
	return nil, errNotImplemented
}

// Versions returns the purchase order version chain, oldest first.
func (s *ProcurePoChangeOrder) Versions(poID string) ([]PurchaseOrder, error) {
	return nil, errNotImplemented
}

// ExportSnapshot serializes purchase orders, changes and the version chain.
func (s *ProcurePoChangeOrder) ExportSnapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreSnapshot restores a previously exported snapshot.
func (s *ProcurePoChangeOrder) RestoreSnapshot(data []byte) error {
	return errNotImplemented
}
