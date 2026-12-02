package task

import (
	"errors"
	"math"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-01"
)

var holdoutBase = time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)

func mustFreeze(t *testing.T, g *impl.GrowthHoldoutIntegrity, accountID string, now time.Time) impl.HoldoutMember {
	t.Helper()
	member, err := g.Freeze(accountID, now)
	if err != nil {
		t.Fatalf("Freeze(%q) failed: %v", accountID, err)
	}
	return member
}

func mustReportContamination(t *testing.T, g *impl.GrowthHoldoutIntegrity, eventID, accountID, source string, now time.Time) impl.ContaminationEvent {
	t.Helper()
	event, err := g.ReportContamination(eventID, accountID, source, now)
	if err != nil {
		t.Fatalf("ReportContamination(%q,%q) failed: %v", eventID, accountID, err)
	}
	return event
}

func mustConfirmContamination(t *testing.T, g *impl.GrowthHoldoutIntegrity, eventID string, now time.Time) {
	t.Helper()
	if err := g.AddEvidence(eventID, "support-ticket"); err != nil {
		t.Fatalf("AddEvidence(%q,support-ticket) failed: %v", eventID, err)
	}
	if err := g.AddEvidence(eventID, "delivery-log"); err != nil {
		t.Fatalf("AddEvidence(%q,delivery-log) failed: %v", eventID, err)
	}
	if err := g.ConfirmContamination(eventID, now); err != nil {
		t.Fatalf("ConfirmContamination(%q) failed: %v", eventID, err)
	}
}

func TestFreezeCreatesFixedWindow(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	member := mustFreeze(t, g, "acct-1", holdoutBase)
	if member.State != impl.MemberStateFrozen {
		t.Fatalf("member state = %q, want %q", member.State, impl.MemberStateFrozen)
	}
	if !member.FrozenAt.Equal(holdoutBase) {
		t.Fatalf("frozen at = %v, want %v", member.FrozenAt, holdoutBase)
	}
	wantUntil := holdoutBase.AddDate(0, 0, impl.HoldoutFreezeDays)
	if !member.FreezeUntil.Equal(wantUntil) {
		t.Fatalf("freeze until = %v, want %v", member.FreezeUntil, wantUntil)
	}
	if !member.ControlEligible || member.Contaminated {
		t.Fatalf("new member eligibility = %+v", member)
	}
}

func TestFreezeIsIdempotentPerAccount(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	first := mustFreeze(t, g, "acct-1", holdoutBase)
	second := mustFreeze(t, g, "acct-1", holdoutBase.Add(24*time.Hour))
	if !second.FrozenAt.Equal(first.FrozenAt) || !second.FreezeUntil.Equal(first.FreezeUntil) {
		t.Fatalf("second freeze = %+v, first = %+v", second, first)
	}
	if got := g.Count(); got != 1 {
		t.Fatalf("member count = %d, want 1", got)
	}
}

func TestHoldoutAssignmentRejected(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	assignment, err := g.RequestAssignment("acct-1", "exp-checkout", holdoutBase.Add(24*time.Hour))
	if !errors.Is(err, impl.ErrHoldoutMember) {
		t.Fatalf("holdout assignment error = %v, want ErrHoldoutMember", err)
	}
	if assignment.Assigned {
		t.Fatalf("holdout assignment = %+v, want not assigned", assignment)
	}
}

func TestNonMemberAssignmentAllowed(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	assignment, err := g.RequestAssignment("acct-2", "exp-checkout", holdoutBase)
	if err != nil {
		t.Fatalf("non-member assignment failed: %v", err)
	}
	if !assignment.Assigned || assignment.AccountID != "acct-2" || assignment.ExperimentID != "exp-checkout" {
		t.Fatalf("non-member assignment = %+v", assignment)
	}
}

func TestReleaseBeforeExpiryRejected(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	early := holdoutBase.AddDate(0, 0, impl.HoldoutFreezeDays-1)
	if err := g.Release("acct-1", early); !errors.Is(err, impl.ErrFreezeNotExpired) {
		t.Fatalf("early release error = %v, want ErrFreezeNotExpired", err)
	}
	member, ok := g.Member("acct-1")
	if !ok || member.State != impl.MemberStateFrozen {
		t.Fatalf("member after early release = %+v, %v", member, ok)
	}
}

func TestReleaseAtExpiryAllowsAssignment(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	expiry := holdoutBase.AddDate(0, 0, impl.HoldoutFreezeDays)
	if err := g.Release("acct-1", expiry); err != nil {
		t.Fatalf("Release at expiry failed: %v", err)
	}
	member, ok := g.Member("acct-1")
	if !ok || member.State != impl.MemberStateReleased {
		t.Fatalf("member after release = %+v, %v", member, ok)
	}
	assignment, err := g.RequestAssignment("acct-1", "exp-checkout", expiry.Add(time.Hour))
	if err != nil || !assignment.Assigned {
		t.Fatalf("assignment after release = %+v, %v", assignment, err)
	}
}

func TestReportContaminationIsIdempotent(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	first := mustReportContamination(t, g, "ce-1", "acct-1", "coupon-email", holdoutBase.Add(time.Hour))
	second := mustReportContamination(t, g, "ce-1", "acct-1", "coupon-email", holdoutBase.Add(2*time.Hour))
	if first.ID != "ce-1" || second.ID != "ce-1" {
		t.Fatalf("events = %+v, %+v", first, second)
	}
	if first.State != impl.ContaminationStateDetected {
		t.Fatalf("event state = %q, want %q", first.State, impl.ContaminationStateDetected)
	}
	if got := len(g.Events("acct-1")); got != 1 {
		t.Fatalf("event count = %d, want 1", got)
	}
}

func TestConfirmRequiresTwoEvidenceItems(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	mustReportContamination(t, g, "ce-1", "acct-1", "coupon-email", holdoutBase)
	if err := g.AddEvidence("ce-1", "support-ticket"); err != nil {
		t.Fatalf("AddEvidence failed: %v", err)
	}
	if err := g.ConfirmContamination("ce-1", holdoutBase.Add(time.Hour)); !errors.Is(err, impl.ErrEvidenceInsufficient) {
		t.Fatalf("confirm with one evidence error = %v, want ErrEvidenceInsufficient", err)
	}
	event, ok := g.ContaminationEvent("ce-1")
	if !ok || event.State == impl.ContaminationStateConfirmed {
		t.Fatalf("event after failed confirm = %+v, %v", event, ok)
	}
	member, ok := g.Member("acct-1")
	if !ok || member.Contaminated || member.State != impl.MemberStateFrozen {
		t.Fatalf("member after failed confirm = %+v, %v", member, ok)
	}
}

func TestConfirmKeepsMemberInHoldout(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	mustReportContamination(t, g, "ce-1", "acct-1", "coupon-email", holdoutBase)
	mustConfirmContamination(t, g, "ce-1", holdoutBase.Add(time.Hour))
	member, ok := g.Member("acct-1")
	if !ok || !member.Contaminated || member.State != impl.MemberStateContaminated {
		t.Fatalf("member after confirmation = %+v, %v", member, ok)
	}
	if member.ControlEligible {
		t.Fatalf("contaminated member stayed control eligible: %+v", member)
	}
	if _, err := g.RequestAssignment("acct-1", "exp-checkout", holdoutBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrHoldoutMember) {
		t.Fatalf("contaminated assignment error = %v, want ErrHoldoutMember", err)
	}
}

func TestConfirmedMemberExcludedFromControl(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	mustFreeze(t, g, "acct-2", holdoutBase)
	mustFreeze(t, g, "acct-3", holdoutBase)
	mustReportContamination(t, g, "ce-1", "acct-1", "coupon-email", holdoutBase)
	mustConfirmContamination(t, g, "ce-1", holdoutBase.Add(time.Hour))
	metrics := g.Metrics()
	if metrics.Members != 3 || metrics.Active != 3 {
		t.Fatalf("member counts = %+v", metrics)
	}
	if metrics.Contaminated != 1 || metrics.ControlEligible != 2 {
		t.Fatalf("contamination counts = %+v", metrics)
	}
}

func TestContaminationRateTriggersReview(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	for n := 0; n < 10; n++ {
		accountID := "acct-" + string(rune('a'+n))
		mustFreeze(t, g, accountID, holdoutBase)
	}
	for _, accountID := range []string{"acct-a", "acct-b"} {
		eventID := "ce-" + accountID
		mustReportContamination(t, g, eventID, accountID, "coupon-email", holdoutBase)
		mustConfirmContamination(t, g, eventID, holdoutBase.Add(time.Hour))
	}
	metrics := g.Metrics()
	if math.Abs(metrics.Rate-0.2) > 1e-9 {
		t.Fatalf("contamination rate = %v, want 0.2", metrics.Rate)
	}
	if !metrics.ReviewRequired {
		t.Fatalf("review not required at rate %v: %+v", metrics.Rate, metrics)
	}
	if _, err := g.Freeze("acct-new", holdoutBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrReviewRequired) {
		t.Fatalf("freeze during review error = %v, want ErrReviewRequired", err)
	}
}

func TestCompleteReviewReopensFreeze(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	for n := 0; n < 10; n++ {
		accountID := "acct-" + string(rune('a'+n))
		mustFreeze(t, g, accountID, holdoutBase)
	}
	for _, accountID := range []string{"acct-a", "acct-b"} {
		eventID := "ce-" + accountID
		mustReportContamination(t, g, eventID, accountID, "coupon-email", holdoutBase)
		mustConfirmContamination(t, g, eventID, holdoutBase.Add(time.Hour))
	}
	if err := g.CompleteReview(); err != nil {
		t.Fatalf("CompleteReview failed: %v", err)
	}
	mustFreeze(t, g, "acct-new", holdoutBase.Add(2*time.Hour))
	if metrics := g.Metrics(); metrics.ReviewRequired {
		t.Fatalf("review still required after completion: %+v", metrics)
	}
}

func TestExcludedEventLeavesMemberClean(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	mustReportContamination(t, g, "ce-1", "acct-1", "coupon-email", holdoutBase)
	if err := g.AddEvidence("ce-1", "support-ticket"); err != nil {
		t.Fatalf("AddEvidence failed: %v", err)
	}
	if err := g.ExcludeContamination("ce-1"); err != nil {
		t.Fatalf("ExcludeContamination failed: %v", err)
	}
	event, ok := g.ContaminationEvent("ce-1")
	if !ok || event.State != impl.ContaminationStateExcluded {
		t.Fatalf("event after exclusion = %+v, %v", event, ok)
	}
	member, ok := g.Member("acct-1")
	if !ok || member.Contaminated || !member.ControlEligible || member.State != impl.MemberStateFrozen {
		t.Fatalf("member after excluded event = %+v, %v", member, ok)
	}
}

func TestDuplicateEvidenceNotCounted(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	mustReportContamination(t, g, "ce-1", "acct-1", "coupon-email", holdoutBase)
	if err := g.AddEvidence("ce-1", "support-ticket"); err != nil {
		t.Fatalf("first AddEvidence failed: %v", err)
	}
	if err := g.AddEvidence("ce-1", "support-ticket"); err != nil {
		t.Fatalf("duplicate AddEvidence failed: %v", err)
	}
	if err := g.ConfirmContamination("ce-1", holdoutBase.Add(time.Hour)); !errors.Is(err, impl.ErrEvidenceInsufficient) {
		t.Fatalf("confirm with duplicate evidence error = %v, want ErrEvidenceInsufficient", err)
	}
}

func TestReleaseDoesNotDeleteMember(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	mustFreeze(t, g, "acct-1", holdoutBase)
	expiry := holdoutBase.AddDate(0, 0, impl.HoldoutFreezeDays)
	if err := g.Release("acct-1", expiry); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	member, ok := g.Member("acct-1")
	if !ok || member.State != impl.MemberStateReleased {
		t.Fatalf("released member = %+v, %v", member, ok)
	}
	metrics := g.Metrics()
	if metrics.Members != 1 || metrics.Active != 0 || metrics.ControlEligible != 0 {
		t.Fatalf("metrics after release = %+v", metrics)
	}
	if err := g.Release("acct-1", expiry.Add(time.Hour)); !errors.Is(err, impl.ErrAlreadyReleased) {
		t.Fatalf("second release error = %v, want ErrAlreadyReleased", err)
	}
}
