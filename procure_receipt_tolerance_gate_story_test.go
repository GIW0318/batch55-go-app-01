package task

import (
	"errors"
	"sync"
	"testing"
)

func deskMustGate(t *testing.T, tolerance int) *ProcureReceiptToleranceGate {
	t.Helper()
	gate, err := NewProcureReceiptToleranceGate(tolerance)
	if err != nil {
		t.Fatalf("NewProcureReceiptToleranceGate(%d): %v", tolerance, err)
	}
	return gate
}

// TestDeskStoryReconciliation104_2_1 reproduces the two record sheets on the
// receiving desk: order 100 at issue tolerance 5%, arrivals 104, 2 and 1.
// The correct ledger is 104 posted, the 2 whole-line rejected with overage 1
// (ledger stays 104), then 1 posted to the hard cap 105.
func TestDeskStoryReconciliation104_2_1(t *testing.T) {
	gate := deskMustGate(t, 5)
	snapshot, err := gate.IssueLine("PO-1", 100)
	if err != nil {
		t.Fatalf("IssueLine: %v", err)
	}
	if snapshot != 5 {
		t.Fatalf("tolerance snapshot = %d, want 5", snapshot)
	}
	if limit, err := gate.LineLimit("PO-1"); err != nil || limit != 105 {
		t.Fatalf("LineLimit = (%d, %v), want 105", limit, err)
	}

	first, err := gate.Receive("PO-1", "ARR-104", 104)
	if err != nil {
		t.Fatalf("Receive 104: %v", err)
	}
	if !first.Accepted || first.Status != ReceiptPosted || first.Cumulative != 104 || first.Overage != 0 {
		t.Fatalf("ARR-104 result = %+v", first)
	}

	second, err := gate.Receive("PO-1", "ARR-2", 2)
	if err != nil {
		t.Fatalf("Receive 2: %v", err)
	}
	if second.Accepted || second.Status != ReceiptRejected {
		t.Fatalf("ARR-2 = %+v, want whole-line rejection", second)
	}
	if second.Overage != 1 || second.Cumulative != 104 || second.Quantity != 2 {
		t.Fatalf("ARR-2 rejection fields = %+v, want qty2 cumulative104 overage1", second)
	}

	cumulative, err := gate.LineCumulative("PO-1")
	if err != nil {
		t.Fatalf("LineCumulative: %v", err)
	}
	if cumulative != 104 {
		t.Fatalf("ledger after rejected 2 = %d, want 104 (no partial posting)", cumulative)
	}

	rejections := gate.Rejections("PO-1")
	if len(rejections) != 1 {
		t.Fatalf("rejections = %+v, want exactly one", rejections)
	}
	record := rejections[0]
	if record.ReceiptKey != "ARR-2" || record.Quantity != 2 || record.Cumulative != 104 || record.Overage != 1 || record.LineID != "PO-1" {
		t.Fatalf("rejection record = %+v, want key ARR-2 qty2 cum104 overage1 line PO-1", record)
	}

	third, err := gate.Receive("PO-1", "ARR-1", 1)
	if err != nil {
		t.Fatalf("Receive 1: %v", err)
	}
	if !third.Accepted || third.Cumulative != 105 || third.Overage != 0 {
		t.Fatalf("ARR-1 result = %+v, want posted cumulative 105", third)
	}
	if cumulative, _ := gate.LineCumulative("PO-1"); cumulative != 105 {
		t.Fatalf("final ledger = %d, want hard cap 105", cumulative)
	}

	// Replaying the rejected key returns the first rejection verbatim and does
	// not add a second rejection record or move the ledger.
	replayReject, err := gate.Receive("PO-1", "ARR-2", 999)
	if err != nil {
		t.Fatalf("replay ARR-2: %v", err)
	}
	if replayReject.Accepted || replayReject.Overage != 1 || replayReject.Quantity != 2 || replayReject.Cumulative != 104 {
		t.Fatalf("replayed rejection = %+v, want first ARR-2 conclusion", replayReject)
	}
	if len(gate.Rejections("PO-1")) != 1 {
		t.Fatalf("duplicate rejected key appended a rejection record")
	}

	// Replaying the posted key ignores the new payload and returns the first.
	replayPost, err := gate.Receive("PO-1", "ARR-104", 1)
	if err != nil {
		t.Fatalf("replay ARR-104: %v", err)
	}
	if !replayPost.Accepted || replayPost.Quantity != 104 || replayPost.Cumulative != 104 {
		t.Fatalf("replayed posted result = %+v, want first qty104 cum104", replayPost)
	}
	if stored, ok := gate.ReceiptByKey("ARR-2"); !ok || stored.Overage != 1 || stored.Accepted {
		t.Fatalf("ReceiptByKey(ARR-2) = %+v, %v", stored, ok)
	}
}

func TestDeskToleranceZeroIsStrictAndSplitLinesDoNotMerge(t *testing.T) {
	gate := deskMustGate(t, 0)
	if snap, err := gate.IssueLine("PO-A", 100); err != nil || snap != 0 {
		t.Fatalf("IssueLine PO-A snap = %d, %v", snap, err)
	}
	if limit, _ := gate.LineLimit("PO-A"); limit != 100 {
		t.Fatalf("tol 0 limit = %d, want exactly order qty 100", limit)
	}
	posted, err := gate.Receive("PO-A", "A-100", 100)
	if err != nil || !posted.Accepted || posted.Cumulative != 100 {
		t.Fatalf("exact-order receipt = %+v, %v", posted, err)
	}
	over, err := gate.Receive("PO-A", "A-1", 1)
	if err != nil {
		t.Fatalf("over-cap receipt should be a result, not error: %v", err)
	}
	if over.Accepted || over.Overage != 1 || over.Cumulative != 100 {
		t.Fatalf("tol-0 over receipt = %+v, want rejected overage1 at cum100", over)
	}

	// Same material split across two purchase orders keeps separate ledgers.
	// Raising the config after PO-A was issued only affects the new line;
	// PO-A keeps its strict tolerance-0 snapshot.
	if err := gate.SetToleranceConfig(5); err != nil {
		t.Fatalf("SetToleranceConfig(5): %v", err)
	}
	if _, err := gate.IssueLine("PO-B", 100); err != nil {
		t.Fatalf("IssueLine PO-B: %v", err)
	}
	if _, err := gate.Receive("PO-B", "B-104", 104); err != nil {
		t.Fatalf("PO-B receive 104: %v", err)
	}
	if cumA, _ := gate.LineCumulative("PO-A"); cumA != 100 {
		t.Fatalf("PO-A cumulative = %d, want 100 (not merged with PO-B)", cumA)
	}
	if cumB, _ := gate.LineCumulative("PO-B"); cumB != 104 {
		t.Fatalf("PO-B cumulative = %d, want 104", cumB)
	}
}

func TestDeskCloseUnknownLineAndCloseIdempotent(t *testing.T) {
	gate := deskMustGate(t, 5)
	if err := gate.CloseLine("GHOST"); !errors.Is(err, ErrLineNotFound) {
		t.Fatalf("CloseLine unknown = %v, want ErrLineNotFound", err)
	}
	if _, err := gate.LineCumulative("GHOST"); !errors.Is(err, ErrLineNotFound) {
		t.Fatalf("LineCumulative unknown = %v, want ErrLineNotFound", err)
	}
	if _, err := gate.LineLimit("GHOST"); !errors.Is(err, ErrLineNotFound) {
		t.Fatalf("LineLimit unknown = %v, want ErrLineNotFound", err)
	}
	if _, err := gate.ToleranceSnapshot("GHOST"); !errors.Is(err, ErrLineNotFound) {
		t.Fatalf("ToleranceSnapshot unknown = %v, want ErrLineNotFound", err)
	}

	if _, err := gate.IssueLine("PO-C", 50); err != nil {
		t.Fatalf("IssueLine: %v", err)
	}
	if _, err := gate.Receive("PO-C", "C-1", 30); err != nil {
		t.Fatalf("Receive: %v", err)
	}
	if err := gate.CloseLine("PO-C"); err != nil {
		t.Fatalf("first CloseLine: %v", err)
	}
	if err := gate.CloseLine("PO-C"); err != nil {
		t.Fatalf("idempotent CloseLine: %v", err)
	}
	if closed, _ := gate.LineClosed("PO-C"); !closed {
		t.Fatalf("LineClosed = false, want true")
	}
	_, err := gate.Receive("PO-C", "C-2", 1)
	if !errors.Is(err, ErrLineClosed) {
		t.Fatalf("Receive after close = %v, want ErrLineClosed", err)
	}
	if cum, _ := gate.LineCumulative("PO-C"); cum != 30 {
		t.Fatalf("posted quantity after close changed to %d, want 30", cum)
	}
}

func TestDeskSnapshotRestoreKeepsRejectionsAndClosedState(t *testing.T) {
	gate := deskMustGate(t, 5)
	if _, err := gate.IssueLine("PO-R", 100); err != nil {
		t.Fatalf("IssueLine: %v", err)
	}
	if _, err := gate.Receive("PO-R", "R-post", 40); err != nil {
		t.Fatalf("post: %v", err)
	}
	if _, err := gate.Receive("PO-R", "R-rej", 200); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if err := gate.CloseLine("PO-R"); err != nil {
		t.Fatalf("CloseLine: %v", err)
	}
	data, err := gate.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}

	restored := deskMustGate(t, 0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if cum, err := restored.LineCumulative("PO-R"); err != nil || cum != 40 {
		t.Fatalf("restored cumulative = (%d,%v), want 40", cum, err)
	}
	if snap, err := restored.ToleranceSnapshot("PO-R"); err != nil || snap != 5 {
		t.Fatalf("restored tolerance = (%d,%v), want snap 5", snap, err)
	}
	if closed, _ := restored.LineClosed("PO-R"); !closed {
		t.Fatalf("restored closed = false, want true")
	}
	list := restored.Rejections("PO-R")
	if len(list) != 1 || list[0].ReceiptKey != "R-rej" || list[0].Overage != 135 || list[0].Cumulative != 40 {
		t.Fatalf("restored rejections = %+v", list)
	}
	replayed, err := restored.Receive("PO-R", "R-rej", 1)
	if err != nil {
		t.Fatalf("replay rejected key after restore: %v", err)
	}
	if replayed.Accepted || replayed.Overage != 135 || replayed.Quantity != 200 || replayed.Cumulative != 40 {
		t.Fatalf("post-restore replay = %+v, want first rejection qty200 cum40 overage135", replayed)
	}
	postReplay, err := restored.Receive("PO-R", "R-post", 999)
	if err != nil {
		t.Fatalf("replay posted key after restore: %v", err)
	}
	if !postReplay.Accepted || postReplay.Quantity != 40 {
		t.Fatalf("post-restore posted replay = %+v, want first qty40", postReplay)
	}
	if _, err := restored.Receive("PO-R", "R-new", 1); !errors.Is(err, ErrLineClosed) {
		t.Fatalf("new receipt on restored closed line err = %v, want ErrLineClosed", err)
	}
	// The exported default tolerance travels with the snapshot too.
	if snap, err := restored.IssueLine("PO-NEW", 10); err != nil || snap != 5 {
		t.Fatalf("new line after restore snapshot = (%d,%v), want restored default 5", snap, err)
	}
}

func TestDeskConcurrentLinesAndSnapshotStayWithinHardCap(t *testing.T) {
	gate := deskMustGate(t, 5)
	const lineCount = 8
	const workersPerLine = 12
	const qty = 7

	for line := 0; line < lineCount; line++ {
		lineID := string(rune('A'+line)) + "-PO"
		if _, err := gate.IssueLine(lineID, 100); err != nil {
			t.Fatalf("IssueLine %s: %v", lineID, err)
		}
	}

	var wg sync.WaitGroup
	var resultsMu sync.Mutex
	postedSum := make(map[string]int)
	for line := 0; line < lineCount; line++ {
		lineID := string(rune('A'+line)) + "-PO"
		for worker := 0; worker < workersPerLine; worker++ {
			wg.Add(1)
			go func(lineID string, worker int) {
				defer wg.Done()
				key := lineID + "-K" + string(rune('a'+worker)) + "-" + string(rune('a'+(worker%26)))
				result, err := gate.Receive(lineID, key, qty)
				if err != nil {
					t.Errorf("Receive %s: %v", key, err)
					return
				}
				if result.Cumulative > 105 {
					t.Errorf("result cumulative %d exceeds hard cap 105", result.Cumulative)
				}
				resultsMu.Lock()
				if result.Accepted {
					postedSum[lineID] += result.Quantity
				}
				resultsMu.Unlock()
			}(lineID, worker)
		}
	}

	snapshotDone := make(chan struct{})
	go func() {
		defer close(snapshotDone)
		for i := 0; i < 5; i++ {
			data, err := gate.Snapshot()
			if err != nil {
				t.Errorf("Snapshot during traffic: %v", err)
				return
			}
			restored := deskMustGate(t, 0)
			if err := restored.Restore(data); err != nil {
				t.Errorf("Restore during traffic: %v", err)
				return
			}
			for line := 0; line < lineCount; line++ {
				lineID := string(rune('A'+line)) + "-PO"
				cum, err := restored.LineCumulative(lineID)
				if err != nil {
					t.Errorf("restored cumulative %s: %v", lineID, err)
					continue
				}
				if cum > 105 {
					t.Errorf("restored %s cumulative %d exceeds cap 105", lineID, cum)
				}
			}
		}
	}()

	wg.Wait()
	<-snapshotDone

	for line := 0; line < lineCount; line++ {
		lineID := string(rune('A'+line)) + "-PO"
		cum, err := gate.LineCumulative(lineID)
		if err != nil {
			t.Fatalf("LineCumulative %s: %v", lineID, err)
		}
		if cum != postedSum[lineID] {
			t.Fatalf("%s ledger %d != sum of posted quantities %d", lineID, cum, postedSum[lineID])
		}
		if cum > 105 {
			t.Fatalf("%s cumulative %d exceeds hard cap", lineID, cum)
		}
	}
}
