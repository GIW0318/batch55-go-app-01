package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-messaging-08"
)

func autoMessage(id, threadID, from string) impl.Message {
	return impl.Message{
		ID:       id,
		ThreadID: threadID,
		From:     from,
		To:       "team@example.com",
		Subject:  "Out of office",
		Body:     "I am away and will reply when I return.",
		Headers:  map[string]string{impl.HeaderAutoSubmitted: "auto-replied"},
	}
}

func humanMessage(id, threadID, from, subject string) impl.Message {
	return impl.Message{
		ID:       id,
		ThreadID: threadID,
		From:     from,
		To:       "team@example.com",
		Subject:  subject,
		Body:     "Here is the answer you asked for.",
		Headers:  map[string]string{impl.HeaderAutoSubmitted: "no"},
	}
}

func TestClassifyAutoReplyByHeader(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	class, err := g.Classify(autoMessage("m-1", "T-1", "s1@example.com"))
	if err != nil {
		t.Fatalf("classify auto reply: %v", err)
	}
	if class != impl.ClassAutoReply {
		t.Fatalf("classification = %q, want %q", class, impl.ClassAutoReply)
	}
}

func TestHumanSubjectKeywordStaysHuman(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	msg := humanMessage("m-2", "T-2", "s2@example.com", "自动回复：我在休假")
	class, err := g.Classify(msg)
	if err != nil {
		t.Fatalf("classify human reply: %v", err)
	}
	if class != impl.ClassHuman {
		t.Fatalf("classification = %q, want %q", class, impl.ClassHuman)
	}
}

func TestFirstAutoReplyDelivered(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	decision, err := g.Ingest(autoMessage("m-1", "T-1", "s1@example.com"))
	if err != nil {
		t.Fatalf("ingest first auto reply: %v", err)
	}
	if !decision.Delivered || decision.Suppressed || decision.Terminated {
		t.Fatalf("first auto decision = %#v, want delivered only", decision)
	}
	if decision.AutoCount != 1 || decision.LoopCount != 1 {
		t.Fatalf("first auto counts = (%d,%d), want (1,1)", decision.AutoCount, decision.LoopCount)
	}
	if state, _ := g.ThreadState("T-1"); state != impl.ThreadOpen {
		t.Fatalf("thread state after first auto = %q, want %q", state, impl.ThreadOpen)
	}
}

func TestSecondAutoReplySuppressedAndCounted(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-1", "s1@example.com")); err != nil {
		t.Fatalf("ingest first auto reply: %v", err)
	}
	decision, err := g.Ingest(autoMessage("m-2", "T-1", "s1@example.com"))
	if err != nil {
		t.Fatalf("ingest second auto reply: %v", err)
	}
	if decision.Delivered || !decision.Suppressed {
		t.Fatalf("second auto decision = %#v, want suppressed", decision)
	}
	if decision.AutoCount != 2 {
		t.Fatalf("second auto count = %d, want 2", decision.AutoCount)
	}
	autoCount, loopCount, err := g.ThreadCounts("T-1")
	if err != nil {
		t.Fatalf("thread counts: %v", err)
	}
	if autoCount != 2 || loopCount != 2 {
		t.Fatalf("thread counts = (%d,%d), want (2,2)", autoCount, loopCount)
	}
	if state, _ := g.ThreadState("T-1"); state != impl.ThreadSuppressed {
		t.Fatalf("thread state after second auto = %q, want %q", state, impl.ThreadSuppressed)
	}
}

func TestHumanReplyNotSuppressed(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-1", "s1@example.com")); err != nil {
		t.Fatalf("ingest auto reply: %v", err)
	}
	if _, err := g.Ingest(autoMessage("m-2", "T-1", "s1@example.com")); err != nil {
		t.Fatalf("ingest second auto reply: %v", err)
	}
	decision, err := g.Ingest(humanMessage("m-3", "T-1", "agent@example.com", "Re: Out of office"))
	if err != nil {
		t.Fatalf("ingest human reply: %v", err)
	}
	if !decision.Delivered || decision.Suppressed {
		t.Fatalf("human decision = %#v, want delivered and not suppressed", decision)
	}
	if decision.Class != impl.ClassHuman {
		t.Fatalf("human class = %q, want %q", decision.Class, impl.ClassHuman)
	}
	if autoCount, _, _ := g.ThreadCounts("T-1"); autoCount != 2 {
		t.Fatalf("auto count after human reply = %d, want 2", autoCount)
	}
}

func TestIsSuppressedReflectsThreadState(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-1", "s1@example.com")); err != nil {
		t.Fatalf("ingest first auto reply: %v", err)
	}
	if suppressed, err := g.IsSuppressed("T-1"); err != nil || suppressed {
		t.Fatalf("suppression after first auto = %v, err=%v, want false", suppressed, err)
	}
	if _, err := g.Ingest(autoMessage("m-2", "T-1", "s1@example.com")); err != nil {
		t.Fatalf("ingest second auto reply: %v", err)
	}
	if suppressed, err := g.IsSuppressed("T-1"); err != nil || !suppressed {
		t.Fatalf("suppression after second auto = %v, err=%v, want true", suppressed, err)
	}
}

func TestSingleSenderLoopDoesNotTerminate(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	for i := 0; i < impl.LoopThreshold; i++ {
		decision, err := g.Ingest(autoMessage(fmt.Sprintf("m-%d", i), "T-1", "s1@example.com"))
		if err != nil {
			t.Fatalf("ingest auto reply %d: %v", i, err)
		}
		if decision.Terminated {
			t.Fatalf("single sender terminated at hop %d", i+1)
		}
	}
	if state, _ := g.ThreadState("T-1"); state != impl.ThreadSuppressed {
		t.Fatalf("thread state = %q, want %q", state, impl.ThreadSuppressed)
	}
	if autoCount, loopCount, _ := g.ThreadCounts("T-1"); autoCount != 3 || loopCount != 3 {
		t.Fatalf("thread counts = (%d,%d), want (3,3)", autoCount, loopCount)
	}
}

func TestBothSidesReachThresholdTerminates(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-9", "s1@example.com")); err != nil {
		t.Fatalf("ingest first auto reply: %v", err)
	}
	if _, err := g.Ingest(autoMessage("m-2", "T-9", "s2@example.com")); err != nil {
		t.Fatalf("ingest second auto reply: %v", err)
	}
	decision, err := g.Ingest(autoMessage("m-3", "T-9", "s1@example.com"))
	if err != nil {
		t.Fatalf("ingest third auto reply: %v", err)
	}
	if !decision.Terminated || decision.Delivered {
		t.Fatalf("threshold decision = %#v, want terminated and not delivered", decision)
	}
	if state, _ := g.ThreadState("T-9"); state != impl.ThreadTerminated {
		t.Fatalf("thread state at threshold = %q, want %q", state, impl.ThreadTerminated)
	}
	audit, err := g.Audit("T-9")
	if err != nil {
		t.Fatalf("audit thread: %v", err)
	}
	found := false
	for _, record := range audit {
		if record.Action == "terminate" && record.MessageID == "m-3" {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit records = %#v, want termination record for m-3", audit)
	}
}

func TestTerminatedThreadRejectsInbound(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-8", "s1@example.com")); err != nil {
		t.Fatalf("ingest first auto reply: %v", err)
	}
	if _, err := g.Ingest(autoMessage("m-2", "T-8", "s2@example.com")); err != nil {
		t.Fatalf("ingest second auto reply: %v", err)
	}
	if _, err := g.Ingest(autoMessage("m-3", "T-8", "s1@example.com")); err != nil {
		t.Fatalf("ingest third auto reply: %v", err)
	}
	if _, err := g.Ingest(humanMessage("m-4", "T-8", "agent@example.com", "Re: away")); !errors.Is(err, impl.ErrThreadTerminated) {
		t.Fatalf("human inbound on terminated thread error = %v, want ErrThreadTerminated", err)
	}
	if _, err := g.Ingest(autoMessage("m-5", "T-8", "s1@example.com")); !errors.Is(err, impl.ErrThreadTerminated) {
		t.Fatalf("auto inbound on terminated thread error = %v, want ErrThreadTerminated", err)
	}
	if autoCount, loopCount, _ := g.ThreadCounts("T-8"); autoCount != 3 || loopCount != 3 {
		t.Fatalf("counts after rejected inbound = (%d,%d), want (3,3)", autoCount, loopCount)
	}
}

func TestManualTerminateRecordsAudit(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-7", "s1@example.com")); err != nil {
		t.Fatalf("ingest auto reply: %v", err)
	}
	if err := g.Terminate("T-7", "manual review"); err != nil {
		t.Fatalf("manual terminate: %v", err)
	}
	if state, _ := g.ThreadState("T-7"); state != impl.ThreadTerminated {
		t.Fatalf("thread state after manual terminate = %q, want %q", state, impl.ThreadTerminated)
	}
	audit, err := g.Audit("T-7")
	if err != nil {
		t.Fatalf("audit thread: %v", err)
	}
	found := false
	for _, record := range audit {
		if record.Action == "terminate" && record.Reason == "manual review" {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit records = %#v, want manual termination with reason", audit)
	}
}

func TestSuppressionAuditRecorded(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-6", "s1@example.com")); err != nil {
		t.Fatalf("ingest first auto reply: %v", err)
	}
	if _, err := g.Ingest(autoMessage("m-2", "T-6", "s1@example.com")); err != nil {
		t.Fatalf("ingest second auto reply: %v", err)
	}
	audit, err := g.Audit("T-6")
	if err != nil {
		t.Fatalf("audit thread: %v", err)
	}
	found := false
	for _, record := range audit {
		if record.Action == "suppress" && record.MessageID == "m-2" {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit records = %#v, want suppression record for m-2", audit)
	}
}

func TestUnknownThreadQueryFails(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.ThreadState("missing"); !errors.Is(err, impl.ErrUnknownThread) {
		t.Fatalf("unknown thread state error = %v, want ErrUnknownThread", err)
	}
	if _, _, err := g.ThreadCounts("missing"); !errors.Is(err, impl.ErrUnknownThread) {
		t.Fatalf("unknown thread counts error = %v, want ErrUnknownThread", err)
	}
}

func TestDuplicateMessageIDIdempotent(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	msg := autoMessage("m-1", "T-5", "s1@example.com")
	first, err := g.Ingest(msg)
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	second, err := g.Ingest(msg)
	if err != nil {
		t.Fatalf("duplicate ingest: %v", err)
	}
	if first != second {
		t.Fatalf("duplicate decisions differ: %#v vs %#v", first, second)
	}
	if autoCount, loopCount, _ := g.ThreadCounts("T-5"); autoCount != 1 || loopCount != 1 {
		t.Fatalf("counts after duplicate = (%d,%d), want (1,1)", autoCount, loopCount)
	}
}

func TestSnapshotRestorePreservesThread(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	if _, err := g.Ingest(autoMessage("m-1", "T-4", "s1@example.com")); err != nil {
		t.Fatalf("ingest first auto reply: %v", err)
	}
	if _, err := g.Ingest(autoMessage("m-2", "T-4", "s1@example.com")); err != nil {
		t.Fatalf("ingest second auto reply: %v", err)
	}
	snap := g.Snapshot()

	if _, err := g.Ingest(autoMessage("m-3", "T-4", "s2@example.com")); err != nil {
		t.Fatalf("ingest third auto reply: %v", err)
	}
	if err := g.Restore(snap); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if state, _ := g.ThreadState("T-4"); state != impl.ThreadSuppressed {
		t.Fatalf("thread state after restore = %q, want %q", state, impl.ThreadSuppressed)
	}
	if autoCount, loopCount, _ := g.ThreadCounts("T-4"); autoCount != 2 || loopCount != 2 {
		t.Fatalf("counts after restore = (%d,%d), want (2,2)", autoCount, loopCount)
	}
	if _, err := g.Ingest(autoMessage("m-3", "T-4", "s2@example.com")); err != nil {
		t.Fatalf("ingest after restore: %v", err)
	}
	if state, _ := g.ThreadState("T-4"); state != impl.ThreadTerminated {
		t.Fatalf("thread state after post-restore hop = %q, want %q", state, impl.ThreadTerminated)
	}
}

func TestConcurrentAutoSingleDelivery(t *testing.T) {
	g := impl.NewMessagingAutoreplyLoopGuard()
	const workers = 32
	decisions := make(chan impl.Decision, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(i int) {
			defer wg.Done()
			decision, err := g.Ingest(autoMessage(fmt.Sprintf("m-%02d", i), "T-3", "s1@example.com"))
			if err != nil {
				errs <- err
				return
			}
			decisions <- decision
		}(i)
	}
	wg.Wait()
	close(decisions)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent ingest: %v", err)
	}
	delivered := 0
	for decision := range decisions {
		if decision.Delivered {
			delivered++
		}
	}
	if delivered != 1 {
		t.Fatalf("delivered auto replies = %d, want 1", delivered)
	}
	autoCount, loopCount, err := g.ThreadCounts("T-3")
	if err != nil {
		t.Fatalf("thread counts: %v", err)
	}
	if autoCount != workers || loopCount != workers {
		t.Fatalf("thread counts = (%d,%d), want (%d,%d)", autoCount, loopCount, workers, workers)
	}
}
