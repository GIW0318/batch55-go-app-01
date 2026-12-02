package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	impl "gsb/batch55-go-app-privacy-06"
)

func mustRegisterDecision(t *testing.T, e *impl.PrivacyDecisionExplanation, id, subject, rule string, input map[string]string, hits []string) {
	t.Helper()
	if err := e.RegisterDecision(id, subject, rule, input, hits); err != nil {
		t.Fatalf("register decision %s: %v", id, err)
	}
}

func mustFreeze(t *testing.T, e *impl.PrivacyDecisionExplanation, id string) {
	t.Helper()
	if err := e.FreezeDecision(id); err != nil {
		t.Fatalf("freeze decision %s: %v", id, err)
	}
}

func mustAcceptRequest(t *testing.T, e *impl.PrivacyDecisionExplanation, requestID, decisionID string) *impl.ExplanationRequest {
	t.Helper()
	req, err := e.AcceptExplanationRequest(requestID, decisionID)
	if err != nil {
		t.Fatalf("accept explanation request: %v", err)
	}
	return req
}

func mustGeneratePackage(t *testing.T, e *impl.PrivacyDecisionExplanation, requestID string) *impl.ExplanationPackage {
	t.Helper()
	pkg, err := e.GenerateExplanation(requestID)
	if err != nil {
		t.Fatalf("generate explanation: %v", err)
	}
	return pkg
}

func TestRegisterDecisionStoresRecord(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三", "third_party.phone": "13800000000"}, []string{"R-1", "R-2"})
	recs := e.Records()
	if len(recs) != 1 {
		t.Fatalf("record count = %d, want 1", len(recs))
	}
	rec := recs[0]
	if rec.ID != "D1" || rec.SubjectID != "S1" || rec.RuleVersion != "rules-v1" {
		t.Fatalf("unexpected record header: %+v", rec)
	}
	if rec.Frozen || rec.Status != impl.DecisionActive {
		t.Fatalf("new record must be active and unfrozen: %+v", rec)
	}
	if len(rec.Input) != 2 || rec.Input["subject.name"] != "张三" {
		t.Fatalf("input snapshot wrong: %+v", rec.Input)
	}
	if len(rec.Hits) != 2 || rec.Hits[0] != "R-1" {
		t.Fatalf("hits wrong: %+v", rec.Hits)
	}
	if err := e.RegisterDecision("D1", "S1", "rules-v1", nil, nil); !errors.Is(err, impl.ErrDuplicateDecision) {
		t.Fatalf("duplicate decision error = %v, want ErrDuplicateDecision", err)
	}
}

func TestFreezeDecisionIsIdempotent(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	if err := e.FreezeDecision("D1"); err != nil {
		t.Fatalf("second freeze: %v", err)
	}
	recs := e.Records()
	if len(recs) != 1 || !recs[0].Frozen || recs[0].Status != impl.DecisionFrozen {
		t.Fatalf("frozen record wrong: %+v", recs)
	}
	if recs[0].RuleVersion != "rules-v1" || recs[0].Input["subject.name"] != "张三" {
		t.Fatalf("freeze rewrote snapshot: %+v", recs[0])
	}
}

func TestGenerateRequiresFrozenRecord(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	req := mustAcceptRequest(t, e, "R1", "D1")
	if req.Status != impl.RequestAccepted || req.DecisionID != "D1" {
		t.Fatalf("unexpected request: %+v", req)
	}
	if _, err := e.GenerateExplanation("R1"); !errors.Is(err, impl.ErrNotFrozen) {
		t.Fatalf("generate before freeze error = %v, want ErrNotFrozen", err)
	}
	mustFreeze(t, e, "D1")
	if _, err := e.GenerateExplanation("R1"); err != nil {
		t.Fatalf("generate after freeze: %v", err)
	}
}

func TestExplanationUsesFrozenRuleVersion(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	if err := e.SetCurrentRuleVersion("rules-v2"); err != nil {
		t.Fatalf("switch rule version: %v", err)
	}
	mustAcceptRequest(t, e, "R1", "D1")
	pkg := mustGeneratePackage(t, e, "R1")
	if pkg.RuleVersion != "rules-v1" {
		t.Fatalf("explanation rule version = %q, want rules-v1", pkg.RuleVersion)
	}
	recs := e.Records()
	if recs[0].RuleVersion != "rules-v1" {
		t.Fatalf("record rule version changed: %+v", recs[0])
	}
}

func TestExplanationMasksThirdPartyInput(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	input := map[string]string{
		"subject.name":      "张三",
		"third_party.phone": "13800000000",
		"third_party.email": "other@example.com",
	}
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", input, []string{"R-1"})
	mustFreeze(t, e, "D1")
	mustAcceptRequest(t, e, "R1", "D1")
	pkg := mustGeneratePackage(t, e, "R1")
	if pkg.Fields["subject.name"] != "张三" {
		t.Fatalf("subject field was masked: %+v", pkg.Fields)
	}
	if pkg.Fields["third_party.phone"] != "***" || pkg.Fields["third_party.email"] != "***" {
		t.Fatalf("third party fields not masked: %+v", pkg.Fields)
	}
	if len(pkg.MaskedFields) != 2 || pkg.MaskedFields[0] != "third_party.email" || pkg.MaskedFields[1] != "third_party.phone" {
		t.Fatalf("masked field list wrong: %+v", pkg.MaskedFields)
	}
}

func TestExplanationKeepsHitsAndFields(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三", "subject.city": "上海"}, []string{"R-1", "R-2"})
	mustFreeze(t, e, "D1")
	mustAcceptRequest(t, e, "R1", "D1")
	pkg := mustGeneratePackage(t, e, "R1")
	if pkg.DecisionID != "D1" || pkg.RequestID != "R1" || pkg.ID == "" {
		t.Fatalf("unexpected package header: %+v", pkg)
	}
	if len(pkg.Hits) != 2 || pkg.Hits[0] != "R-1" || pkg.Hits[1] != "R-2" {
		t.Fatalf("hits not replayed: %+v", pkg.Hits)
	}
	if len(pkg.Fields) != 2 || pkg.Fields["subject.city"] != "上海" {
		t.Fatalf("fields not replayed: %+v", pkg.Fields)
	}
}

func TestDeliverRequiresGeneratedPackage(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	mustAcceptRequest(t, e, "R1", "D1")
	if err := e.DeliverExplanation("R1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("deliver before generate error = %v, want ErrInvalidState", err)
	}
	mustGeneratePackage(t, e, "R1")
	if err := e.DeliverExplanation("R1"); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	pkgs, err := e.ExplanationsFor("D1")
	if err != nil {
		t.Fatalf("explanations: %v", err)
	}
	if len(pkgs) != 1 || !pkgs[0].Delivered {
		t.Fatalf("package not marked delivered: %+v", pkgs)
	}
	if err := e.DeliverExplanation("R1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second deliver error = %v, want ErrInvalidState", err)
	}
}

func TestOverturnKeepsOriginalAndCreatesChain(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustRegisterDecision(t, e, "D2", "S1", "rules-v2", map[string]string{"subject.name": "张三"}, []string{"R-2"})
	mustFreeze(t, e, "D1")
	if _, err := e.SubmitReview("RV1", "D1", "auditor"); err != nil {
		t.Fatalf("submit review: %v", err)
	}
	rv, err := e.ResolveReview("RV1", impl.OutcomeOverturn, "D2")
	if err != nil {
		t.Fatalf("resolve overturn: %v", err)
	}
	if rv.Status != impl.ReviewResolved || rv.Outcome != impl.OutcomeOverturn || rv.NewDecisionID != "D2" {
		t.Fatalf("unexpected resolved review: %+v", rv)
	}
	recs := e.Records()
	if len(recs) != 2 {
		t.Fatalf("record count = %d, want 2", len(recs))
	}
	if recs[0].Status != impl.DecisionSuperseded || !recs[0].Frozen {
		t.Fatalf("original decision must stay frozen and superseded: %+v", recs[0])
	}
	if recs[1].Supersedes != "D1" || recs[1].Status != impl.DecisionActive {
		t.Fatalf("new decision not linked to original: %+v", recs[1])
	}
	chain, err := e.DecisionChain("D1")
	if err != nil {
		t.Fatalf("decision chain: %v", err)
	}
	if len(chain) != 2 || chain[0] != "D1" || chain[1] != "D2" {
		t.Fatalf("chain = %v, want [D1 D2]", chain)
	}
}

func TestReviewOnlyLatestRecord(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustRegisterDecision(t, e, "D2", "S1", "rules-v2", map[string]string{"subject.name": "张三"}, []string{"R-2"})
	mustFreeze(t, e, "D1")
	if _, err := e.SubmitReview("RV1", "D1", "auditor"); err != nil {
		t.Fatalf("submit review: %v", err)
	}
	if _, err := e.ResolveReview("RV1", impl.OutcomeOverturn, "D2"); err != nil {
		t.Fatalf("resolve overturn: %v", err)
	}
	mustFreeze(t, e, "D2")
	if _, err := e.SubmitReview("RV2", "D1", "auditor"); !errors.Is(err, impl.ErrNotLatest) {
		t.Fatalf("review old decision error = %v, want ErrNotLatest", err)
	}
	if _, err := e.SubmitReview("RV3", "D2", "auditor"); err != nil {
		t.Fatalf("review latest decision: %v", err)
	}
}

func TestMaintainClosesWithoutNewRecord(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	if _, err := e.SubmitReview("RV1", "D1", "auditor"); err != nil {
		t.Fatalf("submit review: %v", err)
	}
	rv, err := e.ResolveReview("RV1", impl.OutcomeMaintain, "")
	if err != nil {
		t.Fatalf("resolve maintain: %v", err)
	}
	if rv.Outcome != impl.OutcomeMaintain || rv.NewDecisionID != "" {
		t.Fatalf("unexpected maintain review: %+v", rv)
	}
	recs := e.Records()
	if len(recs) != 1 || recs[0].Status != impl.DecisionMaintained {
		t.Fatalf("maintain changed record set: %+v", recs)
	}
	chain, err := e.DecisionChain("D1")
	if err != nil {
		t.Fatalf("chain: %v", err)
	}
	if len(chain) != 1 || chain[0] != "D1" {
		t.Fatalf("chain after maintain = %v, want [D1]", chain)
	}
	if _, err := e.ResolveReview("RV1", impl.OutcomeMaintain, ""); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second resolve error = %v, want ErrInvalidState", err)
	}
}

func TestReviewValidationErrors(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	if _, err := e.SubmitReview("", "D1", "auditor"); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty review id error = %v, want ErrInvalidArgument", err)
	}
	if _, err := e.SubmitReview("RV1", "missing", "auditor"); !errors.Is(err, impl.ErrDecisionNotFound) {
		t.Fatalf("missing decision error = %v, want ErrDecisionNotFound", err)
	}
	if _, err := e.SubmitReview("RV1", "D1", ""); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty reviewer error = %v, want ErrInvalidArgument", err)
	}
	if _, err := e.SubmitReview("RV1", "D1", "auditor"); err != nil {
		t.Fatalf("submit valid review: %v", err)
	}
	if _, err := e.SubmitReview("RV1", "D1", "auditor"); !errors.Is(err, impl.ErrDuplicateReview) {
		t.Fatalf("duplicate review error = %v, want ErrDuplicateReview", err)
	}
}

func TestConcurrentGenerateSinglePackage(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	mustAcceptRequest(t, e, "R1", "D1")
	var wg sync.WaitGroup
	var ok int32
	var bad int32
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.GenerateExplanation("R1"); err == nil {
				atomic.AddInt32(&ok, 1)
			} else {
				atomic.AddInt32(&bad, 1)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || bad != 7 {
		t.Fatalf("concurrent generate ok=%d bad=%d, want 1 and 7", ok, bad)
	}
	pkgs, err := e.ExplanationsFor("D1")
	if err != nil {
		t.Fatalf("explanations: %v", err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("package count = %d, want 1", len(pkgs))
	}
}

func TestExplanationsForReturnsCopies(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	mustAcceptRequest(t, e, "R1", "D1")
	mustGeneratePackage(t, e, "R1")
	pkgs, err := e.ExplanationsFor("D1")
	if err != nil {
		t.Fatalf("explanations: %v", err)
	}
	pkgs[0].Fields["subject.name"] = "被篡改"
	pkgs[0].Hits[0] = "R-999"
	again, err := e.ExplanationsFor("D1")
	if err != nil {
		t.Fatalf("explanations again: %v", err)
	}
	if again[0].Fields["subject.name"] != "张三" || again[0].Hits[0] != "R-1" {
		t.Fatalf("stored package changed through returned copy: %+v", again[0])
	}
}

func TestExportLedgerOrder(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	mustRegisterDecision(t, e, "D1", "S1", "rules-v1", map[string]string{"subject.name": "张三"}, []string{"R-1"})
	mustFreeze(t, e, "D1")
	mustAcceptRequest(t, e, "R1", "D1")
	mustGeneratePackage(t, e, "R1")
	if err := e.DeliverExplanation("R1"); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	if _, err := e.SubmitReview("RV1", "D1", "auditor"); err != nil {
		t.Fatalf("submit review: %v", err)
	}
	if _, err := e.ResolveReview("RV1", impl.OutcomeMaintain, ""); err != nil {
		t.Fatalf("resolve maintain: %v", err)
	}
	ledger, err := e.ExportLedger()
	if err != nil {
		t.Fatalf("export ledger: %v", err)
	}
	if len(ledger) != 3 {
		t.Fatalf("ledger length = %d, want 3: %v", len(ledger), ledger)
	}
	if ledger[0] != "decision:D1:rules-v1:maintained" {
		t.Fatalf("ledger[0] = %q", ledger[0])
	}
	if ledger[1] != "request:R1:D1:delivered" {
		t.Fatalf("ledger[1] = %q", ledger[1])
	}
	if ledger[2] != "review:RV1:D1:maintain" {
		t.Fatalf("ledger[2] = %q", ledger[2])
	}
}

func TestUnknownIdentifiersReturnTypedErrors(t *testing.T) {
	e := impl.NewPrivacyDecisionExplanation()
	if err := e.FreezeDecision("missing"); !errors.Is(err, impl.ErrDecisionNotFound) {
		t.Fatalf("freeze missing error = %v, want ErrDecisionNotFound", err)
	}
	if _, err := e.AcceptExplanationRequest("R1", "missing"); !errors.Is(err, impl.ErrDecisionNotFound) {
		t.Fatalf("accept missing decision error = %v, want ErrDecisionNotFound", err)
	}
	if _, err := e.GenerateExplanation("missing"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("generate missing request error = %v, want ErrRequestNotFound", err)
	}
	if _, err := e.ResolveReview("missing", impl.OutcomeMaintain, ""); !errors.Is(err, impl.ErrReviewNotFound) {
		t.Fatalf("resolve missing review error = %v, want ErrReviewNotFound", err)
	}
}
