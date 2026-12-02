package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-content-05"
)

func TestFreshnessClockBoundariesAndRollback(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)

	pendingAt := contentBase.AddDate(0, 0, 23)
	changes := advance(t, c, pendingAt.Add(-time.Nanosecond))
	if len(changes) != 0 {
		t.Fatalf("changes before pending start = %d, want 0", len(changes))
	}

	changes = advance(t, c, pendingAt)
	if len(changes) != 1 || changes[0].To != impl.ContentPending {
		t.Fatalf("changes at pending start = %+v, want fresh -> pending", changes)
	}
	if !changes[0].At.Equal(pendingAt) {
		t.Fatalf("pending transition At = %v, want %v", changes[0].At, pendingAt)
	}

	expiry := contentBase.AddDate(0, 0, 30)
	advance(t, c, expiry.Add(-time.Nanosecond))
	state, err := c.State("c1")
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if state != impl.ContentPending {
		t.Fatalf("state just before expiry = %q, want %q", state, impl.ContentPending)
	}

	changes = advance(t, c, expiry)
	if len(changes) != 1 || changes[0].To != impl.ContentStale {
		t.Fatalf("changes at expiry = %+v, want pending -> stale", changes)
	}

	changes = advance(t, c, contentBase)
	if len(changes) != 0 {
		t.Fatalf("rollback produced changes = %+v, want none", changes)
	}
	state, err = c.State("c1")
	if err != nil {
		t.Fatalf("State after rollback: %v", err)
	}
	if state != impl.ContentStale {
		t.Fatalf("state after rollback = %q, want stale", state)
	}
}

func TestRevisionUpdateClearsExtensionBindingAndCount(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	if err := c.Extend("c1", "r1", 14, contentBase.AddDate(0, 0, 23)); err != nil {
		t.Fatalf("Extend: %v", err)
	}

	newPublishedAt := contentBase.AddDate(0, 0, 5)
	if err := c.UpdateRevision("c1", "r2", newPublishedAt); err != nil {
		t.Fatalf("UpdateRevision: %v", err)
	}
	if used, err := c.ExtensionsUsed("c1"); err != nil || used != 0 {
		t.Fatalf("ExtensionsUsed = %d, %v; want 0, nil", used, err)
	}
	expiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if want := newPublishedAt.AddDate(0, 0, 30); !expiry.Equal(want) {
		t.Fatalf("expiry after revision update = %v, want %v", expiry, want)
	}
	if err := c.Extend("c1", "r1", 7, newPublishedAt.AddDate(0, 0, 23)); !errors.Is(err, impl.ErrRevisionMismatch) {
		t.Fatalf("old revision extension error = %v, want ErrRevisionMismatch", err)
	}
}

func TestArchiveWhilePendingNeverBecomesStale(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	if err := c.Archive("c1", contentBase.AddDate(0, 0, 24)); err != nil {
		t.Fatalf("Archive: %v", err)
	}

	changes := advance(t, c, contentBase.AddDate(0, 0, 60))
	if len(changes) != 0 {
		t.Fatalf("archived content changes = %+v, want none", changes)
	}
	due, err := c.DueList(contentBase.AddDate(0, 0, 60))
	if err != nil {
		t.Fatalf("DueList: %v", err)
	}
	if len(due) != 0 {
		t.Fatalf("archived content in due list = %v, want none", due)
	}
}

func TestDuplicateExtensionIsIdempotent(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	advance(t, c, contentBase.AddDate(0, 0, 23))
	extendAt := contentBase.AddDate(0, 0, 23)
	if err := c.Extend("c1", "r1", 7, extendAt); err != nil {
		t.Fatalf("first Extend: %v", err)
	}
	if err := c.Extend("c1", "r1", 7, extendAt); err != nil {
		t.Fatalf("duplicate Extend: %v", err)
	}
	if used, err := c.ExtensionsUsed("c1"); err != nil || used != 1 {
		t.Fatalf("ExtensionsUsed = %d, %v; want 1, nil", used, err)
	}
	expiry, err := c.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if want := contentBase.AddDate(0, 0, 37); !expiry.Equal(want) {
		t.Fatalf("expiry = %v, want %v", expiry, want)
	}
}

func TestSnapshotCorruptionLeavesExistingBookUntouched(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	corrupted := append([]byte(nil), data...)
	corrupted[len(corrupted)/2] ^= 0xff
	if err := c.Restore(corrupted); !errors.Is(err, impl.ErrSnapshotCorrupted) {
		t.Fatalf("Restore error = %v, want ErrSnapshotCorrupted", err)
	}
	state, err := c.State("c1")
	if err != nil || state != impl.ContentFresh {
		t.Fatalf("State after corrupt restore = %q, %v; want fresh, nil", state, err)
	}
	expiry, err := c.Expiry("c1")
	if err != nil || !expiry.Equal(contentBase.AddDate(0, 0, 30)) {
		t.Fatalf("Expiry after corrupt restore = %v, %v", expiry, err)
	}
}

func TestSnapshotAfterApprovalRestoresNextCycleClock(t *testing.T) {
	c := newFreshnessBook(t)
	registerContent(t, c, "c1", "r1", contentBase)
	approveAt := contentBase.AddDate(0, 0, 23)
	advance(t, c, approveAt)
	if err := c.ApproveReview("c1", "r1", approveAt); err != nil {
		t.Fatalf("ApproveReview: %v", err)
	}

	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewContentFreshnessTwoClock()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	expiry, err := restored.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if want := approveAt.AddDate(0, 0, 30); !expiry.Equal(want) {
		t.Fatalf("expiry = %v, want %v", expiry, want)
	}
	if err := restored.ApproveReview("c1", "r1", approveAt.Add(time.Hour)); err != nil {
		t.Fatalf("idempotent ApproveReview after restore: %v", err)
	}
}

func TestSnapshotRestoreWithDSTKeepsAbsoluteExpiry(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("time zone database unavailable: %v", err)
	}
	c := newFreshnessBook(t)
	publishedAt := time.Date(2026, 3, 1, 0, 0, 0, 0, location)
	if err := c.RegisterContent("c1", "weekly", "r1", publishedAt); err != nil {
		t.Fatalf("RegisterContent: %v", err)
	}

	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewContentFreshnessTwoClock()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	expiry, err := restored.Expiry("c1")
	if err != nil {
		t.Fatalf("Expiry: %v", err)
	}
	if want := publishedAt.AddDate(0, 0, 30); !expiry.Equal(want) {
		t.Fatalf("expiry = %v, want %v", expiry, want)
	}
}
