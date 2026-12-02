package task

import (
	"sync"
	"testing"

	impl "gsb/batch55-go-app-procure-01"
)

func TestProcureRequisitionConverterConcurrentRetryUsesOneOrder(t *testing.T) {
	c := impl.NewProcureRequisitionConverter()
	setupApprovedRequisition(t, c, "REQ-C", procureLineSpec{"L1", "widget", 10})
	lines := []impl.LineQty{{LineID: "L1", Qty: 4}}
	key := procureKey(t, c, "REQ-C", lines)

	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]*impl.PurchaseOrder, 2)
	errs := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = c.Convert("REQ-C", "SUP-A", key, lines)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range results {
		if errs[i] != nil {
			t.Fatalf("Convert #%d error = %v", i+1, errs[i])
		}
	}
	if results[0].ID != results[1].ID {
		t.Fatalf("order IDs = %q, %q, want identical", results[0].ID, results[1].ID)
	}
	t.Logf("concurrent retry results: #1=%s supplier=%s, #2=%s supplier=%s", results[0].ID, results[0].Supplier, results[1].ID, results[1].Supplier)
	if got := mustRemaining(t, c, "REQ-C", "L1"); got != 6 {
		t.Fatalf("Remaining() = %d, want 6", got)
	}
	if got := len(c.ConversionRecords("REQ-C")); got != 1 {
		t.Fatalf("conversion records = %d, want 1", got)
	}
}
