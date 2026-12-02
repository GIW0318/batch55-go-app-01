package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch55-go-app-messaging-06"
)

func mustRegisterContact(t *testing.T, m *impl.MessagingContactGateReplan, contactID, recipientID, address string) *impl.Contact {
	t.Helper()
	c, err := m.RegisterContact(contactID, recipientID, address)
	if err != nil {
		t.Fatalf("register contact: %v", err)
	}
	return c
}

func mustVerifyContact(t *testing.T, m *impl.MessagingContactGateReplan, contactID string) *impl.Contact {
	t.Helper()
	c, err := m.VerifyContact(contactID)
	if err != nil {
		t.Fatalf("verify contact: %v", err)
	}
	return c
}

func mustCreateItem(t *testing.T, m *impl.MessagingContactGateReplan, itemID, recipientID, contactID string) *impl.PlanItem {
	t.Helper()
	item, err := m.CreatePlanItem(itemID, recipientID, contactID)
	if err != nil {
		t.Fatalf("create plan item: %v", err)
	}
	return item
}

func TestRegisterContactStartsPending(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	c := mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	if c.ID != "C1" || c.RecipientID != "alice" || c.Address != "alice@example.com" {
		t.Fatalf("unexpected contact: %+v", c)
	}
	if c.Status != impl.ContactPending || c.Version != 1 {
		t.Fatalf("new contact status/version = %q/%d, want pending/1", c.Status, c.Version)
	}
	if _, err := m.RegisterContact("C1", "alice", "other@example.com"); !errors.Is(err, impl.ErrDuplicateContact) {
		t.Fatalf("duplicate contact error = %v, want ErrDuplicateContact", err)
	}
	if _, err := m.RegisterContact("C2", "alice", ""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty address error = %v, want ErrInvalidArgument", err)
	}
}

func TestVerifyContactMakesItEligible(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	c := mustVerifyContact(t, m, "C1")
	if c.Status != impl.ContactVerified || c.Version != 2 {
		t.Fatalf("verified contact = %+v, want verified version 2", c)
	}
	state, err := m.ContactState("C1")
	if err != nil {
		t.Fatalf("contact state: %v", err)
	}
	if state.Status != impl.ContactVerified {
		t.Fatalf("stored contact status = %q", state.Status)
	}
	if _, err := m.VerifyContact("missing"); !errors.Is(err, impl.ErrContactNotFound) {
		t.Fatalf("verify missing contact error = %v, want ErrContactNotFound", err)
	}
}

func TestCreatePlanItemBindsContact(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	item := mustCreateItem(t, m, "I1", "alice", "C1")
	if item.ID != "I1" || item.RecipientID != "alice" || item.ContactID != "C1" {
		t.Fatalf("unexpected plan item: %+v", item)
	}
	if item.Status != impl.ItemPending || item.ReplanCount != 0 || item.ReplannedFrom != "" {
		t.Fatalf("new plan item state wrong: %+v", item)
	}
	if _, err := m.CreatePlanItem("I1", "alice", "C1"); !errors.Is(err, impl.ErrDuplicateItem) {
		t.Fatalf("duplicate item error = %v, want ErrDuplicateItem", err)
	}
	if _, err := m.CreatePlanItem("I2", "alice", "missing"); !errors.Is(err, impl.ErrContactNotFound) {
		t.Fatalf("missing contact error = %v, want ErrContactNotFound", err)
	}
}

func TestReviewSendsVerifiedContact(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	mustVerifyContact(t, m, "C1")
	mustCreateItem(t, m, "I1", "alice", "C1")
	status, err := m.ReviewBeforeSend("I1")
	if err != nil {
		t.Fatalf("review before send: %v", err)
	}
	if status != impl.ItemSent {
		t.Fatalf("review status = %q, want sent", status)
	}
	item, err := m.Item("I1")
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	if item.Status != impl.ItemSent {
		t.Fatalf("item status = %q, want sent", item.Status)
	}
	if status, err := m.ReviewBeforeSend("I1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second review status=%q err=%v, want ErrInvalidState", status, err)
	}
}

func TestReviewBlocksInvalidContact(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	mustVerifyContact(t, m, "C1")
	if err := m.InvalidateContact("C1"); err != nil {
		t.Fatalf("invalidate contact: %v", err)
	}
	mustCreateItem(t, m, "I1", "alice", "C1")
	status, err := m.ReviewBeforeSend("I1")
	if err != nil {
		t.Fatalf("review invalid contact: %v", err)
	}
	if status != impl.ItemPendingReplan {
		t.Fatalf("review status = %q, want pending_replan", status)
	}
	item, err := m.Item("I1")
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	if item.Status != impl.ItemPendingReplan {
		t.Fatalf("item status = %q, want pending_replan", item.Status)
	}
}

func TestReviewBlocksForeignContact(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "bob", "bob@example.com")
	mustVerifyContact(t, m, "C1")
	mustCreateItem(t, m, "I1", "alice", "C1")
	status, err := m.ReviewBeforeSend("I1")
	if err != nil {
		t.Fatalf("review foreign contact: %v", err)
	}
	if status != impl.ItemPendingReplan {
		t.Fatalf("review status = %q, want pending_replan", status)
	}
}

func TestReplanCancelsOriginalAndCreatesNew(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "old@example.com")
	mustVerifyContact(t, m, "C1")
	if err := m.InvalidateContact("C1"); err != nil {
		t.Fatalf("invalidate contact: %v", err)
	}
	mustCreateItem(t, m, "I1", "alice", "C1")
	if _, err := m.ReviewBeforeSend("I1"); err != nil {
		t.Fatalf("first review: %v", err)
	}
	mustRegisterContact(t, m, "C2", "alice", "new@example.com")
	mustVerifyContact(t, m, "C2")
	item, err := m.Replan("I1", "I2", "C2")
	if err != nil {
		t.Fatalf("replan: %v", err)
	}
	if item.ID != "I2" || item.Status != impl.ItemPending || item.ReplannedFrom != "I1" {
		t.Fatalf("unexpected replanned item: %+v", item)
	}
	if item.ReplanCount != 1 {
		t.Fatalf("replanned item count = %d, want 1", item.ReplanCount)
	}
	old, err := m.Item("I1")
	if err != nil {
		t.Fatalf("original item: %v", err)
	}
	if old.Status != impl.ItemCancelled {
		t.Fatalf("original status = %q, want cancelled", old.Status)
	}
	items, err := m.PlanItems("alice")
	if err != nil {
		t.Fatalf("plan items: %v", err)
	}
	if len(items) != 2 || items[0].ID != "I1" || items[1].ID != "I2" {
		t.Fatalf("plan items = %+v, want I1 then I2", items)
	}
}

func TestReplanTwiceRejected(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "old@example.com")
	mustVerifyContact(t, m, "C1")
	if err := m.InvalidateContact("C1"); err != nil {
		t.Fatalf("invalidate: %v", err)
	}
	mustCreateItem(t, m, "I1", "alice", "C1")
	if _, err := m.ReviewBeforeSend("I1"); err != nil {
		t.Fatalf("review: %v", err)
	}
	mustRegisterContact(t, m, "C2", "alice", "new@example.com")
	mustVerifyContact(t, m, "C2")
	if _, err := m.Replan("I1", "I2", "C2"); err != nil {
		t.Fatalf("first replan: %v", err)
	}
	if _, err := m.Replan("I1", "I3", "C2"); !errors.Is(err, impl.ErrReplanLimit) {
		t.Fatalf("second replan error = %v, want ErrReplanLimit", err)
	}
}

func TestRevalidateDoesNotRestoreCancelled(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "old@example.com")
	mustVerifyContact(t, m, "C1")
	if err := m.InvalidateContact("C1"); err != nil {
		t.Fatalf("invalidate: %v", err)
	}
	mustCreateItem(t, m, "I1", "alice", "C1")
	if _, err := m.ReviewBeforeSend("I1"); err != nil {
		t.Fatalf("review: %v", err)
	}
	mustRegisterContact(t, m, "C2", "alice", "new@example.com")
	mustVerifyContact(t, m, "C2")
	if _, err := m.Replan("I1", "I2", "C2"); err != nil {
		t.Fatalf("replan: %v", err)
	}
	if _, err := m.RevalidateContact("C1"); err != nil {
		t.Fatalf("revalidate old contact: %v", err)
	}
	old, err := m.Item("I1")
	if err != nil {
		t.Fatalf("original item: %v", err)
	}
	if old.Status != impl.ItemCancelled {
		t.Fatalf("revalidation revived cancelled item: %+v", old)
	}
	if _, err := m.ReviewBeforeSend("I1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("review cancelled item error = %v, want ErrInvalidState", err)
	}
	status, err := m.ReviewBeforeSend("I2")
	if err != nil || status != impl.ItemSent {
		t.Fatalf("review replanned item status=%q err=%v, want sent", status, err)
	}
}

func TestRecordBounceStoredOnOriginal(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	mustVerifyContact(t, m, "C1")
	mustCreateItem(t, m, "I1", "alice", "C1")
	if _, err := m.ReviewBeforeSend("I1"); err != nil {
		t.Fatalf("review: %v", err)
	}
	if err := m.RecordBounce("I1", "邮箱不存在"); err != nil {
		t.Fatalf("record bounce: %v", err)
	}
	item, err := m.Item("I1")
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	if item.Status != impl.ItemBounced || item.BounceReason != "邮箱不存在" {
		t.Fatalf("bounce not stored: %+v", item)
	}
	if err := m.RecordBounce("I1", "重复退信"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second bounce error = %v, want ErrInvalidState", err)
	}
}

func TestCancelItemPreventsSend(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	mustVerifyContact(t, m, "C1")
	mustCreateItem(t, m, "I1", "alice", "C1")
	if err := m.CancelItem("I1"); err != nil {
		t.Fatalf("cancel item: %v", err)
	}
	item, err := m.Item("I1")
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	if item.Status != impl.ItemCancelled {
		t.Fatalf("cancelled item status = %q", item.Status)
	}
	if _, err := m.ReviewBeforeSend("I1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("review cancelled item error = %v, want ErrInvalidState", err)
	}
	if err := m.CancelItem("I1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second cancel error = %v, want ErrInvalidState", err)
	}
}

func TestConcurrentReviewSendsOnce(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	mustVerifyContact(t, m, "C1")
	mustCreateItem(t, m, "I1", "alice", "C1")
	var wg sync.WaitGroup
	var ok int32
	var bad int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if status, err := m.ReviewBeforeSend("I1"); err == nil && status == impl.ItemSent {
				atomic.AddInt32(&ok, 1)
			} else {
				atomic.AddInt32(&bad, 1)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || bad != 7 {
		t.Fatalf("concurrent review ok=%d bad=%d, want 1 and 7", ok, bad)
	}
	item, err := m.Item("I1")
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	if item.Status != impl.ItemSent {
		t.Fatalf("item status = %q, want sent", item.Status)
	}
}

func TestPlanItemsReturnsCopy(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "alice@example.com")
	mustCreateItem(t, m, "I1", "alice", "C1")
	mustCreateItem(t, m, "I2", "alice", "C1")
	items, err := m.PlanItems("alice")
	if err != nil {
		t.Fatalf("plan items: %v", err)
	}
	if len(items) != 2 || items[0].ID != "I1" || items[1].ID != "I2" {
		t.Fatalf("unexpected plan items: %+v", items)
	}
	items[0].Status = impl.ItemCancelled
	items[0].BounceReason = "被篡改"
	again, err := m.PlanItems("alice")
	if err != nil {
		t.Fatalf("plan items again: %v", err)
	}
	if again[0].Status != impl.ItemPending || again[0].BounceReason != "" {
		t.Fatalf("stored item changed through returned copy: %+v", again[0])
	}
}

func TestSnapshotRestoreKeepsContactsAndItems(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	mustRegisterContact(t, m, "C1", "alice", "old@example.com")
	mustVerifyContact(t, m, "C1")
	if err := m.InvalidateContact("C1"); err != nil {
		t.Fatalf("invalidate: %v", err)
	}
	mustCreateItem(t, m, "I1", "alice", "C1")
	if _, err := m.ReviewBeforeSend("I1"); err != nil {
		t.Fatalf("review: %v", err)
	}
	mustRegisterContact(t, m, "C2", "alice", "new@example.com")
	mustVerifyContact(t, m, "C2")
	if _, err := m.Replan("I1", "I2", "C2"); err != nil {
		t.Fatalf("replan: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := impl.NewMessagingContactGateReplan()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	old, err := restored.Item("I1")
	if err != nil {
		t.Fatalf("restored original: %v", err)
	}
	if old.Status != impl.ItemCancelled {
		t.Fatalf("restored original status = %q, want cancelled", old.Status)
	}
	newItem, err := restored.Item("I2")
	if err != nil {
		t.Fatalf("restored replanned: %v", err)
	}
	if newItem.Status != impl.ItemPending || newItem.ReplannedFrom != "I1" {
		t.Fatalf("restored replanned item wrong: %+v", newItem)
	}
	c, err := restored.ContactState("C2")
	if err != nil {
		t.Fatalf("restored contact: %v", err)
	}
	if c.Status != impl.ContactVerified {
		t.Fatalf("restored contact status = %q, want verified", c.Status)
	}
}

func TestRestoreRejectsBadSnapshot(t *testing.T) {
	m := impl.NewMessagingContactGateReplan()
	if err := m.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("bad snapshot error = %v, want ErrBadSnapshot", err)
	}
}
