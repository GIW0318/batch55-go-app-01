package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-marketing-09"
)

func TestEdgeCrossStoreTicketIsNotDuplicate(t *testing.T) {
	m := mkManager(t)
	a, err := m.SubmitReceipt("a", mkRawAt("2026-03-02T10:30:00"))
	if err != nil {
		t.Fatal(err)
	}
	raw := "M-1|S-10|T-3|A-1001|2026-03-02T10:30:00\nSKU-APPLE|2|350\n"
	b, err := m.SubmitReceipt("b", raw)
	if err != nil {
		t.Fatal(err)
	}
	if a.ClaimID == b.ClaimID || b.Duplicate || m.ClaimCount() != 2 {
		t.Fatalf("cross-store ticket was merged: a=%q b=%q duplicate=%v count=%d", a.ClaimID, b.ClaimID, b.Duplicate, m.ClaimCount())
	}
}

func TestEdgeWindowIsInclusiveByStoreDate(t *testing.T) {
	m := mkManager(t)
	for _, stamp := range []string{"2026-03-01T00:00:00", "2026-03-31T23:59:59"} {
		if _, err := m.SubmitReceipt("a", mkRawAt(stamp)); err != nil {
			t.Fatalf("boundary %s rejected: %v", stamp, err)
		}
	}
}

func TestEdgeRewardFloorsFivePercent(t *testing.T) {
	m := mkManager(t)
	raw := "M-1|S-9|T-3|A-22|2026-03-02T10:30:00\nSKU|1|1299\n"
	claim, err := m.SubmitReceipt("a", raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Review(claim.ClaimID); err != nil {
		t.Fatal(err)
	}
	grant, err := m.Approve(claim.ClaimID)
	if err != nil {
		t.Fatal(err)
	}
	if grant.AmountCents != 64 {
		t.Fatalf("reward = %d, want 64", grant.AmountCents)
	}
}

func TestEdgeConcurrentApproveSingleReward(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("a", mkRaw())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Review(claim.ClaimID); err != nil {
		t.Fatal(err)
	}
	const workers = 16
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = m.Approve(claim.ClaimID)
		}()
	}
	wg.Wait()
	if got := len(m.Rewards()); got != 1 {
		t.Fatalf("reward count = %d, want 1", got)
	}
}

func TestEdgeClaimLimitMarksManualReview(t *testing.T) {
	m := mkManager(t)
	for i := 0; i <= impl.MaxClaims; i++ {
		raw := fmt.Sprintf("M-1|S-9|T-3|LIMIT-%d|2026-03-02T10:30:00\nSKU|1|100\n", i)
		claim, err := m.SubmitReceipt("a", raw)
		if err != nil {
			t.Fatalf("claim %d: %v", i, err)
		}
		if i == impl.MaxClaims && !claim.NeedsManualReview {
			t.Fatalf("claim beyond limit not marked for manual review")
		}
	}
}

func TestEdgeRestoreFailureLeavesStateUntouched(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("a", mkRaw())
	if err != nil {
		t.Fatal(err)
	}
	if err := m.RestoreSnapshot([]byte(`{"version":1,"store_timezone":"bad/tz"}`)); err == nil {
		t.Fatal("bad snapshot accepted")
	}
	if m.ClaimCount() != 1 {
		t.Fatalf("claim count after failed restore = %d, want 1", m.ClaimCount())
	}
	if state, err := m.ClaimStatus(claim.ClaimID); err != nil || state != impl.ClaimPendingReview {
		t.Fatalf("state after failed restore = %q, %v", state, err)
	}
}

func TestEdgeReviewAfterApproveIsRejected(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("a", mkRaw())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Review(claim.ClaimID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Approve(claim.ClaimID); err != nil {
		t.Fatal(err)
	}
	_, err = m.Review(claim.ClaimID)
	if !errors.Is(err, impl.ErrAlreadyDecided) || !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("review after approve error = %v", err)
	}
}
