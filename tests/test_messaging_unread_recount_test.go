package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-messaging-01"
)

func newInbox(t *testing.T) *impl.MessagingUnreadRecount {
	t.Helper()
	m := impl.NewMessagingUnreadRecount()
	if err := m.AddCategory("promo", "Promotions"); err != nil {
		t.Fatalf("AddCategory(promo) error = %v", err)
	}
	return m
}

func mustReceive(t *testing.T, m *impl.MessagingUnreadRecount, categoryID, messageID string) {
	t.Helper()
	if err := m.Receive(categoryID, messageID); err != nil {
		t.Fatalf("Receive(%q, %q) error = %v", categoryID, messageID, err)
	}
}

func mustCount(t *testing.T, m *impl.MessagingUnreadRecount, categoryID string) int {
	t.Helper()
	count, err := m.UnreadCount(categoryID)
	if err != nil {
		t.Fatalf("UnreadCount(%q) error = %v", categoryID, err)
	}
	return count
}

func mustList(t *testing.T, m *impl.MessagingUnreadRecount, categoryID string) impl.UnreadSnapshot {
	t.Helper()
	snapshot, err := m.UnreadList(categoryID)
	if err != nil {
		t.Fatalf("UnreadList(%q) error = %v", categoryID, err)
	}
	return snapshot
}

func assertIDs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("message IDs = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("message IDs = %v, want %v", got, want)
		}
	}
}

func TestReceiveAndUnreadList(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	mustReceive(t, m, "promo", "m3")

	if got := mustCount(t, m, "promo"); got != 3 {
		t.Errorf("UnreadCount() = %d, want 3", got)
	}
	list := mustList(t, m, "promo")
	if list.Count != 3 || len(list.MessageIDs) != 3 {
		t.Errorf("UnreadList() = %+v, want three unread messages", list)
	}
	assertIDs(t, list.MessageIDs, "m1", "m2", "m3")
	if list.Version <= 0 {
		t.Errorf("UnreadList() version = %d, want a positive active-set version", list.Version)
	}
}

func TestMarkReadDecrementsOnce(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	mustReceive(t, m, "promo", "m3")
	before := mustList(t, m, "promo")

	if err := m.MarkRead("m2"); err != nil {
		t.Fatalf("first MarkRead() error = %v", err)
	}
	if err := m.MarkRead("m2"); err != nil {
		t.Fatalf("second MarkRead() error = %v", err)
	}
	if got := mustCount(t, m, "promo"); got != 2 {
		t.Errorf("UnreadCount() = %d, want 2", got)
	}
	list := mustList(t, m, "promo")
	assertIDs(t, list.MessageIDs, "m1", "m3")
	if list.Version != before.Version {
		t.Errorf("read-only change moved version from %d to %d", before.Version, list.Version)
	}
}

func TestBatchMarkReadIsIdempotent(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	mustReceive(t, m, "promo", "m3")

	if err := m.MarkReadBatch([]string{"m2", "m2", "m3"}); err != nil {
		t.Fatalf("first MarkReadBatch() error = %v", err)
	}
	if err := m.MarkReadBatch([]string{"m2", "m3"}); err != nil {
		t.Fatalf("second MarkReadBatch() error = %v", err)
	}
	if got := mustCount(t, m, "promo"); got != 1 {
		t.Errorf("UnreadCount() = %d, want 1", got)
	}
	assertIDs(t, mustList(t, m, "promo").MessageIDs, "m1")
}

func TestUnmarkReadRestoresUnread(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	if err := m.MarkRead("m1"); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}
	if got := mustCount(t, m, "promo"); got != 1 {
		t.Fatalf("UnreadCount() after read = %d, want 1", got)
	}
	if err := m.UnmarkRead("m1"); err != nil {
		t.Fatalf("UnmarkRead() error = %v", err)
	}
	if got := mustCount(t, m, "promo"); got != 2 {
		t.Errorf("UnreadCount() after unmark = %d, want 2", got)
	}
	assertIDs(t, mustList(t, m, "promo").MessageIDs, "m1", "m2")
}

func TestRecallRemovesMessageFromUnread(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	mustReceive(t, m, "promo", "m3")
	if err := m.Recall("m2"); err != nil {
		t.Fatalf("Recall() error = %v", err)
	}
	if got := mustCount(t, m, "promo"); got != 2 {
		t.Errorf("UnreadCount() = %d, want 2", got)
	}
	assertIDs(t, mustList(t, m, "promo").MessageIDs, "m1", "m3")
	active := m.ActiveMessages("promo")
	if len(active) != 2 {
		t.Fatalf("ActiveMessages() length = %d, want 2", len(active))
	}
	if active[0].ID != "m1" || active[1].ID != "m3" {
		t.Errorf("active messages = %+v, want m1 and m3", active)
	}
}

func TestArchiveRemovesMessageFromUnread(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	mustReceive(t, m, "promo", "m3")
	if err := m.Archive("m1"); err != nil {
		t.Fatalf("Archive() error = %v", err)
	}
	if got := mustCount(t, m, "promo"); got != 2 {
		t.Errorf("UnreadCount() = %d, want 2", got)
	}
	assertIDs(t, mustList(t, m, "promo").MessageIDs, "m2", "m3")
}

func TestDeleteRemovesMessageFromUnread(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	if err := m.Delete("m1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if got := mustCount(t, m, "promo"); got != 1 {
		t.Errorf("UnreadCount() = %d, want 1", got)
	}
	assertIDs(t, mustList(t, m, "promo").MessageIDs, "m2")
}

func TestInvalidMessageStateTransition(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	if err := m.Recall("m1"); err != nil {
		t.Fatalf("Recall() error = %v", err)
	}
	if err := m.Archive("m1"); !errors.Is(err, impl.ErrInvalidMessageState) {
		t.Fatalf("Archive() after Recall error = %v, want ErrInvalidMessageState", err)
	}
	if err := m.Recall("m1"); !errors.Is(err, impl.ErrInvalidMessageState) {
		t.Fatalf("second Recall() error = %v, want ErrInvalidMessageState", err)
	}
	if got := mustCount(t, m, "promo"); got != 1 {
		t.Errorf("UnreadCount() = %d, want 1", got)
	}
	assertIDs(t, mustList(t, m, "promo").MessageIDs, "m2")
}

func TestMessageBelongsToSingleCategory(t *testing.T) {
	m := newInbox(t)
	if err := m.AddCategory("news", "News"); err != nil {
		t.Fatalf("AddCategory(news) error = %v", err)
	}
	mustReceive(t, m, "promo", "m1")
	if err := m.Receive("news", "m1"); !errors.Is(err, impl.ErrMessageExists) {
		t.Fatalf("Receive() duplicate error = %v, want ErrMessageExists", err)
	}
	if got := mustCount(t, m, "promo"); got != 1 {
		t.Errorf("promo unread = %d, want 1", got)
	}
	if got := mustCount(t, m, "news"); got != 0 {
		t.Errorf("news unread = %d, want 0", got)
	}
}

func TestDeleteCategoryMigratesUnreadToAll(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "p1")
	mustReceive(t, m, "promo", "p2")
	mustReceive(t, m, "promo", "p3")
	if err := m.MarkRead("p2"); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}
	if err := m.DeleteCategory("promo"); err != nil {
		t.Fatalf("DeleteCategory() error = %v", err)
	}
	if _, err := m.UnreadCount("promo"); !errors.Is(err, impl.ErrCategoryNotFound) {
		t.Fatalf("UnreadCount(deleted category) error = %v, want ErrCategoryNotFound", err)
	}
	if got := mustCount(t, m, impl.AllCategory); got != 2 {
		t.Errorf("all unread = %d, want 2", got)
	}
	assertIDs(t, mustList(t, m, impl.AllCategory).MessageIDs, "p1", "p3")
	active := m.ActiveMessages(impl.AllCategory)
	if len(active) != 3 {
		t.Fatalf("all active messages = %d, want 3", len(active))
	}
	assertIDs(t, []string{active[0].ID, active[1].ID, active[2].ID}, "p1", "p2", "p3")
}

func TestDeleteCategoryKeepsReadState(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "p1")
	mustReceive(t, m, "promo", "p2")
	if err := m.MarkReadBatch([]string{"p1", "p2"}); err != nil {
		t.Fatalf("MarkReadBatch() error = %v", err)
	}
	if err := m.DeleteCategory("promo"); err != nil {
		t.Fatalf("DeleteCategory() error = %v", err)
	}
	if got := mustCount(t, m, impl.AllCategory); got != 0 {
		t.Errorf("all unread = %d, want 0", got)
	}
	if list := mustList(t, m, impl.AllCategory); list.Count != 0 || len(list.MessageIDs) != 0 {
		t.Errorf("all unread list = %+v, want empty", list)
	}
	if got := len(m.ActiveMessages(impl.AllCategory)); got != 2 {
		t.Errorf("all active messages = %d, want 2", got)
	}
}

func TestUnreadListVersionMatchesCount(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	before := mustList(t, m, "promo")
	if err := m.MarkRead("m1"); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}
	afterRead := mustList(t, m, "promo")
	if afterRead.Version != before.Version {
		t.Errorf("read changed version from %d to %d", before.Version, afterRead.Version)
	}
	if afterRead.Count != len(afterRead.MessageIDs) {
		t.Errorf("count %d does not match list length %d", afterRead.Count, len(afterRead.MessageIDs))
	}
	if err := m.Recall("m2"); err != nil {
		t.Fatalf("Recall() error = %v", err)
	}
	afterRecall := mustList(t, m, "promo")
	if afterRecall.Version <= afterRead.Version {
		t.Errorf("active-set change did not advance version: %d then %d", afterRead.Version, afterRecall.Version)
	}
	if afterRecall.Count != len(afterRecall.MessageIDs) {
		t.Errorf("count %d does not match list length %d", afterRecall.Count, len(afterRecall.MessageIDs))
	}
	if afterRecall.Count != 0 {
		t.Errorf("unread count after recall = %d, want 0", afterRecall.Count)
	}
}

func TestConcurrentMarkReadCountsOnce(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			errs[idx] = m.MarkRead("m1")
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("concurrent MarkRead() error = %v", err)
		}
	}
	if got := mustCount(t, m, "promo"); got != 0 {
		t.Errorf("UnreadCount() = %d, want 0", got)
	}
	if list := mustList(t, m, "promo"); list.Count != 0 || len(list.MessageIDs) != 0 {
		t.Errorf("unread list = %+v, want empty", list)
	}
}

func TestSnapshotRestorePreservesUnreadAndRead(t *testing.T) {
	m := newInbox(t)
	mustReceive(t, m, "promo", "m1")
	mustReceive(t, m, "promo", "m2")
	mustReceive(t, m, "promo", "m3")
	if err := m.MarkRead("m2"); err != nil {
		t.Fatalf("MarkRead() error = %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}

	restored := impl.NewMessagingUnreadRecount()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	if got := mustCount(t, restored, "promo"); got != 2 {
		t.Errorf("restored unread = %d, want 2", got)
	}
	assertIDs(t, mustList(t, restored, "promo").MessageIDs, "m1", "m3")
	if err := restored.MarkRead("m3"); err != nil {
		t.Fatalf("MarkRead() after restore error = %v", err)
	}
	if got := mustCount(t, restored, "promo"); got != 1 {
		t.Errorf("restored unread after read = %d, want 1", got)
	}
}

func TestUnknownCategoryRejected(t *testing.T) {
	m := impl.NewMessagingUnreadRecount()
	if err := m.Receive("missing", "m1"); !errors.Is(err, impl.ErrCategoryNotFound) {
		t.Fatalf("Receive() error = %v, want ErrCategoryNotFound", err)
	}
	if _, err := m.UnreadCount("missing"); !errors.Is(err, impl.ErrCategoryNotFound) {
		t.Fatalf("UnreadCount() error = %v, want ErrCategoryNotFound", err)
	}
	if err := m.DeleteCategory("missing"); !errors.Is(err, impl.ErrCategoryNotFound) {
		t.Fatalf("DeleteCategory() error = %v, want ErrCategoryNotFound", err)
	}
}
