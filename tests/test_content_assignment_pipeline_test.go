package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-content-09"
)

var caDeadline = time.Date(2026, 3, 10, 18, 0, 0, 0, time.UTC)

func caAssign(t *testing.T, p *impl.ContentAssignmentPipeline, id string) impl.Assignment {
	t.Helper()
	a, err := p.Assign(id, "editor-1", "writer-1", caDeadline)
	if err != nil {
		t.Fatalf("Assign(%q) error: %v", id, err)
	}
	return a
}

func caAccept(t *testing.T, p *impl.ContentAssignmentPipeline, id string) impl.Assignment {
	t.Helper()
	a, err := p.Accept(id)
	if err != nil {
		t.Fatalf("Accept(%q) error: %v", id, err)
	}
	return a
}

func caSubmit(t *testing.T, p *impl.ContentAssignmentPipeline, id, body string, at time.Time) impl.Draft {
	t.Helper()
	d, err := p.SubmitDraft(id, "writer-1", body, at)
	if err != nil {
		t.Fatalf("SubmitDraft(%q) error: %v", id, err)
	}
	return d
}

func TestAssignCreatesAssignedRoundOne(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	a := caAssign(t, p, "as-1")
	if a.Status != impl.AssignmentAssigned {
		t.Fatalf("status = %q, want %q", a.Status, impl.AssignmentAssigned)
	}
	if a.Round != 1 {
		t.Fatalf("round = %d, want 1", a.Round)
	}
	if a.Priority != impl.PriorityNormal {
		t.Fatalf("priority = %q, want %q", a.Priority, impl.PriorityNormal)
	}
}

func TestAcceptMovesToAccepted(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	a := caAccept(t, p, "as-1")
	if a.Status != impl.AssignmentAccepted {
		t.Fatalf("status = %q, want %q", a.Status, impl.AssignmentAccepted)
	}
}

func TestSubmitBeforeDeadlineNotLate(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	d := caSubmit(t, p, "as-1", "first draft", caDeadline.Add(-2*time.Hour))
	if d.Late {
		t.Fatal("late flag = true, want false before deadline")
	}
	if d.Round != 1 {
		t.Fatalf("draft round = %d, want 1", d.Round)
	}
	if d.ID == "" {
		t.Fatal("draft id is empty")
	}
}

func TestSubmitAfterDeadlineMarkedLate(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	d := caSubmit(t, p, "as-1", "late draft", caDeadline.Add(2*time.Hour))
	if !d.Late {
		t.Fatal("late flag = false, want true after deadline")
	}
	priority, err := p.Priority("as-1")
	if err != nil {
		t.Fatalf("Priority error: %v", err)
	}
	if priority != impl.PriorityLow {
		t.Fatalf("priority = %q, want %q", priority, impl.PriorityLow)
	}
}

func TestLateExceptionRegistersOnce(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	caSubmit(t, p, "as-1", "late draft", caDeadline.Add(time.Hour))
	if err := p.RegisterLateException("as-1", "traffic accident"); err != nil {
		t.Fatalf("RegisterLateException error: %v", err)
	}
	err := p.RegisterLateException("as-1", "second reason")
	if !errors.Is(err, impl.ErrLateExceptionUsed) {
		t.Fatalf("second exception error = %v, want %v", err, impl.ErrLateExceptionUsed)
	}
}

func TestReviewApprovalCreatesPublishableDraft(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	caSubmit(t, p, "as-1", "final draft", caDeadline.Add(-time.Hour))
	result, err := p.Review("as-1", true, "ship it")
	if err != nil {
		t.Fatalf("Review error: %v", err)
	}
	if !result.Approved {
		t.Fatal("approved = false, want true")
	}
	if result.PublishableDraftID == "" {
		t.Fatal("publishable draft id is empty")
	}
	if !result.Closed {
		t.Fatal("closed = false, want true after approval")
	}
	publishable, err := p.PublishableDraft("as-1")
	if err != nil {
		t.Fatalf("PublishableDraft error: %v", err)
	}
	if publishable.Body != "final draft" {
		t.Fatalf("publishable body = %q, want final draft", publishable.Body)
	}
}

func TestReviewBeforeSubmitRejected(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	_, err := p.Review("as-1", true, "premature")
	if !errors.Is(err, impl.ErrNoDraft) {
		t.Fatalf("Review without draft error = %v, want %v", err, impl.ErrNoDraft)
	}
}

func TestRejectOpensSecondRoundAndKeepsDraft(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	caSubmit(t, p, "as-1", "round one", caDeadline.Add(-time.Hour))
	result, err := p.Review("as-1", false, "rewrite the opening")
	if err != nil {
		t.Fatalf("Review error: %v", err)
	}
	if result.Approved || result.Closed {
		t.Fatalf("reject result = %+v, want not approved and not closed", result)
	}
	if result.Round != 2 {
		t.Fatalf("next round = %d, want 2", result.Round)
	}
	rounds, err := p.Rounds("as-1")
	if err != nil {
		t.Fatalf("Rounds error: %v", err)
	}
	if len(rounds) != 1 || rounds[0].Body != "round one" {
		t.Fatalf("rounds = %+v, want one preserved round with round one", rounds)
	}
}

func TestThreeRejectsCloseAssignment(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	var result impl.ReviewResult
	for round := 1; round <= impl.MaxRounds; round++ {
		caSubmit(t, p, "as-1", fmt.Sprintf("draft-%d", round), caDeadline.Add(-time.Hour))
		var err error
		result, err = p.Review("as-1", false, "rejected")
		if err != nil {
			t.Fatalf("Review round %d error: %v", round, err)
		}
	}
	if !result.Closed {
		t.Fatal("closed = false, want true after three rejections")
	}
	_, err := p.SubmitDraft("as-1", "writer-1", "fourth draft", caDeadline.Add(-time.Minute))
	if !errors.Is(err, impl.ErrClosed) {
		t.Fatalf("submit after exhaustion error = %v, want %v", err, impl.ErrClosed)
	}
}

func TestCancelBeforeAcceptNoTerminationFee(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	settlement, err := p.Cancel("as-1")
	if err != nil {
		t.Fatalf("Cancel error: %v", err)
	}
	if settlement.TerminationFeeCents != 0 {
		t.Fatalf("termination fee = %d, want 0", settlement.TerminationFeeCents)
	}
	if settlement.Status != string(impl.AssignmentClosed) {
		t.Fatalf("settlement status = %q, want %q", settlement.Status, impl.AssignmentClosed)
	}
}

func TestCancelAfterAcceptChargesTerminationFee(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	settlement, err := p.Cancel("as-1")
	if err != nil {
		t.Fatalf("Cancel error: %v", err)
	}
	if settlement.TerminationFeeCents != impl.TerminationFeeCents {
		t.Fatalf("termination fee = %d, want %d", settlement.TerminationFeeCents, impl.TerminationFeeCents)
	}
}

func TestSettlementReportsRoundsAndFee(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	caSubmit(t, p, "as-1", "round one", caDeadline.Add(-time.Hour))
	if _, err := p.Review("as-1", false, "redo"); err != nil {
		t.Fatalf("Review error: %v", err)
	}
	settlement, err := p.Cancel("as-1")
	if err != nil {
		t.Fatalf("Cancel error: %v", err)
	}
	if settlement.RoundsUsed != 1 {
		t.Fatalf("rounds used = %d, want 1", settlement.RoundsUsed)
	}
	if settlement.TerminationFeeCents != impl.TerminationFeeCents {
		t.Fatalf("termination fee = %d, want %d", settlement.TerminationFeeCents, impl.TerminationFeeCents)
	}
}

func TestPublishableDraftBeforeReviewRejected(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	caSubmit(t, p, "as-1", "waiting draft", caDeadline.Add(-time.Hour))
	_, err := p.PublishableDraft("as-1")
	if !errors.Is(err, impl.ErrNotApproved) {
		t.Fatalf("PublishableDraft error = %v, want %v", err, impl.ErrNotApproved)
	}
}

func TestConcurrentAssignmentsAdvanceIndependently(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	const workers = 8
	statuses := make([]impl.AssignmentState, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			id := fmt.Sprintf("as-%d", idx)
			if _, err := p.Assign(id, "editor-1", "writer-1", caDeadline); err != nil {
				errs[idx] = err
				return
			}
			a, err := p.Accept(id)
			statuses[idx] = a.Status
			errs[idx] = err
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d error: %v", i, errs[i])
		}
		if statuses[i] != impl.AssignmentAccepted {
			t.Fatalf("worker %d status = %q, want %q", i, statuses[i], impl.AssignmentAccepted)
		}
	}
}

func TestSnapshotRestoresApprovedDraft(t *testing.T) {
	p := impl.NewContentAssignmentPipeline()
	caAssign(t, p, "as-1")
	caAccept(t, p, "as-1")
	caSubmit(t, p, "as-1", "snapshot draft", caDeadline.Add(-time.Hour))
	if _, err := p.Review("as-1", true, "ok"); err != nil {
		t.Fatalf("Review error: %v", err)
	}
	payload, err := p.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot error: %v", err)
	}
	restored := impl.NewContentAssignmentPipeline()
	if err := restored.RestoreSnapshot(payload); err != nil {
		t.Fatalf("RestoreSnapshot error: %v", err)
	}
	publishable, err := restored.PublishableDraft("as-1")
	if err != nil {
		t.Fatalf("restored PublishableDraft error: %v", err)
	}
	if publishable.Body != "snapshot draft" {
		t.Fatalf("restored publishable body = %q, want snapshot draft", publishable.Body)
	}
	rounds, err := restored.Rounds("as-1")
	if err != nil {
		t.Fatalf("restored Rounds error: %v", err)
	}
	if len(rounds) != 1 {
		t.Fatalf("restored round count = %d, want 1", len(rounds))
	}
}
