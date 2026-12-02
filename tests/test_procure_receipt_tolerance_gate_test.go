package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-procure-04"
)

func newGate(t *testing.T, tolerance int) *impl.ProcureReceiptToleranceGate {
	t.Helper()
	g, err := impl.NewProcureReceiptToleranceGate(tolerance)
	if err != nil {
		t.Fatalf("NewProcureReceiptToleranceGate(%d): %v", tolerance, err)
	}
	return g
}

func issueLine(t *testing.T, g *impl.ProcureReceiptToleranceGate, lineID string, orderQty int) int {
	t.Helper()
	snapshot, err := g.IssueLine(lineID, orderQty)
	if err != nil {
		t.Fatalf("IssueLine(%q, %d): %v", lineID, orderQty, err)
	}
	return snapshot
}

func receive(t *testing.T, g *impl.ProcureReceiptToleranceGate, lineID, key string, qty int) impl.ReceiptResult {
	t.Helper()
	result, err := g.Receive(lineID, key, qty)
	if err != nil {
		t.Fatalf("Receive(%q, %q, %d): %v", lineID, key, qty, err)
	}
	return result
}

func TestIssueLineSnapshotsTolerance(t *testing.T) {
	g := newGate(t, 5)
	if got := issueLine(t, g, "L-1", 100); got != 5 {
		t.Fatalf("L-1 tolerance snapshot = %d, want 5", got)
	}
	if err := g.SetToleranceConfig(8); err != nil {
		t.Fatalf("SetToleranceConfig: %v", err)
	}
	snapshot, err := g.ToleranceSnapshot("L-1")
	if err != nil {
		t.Fatalf("ToleranceSnapshot: %v", err)
	}
	if snapshot != 5 {
		t.Fatalf("in-flight line tolerance = %d, want original 5", snapshot)
	}
	if got := issueLine(t, g, "L-2", 100); got != 8 {
		t.Fatalf("new line tolerance = %d, want updated 8", got)
	}
}

func TestReceiveWithinLimitPosts(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	result := receive(t, g, "L-1", "R-1", 104)
	if !result.Accepted || result.Status != impl.ReceiptPosted {
		t.Fatalf("result = %+v, want posted receipt", result)
	}
	if result.Quantity != 104 || result.Cumulative != 104 || result.Overage != 0 {
		t.Fatalf("result quantities = %+v, want qty 104 cumulative 104 overage 0", result)
	}
	limit, err := g.LineLimit("L-1")
	if err != nil {
		t.Fatalf("LineLimit: %v", err)
	}
	if limit != 105 {
		t.Fatalf("limit = %d, want 105", limit)
	}
}

func TestReceiveOverLimitRejectsWholeLine(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	receive(t, g, "L-1", "R-1", 104)
	result := receive(t, g, "L-1", "R-2", 2)
	if result.Accepted || result.Status != impl.ReceiptRejected {
		t.Fatalf("result = %+v, want whole-line rejection", result)
	}
	if result.Overage != 1 {
		t.Fatalf("overage = %d, want 1", result.Overage)
	}
	if result.Cumulative != 104 {
		t.Fatalf("rejected result cumulative = %d, want unchanged 104", result.Cumulative)
	}
	cumulative, err := g.LineCumulative("L-1")
	if err != nil {
		t.Fatalf("LineCumulative: %v", err)
	}
	if cumulative != 104 {
		t.Fatalf("line cumulative = %d, want 104", cumulative)
	}
	rejections := g.Rejections("L-1")
	if len(rejections) != 1 {
		t.Fatalf("len(rejections) = %d, want 1", len(rejections))
	}
	if rejections[0].ReceiptKey != "R-2" || rejections[0].Overage != 1 {
		t.Fatalf("rejection = %+v, want key R-2 with overage 1", rejections[0])
	}
}

func TestReceiveExactlyAtLimitAccepted(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	result := receive(t, g, "L-1", "R-1", 105)
	if !result.Accepted || result.Cumulative != 105 {
		t.Fatalf("result = %+v, want accepted at cumulative 105", result)
	}
}

func TestReceiveBeyondLimitByOneRejected(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	result := receive(t, g, "L-1", "R-1", 106)
	if result.Accepted || result.Overage != 1 {
		t.Fatalf("result = %+v, want rejected with overage 1", result)
	}
	cumulative, err := g.LineCumulative("L-1")
	if err != nil {
		t.Fatalf("LineCumulative: %v", err)
	}
	if cumulative != 0 {
		t.Fatalf("line cumulative = %d, want 0 after rejection", cumulative)
	}
}

func TestReceiptKeyIdempotent(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	first := receive(t, g, "L-1", "R-1", 10)
	second := receive(t, g, "L-1", "R-1", 50)
	if first.Quantity != 10 || second.Quantity != 10 {
		t.Fatalf("first qty = %d, second qty = %d, want both 10", first.Quantity, second.Quantity)
	}
	if second.Cumulative != 10 {
		t.Fatalf("second cumulative = %d, want 10", second.Cumulative)
	}
	cumulative, err := g.LineCumulative("L-1")
	if err != nil {
		t.Fatalf("LineCumulative: %v", err)
	}
	if cumulative != 10 {
		t.Fatalf("line cumulative = %d, want 10 after duplicate key", cumulative)
	}
	if result, ok := g.ReceiptByKey("R-1"); !ok || result.Quantity != 10 {
		t.Fatalf("ReceiptByKey = %+v, %v, want first result qty 10", result, ok)
	}
}

func TestRejectedReceiptKeyIdempotent(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	first := receive(t, g, "L-1", "R-1", 200)
	second := receive(t, g, "L-1", "R-1", 1)
	if first.Accepted || second.Accepted {
		t.Fatalf("first = %+v, second = %+v, want both rejected", first, second)
	}
	if first.Overage != 95 || second.Overage != 95 {
		t.Fatalf("overages = %d and %d, want both 95", first.Overage, second.Overage)
	}
	if len(g.Rejections("L-1")) != 1 {
		t.Fatalf("len(rejections) = %d, want 1 for duplicate rejected key", len(g.Rejections("L-1")))
	}
}

func TestClosedLineRejectsReceive(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	receive(t, g, "L-1", "R-1", 40)
	if err := g.CloseLine("L-1"); err != nil {
		t.Fatalf("CloseLine: %v", err)
	}
	if err := g.CloseLine("L-1"); err != nil {
		t.Fatalf("repeated CloseLine: %v", err)
	}
	closed, err := g.LineClosed("L-1")
	if err != nil {
		t.Fatalf("LineClosed: %v", err)
	}
	if !closed {
		t.Fatalf("LineClosed = false, want true")
	}
	_, err = g.Receive("L-1", "R-2", 1)
	if !errors.Is(err, impl.ErrLineClosed) {
		t.Fatalf("Receive on closed line err = %v, want ErrLineClosed", err)
	}
	cumulative, err := g.LineCumulative("L-1")
	if err != nil {
		t.Fatalf("LineCumulative: %v", err)
	}
	if cumulative != 40 {
		t.Fatalf("cumulative = %d, want 40 after closed-line rejection", cumulative)
	}
}

func TestUnknownLineAndInvalidQuantity(t *testing.T) {
	g := newGate(t, 5)
	if _, err := g.Receive("L-missing", "R-1", 1); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("Receive missing line err = %v, want ErrLineNotFound", err)
	}
	issueLine(t, g, "L-1", 100)
	if _, err := g.Receive("L-1", "R-1", 0); !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("Receive zero qty err = %v, want ErrInvalidQuantity", err)
	}
	if _, err := g.Receive("L-1", "R-2", -3); !errors.Is(err, impl.ErrInvalidQuantity) {
		t.Fatalf("Receive negative qty err = %v, want ErrInvalidQuantity", err)
	}
	if _, err := g.Receive("L-1", "", 1); !errors.Is(err, impl.ErrReceiptKeyEmpty) {
		t.Fatalf("Receive empty key err = %v, want ErrReceiptKeyEmpty", err)
	}
}

func TestToleranceConfigValidation(t *testing.T) {
	if _, err := impl.NewProcureReceiptToleranceGate(-1); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("constructor tolerance -1 err = %v, want ErrInvalidTolerance", err)
	}
	if _, err := impl.NewProcureReceiptToleranceGate(11); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("constructor tolerance 11 err = %v, want ErrInvalidTolerance", err)
	}
	g := newGate(t, 0)
	if err := g.SetToleranceConfig(-1); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("SetToleranceConfig(-1) err = %v, want ErrInvalidTolerance", err)
	}
	if err := g.SetToleranceConfig(11); !errors.Is(err, impl.ErrInvalidTolerance) {
		t.Fatalf("SetToleranceConfig(11) err = %v, want ErrInvalidTolerance", err)
	}
	if err := g.SetToleranceConfig(10); err != nil {
		t.Fatalf("SetToleranceConfig(10): %v", err)
	}
}

func TestDuplicateLineRejected(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	if _, err := g.IssueLine("L-1", 200); !errors.Is(err, impl.ErrLineExists) {
		t.Fatalf("duplicate IssueLine err = %v, want ErrLineExists", err)
	}
	limit, err := g.LineLimit("L-1")
	if err != nil {
		t.Fatalf("LineLimit: %v", err)
	}
	if limit != 105 {
		t.Fatalf("limit = %d, want original 105", limit)
	}
}

func TestConcurrentReceivesRespectCumulativeLimit(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	const workers = 10
	var wg sync.WaitGroup
	results := make(chan impl.ReceiptResult, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			result, err := g.Receive("L-1", "R-concurrent-"+string(rune('A'+n)), 15)
			if err != nil {
				t.Errorf("concurrent Receive: %v", err)
				return
			}
			results <- result
		}(i)
	}
	wg.Wait()
	close(results)
	var acceptedQty, rejected, overageTotal int
	for result := range results {
		if result.Accepted {
			acceptedQty += result.Quantity
		} else {
			rejected++
			overageTotal += result.Overage
		}
	}
	if acceptedQty != 105 {
		t.Fatalf("accepted quantity = %d, want 105", acceptedQty)
	}
	if rejected != 3 {
		t.Fatalf("rejected receipts = %d, want 3", rejected)
	}
	if overageTotal != 45 {
		t.Fatalf("overage total = %d, want 45", overageTotal)
	}
	cumulative, err := g.LineCumulative("L-1")
	if err != nil {
		t.Fatalf("LineCumulative: %v", err)
	}
	if cumulative != 105 {
		t.Fatalf("cumulative = %d, want 105", cumulative)
	}
}

func TestLineLimitUsesIntegerCeilingOfTolerance(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 101)
	limit, err := g.LineLimit("L-1")
	if err != nil {
		t.Fatalf("LineLimit: %v", err)
	}
	if limit != 106 {
		t.Fatalf("limit = %d, want 106", limit)
	}
	if result := receive(t, g, "L-1", "R-1", 106); !result.Accepted {
		t.Fatalf("receive 106 result = %+v, want accepted", result)
	}
	if result := receive(t, g, "L-1", "R-2", 1); result.Accepted || result.Overage != 1 {
		t.Fatalf("receive 107 result = %+v, want rejected with overage 1", result)
	}
}

func TestSnapshotRestorePreservesCumulativeAndReceiptKeys(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	receive(t, g, "L-1", "R-1", 40)
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := newGate(t, 0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	cumulative, err := restored.LineCumulative("L-1")
	if err != nil {
		t.Fatalf("restored LineCumulative: %v", err)
	}
	if cumulative != 40 {
		t.Fatalf("restored cumulative = %d, want 40", cumulative)
	}
	again := receive(t, restored, "L-1", "R-1", 10)
	if again.Quantity != 40 {
		t.Fatalf("restored duplicate key qty = %d, want first result 40", again.Quantity)
	}
	snapshot, err := restored.ToleranceSnapshot("L-1")
	if err != nil {
		t.Fatalf("restored ToleranceSnapshot: %v", err)
	}
	if snapshot != 5 {
		t.Fatalf("restored tolerance = %d, want 5", snapshot)
	}
}

func TestReceiptKeyIdempotentAcrossLines(t *testing.T) {
	g := newGate(t, 5)
	issueLine(t, g, "L-1", 100)
	issueLine(t, g, "L-2", 100)
	first := receive(t, g, "L-1", "R-shared", 10)
	second := receive(t, g, "L-2", "R-shared", 20)
	if second.LineID != "L-1" || second.Quantity != 10 || second.Cumulative != 10 {
		t.Fatalf("second = %+v, want first result for line L-1 qty 10", second)
	}
	if second.ReceiptKey != first.ReceiptKey {
		t.Fatalf("receipt keys differ: %q and %q", second.ReceiptKey, first.ReceiptKey)
	}
	cumulative, err := g.LineCumulative("L-2")
	if err != nil {
		t.Fatalf("LineCumulative L-2: %v", err)
	}
	if cumulative != 0 {
		t.Fatalf("L-2 cumulative = %d, want 0", cumulative)
	}
}
