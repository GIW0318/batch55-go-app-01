package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-08"
)

func extraSumAllAvailable(t *testing.T, svc *impl.WarehouseBatchSplitMerge, ids []string) int {
	t.Helper()
	total := 0
	for _, id := range ids {
		qty, err := svc.AvailableQty(id)
		if err != nil {
			t.Fatalf("AvailableQty(%q) unexpected error: %v", id, err)
		}
		total += qty
	}
	return total
}

func TestExtraStaleMergeRejectedAfterSourceChange(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	extraReceive(t, svc, "xm-a", "SKU-1", 40, expiryDate(), "pass")
	extraReceive(t, svc, "xm-b", "SKU-1", 60, expiryDate(), "pass")

	order, err := svc.SubmitMerge([]string{"xm-a", "xm-b"})
	mustNoError(t, err)
	mustNoError(t, svc.Reserve("xm-a", 5))

	executed, err := svc.ExecuteMerge(order.OrderID)
	if !errors.Is(err, impl.ErrStaleVersion) {
		t.Fatalf("stale merge error = %v, want ErrStaleVersion", err)
	}
	if executed.MergedBatchID != "" || executed.Status != impl.OrderDraft {
		t.Fatalf("stale merge left record = %+v, want draft without merged batch", executed)
	}
	if nodes := svc.BatchTree("xm-a"); len(nodes) != 1 {
		t.Fatalf("tree changed after stale merge: %d nodes", len(nodes))
	}
	if qty, _ := svc.AvailableQty("xm-a"); qty != 35 {
		t.Fatalf("source a available = %d, want 35", qty)
	}
	if qty, _ := svc.AvailableQty("xm-b"); qty != 60 {
		t.Fatalf("source b available = %d, want 60", qty)
	}
}

func TestExtraCancelMergeRejectedAfterMergedShipped(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	extraReceive(t, svc, "cm-a", "SKU-1", 30, expiryDate(), "pass")
	extraReceive(t, svc, "cm-b", "SKU-1", 70, expiryDate(), "pass")
	order, err := svc.SubmitMerge([]string{"cm-a", "cm-b"})
	mustNoError(t, err)
	executed, err := svc.ExecuteMerge(order.OrderID)
	mustNoError(t, err)

	mustNoError(t, svc.Ship(executed.MergedBatchID, 10))
	if err := svc.CancelMerge(order.OrderID); !errors.Is(err, impl.ErrBatchShipped) {
		t.Fatalf("cancel shipped merge error = %v, want ErrBatchShipped", err)
	}
	if qty, _ := svc.AvailableQty(executed.MergedBatchID); qty != 90 {
		t.Fatalf("merged available after ship = %d, want 90", qty)
	}
	source, ok := svc.Node("cm-a")
	if !ok || source.Status != impl.BatchMerged || source.Quantity != 0 {
		t.Fatalf("source disturbed by rejected cancel: %+v, ok=%v", source, ok)
	}
}

func TestExtraCancelMergeRejectedWhenMergedReserved(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	extraReceive(t, svc, "cr-a", "SKU-1", 30, expiryDate(), "pass")
	extraReceive(t, svc, "cr-b", "SKU-1", 70, expiryDate(), "pass")
	order, err := svc.SubmitMerge([]string{"cr-a", "cr-b"})
	mustNoError(t, err)
	executed, err := svc.ExecuteMerge(order.OrderID)
	mustNoError(t, err)

	mustNoError(t, svc.Reserve(executed.MergedBatchID, 7))
	if err := svc.CancelMerge(order.OrderID); !errors.Is(err, impl.ErrBatchReserved) {
		t.Fatalf("cancel reserved merge error = %v, want ErrBatchReserved", err)
	}
	if qty, _ := svc.AvailableQty(executed.MergedBatchID); qty != 93 {
		t.Fatalf("merged available after reserve = %d, want 93", qty)
	}
}

func TestExtraRepeatedPartialSplitKeepsSourceChain(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	extraReceive(t, svc, "chain-root", "SKU-9", 100, expiryDate(), "pass")

	first, err := svc.SubmitSplit("chain-root", []int{30})
	mustNoError(t, err)
	firstExec, err := svc.ExecuteSplit(first.OrderID)
	mustNoError(t, err)

	second, err := svc.SubmitSplit("chain-root", []int{20})
	mustNoError(t, err)
	secondExec, err := svc.ExecuteSplit(second.OrderID)
	mustNoError(t, err)

	root, ok := svc.Node("chain-root")
	if !ok {
		t.Fatal("root missing")
	}
	if root.Status != impl.BatchPartialSplit || root.Quantity != 50 {
		t.Fatalf("root = %+v, want partial_split with 50", root)
	}
	if tree := svc.BatchTree("chain-root"); len(tree) != 3 {
		t.Fatalf("chain tree nodes = %d, want 3: %+v", len(tree), tree)
	}

	childIDs := append(append([]string{}, firstExec.ChildBatchIDs...), secondExec.ChildBatchIDs...)
	wantQty := map[string]int{firstExec.ChildBatchIDs[0]: 30, secondExec.ChildBatchIDs[0]: 20}
	for _, childID := range childIDs {
		child, ok := svc.Node(childID)
		if !ok {
			t.Fatalf("child %s missing", childID)
		}
		if child.SKU != "SKU-9" || !child.Expiry.Equal(expiryDate()) || child.QCStatus != "pass" {
			t.Fatalf("child %s inherited fields = %q/%v/%q", childID, child.SKU, child.Expiry, child.QCStatus)
		}
		if child.ParentID != "chain-root" || len(child.SourceIDs) != 1 || child.SourceIDs[0] != "chain-root" {
			t.Fatalf("child %s lineage = parent %q sources %v", childID, child.ParentID, child.SourceIDs)
		}
		if qty, _ := svc.AvailableQty(childID); qty != wantQty[childID] {
			t.Fatalf("child %s qty = %d, want %d", childID, qty, wantQty[childID])
		}
	}
	if total := totalAvailable(t, svc, "chain-root"); total != 100 {
		t.Fatalf("chain total = %d, want 100", total)
	}

	// 撤销第一单（其子批次是叶子），第二单仍然有效，来源链不丢。
	mustNoError(t, svc.CancelSplit(first.OrderID))
	rootAfter, _ := svc.Node("chain-root")
	if rootAfter.Status != impl.BatchPartialSplit || rootAfter.Quantity != 80 {
		t.Fatalf("root after cancelling first split = %+v, want partial_split 80", rootAfter)
	}
	firstChild, _ := svc.Node(firstExec.ChildBatchIDs[0])
	if firstChild.Status != impl.BatchCancelled || firstChild.Quantity != 0 {
		t.Fatalf("cancelled first child = %+v, want cancelled zero", firstChild)
	}
	if qty, _ := svc.AvailableQty(secondExec.ChildBatchIDs[0]); qty != 20 {
		t.Fatalf("second child qty = %d, want 20", qty)
	}
	if total := totalAvailable(t, svc, "chain-root"); total != 100 {
		t.Fatalf("chain total after cancel = %d, want 100", total)
	}
}

func TestExtraMergeThenCancelMergeThenCancelSplitConserves(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	extraReceive(t, svc, "loop-root", "SKU-1", 100, expiryDate(), "pass")

	splitOrder, err := svc.SubmitSplit("loop-root", []int{30, 70})
	mustNoError(t, err)
	splitExec, err := svc.ExecuteSplit(splitOrder.OrderID)
	mustNoError(t, err)
	child30 := splitExec.ChildBatchIDs[0]
	child70 := splitExec.ChildBatchIDs[1]

	mergeOrder, err := svc.SubmitMerge([]string{child30, child70})
	mustNoError(t, err)
	mergeExec, err := svc.ExecuteMerge(mergeOrder.OrderID)
	mustNoError(t, err)
	mergedID := mergeExec.MergedBatchID
	if total := totalAvailable(t, svc, mergedID); total != 100 {
		t.Fatalf("merged tree total = %d, want 100", total)
	}

	mustNoError(t, svc.CancelMerge(mergeOrder.OrderID))
	if total := totalAvailable(t, svc, mergedID); total != 100 {
		t.Fatalf("after merge cancel total = %d, want 100", total)
	}

	mustNoError(t, svc.CancelSplit(splitOrder.OrderID))
	if total := totalAvailable(t, svc, "loop-root"); total != 100 {
		t.Fatalf("after split cancel total = %d, want 100", total)
	}
	if sum := extraSumAllAvailable(t, svc, []string{"loop-root", child30, child70, mergedID}); sum != 100 {
		t.Fatalf("global tracked available sum = %d, want 100", sum)
	}
	root, _ := svc.Node("loop-root")
	if root.Status != impl.BatchAvailable || root.Quantity != 100 {
		t.Fatalf("root after full reverse loop = %+v, want available 100", root)
	}
}

func TestExtraOrderStateMachineAndNotFound(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	extraReceive(t, svc, "sm-b", "SKU-1", 100, expiryDate(), "pass")

	splitOrder, err := svc.SubmitSplit("sm-b", []int{10})
	mustNoError(t, err)
	if _, err := svc.ExecuteSplit(splitOrder.OrderID); err != nil {
		t.Fatalf("execute split: %v", err)
	}
	if _, err := svc.ExecuteSplit(splitOrder.OrderID); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("double execute split err = %v, want ErrOrderState", err)
	}
	if err := svc.CancelSplit(splitOrder.OrderID); err != nil {
		t.Fatalf("cancel executed split: %v", err)
	}
	if err := svc.CancelSplit(splitOrder.OrderID); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("double cancel split err = %v, want ErrOrderState", err)
	}

	draftSplit, err := svc.SubmitSplit("sm-b", []int{5})
	mustNoError(t, err)
	if err := svc.CancelSplit(draftSplit.OrderID); err != nil {
		t.Fatalf("cancel draft split: %v", err)
	}
	if _, err := svc.ExecuteSplit(draftSplit.OrderID); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("execute cancelled draft split err = %v, want ErrOrderState", err)
	}

	extraReceive(t, svc, "sm-a", "SKU-1", 10, expiryDate(), "pass")
	extraReceive(t, svc, "sm-c", "SKU-1", 20, expiryDate(), "pass")
	mergeOrder, err := svc.SubmitMerge([]string{"sm-a", "sm-c"})
	mustNoError(t, err)
	if _, err := svc.ExecuteMerge(mergeOrder.OrderID); err != nil {
		t.Fatalf("execute merge: %v", err)
	}
	if _, err := svc.ExecuteMerge(mergeOrder.OrderID); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("double execute merge err = %v, want ErrOrderState", err)
	}
	if err := svc.CancelMerge(mergeOrder.OrderID); err != nil {
		t.Fatalf("cancel merge: %v", err)
	}
	if err := svc.CancelMerge(mergeOrder.OrderID); !errors.Is(err, impl.ErrOrderState) {
		t.Fatalf("double cancel merge err = %v, want ErrOrderState", err)
	}

	if _, err := svc.AvailableQty("missing"); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("AvailableQty missing err = %v, want ErrBatchNotFound", err)
	}
	if _, ok := svc.Node("missing"); ok {
		t.Fatal("Node(missing) reported ok")
	}
	if _, err := svc.ExecuteSplit("no-split"); !errors.Is(err, impl.ErrSplitOrderNotFound) {
		t.Fatalf("ExecuteSplit missing err = %v", err)
	}
	if err := svc.CancelSplit("no-split"); !errors.Is(err, impl.ErrSplitOrderNotFound) {
		t.Fatalf("CancelSplit missing err = %v", err)
	}
	if _, err := svc.ExecuteMerge("no-merge"); !errors.Is(err, impl.ErrMergeOrderNotFound) {
		t.Fatalf("ExecuteMerge missing err = %v", err)
	}
	if err := svc.CancelMerge("no-merge"); !errors.Is(err, impl.ErrMergeOrderNotFound) {
		t.Fatalf("CancelMerge missing err = %v", err)
	}
	if err := svc.Reserve("missing", 1); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("Reserve missing err = %v", err)
	}
	if err := svc.Ship("missing", 1); !errors.Is(err, impl.ErrBatchNotFound) {
		t.Fatalf("Ship missing err = %v", err)
	}
	if _, err := svc.ReceiveBatch("sm-b", "SKU-1", 1, expiryDate(), "pass"); !errors.Is(err, impl.ErrBatchExists) {
		t.Fatalf("duplicate receive err = %v, want ErrBatchExists", err)
	}
}

func TestExtraConcurrentSplitsAdjudicateByVersion(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	const initialQty = 100
	extraReceive(t, svc, "conc-shared", "SKU-C", initialQty, expiryDate(), "pass")

	const workers = 12
	var successes atomic.Int64
	var staleRetries atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for attempt := 0; attempt < 200; attempt++ {
				order, err := svc.SubmitSplit("conc-shared", []int{1})
				if err != nil {
					t.Errorf("concurrent submit failed: %v", err)
					return
				}
				_, err = svc.ExecuteSplit(order.OrderID)
				if err == nil {
					successes.Add(1)
					return
				}
				if errors.Is(err, impl.ErrStaleVersion) {
					staleRetries.Add(1)
					continue
				}
				t.Errorf("concurrent execute unexpected error: %v", err)
				return
			}
			t.Errorf("worker exhausted retries without success")
		}()
	}
	wg.Wait()

	if successes.Load() != workers {
		t.Fatalf("successful splits = %d, want %d (stale retries %d)", successes.Load(), workers, staleRetries.Load())
	}
	root, ok := svc.Node("conc-shared")
	if !ok || root.Quantity != initialQty-workers {
		t.Fatalf("shared root = %+v ok=%v, want quantity %d", root, ok, initialQty-workers)
	}
	if tree := svc.BatchTree("conc-shared"); len(tree) != 1+workers {
		t.Fatalf("concurrent tree nodes = %d, want %d", len(tree), 1+workers)
	}
	if total := totalAvailable(t, svc, "conc-shared"); total != initialQty {
		t.Fatalf("concurrent tree total = %d, want %d", total, initialQty)
	}
}

func TestExtraMergeRejectsReservedSourceAtSubmit(t *testing.T) {
	svc := impl.NewWarehouseBatchSplitMerge()
	extraReceive(t, svc, "mr-a", "SKU-1", 30, expiryDate(), "pass")
	extraReceive(t, svc, "mr-b", "SKU-1", 70, expiryDate(), "pass")
	mustNoError(t, svc.Reserve("mr-a", 1))
	if _, err := svc.SubmitMerge([]string{"mr-a", "mr-b"}); !errors.Is(err, impl.ErrIncompatibleMerge) {
		t.Fatalf("merge with reserved source err = %v, want ErrIncompatibleMerge per spec", err)
	}
}

func extraReceive(t *testing.T, svc *impl.WarehouseBatchSplitMerge, batchID, sku string, quantity int, expiry time.Time, qcStatus string) {
	t.Helper()
	if _, err := svc.ReceiveBatch(batchID, sku, quantity, expiry, qcStatus); err != nil {
		t.Fatalf("ReceiveBatch(%s) unexpected error: %v", batchID, err)
	}
}
