package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-08"
)

func mustNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func expiryDate() time.Time {
	return time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC)
}

func totalAvailable(t *testing.T, svc *impl.WarehouseBatchSplitMerge, root string) int {
	t.Helper()
	total := 0
	for _, node := range svc.BatchTree(root) {
		if node.Status == impl.BatchMerged || node.Status == impl.BatchCancelled {
			continue
		}
		qty, err := svc.AvailableQty(node.BatchID)
		mustNoError(t, err)
		total += qty
	}
	return total
}

func TestReceiveBatchStoresAvailableNode(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	node, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	if node.BatchID != "b-1" || node.SKU != "SKU-1" {
		t.Fatalf("node identity = %q/%q, want b-1/SKU-1", node.BatchID, node.SKU)
	}
	if node.Quantity != 100 || node.Status != impl.BatchAvailable {
		t.Fatalf("node = %+v, want quantity 100 and available", node)
	}
	if node.Expiry != expiryDate() || node.QCStatus != "pass" {
		t.Fatalf("inherited fields = %v/%q, want %v/pass", node.Expiry, node.QCStatus, expiryDate())
	}
	qty, err := svc.AvailableQty("b-1")
	mustNoError(t, err)
	if qty != 100 {
		t.Fatalf("available quantity = %d, want 100", qty)
	}
}

func TestReceiveBatchRejectsNonPositiveQuantity(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-0", "SKU-1", 0, expiryDate(), "pass")
	if !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidQuantity", err)
	}
	_, err = svc.ReceiveBatch("b-neg", "SKU-1", -5, expiryDate(), "pass")
	if !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("negative quantity error = %v, want ErrInvalidQuantity", err)
	}
}

func TestSplitFullyMovesQuantityToChildren(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitSplit("b-1", []int{30, 70})
	mustNoError(t, err)
	executed, err := svc.ExecuteSplit(order.OrderID)
	mustNoError(t, err)
	if executed.Status != impl.OrderExecuted || len(executed.ChildBatchIDs) != 2 {
		t.Fatalf("executed split = %+v, want executed with two children", executed)
	}
	parent, ok := svc.Node("b-1")
	if !ok {
		t.Fatal("parent batch missing")
	}
	if parent.Status != impl.BatchSplit || parent.Quantity != 0 {
		t.Fatalf("parent = %+v, want split with zero quantity", parent)
	}
	qty30, err := svc.AvailableQty(executed.ChildBatchIDs[0])
	mustNoError(t, err)
	qty70, err := svc.AvailableQty(executed.ChildBatchIDs[1])
	mustNoError(t, err)
	if qty30 != 30 || qty70 != 70 {
		t.Fatalf("child quantities = %d/%d, want 30/70", qty30, qty70)
	}
	if total := totalAvailable(t, svc, "b-1"); total != 100 {
		t.Fatalf("tree available total = %d, want 100", total)
	}
}

func TestPartialSplitKeepsRemainingOnParent(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitSplit("b-1", []int{30})
	mustNoError(t, err)
	executed, err := svc.ExecuteSplit(order.OrderID)
	mustNoError(t, err)
	parent, ok := svc.Node("b-1")
	if !ok {
		t.Fatal("parent batch missing")
	}
	if parent.Status != impl.BatchPartialSplit {
		t.Fatalf("parent status = %q, want %q", parent.Status, impl.BatchPartialSplit)
	}
	if parent.Quantity != 70 {
		t.Fatalf("parent remaining = %d, want 70", parent.Quantity)
	}
	childQty, err := svc.AvailableQty(executed.ChildBatchIDs[0])
	mustNoError(t, err)
	if childQty != 30 {
		t.Fatalf("child quantity = %d, want 30", childQty)
	}
	if total := totalAvailable(t, svc, "b-1"); total != 100 {
		t.Fatalf("tree available total = %d, want 100", total)
	}
}

func TestSplitRejectsQuantityOverAvailable(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	_, err = svc.SubmitSplit("b-1", []int{60, 50})
	if !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("oversized split error = %v, want ErrInvalidQuantity", err)
	}
	if nodes := svc.BatchTree("b-1"); len(nodes) != 1 {
		t.Fatalf("tree nodes after rejected split = %d, want 1", len(nodes))
	}
	parent, ok := svc.Node("b-1")
	if !ok || parent.Quantity != 100 {
		t.Fatalf("parent = %+v, %v; want quantity 100", parent, ok)
	}
}

func TestSplitRejectsNonPositiveChildQuantity(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	if _, err := svc.SubmitSplit("b-1", []int{0, 30}); !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("zero child error = %v, want ErrInvalidQuantity", err)
	}
	if _, err := svc.SubmitSplit("b-1", []int{-10}); !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("negative child error = %v, want ErrInvalidQuantity", err)
	}
}

func TestCancelSplitRestoresParentQuantity(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitSplit("b-1", []int{30})
	mustNoError(t, err)
	executed, err := svc.ExecuteSplit(order.OrderID)
	mustNoError(t, err)
	mustNoError(t, svc.CancelSplit(order.OrderID))
	parent, ok := svc.Node("b-1")
	if !ok {
		t.Fatal("parent batch missing")
	}
	if parent.Status != impl.BatchAvailable || parent.Quantity != 100 {
		t.Fatalf("parent after split cancellation = %+v, want available 100", parent)
	}
	child, ok := svc.Node(executed.ChildBatchIDs[0])
	if !ok {
		t.Fatal("child batch missing")
	}
	if child.Status != impl.BatchCancelled {
		t.Fatalf("child status = %q, want %q", child.Status, impl.BatchCancelled)
	}
	if total := totalAvailable(t, svc, "b-1"); total != 100 {
		t.Fatalf("tree available total = %d, want 100", total)
	}
}

func TestCancelSplitRejectedAfterChildShipped(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitSplit("b-1", []int{30, 70})
	mustNoError(t, err)
	executed, err := svc.ExecuteSplit(order.OrderID)
	mustNoError(t, err)
	mustNoError(t, svc.Ship(executed.ChildBatchIDs[0], 10))
	err = svc.CancelSplit(order.OrderID)
	if !errors.Is(err, impl.ErrBatchShipped) {
		t.Fatalf("cancel split error = %v, want ErrBatchShipped", err)
	}
	qty, err := svc.AvailableQty(executed.ChildBatchIDs[0])
	mustNoError(t, err)
	if qty != 20 {
		t.Fatalf("shipped child available quantity = %d, want 20", qty)
	}
}

func TestCancelSplitRejectedWhenChildReserved(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitSplit("b-1", []int{30})
	mustNoError(t, err)
	executed, err := svc.ExecuteSplit(order.OrderID)
	mustNoError(t, err)
	mustNoError(t, svc.Reserve(executed.ChildBatchIDs[0], 5))
	err = svc.CancelSplit(order.OrderID)
	if !errors.Is(err, impl.ErrBatchReserved) {
		t.Fatalf("cancel split error = %v, want ErrBatchReserved", err)
	}
	qty, err := svc.AvailableQty(executed.ChildBatchIDs[0])
	mustNoError(t, err)
	if qty != 25 {
		t.Fatalf("reserved child available quantity = %d, want 25", qty)
	}
}

func TestMergeSameAttributesCreatesCombinedBatch(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-30", "SKU-1", 30, expiryDate(), "pass")
	mustNoError(t, err)
	_, err = svc.ReceiveBatch("b-70", "SKU-1", 70, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitMerge([]string{"b-30", "b-70"})
	mustNoError(t, err)
	executed, err := svc.ExecuteMerge(order.OrderID)
	mustNoError(t, err)
	if executed.Status != impl.OrderExecuted || executed.MergedBatchID == "" {
		t.Fatalf("executed merge = %+v, want executed with merged batch ID", executed)
	}
	merged, ok := svc.Node(executed.MergedBatchID)
	if !ok {
		t.Fatal("merged batch missing")
	}
	if merged.Quantity != 100 || merged.Status != impl.BatchAvailable {
		t.Fatalf("merged batch = %+v, want available 100", merged)
	}
	if merged.SKU != "SKU-1" || merged.Expiry != expiryDate() || merged.QCStatus != "pass" {
		t.Fatalf("merged inherited fields = %+v, want same attributes", merged)
	}
	for _, sourceID := range []string{"b-30", "b-70"} {
		source, ok := svc.Node(sourceID)
		if !ok {
			t.Fatalf("source %s missing", sourceID)
		}
		if source.Status != impl.BatchMerged || source.Quantity != 0 {
			t.Fatalf("source %s = %+v, want merged with zero quantity", sourceID, source)
		}
		qty, err := svc.AvailableQty(sourceID)
		mustNoError(t, err)
		if qty != 0 {
			t.Fatalf("source %s available quantity = %d, want 0", sourceID, qty)
		}
	}
	if total := totalAvailable(t, svc, executed.MergedBatchID); total != 100 {
		t.Fatalf("merged tree available total = %d, want 100", total)
	}
}

func TestMergeRejectsDifferentExpiry(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 30, expiryDate(), "pass")
	mustNoError(t, err)
	_, err = svc.ReceiveBatch("b-2", "SKU-1", 70, expiryDate().Add(24*time.Hour), "pass")
	mustNoError(t, err)
	_, err = svc.SubmitMerge([]string{"b-1", "b-2"})
	if !errors.Is(err, impl.ErrIncompatibleMerge) {
		t.Fatalf("different expiry merge error = %v, want ErrIncompatibleMerge", err)
	}
}

func TestMergeRejectsDifferentQCStatus(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 30, expiryDate(), "pass")
	mustNoError(t, err)
	_, err = svc.ReceiveBatch("b-2", "SKU-1", 70, expiryDate(), "hold")
	mustNoError(t, err)
	_, err = svc.SubmitMerge([]string{"b-1", "b-2"})
	if !errors.Is(err, impl.ErrIncompatibleMerge) {
		t.Fatalf("different QC merge error = %v, want ErrIncompatibleMerge", err)
	}
}

func TestMergeRejectsDifferentSKU(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 30, expiryDate(), "pass")
	mustNoError(t, err)
	_, err = svc.ReceiveBatch("b-2", "SKU-2", 70, expiryDate(), "pass")
	mustNoError(t, err)
	_, err = svc.SubmitMerge([]string{"b-1", "b-2"})
	if !errors.Is(err, impl.ErrIncompatibleMerge) {
		t.Fatalf("different SKU merge error = %v, want ErrIncompatibleMerge", err)
	}
}

func TestCancelMergeRestoresSources(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-30", "SKU-1", 30, expiryDate(), "pass")
	mustNoError(t, err)
	_, err = svc.ReceiveBatch("b-70", "SKU-1", 70, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitMerge([]string{"b-30", "b-70"})
	mustNoError(t, err)
	executed, err := svc.ExecuteMerge(order.OrderID)
	mustNoError(t, err)
	mustNoError(t, svc.CancelMerge(order.OrderID))
	for id, want := range map[string]int{"b-30": 30, "b-70": 70} {
		node, ok := svc.Node(id)
		if !ok {
			t.Fatalf("source %s missing after merge cancellation", id)
		}
		if node.Status != impl.BatchAvailable || node.Quantity != want {
			t.Fatalf("source %s = %+v, want available %d", id, node, want)
		}
	}
	merged, ok := svc.Node(executed.MergedBatchID)
	if !ok {
		t.Fatal("merged batch missing after cancellation")
	}
	if merged.Status != impl.BatchCancelled {
		t.Fatalf("merged batch status = %q, want %q", merged.Status, impl.BatchCancelled)
	}
	if total := totalAvailable(t, svc, executed.MergedBatchID); total != 100 {
		t.Fatalf("restored tree available total = %d, want 100", total)
	}
}

func TestStaleSplitOrderRejectedAfterBatchChange(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	_, err := svc.ReceiveBatch("b-1", "SKU-1", 100, expiryDate(), "pass")
	mustNoError(t, err)
	order, err := svc.SubmitSplit("b-1", []int{30})
	mustNoError(t, err)
	mustNoError(t, svc.Reserve("b-1", 10))
	_, err = svc.ExecuteSplit(order.OrderID)
	if !errors.Is(err, impl.ErrStaleVersion) {
		t.Fatalf("stale split execution error = %v, want ErrStaleVersion", err)
	}
	if nodes := svc.BatchTree("b-1"); len(nodes) != 1 {
		t.Fatalf("tree nodes after stale split = %d, want 1", len(nodes))
	}
	qty, err := svc.AvailableQty("b-1")
	mustNoError(t, err)
	if qty != 90 {
		t.Fatalf("root available quantity = %d, want 90", qty)
	}
}
