package task

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-10"
)

var privacyHardBase = time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC)

func privacyHardGate(t *testing.T) *impl.PrivacyProcessingAgreementGate {
	t.Helper()
	return impl.NewPrivacyProcessingAgreementGate(impl.AgreementConfig{
		RequiredAttachments: map[string][]string{
			"scope-a": {"att-1", "att-2"},
			"scope-b": {"att-b1"},
		},
	})
}

func privacyHardRegisterV1(t *testing.T, g *impl.PrivacyProcessingAgreementGate) {
	t.Helper()
	if err := g.RegisterClauseSet(1, []string{"c1", "c2", "c3"}); err != nil {
		t.Fatalf("RegisterClauseSet v1: %v", err)
	}
}

func privacyHardCompleteAttachments() []impl.AttachmentRef {
	return []impl.AttachmentRef{
		{AttachmentID: "att-1", ClauseID: "c1"},
		{AttachmentID: "att-2", ClauseID: "c2"},
	}
}

func privacyHardCreate(t *testing.T, g *impl.PrivacyProcessingAgreementGate, id, processor, scope string, version int, until time.Time, attachments []impl.AttachmentRef) impl.ProcessorAgreement {
	t.Helper()
	a, err := g.CreateAgreement(impl.AgreementSpec{
		AgreementID:      id,
		ProcessorID:      processor,
		BusinessScope:    scope,
		ClauseSetVersion: version,
		EffectiveUntil:   until,
		Attachments:      attachments,
	})
	if err != nil {
		t.Fatalf("CreateAgreement(%s): %v", id, err)
	}
	return a
}

func privacyHardSubmitSign(t *testing.T, g *impl.PrivacyProcessingAgreementGate, id string) impl.ProcessorAgreement {
	t.Helper()
	if _, err := g.SubmitForSignature(id); err != nil {
		t.Fatalf("SubmitForSignature(%s): %v", id, err)
	}
	a, err := g.Sign(id)
	if err != nil {
		t.Fatalf("Sign(%s): %v", id, err)
	}
	return a
}

func TestPrivacyHardRegisterRulesAndCopy(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)

	if err := g.RegisterClauseSet(1, []string{"c1", "c1"}); !errors.Is(err, impl.ErrInvalidClauseSet) {
		t.Fatalf("duplicate clause error = %v, want ErrInvalidClauseSet", err)
	}
	if _, err := g.CurrentClauseSet(); !errors.Is(err, impl.ErrClauseSetNotFound) {
		t.Fatalf("CurrentClauseSet before registration error = %v, want ErrClauseSetNotFound", err)
	}

	privacyHardRegisterV1(t, g)
	if err := g.RegisterClauseSet(1, []string{"c1"}); !errors.Is(err, impl.ErrClauseSetStale) {
		t.Fatalf("re-register v1 error = %v, want ErrClauseSetStale", err)
	}
	if err := g.RegisterClauseSet(0, []string{"c1"}); !errors.Is(err, impl.ErrClauseSetStale) {
		t.Fatalf("v0 error = %v, want ErrClauseSetStale", err)
	}
	if err := g.RegisterClauseSet(2, []string{"c1", "c2", "c2"}); !errors.Is(err, impl.ErrInvalidClauseSet) {
		t.Fatalf("duplicate in v2 error = %v, want ErrInvalidClauseSet", err)
	}
	if err := g.RegisterClauseSet(2, []string{"c1", "c2", "c4"}); err != nil {
		t.Fatalf("register v2: %v", err)
	}
	if err := g.RegisterClauseSet(1, []string{"old"}); !errors.Is(err, impl.ErrClauseSetStale) {
		t.Fatalf("register older v1 after v2 error = %v, want ErrClauseSetStale", err)
	}

	current, err := g.CurrentClauseSet()
	if err != nil {
		t.Fatalf("CurrentClauseSet: %v", err)
	}
	if current.Version != 2 || len(current.ClauseIDs) != 3 {
		t.Fatalf("current = %+v, want v2 with 3 clauses", current)
	}
	current.ClauseIDs[0] = "MUTATED"
	again, _ := g.CurrentClauseSet()
	if again.ClauseIDs[0] != "c1" {
		t.Fatalf("CurrentClauseSet returned a shared slice: %+v", again.ClauseIDs)
	}
}

func TestPrivacyHardCreateValidation(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	future := privacyHardBase.Add(24 * time.Hour)

	invalid := []impl.AgreementSpec{
		{AgreementID: "", ProcessorID: "p", BusinessScope: "scope-a", ClauseSetVersion: 1, EffectiveUntil: future},
		{AgreementID: "a", ProcessorID: "", BusinessScope: "scope-a", ClauseSetVersion: 1, EffectiveUntil: future},
		{AgreementID: "a", ProcessorID: "p", BusinessScope: "", ClauseSetVersion: 1, EffectiveUntil: future},
		{AgreementID: "a", ProcessorID: "p", BusinessScope: "scope-a", ClauseSetVersion: 1, EffectiveUntil: time.Time{}},
	}
	for i, spec := range invalid {
		if _, err := g.CreateAgreement(spec); !errors.Is(err, impl.ErrInvalidAgreement) {
			t.Fatalf("invalid spec #%d error = %v, want ErrInvalidAgreement", i, err)
		}
	}
	if _, err := g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "stale-ver", ProcessorID: "p", BusinessScope: "scope-a",
		ClauseSetVersion: 2, EffectiveUntil: future,
	}); !errors.Is(err, impl.ErrClauseSetStale) {
		t.Fatalf("wrong version at create error = %v, want ErrClauseSetStale", err)
	}

	created := privacyHardCreate(t, g, "a1", "p", "scope-a", 1, future, nil)
	if created.State != impl.AgreementStateDraft {
		t.Fatalf("new agreement state = %q, want draft", created.State)
	}
	if _, err := g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "a1", ProcessorID: "p", BusinessScope: "scope-a",
		ClauseSetVersion: 1, EffectiveUntil: future,
	}); !errors.Is(err, impl.ErrAgreementExists) {
		t.Fatalf("duplicate create error = %v, want ErrAgreementExists", err)
	}
	stored, ok := g.AgreementState("a1")
	if !ok || stored.State != impl.AgreementStateDraft {
		t.Fatalf("stored agreement = %+v ok=%v, want draft", stored, ok)
	}
}

func TestPrivacyHardAttachmentLifecycle(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "ag", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), nil)

	updated, err := g.AddAttachment("ag", "att-1", "c1")
	if err != nil || len(updated.Attachments) != 1 {
		t.Fatalf("AddAttachment att-1: %+v err=%v", updated, err)
	}
	if _, err := g.AddAttachment("ag", "att-1", "c2"); !errors.Is(err, impl.ErrAttachmentExists) {
		t.Fatalf("duplicate attachment error = %v, want ErrAttachmentExists", err)
	}
	if _, err := g.AddAttachment("ag", "att-2", "c2"); err != nil {
		t.Fatalf("AddAttachment att-2: %v", err)
	}
	if _, err := g.RemoveAttachment("ag", "att-missing"); !errors.Is(err, impl.ErrAttachmentNotFound) {
		t.Fatalf("remove missing error = %v, want ErrAttachmentNotFound", err)
	}
	removed, err := g.RemoveAttachment("ag", "att-1")
	if err != nil || len(removed.Attachments) != 1 || removed.Attachments[0].AttachmentID != "att-2" {
		t.Fatalf("RemoveAttachment att-1: %+v err=%v", removed, err)
	}
	if _, err := g.RemoveAttachment("ag", "att-1"); !errors.Is(err, impl.ErrAttachmentNotFound) {
		t.Fatalf("remove already removed error = %v, want ErrAttachmentNotFound", err)
	}
	if _, err := g.AddAttachment("ghost", "att-1", "c1"); !errors.Is(err, impl.ErrAgreementNotFound) {
		t.Fatalf("add to missing agreement error = %v, want ErrAgreementNotFound", err)
	}

	pending, err := g.SubmitForSignature("ag")
	if err != nil || pending.State != impl.AgreementStatePending {
		t.Fatalf("submit: %+v err=%v", pending, err)
	}
	again, err := g.SubmitForSignature("ag")
	if err != nil || again.State != impl.AgreementStatePending {
		t.Fatalf("repeat submit: %+v err=%v", again, err)
	}
	if _, err := g.AddAttachment("ag", "att-3", "c3"); !errors.Is(err, impl.ErrAgreementState) {
		t.Fatalf("add on pending error = %v, want ErrAgreementState", err)
	}
	if _, err := g.RemoveAttachment("ag", "att-2"); !errors.Is(err, impl.ErrAgreementState) {
		t.Fatalf("remove on pending error = %v, want ErrAgreementState", err)
	}

	// The pending list now only has att-2, so signing still fails completeness.
	if _, err := g.Sign("ag"); !errors.Is(err, impl.ErrMissingAttachment) {
		t.Fatalf("sign incomplete pending error = %v, want ErrMissingAttachment", err)
	}
	state, _ := g.AgreementState("ag")
	if state.State != impl.AgreementStatePending {
		t.Fatalf("state after failed sign = %q, want pending", state.State)
	}
}

func TestPrivacyHardFreezeImmutabilityAndAudit(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "ag", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	signed := privacyHardSubmitSign(t, g, "ag")
	if signed.State != impl.AgreementStateEffective || !signed.SignedAt.Equal(privacyHardBase) {
		t.Fatalf("signed = %+v", signed)
	}
	if len(signed.FrozenClauseIDs) != 3 || signed.FrozenClauseIDs[2] != "c3" {
		t.Fatalf("frozen clauses = %+v, want c1 c2 c3", signed.FrozenClauseIDs)
	}

	// A new clause-set revision drops c3; the frozen agreement must not move.
	if err := g.RegisterClauseSet(2, []string{"c1", "c2", "c4"}); err != nil {
		t.Fatalf("register v2: %v", err)
	}
	stored, _ := g.AgreementState("ag")
	if len(stored.FrozenClauseIDs) != 3 || stored.FrozenClauseIDs[2] != "c3" {
		t.Fatalf("frozen clauses changed after revision: %+v", stored.FrozenClauseIDs)
	}
	if len(stored.Attachments) != 2 {
		t.Fatalf("frozen attachments = %d, want 2", len(stored.Attachments))
	}
	if _, err := g.AddAttachment("ag", "att-3", "c3"); !errors.Is(err, impl.ErrAgreementSigned) {
		t.Fatalf("add after sign error = %v, want ErrAgreementSigned", err)
	}
	if _, err := g.RemoveAttachment("ag", "att-1"); !errors.Is(err, impl.ErrAgreementSigned) {
		t.Fatalf("remove after sign error = %v, want ErrAgreementSigned", err)
	}
	after, _ := g.AgreementState("ag")
	if len(after.Attachments) != 2 {
		t.Fatalf("attachment list mutated after rejected ops: %+v", after.Attachments)
	}

	audit := g.AuditLog("ag")
	found := false
	for _, entry := range audit {
		if entry.Action == "signed" && entry.At.Equal(privacyHardBase) {
			found = true
		}
	}
	if !found {
		t.Fatalf("signed audit missing or wrong time: %+v", audit)
	}
}

func TestPrivacyHardConcurrentSignOnlyOneWins(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "solo", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	if _, err := g.SubmitForSignature("solo"); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var successes int64
	start := make(chan struct{})
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := g.Sign("solo"); err == nil {
				atomic.AddInt64(&successes, 1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if successes != 1 {
		t.Fatalf("same-agreement concurrent sign successes = %d, want 1", successes)
	}
	state, _ := g.AgreementState("solo")
	if state.State != impl.AgreementStateEffective {
		t.Fatalf("solo state = %q, want effective", state.State)
	}

	// Two distinct pending agreements for the same processor+scope raced.
	g2 := privacyHardGate(t)
	g2.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g2)
	privacyHardCreate(t, g2, "r1", "race", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardCreate(t, g2, "r2", "race", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	if _, err := g2.SubmitForSignature("r1"); err != nil {
		t.Fatal(err)
	}
	if _, err := g2.SubmitForSignature("r2"); err != nil {
		t.Fatal(err)
	}
	var crossOK int64
	start2 := make(chan struct{})
	for i := 0; i < 32; i++ {
		id := "r1"
		if i%2 == 0 {
			id = "r2"
		}
		wg.Add(1)
		go func(agreementID string) {
			defer wg.Done()
			<-start2
			if _, err := g2.Sign(agreementID); err == nil {
				atomic.AddInt64(&crossOK, 1)
			}
		}(id)
	}
	close(start2)
	wg.Wait()
	if crossOK != 1 {
		t.Fatalf("cross-agreement concurrent sign successes = %d, want 1", crossOK)
	}
	s1, _ := g2.AgreementState("r1")
	s2, _ := g2.AgreementState("r2")
	effectiveCount := 0
	if s1.State == impl.AgreementStateEffective {
		effectiveCount++
	}
	if s2.State == impl.AgreementStateEffective {
		effectiveCount++
	}
	if effectiveCount != 1 {
		t.Fatalf("effective agreements for race/scope-a = %d (r1=%s r2=%s), want 1", effectiveCount, s1.State, s2.State)
	}
}

func TestPrivacyHardActivityDuplicateAndScopeIsolation(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)

	blocked, err := g.AdmitActivity("a0", "p", "scope-a")
	if err != nil || blocked.State != impl.ActivityStateBlocked || blocked.BlockReason == "" {
		t.Fatalf("unmatched admit = %+v err=%v", blocked, err)
	}
	if _, err := g.AdmitActivity("a0", "p", "scope-a"); !errors.Is(err, impl.ErrActivityExists) {
		t.Fatalf("duplicate activity error = %v, want ErrActivityExists", err)
	}

	privacyHardCreate(t, g, "ga", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g, "ga")
	privacyHardCreate(t, g, "gb", "p", "scope-b", 1, privacyHardBase.Add(24*time.Hour), []impl.AttachmentRef{{AttachmentID: "att-b1", ClauseID: "c1"}})
	privacyHardSubmitSign(t, g, "gb")

	actA, err := g.AdmitActivity("x-a", "p", "scope-a")
	if err != nil || actA.State != impl.ActivityStateAdmitted || actA.AgreementID != "ga" {
		t.Fatalf("admit scope-a = %+v err=%v", actA, err)
	}
	actB, err := g.AdmitActivity("x-b", "p", "scope-b")
	if err != nil || actB.State != impl.ActivityStateAdmitted || actB.AgreementID != "gb" {
		t.Fatalf("admit scope-b = %+v err=%v", actB, err)
	}

	listA := g.Activities("p", "scope-a")
	if len(listA) != 2 { // blocked a0 + admitted x-a
		t.Fatalf("scope-a activities = %d, want 2: %+v", len(listA), listA)
	}
	for _, act := range listA {
		if act.BusinessScope != "scope-a" {
			t.Fatalf("scope filter leaked %+v", act)
		}
	}
	listB := g.Activities("p", "scope-b")
	if len(listB) != 1 || listB[0].ActivityID != "x-b" {
		t.Fatalf("scope-b activities = %+v, want only x-b", listB)
	}

	completed, err := g.CompleteActivity("x-a")
	if err != nil || completed.State != impl.ActivityStateCompleted || !completed.CompletedAt.Equal(privacyHardBase) {
		t.Fatalf("complete x-a = %+v err=%v", completed, err)
	}
	if _, err := g.CompleteActivity("missing"); !errors.Is(err, impl.ErrActivityNotFound) {
		t.Fatalf("complete missing activity error = %v, want ErrActivityNotFound", err)
	}
}

func TestPrivacyHardCompleteIdempotentAndBlocked(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "ag", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g, "ag")

	admitted, err := g.AdmitActivity("act", "p", "scope-a")
	if err != nil || admitted.State != impl.ActivityStateAdmitted {
		t.Fatalf("admit: %+v %v", admitted, err)
	}
	done, err := g.CompleteActivity("act")
	if err != nil || done.State != impl.ActivityStateCompleted {
		t.Fatalf("complete: %+v %v", done, err)
	}
	again, err := g.CompleteActivity("act")
	if err != nil || again.State != impl.ActivityStateCompleted || !again.CompletedAt.Equal(done.CompletedAt) {
		t.Fatalf("repeat complete = %+v err=%v, want same completed record", again, err)
	}

	blocked, err := g.AdmitActivity("blk", "p", "scope-z")
	if err != nil || blocked.State != impl.ActivityStateBlocked {
		t.Fatalf("blocked admit: %+v %v", blocked, err)
	}
	if _, err := g.CompleteActivity("blk"); !errors.Is(err, impl.ErrActivityBlocked) {
		t.Fatalf("complete blocked error = %v, want ErrActivityBlocked", err)
	}
	if _, err := g.CompleteActivity("blk"); !errors.Is(err, impl.ErrActivityBlocked) {
		t.Fatalf("repeat complete blocked error = %v, want ErrActivityBlocked", err)
	}
}

func TestPrivacyHardExpireBoundaryAndRegisteredCompletion(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "e1", "p1", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g, "e1")
	privacyHardCreate(t, g, "e2", "p2", "scope-a", 1, privacyHardBase.Add(25*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g, "e2")

	// Deadline equal to scan instant is expired ("not later than now").
	count, err := g.ExpireAgreements(privacyHardBase.Add(24 * time.Hour))
	if err != nil || count != 1 {
		t.Fatalf("first sweep count=%d err=%v, want 1", count, err)
	}
	s1, _ := g.AgreementState("e1")
	s2, _ := g.AgreementState("e2")
	if s1.State != impl.AgreementStateExpired || s2.State != impl.AgreementStateEffective {
		t.Fatalf("after first sweep e1=%s e2=%s", s1.State, s2.State)
	}

	preAdmitted, err := g.AdmitActivity("act-e2", "p2", "scope-a")
	if err != nil || preAdmitted.State != impl.ActivityStateAdmitted || preAdmitted.AgreementID != "e2" {
		t.Fatalf("admit against still-effective e2: %+v %v", preAdmitted, err)
	}

	count, err = g.ExpireAgreements(privacyHardBase.Add(25 * time.Hour))
	if err != nil || count != 1 {
		t.Fatalf("second sweep count=%d err=%v, want 1", count, err)
	}
	if count, err := g.ExpireAgreements(privacyHardBase.Add(25 * time.Hour)); err != nil || count != 0 {
		t.Fatalf("idempotent sweep count=%d err=%v, want 0", count, err)
	}

	// Activity admitted before expiry still completes.
	done, err := g.CompleteActivity("act-e2")
	if err != nil || done.State != impl.ActivityStateCompleted {
		t.Fatalf("complete pre-admitted after expiry: %+v %v", done, err)
	}
	// New activity against expired e1 is blocked.
	newAct, err := g.AdmitActivity("act-e1", "p1", "scope-a")
	if err != nil || newAct.State != impl.ActivityStateBlocked || !strings.Contains(newAct.BlockReason, "e1") {
		t.Fatalf("admit after expiry = %+v err=%v", newAct, err)
	}
}

func TestPrivacyHardRevokeLifecycleAndAudit(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "ag", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g, "ag")
	pre, err := g.AdmitActivity("pre", "p", "scope-a")
	if err != nil || pre.State != impl.ActivityStateAdmitted {
		t.Fatalf("pre-revoke admit: %+v %v", pre, err)
	}

	revoked, err := g.Revoke("ag", "processor breach")
	if err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if revoked.State != impl.AgreementStateRevoked || revoked.RevokeReason != "processor breach" || !revoked.TerminatedAt.Equal(privacyHardBase) {
		t.Fatalf("revoked record = %+v", revoked)
	}
	audit := g.AuditLog("ag")
	revokedEntry := false
	for _, entry := range audit {
		if entry.Action == "revoked" && entry.Reason == "processor breach" && !entry.At.IsZero() {
			revokedEntry = true
		}
	}
	if !revokedEntry {
		t.Fatalf("revoked audit entry missing: %+v", audit)
	}
	if len(audit) != 2 {
		t.Fatalf("audit entries = %d, want signed+revoked: %+v", len(audit), audit)
	}

	if _, err := g.Revoke("ag", "again"); !errors.Is(err, impl.ErrAgreementState) {
		t.Fatalf("re-revoke error = %v, want ErrAgreementState", err)
	}
	privacyHardCreate(t, g, "draft", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), nil)
	if _, err := g.Revoke("draft", "x"); !errors.Is(err, impl.ErrAgreementState) {
		t.Fatalf("revoke draft error = %v, want ErrAgreementState", err)
	}
	if _, err := g.Revoke("missing", "x"); !errors.Is(err, impl.ErrAgreementNotFound) {
		t.Fatalf("revoke missing error = %v, want ErrAgreementNotFound", err)
	}

	newAct, err := g.AdmitActivity("new", "p", "scope-a")
	if err != nil || newAct.State != impl.ActivityStateBlocked || !strings.Contains(newAct.BlockReason, "processor breach") {
		t.Fatalf("admit after revoke = %+v err=%v", newAct, err)
	}
	done, err := g.CompleteActivity("pre")
	if err != nil || done.State != impl.ActivityStateCompleted {
		t.Fatalf("complete pre-admitted after revoke = %+v err=%v", done, err)
	}
	if _, err := g.CompleteActivity("new"); !errors.Is(err, impl.ErrActivityBlocked) {
		t.Fatalf("complete post-revoke blocked error = %v, want ErrActivityBlocked", err)
	}
}

func TestPrivacyHardResignAfterExpiryAndRevoke(t *testing.T) {
	// Expiry predecessor: the shipped TestResign flow signs the fresh draft
	// directly; the blocked activity must stay blocked after the renewal.
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "ag-1", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g, "ag-1")
	later := privacyHardBase.Add(25 * time.Hour)
	g.SetNow(later)
	if n, err := g.ExpireAgreements(later); err != nil || n != 1 {
		t.Fatalf("expire: n=%d err=%v", n, err)
	}
	blocked, err := g.AdmitActivity("act-block", "p", "scope-a")
	if err != nil || blocked.State != impl.ActivityStateBlocked {
		t.Fatalf("blocked setup: %+v %v", blocked, err)
	}
	privacyHardCreate(t, g, "ag-2", "p", "scope-a", 1, privacyHardBase.Add(72*time.Hour), privacyHardCompleteAttachments())
	renewed, err := g.Sign("ag-2")
	if err != nil {
		t.Fatalf("direct renewal sign after expiry: %v", err)
	}
	if renewed.State != impl.AgreementStateEffective || !renewed.SignedAt.Equal(later) || len(renewed.FrozenClauseIDs) != 3 {
		t.Fatalf("renewed agreement = %+v", renewed)
	}
	futureAct, err := g.AdmitActivity("act-future", "p", "scope-a")
	if err != nil || futureAct.State != impl.ActivityStateAdmitted || futureAct.AgreementID != "ag-2" {
		t.Fatalf("future activity after renew = %+v %v", futureAct, err)
	}
	if _, err := g.CompleteActivity("act-block"); !errors.Is(err, impl.ErrActivityBlocked) {
		t.Fatalf("blocked activity restored by resign: complete error = %v, want ErrActivityBlocked", err)
	}

	// Revoke predecessor: a direct draft renewal is likewise a future-only gate.
	g2 := privacyHardGate(t)
	g2.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g2)
	privacyHardCreate(t, g2, "old", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g2, "old")
	if _, err := g2.Revoke("old", "terminated"); err != nil {
		t.Fatal(err)
	}
	revBlocked, err := g2.AdmitActivity("rb", "p", "scope-a")
	if err != nil || revBlocked.State != impl.ActivityStateBlocked {
		t.Fatalf("revoke blocked setup: %+v %v", revBlocked, err)
	}
	privacyHardCreate(t, g2, "new", "p", "scope-a", 1, privacyHardBase.Add(72*time.Hour), privacyHardCompleteAttachments())
	if _, err := g2.Sign("new"); err != nil {
		t.Fatalf("direct renewal sign after revoke: %v", err)
	}
	after, _ := g2.AgreementState("new")
	if after.State != impl.AgreementStateEffective {
		t.Fatalf("renewal after revoke state = %q, want effective", after.State)
	}
	if _, err := g2.CompleteActivity("rb"); !errors.Is(err, impl.ErrActivityBlocked) {
		t.Fatalf("revoke-blocked activity restored by renew: %v", err)
	}
}

func TestPrivacyHardSnapshotAtomicAndPreservesBlocks(t *testing.T) {
	g := privacyHardGate(t)
	g.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g)
	privacyHardCreate(t, g, "ag", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g, "ag")
	if _, err := g.AdmitActivity("act-ok", "p", "scope-a"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := g.Snapshot()
	if err != nil || len(snapshot) == 0 {
		t.Fatalf("Snapshot: len=%d err=%v", len(snapshot), err)
	}

	restored := privacyHardGate(t)
	if err := restored.Restore(snapshot); err != nil {
		t.Fatalf("Restore valid: %v", err)
	}
	a, ok := restored.AgreementState("ag")
	if !ok || a.State != impl.AgreementStateEffective {
		t.Fatalf("restored agreement = %+v ok=%v", a, ok)
	}
	acts := restored.Activities("p", "scope-a")
	if len(acts) != 1 || acts[0].State != impl.ActivityStateAdmitted {
		t.Fatalf("restored activities = %+v", acts)
	}

	for _, corrupt := range [][]byte{
		[]byte("{broken"),
		[]byte(""),
		[]byte("{}"),
		[]byte("null"),
		[]byte("not a snapshot"),
	} {
		if err := restored.Restore(corrupt); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", string(corrupt), err)
		}
	}
	aAfter, ok := restored.AgreementState("ag")
	if !ok || aAfter.State != impl.AgreementStateEffective {
		t.Fatalf("existing content changed after corrupt restore: %+v ok=%v", aAfter, ok)
	}
	if actsAfter := restored.Activities("p", "scope-a"); len(actsAfter) != 1 || actsAfter[0].State != impl.ActivityStateAdmitted {
		t.Fatalf("activities changed after corrupt restore: %+v", actsAfter)
	}

	// Snapshot an expired agreement with a blocked activity and a revoke audit.
	g2 := privacyHardGate(t)
	g2.SetNow(privacyHardBase)
	privacyHardRegisterV1(t, g2)
	privacyHardCreate(t, g2, "old", "p", "scope-a", 1, privacyHardBase.Add(24*time.Hour), privacyHardCompleteAttachments())
	privacyHardSubmitSign(t, g2, "old")
	later := privacyHardBase.Add(25 * time.Hour)
	g2.SetNow(later)
	if _, err := g2.ExpireAgreements(later); err != nil {
		t.Fatal(err)
	}
	if _, err := g2.AdmitActivity("blk", "p", "scope-a"); err != nil {
		t.Fatal(err)
	}
	data2, err := g2.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	g3 := privacyHardGate(t)
	if err := g3.Restore(data2); err != nil {
		t.Fatalf("Restore blocked snapshot: %v", err)
	}
	old, ok := g3.AgreementState("old")
	if !ok || old.State != impl.AgreementStateExpired {
		t.Fatalf("restored expired agreement = %+v ok=%v", old, ok)
	}
	restoredActs := g3.Activities("p", "scope-a")
	if len(restoredActs) != 1 || restoredActs[0].State != impl.ActivityStateBlocked || restoredActs[0].BlockReason == "" {
		t.Fatalf("restored blocked activity = %+v", restoredActs)
	}
	if _, err := g3.CompleteActivity("blk"); !errors.Is(err, impl.ErrActivityBlocked) {
		t.Fatalf("complete restored blocked activity = %v, want ErrActivityBlocked", err)
	}
	audit := g3.AuditLog("old")
	if len(audit) != 1 || audit[0].Action != "signed" {
		t.Fatalf("restored audit = %+v", audit)
	}
}

func TestPrivacyHardQueriesReturnCopiesAndConfig(t *testing.T) {
	cfg := impl.AgreementConfig{
		RequiredAttachments: map[string][]string{"scope-a": {"att-1"}},
		ClauseSets:          map[int][]string{1: {"c1"}},
	}
	g := impl.NewPrivacyProcessingAgreementGate(cfg)
	if got := g.Config(); len(got.RequiredAttachments["scope-a"]) != 1 || got.ClauseSets[1][0] != "c1" {
		t.Fatalf("Config = %+v", got)
	}
	g.SetNow(privacyHardBase)
	if err := g.RegisterClauseSet(1, []string{"c1"}); err != nil {
		t.Fatal(err)
	}
	privacyHardCreate(t, g, "ag", "p", "scope-a", 1, privacyHardBase.Add(time.Hour), []impl.AttachmentRef{{AttachmentID: "att-1", ClauseID: "c1"}})

	first, _ := g.AgreementState("ag")
	first.Attachments[0].AttachmentID = "MUTATED"
	second, _ := g.AgreementState("ag")
	if second.Attachments[0].AttachmentID != "att-1" {
		t.Fatalf("AgreementState returned aliased slice: %+v", second.Attachments)
	}
}
