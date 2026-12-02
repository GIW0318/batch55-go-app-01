package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-09"
)

var crmBase = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func newBenefit() *impl.CrmAnnualBenefit {
	return newBenefitWith(map[string]int{"gift-a": 10, "gift-b": 5}, 5)
}

func newBenefitWith(stock map[string]int, maxVouchers int) *impl.CrmAnnualBenefit {
	c := impl.NewCrmAnnualBenefit(impl.BenefitConfig{
		Items:                []string{"gift-a", "gift-b"},
		Stock:                stock,
		MaxVouchersPerMember: maxVouchers,
		Window:               7 * 24 * time.Hour,
	})
	c.SetNow(crmBase)
	return c
}

func mustGrantNamed(t *testing.T, c *impl.CrmAnnualBenefit, memberID string, year int) impl.Grant {
	t.Helper()
	grant, err := c.Generate(memberID, year)
	if err != nil {
		t.Fatalf("Generate(%q, %d) failed: %v", memberID, year, err)
	}
	if grant == nil {
		t.Fatalf("Generate(%q, %d) returned a nil grant", memberID, year)
	}
	return *grant
}

func mustGrant(t *testing.T, c *impl.CrmAnnualBenefit) impl.Grant {
	t.Helper()
	return mustGrantNamed(t, c, "member-1", 2026)
}

func mustClaimableGrant(t *testing.T, c *impl.CrmAnnualBenefit) impl.Grant {
	t.Helper()
	grant := mustGrant(t, c)
	birthday := time.Date(1990, 5, 1, 0, 0, 0, 0, time.UTC)
	eligibility, err := c.SnapshotEligibility("member-1", 2026, birthday)
	if err != nil {
		t.Fatalf("SnapshotEligibility failed: %v", err)
	}
	if !eligibility.Eligible {
		t.Fatalf("member-1 is not eligible, reason %q", eligibility.Reason)
	}
	got, ok := c.Grant(grant.ID)
	if !ok {
		t.Fatalf("grant %q disappeared after eligibility snapshot", grant.ID)
	}
	if got.Status != impl.GrantClaimable {
		t.Fatalf("grant status after eligibility = %q, want %q", got.Status, impl.GrantClaimable)
	}
	return got
}

func mustVoucher(t *testing.T, c *impl.CrmAnnualBenefit, grantID, itemID string) impl.Voucher {
	t.Helper()
	voucher, err := c.IssueVoucher(grantID, itemID)
	if err != nil {
		t.Fatalf("IssueVoucher(%q, %q) failed: %v", grantID, itemID, err)
	}
	if voucher == nil {
		t.Fatalf("IssueVoucher(%q, %q) returned a nil voucher", grantID, itemID)
	}
	return *voucher
}

func TestGenerateIsUniquePerMemberYear(t *testing.T) {
	c := newBenefit()
	first := mustGrantNamed(t, c, "member-1", 2026)
	second := mustGrantNamed(t, c, "member-1", 2026)

	if first.ID == "" {
		t.Fatal("first grant has an empty identifier")
	}
	if first.ID != second.ID {
		t.Fatalf("repeated generation produced %q and %q, want the original grant", first.ID, second.ID)
	}
	if first.MemberID != "member-1" || first.Year != 2026 {
		t.Fatalf("grant member/year = %q/%d, want member-1/2026", first.MemberID, first.Year)
	}
	if first.Status != impl.GrantGenerated {
		t.Fatalf("new grant status = %q, want %q", first.Status, impl.GrantGenerated)
	}
	if got := c.GrantCount("member-1", 2026); got != 1 {
		t.Fatalf("grant count for member-1/2026 = %d, want 1", got)
	}
}

func TestGenerateSeparatesYears(t *testing.T) {
	c := newBenefit()
	first := mustGrantNamed(t, c, "member-1", 2026)
	second := mustGrantNamed(t, c, "member-1", 2027)

	if first.ID == second.ID {
		t.Fatalf("2026 and 2027 grants share identifier %q", first.ID)
	}
	if got := c.GrantCount("member-1", 2026); got != 1 {
		t.Fatalf("grant count for 2026 = %d, want 1", got)
	}
	if got := c.GrantCount("member-1", 2027); got != 1 {
		t.Fatalf("grant count for 2027 = %d, want 1", got)
	}
}

func TestEligibilitySnapshotOpensClaiming(t *testing.T) {
	c := newBenefit()
	grant := mustGrant(t, c)
	birthday := time.Date(1990, 5, 1, 0, 0, 0, 0, time.UTC)

	eligibility, err := c.SnapshotEligibility("member-1", 2026, birthday)
	if err != nil {
		t.Fatalf("SnapshotEligibility failed: %v", err)
	}
	if !eligibility.Eligible {
		t.Fatalf("member-1 should be eligible, reason %q", eligibility.Reason)
	}
	if eligibility.MemberID != "member-1" || eligibility.Year != 2026 {
		t.Fatalf("eligibility member/year = %q/%d, want member-1/2026", eligibility.MemberID, eligibility.Year)
	}
	if !eligibility.Birthday.Equal(birthday) {
		t.Fatalf("eligibility birthday = %v, want %v", eligibility.Birthday, birthday)
	}
	got, ok := c.Grant(grant.ID)
	if !ok {
		t.Fatalf("grant %q not found after eligibility", grant.ID)
	}
	if got.Status != impl.GrantClaimable {
		t.Fatalf("grant status = %q, want %q", got.Status, impl.GrantClaimable)
	}
}

func TestIssueVoucherOccupiesBucket(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)

	before, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if before.Allocatable != 10 || before.Occupied != 0 {
		t.Fatalf("initial gift-a bucket = allocatable %d occupied %d, want 10/0", before.Allocatable, before.Occupied)
	}

	voucher := mustVoucher(t, c, grant.ID, "gift-a")
	if voucher.Status != impl.VoucherIssued {
		t.Fatalf("voucher status = %q, want %q", voucher.Status, impl.VoucherIssued)
	}
	if voucher.GrantID != grant.ID || voucher.MemberID != "member-1" || voucher.ItemID != "gift-a" {
		t.Fatalf("voucher binding = grant %q member %q item %q", voucher.GrantID, voucher.MemberID, voucher.ItemID)
	}
	after, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found after issue")
	}
	if after.Allocatable != 9 || after.Occupied != 1 {
		t.Fatalf("gift-a bucket after issue = allocatable %d occupied %d, want 9/1", after.Allocatable, after.Occupied)
	}
}

func TestIssueRejectsItemOutsideGrant(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)

	_, err := c.IssueVoucher(grant.ID, "gift-x")
	if !errors.Is(err, impl.ErrItemNotGranted) {
		t.Fatalf("IssueVoucher with foreign item error = %v, want ErrItemNotGranted", err)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Allocatable != 10 || bucket.Occupied != 0 {
		t.Fatalf("foreign item changed gift-a bucket to allocatable %d occupied %d", bucket.Allocatable, bucket.Occupied)
	}
}

func TestIssueStopsWhenStockExhausted(t *testing.T) {
	c := newBenefitWith(map[string]int{"gift-a": 1, "gift-b": 5}, 5)
	grant := mustClaimableGrant(t, c)
	mustVoucher(t, c, grant.ID, "gift-a")

	_, err := c.IssueVoucher(grant.ID, "gift-a")
	if !errors.Is(err, impl.ErrStockExhausted) {
		t.Fatalf("second issue error = %v, want ErrStockExhausted", err)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Allocatable != 0 || bucket.Occupied != 1 {
		t.Fatalf("gift-a bucket = allocatable %d occupied %d, want 0/1", bucket.Allocatable, bucket.Occupied)
	}
}

func TestVoucherLimitPerMember(t *testing.T) {
	c := newBenefitWith(map[string]int{"gift-a": 10, "gift-b": 5}, 2)
	grant := mustClaimableGrant(t, c)
	mustVoucher(t, c, grant.ID, "gift-a")
	mustVoucher(t, c, grant.ID, "gift-a")

	_, err := c.IssueVoucher(grant.ID, "gift-b")
	if !errors.Is(err, impl.ErrVoucherLimit) {
		t.Fatalf("third voucher error = %v, want ErrVoucherLimit", err)
	}
	bucket, ok := c.Bucket("gift-b")
	if !ok {
		t.Fatal("bucket gift-b not found")
	}
	if bucket.Occupied != 0 {
		t.Fatalf("gift-b occupied = %d, want 0 after rejected issue", bucket.Occupied)
	}
}

func TestClaimMovesStockToClaimed(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	voucher := mustVoucher(t, c, grant.ID, "gift-a")

	if err := c.Claim(voucher.ID); err != nil {
		t.Fatalf("Claim(%q) failed: %v", voucher.ID, err)
	}
	claimed, ok := c.Voucher(voucher.ID)
	if !ok {
		t.Fatalf("voucher %q not found", voucher.ID)
	}
	if claimed.Status != impl.VoucherClaimed {
		t.Fatalf("voucher status = %q, want %q", claimed.Status, impl.VoucherClaimed)
	}
	if !claimed.ClaimedAt.Equal(crmBase) {
		t.Fatalf("voucher claimed at %v, want %v", claimed.ClaimedAt, crmBase)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Occupied != 0 || bucket.Claimed != 1 {
		t.Fatalf("gift-a bucket = occupied %d claimed %d, want 0/1", bucket.Occupied, bucket.Claimed)
	}
	ledger := c.Ledger()
	if len(ledger) == 0 {
		t.Fatal("stock ledger is empty after claim")
	}
	last := ledger[len(ledger)-1]
	if last.Line != impl.StockLineClaimed || last.Qty != 1 || last.VoucherID != voucher.ID {
		t.Fatalf("last ledger line = %+v, want a claimed line for voucher %q", last, voucher.ID)
	}
}

func TestClaimTwiceOnlyOnce(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	voucher := mustVoucher(t, c, grant.ID, "gift-a")
	if err := c.Claim(voucher.ID); err != nil {
		t.Fatalf("first Claim failed: %v", err)
	}

	err := c.Claim(voucher.ID)
	if !errors.Is(err, impl.ErrVoucherClaimed) {
		t.Fatalf("second Claim error = %v, want ErrVoucherClaimed", err)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Claimed != 1 || bucket.Occupied != 0 {
		t.Fatalf("gift-a bucket after double claim = claimed %d occupied %d, want 1/0", bucket.Claimed, bucket.Occupied)
	}
}

func TestRevokeUnclaimedReturnsStock(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	voucher := mustVoucher(t, c, grant.ID, "gift-a")

	if err := c.RevokeVoucher(voucher.ID); err != nil {
		t.Fatalf("RevokeVoucher failed: %v", err)
	}
	revoked, ok := c.Voucher(voucher.ID)
	if !ok {
		t.Fatalf("voucher %q not found", voucher.ID)
	}
	if revoked.Status != impl.VoucherVoid {
		t.Fatalf("voucher status = %q, want %q", revoked.Status, impl.VoucherVoid)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Allocatable != 10 || bucket.Occupied != 0 || bucket.Reclaimed != 1 {
		t.Fatalf("gift-a bucket = allocatable %d occupied %d reclaimed %d, want 10/0/1", bucket.Allocatable, bucket.Occupied, bucket.Reclaimed)
	}
	ledger := c.Ledger()
	if len(ledger) == 0 || ledger[len(ledger)-1].Line != impl.StockLineReclaimed {
		t.Fatalf("ledger tail = %+v, want a reclaimed line", ledger)
	}
	if err := c.Claim(voucher.ID); !errors.Is(err, impl.ErrVoucherVoided) {
		t.Fatalf("Claim after revoke error = %v, want ErrVoucherVoided", err)
	}
}

func TestRevokeClaimedVoucherRejected(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	voucher := mustVoucher(t, c, grant.ID, "gift-a")
	if err := c.Claim(voucher.ID); err != nil {
		t.Fatalf("Claim failed: %v", err)
	}

	err := c.RevokeVoucher(voucher.ID)
	if !errors.Is(err, impl.ErrVoucherClaimed) {
		t.Fatalf("RevokeVoucher on claimed voucher error = %v, want ErrVoucherClaimed", err)
	}
	got, ok := c.Voucher(voucher.ID)
	if !ok {
		t.Fatalf("voucher %q not found", voucher.ID)
	}
	if got.Status != impl.VoucherClaimed {
		t.Fatalf("claimed voucher status became %q", got.Status)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Claimed != 1 || bucket.Reclaimed != 0 {
		t.Fatalf("gift-a bucket = claimed %d reclaimed %d, want 1/0", bucket.Claimed, bucket.Reclaimed)
	}
}

func TestExpireWindowVoidsUnclaimedAndReclaims(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	first := mustVoucher(t, c, grant.ID, "gift-a")
	second := mustVoucher(t, c, grant.ID, "gift-a")
	if err := c.Claim(first.ID); err != nil {
		t.Fatalf("Claim failed: %v", err)
	}

	c.SetNow(crmBase.Add(8 * 24 * time.Hour))
	expired, err := c.ExpireWindow(grant.ID)
	if err != nil {
		t.Fatalf("ExpireWindow failed: %v", err)
	}
	if len(expired) != 1 || expired[0] != second.ID {
		t.Fatalf("expired vouchers = %v, want only %q", expired, second.ID)
	}
	voided, ok := c.Voucher(second.ID)
	if !ok {
		t.Fatalf("voucher %q not found", second.ID)
	}
	if voided.Status != impl.VoucherVoid {
		t.Fatalf("unclaimed voucher status = %q, want %q", voided.Status, impl.VoucherVoid)
	}
	claimed, ok := c.Voucher(first.ID)
	if !ok {
		t.Fatalf("voucher %q not found", first.ID)
	}
	if claimed.Status != impl.VoucherClaimed {
		t.Fatalf("claimed voucher status changed to %q", claimed.Status)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Allocatable != 9 || bucket.Occupied != 0 || bucket.Claimed != 1 || bucket.Reclaimed != 1 {
		t.Fatalf("gift-a bucket = allocatable %d occupied %d claimed %d reclaimed %d, want 9/0/1/1",
			bucket.Allocatable, bucket.Occupied, bucket.Claimed, bucket.Reclaimed)
	}
	ended, ok := c.Grant(grant.ID)
	if !ok {
		t.Fatalf("grant %q not found", grant.ID)
	}
	if ended.Status != impl.GrantEndedState {
		t.Fatalf("grant status after expiry = %q, want %q", ended.Status, impl.GrantEndedState)
	}
	foundReclaim := false
	for _, entry := range c.Ledger() {
		if entry.Line == impl.StockLineReclaimed && entry.VoucherID == second.ID && entry.Qty == 1 {
			foundReclaim = true
		}
	}
	if !foundReclaim {
		t.Fatal("expiry did not write a reclaimed ledger line for the voided voucher")
	}
}

func TestExpireBeforeWindowEndRejected(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	voucher := mustVoucher(t, c, grant.ID, "gift-a")

	c.SetNow(crmBase.Add(24 * time.Hour))
	_, err := c.ExpireWindow(grant.ID)
	if !errors.Is(err, impl.ErrWindowOpen) {
		t.Fatalf("ExpireWindow inside the window error = %v, want ErrWindowOpen", err)
	}
	got, ok := c.Voucher(voucher.ID)
	if !ok {
		t.Fatalf("voucher %q not found", voucher.ID)
	}
	if got.Status != impl.VoucherIssued {
		t.Fatalf("voucher status after early expiry = %q, want %q", got.Status, impl.VoucherIssued)
	}
}

func TestExpireWindowIsIdempotent(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	mustVoucher(t, c, grant.ID, "gift-a")
	c.SetNow(crmBase.Add(8 * 24 * time.Hour))

	first, err := c.ExpireWindow(grant.ID)
	if err != nil {
		t.Fatalf("first ExpireWindow failed: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("first expiry returned %d vouchers, want 1", len(first))
	}
	second, err := c.ExpireWindow(grant.ID)
	if err != nil {
		t.Fatalf("second ExpireWindow failed: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("second expiry returned %v, want no vouchers", second)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Reclaimed != 1 || bucket.Allocatable != 10 {
		t.Fatalf("gift-a bucket after repeated expiry = allocatable %d reclaimed %d, want 10/1", bucket.Allocatable, bucket.Reclaimed)
	}
}

func TestConcurrentClaimKeepsSingleWinner(t *testing.T) {
	c := newBenefit()
	grant := mustClaimableGrant(t, c)
	voucher := mustVoucher(t, c, grant.ID, "gift-a")

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	unexpected := make([]error, 0)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := c.Claim(voucher.ID)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
				return
			}
			if !errors.Is(err, impl.ErrVoucherClaimed) {
				unexpected = append(unexpected, err)
			}
		}()
	}
	wg.Wait()

	if successes != 1 {
		t.Fatalf("concurrent claims produced %d winners, want 1", successes)
	}
	if len(unexpected) != 0 {
		t.Fatalf("concurrent claims returned unexpected errors: %v", unexpected)
	}
	bucket, ok := c.Bucket("gift-a")
	if !ok {
		t.Fatal("bucket gift-a not found")
	}
	if bucket.Claimed != 1 || bucket.Occupied != 0 {
		t.Fatalf("gift-a bucket after concurrent claims = claimed %d occupied %d, want 1/0", bucket.Claimed, bucket.Occupied)
	}
}
