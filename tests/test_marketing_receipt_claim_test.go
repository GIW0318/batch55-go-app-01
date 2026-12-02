package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-marketing-09"
)

const (
	mkWindowStart = "2026-03-01"
	mkWindowEnd   = "2026-03-31"
	mkStoreTZ     = "Asia/Shanghai"
)

func mkRawAt(stamp string) string {
	return "M-1|S-9|T-3|A-1001|" + stamp + "\nSKU-APPLE|2|350\nSKU-PEAR|1|500\n"
}

func mkRaw() string {
	return mkRawAt("2026-03-02T10:30:00")
}

func mkManager(t *testing.T) *impl.MarketingReceiptClaim {
	t.Helper()
	m, err := impl.NewMarketingReceiptClaim(mkWindowStart, mkWindowEnd, mkStoreTZ)
	if err != nil {
		t.Fatalf("NewMarketingReceiptClaim error: %v", err)
	}
	return m
}

func TestParseReadsIdentityAndLines(t *testing.T) {
	m := mkManager(t)
	loc, err := time.LoadLocation(mkStoreTZ)
	if err != nil {
		t.Fatalf("load store timezone: %v", err)
	}
	r, err := m.Parse(mkRaw())
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	if r.Identity.MerchantID != "M-1" || r.Identity.StoreID != "S-9" {
		t.Fatalf("identity = %+v, want merchant M-1 store S-9", r.Identity)
	}
	if r.Identity.TerminalID != "T-3" || r.Identity.TicketNo != "A-1001" {
		t.Fatalf("identity = %+v, want terminal T-3 ticket A-1001", r.Identity)
	}
	wantTime := time.Date(2026, 3, 2, 10, 30, 0, 0, loc)
	if !r.Identity.PurchasedAt.Equal(wantTime) {
		t.Fatalf("purchased at = %v, want %v", r.Identity.PurchasedAt, wantTime)
	}
	if len(r.Lines) != 2 {
		t.Fatalf("line count = %d, want 2", len(r.Lines))
	}
	if r.TotalCents != 1200 {
		t.Fatalf("total cents = %d, want 1200", r.TotalCents)
	}
}

func TestParseRejectsMalformedReceipt(t *testing.T) {
	m := mkManager(t)
	_, err := m.Parse("only-one-field")
	if !errors.Is(err, impl.ErrInvalidReceipt) {
		t.Fatalf("Parse malformed error = %v, want %v", err, impl.ErrInvalidReceipt)
	}
}

func TestFingerprintStableForSameIdentity(t *testing.T) {
	m := mkManager(t)
	id := impl.ReceiptIdentity{
		MerchantID:  "M-1",
		StoreID:     "S-9",
		TerminalID:  "T-3",
		TicketNo:    "A-1001",
		PurchasedAt: time.Date(2026, 3, 2, 10, 30, 0, 0, time.UTC),
	}
	first := m.Fingerprint(id)
	second := m.Fingerprint(id)
	if first == "" {
		t.Fatal("fingerprint is empty")
	}
	if first != second {
		t.Fatalf("fingerprint changed: %q vs %q", first, second)
	}
}

func TestSubmitReceiptCreatesPendingClaim(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("acct-1", mkRaw())
	if err != nil {
		t.Fatalf("SubmitReceipt error: %v", err)
	}
	if claim.ClaimID == "" {
		t.Fatal("claim id is empty")
	}
	if claim.Status != impl.ClaimPendingReview {
		t.Fatalf("claim status = %q, want %q", claim.Status, impl.ClaimPendingReview)
	}
	if m.ClaimCount() != 1 {
		t.Fatalf("claim count = %d, want 1", m.ClaimCount())
	}
}

func TestSubmitBeforeWindowRejected(t *testing.T) {
	m := mkManager(t)
	_, err := m.SubmitReceipt("acct-1", mkRawAt("2026-02-28T23:59:59"))
	if !errors.Is(err, impl.ErrOutsideWindow) {
		t.Fatalf("SubmitReceipt before window error = %v, want %v", err, impl.ErrOutsideWindow)
	}
	if m.ClaimCount() != 0 {
		t.Fatalf("claim count = %d, want 0", m.ClaimCount())
	}
}

func TestSubmitAfterWindowRejected(t *testing.T) {
	m := mkManager(t)
	_, err := m.SubmitReceipt("acct-1", mkRawAt("2026-04-01T00:00:00"))
	if !errors.Is(err, impl.ErrOutsideWindow) {
		t.Fatalf("SubmitReceipt after window error = %v, want %v", err, impl.ErrOutsideWindow)
	}
	if m.ClaimCount() != 0 {
		t.Fatalf("claim count = %d, want 0", m.ClaimCount())
	}
}

func TestDuplicateFingerprintReturnsOriginalClaim(t *testing.T) {
	m := mkManager(t)
	first, err := m.SubmitReceipt("acct-1", mkRaw())
	if err != nil {
		t.Fatalf("first SubmitReceipt error: %v", err)
	}
	second, err := m.SubmitReceipt("acct-2", mkRaw())
	if err != nil {
		t.Fatalf("second SubmitReceipt error: %v", err)
	}
	if second.ClaimID != first.ClaimID {
		t.Fatalf("duplicate claim id = %q, want original %q", second.ClaimID, first.ClaimID)
	}
	if !second.Duplicate {
		t.Fatal("duplicate flag = false, want true")
	}
	if m.ClaimCount() != 1 {
		t.Fatalf("claim count = %d, want 1", m.ClaimCount())
	}
}

func TestLineLimitRoutesToManualReview(t *testing.T) {
	m := mkManager(t)
	var b strings.Builder
	b.WriteString("M-1|S-9|T-3|A-1001|2026-03-02T10:30:00")
	for i := 0; i < impl.MaxReceiptLines+1; i++ {
		b.WriteString(fmt.Sprintf("\nSKU-%02d|1|100", i))
	}
	claim, err := m.SubmitReceipt("acct-1", b.String())
	if err != nil {
		t.Fatalf("SubmitReceipt error: %v", err)
	}
	if !claim.NeedsManualReview {
		t.Fatalf("manual review flag = false, want true for %d lines", impl.MaxReceiptLines+1)
	}
	if claim.Status != impl.ClaimPendingReview {
		t.Fatalf("claim status = %q, want %q", claim.Status, impl.ClaimPendingReview)
	}
}

func TestMatchItemsUsesCatalogPrices(t *testing.T) {
	m := mkManager(t)
	r, err := m.Parse(mkRaw())
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}
	matched, err := m.MatchItems(r, map[string]int64{"SKU-APPLE": 399, "SKU-PEAR": 450})
	if err != nil {
		t.Fatalf("MatchItems error: %v", err)
	}
	if len(matched) != 2 {
		t.Fatalf("matched line count = %d, want 2", len(matched))
	}
	if matched[0].UnitCents != 399 {
		t.Fatalf("first matched unit cents = %d, want 399", matched[0].UnitCents)
	}
	if _, err := m.MatchItems(r, map[string]int64{"SKU-APPLE": 399}); !errors.Is(err, impl.ErrUnknownSKU) {
		t.Fatalf("MatchItems unknown sku error = %v, want %v", err, impl.ErrUnknownSKU)
	}
}

func TestApproveRequiresReview(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("acct-1", mkRaw())
	if err != nil {
		t.Fatalf("SubmitReceipt error: %v", err)
	}
	if _, err := m.Approve(claim.ClaimID); !errors.Is(err, impl.ErrReviewRequired) {
		t.Fatalf("Approve before review error = %v, want %v", err, impl.ErrReviewRequired)
	}
}

func TestApproveGrantsRewardOnce(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("acct-1", mkRaw())
	if err != nil {
		t.Fatalf("SubmitReceipt error: %v", err)
	}
	reviewed, err := m.Review(claim.ClaimID)
	if err != nil {
		t.Fatalf("Review error: %v", err)
	}
	if !reviewed.Reviewed {
		t.Fatal("reviewed flag = false, want true")
	}
	grant, err := m.Approve(claim.ClaimID)
	if err != nil {
		t.Fatalf("Approve error: %v", err)
	}
	if grant.AmountCents != 60 {
		t.Fatalf("reward cents = %d, want 60", grant.AmountCents)
	}
	if grant.ClaimID != claim.ClaimID {
		t.Fatalf("reward claim id = %q, want %q", grant.ClaimID, claim.ClaimID)
	}
	if grant.Status == "" {
		t.Fatal("reward status is empty")
	}
	if _, err := m.Approve(claim.ClaimID); !errors.Is(err, impl.ErrAlreadyDecided) {
		t.Fatalf("second Approve error = %v, want %v", err, impl.ErrAlreadyDecided)
	}
	if got := len(m.Rewards()); got != 1 {
		t.Fatalf("reward grant count = %d, want 1", got)
	}
}

func TestRejectLeavesNoReward(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("acct-1", mkRaw())
	if err != nil {
		t.Fatalf("SubmitReceipt error: %v", err)
	}
	if err := m.Reject(claim.ClaimID, "receipt already claimed"); err != nil {
		t.Fatalf("Reject error: %v", err)
	}
	state, err := m.ClaimStatus(claim.ClaimID)
	if err != nil {
		t.Fatalf("ClaimStatus error: %v", err)
	}
	if state != impl.ClaimRejected {
		t.Fatalf("claim state = %q, want %q", state, impl.ClaimRejected)
	}
	if got := len(m.Rewards()); got != 0 {
		t.Fatalf("reward grant count = %d, want 0", got)
	}
}

func TestVoidPendingClaim(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("acct-1", mkRaw())
	if err != nil {
		t.Fatalf("SubmitReceipt error: %v", err)
	}
	if err := m.Void(claim.ClaimID); err != nil {
		t.Fatalf("Void error: %v", err)
	}
	state, err := m.ClaimStatus(claim.ClaimID)
	if err != nil {
		t.Fatalf("ClaimStatus error: %v", err)
	}
	if state != impl.ClaimVoided {
		t.Fatalf("claim state = %q, want %q", state, impl.ClaimVoided)
	}
	if got := len(m.Rewards()); got != 0 {
		t.Fatalf("reward grant count = %d, want 0", got)
	}
}

func TestConcurrentDuplicateSubmitSingleClaim(t *testing.T) {
	m := mkManager(t)
	const workers = 8
	ids := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			claim, err := m.SubmitReceipt(fmt.Sprintf("acct-%d", idx), mkRaw())
			ids[idx] = claim.ClaimID
			errs[idx] = err
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d SubmitReceipt error: %v", i, errs[i])
		}
	}
	if ids[0] == "" {
		t.Fatal("claim id is empty")
	}
	for i := 1; i < workers; i++ {
		if ids[i] != ids[0] {
			t.Fatalf("worker %d claim id = %q, want %q", i, ids[i], ids[0])
		}
	}
	if m.ClaimCount() != 1 {
		t.Fatalf("claim count = %d, want 1", m.ClaimCount())
	}
}

func TestSnapshotRestoresApprovedClaim(t *testing.T) {
	m := mkManager(t)
	claim, err := m.SubmitReceipt("acct-1", mkRaw())
	if err != nil {
		t.Fatalf("SubmitReceipt error: %v", err)
	}
	if _, err := m.Review(claim.ClaimID); err != nil {
		t.Fatalf("Review error: %v", err)
	}
	if _, err := m.Approve(claim.ClaimID); err != nil {
		t.Fatalf("Approve error: %v", err)
	}
	payload, err := m.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot error: %v", err)
	}
	restored := mkManager(t)
	if err := restored.RestoreSnapshot(payload); err != nil {
		t.Fatalf("RestoreSnapshot error: %v", err)
	}
	state, err := restored.ClaimStatus(claim.ClaimID)
	if err != nil {
		t.Fatalf("restored ClaimStatus error: %v", err)
	}
	if state != impl.ClaimApproved {
		t.Fatalf("restored claim state = %q, want %q", state, impl.ClaimApproved)
	}
	if got := len(restored.Rewards()); got != 1 {
		t.Fatalf("restored reward count = %d, want 1", got)
	}
	again, err := restored.SubmitReceipt("acct-9", mkRaw())
	if err != nil {
		t.Fatalf("restored duplicate SubmitReceipt error: %v", err)
	}
	if again.ClaimID != claim.ClaimID || !again.Duplicate {
		t.Fatalf("restored duplicate = (%q, duplicate=%v), want (%q, true)", again.ClaimID, again.Duplicate, claim.ClaimID)
	}
}
