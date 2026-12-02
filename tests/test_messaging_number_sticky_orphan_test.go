package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-messaging-07"
)

var msgNow = time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)

func newMsgModule(t *testing.T, numbers ...string) *impl.MessagingNumberStickyOrphan {
	t.Helper()
	m := impl.NewMessagingNumberStickyOrphan()
	for _, numberID := range numbers {
		if err := m.RegisterNumber(numberID); err != nil {
			t.Fatalf("RegisterNumber(%s) failed: %v", numberID, err)
		}
	}
	return m
}

func sendMsg(t *testing.T, m *impl.MessagingNumberStickyOrphan, sessionID, signature string, at time.Time) string {
	t.Helper()
	numberID, err := m.Send(sessionID, signature, at)
	if err != nil {
		t.Fatalf("Send(%s) failed: %v", sessionID, err)
	}
	if numberID == "" {
		t.Fatalf("Send(%s) returned an empty number", sessionID)
	}
	return numberID
}

func receiveReply(t *testing.T, m *impl.MessagingNumberStickyOrphan, replyID, toNumber, signature string, at time.Time) impl.ReplyOutcome {
	t.Helper()
	outcome, err := m.ReceiveReply(replyID, toNumber, "13800000000", signature, at)
	if err != nil {
		t.Fatalf("ReceiveReply(%s) failed: %v", replyID, err)
	}
	return outcome
}

func TestStickyBindingPerSession(t *testing.T) {
	m := newMsgModule(t, "num-1", "num-2")
	first := sendMsg(t, m, "session-a", "sig-a", msgNow)
	second := sendMsg(t, m, "session-a", "sig-a", msgNow.Add(time.Minute))
	if first != second {
		t.Fatalf("sticky send changed number from %q to %q", first, second)
	}
	binding, ok := m.BindingOf("session-a")
	if !ok {
		t.Fatal("BindingOf(session-a) not found")
	}
	if binding.State != impl.BindingStateActive || binding.NumberID != first || binding.Signature != "sig-a" {
		t.Fatalf("binding = %+v, want active on %s with sig-a", binding, first)
	}
	number, ok := m.NumberState(first)
	if !ok || number.Status != impl.NumberStatusBound || number.BoundSession != "session-a" {
		t.Fatalf("bound number = %+v ok=%v, want bound to session-a", number, ok)
	}
	other, ok := m.NumberState("num-2")
	if !ok || other.Status != impl.NumberStatusAvailable {
		t.Fatalf("second number = %+v ok=%v, want still available", other, ok)
	}
}

func TestConcurrentSendBindsOneNumber(t *testing.T) {
	m := newMsgModule(t, "num-1", "num-2", "num-3")

	const workers = 16
	results := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(index int) {
			defer wg.Done()
			results[index], errs[index] = m.Send("session-a", "sig-a", msgNow)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent Send[%d] failed: %v", i, err)
		}
	}
	for i := 1; i < workers; i++ {
		if results[i] != results[0] {
			t.Fatalf("concurrent Send[%d] = %q, want sticky %q", i, results[i], results[0])
		}
	}
	binding, ok := m.BindingOf("session-a")
	if !ok || binding.State != impl.BindingStateActive {
		t.Fatalf("binding after concurrent sends = %+v ok=%v, want one active binding", binding, ok)
	}
}

func TestPoolExhaustedRejectsNewBinding(t *testing.T) {
	m := newMsgModule(t, "num-1")
	sendMsg(t, m, "session-a", "sig-a", msgNow)

	if _, err := m.Send("session-b", "sig-b", msgNow); !errors.Is(err, impl.ErrPoolExhausted) {
		t.Fatalf("pool exhausted error = %v, want ErrPoolExhausted", err)
	}
	if _, ok := m.BindingOf("session-b"); ok {
		t.Fatal("session-b got a binding from an exhausted pool")
	}
}

func TestDisabledNumberIsNotBound(t *testing.T) {
	m := newMsgModule(t, "num-1")
	if err := m.DisableNumber("num-1"); err != nil {
		t.Fatalf("DisableNumber failed: %v", err)
	}
	if _, err := m.Send("session-a", "sig-a", msgNow); !errors.Is(err, impl.ErrPoolExhausted) {
		t.Fatalf("send with disabled pool error = %v, want ErrPoolExhausted", err)
	}
	if number, ok := m.NumberState("num-1"); !ok || number.Status != impl.NumberStatusDisabled {
		t.Fatalf("disabled number = %+v ok=%v, want disabled", number, ok)
	}
}

func TestDisableKeepsHistoryAggregation(t *testing.T) {
	m := newMsgModule(t, "num-1")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)
	if err := m.DisableNumber(numberID); err != nil {
		t.Fatalf("DisableNumber failed: %v", err)
	}
	if _, err := m.Send("session-a", "sig-a", msgNow.Add(time.Minute)); !errors.Is(err, impl.ErrNumberDisabled) {
		t.Fatalf("send on disabled bound number error = %v, want ErrNumberDisabled", err)
	}

	outcome := receiveReply(t, m, "reply-1", numberID, "sig-a", msgNow.Add(time.Hour))
	if !outcome.Matched || outcome.SessionID != "session-a" || outcome.Status != impl.ReplyStatusAggregated {
		t.Fatalf("reply after disable = %+v, want aggregated to session-a", outcome)
	}
	if binding, ok := m.BindingOf("session-a"); !ok || binding.State != impl.BindingStateActive {
		t.Fatalf("binding after disable = %+v ok=%v, want still active", binding, ok)
	}
}

func TestActiveReplyAggregates(t *testing.T) {
	m := newMsgModule(t, "num-1")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)

	outcome := receiveReply(t, m, "reply-1", numberID, "sig-a", msgNow.Add(time.Hour))
	if !outcome.Matched || outcome.SessionID != "session-a" || outcome.Status != impl.ReplyStatusAggregated {
		t.Fatalf("active reply outcome = %+v, want aggregated to session-a", outcome)
	}
	reply, ok := m.ReplyState("reply-1")
	if !ok || reply.SessionID != "session-a" || reply.Status != impl.ReplyStatusAggregated || reply.ToNumber != numberID {
		t.Fatalf("stored reply = %+v ok=%v, want aggregated on %s", reply, ok, numberID)
	}
}

func TestHistoricalReplyAfterSessionEndAggregates(t *testing.T) {
	m := newMsgModule(t, "num-1")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)
	if err := m.EndSession("session-a", msgNow.Add(time.Hour)); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}

	outcome := receiveReply(t, m, "reply-1", numberID, "sig-a", msgNow.Add(2*time.Hour))
	if !outcome.Matched || outcome.SessionID != "session-a" || outcome.Status != impl.ReplyStatusAggregated {
		t.Fatalf("historical reply outcome = %+v, want aggregated to the original session", outcome)
	}
}

func TestReplyOutsideWindowBecomesOrphan(t *testing.T) {
	m := newMsgModule(t, "num-1")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)
	if err := m.EndSession("session-a", msgNow.Add(time.Hour)); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}

	outcome := receiveReply(t, m, "reply-1", numberID, "sig-a", msgNow.Add(time.Hour).Add(impl.ReplyWindow+time.Hour))
	if outcome.Matched || outcome.SessionID != "" || outcome.Status != impl.ReplyStatusOrphan {
		t.Fatalf("late reply outcome = %+v, want orphan without a session", outcome)
	}
	orphans := m.Orphans()
	if len(orphans) != 1 || orphans[0] != "reply-1" {
		t.Fatalf("Orphans = %v, want [reply-1]", orphans)
	}
}

func TestSignatureMismatchBecomesOrphan(t *testing.T) {
	m := newMsgModule(t, "num-1")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)
	if err := m.EndSession("session-a", msgNow.Add(time.Hour)); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}

	outcome := receiveReply(t, m, "reply-1", numberID, "sig-other", msgNow.Add(2*time.Hour))
	if outcome.Matched || outcome.SessionID != "" || outcome.Status != impl.ReplyStatusOrphan {
		t.Fatalf("signature mismatch outcome = %+v, want orphan", outcome)
	}
}

func TestOrphanIsNotAutoAssigned(t *testing.T) {
	m := newMsgModule(t, "num-1")
	outcome := receiveReply(t, m, "reply-1", "num-1", "sig-a", msgNow)
	if outcome.Matched || outcome.SessionID != "" || outcome.Status != impl.ReplyStatusOrphan {
		t.Fatalf("unbound reply outcome = %+v, want orphan", outcome)
	}
	if _, err := m.MatchOrphan("reply-1", msgNow.Add(time.Hour)); !errors.Is(err, impl.ErrOrphanNoMatch) {
		t.Fatalf("MatchOrphan error = %v, want ErrOrphanNoMatch", err)
	}
	reply, ok := m.ReplyState("reply-1")
	if !ok || reply.Status != impl.ReplyStatusOrphan || reply.SessionID != "" {
		t.Fatalf("orphan after failed match = %+v ok=%v, want still orphan without session", reply, ok)
	}
	if orphans := m.Orphans(); len(orphans) != 1 || orphans[0] != "reply-1" {
		t.Fatalf("Orphans = %v, want [reply-1]", orphans)
	}
}

func TestClaimOrphanToSession(t *testing.T) {
	m := newMsgModule(t, "num-1", "num-2")
	sendMsg(t, m, "session-a", "sig-a", msgNow)
	sendMsg(t, m, "session-b", "sig-b", msgNow)
	receiveReply(t, m, "reply-1", "num-2", "sig-x", msgNow) // num-2 is bound, so this orphans on signature
	_, err := m.MatchOrphan("reply-1", msgNow)
	if !errors.Is(err, impl.ErrOrphanNoMatch) {
		t.Fatalf("MatchOrphan error = %v, want ErrOrphanNoMatch", err)
	}

	claimed, err := m.ClaimOrphan("reply-1", "session-b", "agent-li", msgNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("ClaimOrphan failed: %v", err)
	}
	if claimed.SessionID != "session-b" || claimed.Status != impl.ReplyStatusClaimed || claimed.ClaimedBy != "agent-li" {
		t.Fatalf("claimed reply = %+v, want session-b claimed by agent-li", claimed)
	}
	if orphans := m.Orphans(); len(orphans) != 0 {
		t.Fatalf("Orphans after claim = %v, want empty", orphans)
	}
	if _, err := m.ClaimOrphan("reply-1", "session-a", "agent-li", msgNow.Add(2*time.Hour)); !errors.Is(err, impl.ErrReplyNotOrphan) {
		t.Fatalf("second claim error = %v, want ErrReplyNotOrphan", err)
	}
}

func TestCloseOrphan(t *testing.T) {
	m := newMsgModule(t, "num-1")
	receiveReply(t, m, "reply-1", "num-1", "sig-a", msgNow)

	closeAt := msgNow.Add(8 * 24 * time.Hour)
	if err := m.CloseOrphan("reply-1", "no matching session", closeAt); err != nil {
		t.Fatalf("CloseOrphan failed: %v", err)
	}
	reply, ok := m.ReplyState("reply-1")
	if !ok || reply.Status != impl.ReplyStatusClosed {
		t.Fatalf("closed reply = %+v ok=%v, want closed", reply, ok)
	}
	if err := m.CloseOrphan("reply-1", "again", closeAt.Add(time.Hour)); !errors.Is(err, impl.ErrReplyClosed) {
		t.Fatalf("second CloseOrphan error = %v, want ErrReplyClosed", err)
	}
	if orphans := m.Orphans(); len(orphans) != 0 {
		t.Fatalf("Orphans after close = %v, want empty", orphans)
	}
}

func TestEndSessionEndsBindingAndReleasesNumber(t *testing.T) {
	m := newMsgModule(t, "num-1")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)
	endAt := msgNow.Add(time.Hour)
	if err := m.EndSession("session-a", endAt); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}
	binding, ok := m.BindingOf("session-a")
	if !ok || binding.State != impl.BindingStateEnded || !binding.EndedAt.Equal(endAt) {
		t.Fatalf("ended binding = %+v ok=%v, want ended at %v", binding, ok, endAt)
	}
	number, ok := m.NumberState(numberID)
	if !ok || number.Status != impl.NumberStatusReleased {
		t.Fatalf("number after session end = %+v ok=%v, want released", number, ok)
	}
	if _, err := m.Send("session-a", "sig-a", endAt.Add(time.Minute)); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("send after session end error = %v, want ErrSessionClosed", err)
	}
}

func TestReleasedNumberNeedsApprovalBeforeReuse(t *testing.T) {
	m := newMsgModule(t, "num-1")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)
	if err := m.EndSession("session-a", msgNow.Add(time.Hour)); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}

	if _, err := m.Send("session-b", "sig-b", msgNow.Add(2*time.Hour)); !errors.Is(err, impl.ErrPoolExhausted) {
		t.Fatalf("send with released-only pool error = %v, want ErrPoolExhausted", err)
	}
	if err := m.ApproveReuse(numberID); err != nil {
		t.Fatalf("ApproveReuse failed: %v", err)
	}
	reused := sendMsg(t, m, "session-b", "sig-b", msgNow.Add(3*time.Hour))
	if reused != numberID {
		t.Fatalf("reused number = %q, want %q", reused, numberID)
	}
	binding, ok := m.BindingOf("session-b")
	if !ok || binding.State != impl.BindingStateActive || binding.NumberID != numberID {
		t.Fatalf("new binding = %+v ok=%v, want active on %s", binding, ok, numberID)
	}
}

func TestSnapshotRestoreKeepsBindingsAndReplies(t *testing.T) {
	m := newMsgModule(t, "num-1", "num-2")
	numberID := sendMsg(t, m, "session-a", "sig-a", msgNow)
	receiveReply(t, m, "reply-1", numberID, "sig-a", msgNow.Add(time.Hour))
	if err := m.EndSession("session-a", msgNow.Add(2*time.Hour)); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}
	receiveReply(t, m, "reply-2", numberID, "sig-a", msgNow.Add(3*time.Hour))
	receiveReply(t, m, "reply-3", "num-2", "sig-x", msgNow.Add(3*time.Hour))

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewMessagingNumberStickyOrphan()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	binding, ok := restored.BindingOf("session-a")
	if !ok || binding.State != impl.BindingStateEnded || binding.NumberID != numberID {
		t.Fatalf("restored binding = %+v ok=%v, want ended on %s", binding, ok, numberID)
	}
	number, ok := restored.NumberState(numberID)
	if !ok || number.Status != impl.NumberStatusReleased {
		t.Fatalf("restored number = %+v ok=%v, want released", number, ok)
	}
	first, ok := restored.ReplyState("reply-1")
	if !ok || first.Status != impl.ReplyStatusAggregated || first.SessionID != "session-a" {
		t.Fatalf("restored first reply = %+v ok=%v, want aggregated", first, ok)
	}
	second, ok := restored.ReplyState("reply-2")
	if !ok || second.Status != impl.ReplyStatusAggregated || second.SessionID != "session-a" {
		t.Fatalf("restored second reply = %+v ok=%v, want historical aggregation", second, ok)
	}
	orphan, ok := restored.ReplyState("reply-3")
	if !ok || orphan.Status != impl.ReplyStatusOrphan {
		t.Fatalf("restored orphan = %+v ok=%v, want orphan", orphan, ok)
	}
}
