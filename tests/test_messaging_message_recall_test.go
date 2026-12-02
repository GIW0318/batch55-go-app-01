package task

import (
	"errors"
	"fmt"
	"testing"

	impl "gsb/batch55-go-app-messaging-03"
)

func mustSend(t *testing.T, svc *impl.MessagingMessageRecall, id, conversationID string, receivedAt int64, attachments ...string) *impl.RecallMessage {
	t.Helper()
	msg, err := svc.SendMessage(id, conversationID, "U1", "body-"+id, receivedAt, attachments)
	if err != nil {
		t.Fatalf("SendMessage(%q): %v", id, err)
	}
	if msg == nil {
		t.Fatalf("SendMessage(%q) returned nil", id)
	}
	return msg
}

func mustRecall(t *testing.T, svc *impl.MessagingMessageRecall, id string, now int64) *impl.RecallPlaceholder {
	t.Helper()
	placeholder, err := svc.RecallMessage(id, now)
	if err != nil {
		t.Fatalf("RecallMessage(%q): %v", id, err)
	}
	if placeholder == nil {
		t.Fatalf("RecallMessage(%q) returned nil placeholder", id)
	}
	return placeholder
}

func TestSendMessageRecordsServerReceiveTime(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	msg := mustSend(t, svc, "M1", "C1", 1000, "A1")
	if msg.ID != "M1" || msg.ConversationID != "C1" || msg.SenderID != "U1" {
		t.Fatalf("unexpected message identity: %+v", msg)
	}
	if msg.ReceivedAt != 1000 || msg.Status != "sent" || msg.ReadAt != 0 {
		t.Fatalf("new message should be sent, unread, received at 1000: %+v", msg)
	}
	if len(msg.AttachmentIDs) != 1 || msg.AttachmentIDs[0] != "A1" {
		t.Fatalf("attachments not preserved: %+v", msg.AttachmentIDs)
	}
}

func TestRecallWithinWindowReplacesVisibleContent(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	placeholder := mustRecall(t, svc, "M1", 1030)
	if !placeholder.Active || placeholder.Text == "" {
		t.Fatalf("recalled message should have an active placeholder, got %+v", placeholder)
	}
	if placeholder.MessageID != "M1" || placeholder.RecalledAt != 1030 {
		t.Fatalf("placeholder metadata mismatch: %+v", placeholder)
	}
	msg, err := svc.Message("M1")
	if err != nil {
		t.Fatalf("Message: %v", err)
	}
	if msg.Status != "recalled" {
		t.Fatalf("message status should be recalled, got %q", msg.Status)
	}
	if msg.Body != "body-M1" {
		t.Fatalf("original body must be retained, got %q", msg.Body)
	}
}

func TestRecallPreservesReadState(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	if err := svc.MarkRead("M1", 1050); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	mustRecall(t, svc, "M1", 1060)
	msg, err := svc.Message("M1")
	if err != nil {
		t.Fatalf("Message: %v", err)
	}
	if msg.ReadAt != 1050 {
		t.Fatalf("recall must keep the read timestamp, got %d", msg.ReadAt)
	}
}

func TestRecallRevokesAttachments(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000, "A1")
	if err := svc.AttachmentAccess("M1", "A1", 1001); err != nil {
		t.Fatalf("attachment before recall: %v", err)
	}
	mustRecall(t, svc, "M1", 1030)
	if err := svc.AttachmentAccess("M1", "A1", 1031); !errors.Is(err, impl.ErrAttachmentRevoked) {
		t.Fatalf("attachment after recall: want ErrAttachmentRevoked, got %v", err)
	}
}

func TestRecallAtWindowBoundaryIsAllowed(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	placeholder := mustRecall(t, svc, "M1", 1120)
	if !placeholder.Active {
		t.Fatalf("recall at the exact window boundary should succeed: %+v", placeholder)
	}
}

func TestRecallPastWindowIsRejected(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	_, err := svc.RecallMessage("M1", 1121)
	if !errors.Is(err, impl.ErrRecallWindowClosed) {
		t.Fatalf("recall one second past the window: want ErrRecallWindowClosed, got %v", err)
	}
	msg, err := svc.Message("M1")
	if err != nil {
		t.Fatalf("Message: %v", err)
	}
	if msg.Status != "sent" {
		t.Fatalf("rejected recall must leave the message sent, got %q", msg.Status)
	}
}

func TestRecallTwiceIsRejected(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	mustRecall(t, svc, "M1", 1030)
	_, err := svc.RecallMessage("M1", 1040)
	if !errors.Is(err, impl.ErrAlreadyRecalled) {
		t.Fatalf("second recall: want ErrAlreadyRecalled, got %v", err)
	}
}

func TestRecallDeadlineAndPrecheck(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	deadline, err := svc.RecallDeadline("M1")
	if err != nil {
		t.Fatalf("RecallDeadline: %v", err)
	}
	if deadline != 1120 {
		t.Fatalf("recall deadline should be 1120, got %d", deadline)
	}
	if err := svc.PrecheckRecall("M1", 1120); err != nil {
		t.Fatalf("precheck at boundary: %v", err)
	}
	if err := svc.PrecheckRecall("M1", 1121); !errors.Is(err, impl.ErrRecallWindowClosed) {
		t.Fatalf("precheck past window: want ErrRecallWindowClosed, got %v", err)
	}
	if err := svc.PrecheckRecall("missing", 1000); !errors.Is(err, impl.ErrMessageNotFound) {
		t.Fatalf("precheck unknown message: want ErrMessageNotFound, got %v", err)
	}
}

func TestPlaceholderRequiresRecalledMessage(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	_, err := svc.Placeholder("M1", 1001)
	if !errors.Is(err, impl.ErrNotRecalled) {
		t.Fatalf("placeholder of a sent message: want ErrNotRecalled, got %v", err)
	}
}

func TestPlaceholderExpiresAfterRetention(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	mustRecall(t, svc, "M1", 1000)
	active, err := svc.Placeholder("M1", 1000+impl.PlaceholderRetentionSeconds-1)
	if err != nil {
		t.Fatalf("Placeholder before expiry: %v", err)
	}
	if !active.Active {
		t.Fatalf("placeholder should still be active before retention ends: %+v", active)
	}
	expired, err := svc.Placeholder("M1", 1000+impl.PlaceholderRetentionSeconds)
	if err != nil {
		t.Fatalf("Placeholder at expiry: %v", err)
	}
	if expired.Active {
		t.Fatalf("placeholder should be expired after retention: %+v", expired)
	}
}

func TestSendCorrectionOnlyAfterWindow(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	if _, err := svc.SendCorrection("M1", "M2", "更正内容", 1120); !errors.Is(err, impl.ErrCorrectionTooEarly) {
		t.Fatalf("correction inside the recall window: want ErrCorrectionTooEarly, got %v", err)
	}
	correction, err := svc.SendCorrection("M1", "M2", "更正内容", 1121)
	if err != nil {
		t.Fatalf("SendCorrection: %v", err)
	}
	if correction.CorrectionOf != "M1" || correction.Body != "更正内容" || correction.Status != "sent" {
		t.Fatalf("correction message mismatch: %+v", correction)
	}
}

func TestCorrectionCanBeRead(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	correction, err := svc.SendCorrection("M1", "M2", "更正内容", 1200)
	if err != nil {
		t.Fatalf("SendCorrection: %v", err)
	}
	if err := svc.MarkRead(correction.ID, 1300); err != nil {
		t.Fatalf("MarkRead correction: %v", err)
	}
	stored, err := svc.Message("M2")
	if err != nil {
		t.Fatalf("Message(M2): %v", err)
	}
	if stored.ReadAt != 1300 || stored.CorrectionOf != "M1" {
		t.Fatalf("correction read state or link mismatch: %+v", stored)
	}
}

func TestBatchRecallAllWithinWindow(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	mustSend(t, svc, "M2", "C1", 1010)
	mustSend(t, svc, "M3", "C1", 1020)
	result, err := svc.BatchRecall([]string{"M1", "M2", "M3"}, 1060)
	if err != nil {
		t.Fatalf("BatchRecall: %v", err)
	}
	if len(result.Recalled) != 3 || len(result.Expired) != 0 || len(result.Missing) != 0 {
		t.Fatalf("all three messages should be recalled, got %+v", result)
	}
	for _, id := range []string{"M1", "M2", "M3"} {
		msg, err := svc.Message(id)
		if err != nil {
			t.Fatalf("Message(%s): %v", id, err)
		}
		if msg.Status != "recalled" {
			t.Fatalf("message %s should be recalled, got %q", id, msg.Status)
		}
	}
}

func TestBatchRecallRejectsTooManyMessages(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	ids := make([]string, 0, impl.MaxBatchRecall+1)
	for i := 0; i <= impl.MaxBatchRecall; i++ {
		id := fmt.Sprintf("M%03d", i)
		mustSend(t, svc, id, "C1", 1000)
		ids = append(ids, id)
	}
	_, err := svc.BatchRecall(ids, 1010)
	if !errors.Is(err, impl.ErrBatchLimit) {
		t.Fatalf("batch over limit: want ErrBatchLimit, got %v", err)
	}
}

func TestRecallHistoryIsPerConversation(t *testing.T) {
	svc := impl.NewMessagingMessageRecall(120)
	mustSend(t, svc, "M1", "C1", 1000)
	mustSend(t, svc, "M2", "C2", 1000)
	mustRecall(t, svc, "M1", 1030)
	mustRecall(t, svc, "M2", 1030)
	history, err := svc.RecallHistory("C1")
	if err != nil {
		t.Fatalf("RecallHistory(C1): %v", err)
	}
	if len(history) != 1 || history[0].MessageID != "M1" || !history[0].Recalled {
		t.Fatalf("C1 history mismatch: %+v", history)
	}
	history, err = svc.RecallHistory("C2")
	if err != nil {
		t.Fatalf("RecallHistory(C2): %v", err)
	}
	if len(history) != 1 || history[0].MessageID != "M2" {
		t.Fatalf("C2 history mismatch: %+v", history)
	}
}
