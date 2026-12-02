package task

import (
	"errors"
	"fmt"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-04"
)

var stageBase = time.Date(2026, 4, 8, 9, 0, 0, 0, time.UTC)

func newStageModule() *impl.CrmLifecycleStage {
	c := impl.NewCrmLifecycleStage(impl.StageConfig{
		MaxOpenEvidence:  8,
		MaxHistory:       10,
		RequiredEvidence: 2,
		RollbackCooldown: 48 * time.Hour,
	})
	c.SetNow(stageBase)
	return c
}

func openStageCase(t *testing.T, c *impl.CrmLifecycleStage, customerID string) {
	t.Helper()
	if _, err := c.OpenCase(customerID); err != nil {
		t.Fatalf("OpenCase(%q) failed: %v", customerID, err)
	}
}

func attachStageEvidence(t *testing.T, c *impl.CrmLifecycleStage, customerID, evidenceID, stage string, version int, until time.Time) {
	t.Helper()
	_, err := c.AttachEvidence(customerID, impl.StageEvidence{
		EvidenceID:  evidenceID,
		TargetStage: stage,
		Version:     version,
		ValidFrom:   stageBase.Add(-24 * time.Hour),
		ValidUntil:  until,
		Note:        "evidence " + evidenceID,
	})
	if err != nil {
		t.Fatalf("AttachEvidence(%q, %q) failed: %v", customerID, evidenceID, err)
	}
}

func evaluateStage(t *testing.T, c *impl.CrmLifecycleStage, customerID, target string) impl.Evaluation {
	t.Helper()
	eval, err := c.Evaluate(customerID, target)
	if err != nil {
		t.Fatalf("Evaluate(%q, %q) failed: %v", customerID, target, err)
	}
	return eval
}

func advanceStage(t *testing.T, c *impl.CrmLifecycleStage, customerID, target string, version int) impl.AdvanceResult {
	t.Helper()
	result, err := c.Advance(customerID, target, version)
	if err != nil {
		t.Fatalf("Advance(%q, %q, %d) failed: %v", customerID, target, version, err)
	}
	return result
}

func mustAdvanceTo(t *testing.T, c *impl.CrmLifecycleStage, customerID, target string) {
	t.Helper()
	order := []string{impl.StagePotential, impl.StageActive, impl.StageMature, impl.StageAtRisk, impl.StageChurn, impl.StageRegained}
	for step := 0; step < 6; step++ {
		current, ok := c.QueryCase(customerID)
		if !ok {
			t.Fatalf("QueryCase(%q) not found", customerID)
		}
		if current.CurrentStage == target {
			return
		}
		next := ""
		for i, stage := range order {
			if stage == current.CurrentStage && i+1 < len(order) {
				next = order[i+1]
				break
			}
		}
		if next == "" {
			t.Fatalf("customer %q at stage %q cannot advance to %q", customerID, current.CurrentStage, target)
		}
		attachStageEvidence(t, c, customerID, fmt.Sprintf("%s-%s-1", customerID, next), next, 1, stageBase.Add(72*time.Hour))
		attachStageEvidence(t, c, customerID, fmt.Sprintf("%s-%s-2", customerID, next), next, 1, stageBase.Add(72*time.Hour))
		eval := evaluateStage(t, c, customerID, next)
		if !eval.Ready {
			t.Fatalf("stage %q of %q is not ready: %+v", next, customerID, eval)
		}
		advanceStage(t, c, customerID, next, eval.BundleVersion)
	}
	t.Fatalf("customer %q never reached stage %q", customerID, target)
}

func currentStage(t *testing.T, c *impl.CrmLifecycleStage, customerID string) string {
	t.Helper()
	current, ok := c.QueryCase(customerID)
	if !ok {
		t.Fatalf("QueryCase(%q) not found", customerID)
	}
	return current.CurrentStage
}

func TestOpenCaseDefaultsAndValidation(t *testing.T) {
	c := newStageModule()

	if _, err := c.OpenCase("   "); !errors.Is(err, impl.ErrInvalidCustomer) {
		t.Fatalf("blank customer error = %v, want ErrInvalidCustomer", err)
	}

	opened, err := c.OpenCase("cust-a")
	if err != nil {
		t.Fatalf("OpenCase(cust-a) failed: %v", err)
	}
	if opened.CurrentStage != impl.StagePotential {
		t.Fatalf("opened stage = %q, want %q", opened.CurrentStage, impl.StagePotential)
	}
	if opened.Status != impl.CaseStatusActive {
		t.Fatalf("opened status = %q, want %q", opened.Status, impl.CaseStatusActive)
	}
	if !opened.OpenedAt.Equal(stageBase) || !opened.LastChangedAt.Equal(stageBase) {
		t.Fatalf("opened timestamps = %v / %v, want %v", opened.OpenedAt, opened.LastChangedAt, stageBase)
	}
	if _, err := c.OpenCase("cust-a"); !errors.Is(err, impl.ErrCaseExists) {
		t.Fatalf("duplicate case error = %v, want ErrCaseExists", err)
	}

	if got, ok := c.QueryCase("cust-a"); !ok || got.CurrentStage != impl.StagePotential {
		t.Fatalf("QueryCase(cust-a) = %+v, %v; want potential", got, ok)
	}
	if _, ok := c.QueryCase("cust-missing"); ok {
		t.Fatal("QueryCase(cust-missing) unexpectedly found")
	}
}

func TestCloseCaseBlocksFurtherChanges(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")

	closed, err := c.CloseCase("cust-a", "account merged")
	if err != nil {
		t.Fatalf("CloseCase failed: %v", err)
	}
	if closed.Status != impl.CaseStatusClosed || closed.ClosedReason != "account merged" {
		t.Fatalf("closed case = %+v, want closed with reason", closed)
	}
	if _, err := c.CloseCase("cust-a", "again"); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("second close error = %v, want ErrCaseClosed", err)
	}
	if _, err := c.CloseCase("cust-missing", "x"); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("unknown close error = %v, want ErrCaseNotFound", err)
	}

	if _, err := c.AttachEvidence("cust-a", impl.StageEvidence{EvidenceID: "ev-2", TargetStage: impl.StageActive, Version: 1, ValidUntil: stageBase.Add(time.Hour)}); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("attach on closed case error = %v, want ErrCaseClosed", err)
	}
	if _, err := c.Advance("cust-a", impl.StageActive, 1); !errors.Is(err, impl.ErrCaseClosed) {
		t.Fatalf("advance on closed case error = %v, want ErrCaseClosed", err)
	}
}

func TestAttachEvidenceValidationAndLedger(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")

	if _, err := c.AttachEvidence("cust-missing", impl.StageEvidence{EvidenceID: "ev-1", TargetStage: impl.StageActive, Version: 1, ValidUntil: stageBase.Add(time.Hour)}); !errors.Is(err, impl.ErrCaseNotFound) {
		t.Fatalf("unknown customer evidence error = %v, want ErrCaseNotFound", err)
	}
	validUntil := stageBase.Add(12 * time.Hour)
	bad := []struct {
		name string
		ev   impl.StageEvidence
		want error
	}{
		{"blank id", impl.StageEvidence{EvidenceID: "  ", TargetStage: impl.StageActive, Version: 1, ValidUntil: validUntil}, impl.ErrInvalidEvidence},
		{"zero version", impl.StageEvidence{EvidenceID: "ev-1", TargetStage: impl.StageActive, Version: 0, ValidUntil: validUntil}, impl.ErrInvalidEvidence},
		{"unknown stage", impl.StageEvidence{EvidenceID: "ev-1", TargetStage: "nowhere", Version: 1, ValidUntil: validUntil}, impl.ErrInvalidStage},
		{"current stage", impl.StageEvidence{EvidenceID: "ev-1", TargetStage: impl.StagePotential, Version: 1, ValidUntil: validUntil}, impl.ErrInvalidStage},
		{"already expired", impl.StageEvidence{EvidenceID: "ev-1", TargetStage: impl.StageActive, Version: 1, ValidUntil: stageBase.Add(-time.Minute)}, impl.ErrEvidenceExpired},
	}
	for _, tc := range bad {
		if _, err := c.AttachEvidence("cust-a", tc.ev); !errors.Is(err, tc.want) {
			t.Fatalf("%s error = %v, want %v", tc.name, err, tc.want)
		}
	}

	stored, err := c.AttachEvidence("cust-a", impl.StageEvidence{
		EvidenceID:  "ev-1",
		TargetStage: impl.StageActive,
		Version:     3,
		ValidFrom:   stageBase.Add(-time.Hour),
		ValidUntil:  validUntil,
		Note:        "payment proof",
	})
	if err != nil {
		t.Fatalf("AttachEvidence failed: %v", err)
	}
	if stored.CustomerID != "cust-a" || stored.EvidenceID != "ev-1" || stored.Version != 3 {
		t.Fatalf("stored evidence = %+v, want customer and version filled", stored)
	}
	ledger, err := c.Evidence("cust-a")
	if err != nil {
		t.Fatalf("Evidence failed: %v", err)
	}
	if len(ledger) != 1 || ledger[0].EvidenceID != "ev-1" || ledger[0].TargetStage != impl.StageActive {
		t.Fatalf("evidence ledger = %+v, want one entry for ev-1", ledger)
	}
}

func TestEvidenceLimitPerCustomer(t *testing.T) {
	c := impl.NewCrmLifecycleStage(impl.StageConfig{
		MaxOpenEvidence:  2,
		MaxHistory:       4,
		RequiredEvidence: 2,
		RollbackCooldown: time.Hour,
	})
	c.SetNow(stageBase)
	openStageCase(t, c, "cust-a")
	attachStageEvidence(t, c, "cust-a", "ev-1", impl.StageActive, 1, stageBase.Add(time.Hour))
	attachStageEvidence(t, c, "cust-a", "ev-2", impl.StageActive, 1, stageBase.Add(time.Hour))

	if _, err := c.AttachEvidence("cust-a", impl.StageEvidence{EvidenceID: "ev-3", TargetStage: impl.StageActive, Version: 1, ValidUntil: stageBase.Add(time.Hour)}); !errors.Is(err, impl.ErrEvidenceLimit) {
		t.Fatalf("evidence over limit error = %v, want ErrEvidenceLimit", err)
	}
	ledger, err := c.Evidence("cust-a")
	if err != nil {
		t.Fatalf("Evidence failed: %v", err)
	}
	if len(ledger) != 2 {
		t.Fatalf("evidence ledger length = %d, want 2", len(ledger))
	}
}

func TestEvaluateRequiresAllValidEvidence(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")

	empty := evaluateStage(t, c, "cust-a", impl.StageActive)
	if empty.Ready {
		t.Fatalf("empty evaluation unexpectedly ready: %+v", empty)
	}
	if empty.Required != 2 || empty.Missing != 2 || empty.BundleVersion != 0 {
		t.Fatalf("empty evaluation = %+v, want required 2 missing 2 version 0", empty)
	}

	attachStageEvidence(t, c, "cust-a", "ev-1", impl.StageActive, 3, stageBase.Add(time.Hour))
	partial := evaluateStage(t, c, "cust-a", impl.StageActive)
	if partial.Ready || partial.Missing != 1 || partial.BundleVersion == 0 {
		t.Fatalf("partial evaluation = %+v, want not ready with one missing and a non-zero bundle version", partial)
	}
	if len(partial.ValidEvidence) != 1 || partial.ValidEvidence[0] != "ev-1" {
		t.Fatalf("partial valid evidence = %v, want [ev-1]", partial.ValidEvidence)
	}

	attachStageEvidence(t, c, "cust-a", "ev-2", impl.StageActive, 4, stageBase.Add(time.Hour))
	full := evaluateStage(t, c, "cust-a", impl.StageActive)
	if !full.Ready || full.Missing != 0 || full.BundleVersion == 0 || full.BundleVersion == partial.BundleVersion {
		t.Fatalf("full evaluation = %+v, want ready with a changed non-zero bundle version", full)
	}
	if len(full.ValidEvidence) != 2 || full.ValidEvidence[0] != "ev-1" || full.ValidEvidence[1] != "ev-2" {
		t.Fatalf("full valid evidence = %v, want [ev-1 ev-2]", full.ValidEvidence)
	}
}

func TestEvaluateCountsExpiredEvidence(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	attachStageEvidence(t, c, "cust-a", "ev-1", impl.StageActive, 1, stageBase.Add(time.Hour))
	attachStageEvidence(t, c, "cust-a", "ev-2", impl.StageActive, 2, stageBase.Add(2*time.Hour))

	c.SetNow(stageBase.Add(3 * time.Hour))
	eval := evaluateStage(t, c, "cust-a", impl.StageActive)
	if eval.Ready {
		t.Fatalf("evaluation with expired evidence unexpectedly ready: %+v", eval)
	}
	if len(eval.ExpiredEvidence) != 2 || eval.ExpiredEvidence[0] != "ev-1" || eval.ExpiredEvidence[1] != "ev-2" {
		t.Fatalf("expired evidence = %v, want [ev-1 ev-2]", eval.ExpiredEvidence)
	}

	ledger, err := c.Evidence("cust-a")
	if err != nil {
		t.Fatalf("Evidence failed: %v", err)
	}
	if len(ledger) != 2 {
		t.Fatalf("expired evidence was removed from ledger, length = %d", len(ledger))
	}
}

func TestAdvanceMovesOneStageAndRecordsHistory(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	attachStageEvidence(t, c, "cust-a", "ev-1", impl.StageActive, 1, stageBase.Add(time.Hour))
	attachStageEvidence(t, c, "cust-a", "ev-2", impl.StageActive, 2, stageBase.Add(time.Hour))

	eval := evaluateStage(t, c, "cust-a", impl.StageActive)
	result := advanceStage(t, c, "cust-a", impl.StageActive, eval.BundleVersion)
	if !result.Applied || result.Same {
		t.Fatalf("advance result = %+v, want applied and not same", result)
	}
	if result.FromStage != impl.StagePotential || result.ToStage != impl.StageActive {
		t.Fatalf("advance moves = %q -> %q, want potential -> active", result.FromStage, result.ToStage)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StageActive {
		t.Fatalf("current stage = %q, want active", got)
	}

	history, err := c.History("cust-a")
	if err != nil {
		t.Fatalf("History failed: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("history length = %d, want 1", len(history))
	}
	if history[0].Seq != 1 || history[0].Kind != impl.ChangeAdvance || history[0].BundleVersion != eval.BundleVersion {
		t.Fatalf("first history entry = %+v, want advance with bundle version", history[0])
	}

	if _, err := c.Advance("cust-a", impl.StageMature, 0); !errors.Is(err, impl.ErrEvidenceInsufficient) {
		t.Fatalf("advance without evidence error = %v, want ErrEvidenceInsufficient", err)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StageActive {
		t.Fatalf("stage after insufficient advance = %q, want active", got)
	}
}

func TestAdvanceRejectsSkippedStageAndVersionMismatch(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	attachStageEvidence(t, c, "cust-a", "ev-1", impl.StageActive, 1, stageBase.Add(time.Hour))
	attachStageEvidence(t, c, "cust-a", "ev-2", impl.StageActive, 1, stageBase.Add(time.Hour))
	eval := evaluateStage(t, c, "cust-a", impl.StageActive)

	if _, err := c.Advance("cust-a", impl.StageActive, eval.BundleVersion+5); !errors.Is(err, impl.ErrEvidenceVersionMismatch) {
		t.Fatalf("version mismatch error = %v, want ErrEvidenceVersionMismatch", err)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StagePotential {
		t.Fatalf("stage after version mismatch = %q, want potential", got)
	}
	if _, err := c.Advance("cust-a", impl.StageMature, eval.BundleVersion); !errors.Is(err, impl.ErrStageNotNext) {
		t.Fatalf("skipped stage error = %v, want ErrStageNotNext", err)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StagePotential {
		t.Fatalf("stage after skipped advance = %q, want potential", got)
	}

	advanceStage(t, c, "cust-a", impl.StageActive, eval.BundleVersion)
	if got := currentStage(t, c, "cust-a"); got != impl.StageActive {
		t.Fatalf("stage after correct advance = %q, want active", got)
	}
}

func TestAdvanceIsIdempotentByEvidenceVersion(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	attachStageEvidence(t, c, "cust-a", "ev-1", impl.StageActive, 2, stageBase.Add(time.Hour))
	attachStageEvidence(t, c, "cust-a", "ev-2", impl.StageActive, 3, stageBase.Add(time.Hour))
	eval := evaluateStage(t, c, "cust-a", impl.StageActive)
	first := advanceStage(t, c, "cust-a", impl.StageActive, eval.BundleVersion)
	if !first.Applied {
		t.Fatalf("first advance not applied: %+v", first)
	}

	replay := advanceStage(t, c, "cust-a", impl.StageActive, eval.BundleVersion)
	if replay.Applied || !replay.Same {
		t.Fatalf("replayed advance = %+v, want same without applying", replay)
	}
	history, err := c.History("cust-a")
	if err != nil {
		t.Fatalf("History failed: %v", err)
	}
	if len(history) != 1 {
		t.Fatalf("history after replay length = %d, want 1", len(history))
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StageActive {
		t.Fatalf("stage after replay = %q, want active", got)
	}
}

func TestExpiredEvidenceDoesNotRewindStage(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	mustAdvanceTo(t, c, "cust-a", impl.StageActive)

	c.SetNow(stageBase.Add(100 * time.Hour))
	if got := currentStage(t, c, "cust-a"); got != impl.StageActive {
		t.Fatalf("stage after evidence expiry = %q, want active", got)
	}
	eval := evaluateStage(t, c, "cust-a", impl.StageMature)
	if eval.Ready {
		t.Fatalf("mature evaluation unexpectedly ready without mature evidence: %+v", eval)
	}
}

func TestRollbackMovesOneStageAfterConfirm(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	mustAdvanceTo(t, c, "cust-a", impl.StageMature)

	request, err := c.RequestRollback("cust-a", "quality signal dropped")
	if err != nil {
		t.Fatalf("RequestRollback failed: %v", err)
	}
	if request.State != impl.RollbackPending || request.Merged {
		t.Fatalf("rollback request = %+v, want pending without merge", request)
	}
	if request.FromStage != impl.StageMature || request.ToStage != impl.StageActive {
		t.Fatalf("rollback moves = %q -> %q, want mature -> active", request.FromStage, request.ToStage)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StageMature {
		t.Fatalf("stage after request = %q, want mature before confirm", got)
	}

	applied, err := c.ConfirmRollback("cust-a", request.RequestID)
	if err != nil {
		t.Fatalf("ConfirmRollback failed: %v", err)
	}
	if applied.State != impl.RollbackApplied || applied.RequestID != request.RequestID {
		t.Fatalf("confirmed rollback = %+v, want applied request %q", applied, request.RequestID)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StageActive {
		t.Fatalf("stage after rollback = %q, want active", got)
	}
	if current, _ := c.QueryCase("cust-a"); current.LastRollbackRequestID != request.RequestID {
		t.Fatalf("last rollback request = %q, want %q", current.LastRollbackRequestID, request.RequestID)
	}

	history, err := c.History("cust-a")
	if err != nil {
		t.Fatalf("History failed: %v", err)
	}
	if len(history) != 3 {
		t.Fatalf("history length = %d, want 3", len(history))
	}
	last := history[2]
	if last.Kind != impl.ChangeRollback || last.FromStage != impl.StageMature || last.ToStage != impl.StageActive || last.RequestID != request.RequestID {
		t.Fatalf("rollback history entry = %+v, want mature -> active with request id", last)
	}
}

func TestRollbackCooldownMergesRepeatedRequest(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	mustAdvanceTo(t, c, "cust-a", impl.StageAtRisk)

	first, err := c.RequestRollback("cust-a", "first rollback")
	if err != nil {
		t.Fatalf("first RequestRollback failed: %v", err)
	}
	confirmed, err := c.ConfirmRollback("cust-a", first.RequestID)
	if err != nil {
		t.Fatalf("first ConfirmRollback failed: %v", err)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StageMature {
		t.Fatalf("stage after first rollback = %q, want mature", got)
	}
	historyBefore, err := c.History("cust-a")
	if err != nil {
		t.Fatalf("History failed: %v", err)
	}

	merged, err := c.RequestRollback("cust-a", "second attempt inside cooldown")
	if err != nil {
		t.Fatalf("second RequestRollback failed: %v", err)
	}
	if !merged.Merged {
		t.Fatalf("second rollback request = %+v, want merged", merged)
	}
	if merged.RequestID != confirmed.RequestID {
		t.Fatalf("merged request id = %q, want original %q", merged.RequestID, confirmed.RequestID)
	}
	if merged.State != impl.RollbackApplied {
		t.Fatalf("merged request state = %q, want applied", merged.State)
	}
	if got := currentStage(t, c, "cust-a"); got != impl.StageMature {
		t.Fatalf("stage after merged request = %q, want mature", got)
	}
	historyAfter, err := c.History("cust-a")
	if err != nil {
		t.Fatalf("History failed: %v", err)
	}
	if len(historyAfter) != len(historyBefore) {
		t.Fatalf("history length after merged request = %d, want %d", len(historyAfter), len(historyBefore))
	}

	c.SetNow(stageBase.Add(49 * time.Hour))
	next, err := c.RequestRollback("cust-a", "after cooldown")
	if err != nil {
		t.Fatalf("RequestRollback after cooldown failed: %v", err)
	}
	if next.Merged || next.State != impl.RollbackPending {
		t.Fatalf("request after cooldown = %+v, want new pending request", next)
	}
	if next.RequestID == merged.RequestID {
		t.Fatalf("request after cooldown reused id %q", next.RequestID)
	}
}

func TestRollbackCooldownIsPerCustomer(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	openStageCase(t, c, "cust-b")
	mustAdvanceTo(t, c, "cust-a", impl.StageAtRisk)
	mustAdvanceTo(t, c, "cust-b", impl.StageAtRisk)

	reqA, err := c.RequestRollback("cust-a", "customer a rollback")
	if err != nil {
		t.Fatalf("RequestRollback(cust-a) failed: %v", err)
	}
	if _, err := c.ConfirmRollback("cust-a", reqA.RequestID); err != nil {
		t.Fatalf("ConfirmRollback(cust-a) failed: %v", err)
	}

	mergedA, err := c.RequestRollback("cust-a", "customer a again")
	if err != nil {
		t.Fatalf("second RequestRollback(cust-a) failed: %v", err)
	}
	if !mergedA.Merged {
		t.Fatalf("second cust-a request = %+v, want merged during cooldown", mergedA)
	}

	reqB, err := c.RequestRollback("cust-b", "customer b rollback")
	if err != nil {
		t.Fatalf("RequestRollback(cust-b) failed: %v", err)
	}
	if reqB.Merged || reqB.State != impl.RollbackPending {
		t.Fatalf("cust-b request = %+v, want independent pending request", reqB)
	}
	if _, err := c.ConfirmRollback("cust-b", reqB.RequestID); err != nil {
		t.Fatalf("ConfirmRollback(cust-b) failed: %v", err)
	}
	if got := currentStage(t, c, "cust-b"); got != impl.StageMature {
		t.Fatalf("cust-b stage = %q, want mature", got)
	}
}

func TestHistoryRetentionArchivesOldest(t *testing.T) {
	c := impl.NewCrmLifecycleStage(impl.StageConfig{
		MaxOpenEvidence:  8,
		MaxHistory:       2,
		RequiredEvidence: 2,
		RollbackCooldown: time.Hour,
	})
	c.SetNow(stageBase)
	openStageCase(t, c, "cust-a")
	mustAdvanceTo(t, c, "cust-a", impl.StageAtRisk)

	history, err := c.History("cust-a")
	if err != nil {
		t.Fatalf("History failed: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("retained history length = %d, want 2", len(history))
	}
	if history[0].Seq != 2 || history[1].Seq != 3 {
		t.Fatalf("retained sequences = %d, %d; want 2, 3", history[0].Seq, history[1].Seq)
	}
	archived, err := c.ArchivedChanges("cust-a")
	if err != nil {
		t.Fatalf("ArchivedChanges failed: %v", err)
	}
	if len(archived) != 1 || archived[0].Seq != 1 || archived[0].ToStage != impl.StageActive {
		t.Fatalf("archived changes = %+v, want the first advance", archived)
	}
}

func TestSnapshotRestoreKeepsCooldownAndEvidence(t *testing.T) {
	c := newStageModule()
	openStageCase(t, c, "cust-a")
	mustAdvanceTo(t, c, "cust-a", impl.StageMature)

	request, err := c.RequestRollback("cust-a", "snapshot rollback")
	if err != nil {
		t.Fatalf("RequestRollback failed: %v", err)
	}
	if _, err := c.ConfirmRollback("cust-a", request.RequestID); err != nil {
		t.Fatalf("ConfirmRollback failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}

	restored := newStageModule()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, ok := restored.QueryCase("cust-a")
	if !ok {
		t.Fatal("restored case not found")
	}
	if state.CurrentStage != impl.StageActive {
		t.Fatalf("restored stage = %q, want active", state.CurrentStage)
	}
	wantCooldown := stageBase.Add(48 * time.Hour)
	if !state.RollbackCooldownUntil.Equal(wantCooldown) {
		t.Fatalf("restored cooldown = %v, want %v", state.RollbackCooldownUntil, wantCooldown)
	}
	if state.LastRollbackRequestID != request.RequestID {
		t.Fatalf("restored last rollback = %q, want %q", state.LastRollbackRequestID, request.RequestID)
	}
	history, err := restored.History("cust-a")
	if err != nil {
		t.Fatalf("restored History failed: %v", err)
	}
	if len(history) != 3 {
		t.Fatalf("restored history length = %d, want 3", len(history))
	}
	ledger, err := restored.Evidence("cust-a")
	if err != nil {
		t.Fatalf("restored Evidence failed: %v", err)
	}
	if len(ledger) != 4 {
		t.Fatalf("restored evidence length = %d, want 4", len(ledger))
	}

	if err := restored.Restore([]byte(`{"cases":[{"customer_id":"cust-a"`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if got := currentStage(t, restored, "cust-a"); got != impl.StageActive {
		t.Fatalf("stage after malformed restore = %q, want active", got)
	}
}
