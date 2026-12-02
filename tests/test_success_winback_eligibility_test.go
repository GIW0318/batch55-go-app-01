package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-10"
)

var winbackBase = time.Date(2026, 8, 3, 9, 0, 0, 0, time.UTC)

func newWinbackDesk(t *testing.T) *impl.SuccessWinbackEligibility {
	t.Helper()
	return impl.NewSuccessWinbackEligibility(impl.WinbackConfig{CoolingDays: 90})
}

func snapshotTerms() impl.ContractTerms {
	return impl.ContractTerms{
		Segment:         "enterprise",
		MonthlyPrice:    1000,
		TermMonths:      12,
		DiscountPercent: 10,
		PolicyVersion:   3,
	}
}

func mustMarkChurn(t *testing.T, s *impl.SuccessWinbackEligibility, customerID string) impl.ChurnCycle {
	t.Helper()
	terms := snapshotTerms()
	cycle, err := s.MarkChurn(customerID, &terms)
	if err != nil {
		t.Fatalf("MarkChurn(%q) error: %v", customerID, err)
	}
	return cycle
}

func TestMarkChurnFreezesSnapshot(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	if cycle.State != impl.CycleStateCooling {
		t.Fatalf("new cycle state = %q, want %q", cycle.State, impl.CycleStateCooling)
	}
	if cycle.Snapshot.State != impl.SnapshotStateFrozen {
		t.Fatalf("snapshot state = %q, want %q", cycle.Snapshot.State, impl.SnapshotStateFrozen)
	}
	if cycle.Snapshot.Terms != snapshotTerms() {
		t.Fatalf("snapshot terms = %+v, want %+v", cycle.Snapshot.Terms, snapshotTerms())
	}
	if !cycle.Snapshot.CapturedAt.Equal(winbackBase) {
		t.Fatalf("snapshot captured at %v, want %v", cycle.Snapshot.CapturedAt, winbackBase)
	}
}

func TestDuplicateOpenCycleRejected(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	mustMarkChurn(t, s, "cust-1")
	terms := snapshotTerms()
	if _, err := s.MarkChurn("cust-1", &terms); !errors.Is(err, impl.ErrCycleOpen) {
		t.Fatalf("second MarkChurn error = %v, want %v", err, impl.ErrCycleOpen)
	}
}

func TestCheckCooldownBlocksBefore90Days(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	mustMarkChurn(t, s, "cust-1")
	e, err := s.CheckCooldown("cust-1")
	if err != nil {
		t.Fatalf("CheckCooldown error: %v", err)
	}
	if e.Eligible {
		t.Fatalf("eligibility before cooldown = %+v, want unavailable", e)
	}
	if !e.CooldownEndsAt.Equal(winbackBase.Add(90 * 24 * time.Hour)) {
		t.Fatalf("cooldown end = %v, want %v", e.CooldownEndsAt, winbackBase.Add(90*24*time.Hour))
	}
	if e.Reason != "cooldown" || e.SnapshotState != impl.SnapshotStateFrozen {
		t.Fatalf("eligibility detail = %+v, want cooldown reason and frozen snapshot", e)
	}
}

func TestCheckCooldownEligibleAtBoundary(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	s.SetNow(winbackBase.Add(90 * 24 * time.Hour))
	e, err := s.CheckCooldown("cust-1")
	if err != nil {
		t.Fatalf("CheckCooldown at boundary error: %v", err)
	}
	if !e.Eligible || e.Reason != "eligible" {
		t.Fatalf("eligibility at boundary = %+v, want eligible", e)
	}
	stored, ok := s.CycleState(cycle.CycleID)
	if !ok || stored.State != impl.CycleStateEligible {
		t.Fatalf("cycle at boundary = %+v ok=%v, want eligible", stored, ok)
	}
}

func TestQuoteBeforeCooldownRejected(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	if _, err := s.QuoteFromSnapshot(cycle.CycleID); !errors.Is(err, impl.ErrCooldownActive) {
		t.Fatalf("quote before cooldown error = %v, want %v", err, impl.ErrCooldownActive)
	}
}

func TestQuoteUsesSnapshotTerms(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	if _, err := s.PublishPolicy(impl.Policy{ID: "pol-5", Segment: "enterprise", Version: 5, MonthlyPrice: 800, TermMonths: 6, DiscountPercent: 25}); err != nil {
		t.Fatalf("PublishPolicy error: %v", err)
	}
	s.SetNow(winbackBase.Add(91 * 24 * time.Hour))
	quote, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("QuoteFromSnapshot error: %v", err)
	}
	if quote.Terms.MonthlyPrice != 1000 || quote.Terms.DiscountPercent != 10 || quote.Terms.PolicyVersion != 3 {
		t.Fatalf("quote terms = %+v, want snapshot price 1000 discount 10 policy 3", quote.Terms)
	}
	if quote.SnapshotState != impl.SnapshotStateFrozen || quote.State != impl.QuoteStateDraft {
		t.Fatalf("quote = %+v, want draft from frozen snapshot", quote)
	}
}

func TestAcceptCreatesContractAndClosesCycle(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	acceptAt := winbackBase.Add(91 * 24 * time.Hour)
	s.SetNow(acceptAt)
	quote, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("QuoteFromSnapshot error: %v", err)
	}
	result, err := s.AcceptWinback(quote.QuoteID)
	if err != nil {
		t.Fatalf("AcceptWinback error: %v", err)
	}
	if result.Cycle.State != impl.CycleStateWonBack || result.Cycle.ContractID == "" {
		t.Fatalf("cycle after winback = %+v, want won_back with contract", result.Cycle)
	}
	if !result.Cycle.ClosedAt.Equal(acceptAt) {
		t.Fatalf("cycle closed at %v, want %v", result.Cycle.ClosedAt, acceptAt)
	}
	if result.Quote.State != impl.QuoteStateAccepted {
		t.Fatalf("quote state = %q, want accepted", result.Quote.State)
	}
	if !result.Contract.EffectiveFrom.Equal(acceptAt) || result.Contract.Terms.MonthlyPrice != 1000 {
		t.Fatalf("new contract = %+v, want effective %v with snapshot price", result.Contract, acceptAt)
	}
	stored, ok := s.ContractFor(cycle.CycleID)
	if !ok || stored.ContractID != result.Contract.ContractID {
		t.Fatalf("stored contract = %+v ok=%v, want %q", stored, ok, result.Contract.ContractID)
	}
}

func TestAcceptSecondQuoteRejectedForSameCycle(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	s.SetNow(winbackBase.Add(91 * 24 * time.Hour))
	first, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("first QuoteFromSnapshot error: %v", err)
	}
	second, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("second QuoteFromSnapshot error: %v", err)
	}
	if _, err := s.AcceptWinback(first.QuoteID); err != nil {
		t.Fatalf("first AcceptWinback error: %v", err)
	}
	if _, err := s.AcceptWinback(second.QuoteID); !errors.Is(err, impl.ErrCycleClosed) {
		t.Fatalf("second AcceptWinback error = %v, want %v", err, impl.ErrCycleClosed)
	}
}

func TestRejectQuoteKeepsCycleEligible(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	s.SetNow(winbackBase.Add(91 * 24 * time.Hour))
	quote, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("QuoteFromSnapshot error: %v", err)
	}
	rejected, err := s.RejectQuote(quote.QuoteID, "price too high")
	if err != nil {
		t.Fatalf("RejectQuote error: %v", err)
	}
	if rejected.State != impl.QuoteStateRejected || rejected.RejectionReason != "price too high" {
		t.Fatalf("rejected quote = %+v, want rejected with reason", rejected)
	}
	again, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("QuoteFromSnapshot after rejection error: %v", err)
	}
	if _, err := s.AcceptWinback(again.QuoteID); err != nil {
		t.Fatalf("AcceptWinback after rejection error: %v", err)
	}
}

func TestCloseCycleAbandonsAndBlocks(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	s.SetNow(winbackBase.Add(91 * 24 * time.Hour))
	closed, err := s.CloseCycle(cycle.CycleID, "customer merged")
	if err != nil {
		t.Fatalf("CloseCycle error: %v", err)
	}
	if closed.State != impl.CycleStateAbandoned || closed.CloseReason != "customer merged" {
		t.Fatalf("closed cycle = %+v, want abandoned with reason", closed)
	}
	if _, err := s.QuoteFromSnapshot(cycle.CycleID); !errors.Is(err, impl.ErrCycleClosed) {
		t.Fatalf("quote after close error = %v, want %v", err, impl.ErrCycleClosed)
	}
}

func TestExplainEligibilityShowsCooldown(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	explanation, err := s.ExplainEligibility("cust-1")
	if err != nil {
		t.Fatalf("ExplainEligibility error: %v", err)
	}
	if len(explanation.Cycles) != 1 {
		t.Fatalf("explained cycles = %+v, want one", explanation.Cycles)
	}
	e := explanation.Cycles[0]
	if e.Eligible || e.Reason != "cooldown" || e.CycleID != cycle.CycleID {
		t.Fatalf("cooldown explanation = %+v, want unavailable cooldown for %q", e, cycle.CycleID)
	}
	if !e.CooldownEndsAt.Equal(winbackBase.Add(90 * 24 * time.Hour)) {
		t.Fatalf("explained cooldown end = %v, want %v", e.CooldownEndsAt, winbackBase.Add(90*24*time.Hour))
	}
}

func TestExplainEligibilityAfterCooldown(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	mustMarkChurn(t, s, "cust-1")
	s.SetNow(winbackBase.Add(90 * 24 * time.Hour))
	explanation, err := s.ExplainEligibility("cust-1")
	if err != nil {
		t.Fatalf("ExplainEligibility error: %v", err)
	}
	if len(explanation.Cycles) != 1 {
		t.Fatalf("explained cycles = %+v, want one", explanation.Cycles)
	}
	e := explanation.Cycles[0]
	if !e.Eligible || e.Reason != "eligible" || e.SnapshotState != impl.SnapshotStateFrozen {
		t.Fatalf("eligible explanation = %+v, want eligible from frozen snapshot", e)
	}
}

func TestQuoteTermsAreCopies(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	s.SetNow(winbackBase.Add(91 * 24 * time.Hour))
	first, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("first QuoteFromSnapshot error: %v", err)
	}
	first.Terms.MonthlyPrice = 1
	second, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("second QuoteFromSnapshot error: %v", err)
	}
	if second.Terms.MonthlyPrice != 1000 {
		t.Fatalf("second quote price = %d, want snapshot price 1000", second.Terms.MonthlyPrice)
	}
}

func TestPublishPolicyValidation(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	if _, err := s.PublishPolicy(impl.Policy{ID: "pol-0", Segment: "enterprise", Version: 0}); !errors.Is(err, impl.ErrInvalidPolicy) {
		t.Fatalf("invalid policy error = %v, want %v", err, impl.ErrInvalidPolicy)
	}
	policy, err := s.PublishPolicy(impl.Policy{ID: "pol-4", Segment: "enterprise", Version: 4, MonthlyPrice: 900})
	if err != nil {
		t.Fatalf("PublishPolicy error: %v", err)
	}
	if policy.Version != 4 {
		t.Fatalf("published policy version = %d, want 4", policy.Version)
	}
}

func TestSnapshotRestoreKeepsWinbackState(t *testing.T) {
	s := newWinbackDesk(t)
	s.SetNow(winbackBase)
	cycle := mustMarkChurn(t, s, "cust-1")
	acceptAt := winbackBase.Add(91 * 24 * time.Hour)
	s.SetNow(acceptAt)
	quote, err := s.QuoteFromSnapshot(cycle.CycleID)
	if err != nil {
		t.Fatalf("QuoteFromSnapshot error: %v", err)
	}
	result, err := s.AcceptWinback(quote.QuoteID)
	if err != nil {
		t.Fatalf("AcceptWinback error: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newWinbackDesk(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	stored, ok := restored.CycleState(cycle.CycleID)
	if !ok || stored.State != impl.CycleStateWonBack {
		t.Fatalf("restored cycle = %+v ok=%v, want won_back", stored, ok)
	}
	contract, ok := restored.ContractFor(cycle.CycleID)
	if !ok || contract.ContractID != result.Contract.ContractID {
		t.Fatalf("restored contract = %+v ok=%v, want %q", contract, ok, result.Contract.ContractID)
	}
	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want %v", err, impl.ErrBadSnapshot)
	}
}
