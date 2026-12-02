package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-10"
)

var privacyBase = time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC)

func newAgreementGate(t *testing.T) *impl.PrivacyProcessingAgreementGate {
	t.Helper()
	return impl.NewPrivacyProcessingAgreementGate(impl.AgreementConfig{
		RequiredAttachments: map[string][]string{
			"scope-a": {"att-1", "att-2"},
		},
		ClauseSets: map[int][]string{},
	})
}

func registerBaseClauseSet(t *testing.T, g *impl.PrivacyProcessingAgreementGate) {
	t.Helper()
	if err := g.RegisterClauseSet(1, []string{"c1", "c2", "c3"}); err != nil {
		t.Fatalf("RegisterClauseSet error: %v", err)
	}
}

func completeAttachments() []impl.AttachmentRef {
	return []impl.AttachmentRef{
		{AttachmentID: "att-1", ClauseID: "c1"},
		{AttachmentID: "att-2", ClauseID: "c2"},
	}
}

func mustCreateAgreement(t *testing.T, g *impl.PrivacyProcessingAgreementGate, agreementID string, attachments []impl.AttachmentRef) impl.ProcessorAgreement {
	t.Helper()
	a, err := g.CreateAgreement(impl.AgreementSpec{
		AgreementID:      agreementID,
		ProcessorID:      "proc-1",
		BusinessScope:    "scope-a",
		ClauseSetVersion: 1,
		EffectiveUntil:   privacyBase.Add(24 * time.Hour),
		Attachments:      attachments,
	})
	if err != nil {
		t.Fatalf("CreateAgreement(%q) error: %v", agreementID, err)
	}
	return a
}

func mustSubmitAgreement(t *testing.T, g *impl.PrivacyProcessingAgreementGate, agreementID string) impl.ProcessorAgreement {
	t.Helper()
	a, err := g.SubmitForSignature(agreementID)
	if err != nil {
		t.Fatalf("SubmitForSignature(%q) error: %v", agreementID, err)
	}
	return a
}

func mustSignAgreement(t *testing.T, g *impl.PrivacyProcessingAgreementGate, agreementID string) impl.ProcessorAgreement {
	t.Helper()
	mustSubmitAgreement(t, g, agreementID)
	a, err := g.Sign(agreementID)
	if err != nil {
		t.Fatalf("Sign(%q) error: %v", agreementID, err)
	}
	return a
}

func TestRegisterClauseSetBecomesCurrent(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	cs, err := g.CurrentClauseSet()
	if err != nil {
		t.Fatalf("CurrentClauseSet error: %v", err)
	}
	if cs.Version != 1 || len(cs.ClauseIDs) != 3 {
		t.Fatalf("current clause set = %+v, want version 1 with three clauses", cs)
	}
	if err := g.RegisterClauseSet(1, []string{"c1"}); !errors.Is(err, impl.ErrClauseSetStale) {
		t.Fatalf("re-register version error = %v, want %v", err, impl.ErrClauseSetStale)
	}
	if err := g.RegisterClauseSet(0, []string{"c1"}); !errors.Is(err, impl.ErrClauseSetStale) {
		t.Fatalf("zero version error = %v, want %v", err, impl.ErrClauseSetStale)
	}
}

func TestCreateAgreementStartsDraft(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	a := mustCreateAgreement(t, g, "ag-1", []impl.AttachmentRef{{AttachmentID: "att-1", ClauseID: "c1"}})
	if a.State != impl.AgreementStateDraft || a.ClauseSetVersion != 1 {
		t.Fatalf("draft agreement = %+v, want draft on clause set 1", a)
	}
	if _, err := g.CreateAgreement(impl.AgreementSpec{
		AgreementID:      "ag-1",
		ProcessorID:      "proc-1",
		BusinessScope:    "scope-a",
		ClauseSetVersion: 1,
		EffectiveUntil:   privacyBase.Add(24 * time.Hour),
	}); !errors.Is(err, impl.ErrAgreementExists) {
		t.Fatalf("duplicate agreement error = %v, want %v", err, impl.ErrAgreementExists)
	}
	pending := mustSubmitAgreement(t, g, "ag-1")
	if pending.State != impl.AgreementStatePending {
		t.Fatalf("submitted agreement = %+v, want pending signature", pending)
	}
	mustCreateAgreement(t, g, "ag-2", completeAttachments())
	if _, err := g.Sign("ag-2"); !errors.Is(err, impl.ErrAgreementState) {
		t.Fatalf("sign draft agreement error = %v, want %v", err, impl.ErrAgreementState)
	}
}

func TestSignRejectsMissingAttachment(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", []impl.AttachmentRef{{AttachmentID: "att-1", ClauseID: "c1"}})
	mustSubmitAgreement(t, g, "ag-1")
	if _, err := g.Sign("ag-1"); !errors.Is(err, impl.ErrMissingAttachment) {
		t.Fatalf("sign missing attachment error = %v, want %v", err, impl.ErrMissingAttachment)
	}
	a, ok := g.AgreementState("ag-1")
	if !ok || a.State != impl.AgreementStatePending {
		t.Fatalf("agreement after rejected sign = %+v ok=%v, want pending signature", a, ok)
	}
}

func TestSignRejectsUnknownClause(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", []impl.AttachmentRef{
		{AttachmentID: "att-1", ClauseID: "c1"},
		{AttachmentID: "att-2", ClauseID: "c9"},
	})
	mustSubmitAgreement(t, g, "ag-1")
	if _, err := g.Sign("ag-1"); !errors.Is(err, impl.ErrUnknownClause) {
		t.Fatalf("sign unknown clause error = %v, want %v", err, impl.ErrUnknownClause)
	}
}

func TestSignRejectsStaleClauseSet(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustSubmitAgreement(t, g, "ag-1")
	if err := g.RegisterClauseSet(2, []string{"c1", "c2", "c3", "c4"}); err != nil {
		t.Fatalf("RegisterClauseSet v2 error: %v", err)
	}
	if _, err := g.Sign("ag-1"); !errors.Is(err, impl.ErrClauseSetStale) {
		t.Fatalf("sign stale agreement error = %v, want %v", err, impl.ErrClauseSetStale)
	}
}

func TestSignFreezesAgreementContent(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	signed := mustSignAgreement(t, g, "ag-1")
	if signed.State != impl.AgreementStateEffective || len(signed.Attachments) != 2 {
		t.Fatalf("signed agreement = %+v, want effective with two attachments", signed)
	}
	if _, err := g.AddAttachment("ag-1", "att-3", "c3"); !errors.Is(err, impl.ErrAgreementSigned) {
		t.Fatalf("add after sign error = %v, want %v", err, impl.ErrAgreementSigned)
	}
	a, ok := g.AgreementState("ag-1")
	if !ok || len(a.Attachments) != 2 {
		t.Fatalf("agreement after add attempt = %+v ok=%v, want two attachments", a, ok)
	}
}

func TestSignSucceedsEffective(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	signed := mustSignAgreement(t, g, "ag-1")
	if !signed.SignedAt.Equal(privacyBase) {
		t.Fatalf("signed at %v, want %v", signed.SignedAt, privacyBase)
	}
	if len(signed.FrozenClauseIDs) != 3 {
		t.Fatalf("frozen clauses = %+v, want all three clauses", signed.FrozenClauseIDs)
	}
	if !signed.EffectiveUntil.Equal(privacyBase.Add(24 * time.Hour)) {
		t.Fatalf("effective until = %v, want %v", signed.EffectiveUntil, privacyBase.Add(24*time.Hour))
	}
	audit := g.AuditLog("ag-1")
	signedAudit := false
	for _, entry := range audit {
		if entry.Action == "signed" {
			signedAudit = true
		}
	}
	if !signedAudit {
		t.Fatalf("audit log = %+v, want a signed entry", audit)
	}
}

func TestSecondEffectiveAgreementConflicts(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustCreateAgreement(t, g, "ag-2", completeAttachments())
	mustSignAgreement(t, g, "ag-1")
	mustSubmitAgreement(t, g, "ag-2")
	if _, err := g.Sign("ag-2"); !errors.Is(err, impl.ErrAgreementConflict) {
		t.Fatalf("second sign error = %v, want %v", err, impl.ErrAgreementConflict)
	}
}

func TestAdmitActivityWithoutAgreementBlocked(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	activity, err := g.AdmitActivity("act-1", "proc-1", "scope-a")
	if err != nil {
		t.Fatalf("AdmitActivity without agreement error: %v", err)
	}
	if activity.State != impl.ActivityStateBlocked || activity.BlockReason == "" {
		t.Fatalf("activity without agreement = %+v, want blocked with reason", activity)
	}
}

func TestAdmitAndCompleteActivity(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustSignAgreement(t, g, "ag-1")
	activity, err := g.AdmitActivity("act-1", "proc-1", "scope-a")
	if err != nil {
		t.Fatalf("AdmitActivity error: %v", err)
	}
	if activity.State != impl.ActivityStateAdmitted || activity.AgreementID != "ag-1" {
		t.Fatalf("admitted activity = %+v, want admitted on ag-1", activity)
	}
	completed, err := g.CompleteActivity("act-1")
	if err != nil {
		t.Fatalf("CompleteActivity error: %v", err)
	}
	if completed.State != impl.ActivityStateCompleted || !completed.CompletedAt.Equal(privacyBase) {
		t.Fatalf("completed activity = %+v, want completed at %v", completed, privacyBase)
	}
}

func TestExpiryBlocksNewActivity(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustSignAgreement(t, g, "ag-1")
	later := privacyBase.Add(25 * time.Hour)
	g.SetNow(later)
	expired, err := g.ExpireAgreements(later)
	if err != nil {
		t.Fatalf("ExpireAgreements error: %v", err)
	}
	if expired != 1 {
		t.Fatalf("expired count = %d, want 1", expired)
	}
	activity, err := g.AdmitActivity("act-1", "proc-1", "scope-a")
	if err != nil {
		t.Fatalf("AdmitActivity after expiry error: %v", err)
	}
	if activity.State != impl.ActivityStateBlocked {
		t.Fatalf("activity after expiry = %+v, want blocked", activity)
	}
}

func TestAdmittedBeforeExpiryCanComplete(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustSignAgreement(t, g, "ag-1")
	if _, err := g.AdmitActivity("act-1", "proc-1", "scope-a"); err != nil {
		t.Fatalf("AdmitActivity error: %v", err)
	}
	later := privacyBase.Add(25 * time.Hour)
	g.SetNow(later)
	if _, err := g.ExpireAgreements(later); err != nil {
		t.Fatalf("ExpireAgreements error: %v", err)
	}
	completed, err := g.CompleteActivity("act-1")
	if err != nil {
		t.Fatalf("CompleteActivity after expiry error: %v", err)
	}
	if completed.State != impl.ActivityStateCompleted {
		t.Fatalf("activity after expiry = %+v, want completed", completed)
	}
}

func TestResignDoesNotRestoreBlockedActivity(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustSignAgreement(t, g, "ag-1")
	later := privacyBase.Add(25 * time.Hour)
	g.SetNow(later)
	if _, err := g.ExpireAgreements(later); err != nil {
		t.Fatalf("ExpireAgreements error: %v", err)
	}
	blocked, err := g.AdmitActivity("act-1", "proc-1", "scope-a")
	if err != nil {
		t.Fatalf("AdmitActivity blocked error: %v", err)
	}
	if blocked.State != impl.ActivityStateBlocked {
		t.Fatalf("activity before resign = %+v, want blocked", blocked)
	}
	a, err := g.CreateAgreement(impl.AgreementSpec{
		AgreementID:      "ag-2",
		ProcessorID:      "proc-1",
		BusinessScope:    "scope-a",
		ClauseSetVersion: 1,
		EffectiveUntil:   privacyBase.Add(72 * time.Hour),
		Attachments:      completeAttachments(),
	})
	if err != nil {
		t.Fatalf("CreateAgreement ag-2 error: %v", err)
	}
	if a.State != impl.AgreementStateDraft {
		t.Fatalf("new agreement state = %q, want draft", a.State)
	}
	if _, err := g.Sign("ag-2"); err != nil {
		t.Fatalf("Sign ag-2 error: %v", err)
	}
	if _, err := g.AdmitActivity("act-2", "proc-1", "scope-a"); err != nil {
		t.Fatalf("AdmitActivity after resign error: %v", err)
	}
	if _, err := g.CompleteActivity("act-1"); !errors.Is(err, impl.ErrActivityBlocked) {
		t.Fatalf("complete blocked activity error = %v, want %v", err, impl.ErrActivityBlocked)
	}
}

func TestRevokeBlocksNewActivityAndAudits(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustSignAgreement(t, g, "ag-1")
	revoked, err := g.Revoke("ag-1", "processor breach")
	if err != nil {
		t.Fatalf("Revoke error: %v", err)
	}
	if revoked.State != impl.AgreementStateRevoked || revoked.RevokeReason != "processor breach" {
		t.Fatalf("revoked agreement = %+v, want revoked with reason", revoked)
	}
	audit := g.AuditLog("ag-1")
	found := false
	for _, entry := range audit {
		if entry.Action == "revoked" && entry.Reason == "processor breach" {
			found = true
		}
	}
	if !found {
		t.Fatalf("audit log = %+v, want revoked entry with reason", audit)
	}
	activity, err := g.AdmitActivity("act-1", "proc-1", "scope-a")
	if err != nil {
		t.Fatalf("AdmitActivity after revoke error: %v", err)
	}
	if activity.State != impl.ActivityStateBlocked {
		t.Fatalf("activity after revoke = %+v, want blocked", activity)
	}
}

func TestSnapshotRestoreKeepsAgreements(t *testing.T) {
	g := newAgreementGate(t)
	g.SetNow(privacyBase)
	registerBaseClauseSet(t, g)
	mustCreateAgreement(t, g, "ag-1", completeAttachments())
	mustSignAgreement(t, g, "ag-1")
	if _, err := g.AdmitActivity("act-1", "proc-1", "scope-a"); err != nil {
		t.Fatalf("AdmitActivity error: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newAgreementGate(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	a, ok := restored.AgreementState("ag-1")
	if !ok || a.State != impl.AgreementStateEffective {
		t.Fatalf("restored agreement = %+v ok=%v, want effective", a, ok)
	}
	activities := restored.Activities("proc-1", "scope-a")
	if len(activities) != 1 || activities[0].State != impl.ActivityStateAdmitted {
		t.Fatalf("restored activities = %+v, want one admitted", activities)
	}
	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want %v", err, impl.ErrBadSnapshot)
	}
}
