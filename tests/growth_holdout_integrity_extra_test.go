package task

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-01"
)

var ghiExtraBase = time.Date(2026, 6, 1, 8, 30, 0, 0, time.UTC)

func ghiExtraFreeze(t *testing.T, g *impl.GrowthHoldoutIntegrity, accountID string, now time.Time) impl.HoldoutMember {
	t.Helper()
	member, err := g.Freeze(accountID, now)
	if err != nil {
		t.Fatalf("Freeze(%q) unexpected error: %v", accountID, err)
	}
	return member
}

func ghiExtraReport(t *testing.T, g *impl.GrowthHoldoutIntegrity, eventID, accountID, source string, now time.Time) impl.ContaminationEvent {
	t.Helper()
	event, err := g.ReportContamination(eventID, accountID, source, now)
	if err != nil {
		t.Fatalf("ReportContamination(%q) unexpected error: %v", eventID, err)
	}
	return event
}

func ghiExtraConfirmWith(t *testing.T, g *impl.GrowthHoldoutIntegrity, eventID string, now time.Time, evidenceA, evidenceB string) {
	t.Helper()
	if err := g.AddEvidence(eventID, evidenceA); err != nil {
		t.Fatalf("AddEvidence(%q, %q): %v", eventID, evidenceA, err)
	}
	if err := g.AddEvidence(eventID, evidenceB); err != nil {
		t.Fatalf("AddEvidence(%q, %q): %v", eventID, evidenceB, err)
	}
	if err := g.ConfirmContamination(eventID, now); err != nil {
		t.Fatalf("ConfirmContamination(%q): %v", eventID, err)
	}
}

func TestGhiExtraFreezePinsRuleVersionAndFixedWindow(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	first := ghiExtraFreeze(t, g, "acct-rule", ghiExtraBase)
	if first.RuleVersion == "" || first.RuleVersion != impl.HoldoutRuleVersion {
		t.Fatalf("rule version = %q, want %q", first.RuleVersion, impl.HoldoutRuleVersion)
	}
	wantUntil := ghiExtraBase.AddDate(0, 0, impl.HoldoutFreezeDays)
	if !first.FrozenAt.Equal(ghiExtraBase) || !first.FreezeUntil.Equal(wantUntil) {
		t.Fatalf("window = %v..%v, want %v..%v", first.FrozenAt, first.FreezeUntil, ghiExtraBase, wantUntil)
	}
	if first.State != impl.MemberStateFrozen || !first.ControlEligible || first.Contaminated {
		t.Fatalf("new member = %+v", first)
	}

	again := ghiExtraFreeze(t, g, "acct-rule", ghiExtraBase.Add(48*time.Hour))
	if !again.FrozenAt.Equal(first.FrozenAt) || !again.FreezeUntil.Equal(first.FreezeUntil) || again.RuleVersion != first.RuleVersion {
		t.Fatalf("repeat freeze diverged: first=%+v again=%+v", first, again)
	}
	if g.Count() != 1 {
		t.Fatalf("Count = %d, want exactly one record", g.Count())
	}
}

func TestGhiExtraReportRejectsUnknownAccount(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	_, err := g.ReportContamination("ce-ghost", "acct-ghost", "coupon-email", ghiExtraBase)
	if !errors.Is(err, impl.ErrMemberNotFound) {
		t.Fatalf("unknown account report error = %v, want ErrMemberNotFound", err)
	}
}

func TestGhiExtraEventConflictAndRepeatReturnsFirst(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-a", ghiExtraBase)
	ghiExtraFreeze(t, g, "acct-b", ghiExtraBase)

	first := ghiExtraReport(t, g, "ce-x", "acct-a", "source-first", ghiExtraBase)
	repeat, err := g.ReportContamination("ce-x", "acct-a", "source-second", ghiExtraBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("idempotent repeat report failed: %v", err)
	}
	if repeat.ID != first.ID || repeat.Source != "source-first" || repeat.State != impl.ContaminationStateDetected {
		t.Fatalf("repeat report did not return first event: first=%+v repeat=%+v", first, repeat)
	}

	if _, err := g.ReportContamination("ce-x", "acct-b", "source-b", ghiExtraBase); !errors.Is(err, impl.ErrEventConflict) {
		t.Fatalf("cross-account event error = %v, want ErrEventConflict", err)
	}

	event, ok := g.ContaminationEvent("ce-x")
	if !ok || event.AccountID != "acct-a" || event.Source != "source-first" {
		t.Fatalf("event ownership changed after conflict: %+v ok=%v", event, ok)
	}
	if len(g.Events("acct-a")) != 1 || len(g.Events("acct-b")) != 0 {
		t.Fatalf("event indexes = a:%d b:%d, want 1 and 0", len(g.Events("acct-a")), len(g.Events("acct-b")))
	}
}

func TestGhiExtraEvidenceValidationAndTerminalGuards(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-1", ghiExtraBase)
	ghiExtraReport(t, g, "ce-1", "acct-1", "coupon", ghiExtraBase)

	if err := g.AddEvidence("ce-missing", "ticket"); !errors.Is(err, impl.ErrEventNotFound) {
		t.Fatalf("evidence on missing event = %v, want ErrEventNotFound", err)
	}
	if err := g.AddEvidence("ce-1", "   "); !errors.Is(err, impl.ErrInvalidEvidence) {
		t.Fatalf("blank evidence error = %v, want ErrInvalidEvidence", err)
	}

	ghiExtraConfirmWith(t, g, "ce-1", ghiExtraBase.Add(time.Hour), "support-ticket", "delivery-log")
	if err := g.AddEvidence("ce-1", "extra-screenshot"); !errors.Is(err, impl.ErrEventClosed) {
		t.Fatalf("evidence after confirm error = %v, want ErrEventClosed", err)
	}
	if err := g.ExcludeContamination("ce-1"); !errors.Is(err, impl.ErrEventClosed) {
		t.Fatalf("exclude confirmed event error = %v, want ErrEventClosed", err)
	}
	event, _ := g.ContaminationEvent("ce-1")
	if event.State != impl.ContaminationStateConfirmed {
		t.Fatalf("confirmed event state = %q, want confirmed", event.State)
	}
}

func TestGhiExtraExcludeClosesEventAndBlocksEvidence(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-1", ghiExtraBase)
	ghiExtraReport(t, g, "ce-1", "acct-1", "coupon", ghiExtraBase)
	if err := g.AddEvidence("ce-1", "support-ticket"); err != nil {
		t.Fatalf("AddEvidence: %v", err)
	}
	if err := g.ExcludeContamination("ce-1"); err != nil {
		t.Fatalf("ExcludeContamination: %v", err)
	}
	if err := g.AddEvidence("ce-1", "delivery-log"); !errors.Is(err, impl.ErrEventClosed) {
		t.Fatalf("evidence after exclusion error = %v, want ErrEventClosed", err)
	}
	if err := g.ExcludeContamination("ce-1"); !errors.Is(err, impl.ErrEventClosed) {
		t.Fatalf("repeat exclusion error = %v, want ErrEventClosed", err)
	}
	event, ok := g.ContaminationEvent("ce-1")
	if !ok || event.State != impl.ContaminationStateExcluded {
		t.Fatalf("event = %+v ok=%v, want excluded", event, ok)
	}
	member, ok := g.Member("acct-1")
	if !ok || member.State != impl.MemberStateFrozen || member.Contaminated || !member.ControlEligible {
		t.Fatalf("member after exclusion = %+v ok=%v", member, ok)
	}
}

func TestGhiExtraReleasePreservesHistoryAndReopensAssignment(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-1", ghiExtraBase)
	ghiExtraReport(t, g, "ce-1", "acct-1", "customer-service-compensation", ghiExtraBase.Add(time.Hour))
	ghiExtraConfirmWith(t, g, "ce-1", ghiExtraBase.Add(2*time.Hour), "cs-ticket", "refund-record")

	expiry := ghiExtraBase.AddDate(0, 0, impl.HoldoutFreezeDays)
	if err := g.Release("acct-1", expiry); err != nil {
		t.Fatalf("Release at expiry: %v", err)
	}
	member, ok := g.Member("acct-1")
	if !ok || member.State != impl.MemberStateReleased {
		t.Fatalf("member after release = %+v ok=%v", member, ok)
	}

	events := g.Events("acct-1")
	if len(events) != 1 || events[0].State != impl.ContaminationStateConfirmed || events[0].Source != "customer-service-compensation" {
		t.Fatalf("contamination history lost after release: %+v", events)
	}
	assignment, err := g.RequestAssignment("acct-1", "exp-new", expiry.Add(time.Hour))
	if err != nil || !assignment.Assigned {
		t.Fatalf("assignment after release = %+v err=%v", assignment, err)
	}
	metrics := g.Metrics()
	if metrics.Members != 1 || metrics.Active != 0 || metrics.Contaminated != 0 || metrics.ControlEligible != 0 || metrics.ConfirmedEvents != 1 {
		t.Fatalf("metrics after contaminated release = %+v", metrics)
	}
	if math.Abs(metrics.Rate-1.0) > 1e-9 || !metrics.ReviewRequired {
		t.Fatalf("historical rate/review = %+v", metrics)
	}
	if err := g.Release("acct-1", expiry.Add(time.Hour)); !errors.Is(err, impl.ErrAlreadyReleased) {
		t.Fatalf("repeat release error = %v, want ErrAlreadyReleased", err)
	}
}

func TestGhiExtraRateExactlyTenPercentDoesNotTriggerReview(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	for i := 0; i < 10; i++ {
		ghiExtraFreeze(t, g, fmt.Sprintf("acct-%02d", i), ghiExtraBase)
	}
	ghiExtraReport(t, g, "ce-0", "acct-00", "coupon", ghiExtraBase)
	ghiExtraConfirmWith(t, g, "ce-0", ghiExtraBase.Add(time.Hour), "ticket", "log")

	metrics := g.Metrics()
	if math.Abs(metrics.Rate-0.10) > 1e-9 {
		t.Fatalf("rate = %v, want exactly 0.10", metrics.Rate)
	}
	if metrics.ReviewRequired {
		t.Fatalf("rate exactly at ten percent must not require review: %+v", metrics)
	}
	if _, err := g.Freeze("acct-new", ghiExtraBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("freeze at exactly ten percent should be allowed: %v", err)
	}
}

func TestGhiExtraReviewLifecycleFreezesAndKeepsSnapshot(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	for i := 0; i < 10; i++ {
		ghiExtraFreeze(t, g, fmt.Sprintf("acct-%02d", i), ghiExtraBase)
	}
	for _, id := range []string{"acct-00", "acct-01"} {
		eventID := "ce-" + id
		ghiExtraReport(t, g, eventID, id, "coupon-email", ghiExtraBase)
		ghiExtraConfirmWith(t, g, eventID, ghiExtraBase.Add(time.Hour), "support-ticket", "delivery-log")
	}
	before := g.Metrics()
	if !before.ReviewRequired || math.Abs(before.Rate-0.2) > 1e-9 {
		t.Fatalf("expected review at 0.2: %+v", before)
	}
	contaminatedBefore, _ := g.Member("acct-00")

	if err := g.CompleteReview(); err != nil {
		t.Fatalf("CompleteReview: %v", err)
	}
	after := g.Metrics()
	if after.ReviewRequired {
		t.Fatalf("review flag still set after CompleteReview: %+v", after)
	}
	if after.Members != before.Members || after.Active != before.Active ||
		after.Contaminated != before.Contaminated || after.ControlEligible != before.ControlEligible ||
		after.ConfirmedEvents != before.ConfirmedEvents || math.Abs(after.Rate-before.Rate) > 1e-9 {
		t.Fatalf("metrics changed across review completion: before=%+v after=%+v", before, after)
	}
	contaminatedAfter, _ := g.Member("acct-00")
	if contaminatedAfter.State != contaminatedBefore.State || !contaminatedAfter.Contaminated {
		t.Fatalf("member state drifted during review: before=%+v after=%+v", contaminatedBefore, contaminatedAfter)
	}
	if _, err := g.Freeze("acct-review-done", ghiExtraBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("freeze after review completion: %v", err)
	}
	if err := g.CompleteReview(); err != nil {
		t.Fatalf("repeat CompleteReview should be safe: %v", err)
	}
}

func TestGhiExtraMergeInheritsFreezeWindowAndEvents(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-old", ghiExtraBase)
	ghiExtraReport(t, g, "ce-old", "acct-old", "manual-compensation", ghiExtraBase.Add(time.Hour))
	ghiExtraConfirmWith(t, g, "ce-old", ghiExtraBase.Add(2*time.Hour), "cs-ticket", "refund-log")

	mergeAt := ghiExtraBase.AddDate(0, 0, 10)
	if err := g.MergeAccounts("acct-main", "acct-old", mergeAt); err != nil {
		t.Fatalf("MergeAccounts: %v", err)
	}

	main, ok := g.Member("acct-main")
	wantUntil := ghiExtraBase.AddDate(0, 0, impl.HoldoutFreezeDays)
	if !ok || main.AccountID != "acct-main" {
		t.Fatalf("primary member = %+v ok=%v", main, ok)
	}
	if !main.FrozenAt.Equal(ghiExtraBase) || !main.FreezeUntil.Equal(wantUntil) || main.RuleVersion != impl.HoldoutRuleVersion {
		t.Fatalf("inherited window changed: %+v want frozen=%v until=%v", main, ghiExtraBase, wantUntil)
	}
	if main.State != impl.MemberStateContaminated || !main.Contaminated || main.ControlEligible {
		t.Fatalf("inherited contamination state wrong: %+v", main)
	}

	mainEvents := g.Events("acct-main")
	if len(mainEvents) != 1 || mainEvents[0].ID != "ce-old" || mainEvents[0].AccountID != "acct-main" || mainEvents[0].State != impl.ContaminationStateConfirmed {
		t.Fatalf("events did not follow merge to primary: %+v", mainEvents)
	}
	if event, ok := g.ContaminationEvent("ce-old"); !ok || event.AccountID != "acct-main" {
		t.Fatalf("event ownership after merge = %+v ok=%v", event, ok)
	}
	if oldMember, ok := g.Member("acct-old"); !ok || oldMember.State != impl.MemberStateContaminated {
		t.Fatalf("merged-away account should resolve to inherited member: %+v ok=%v", oldMember, ok)
	}
	if oldEvents := g.Events("acct-old"); len(oldEvents) != 1 || oldEvents[0].ID != "ce-old" {
		t.Fatalf("history not reachable under merged account: %+v", oldEvents)
	}

	for _, accountID := range []string{"acct-main", "acct-old"} {
		assignment, err := g.RequestAssignment(accountID, "exp-merge", mergeAt.Add(time.Hour))
		if !errors.Is(err, impl.ErrHoldoutMember) || assignment.Assigned {
			t.Fatalf("assignment for merged account %s = %+v err=%v, want ErrHoldoutMember", accountID, assignment, err)
		}
	}

	if err := g.MergeAccounts("acct-main", "acct-old", mergeAt.Add(time.Hour)); err != nil {
		t.Fatalf("repeat merge should be idempotent: %v", err)
	}
	if len(g.Events("acct-main")) != 1 || g.Count() != 1 {
		t.Fatalf("repeat merge duplicated records: events=%d count=%d", len(g.Events("acct-main")), g.Count())
	}
}

func TestGhiExtraMergeFoldsContaminatedMembersAndValidatesArgs(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-p", ghiExtraBase)
	ghiExtraFreeze(t, g, "acct-s", ghiExtraBase)
	ghiExtraReport(t, g, "ce-s", "acct-s", "coupon", ghiExtraBase)
	ghiExtraConfirmWith(t, g, "ce-s", ghiExtraBase.Add(time.Hour), "ticket", "log")

	if err := g.MergeAccounts("acct-p", "acct-s", ghiExtraBase.Add(24*time.Hour)); err != nil {
		t.Fatalf("MergeAccounts: %v", err)
	}
	primary, _ := g.Member("acct-p")
	if primary.State != impl.MemberStateContaminated || !primary.Contaminated || primary.ControlEligible {
		t.Fatalf("folded primary = %+v", primary)
	}
	metrics := g.Metrics()
	if metrics.Members != 1 || metrics.Active != 1 || metrics.Contaminated != 1 || metrics.ControlEligible != 0 || metrics.ConfirmedEvents != 1 {
		t.Fatalf("metrics after fold = %+v", metrics)
	}
	if _, err := g.RequestAssignment("acct-p", "exp-x", ghiExtraBase.Add(2*time.Hour)); !errors.Is(err, impl.ErrHoldoutMember) {
		t.Fatalf("folded primary assignment err = %v, want ErrHoldoutMember", err)
	}

	empty := impl.NewGrowthHoldoutIntegrity()
	if err := empty.MergeAccounts("acct-p", "acct-s", ghiExtraBase); !errors.Is(err, impl.ErrMemberNotFound) {
		t.Fatalf("merge unknown accounts error = %v, want ErrMemberNotFound", err)
	}
	if err := g.MergeAccounts("", "acct-s", ghiExtraBase); !errors.Is(err, impl.ErrInvalidAccount) {
		t.Fatalf("empty primary merge error = %v, want ErrInvalidAccount", err)
	}
	if err := g.MergeAccounts("acct-p", "acct-p", ghiExtraBase); !errors.Is(err, impl.ErrInvalidAccount) {
		t.Fatalf("same-account merge error = %v, want ErrInvalidAccount", err)
	}
}

func TestGhiExtraManualCompensationLeavesContaminationTrace(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-comp", ghiExtraBase)
	const source = "manual-compensation:customer-service-coupon"
	ghiExtraReport(t, g, "ce-comp", "acct-comp", source, ghiExtraBase.Add(2*time.Hour))
	ghiExtraConfirmWith(t, g, "ce-comp", ghiExtraBase.Add(3*time.Hour), "cs-compensation-ticket", "payment-refund-record")

	event, ok := g.ContaminationEvent("ce-comp")
	if !ok || event.Source != source || event.State != impl.ContaminationStateConfirmed || len(event.Evidence) != 2 {
		t.Fatalf("compensation trace = %+v ok=%v", event, ok)
	}
	member, _ := g.Member("acct-comp")
	if member.State != impl.MemberStateContaminated || member.ControlEligible {
		t.Fatalf("compensated member = %+v", member)
	}
	if _, err := g.RequestAssignment("acct-comp", "exp-incremental", ghiExtraBase.Add(4*time.Hour)); !errors.Is(err, impl.ErrHoldoutMember) {
		t.Fatalf("compensated account entered experiment: err=%v", err)
	}
}

func TestGhiExtraExperimentWindowNeverReleasesMember(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	member := ghiExtraFreeze(t, g, "acct-window", ghiExtraBase)

	for day := 1; day <= 14; day++ {
		at := ghiExtraBase.AddDate(0, 0, day)
		assignment, err := g.RequestAssignment("acct-window", fmt.Sprintf("exp-day-%d", day), at)
		if !errors.Is(err, impl.ErrHoldoutMember) || assignment.Assigned {
			t.Fatalf("day %d assignment = %+v err=%v, want rejected", day, assignment, err)
		}
	}

	afterTwoWeeks, _ := g.Member("acct-window")
	if afterTwoWeeks.State != impl.MemberStateFrozen || !afterTwoWeeks.FreezeUntil.Equal(member.FreezeUntil) {
		t.Fatalf("member changed after experiment window: %+v", afterTwoWeeks)
	}
	if err := g.Release("acct-window", ghiExtraBase.AddDate(0, 0, 14)); !errors.Is(err, impl.ErrFreezeNotExpired) {
		t.Fatalf("release at day 14 error = %v, want ErrFreezeNotExpired", err)
	}
	if still, _ := g.Member("acct-window"); still.State != impl.MemberStateFrozen {
		t.Fatalf("state changed after failed early release: %+v", still)
	}
}

func TestGhiExtraExcludingOneEventKeepsOtherConfirmation(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "acct-1", ghiExtraBase)
	ghiExtraReport(t, g, "ce-confirmed", "acct-1", "coupon", ghiExtraBase)
	ghiExtraConfirmWith(t, g, "ce-confirmed", ghiExtraBase.Add(time.Hour), "ticket-a", "log-a")

	ghiExtraReport(t, g, "ce-detected", "acct-1", "note-touch", ghiExtraBase.Add(2*time.Hour))
	if err := g.AddEvidence("ce-detected", "single-note"); err != nil {
		t.Fatalf("AddEvidence on second event: %v", err)
	}
	if err := g.ExcludeContamination("ce-detected"); err != nil {
		t.Fatalf("ExcludeContamination second event: %v", err)
	}

	excluded, _ := g.ContaminationEvent("ce-detected")
	confirmed, _ := g.ContaminationEvent("ce-confirmed")
	if excluded.State != impl.ContaminationStateExcluded || confirmed.State != impl.ContaminationStateConfirmed {
		t.Fatalf("event states = excluded:%q confirmed:%q", excluded.State, confirmed.State)
	}
	member, _ := g.Member("acct-1")
	if !member.Contaminated || member.State != impl.MemberStateContaminated || member.ControlEligible {
		t.Fatalf("member must stay contaminated by confirmed event: %+v", member)
	}
	if _, err := g.RequestAssignment("acct-1", "exp-x", ghiExtraBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrHoldoutMember) {
		t.Fatalf("assignment after mixed events err = %v, want ErrHoldoutMember", err)
	}
}

func TestGhiExtraConcurrentFreezeSameAccountCreatesOneRecord(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	const goroutines = 64
	start := make(chan struct{})
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var errs []error
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			member, err := g.Freeze("hot-acct", ghiExtraBase)
			if err != nil {
				errMu.Lock()
				errs = append(errs, err)
				errMu.Unlock()
				return
			}
			if !member.FrozenAt.Equal(ghiExtraBase) || !member.FreezeUntil.Equal(ghiExtraBase.AddDate(0, 0, impl.HoldoutFreezeDays)) {
				errMu.Lock()
				errs = append(errs, fmt.Errorf("divergent freeze result: %+v", member))
				errMu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent freeze errors: %v", errs[0])
	}
	if g.Count() != 1 {
		t.Fatalf("Count after concurrent freeze = %d, want 1", g.Count())
	}
	member, ok := g.Member("hot-acct")
	if !ok || member.State != impl.MemberStateFrozen {
		t.Fatalf("hot account member = %+v ok=%v", member, ok)
	}
}

func TestGhiExtraConcurrentContaminationTransitionsAreSerialized(t *testing.T) {
	g := impl.NewGrowthHoldoutIntegrity()
	ghiExtraFreeze(t, g, "serial-acct", ghiExtraBase)

	const events = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var errs []error
	for i := 0; i < events; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			eventID := fmt.Sprintf("ce-%02d", i)
			if _, err := g.ReportContamination(eventID, "serial-acct", "compensation", ghiExtraBase); err != nil {
				errMu.Lock()
				errs = append(errs, err)
				errMu.Unlock()
				return
			}
			if err := g.AddEvidence(eventID, fmt.Sprintf("ticket-%02d", i)); err != nil {
				errMu.Lock()
				errs = append(errs, err)
				errMu.Unlock()
				return
			}
			if err := g.AddEvidence(eventID, fmt.Sprintf("log-%02d", i)); err != nil {
				errMu.Lock()
				errs = append(errs, err)
				errMu.Unlock()
				return
			}
			if err := g.ConfirmContamination(eventID, ghiExtraBase.Add(time.Duration(i)*time.Minute)); err != nil {
				errMu.Lock()
				errs = append(errs, err)
				errMu.Unlock()
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if len(errs) != 0 {
		t.Fatalf("concurrent contamination errors: %v", errs[0])
	}
	returned := g.Events("serial-acct")
	if len(returned) != events {
		t.Fatalf("events = %d, want %d", len(returned), events)
	}
	metrics := g.Metrics()
	if metrics.Members != 1 || metrics.ConfirmedEvents != events || metrics.Contaminated != 1 || metrics.Active != 1 {
		t.Fatalf("metrics after serialized contamination = %+v", metrics)
	}
}
