package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-02"
)

func supportTiers() []impl.TierSpec {
	return []impl.TierSpec{
		{Level: 1, Owner: "frontline", ConfirmWindow: 10 * time.Minute},
		{Level: 2, Owner: "teamlead", ConfirmWindow: 15 * time.Minute},
		{Level: 3, Owner: "director", ConfirmWindow: 20 * time.Minute},
	}
}

func startedSupportChain(t *testing.T) *impl.SupportEscalationChain {
	t.Helper()
	chain, err := impl.NewSupportEscalationChain(supportTiers())
	if err != nil {
		t.Fatalf("NewSupportEscalationChain failed: %v", err)
	}
	if _, err := chain.Start("chain-1", "ticket-1", time.Unix(1000, 0)); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	return chain
}

func confirmedSupportTier(t *testing.T, chain *impl.SupportEscalationChain, level int, requestedAt, confirmedAt time.Time) {
	t.Helper()
	if _, err := chain.RequestHandoff("chain-1", level, "receiver", requestedAt); err != nil {
		t.Fatalf("RequestHandoff(level %d) failed: %v", level, err)
	}
	if _, err := chain.ConfirmHandoff("chain-1", level, "receiver", confirmedAt); err != nil {
		t.Fatalf("ConfirmHandoff(level %d) failed: %v", level, err)
	}
}

func TestStartOpensChainAtFirstTier(t *testing.T) {
	chain, err := impl.NewSupportEscalationChain(supportTiers())
	if err != nil {
		t.Fatalf("NewSupportEscalationChain failed: %v", err)
	}
	snapshot, err := chain.Start("chain-1", "ticket-1", time.Unix(1000, 0))
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if snapshot.State != impl.ChainStatePendingHandoff {
		t.Fatalf("state = %q, want pending_handoff", snapshot.State)
	}
	if snapshot.CurrentLevel != 1 {
		t.Fatalf("current level = %d, want 1", snapshot.CurrentLevel)
	}
	if snapshot.TicketID != "ticket-1" {
		t.Fatalf("ticket = %q, want ticket-1", snapshot.TicketID)
	}
	if len(snapshot.Tiers) != 3 {
		t.Fatalf("tier count = %d, want 3", len(snapshot.Tiers))
	}
	if snapshot.Tiers[0].State != impl.TierStateActive || snapshot.Tiers[1].State != impl.TierStateInactive {
		t.Fatalf("tier states = %q/%q, want active/inactive", snapshot.Tiers[0].State, snapshot.Tiers[1].State)
	}
}

func TestRequestHandoffCreatesPendingCredential(t *testing.T) {
	chain := startedSupportChain(t)
	handoff, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0))
	if err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	if handoff.State != impl.HandoffStatePending {
		t.Fatalf("handoff state = %q, want pending", handoff.State)
	}
	if handoff.Level != 1 || handoff.Receiver != "alice" {
		t.Fatalf("handoff = level %d receiver %q, want level 1 receiver alice", handoff.Level, handoff.Receiver)
	}
	wantDeadline := time.Unix(1010, 0).Add(10 * time.Minute)
	if !handoff.Deadline.Equal(wantDeadline) {
		t.Fatalf("deadline = %v, want %v", handoff.Deadline, wantDeadline)
	}
	if got := len(chain.Handoffs("chain-1")); got != 1 {
		t.Fatalf("handoff records = %d, want 1", got)
	}
}

func TestConfirmHandoffWithinWindow(t *testing.T) {
	chain := startedSupportChain(t)
	if _, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0)); err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	handoff, err := chain.ConfirmHandoff("chain-1", 1, "alice", time.Unix(1020, 0))
	if err != nil {
		t.Fatalf("ConfirmHandoff failed: %v", err)
	}
	if handoff.State != impl.HandoffStateConfirmed || !handoff.Accepted {
		t.Fatalf("handoff = %q accepted=%v, want confirmed and accepted", handoff.State, handoff.Accepted)
	}
	if !handoff.ConfirmedAt.Equal(time.Unix(1020, 0)) {
		t.Fatalf("confirmed at %v, want %v", handoff.ConfirmedAt, time.Unix(1020, 0))
	}
	snapshot, ok := chain.Chain("chain-1")
	if !ok {
		t.Fatal("chain not found after confirmation")
	}
	if snapshot.State != impl.ChainStateProcessing {
		t.Fatalf("chain state = %q, want processing", snapshot.State)
	}
	if snapshot.Tiers[0].State != impl.TierStateHandedOver {
		t.Fatalf("tier 1 state = %q, want handed_over", snapshot.Tiers[0].State)
	}
}

func TestTimeoutRecordsUnacceptedAndJumpsOneTier(t *testing.T) {
	chain := startedSupportChain(t)
	if _, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0)); err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	snapshot, err := chain.Timeout("chain-1", 1, time.Unix(1021, 0))
	if err != nil {
		t.Fatalf("Timeout failed: %v", err)
	}
	if snapshot.CurrentLevel != 2 {
		t.Fatalf("current level = %d, want 2", snapshot.CurrentLevel)
	}
	if snapshot.State != impl.ChainStateEscalated {
		t.Fatalf("chain state = %q, want escalated", snapshot.State)
	}
	if snapshot.Tiers[1].State != impl.TierStateActive {
		t.Fatalf("tier 2 state = %q, want active", snapshot.Tiers[1].State)
	}
	handoffs := chain.Handoffs("chain-1")
	if len(handoffs) != 1 {
		t.Fatalf("handoff records = %d, want 1", len(handoffs))
	}
	if handoffs[0].State != impl.HandoffStateTimedOut || handoffs[0].Accepted {
		t.Fatalf("handoff = %q accepted=%v, want timed_out and not accepted", handoffs[0].State, handoffs[0].Accepted)
	}
}

func TestTimeoutBeforeDeadlineRejected(t *testing.T) {
	chain := startedSupportChain(t)
	if _, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0)); err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	if _, err := chain.Timeout("chain-1", 1, time.Unix(1019, 0)); !errors.Is(err, impl.ErrTimeoutEarly) {
		t.Fatalf("Timeout error = %v, want ErrTimeoutEarly", err)
	}
}

func TestLateConfirmAfterJumpDoesNotChangeState(t *testing.T) {
	chain := startedSupportChain(t)
	if _, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0)); err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	if _, err := chain.Timeout("chain-1", 1, time.Unix(1021, 0)); err != nil {
		t.Fatalf("Timeout failed: %v", err)
	}
	before, ok := chain.Chain("chain-1")
	if !ok {
		t.Fatal("chain not found before late confirm")
	}
	handoff, err := chain.ConfirmHandoff("chain-1", 1, "alice", time.Unix(1030, 0))
	if !errors.Is(err, impl.ErrHandoffExpired) {
		t.Fatalf("late ConfirmHandoff error = %v, want ErrHandoffExpired", err)
	}
	if handoff.State != impl.HandoffStateTimedOut {
		t.Fatalf("late handoff state = %q, want timed_out", handoff.State)
	}
	after, ok := chain.Chain("chain-1")
	if !ok {
		t.Fatal("chain not found after late confirm")
	}
	if after.CurrentLevel != before.CurrentLevel || after.State != before.State {
		t.Fatalf("chain changed from level %d/%q to level %d/%q", before.CurrentLevel, before.State, after.CurrentLevel, after.State)
	}
}

func TestEscalateAfterConfirmation(t *testing.T) {
	chain := startedSupportChain(t)
	if _, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0)); err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	if _, err := chain.ConfirmHandoff("chain-1", 1, "alice", time.Unix(1020, 0)); err != nil {
		t.Fatalf("ConfirmHandoff failed: %v", err)
	}
	snapshot, err := chain.Escalate("chain-1", "customer requests supervisor", time.Unix(1030, 0))
	if err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	if snapshot.CurrentLevel != 2 || snapshot.State != impl.ChainStateEscalated {
		t.Fatalf("snapshot = level %d/%q, want level 2/escalated", snapshot.CurrentLevel, snapshot.State)
	}
	events := chain.Events("chain-1")
	if len(events) == 0 {
		t.Fatal("no chain events recorded")
	}
	last := events[len(events)-1]
	if last.Kind != "escalate" || last.FromLevel != 1 || last.ToLevel != 2 {
		t.Fatalf("last event = %+v, want escalate 1->2", last)
	}
	if last.Reason != "customer requests supervisor" {
		t.Fatalf("last event reason = %q", last.Reason)
	}
}

func TestEscalateWithoutConfirmationRejected(t *testing.T) {
	chain := startedSupportChain(t)
	if _, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0)); err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	if _, err := chain.Escalate("chain-1", "too early", time.Unix(1015, 0)); !errors.Is(err, impl.ErrHandoffNotConfirmed) {
		t.Fatalf("Escalate error = %v, want ErrHandoffNotConfirmed", err)
	}
}

func TestFallbackToConfirmedTier(t *testing.T) {
	chain := startedSupportChain(t)
	confirmedSupportTier(t, chain, 1, time.Unix(1010, 0), time.Unix(1020, 0))
	if _, err := chain.Escalate("chain-1", "needs lead", time.Unix(1030, 0)); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	confirmedSupportTier(t, chain, 2, time.Unix(1040, 0), time.Unix(1050, 0))
	snapshot, err := chain.Fallback("chain-1", 1, time.Unix(1100, 0))
	if err != nil {
		t.Fatalf("Fallback failed: %v", err)
	}
	if snapshot.CurrentLevel != 1 {
		t.Fatalf("current level = %d, want 1", snapshot.CurrentLevel)
	}
	if snapshot.State != impl.ChainStateFallenBack {
		t.Fatalf("chain state = %q, want fallen_back", snapshot.State)
	}
	if !snapshot.FallbackUsed {
		t.Fatal("fallback flag not set")
	}
}

func TestFallbackOnlyOnce(t *testing.T) {
	chain := startedSupportChain(t)
	confirmedSupportTier(t, chain, 1, time.Unix(1010, 0), time.Unix(1020, 0))
	if _, err := chain.Escalate("chain-1", "needs lead", time.Unix(1030, 0)); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	confirmedSupportTier(t, chain, 2, time.Unix(1040, 0), time.Unix(1050, 0))
	if _, err := chain.Fallback("chain-1", 1, time.Unix(1100, 0)); err != nil {
		t.Fatalf("first Fallback failed: %v", err)
	}
	if _, err := chain.Fallback("chain-1", 1, time.Unix(1110, 0)); !errors.Is(err, impl.ErrFallbackUsed) {
		t.Fatalf("second Fallback error = %v, want ErrFallbackUsed", err)
	}
}

func TestFallbackRequiresValidCredential(t *testing.T) {
	chain := startedSupportChain(t)
	if _, err := chain.RequestHandoff("chain-1", 1, "alice", time.Unix(1010, 0)); err != nil {
		t.Fatalf("RequestHandoff failed: %v", err)
	}
	if _, err := chain.Timeout("chain-1", 1, time.Unix(1021, 0)); err != nil {
		t.Fatalf("Timeout failed: %v", err)
	}
	confirmedSupportTier(t, chain, 2, time.Unix(1040, 0), time.Unix(1050, 0))
	if _, err := chain.Escalate("chain-1", "needs director", time.Unix(1060, 0)); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	if _, err := chain.Fallback("chain-1", 1, time.Unix(1100, 0)); !errors.Is(err, impl.ErrFallbackNoCredential) {
		t.Fatalf("Fallback error = %v, want ErrFallbackNoCredential", err)
	}
}

func TestFallbackTargetMustBeLower(t *testing.T) {
	chain := startedSupportChain(t)
	confirmedSupportTier(t, chain, 1, time.Unix(1010, 0), time.Unix(1020, 0))
	if _, err := chain.Escalate("chain-1", "needs lead", time.Unix(1030, 0)); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	confirmedSupportTier(t, chain, 2, time.Unix(1040, 0), time.Unix(1050, 0))
	if _, err := chain.Fallback("chain-1", 3, time.Unix(1100, 0)); !errors.Is(err, impl.ErrTierOrder) {
		t.Fatalf("Fallback error = %v, want ErrTierOrder", err)
	}
}

func TestHandoffHistoryRetainedAfterFallback(t *testing.T) {
	chain := startedSupportChain(t)
	confirmedSupportTier(t, chain, 1, time.Unix(1010, 0), time.Unix(1020, 0))
	if _, err := chain.Escalate("chain-1", "needs lead", time.Unix(1030, 0)); err != nil {
		t.Fatalf("Escalate failed: %v", err)
	}
	confirmedSupportTier(t, chain, 2, time.Unix(1040, 0), time.Unix(1050, 0))
	if _, err := chain.Fallback("chain-1", 1, time.Unix(1100, 0)); err != nil {
		t.Fatalf("Fallback failed: %v", err)
	}
	handoffs := chain.Handoffs("chain-1")
	if len(handoffs) != 2 {
		t.Fatalf("handoff records = %d, want 2", len(handoffs))
	}
	for _, handoff := range handoffs {
		if handoff.State != impl.HandoffStateConfirmed {
			t.Fatalf("handoff at level %d state = %q, want confirmed", handoff.Level, handoff.State)
		}
	}
	snapshot, ok := chain.Chain("chain-1")
	if !ok {
		t.Fatal("chain not found")
	}
	if snapshot.Tiers[1].State != impl.TierStateHandedOver {
		t.Fatalf("tier 2 state = %q, want handed_over", snapshot.Tiers[1].State)
	}
}

func TestConstructorRejectsTooManyTiers(t *testing.T) {
	tiers := make([]impl.TierSpec, 7)
	for i := range tiers {
		tiers[i] = impl.TierSpec{Level: i + 1, Owner: "owner", ConfirmWindow: time.Minute}
	}
	if _, err := impl.NewSupportEscalationChain(tiers); !errors.Is(err, impl.ErrTierLimit) {
		t.Fatalf("NewSupportEscalationChain error = %v, want ErrTierLimit", err)
	}
}

func TestClosedChainRejectsEscalation(t *testing.T) {
	chain := startedSupportChain(t)
	if err := chain.Close("chain-1", time.Unix(1200, 0)); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	snapshot, ok := chain.Chain("chain-1")
	if !ok {
		t.Fatal("closed chain not found")
	}
	if snapshot.State != impl.ChainStateClosed {
		t.Fatalf("chain state = %q, want closed", snapshot.State)
	}
	if _, err := chain.Escalate("chain-1", "too late", time.Unix(1210, 0)); !errors.Is(err, impl.ErrChainClosed) {
		t.Fatalf("Escalate error = %v, want ErrChainClosed", err)
	}
}
