package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-messaging-05"
)

var syncBase = time.Date(2026, time.June, 1, 10, 0, 0, 0, time.UTC)

func newSync() *impl.MessagingConversationSync {
	return impl.NewMessagingConversationSync(impl.SyncConfig{Retention: 1000, MaxPull: 100})
}

func mustAppend(t *testing.T, s *impl.MessagingConversationSync, conversationID, messageID, deviceID, text string) impl.MessageOperation {
	t.Helper()
	op, err := s.Append(conversationID, messageID, deviceID, text)
	if err != nil {
		t.Fatalf("Append(%q, %q) failed: %v", conversationID, messageID, err)
	}
	return op
}

func mustEdit(t *testing.T, s *impl.MessagingConversationSync, conversationID, messageID, deviceID, text string) impl.MessageOperation {
	t.Helper()
	op, err := s.Edit(conversationID, messageID, deviceID, text)
	if err != nil {
		t.Fatalf("Edit(%q, %q) failed: %v", conversationID, messageID, err)
	}
	return op
}

func mustDelete(t *testing.T, s *impl.MessagingConversationSync, conversationID, messageID, deviceID string) impl.MessageOperation {
	t.Helper()
	op, err := s.Delete(conversationID, messageID, deviceID)
	if err != nil {
		t.Fatalf("Delete(%q, %q) failed: %v", conversationID, messageID, err)
	}
	return op
}

func mustPull(t *testing.T, s *impl.MessagingConversationSync, conversationID, deviceID string, cursor int64, limit int) impl.PullResult {
	t.Helper()
	result, err := s.Pull(conversationID, deviceID, cursor, limit)
	if err != nil {
		t.Fatalf("Pull(%q, %q, %d) failed: %v", conversationID, deviceID, cursor, err)
	}
	return result
}

func mustConfirm(t *testing.T, s *impl.MessagingConversationSync, conversationID, deviceID string, cursor int64) impl.DeviceCursor {
	t.Helper()
	deviceCursor, err := s.Confirm(conversationID, deviceID, cursor)
	if err != nil {
		t.Fatalf("Confirm(%q, %q, %d) failed: %v", conversationID, deviceID, cursor, err)
	}
	return deviceCursor
}

func viewByID(t *testing.T, s *impl.MessagingConversationSync, conversationID, messageID string) impl.MessageView {
	t.Helper()
	for _, view := range s.View(conversationID) {
		if view.MessageID == messageID {
			return view
		}
	}
	t.Fatalf("view %q in conversation %q not found", messageID, conversationID)
	return impl.MessageView{}
}

func TestAppendAssignsMonotonicSequence(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	first := mustAppend(t, s, "conv-1", "msg-1", "device-a", "hello")
	second := mustAppend(t, s, "conv-1", "msg-2", "device-a", "world")
	if first.Seq <= 0 || second.Seq <= 0 {
		t.Fatalf("sequences = %d, %d, want positive", first.Seq, second.Seq)
	}
	if second.Seq <= first.Seq {
		t.Fatalf("second seq = %d, want greater than %d", second.Seq, first.Seq)
	}
	if first.Kind != impl.OpKindSend || first.State != impl.OpStateAppended {
		t.Fatalf("first operation = %+v, want appended send", first)
	}
	views := s.View("conv-1")
	if len(views) != 2 {
		t.Fatalf("view count = %d, want 2", len(views))
	}
}

func TestAppendValidation(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	if _, err := s.Append("  ", "msg-1", "device-a", "hello"); !errors.Is(err, impl.ErrInvalidOperation) {
		t.Fatalf("blank conversation error = %v, want ErrInvalidOperation", err)
	}
	if _, err := s.Append("conv-1", "  ", "device-a", "hello"); !errors.Is(err, impl.ErrInvalidOperation) {
		t.Fatalf("blank message error = %v, want ErrInvalidOperation", err)
	}
	if _, err := s.Append("conv-1", "msg-1", "device-a", "  "); !errors.Is(err, impl.ErrInvalidOperation) {
		t.Fatalf("blank text error = %v, want ErrInvalidOperation", err)
	}
	if _, err := s.Append("conv-1", "msg-1", "  ", "hello"); !errors.Is(err, impl.ErrInvalidOperation) {
		t.Fatalf("blank device error = %v, want ErrInvalidOperation", err)
	}
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "hello")
	if _, err := s.Append("conv-1", "msg-1", "device-a", "again"); !errors.Is(err, impl.ErrMessageExists) {
		t.Fatalf("duplicate message error = %v, want ErrMessageExists", err)
	}
}

func TestEditAppendsWithoutRewritingHistory(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	send := mustAppend(t, s, "conv-1", "msg-1", "device-a", "draft text")
	edit := mustEdit(t, s, "conv-1", "msg-1", "device-a", "final text")
	if edit.Seq <= send.Seq {
		t.Fatalf("edit seq = %d, want greater than send seq %d", edit.Seq, send.Seq)
	}
	if edit.Kind != impl.OpKindEdit || edit.Text != "final text" {
		t.Fatalf("edit operation = %+v, want edit with new text", edit)
	}
	stored, ok := s.Operation(send.Seq)
	if !ok || stored.Text != "draft text" {
		t.Fatalf("stored send = %+v ok=%v, want original text", stored, ok)
	}
	view := viewByID(t, s, "conv-1", "msg-1")
	if view.Text != "final text" || view.EditCount != 1 || view.LastSeq != edit.Seq {
		t.Fatalf("folded view = %+v, want edited text with one edit", view)
	}
}

func TestEditDeletedMessageRejected(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "hello")
	mustDelete(t, s, "conv-1", "msg-1", "device-a")
	if _, err := s.Edit("conv-1", "msg-1", "device-b", "late edit"); !errors.Is(err, impl.ErrMessageDeleted) {
		t.Fatalf("edit deleted message error = %v, want ErrMessageDeleted", err)
	}
}

func TestDeleteShowsPlaceholder(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "hello")
	firstDelete := mustDelete(t, s, "conv-1", "msg-1", "device-a")
	view := viewByID(t, s, "conv-1", "msg-1")
	if !view.Deleted || view.Text != "" {
		t.Fatalf("deleted view = %+v, want placeholder with empty text", view)
	}
	secondDelete := mustDelete(t, s, "conv-1", "msg-1", "device-b")
	if secondDelete.Seq != firstDelete.Seq {
		t.Fatalf("repeated delete seq = %d, want original %d", secondDelete.Seq, firstDelete.Seq)
	}
}

func TestPullReturnsOrderedOperations(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "one")
	mustAppend(t, s, "conv-1", "msg-2", "device-a", "two")
	edit := mustEdit(t, s, "conv-1", "msg-1", "device-a", "one revised")

	result := mustPull(t, s, "conv-1", "device-b", 0, 100)
	if len(result.Operations) != 3 {
		t.Fatalf("pulled operations = %d, want 3", len(result.Operations))
	}
	for i := 1; i < len(result.Operations); i++ {
		if result.Operations[i].Seq <= result.Operations[i-1].Seq {
			t.Fatalf("operation sequence not ascending at index %d: %+v", i, result.Operations)
		}
	}
	if result.NextCursor != edit.Seq {
		t.Fatalf("next cursor = %d, want %d", result.NextCursor, edit.Seq)
	}
}

func TestPullDoesNotAdvanceCursor(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "one")
	mustAppend(t, s, "conv-1", "msg-2", "device-a", "two")
	mustPull(t, s, "conv-1", "device-a", 0, 100)

	cursor, ok := s.Cursor("conv-1", "device-a")
	if !ok || cursor.LastSeq != 0 {
		t.Fatalf("cursor after pull = %+v ok=%v, want zero", cursor, ok)
	}
	confirmed := mustConfirm(t, s, "conv-1", "device-a", 2)
	if confirmed.LastSeq != 2 || confirmed.State != impl.CursorStateCaughtUp {
		t.Fatalf("confirmed cursor = %+v, want seq 2 caught up", confirmed)
	}
}

func TestConfirmCursorOnlyForward(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "one")
	mustAppend(t, s, "conv-1", "msg-2", "device-a", "two")
	mustAppend(t, s, "conv-1", "msg-3", "device-a", "three")
	mustConfirm(t, s, "conv-1", "device-a", 2)
	if _, err := s.Confirm("conv-1", "device-a", 1); !errors.Is(err, impl.ErrCursorRegression) {
		t.Fatalf("backward confirm error = %v, want ErrCursorRegression", err)
	}
	if _, err := s.Confirm("conv-1", "device-a", 2); !errors.Is(err, impl.ErrCursorRegression) {
		t.Fatalf("equal confirm error = %v, want ErrCursorRegression", err)
	}
	if _, err := s.Confirm("conv-1", "device-a", 4); !errors.Is(err, impl.ErrCursorAhead) {
		t.Fatalf("ahead confirm error = %v, want ErrCursorAhead", err)
	}
}

func TestPullCursorAheadRejectedWithMinCursor(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "one")
	mustAppend(t, s, "conv-1", "msg-2", "device-a", "two")
	result, err := s.Pull("conv-1", "device-a", 5, 100)
	if !errors.Is(err, impl.ErrCursorJump) {
		t.Fatalf("cursor ahead error = %v, want ErrCursorJump", err)
	}
	if result.MinCursor != 0 {
		t.Fatalf("min cursor = %d, want 0", result.MinCursor)
	}
}

func TestResetCursorReplaysFromStart(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "one")
	mustAppend(t, s, "conv-1", "msg-2", "device-a", "two")
	mustConfirm(t, s, "conv-1", "device-a", 2)
	reset, err := s.ResetCursor("conv-1", "device-a")
	if err != nil {
		t.Fatalf("ResetCursor failed: %v", err)
	}
	if reset.LastSeq != 0 || reset.State != impl.CursorStateBehind {
		t.Fatalf("reset cursor = %+v, want zero behind", reset)
	}
	result := mustPull(t, s, "conv-1", "device-a", reset.LastSeq, 100)
	if len(result.Operations) != 2 {
		t.Fatalf("replayed operations = %d, want 2", len(result.Operations))
	}
}

func TestDeleteVisibleToOtherDevice(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	send := mustAppend(t, s, "conv-1", "msg-1", "device-a", "hello")
	pulled := mustPull(t, s, "conv-1", "device-b", 0, 100)
	if len(pulled.Operations) != 1 || pulled.Operations[0].Seq != send.Seq {
		t.Fatalf("device B initial pull = %+v, want send %d", pulled.Operations, send.Seq)
	}
	mustConfirm(t, s, "conv-1", "device-b", send.Seq)
	mustDelete(t, s, "conv-1", "msg-1", "device-a")

	after := mustPull(t, s, "conv-1", "device-b", send.Seq, 100)
	if len(after.Operations) != 1 || after.Operations[0].Kind != impl.OpKindDelete {
		t.Fatalf("device B pull after delete = %+v, want one delete operation", after.Operations)
	}
	for _, device := range []string{"device-a", "device-b"} {
		cursor := mustConfirm(t, s, "conv-1", device, after.NextCursor)
		if cursor.LastSeq != after.NextCursor {
			t.Fatalf("%s cursor = %+v, want %d", device, cursor, after.NextCursor)
		}
	}
	view := viewByID(t, s, "conv-1", "msg-1")
	if !view.Deleted || view.Text != "" {
		t.Fatalf("shared view = %+v, want deleted placeholder", view)
	}
}

func TestViewFoldsBySequence(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	mustAppend(t, s, "conv-1", "msg-1", "device-a", "first")
	mustAppend(t, s, "conv-1", "msg-2", "device-a", "second")
	edit := mustEdit(t, s, "conv-1", "msg-1", "device-a", "first revised")

	first := viewByID(t, s, "conv-1", "msg-1")
	if first.Text != "first revised" || first.LastSeq != edit.Seq || first.EditCount != 1 {
		t.Fatalf("first view = %+v, want revised text at %d", first, edit.Seq)
	}
	second := viewByID(t, s, "conv-1", "msg-2")
	if second.Text != "second" || second.Deleted {
		t.Fatalf("second view = %+v, want unchanged second", second)
	}
	op, ok := s.Operation(edit.Seq)
	if !ok || op.Kind != impl.OpKindEdit || op.MessageID != "msg-1" {
		t.Fatalf("edit operation lookup = %+v ok=%v", op, ok)
	}
}

func TestOperationLookup(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	first := mustAppend(t, s, "conv-1", "msg-1", "device-a", "one")
	second := mustAppend(t, s, "conv-2", "msg-2", "device-b", "two")
	if second.Seq <= first.Seq {
		t.Fatalf("cross conversation seq = %d, want greater than %d", second.Seq, first.Seq)
	}
	op, ok := s.Operation(second.Seq)
	if !ok || op.ConversationID != "conv-2" || op.MessageID != "msg-2" || op.DeviceID != "device-b" {
		t.Fatalf("operation lookup = %+v ok=%v", op, ok)
	}
	if _, ok := s.Operation(9999); ok {
		t.Fatal("unknown sequence reported as found")
	}
}

func TestConcurrentAppendsUniqueSequences(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	const workers = 32
	start := make(chan struct{})
	seqs := make([]int64, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			op, err := s.Append("conv-1", "msg-"+string(rune('a'+i%26))+"-"+string(rune('a'+i/26)), "device-a", "payload")
			seqs[i] = op.Seq
			errs[i] = err
		}(i)
	}
	close(start)
	wg.Wait()

	seen := make(map[int64]bool, workers)
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d failed: %v", i, errs[i])
		}
		if seen[seqs[i]] {
			t.Fatalf("duplicate sequence %d", seqs[i])
		}
		seen[seqs[i]] = true
	}
	if views := s.View("conv-1"); len(views) != workers {
		t.Fatalf("view count = %d, want %d", len(views), workers)
	}
}

func TestSnapshotRestoreKeepsLogAndCursors(t *testing.T) {
	s := newSync()
	s.SetNow(syncBase)
	first := mustAppend(t, s, "conv-1", "msg-1", "device-a", "draft")
	edit := mustEdit(t, s, "conv-1", "msg-1", "device-a", "final")
	mustAppend(t, s, "conv-1", "msg-2", "device-a", "second")
	mustDelete(t, s, "conv-1", "msg-2", "device-b")
	mustConfirm(t, s, "conv-1", "device-a", edit.Seq)

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSync()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	view := viewByID(t, restored, "conv-1", "msg-1")
	if view.Text != "final" || view.LastSeq != edit.Seq {
		t.Fatalf("restored view = %+v, want final at %d", view, edit.Seq)
	}
	deleted := viewByID(t, restored, "conv-1", "msg-2")
	if !deleted.Deleted {
		t.Fatalf("restored deleted view = %+v, want placeholder", deleted)
	}
	cursor, ok := restored.Cursor("conv-1", "device-a")
	if !ok || cursor.LastSeq != edit.Seq {
		t.Fatalf("restored cursor = %+v ok=%v, want %d", cursor, ok, edit.Seq)
	}
	fresh := mustAppend(t, restored, "conv-1", "msg-3", "device-c", "after restore")
	if fresh.Seq <= edit.Seq {
		t.Fatalf("sequence after restore = %d, want greater than %d", fresh.Seq, edit.Seq)
	}
	if _, ok := restored.Operation(first.Seq); !ok {
		t.Fatal("original send lost after restore")
	}
	if err := restored.Restore([]byte(`{"operations":[`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if view := viewByID(t, restored, "conv-1", "msg-1"); view.Text != "final" {
		t.Fatalf("view after rejected restore = %+v, want final", view)
	}
}
