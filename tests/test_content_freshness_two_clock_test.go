package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-content-05"
)

var contentBase = time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)

func newFreshnessBook(t *testing.T) *impl.ContentFreshnessTwoClock {
	t.Helper()
	c := impl.NewContentFreshnessTwoClock()
	if err := c.RegisterCategory("weekly", 30); err != nil {
		t.Fatalf("RegisterCategory: %v", err)
	}
	return c
}

func registerContent(t *testing.T, c *impl.ContentFreshnessTwoClock, contentID, revisionID string, publishedAt time.Time) {
	t.Helper()
	if err := c.RegisterContent(contentID, "weekly", revisionID, publishedAt); err != nil {
		t.Fatalf("RegisterContent(%s): %v", contentID, err)
	}
}

func advance(t *testing.T, c *impl.ContentFreshnessTwoClock, now time.Time) []impl.StateChange {
	t.Helper()
	changes, err := c.Advance(now)
	if err != nil {
		t.Fatalf("Advance: %v", err)
	}
	return changes
}

func TestRegisterContentStartsFreshWithIntervalExpiry(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentFresh {
		t.Fatalf("state = %q, want %q", state, impl.ContentFresh)
	}
	expiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	want := contentBase.AddDate(0, 0, 30)
	if !expiry.Equal(want) {
		t.Fatalf("expiry = %v, want %v", expiry, want)
	}
}

func TestEightDaysBeforeExpiryStaysFresh(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	changes := advance(t, c, contentBase.AddDate(0, 0, 22))
	if len(changes) != 0 {
		t.Fatalf("changes = %d, want 0", len(changes))
	}
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentFresh {
		t.Fatalf("state = %q, want %q", state, impl.ContentFresh)
	}
}

func TestSevenDaysBeforeExpiryEntersPendingReview(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	changes := advance(t, c, contentBase.AddDate(0, 0, 23))
	if len(changes) != 1 {
		t.Fatalf("changes = %d, want 1", len(changes))
	}
	if changes[0].From != impl.ContentFresh || changes[0].To != impl.ContentPending {
		t.Fatalf("change = %+v, want fresh -> pending", changes[0])
	}
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentPending {
		t.Fatalf("state = %q, want %q", state, impl.ContentPending)
	}
}

func TestExpiryMarksStaleButReadable(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 30))
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentStale {
		t.Fatalf("state = %q, want %q", state, impl.ContentStale)
	}
	readable, err := c.Readable("c1")
	if err != nil {
		t.Fatalf("Readable: %v", err)
	}
	if !readable {
		t.Fatal("stale content must stay readable")
	}
	due, err := c.DueList(contentBase.AddDate(0, 0, 30))
	if err != nil {
		t.Fatalf("DueList: %v", err)
	}
	if len(due) != 1 || due[0] != "c1" {
		t.Fatalf("due list = %v, want [c1]", due)
	}
}

func TestApproveReviewReturnsFreshAndAdvancesCycle(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	approveAt := contentBase.AddDate(0, 0, 23).Add(12 * time.Hour)
	if err := c.ApproveReview("c1", "r1", approveAt); err != nil {
		t.Fatalf("ApproveReview: %v", err)
	}
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentFresh {
		t.Fatalf("state = %q, want %q", state, impl.ContentFresh)
	}
	expiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if !expiry.Equal(approveAt.AddDate(0, 0, 30)) {
		t.Fatalf("expiry = %v, want %v", expiry, approveAt.AddDate(0, 0, 30))
	}
	used, err := c.ExtensionsUsed("c1")
	if err != nil {
		t.Fatalf("ExtensionsUsed: %v", err)
	}
	if used != 0 {
		t.Fatalf("extensions used = %d, want 0", used)
	}
}

func TestApproveFreshContentRejected(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	err := c.ApproveReview("c1", "r1", contentBase.AddDate(0, 0, 1))
	if !errors.Is(err, impl.ErrNotPendingReview) {
		t.Fatalf("ApproveReview error = %v, want ErrNotPendingReview", err)
	}
}

func TestApproveReviewIsIdempotent(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	firstAt := contentBase.AddDate(0, 0, 23)
	if err := c.ApproveReview("c1", "r1", firstAt); err != nil {
		t.Fatalf("first ApproveReview: %v", err)
	}
	firstExpiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if err := c.ApproveReview("c1", "r1", firstAt.Add(24*time.Hour)); err != nil {
		t.Fatalf("repeat ApproveReview: %v", err)
	}
	secondExpiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry after repeat: %v", err)
	}
	if !secondExpiry.Equal(firstExpiry) {
		t.Fatalf("expiry changed on repeat approval: %v -> %v", firstExpiry, secondExpiry)
	}
}

func TestExtendFourteenDays(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	extendAt := contentBase.AddDate(0, 0, 23)
	if err := c.Extend("c1", "r1", 14, extendAt); err != nil {
		t.Fatalf("Extend: %v", err)
	}
	expiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	want := contentBase.AddDate(0, 0, 44)
	if !expiry.Equal(want) {
		t.Fatalf("expiry = %v, want %v", expiry, want)
	}
	used, err := c.ExtensionsUsed("c1")
	if err != nil {
		t.Fatalf("ExtensionsUsed: %v", err)
	}
	if used != 1 {
		t.Fatalf("extensions used = %d, want 1", used)
	}
}

func TestExtendMoreThanFourteenDaysRejected(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	err := c.Extend("c1", "r1", 15, contentBase.AddDate(0, 0, 23))
	if !errors.Is(err, impl.ErrExtensionTooLong) {
		t.Fatalf("Extend error = %v, want ErrExtensionTooLong", err)
	}
	expiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if !expiry.Equal(contentBase.AddDate(0, 0, 30)) {
		t.Fatalf("expiry = %v, want unchanged %v", expiry, contentBase.AddDate(0, 0, 30))
	}
}

func TestThirdExtensionRejected(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	if err := c.Extend("c1", "r1", 7, contentBase.AddDate(0, 0, 23)); err != nil {
		t.Fatalf("first Extend: %v", err)
	}
	if err := c.Extend("c1", "r1", 7, contentBase.AddDate(0, 0, 24)); err != nil {
		t.Fatalf("second Extend: %v", err)
	}
	before, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	err = c.Extend("c1", "r1", 1, contentBase.AddDate(0, 0, 24))
	if !errors.Is(err, impl.ErrExtensionLimitExceeded) {
		t.Fatalf("third Extend error = %v, want ErrExtensionLimitExceeded", err)
	}
	after, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry after third: %v", err)
	}
	if !after.Equal(before) {
		t.Fatalf("expiry changed after rejected extension: %v -> %v", before, after)
	}
}

func TestExtendOutsidePendingWindowRejected(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 19))
	err := c.Extend("c1", "r1", 7, contentBase.AddDate(0, 0, 19))
	if !errors.Is(err, impl.ErrExtensionWindowClosed) {
		t.Fatalf("Extend error = %v, want ErrExtensionWindowClosed", err)
	}
}

func TestExtendWrongRevisionRejected(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	err := c.Extend("c1", "r2", 7, contentBase.AddDate(0, 0, 23))
	if !errors.Is(err, impl.ErrRevisionMismatch) {
		t.Fatalf("Extend error = %v, want ErrRevisionMismatch", err)
	}
}

func TestUpdateRevisionRecomputesBothClocks(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	newPublished := contentBase.AddDate(0, 0, 10)
	if err := c.UpdateRevision("c1", "r2", newPublished); err != nil {
		t.Fatalf("UpdateRevision: %v", err)
	}
	expiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if !expiry.Equal(newPublished.AddDate(0, 0, 30)) {
		t.Fatalf("expiry = %v, want %v", expiry, newPublished.AddDate(0, 0, 30))
	}
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentFresh {
		t.Fatalf("state = %q, want %q", state, impl.ContentFresh)
	}
}

func TestArchiveIsTerminalAndUnreadable(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	if err := c.Archive("c1", contentBase.AddDate(0, 0, 2)); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentArchivedState {
		t.Fatalf("state = %q, want %q", state, impl.ContentArchivedState)
	}
	readable, err := c.Readable("c1")
	if err != nil {
		t.Fatalf("Readable: %v", err)
	}
	if readable {
		t.Fatal("archived content must not be readable")
	}
	if err := c.ApproveReview("c1", "r1", contentBase.AddDate(0, 0, 3)); !errors.Is(err, impl.ErrContentArchived) {
		t.Fatalf("ApproveReview error = %v, want ErrContentArchived", err)
	}
	if err := c.Extend("c1", "r1", 1, contentBase.AddDate(0, 0, 3)); !errors.Is(err, impl.ErrContentArchived) {
		t.Fatalf("Extend error = %v, want ErrContentArchived", err)
	}
}

func TestSnapshotRestorePreservesFreshness(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	if err := c.Extend("c1", "r1", 14, contentBase.AddDate(0, 0, 23)); err != nil {
		t.Fatalf("Extend: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewContentFreshnessTwoClock()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	state, err := restored.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentPending {
		t.Fatalf("state = %q, want %q", state, impl.ContentPending)
	}
	expiry, err := restored.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if !expiry.Equal(contentBase.AddDate(0, 0, 44)) {
		t.Fatalf("expiry = %v, want %v", expiry, contentBase.AddDate(0, 0, 44))
	}
	used, err := restored.ExtensionsUsed("c1")
	if err != nil {
		t.Fatalf("ExtensionsUsed: %v", err)
	}
	if used != 1 {
		t.Fatalf("extensions used = %d, want 1", used)
	}
	if err := restored.ApproveReview("c1", "r1", contentBase.AddDate(0, 0, 24)); err != nil {
		t.Fatalf("ApproveReview after restore: %v", err)
	}
}
