package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrBatchExists        = errors.New("consignment batch already exists")
	ErrBatchNotFound      = errors.New("consignment batch not found")
	ErrInvalidQty         = errors.New("quantity must be positive")
	ErrInsufficientStock  = errors.New("insufficient unoccupied stock")
	ErrTransferInFlight   = errors.New("batch already has an open transfer order")
	ErrOrderNotFound      = errors.New("transfer order not found")
	ErrOrderState         = errors.New("transfer order state conflict")
	ErrReturnExceedsHeld  = errors.New("return exceeds supplier held stock")
	ErrPendingVariance    = errors.New("batch still has an unsettled variance")
	ErrAllocationMismatch = errors.New("variance allocation does not match the pending delta")
	ErrVarianceNotFound   = errors.New("variance not found")
)

// Physical ledger lines.
const (
	PhysicalInStock   = "in_stock"
	PhysicalConsuming = "consuming"
	PhysicalShipped   = "shipped"
)

// Ownership ledger lines.
const (
	OwnershipSupplier     = "supplier_held"
	OwnershipTransferring = "transferring"
	OwnershipOwn          = "own_held"
)

// Transfer order states.
const (
	TransferPending   = "pending"
	TransferringState = "transferring"
	TransferCompleted = "completed"
	TransferCanceled  = "canceled"
)

// Variance states.
const (
	VariancePending   = "pending"
	VarianceAllocated = "allocated"
	VarianceSettled   = "settled"
)

// Return order states.
const (
	ReturnPending = "pending"
	ReturnDone    = "returned"
)

// ConsignmentConfig carries the limits of one consignment warehouse.
type ConsignmentConfig struct {
	MaxBatches int
}

// PhysicalPosition is the physical quantity ledger of one batch.
type PhysicalPosition struct {
	BatchID   string
	Location  string
	Supplier  string
	InStock   int
	Consuming int
	Shipped   int
}

// OwnershipPosition is the ownership quantity ledger of one batch.
type OwnershipPosition struct {
	BatchID      string
	Supplier     string
	SupplierHeld int
	Transferring int
	OwnHeld      int
}

// TransferOrder moves one batch quantity from supplier held to own held.
type TransferOrder struct {
	ID        string
	BatchID   string
	Supplier  string
	Qty       int
	Status    string
	CreatedAt time.Time
}

// Variance is one signed stocktake difference pending allocation.
type Variance struct {
	ID        string
	BatchID   string
	Delta     int
	Status    string
	CountedAt time.Time
}

// ReturnOrder is one quantity returned to the supplier.
type ReturnOrder struct {
	ID        string
	BatchID   string
	Supplier  string
	Qty       int
	Status    string
	CreatedAt time.Time
}

// WarehouseConsignmentOwnership owns the two quantity ledgers of consignment stock.
type WarehouseConsignmentOwnership struct {
	cfg ConsignmentConfig
	now time.Time
}

// NewWarehouseConsignmentOwnership builds an empty consignment warehouse.
func NewWarehouseConsignmentOwnership(cfg ConsignmentConfig) *WarehouseConsignmentOwnership {
	return &WarehouseConsignmentOwnership{cfg: cfg}
}

// Config returns the limits the warehouse was built with.
func (w *WarehouseConsignmentOwnership) Config() ConsignmentConfig {
	return w.cfg
}

// SetNow moves the module clock used for orders and variances.
func (w *WarehouseConsignmentOwnership) SetNow(now time.Time) {
	w.now = now
}

// ReceiveBatch registers one received batch in both ledgers.
func (w *WarehouseConsignmentOwnership) ReceiveBatch(batchID, location, supplier string, qty int, receivedAt time.Time) error {
	return errNotImplemented
}

// Consume picks batches first in first out and opens transfer orders.
func (w *WarehouseConsignmentOwnership) Consume(supplier string, qty int) ([]string, error) {
	return nil, errNotImplemented
}

// OpenTransfer opens one ownership transfer order for a batch.
func (w *WarehouseConsignmentOwnership) OpenTransfer(batchID string, qty int) (*TransferOrder, error) {
	return nil, errNotImplemented
}

// ExecuteTransfer moves stock from in stock to consuming and supplier to transferring.
func (w *WarehouseConsignmentOwnership) ExecuteTransfer(orderID string) error {
	return errNotImplemented
}

// CompleteTransfer moves stock from consuming to shipped and transferring to own held.
func (w *WarehouseConsignmentOwnership) CompleteTransfer(orderID string) error {
	return errNotImplemented
}

// CancelTransfer cancels one pending transfer order without moving stock.
func (w *WarehouseConsignmentOwnership) CancelTransfer(orderID string) error {
	return errNotImplemented
}

// SubmitStocktake adjusts physical in stock and records a signed variance.
func (w *WarehouseConsignmentOwnership) SubmitStocktake(batchID string, counted int) (Variance, error) {
	return Variance{}, errNotImplemented
}

// AllocateVariance spreads a pending variance over supplier and own held stock.
func (w *WarehouseConsignmentOwnership) AllocateVariance(batchID string, supplierPart, ownPart int) error {
	return errNotImplemented
}

// SettleVariance spreads and closes a pending variance in one step.
func (w *WarehouseConsignmentOwnership) SettleVariance(batchID string, supplierPart, ownPart int) error {
	return errNotImplemented
}

// SubmitReturn returns unconsumed supplier held stock to the supplier.
func (w *WarehouseConsignmentOwnership) SubmitReturn(batchID string, qty int) (*ReturnOrder, error) {
	return nil, errNotImplemented
}

// ClosePeriod refuses to close while any batch variance is unsettled.
func (w *WarehouseConsignmentOwnership) ClosePeriod() error {
	return errNotImplemented
}

// Physical returns the physical ledger of one batch.
func (w *WarehouseConsignmentOwnership) Physical(batchID string) (PhysicalPosition, bool) {
	return PhysicalPosition{}, false
}

// Ownership returns the ownership ledger of one batch.
func (w *WarehouseConsignmentOwnership) Ownership(batchID string) (OwnershipPosition, bool) {
	return OwnershipPosition{}, false
}

// TransferOrder returns one transfer order.
func (w *WarehouseConsignmentOwnership) TransferOrder(orderID string) (TransferOrder, bool) {
	return TransferOrder{}, false
}

// TransferOrders returns every transfer order in creation order.
func (w *WarehouseConsignmentOwnership) TransferOrders() []TransferOrder {
	return nil
}

// Variances returns every stocktake variance in creation order.
func (w *WarehouseConsignmentOwnership) Variances() []Variance {
	return nil
}

// Balanced reports whether both ledgers agree apart from pending variances.
func (w *WarehouseConsignmentOwnership) Balanced(batchID string) (bool, error) {
	return false, errNotImplemented
}
