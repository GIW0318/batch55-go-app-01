package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

var auditGateClock = time.Date(2026, 6, 1, 8, 30, 0, 0, time.UTC)

func auditGateNew(t *testing.T) *PrivacyAssessmentGate {
	t.Helper()
	return NewPrivacyAssessmentGate()
}

func auditGateRegister(t *testing.T, g *PrivacyAssessmentGate, activityID string, baseline map[string]string) {
	t.Helper()
	if err := g.RegisterActivity(activityID, baseline); err != nil {
		t.Fatalf("RegisterActivity(%q): %v", activityID, err)
	}
}

func auditGateSubmit(t *testing.T, g *PrivacyAssessmentGate, changeID, activityID string, categories []string, purpose string) {
	t.Helper()
	if err := g.SubmitChange(changeID, activityID, categories, purpose, auditGateClock); err != nil {
		t.Fatalf("SubmitChange(%q): %v", changeID, err)
	}
}

func auditGateOpen(t *testing.T, g *PrivacyAssessmentGate, changeID, category string) string {
	t.Helper()
	id, err := g.OpenAssessment(changeID, category, auditGateClock)
	if err != nil {
		t.Fatalf("OpenAssessment(%q,%q): %v", changeID, category, err)
	}
	return id
}

func auditGateApprove(t *testing.T, g *PrivacyAssessmentGate, assessmentID string) {
	t.Helper()
	validUntil := auditGateClock.Add(60 * 24 * time.Hour)
	if err := g.SubmitConclusion(assessmentID, true, validUntil, auditGateClock); err != nil {
		t.Fatalf("SubmitConclusion(%q, approved): %v", assessmentID, err)
	}
}

func auditGateReject(t *testing.T, g *PrivacyAssessmentGate, assessmentID string) {
	t.Helper()
	validUntil := auditGateClock.Add(60 * 24 * time.Hour)
	if err := g.SubmitConclusion(assessmentID, false, validUntil, auditGateClock); err != nil {
		t.Fatalf("SubmitConclusion(%q, rejected): %v", assessmentID, err)
	}
}

func TestAuditGateSnapshotUnknownCategory(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk"})

	if _, err := g.CategorySnapshot("A-1", "billing"); !errors.Is(err, ErrCategoryUnknown) {
		t.Fatalf("snapshot unknown category err = %v, want ErrCategoryUnknown", err)
	}
	if _, err := g.CategorySnapshot("A-missing", "contact"); !errors.Is(err, ErrActivityNotFound) {
		t.Fatalf("snapshot missing activity err = %v, want ErrActivityNotFound", err)
	}
}

func TestAuditGateConclusionStateAndArgumentErrors(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk"})
	auditGateSubmit(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	id := auditGateOpen(t, g, "C-1", "contact")

	if err := g.SubmitConclusion("ASM-missing", true, auditGateClock.Add(time.Hour), auditGateClock); !errors.Is(err, ErrAssessmentNotFound) {
		t.Fatalf("conclude missing err = %v, want ErrAssessmentNotFound", err)
	}
	past := auditGateClock.Add(-time.Second)
	if err := g.SubmitConclusion(id, true, past, auditGateClock); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("conclude with past validUntil err = %v, want ErrInvalidArgument", err)
	}
	auditGateApprove(t, g, id)
	if err := g.SubmitConclusion(id, true, auditGateClock.Add(time.Hour), auditGateClock); !errors.Is(err, ErrAssessmentConcluded) {
		t.Fatalf("double conclude err = %v, want ErrAssessmentConcluded", err)
	}
	if err := g.MarkAssessmentExpired(id, auditGateClock.Add(24*time.Hour)); err != nil {
		t.Fatalf("MarkAssessmentExpired: %v", err)
	}
	if err := g.SubmitConclusion(id, false, auditGateClock.Add(time.Hour), auditGateClock); !errors.Is(err, ErrAssessmentExpired) {
		t.Fatalf("conclude expired err = %v, want ErrAssessmentExpired", err)
	}
	if err := g.MarkAssessmentExpired(id, auditGateClock.Add(48*time.Hour)); !errors.Is(err, ErrAssessmentExpired) {
		t.Fatalf("double expire err = %v, want ErrAssessmentExpired", err)
	}
	if _, err := g.AssessmentInfo("ASM-missing"); !errors.Is(err, ErrAssessmentNotFound) {
		t.Fatalf("AssessmentInfo missing err = %v, want ErrAssessmentNotFound", err)
	}
	if err := g.MarkAssessmentExpired("ASM-missing", auditGateClock); !errors.Is(err, ErrAssessmentNotFound) {
		t.Fatalf("MarkExpired missing err = %v, want ErrAssessmentNotFound", err)
	}
}

func TestAuditGateAllCategoriesRejectedMarksChangeRejected(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})
	auditGateSubmit(t, g, "C-1", "A-1", []string{"contact", "billing"}, "external crm")
	contact := auditGateOpen(t, g, "C-1", "contact")
	billing := auditGateOpen(t, g, "C-1", "billing")

	auditGateReject(t, g, contact)
	if status, err := g.ChangeStatus("C-1"); err != nil || status != ChangeDraft {
		t.Fatalf("after one rejection status = %q, %v; want draft", status, err)
	}
	auditGateReject(t, g, billing)
	if status, err := g.ChangeStatus("C-1"); err != nil || status != ChangeRejected {
		t.Fatalf("after all rejected status = %q, %v; want rejected", status, err)
	}
	if err := g.ReleaseCategory("C-1", "contact", auditGateClock); !errors.Is(err, ErrAssessmentNotApproved) {
		t.Fatalf("release rejected contact err = %v, want ErrAssessmentNotApproved", err)
	}
	contactState, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("snapshot contact: %v", err)
	}
	if contactState.Purpose != "support desk" || contactState.Status != CategoryPending {
		t.Fatalf("contact = %+v, want pending baseline", contactState)
	}
	billingState, err := g.CategorySnapshot("A-1", "billing")
	if err != nil {
		t.Fatalf("snapshot billing: %v", err)
	}
	if billingState.Purpose != "invoicing" || billingState.Status != CategoryPending {
		t.Fatalf("billing = %+v, want pending baseline", billingState)
	}
}

func TestAuditGateCrossChangeSameCategoryMergesAndChainsRollback(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk"})
	auditGateSubmit(t, g, "C-1", "A-1", []string{"contact"}, "external call center")
	auditGateSubmit(t, g, "C-2", "A-1", []string{"contact"}, "outsourced hotline")

	first := auditGateOpen(t, g, "C-1", "contact")
	merged, err := g.OpenAssessment("C-2", "contact", auditGateClock)
	if err != nil {
		t.Fatalf("OpenAssessment C-2: %v", err)
	}
	if merged != first {
		t.Fatalf("cross-change assessment = %q, want merged %q", merged, first)
	}
	for _, changeID := range []string{"C-1", "C-2"} {
		assessments := g.AssessmentsFor(changeID)
		if len(assessments) != 1 || assessments[0].ID != first {
			t.Fatalf("AssessmentsFor(%s) = %+v, want shared %q", changeID, assessments, first)
		}
	}

	auditGateApprove(t, g, first)
	if err := g.ReleaseCategory("C-1", "contact", auditGateClock); err != nil {
		t.Fatalf("release C-1: %v", err)
	}
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if state.Purpose != "external call center" || state.PreviousPurpose != "support desk" || state.Status != CategoryEffective {
		t.Fatalf("after C-1 release = %+v", state)
	}

	if err := g.ReleaseCategory("C-2", "contact", auditGateClock); err != nil {
		t.Fatalf("release C-2 merged assessment: %v", err)
	}
	state, err = g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("snapshot after C-2: %v", err)
	}
	if state.Purpose != "outsourced hotline" || state.PreviousPurpose != "external call center" {
		t.Fatalf("chained purpose = %q prev=%q, want outsourced hotline / external call center", state.Purpose, state.PreviousPurpose)
	}
	if status, _ := g.ChangeStatus("C-1"); status != ChangeFullyEffective {
		t.Fatalf("C-1 status = %q, want fully_effective (release record retained)", status)
	}
	if status, _ := g.ChangeStatus("C-2"); status != ChangeFullyEffective {
		t.Fatalf("C-2 status = %q, want fully_effective", status)
	}

	if err := g.MarkAssessmentExpired(first, auditGateClock.Add(24*time.Hour)); err != nil {
		t.Fatalf("expire: %v", err)
	}
	state, err = g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("snapshot after expiry: %v", err)
	}
	if state.Status != CategoryExpired || state.Purpose != "external call center" {
		t.Fatalf("rollback = %+v, want expired reverted to previous approved purpose external call center", state)
	}
	if state.AssessmentID != first || state.AssessmentVersion != 1 {
		t.Fatalf("binding history lost: %q v%d", state.AssessmentID, state.AssessmentVersion)
	}
	history := g.AssessmentsFor("C-1")
	if len(history) != 1 || history[0].Status != AssessmentExpired {
		t.Fatalf("assessment history not retained: %+v", history)
	}
}

func TestAuditGateApprovedCategorySurvivesSiblingOutcome(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})
	auditGateSubmit(t, g, "C-1", "A-1", []string{"contact", "billing"}, "external crm")
	contactID := auditGateOpen(t, g, "C-1", "contact")
	billingID := auditGateOpen(t, g, "C-1", "billing")
	auditGateApprove(t, g, contactID)
	auditGateReject(t, g, billingID)

	if err := g.ReleaseCategory("C-1", "contact", auditGateClock); err != nil {
		t.Fatalf("release contact: %v", err)
	}
	if err := g.ReleaseCategory("C-1", "billing", auditGateClock); !errors.Is(err, ErrAssessmentNotApproved) {
		t.Fatalf("release billing want ErrAssessmentNotApproved, got %v", err)
	}
	contact, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("contact snapshot: %v", err)
	}
	if contact.Status != CategoryEffective || contact.Purpose != "external crm" || contact.AssessmentID != contactID {
		t.Fatalf("approved contact disturbed by sibling rejection: %+v", contact)
	}
	if status, _ := g.ChangeStatus("C-1"); status != ChangePartiallyEffective {
		t.Fatalf("change status = %q, want partially_effective", status)
	}

	if err := g.MarkAssessmentExpired(billingID, auditGateClock.Add(2*time.Hour)); err != nil {
		t.Fatalf("expire billing candidate: %v", err)
	}
	contact, _ = g.CategorySnapshot("A-1", "contact")
	if contact.Status != CategoryEffective || contact.Purpose != "external crm" {
		t.Fatalf("contact disturbed by sibling expiry: %+v", contact)
	}
	billing, _ := g.CategorySnapshot("A-1", "billing")
	if billing.Status != CategoryPending || billing.Purpose != "invoicing" {
		t.Fatalf("billing candidate expiry should reset to baseline: %+v", billing)
	}
}

func TestAuditGateReopenAfterRejectedExpiryBindsNewVersion(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk"})
	auditGateSubmit(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	first := auditGateOpen(t, g, "C-1", "contact")
	auditGateReject(t, g, first)
	if err := g.MarkAssessmentExpired(first, auditGateClock.Add(time.Hour)); err != nil {
		t.Fatalf("expire rejected: %v", err)
	}
	second, err := g.OpenAssessment("C-1", "contact", auditGateClock.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if second == first {
		t.Fatalf("reopen reused expired assessment %q", first)
	}
	info, err := g.AssessmentInfo(second)
	if err != nil || info.Version != 2 || info.Status != AssessmentInProgress {
		t.Fatalf("new assessment info = %+v, %v; want v2 in_progress", info, err)
	}
	if err := g.ReleaseCategory("C-1", "contact", auditGateClock.Add(2*time.Hour)); !errors.Is(err, ErrAssessmentPending) {
		t.Fatalf("release without new conclusion err = %v, want ErrAssessmentPending (old verdict must not be reused)", err)
	}
	auditGateApprove(t, g, second)
	if err := g.ReleaseCategory("C-1", "contact", auditGateClock.Add(3*time.Hour)); err != nil {
		t.Fatalf("release v2: %v", err)
	}
	state, _ := g.CategorySnapshot("A-1", "contact")
	if state.AssessmentID != second || state.AssessmentVersion != 2 || state.Status != CategoryEffective {
		t.Fatalf("binding = %q v%d %s, want %q v2 effective", state.AssessmentID, state.AssessmentVersion, state.Status, second)
	}
}

func TestAuditGateReleaseHonorsValidityWindow(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk"})
	auditGateSubmit(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	id := auditGateOpen(t, g, "C-1", "contact")
	concludedAt := auditGateClock
	if err := g.SubmitConclusion(id, true, concludedAt.Add(time.Hour), concludedAt); err != nil {
		t.Fatalf("conclude: %v", err)
	}
	err := g.ReleaseCategory("C-1", "contact", concludedAt.Add(2*time.Hour))
	if !errors.Is(err, ErrAssessmentExpired) {
		t.Fatalf("late release err = %v, want ErrAssessmentExpired", err)
	}
	state, _ := g.CategorySnapshot("A-1", "contact")
	if state.Status != CategoryPending || state.Purpose != "support desk" {
		t.Fatalf("state after time-expired release = %+v, want pending baseline", state)
	}
}

func TestAuditGateLedgerFullOrderAndDefensiveCopy(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk"})
	auditGateSubmit(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	id := auditGateOpen(t, g, "C-1", "contact")
	auditGateApprove(t, g, id)
	if err := g.ReleaseCategory("C-1", "contact", auditGateClock); err != nil {
		t.Fatalf("release: %v", err)
	}
	if err := g.MarkAssessmentExpired(id, auditGateClock.Add(24*time.Hour)); err != nil {
		t.Fatalf("expire: %v", err)
	}

	ledger := g.ExportLedger()
	wantActions := []string{
		ledgerRegisterActivity,
		ledgerSubmitChange,
		ledgerOpenAssessment,
		ledgerConcludeAssessment,
		ledgerReleaseCategory,
		ledgerExpireAssessment,
	}
	if len(ledger) != len(wantActions) {
		t.Fatalf("ledger len = %d, want %d: %+v", len(ledger), len(wantActions), ledger)
	}
	for i, want := range wantActions {
		if ledger[i].Action != want {
			t.Fatalf("ledger[%d].Action = %q, want %q", i, ledger[i].Action, want)
		}
	}
	if ledger[5].AssessmentID != id || ledger[5].Category != "contact" || ledger[5].ChangeID != "C-1" {
		t.Fatalf("expire entry = %+v", ledger[5])
	}

	ledger[0].Action = "tampered"
	ledger = append(ledger, LedgerEntry{Action: "extra"})
	again := g.ExportLedger()
	if len(again) != len(wantActions) || again[0].Action != ledgerRegisterActivity {
		t.Fatalf("ExportLedger returned mutable backing state: len=%d action=%q", len(again), again[0].Action)
	}
}

func TestAuditGateInvalidSubmitInputs(t *testing.T) {
	g := auditGateNew(t)
	auditGateRegister(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})

	if err := g.SubmitChange("C-empty", "A-1", []string{"contact"}, "", auditGateClock); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("empty purpose err = %v, want ErrInvalidArgument", err)
	}
	if err := g.SubmitChange("C-dup", "A-1", []string{"contact", "contact"}, "external", auditGateClock); !errors.Is(err, ErrInvalidArgument) {
		t.Fatalf("duplicate categories err = %v, want ErrInvalidArgument", err)
	}
	if err := g.SubmitChange("C-missing-activity", "A-ghost", []string{"contact"}, "external", auditGateClock); !errors.Is(err, ErrActivityNotFound) {
		t.Fatalf("unknown activity err = %v, want ErrActivityNotFound", err)
	}
	if _, err := g.ChangeStatus("C-dup"); !errors.Is(err, ErrChangeNotFound) {
		t.Fatalf("failed submit created change: status err = %v, want ErrChangeNotFound", err)
	}

	if err := g.DeactivateActivity("A-1"); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if err := g.SubmitChange("C-after-off", "A-1", []string{"contact"}, "external", auditGateClock); !errors.Is(err, ErrActivityInactive) {
		t.Fatalf("submit after deactivate err = %v, want ErrActivityInactive", err)
	}
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil || state.Purpose != "support desk" {
		t.Fatalf("state after deactivate = %+v, %v", state, err)
	}
}

func TestAuditGateConcurrentReleasesAreSafe(t *testing.T) {
	g := auditGateNew(t)
	categories := []string{"c0", "c1", "c2", "c3", "c4", "c5", "c6", "c7"}
	baseline := make(map[string]string, len(categories))
	for _, category := range categories {
		baseline[category] = "baseline-" + category
	}
	auditGateRegister(t, g, "A-1", baseline)
	auditGateSubmit(t, g, "C-1", "A-1", categories, "new-purpose")

	ids := make(map[string]string, len(categories))
	for _, category := range categories {
		ids[category] = auditGateOpen(t, g, "C-1", category)
		auditGateApprove(t, g, ids[category])
	}

	var wg sync.WaitGroup
	errCh := make(chan error, len(categories))
	for _, category := range categories {
		wg.Add(1)
		go func(category string) {
			defer wg.Done()
			if err := g.ReleaseCategory("C-1", category, auditGateClock); err != nil {
				errCh <- fmt.Errorf("release %s: %w", category, err)
			}
		}(category)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent release: %v", err)
	}
	if status, err := g.ChangeStatus("C-1"); err != nil || status != ChangeFullyEffective {
		t.Fatalf("status = %q, %v; want fully_effective", status, err)
	}
	for _, category := range categories {
		state, err := g.CategorySnapshot("A-1", category)
		if err != nil {
			t.Fatalf("snapshot %s: %v", category, err)
		}
		if state.Status != CategoryEffective || state.Purpose != "new-purpose" || state.AssessmentID != ids[category] {
			t.Fatalf("category %s = %+v", category, state)
		}
	}
}

func TestAuditGateZeroValueGateUsable(t *testing.T) {
	g := &PrivacyAssessmentGate{}
	if err := g.RegisterActivity("A-0", map[string]string{"contact": "desk"}); err != nil {
		t.Fatalf("zero-value RegisterActivity: %v", err)
	}
	if err := g.SubmitChange("C-0", "A-0", []string{"contact"}, "crm", auditGateClock); err != nil {
		t.Fatalf("zero-value SubmitChange: %v", err)
	}
	id, err := g.OpenAssessment("C-0", "contact", auditGateClock)
	if err != nil {
		t.Fatalf("zero-value OpenAssessment: %v", err)
	}
	if err := g.SubmitConclusion(id, true, auditGateClock.Add(time.Hour), auditGateClock); err != nil {
		t.Fatalf("zero-value conclusion: %v", err)
	}
	if err := g.ReleaseCategory("C-0", "contact", auditGateClock); err != nil {
		t.Fatalf("zero-value release: %v", err)
	}
	if status, err := g.ChangeStatus("C-0"); err != nil || status != ChangeFullyEffective {
		t.Fatalf("zero-value status = %q %v", status, err)
	}
}
