package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-project-07"
)

func mustRegister(t *testing.T, p *impl.ProjectImpedimentCase, taskID, reason string, severity int, now int64) impl.CaseView {
	t.Helper()
	v, err := p.Register(taskID, reason, severity, now)
	if err != nil {
		t.Fatalf("Register returned error: %v", err)
	}
	return v
}

func mustResolvedCase(t *testing.T, taskID, reason string, now int64) (*impl.ProjectImpedimentCase, string) {
	t.Helper()
	p := impl.NewProjectImpedimentCase()
	v := mustRegister(t, p, taskID, reason, 2, now)
	if _, err := p.Grade(v.CaseID, 2, now+10); err != nil {
		t.Fatalf("Grade returned error: %v", err)
	}
	if _, err := p.Claim(v.CaseID, "alice", now+20); err != nil {
		t.Fatalf("Claim returned error: %v", err)
	}
	if _, err := p.MarkResolved(v.CaseID, now+30); err != nil {
		t.Fatalf("MarkResolved returned error: %v", err)
	}
	return p, v.CaseID
}

func TestRegisterCreatesCase(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	v := mustRegister(t, p, "task-1", "vendor-api", 2, 1000)
	if v.CaseID == "" {
		t.Fatal("CaseID must not be empty")
	}
	if v.State != impl.CaseRegistered {
		t.Fatalf("state = %v, want registered", v.State)
	}
	if v.Severity != 2 {
		t.Fatalf("severity = %d, want 2", v.Severity)
	}
	if v.Deadline != 1000+impl.SeverityTwoWindowSeconds {
		t.Fatalf("deadline = %d, want %d", v.Deadline, 1000+impl.SeverityTwoWindowSeconds)
	}
	status, err := p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if !status.Blocked {
		t.Fatal("task must be blocked after registration")
	}
	if status.ActiveCases != 1 {
		t.Fatalf("active cases = %d, want 1", status.ActiveCases)
	}
}

func TestRegisterSameReasonReturnsExisting(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	first := mustRegister(t, p, "task-1", "vendor-api", 2, 1000)
	second := mustRegister(t, p, "task-1", "vendor-api", 3, 2000)
	if first.CaseID != second.CaseID {
		t.Fatalf("case IDs differ: %q vs %q", first.CaseID, second.CaseID)
	}
	if got := len(p.ActiveCases("task-1")); got != 1 {
		t.Fatalf("active cases = %d, want 1", got)
	}
}

func TestRegisterDifferentReasonsAllowed(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	first := mustRegister(t, p, "task-1", "vendor-api", 1, 1000)
	second := mustRegister(t, p, "task-1", "missing-artifact", 2, 1100)
	if first.CaseID == second.CaseID {
		t.Fatal("different reasons must create different cases")
	}
	if got := len(p.ActiveCases("task-1")); got != 2 {
		t.Fatalf("active cases = %d, want 2", got)
	}
	status, err := p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if !status.Blocked || status.ActiveCases != 2 {
		t.Fatalf("status = %+v, want blocked with 2 active cases", status)
	}
}

func TestGradeSetsDeadline(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	v := mustRegister(t, p, "task-1", "vendor-api", 1, 1000)
	if v.Deadline != 1000+impl.SeverityOneWindowSeconds {
		t.Fatalf("registered deadline = %d, want %d", v.Deadline, 1000+impl.SeverityOneWindowSeconds)
	}
	graded, err := p.Grade(v.CaseID, 2, 2000)
	if err != nil {
		t.Fatalf("Grade returned error: %v", err)
	}
	if graded.State != impl.CaseGraded {
		t.Fatalf("state = %v, want graded", graded.State)
	}
	if graded.Severity != 2 {
		t.Fatalf("severity = %d, want 2", graded.Severity)
	}
	if graded.Deadline != 2000+impl.SeverityTwoWindowSeconds {
		t.Fatalf("deadline = %d, want %d", graded.Deadline, 2000+impl.SeverityTwoWindowSeconds)
	}
}

func TestClaimMovesToInProgress(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	v := mustRegister(t, p, "task-1", "vendor-api", 2, 1000)
	graded, err := p.Grade(v.CaseID, 2, 2000)
	if err != nil {
		t.Fatalf("Grade returned error: %v", err)
	}
	claimed, err := p.Claim(v.CaseID, "alice", 3000)
	if err != nil {
		t.Fatalf("Claim returned error: %v", err)
	}
	if claimed.State != impl.CaseInProgress {
		t.Fatalf("state = %v, want in progress", claimed.State)
	}
	if claimed.Owner != "alice" {
		t.Fatalf("owner = %q, want alice", claimed.Owner)
	}
	if claimed.Deadline != graded.Deadline {
		t.Fatalf("deadline = %d, want unchanged %d", claimed.Deadline, graded.Deadline)
	}
}

func TestResolvedStillBlocksTask(t *testing.T) {
	p, caseID := mustResolvedCase(t, "task-1", "vendor-api", 1000)
	v, err := p.Case(caseID)
	if err != nil {
		t.Fatalf("Case returned error: %v", err)
	}
	if v.State != impl.CaseResolved {
		t.Fatalf("state = %v, want resolved", v.State)
	}
	status, err := p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if !status.Blocked {
		t.Fatal("task must remain blocked after processing is resolved")
	}
	if status.PendingVerification != 1 {
		t.Fatalf("pending verification = %d, want 1", status.PendingVerification)
	}
}

func TestVerificationRequiresEvidence(t *testing.T) {
	p, caseID := mustResolvedCase(t, "task-1", "vendor-api", 1000)
	_, err := p.SubmitVerification(caseID, "   ", 5000)
	if !errors.Is(err, impl.ErrEvidenceRequired) {
		t.Fatalf("error = %v, want ErrEvidenceRequired", err)
	}
	v, err := p.Case(caseID)
	if err != nil {
		t.Fatalf("Case returned error: %v", err)
	}
	if v.State != impl.CaseResolved {
		t.Fatalf("state = %v, want resolved after rejected verification", v.State)
	}
	status, err := p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if !status.Blocked {
		t.Fatal("task must stay blocked when verification has no evidence")
	}
}

func TestVerificationReleasesTask(t *testing.T) {
	p, caseID := mustResolvedCase(t, "task-1", "vendor-api", 1000)
	v, err := p.SubmitVerification(caseID, "photo-1", 5000)
	if err != nil {
		t.Fatalf("SubmitVerification returned error: %v", err)
	}
	if v.State != impl.CaseVerified {
		t.Fatalf("state = %v, want verified", v.State)
	}
	if v.Evidence != "photo-1" {
		t.Fatalf("evidence = %q, want photo-1", v.Evidence)
	}
	status, err := p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if status.Blocked {
		t.Fatal("task must be released after verification")
	}
	if status.VerifiedCases != 1 {
		t.Fatalf("verified cases = %d, want 1", status.VerifiedCases)
	}
}

func TestDuplicateVerificationIdempotent(t *testing.T) {
	p, caseID := mustResolvedCase(t, "task-1", "vendor-api", 1000)
	if _, err := p.SubmitVerification(caseID, "photo-1", 5000); err != nil {
		t.Fatalf("first verification returned error: %v", err)
	}
	v, err := p.SubmitVerification(caseID, "photo-1", 6000)
	if err != nil {
		t.Fatalf("duplicate verification returned error: %v", err)
	}
	if v.State != impl.CaseVerified {
		t.Fatalf("state = %v, want verified", v.State)
	}
	if v.Evidence != "photo-1" {
		t.Fatalf("evidence = %q, want photo-1", v.Evidence)
	}
	if v.Escalations != 0 {
		t.Fatalf("escalations = %d, want 0", v.Escalations)
	}
}

func TestCloseAfterVerified(t *testing.T) {
	p, caseID := mustResolvedCase(t, "task-1", "vendor-api", 1000)
	if _, err := p.SubmitVerification(caseID, "photo-1", 5000); err != nil {
		t.Fatalf("SubmitVerification returned error: %v", err)
	}
	v, err := p.Close(caseID, 6000)
	if err != nil {
		t.Fatalf("Close returned error: %v", err)
	}
	if v.State != impl.CaseClosed {
		t.Fatalf("state = %v, want closed", v.State)
	}
	status, err := p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if status.Blocked {
		t.Fatal("task must not be blocked after case closed")
	}
	if status.ClosedCases != 1 {
		t.Fatalf("closed cases = %d, want 1", status.ClosedCases)
	}
	if status.ActiveCases != 0 {
		t.Fatalf("active cases = %d, want 0", status.ActiveCases)
	}
}

func TestScanDueEscalatesOnce(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	v := mustRegister(t, p, "task-1", "vendor-api", 1, 0)
	if v.Deadline != impl.SeverityOneWindowSeconds {
		t.Fatalf("deadline = %d, want %d", v.Deadline, impl.SeverityOneWindowSeconds)
	}
	escalations, err := p.ScanDue(impl.SeverityOneWindowSeconds)
	if err != nil {
		t.Fatalf("ScanDue returned error: %v", err)
	}
	if len(escalations) != 1 {
		t.Fatalf("escalations = %d, want 1", len(escalations))
	}
	if escalations[0].FromSeverity != 1 || escalations[0].ToSeverity != 2 {
		t.Fatalf("escalation = %+v, want 1 -> 2", escalations[0])
	}
	wantDeadline := impl.SeverityOneWindowSeconds + impl.SeverityTwoWindowSeconds
	if escalations[0].NewDeadline != wantDeadline {
		t.Fatalf("new deadline = %d, want %d", escalations[0].NewDeadline, wantDeadline)
	}
	again, err := p.ScanDue(impl.SeverityOneWindowSeconds)
	if err != nil {
		t.Fatalf("second ScanDue returned error: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("second scan escalations = %d, want 0", len(again))
	}
	after, err := p.Case(v.CaseID)
	if err != nil {
		t.Fatalf("Case returned error: %v", err)
	}
	if after.Severity != 2 || after.Escalations != 1 {
		t.Fatalf("case = %+v, want severity 2 with 1 escalation", after)
	}
	if after.Deadline != wantDeadline {
		t.Fatalf("deadline = %d, want unchanged %d", after.Deadline, wantDeadline)
	}
}

func TestEscalationStopsAtHighestSeverity(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	v := mustRegister(t, p, "task-1", "vendor-api", 1, 0)
	if _, err := p.ScanDue(impl.SeverityOneWindowSeconds); err != nil {
		t.Fatalf("first ScanDue returned error: %v", err)
	}
	if _, err := p.ScanDue(impl.SeverityOneWindowSeconds + impl.SeverityTwoWindowSeconds); err != nil {
		t.Fatalf("second ScanDue returned error: %v", err)
	}
	third, err := p.ScanDue(impl.SeverityOneWindowSeconds + impl.SeverityTwoWindowSeconds + impl.SeverityThreeWindowSeconds)
	if err != nil {
		t.Fatalf("third ScanDue returned error: %v", err)
	}
	if len(third) != 0 {
		t.Fatalf("third scan escalations = %d, want 0", len(third))
	}
	after, err := p.Case(v.CaseID)
	if err != nil {
		t.Fatalf("Case returned error: %v", err)
	}
	if after.Severity != impl.MaxSeverity {
		t.Fatalf("severity = %d, want %d", after.Severity, impl.MaxSeverity)
	}
	if after.Escalations != impl.MaxEscalations {
		t.Fatalf("escalations = %d, want %d", after.Escalations, impl.MaxEscalations)
	}
}

func TestMultipleCasesNeedAllVerified(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	first := mustRegister(t, p, "task-1", "vendor-api", 2, 1000)
	second := mustRegister(t, p, "task-1", "missing-artifact", 2, 1100)
	for _, id := range []string{first.CaseID, second.CaseID} {
		if _, err := p.Grade(id, 2, 2000); err != nil {
			t.Fatalf("Grade(%s) returned error: %v", id, err)
		}
		if _, err := p.Claim(id, "alice", 2100); err != nil {
			t.Fatalf("Claim(%s) returned error: %v", id, err)
		}
		if _, err := p.MarkResolved(id, 2200); err != nil {
			t.Fatalf("MarkResolved(%s) returned error: %v", id, err)
		}
	}
	if _, err := p.SubmitVerification(first.CaseID, "photo-1", 3000); err != nil {
		t.Fatalf("first verification returned error: %v", err)
	}
	status, err := p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if !status.Blocked {
		t.Fatal("task must stay blocked while another case is unverified")
	}
	if _, err := p.SubmitVerification(second.CaseID, "photo-2", 3100); err != nil {
		t.Fatalf("second verification returned error: %v", err)
	}
	status, err = p.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if status.Blocked {
		t.Fatal("task must be released when all cases are verified")
	}
}

func TestSnapshotRestoreResumesClock(t *testing.T) {
	p := impl.NewProjectImpedimentCase()
	v := mustRegister(t, p, "task-1", "vendor-api", 1, 0)
	if _, err := p.ScanDue(impl.SeverityOneWindowSeconds); err != nil {
		t.Fatalf("first ScanDue returned error: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewProjectImpedimentCase()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	after, err := restored.Case(v.CaseID)
	if err != nil {
		t.Fatalf("restored Case returned error: %v", err)
	}
	if after.Severity != 2 || after.Escalations != 1 {
		t.Fatalf("restored case = %+v, want severity 2 with 1 escalation", after)
	}
	escalations, err := restored.ScanDue(impl.SeverityOneWindowSeconds + impl.SeverityTwoWindowSeconds)
	if err != nil {
		t.Fatalf("restored ScanDue returned error: %v", err)
	}
	if len(escalations) != 1 || escalations[0].ToSeverity != 3 {
		t.Fatalf("restored escalation = %+v, want single escalation to 3", escalations)
	}
	status, err := restored.TaskStatus("task-1")
	if err != nil {
		t.Fatalf("TaskStatus returned error: %v", err)
	}
	if !status.Blocked {
		t.Fatal("restored task must remain blocked")
	}
}

func TestResolvedCaseDoesNotEscalate(t *testing.T) {
	p, caseID := mustResolvedCase(t, "task-1", "vendor-api", 1000)
	v, err := p.Case(caseID)
	if err != nil {
		t.Fatalf("Case returned error: %v", err)
	}
	escalations, err := p.ScanDue(v.Deadline + 1)
	if err != nil {
		t.Fatalf("ScanDue returned error: %v", err)
	}
	if len(escalations) != 0 {
		t.Fatalf("escalations = %+v, want none for a resolved case", escalations)
	}
	after, err := p.Case(caseID)
	if err != nil {
		t.Fatalf("Case after scan returned error: %v", err)
	}
	if after.Severity != v.Severity || after.Escalations != 0 {
		t.Fatalf("case after scan = %+v, want severity and escalations unchanged", after)
	}
	if after.State != impl.CaseResolved {
		t.Fatalf("state = %v, want resolved", after.State)
	}
}
