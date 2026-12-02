package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrBatchExists        = errors.New("consignment batch already exists")
	ErrBatchNotFound      = errors.New("consignment batch not found")
	ErrBatchLimit         = errors.New("consignment batch limit reached")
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

type consignmentBatch struct {
	physical   PhysicalPosition
	ownership  OwnershipPosition
	receivedAt time.Time
	sequence   int
}

// WarehouseConsignmentOwnership owns the two quantity ledgers of consignment stock.
type WarehouseConsignmentOwnership struct {
	mu sync.RWMutex

	cfg ConsignmentConfig
	now time.Time

	batches  map[string]*consignmentBatch
	batchIDs []string
	batchSeq int

	transferOrders   map[string]TransferOrder
	transferOrderIDs []string
	openByBatch      map[string]string
	orderSeq         int

	variances   []Variance
	varianceSeq int

	returns   []ReturnOrder
	returnSeq int
}

// NewWarehouseConsignmentOwnership builds an empty consignment warehouse.
func NewWarehouseConsignmentOwnership(cfg ConsignmentConfig) *WarehouseConsignmentOwnership {
	return &WarehouseConsignmentOwnership{
		cfg:            cfg,
		now:            time.Now(),
		batches:        make(map[string]*consignmentBatch),
		transferOrders: make(map[string]TransferOrder),
		openByBatch:    make(map[string]string),
	}
}

// Config returns the limits the warehouse was built with.
func (w *WarehouseConsignmentOwnership) Config() ConsignmentConfig {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.cfg
}

// SetNow moves the module clock used for orders and variances.
func (w *WarehouseConsignmentOwnership) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

func (w *WarehouseConsignmentOwnership) ensureInitialized() {
	if w.batches == nil {
		w.batches = make(map[string]*consignmentBatch)
	}
	if w.transferOrders == nil {
		w.transferOrders = make(map[string]TransferOrder)
	}
	if w.openByBatch == nil {
		w.openByBatch = make(map[string]string)
	}
}

// ReceiveBatch registers one received batch in both ledgers.
func (w *WarehouseConsignmentOwnership) ReceiveBatch(batchID, location, supplier string, qty int, receivedAt time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	if qty <= 0 {
		return ErrInvalidQty
	}
	if _, ok := w.batches[batchID]; ok {
		return ErrBatchExists
	}
	if w.cfg.MaxBatches > 0 && len(w.batches) >= w.cfg.MaxBatches {
		return ErrBatchLimit
	}

	w.batchSeq++
	batch := &consignmentBatch{
		physical: PhysicalPosition{
			BatchID:  batchID,
			Location: location,
			Supplier: supplier,
			InStock:  qty,
		},
		ownership: OwnershipPosition{
			BatchID:      batchID,
			Supplier:     supplier,
			SupplierHeld: qty,
		},
		receivedAt: receivedAt,
		sequence:   w.batchSeq,
	}
	w.batches[batchID] = batch
	w.batchIDs = append(w.batchIDs, batchID)
	return nil
}

// Consume picks batches first in first out and opens transfer orders.
func (w *WarehouseConsignmentOwnership) Consume(supplier string, qty int) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	if qty <= 0 {
		return nil, ErrInvalidQty
	}

	batches := w.supplierBatchesFIFO(supplier)
	available := 0
	for _, batch := range batches {
		available += w.batchMovable(batch)
	}
	if available < qty {
		return nil, ErrInsufficientStock
	}

	type allocation struct {
		batch *consignmentBatch
		qty   int
	}
	allocations := make([]allocation, 0, len(batches))
	remaining := qty
	for _, batch := range batches {
		if _, ok := w.openByBatch[batch.physical.BatchID]; ok {
			if w.batchMovable(batch) > 0 {
				return nil, ErrTransferInFlight
			}
			continue
		}
		take := batchAvailable(batch)
		if take > remaining {
			take = remaining
		}
		if take <= 0 {
			continue
		}
		allocations = append(allocations, allocation{batch: batch, qty: take})
		remaining -= take
		if remaining == 0 {
			break
		}
	}
	if remaining != 0 {
		return nil, ErrInsufficientStock
	}

	orderIDs := make([]string, 0, len(allocations))
	for _, allocation := range allocations {
		order := w.newTransferOrderLocked(allocation.batch, allocation.qty)
		orderIDs = append(orderIDs, order.ID)
	}
	return orderIDs, nil
}

// OpenTransfer opens one ownership transfer order for a batch.
func (w *WarehouseConsignmentOwnership) OpenTransfer(batchID string, qty int) (*TransferOrder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	if qty <= 0 {
		return nil, ErrInvalidQty
	}
	batch, ok := w.batches[batchID]
	if !ok {
		return nil, ErrBatchNotFound
	}
	if _, ok := w.openByBatch[batchID]; ok {
		return nil, ErrTransferInFlight
	}
	if batchAvailable(batch) < qty {
		return nil, ErrInsufficientStock
	}

	order := w.newTransferOrderLocked(batch, qty)
	return copyTransferOrder(order), nil
}

// ExecuteTransfer moves stock from in stock to consuming and supplier to transferring.
func (w *WarehouseConsignmentOwnership) ExecuteTransfer(orderID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	order, ok := w.transferOrders[orderID]
	if !ok {
		return ErrOrderNotFound
	}
	if order.Status != TransferPending {
		return ErrOrderState
	}
	batch, ok := w.batches[order.BatchID]
	if !ok {
		return ErrBatchNotFound
	}
	if batch.physical.InStock < order.Qty || batch.ownership.SupplierHeld < order.Qty {
		return ErrInsufficientStock
	}

	batch.physical.InStock -= order.Qty
	batch.physical.Consuming += order.Qty
	batch.ownership.SupplierHeld -= order.Qty
	batch.ownership.Transferring += order.Qty
	order.Status = TransferringState
	w.transferOrders[orderID] = order
	return nil
}

// CompleteTransfer moves stock from consuming to shipped and transferring to own held.
func (w *WarehouseConsignmentOwnership) CompleteTransfer(orderID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	order, ok := w.transferOrders[orderID]
	if !ok {
		return ErrOrderNotFound
	}
	if order.Status != TransferringState {
		return ErrOrderState
	}
	batch, ok := w.batches[order.BatchID]
	if !ok {
		return ErrBatchNotFound
	}
	if batch.physical.Consuming < order.Qty || batch.ownership.Transferring < order.Qty {
		return ErrOrderState
	}

	batch.physical.Consuming -= order.Qty
	batch.physical.Shipped += order.Qty
	batch.ownership.Transferring -= order.Qty
	batch.ownership.OwnHeld += order.Qty
	order.Status = TransferCompleted
	w.transferOrders[orderID] = order
	delete(w.openByBatch, order.BatchID)
	return nil
}

// CancelTransfer cancels one pending transfer order without moving stock.
func (w *WarehouseConsignmentOwnership) CancelTransfer(orderID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	order, ok := w.transferOrders[orderID]
	if !ok {
		return ErrOrderNotFound
	}
	if order.Status != TransferPending {
		return ErrOrderState
	}

	order.Status = TransferCanceled
	w.transferOrders[orderID] = order
	delete(w.openByBatch, order.BatchID)
	return nil
}

// SubmitStocktake adjusts physical in stock and records a signed variance.
func (w *WarehouseConsignmentOwnership) SubmitStocktake(batchID string, counted int) (Variance, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	if counted < 0 {
		return Variance{}, ErrInvalidQty
	}
	batch, ok := w.batches[batchID]
	if !ok {
		return Variance{}, ErrBatchNotFound
	}

	physicalBook := batch.physical.InStock + batch.physical.Consuming
	delta := counted - physicalBook
	adjustedInStock := counted - batch.physical.Consuming
	if adjustedInStock < 0 {
		return Variance{}, ErrInvalidQty
	}
	batch.physical.InStock = adjustedInStock

	w.varianceSeq++
	variance := Variance{
		ID:        fmt.Sprintf("VAR-%04d", w.varianceSeq),
		BatchID:   batchID,
		Delta:     delta,
		Status:    VariancePending,
		CountedAt: w.now,
	}
	w.variances = append(w.variances, variance)
	return variance, nil
}

// AllocateVariance spreads a pending variance over supplier and own held stock.
func (w *WarehouseConsignmentOwnership) AllocateVariance(batchID string, supplierPart, ownPart int) error {
	return w.allocateVariance(batchID, supplierPart, ownPart, VarianceAllocated)
}

// SettleVariance spreads and closes a pending variance in one step.
func (w *WarehouseConsignmentOwnership) SettleVariance(batchID string, supplierPart, ownPart int) error {
	return w.allocateVariance(batchID, supplierPart, ownPart, VarianceSettled)
}

func (w *WarehouseConsignmentOwnership) allocateVariance(batchID string, supplierPart, ownPart int, finalStatus string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	batch, ok := w.batches[batchID]
	if !ok {
		return ErrBatchNotFound
	}

	pending := 0
	found := false
	for _, variance := range w.variances {
		if variance.BatchID == batchID && variance.Status == VariancePending {
			pending += variance.Delta
			found = true
		}
	}
	if !found {
		return ErrVarianceNotFound
	}

	if supplierPart+ownPart != pending {
		return ErrAllocationMismatch
	}
	if pending < 0 && (supplierPart > 0 || ownPart > 0) {
		return ErrAllocationMismatch
	}
	if pending > 0 && (supplierPart < 0 || ownPart < 0) {
		return ErrAllocationMismatch
	}
	if batch.ownership.SupplierHeld+supplierPart < 0 || batch.ownership.OwnHeld+ownPart < 0 {
		return ErrAllocationMismatch
	}

	batch.ownership.SupplierHeld += supplierPart
	batch.ownership.OwnHeld += ownPart
	for i := range w.variances {
		if w.variances[i].BatchID == batchID && w.variances[i].Status == VariancePending {
			w.variances[i].Status = finalStatus
		}
	}
	return nil
}

// SubmitReturn returns unconsumed supplier held stock to the supplier.
func (w *WarehouseConsignmentOwnership) SubmitReturn(batchID string, qty int) (*ReturnOrder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureInitialized()

	if qty <= 0 {
		return nil, ErrInvalidQty
	}
	requested, ok := w.batches[batchID]
	if !ok {
		return nil, ErrBatchNotFound
	}

	batches := w.supplierBatchesFIFO(requested.physical.Supplier)
	returnable := 0
	for _, batch := range batches {
		returnable += w.batchReturnable(batch)
	}
	if returnable < qty {
		return nil, ErrReturnExceedsHeld
	}

	type allocation struct {
		batch *consignmentBatch
		qty   int
	}
	allocations := make([]allocation, 0, len(batches))
	remaining := qty
	for _, batch := range batches {
		take := w.batchReturnable(batch)
		if take > remaining {
			take = remaining
		}
		if take <= 0 {
			continue
		}
		allocations = append(allocations, allocation{batch: batch, qty: take})
		remaining -= take
		if remaining == 0 {
			break
		}
	}
	if remaining != 0 {
		return nil, ErrReturnExceedsHeld
	}

	for _, allocation := range allocations {
		allocation.batch.physical.InStock -= allocation.qty
		allocation.batch.ownership.SupplierHeld -= allocation.qty
	}

	w.returnSeq++
	record := ReturnOrder{
		ID:        fmt.Sprintf("RET-%04d", w.returnSeq),
		BatchID:   allocations[0].batch.physical.BatchID,
		Supplier:  requested.physical.Supplier,
		Qty:       qty,
		Status:    ReturnDone,
		CreatedAt: w.now,
	}
	w.returns = append(w.returns, record)
	returned := record
	return &returned, nil
}

// ClosePeriod refuses to close while any batch variance is unsettled.
func (w *WarehouseConsignmentOwnership) ClosePeriod() error {
	w.mu.RLock()
	defer w.mu.RUnlock()

	for _, variance := range w.variances {
		if variance.Status == VariancePending {
			return ErrPendingVariance
		}
	}
	return nil
}

// Physical returns the physical ledger of one batch.
func (w *WarehouseConsignmentOwnership) Physical(batchID string) (PhysicalPosition, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	batch, ok := w.batches[batchID]
	if !ok {
		return PhysicalPosition{}, false
	}
	return batch.physical, true
}

// Ownership returns the ownership ledger of one batch.
func (w *WarehouseConsignmentOwnership) Ownership(batchID string) (OwnershipPosition, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	batch, ok := w.batches[batchID]
	if !ok {
		return OwnershipPosition{}, false
	}
	return batch.ownership, true
}

// TransferOrder returns one transfer order.
func (w *WarehouseConsignmentOwnership) TransferOrder(orderID string) (TransferOrder, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	order, ok := w.transferOrders[orderID]
	if !ok {
		return TransferOrder{}, false
	}
	return order, true
}

// TransferOrders returns every transfer order in creation order.
func (w *WarehouseConsignmentOwnership) TransferOrders() []TransferOrder {
	w.mu.RLock()
	defer w.mu.RUnlock()

	orders := make([]TransferOrder, 0, len(w.transferOrderIDs))
	for _, orderID := range w.transferOrderIDs {
		orders = append(orders, w.transferOrders[orderID])
	}
	return orders
}

// Variances returns every stocktake variance in creation order.
func (w *WarehouseConsignmentOwnership) Variances() []Variance {
	w.mu.RLock()
	defer w.mu.RUnlock()

	variances := make([]Variance, len(w.variances))
	copy(variances, w.variances)
	return variances
}

// Balanced reports whether both ledgers agree apart from pending variances.
func (w *WarehouseConsignmentOwnership) Balanced(batchID string) (bool, error) {
	w.mu.RLock()
	defer w.mu.RUnlock()

	batch, ok := w.batches[batchID]
	if !ok {
		return false, ErrBatchNotFound
	}

	pending := 0
	for _, variance := range w.variances {
		if variance.BatchID == batchID && variance.Status == VariancePending {
			pending += variance.Delta
		}
	}

	physicalTotal := batch.physical.InStock + batch.physical.Consuming + batch.physical.Shipped
	ownershipTotal := batch.ownership.SupplierHeld + batch.ownership.Transferring + batch.ownership.OwnHeld
	return physicalTotal == ownershipTotal+pending, nil
}

func (w *WarehouseConsignmentOwnership) supplierBatchesFIFO(supplier string) []*consignmentBatch {
	batches := make([]*consignmentBatch, 0)
	for _, batchID := range w.batchIDs {
		batch := w.batches[batchID]
		if batch.physical.Supplier == supplier {
			batches = append(batches, batch)
		}
	}
	sort.SliceStable(batches, func(i, j int) bool {
		if batches[i].receivedAt.Equal(batches[j].receivedAt) {
			return batches[i].sequence < batches[j].sequence
		}
		return batches[i].receivedAt.Before(batches[j].receivedAt)
	})
	return batches
}

func (w *WarehouseConsignmentOwnership) newTransferOrderLocked(batch *consignmentBatch, qty int) TransferOrder {
	w.orderSeq++
	order := TransferOrder{
		ID:        fmt.Sprintf("TR-%04d", w.orderSeq),
		BatchID:   batch.physical.BatchID,
		Supplier:  batch.physical.Supplier,
		Qty:       qty,
		Status:    TransferPending,
		CreatedAt: w.now,
	}
	w.transferOrders[order.ID] = order
	w.transferOrderIDs = append(w.transferOrderIDs, order.ID)
	w.openByBatch[order.BatchID] = order.ID
	return order
}

func batchAvailable(batch *consignmentBatch) int {
	available := batch.physical.InStock
	if batch.ownership.SupplierHeld < available {
		available = batch.ownership.SupplierHeld
	}
	if available < 0 {
		return 0
	}
	return available
}

func (w *WarehouseConsignmentOwnership) batchMovable(batch *consignmentBatch) int {
	physical := batch.physical.InStock
	supplier := batch.ownership.SupplierHeld
	if orderID, ok := w.openByBatch[batch.physical.BatchID]; ok {
		if order, found := w.transferOrders[orderID]; found && order.Status == TransferPending {
			physical -= order.Qty
			supplier -= order.Qty
		}
	}
	if supplier < physical {
		physical = supplier
	}
	if physical < 0 {
		return 0
	}
	return physical
}

func (w *WarehouseConsignmentOwnership) batchReturnable(batch *consignmentBatch) int {
	physical := batch.physical.InStock
	supplier := batch.ownership.SupplierHeld
	if orderID, ok := w.openByBatch[batch.physical.BatchID]; ok {
		if order, found := w.transferOrders[orderID]; found && order.Status == TransferPending {
			physical -= order.Qty
			supplier -= order.Qty
		}
	}
	if physical < supplier {
		supplier = physical
	}
	if supplier < 0 {
		return 0
	}
	return supplier
}

func copyTransferOrder(order TransferOrder) *TransferOrder {
	copied := order
	return &copied
}
