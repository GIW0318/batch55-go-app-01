package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-09"
)

var whBase = time.Date(2026, 5, 31, 18, 0, 0, 0, time.UTC)

func newWarehouse() *impl.WarehouseConsignmentOwnership {
	w := impl.NewWarehouseConsignmentOwnership(impl.ConsignmentConfig{MaxBatches: 50})
	w.SetNow(whBase)
	return w
}

func receiveBatch(t *testing.T, w *impl.WarehouseConsignmentOwnership, batchID, supplier string, qty int, at time.Time) {
	t.Helper()
	if err := w.ReceiveBatch(batchID, "loc-1", supplier, qty, at); err != nil {
		t.Fatalf("ReceiveBatch(%q, %d) failed: %v", batchID, qty, err)
	}
}

func consumeStock(t *testing.T, w *impl.WarehouseConsignmentOwnership, supplier string, qty int) []string {
	t.Helper()
	orders, err := w.Consume(supplier, qty)
	if err != nil {
		t.Fatalf("Consume(%q, %d) failed: %v", supplier, qty, err)
	}
	return orders
}

func executeOrder(t *testing.T, w *impl.WarehouseConsignmentOwnership, orderID string) {
	t.Helper()
	if err := w.ExecuteTransfer(orderID); err != nil {
		t.Fatalf("ExecuteTransfer(%q) failed: %v", orderID, err)
	}
}

func completeOrder(t *testing.T, w *impl.WarehouseConsignmentOwnership, orderID string) {
	t.Helper()
	if err := w.CompleteTransfer(orderID); err != nil {
		t.Fatalf("CompleteTransfer(%q) failed: %v", orderID, err)
	}
}

func orderOf(t *testing.T, w *impl.WarehouseConsignmentOwnership, orderID string) impl.TransferOrder {
	t.Helper()
	order, ok := w.TransferOrder(orderID)
	if !ok {
		t.Fatalf("TransferOrder(%q) not found", orderID)
	}
	return order
}

func physicalOf(t *testing.T, w *impl.WarehouseConsignmentOwnership, batchID string) impl.PhysicalPosition {
	t.Helper()
	position, ok := w.Physical(batchID)
	if !ok {
		t.Fatalf("Physical(%q) not found", batchID)
	}
	return position
}

func ownershipOf(t *testing.T, w *impl.WarehouseConsignmentOwnership, batchID string) impl.OwnershipPosition {
	t.Helper()
	position, ok := w.Ownership(batchID)
	if !ok {
		t.Fatalf("Ownership(%q) not found", batchID)
	}
	return position
}

func balancedOf(t *testing.T, w *impl.WarehouseConsignmentOwnership, batchID string) bool {
	t.Helper()
	balanced, err := w.Balanced(batchID)
	if err != nil {
		t.Fatalf("Balanced(%q) failed: %v", batchID, err)
	}
	return balanced
}

func TestReceiveBatchPostsBothLedgers(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 50, whBase)

	physical := physicalOf(t, w, "B1")
	if physical.InStock != 50 || physical.Consuming != 0 || physical.Shipped != 0 {
		t.Fatalf("physical = in_stock %d consuming %d shipped %d, want 50/0/0", physical.InStock, physical.Consuming, physical.Shipped)
	}
	if physical.Supplier != "sup-1" || physical.Location != "loc-1" {
		t.Fatalf("physical batch binding = supplier %q location %q", physical.Supplier, physical.Location)
	}
	ownership := ownershipOf(t, w, "B1")
	if ownership.SupplierHeld != 50 || ownership.Transferring != 0 || ownership.OwnHeld != 0 {
		t.Fatalf("ownership = supplier %d transferring %d own %d, want 50/0/0", ownership.SupplierHeld, ownership.Transferring, ownership.OwnHeld)
	}
	if !balancedOf(t, w, "B1") {
		t.Fatal("both ledgers disagree right after receiving")
	}
}

func TestConsumeSelectsBatchesFirstInFirstOut(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 50, whBase)
	receiveBatch(t, w, "B2", "sup-1", 50, whBase.Add(time.Hour))

	orders := consumeStock(t, w, "sup-1", 60)
	if len(orders) != 2 {
		t.Fatalf("consume produced %d orders, want 2", len(orders))
	}
	first := orderOf(t, w, orders[0])
	second := orderOf(t, w, orders[1])
	if first.BatchID != "B1" || first.Qty != 50 {
		t.Fatalf("first order = batch %q qty %d, want B1/50", first.BatchID, first.Qty)
	}
	if second.BatchID != "B2" || second.Qty != 10 {
		t.Fatalf("second order = batch %q qty %d, want B2/10", second.BatchID, second.Qty)
	}
	if first.Status != impl.TransferPending || second.Status != impl.TransferPending {
		t.Fatalf("new orders = %q and %q, want pending", first.Status, second.Status)
	}
	if physicalOf(t, w, "B1").InStock != 50 || physicalOf(t, w, "B2").InStock != 50 {
		t.Fatal("pending orders already moved physical stock")
	}
	if !balancedOf(t, w, "B1") || !balancedOf(t, w, "B2") {
		t.Fatal("both ledgers disagree while orders are pending")
	}
}

func TestExecuteTransferMovesToConsuming(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 20, whBase)
	orders := consumeStock(t, w, "sup-1", 20)
	executeOrder(t, w, orders[0])

	physical := physicalOf(t, w, "B1")
	if physical.InStock != 0 || physical.Consuming != 20 || physical.Shipped != 0 {
		t.Fatalf("physical = in_stock %d consuming %d shipped %d, want 0/20/0", physical.InStock, physical.Consuming, physical.Shipped)
	}
	ownership := ownershipOf(t, w, "B1")
	if ownership.SupplierHeld != 0 || ownership.Transferring != 20 || ownership.OwnHeld != 0 {
		t.Fatalf("ownership = supplier %d transferring %d own %d, want 0/20/0", ownership.SupplierHeld, ownership.Transferring, ownership.OwnHeld)
	}
	if orderOf(t, w, orders[0]).Status != impl.TransferringState {
		t.Fatalf("executed order status = %q, want %q", orderOf(t, w, orders[0]).Status, impl.TransferringState)
	}
	if !balancedOf(t, w, "B1") {
		t.Fatal("both ledgers disagree after executing the transfer")
	}
}

func TestCompleteTransferMovesToShippedAndOwned(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 20, whBase)
	orders := consumeStock(t, w, "sup-1", 20)
	executeOrder(t, w, orders[0])
	completeOrder(t, w, orders[0])

	physical := physicalOf(t, w, "B1")
	if physical.InStock != 0 || physical.Consuming != 0 || physical.Shipped != 20 {
		t.Fatalf("physical = in_stock %d consuming %d shipped %d, want 0/0/20", physical.InStock, physical.Consuming, physical.Shipped)
	}
	ownership := ownershipOf(t, w, "B1")
	if ownership.SupplierHeld != 0 || ownership.Transferring != 0 || ownership.OwnHeld != 20 {
		t.Fatalf("ownership = supplier %d transferring %d own %d, want 0/0/20", ownership.SupplierHeld, ownership.Transferring, ownership.OwnHeld)
	}
	if orderOf(t, w, orders[0]).Status != impl.TransferCompleted {
		t.Fatalf("completed order status = %q, want %q", orderOf(t, w, orders[0]).Status, impl.TransferCompleted)
	}
	if !balancedOf(t, w, "B1") {
		t.Fatal("both ledgers disagree after completing the transfer")
	}
}

func TestOpenOrderBlocksSecondOrderOnBatch(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 50, whBase)
	consumeStock(t, w, "sup-1", 20)

	_, err := w.Consume("sup-1", 10)
	if !errors.Is(err, impl.ErrTransferInFlight) {
		t.Fatalf("second consume error = %v, want ErrTransferInFlight", err)
	}
	if got := physicalOf(t, w, "B1").InStock; got != 50 {
		t.Fatalf("in_stock = %d, want 50 after rejected consume", got)
	}
	if got := ownershipOf(t, w, "B1").SupplierHeld; got != 50 {
		t.Fatalf("supplier held = %d, want 50 after rejected consume", got)
	}
	if got := len(w.TransferOrders()); got != 1 {
		t.Fatalf("transfer order count = %d, want 1", got)
	}
}

func TestStocktakeCreatesSignedPendingVariance(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 100, whBase)

	variance, err := w.SubmitStocktake("B1", 90)
	if err != nil {
		t.Fatalf("SubmitStocktake failed: %v", err)
	}
	if variance.BatchID != "B1" || variance.Delta != -10 || variance.Status != impl.VariancePending {
		t.Fatalf("variance = %+v, want B1 delta -10 pending", variance)
	}
	if got := physicalOf(t, w, "B1").InStock; got != 90 {
		t.Fatalf("in_stock after stocktake = %d, want 90", got)
	}
	if got := ownershipOf(t, w, "B1").SupplierHeld; got != 100 {
		t.Fatalf("supplier held after stocktake = %d, want 100", got)
	}
	if !balancedOf(t, w, "B1") {
		t.Fatal("ledgers disagree with a pending variance")
	}
	if len(w.Variances()) != 1 {
		t.Fatalf("variance count = %d, want 1", len(w.Variances()))
	}
}

func TestClosePeriodRejectedWhileVariancePending(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 100, whBase)
	if _, err := w.SubmitStocktake("B1", 90); err != nil {
		t.Fatalf("SubmitStocktake failed: %v", err)
	}

	if err := w.ClosePeriod(); !errors.Is(err, impl.ErrPendingVariance) {
		t.Fatalf("ClosePeriod with pending variance error = %v, want ErrPendingVariance", err)
	}
	if err := w.AllocateVariance("B1", -10, 0); err != nil {
		t.Fatalf("AllocateVariance failed: %v", err)
	}
	if err := w.ClosePeriod(); err != nil {
		t.Fatalf("ClosePeriod after allocation failed: %v", err)
	}
}

func TestAllocateVarianceRebalancesOwnership(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 100, whBase)
	if _, err := w.SubmitStocktake("B1", 90); err != nil {
		t.Fatalf("SubmitStocktake failed: %v", err)
	}

	if err := w.AllocateVariance("B1", -10, 0); err != nil {
		t.Fatalf("AllocateVariance failed: %v", err)
	}
	ownership := ownershipOf(t, w, "B1")
	if ownership.SupplierHeld != 90 || ownership.OwnHeld != 0 {
		t.Fatalf("ownership = supplier %d own %d, want 90/0", ownership.SupplierHeld, ownership.OwnHeld)
	}
	if !balancedOf(t, w, "B1") {
		t.Fatal("ledgers disagree after allocating the variance")
	}
	variances := w.Variances()
	if len(variances) != 1 || variances[0].Status != impl.VarianceAllocated {
		t.Fatalf("variances = %+v, want one allocated record", variances)
	}
}

func TestReturnRejectsBeyondSupplierHeld(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 100, whBase)
	orders := consumeStock(t, w, "sup-1", 30)
	executeOrder(t, w, orders[0])
	completeOrder(t, w, orders[0])

	_, err := w.SubmitReturn("B1", 80)
	if !errors.Is(err, impl.ErrReturnExceedsHeld) {
		t.Fatalf("return beyond supplier held error = %v, want ErrReturnExceedsHeld", err)
	}
	if got := physicalOf(t, w, "B1").InStock; got != 70 {
		t.Fatalf("in_stock = %d, want 70 after rejected return", got)
	}
	if got := ownershipOf(t, w, "B1").SupplierHeld; got != 70 {
		t.Fatalf("supplier held = %d, want 70 after rejected return", got)
	}
}

func TestReturnDeductsSupplierHeldOnly(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 100, whBase)
	orders := consumeStock(t, w, "sup-1", 30)
	executeOrder(t, w, orders[0])
	completeOrder(t, w, orders[0])

	order, err := w.SubmitReturn("B1", 70)
	if err != nil {
		t.Fatalf("SubmitReturn failed: %v", err)
	}
	if order.Qty != 70 || order.Status != impl.ReturnDone || order.BatchID != "B1" {
		t.Fatalf("return order = %+v, want B1 qty 70 returned", order)
	}
	physical := physicalOf(t, w, "B1")
	if physical.InStock != 0 || physical.Shipped != 30 {
		t.Fatalf("physical = in_stock %d shipped %d, want 0/30", physical.InStock, physical.Shipped)
	}
	ownership := ownershipOf(t, w, "B1")
	if ownership.SupplierHeld != 0 || ownership.OwnHeld != 30 || ownership.Transferring != 0 {
		t.Fatalf("ownership = supplier %d own %d transferring %d, want 0/30/0", ownership.SupplierHeld, ownership.OwnHeld, ownership.Transferring)
	}
	if !balancedOf(t, w, "B1") {
		t.Fatal("ledgers disagree after returning supplier stock")
	}
}

func TestReturnCannotConsumeOwnedStock(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 100, whBase)
	orders := consumeStock(t, w, "sup-1", 30)
	executeOrder(t, w, orders[0])
	completeOrder(t, w, orders[0])

	if _, err := w.SubmitReturn("B1", 71); !errors.Is(err, impl.ErrReturnExceedsHeld) {
		t.Fatalf("return 71 error = %v, want ErrReturnExceedsHeld", err)
	}
	if _, err := w.SubmitReturn("B1", 70); err != nil {
		t.Fatalf("return 70 failed: %v", err)
	}
	if _, err := w.SubmitReturn("B1", 1); !errors.Is(err, impl.ErrReturnExceedsHeld) {
		t.Fatalf("return after supplier stock is exhausted error = %v, want ErrReturnExceedsHeld", err)
	}
	if got := ownershipOf(t, w, "B1").OwnHeld; got != 30 {
		t.Fatalf("own held = %d, want 30 kept intact", got)
	}
}

func TestConsumeAllOrNothingWhenShort(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 10, whBase)

	_, err := w.Consume("sup-1", 11)
	if !errors.Is(err, impl.ErrInsufficientStock) {
		t.Fatalf("short consume error = %v, want ErrInsufficientStock", err)
	}
	if got := len(w.TransferOrders()); got != 0 {
		t.Fatalf("transfer order count = %d, want 0 after rejected consume", got)
	}
	if got := physicalOf(t, w, "B1").InStock; got != 10 {
		t.Fatalf("in_stock = %d, want 10 after rejected consume", got)
	}
	if got := ownershipOf(t, w, "B1").SupplierHeld; got != 10 {
		t.Fatalf("supplier held = %d, want 10 after rejected consume", got)
	}
}

func TestTransferStateMachineRejectsRepeatExecute(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 10, whBase)
	orders := consumeStock(t, w, "sup-1", 10)
	executeOrder(t, w, orders[0])

	err := w.ExecuteTransfer(orders[0])
	if !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("second ExecuteTransfer error = %v, want ErrOrderState", err)
	}
	physical := physicalOf(t, w, "B1")
	if physical.InStock != 0 || physical.Consuming != 10 || physical.Shipped != 0 {
		t.Fatalf("physical after repeated execute = in_stock %d consuming %d shipped %d", physical.InStock, physical.Consuming, physical.Shipped)
	}
	if got := ownershipOf(t, w, "B1").Transferring; got != 10 {
		t.Fatalf("transferring = %d, want 10", got)
	}
}

func TestCompleteBeforeExecuteRejected(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 10, whBase)
	orders := consumeStock(t, w, "sup-1", 10)

	err := w.CompleteTransfer(orders[0])
	if !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("CompleteTransfer before execute error = %v, want ErrOrderState", err)
	}
	if got := orderOf(t, w, orders[0]).Status; got != impl.TransferPending {
		t.Fatalf("order status = %q, want pending", got)
	}
	if got := physicalOf(t, w, "B1").InStock; got != 10 {
		t.Fatalf("in_stock = %d, want 10", got)
	}
	if got := ownershipOf(t, w, "B1").SupplierHeld; got != 10 {
		t.Fatalf("supplier held = %d, want 10", got)
	}
}

func TestBatchEquationBalancedThroughMixedFlow(t *testing.T) {
	w := newWarehouse()
	receiveBatch(t, w, "B1", "sup-1", 50, whBase)
	receiveBatch(t, w, "B2", "sup-1", 50, whBase.Add(time.Hour))
	orders := consumeStock(t, w, "sup-1", 60)
	for _, orderID := range orders {
		executeOrder(t, w, orderID)
	}
	for _, orderID := range orders {
		completeOrder(t, w, orderID)
	}
	if !balancedOf(t, w, "B1") || !balancedOf(t, w, "B2") {
		t.Fatal("ledgers disagree after completing the FIFO consumption")
	}

	if _, err := w.SubmitStocktake("B2", 35); err != nil {
		t.Fatalf("SubmitStocktake failed: %v", err)
	}
	if !balancedOf(t, w, "B2") {
		t.Fatal("ledgers disagree with a pending variance on B2")
	}
	if err := w.AllocateVariance("B2", -5, 0); err != nil {
		t.Fatalf("AllocateVariance failed: %v", err)
	}
	if !balancedOf(t, w, "B1") || !balancedOf(t, w, "B2") {
		t.Fatal("ledgers disagree after allocating the B2 variance")
	}
	if err := w.ClosePeriod(); err != nil {
		t.Fatalf("ClosePeriod failed: %v", err)
	}

	physicalTotal := 50 + physicalOf(t, w, "B2").InStock + physicalOf(t, w, "B2").Shipped
	ownershipTotal := 50 + ownershipOf(t, w, "B2").SupplierHeld + ownershipOf(t, w, "B2").OwnHeld
	if physicalTotal != 95 || ownershipTotal != 95 {
		t.Fatalf("closed totals = physical %d ownership %d, want 95/95", physicalTotal, ownershipTotal)
	}
}
