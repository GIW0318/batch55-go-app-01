package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-04"
)

var privacyBaseTime = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

func newPrivacyGate(t *testing.T) *impl.PrivacyAssessmentGate {
	t.Helper()
	return impl.NewPrivacyAssessmentGate()
}

func mustRegisterActivity(t *testing.T, g *impl.PrivacyAssessmentGate, activityID string, baseline map[string]string) {
	t.Helper()
	if err := g.RegisterActivity(activityID, baseline); err != nil {
		t.Fatalf("RegisterActivity(%q): %v", activityID, err)
	}
}

func mustSubmitChange(t *testing.T, g *impl.PrivacyAssessmentGate, changeID, activityID string, categories []string, newPurpose string) {
	t.Helper()
	if err := g.SubmitChange(changeID, activityID, categories, newPurpose, privacyBaseTime); err != nil {
		t.Fatalf("SubmitChange(%q): %v", changeID, err)
	}
}

func mustOpenAssessment(t *testing.T, g *impl.PrivacyAssessmentGate, changeID, category string) string {
	t.Helper()
	id, err := g.OpenAssessment(changeID, category, privacyBaseTime)
	if err != nil {
		t.Fatalf("OpenAssessment(%q, %q): %v", changeID, category, err)
	}
	return id
}

func mustConclude(t *testing.T, g *impl.PrivacyAssessmentGate, assessmentID string, approved bool) {
	t.Helper()
	validUntil := privacyBaseTime.Add(30 * 24 * time.Hour)
	if err := g.SubmitConclusion(assessmentID, approved, validUntil, privacyBaseTime); err != nil {
		t.Fatalf("SubmitConclusion(%q): %v", assessmentID, err)
	}
}

func TestRegisterActivitySeedsBaseline(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("CategorySnapshot: %v", err)
	}
	if state.Purpose != "support desk" || state.Status != impl.CategoryPending {
		t.Fatalf("state = %+v, want baseline support desk in pending state", state)
	}
	if err := g.RegisterActivity("A-1", map[string]string{"contact": "other"}); !errors.Is(err, impl.ErrActivityExists) {
		t.Fatalf("duplicate RegisterActivity err = %v, want ErrActivityExists", err)
	}
	if _, err := g.CategorySnapshot("A-missing", "contact"); !errors.Is(err, impl.ErrActivityNotFound) {
		t.Fatalf("CategorySnapshot missing activity err = %v, want ErrActivityNotFound", err)
	}
}

func TestUnknownCategoryRejected(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	err := g.SubmitChange("C-1", "A-1", []string{"contact", "marketing"}, "external crm", privacyBaseTime)
	if !errors.Is(err, impl.ErrCategoryUnknown) {
		t.Fatalf("SubmitChange with unknown category err = %v, want ErrCategoryUnknown", err)
	}
	if _, err := g.ChangeStatus("C-1"); !errors.Is(err, impl.ErrChangeNotFound) {
		t.Fatalf("ChangeStatus for rejected change err = %v, want ErrChangeNotFound", err)
	}
}

func TestSubmitChangeStartsDraft(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact", "billing"}, "external crm")
	status, err := g.ChangeStatus("C-1")
	if err != nil {
		t.Fatalf("ChangeStatus: %v", err)
	}
	if status != impl.ChangeDraft {
		t.Fatalf("status = %q, want %q", status, impl.ChangeDraft)
	}
	if err := g.SubmitChange("C-1", "A-1", []string{"contact"}, "other purpose", privacyBaseTime); !errors.Is(err, impl.ErrChangeExists) {
		t.Fatalf("duplicate SubmitChange err = %v, want ErrChangeExists", err)
	}
}

func TestOpenAssessmentUniquePerCategory(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	first := mustOpenAssessment(t, g, "C-1", "contact")
	second, err := g.OpenAssessment("C-1", "contact", privacyBaseTime)
	if err != nil {
		t.Fatalf("second OpenAssessment: %v", err)
	}
	if first != second {
		t.Fatalf("assessment ids differ: %q and %q", first, second)
	}
	assessments := g.AssessmentsFor("C-1")
	if len(assessments) != 1 {
		t.Fatalf("len(AssessmentsFor) = %d, want 1", len(assessments))
	}
	if assessments[0].Version != 1 {
		t.Fatalf("version = %d, want 1", assessments[0].Version)
	}
}

func TestAssessmentVersionIncrementsAfterExpiry(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	first := mustOpenAssessment(t, g, "C-1", "contact")
	mustConclude(t, g, first, true)
	if err := g.ReleaseCategory("C-1", "contact", privacyBaseTime); err != nil {
		t.Fatalf("ReleaseCategory: %v", err)
	}
	if err := g.MarkAssessmentExpired(first, privacyBaseTime.Add(24*time.Hour)); err != nil {
		t.Fatalf("MarkAssessmentExpired: %v", err)
	}
	second, err := g.OpenAssessment("C-1", "contact", privacyBaseTime.Add(48*time.Hour))
	if err != nil {
		t.Fatalf("reopen assessment: %v", err)
	}
	if second == first {
		t.Fatalf("reopened assessment reused id %q, want a new assessment", first)
	}
	info, err := g.AssessmentInfo(second)
	if err != nil {
		t.Fatalf("AssessmentInfo: %v", err)
	}
	if info.Version != 2 {
		t.Fatalf("new assessment version = %d, want 2", info.Version)
	}
}

func TestReleaseWithoutConclusionRejected(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	mustOpenAssessment(t, g, "C-1", "contact")
	err := g.ReleaseCategory("C-1", "contact", privacyBaseTime)
	if !errors.Is(err, impl.ErrAssessmentPending) {
		t.Fatalf("ReleaseCategory err = %v, want ErrAssessmentPending", err)
	}
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("CategorySnapshot: %v", err)
	}
	if state.Status != impl.CategoryPending || state.Purpose != "support desk" {
		t.Fatalf("state = %+v, want pending baseline", state)
	}
}

func TestReleaseWithRejectedConclusionRejected(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	assessmentID := mustOpenAssessment(t, g, "C-1", "contact")
	mustConclude(t, g, assessmentID, false)
	err := g.ReleaseCategory("C-1", "contact", privacyBaseTime)
	if !errors.Is(err, impl.ErrAssessmentNotApproved) {
		t.Fatalf("ReleaseCategory err = %v, want ErrAssessmentNotApproved", err)
	}
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("CategorySnapshot: %v", err)
	}
	if state.Purpose != "support desk" {
		t.Fatalf("purpose = %q, want baseline support desk", state.Purpose)
	}
}

func TestApprovedReleaseActivatesCategory(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	assessmentID := mustOpenAssessment(t, g, "C-1", "contact")
	mustConclude(t, g, assessmentID, true)
	if err := g.ReleaseCategory("C-1", "contact", privacyBaseTime); err != nil {
		t.Fatalf("ReleaseCategory: %v", err)
	}
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("CategorySnapshot: %v", err)
	}
	if state.Status != impl.CategoryEffective || state.Purpose != "external crm" {
		t.Fatalf("state = %+v, want effective external crm", state)
	}
	if state.PreviousPurpose != "support desk" {
		t.Fatalf("previous purpose = %q, want support desk", state.PreviousPurpose)
	}
	if state.AssessmentID != assessmentID || state.AssessmentVersion != 1 {
		t.Fatalf("binding = %q v%d, want %q v1", state.AssessmentID, state.AssessmentVersion, assessmentID)
	}
	status, err := g.ChangeStatus("C-1")
	if err != nil {
		t.Fatalf("ChangeStatus: %v", err)
	}
	if status != impl.ChangeFullyEffective {
		t.Fatalf("change status = %q, want %q", status, impl.ChangeFullyEffective)
	}
}

func TestPartialEffectiveOnlyApprovedCategory(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact", "billing"}, "external crm")
	contactAssessment := mustOpenAssessment(t, g, "C-1", "contact")
	mustOpenAssessment(t, g, "C-1", "billing")
	mustConclude(t, g, contactAssessment, true)
	if err := g.ReleaseCategory("C-1", "contact", privacyBaseTime); err != nil {
		t.Fatalf("ReleaseCategory: %v", err)
	}
	contact, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("contact snapshot: %v", err)
	}
	if contact.Status != impl.CategoryEffective || contact.Purpose != "external crm" {
		t.Fatalf("contact = %+v, want new purpose in effect", contact)
	}
	billing, err := g.CategorySnapshot("A-1", "billing")
	if err != nil {
		t.Fatalf("billing snapshot: %v", err)
	}
	if billing.Status != impl.CategoryPending || billing.Purpose != "invoicing" {
		t.Fatalf("billing = %+v, want original processing", billing)
	}
	status, err := g.ChangeStatus("C-1")
	if err != nil {
		t.Fatalf("ChangeStatus: %v", err)
	}
	if status != impl.ChangePartiallyEffective {
		t.Fatalf("change status = %q, want %q", status, impl.ChangePartiallyEffective)
	}
}

func TestAllCategoriesReleaseFullyEffective(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact", "billing"}, "external crm")
	contactAssessment := mustOpenAssessment(t, g, "C-1", "contact")
	billingAssessment := mustOpenAssessment(t, g, "C-1", "billing")
	mustConclude(t, g, contactAssessment, true)
	mustConclude(t, g, billingAssessment, true)
	if err := g.ReleaseCategory("C-1", "contact", privacyBaseTime); err != nil {
		t.Fatalf("release contact: %v", err)
	}
	if err := g.ReleaseCategory("C-1", "billing", privacyBaseTime); err != nil {
		t.Fatalf("release billing: %v", err)
	}
	status, err := g.ChangeStatus("C-1")
	if err != nil {
		t.Fatalf("ChangeStatus: %v", err)
	}
	if status != impl.ChangeFullyEffective {
		t.Fatalf("change status = %q, want %q", status, impl.ChangeFullyEffective)
	}
	billing, err := g.CategorySnapshot("A-1", "billing")
	if err != nil {
		t.Fatalf("billing snapshot: %v", err)
	}
	if billing.Purpose != "external crm" || billing.Status != impl.CategoryEffective {
		t.Fatalf("billing = %+v, want effective new purpose", billing)
	}
}

func TestAssessmentExpiryRevertsOnlyBoundCategory(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk", "billing": "invoicing"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact", "billing"}, "external crm")
	contactAssessment := mustOpenAssessment(t, g, "C-1", "contact")
	billingAssessment := mustOpenAssessment(t, g, "C-1", "billing")
	mustConclude(t, g, contactAssessment, true)
	mustConclude(t, g, billingAssessment, true)
	if err := g.ReleaseCategory("C-1", "contact", privacyBaseTime); err != nil {
		t.Fatalf("release contact: %v", err)
	}
	if err := g.ReleaseCategory("C-1", "billing", privacyBaseTime); err != nil {
		t.Fatalf("release billing: %v", err)
	}
	if err := g.MarkAssessmentExpired(contactAssessment, privacyBaseTime.Add(24*time.Hour)); err != nil {
		t.Fatalf("MarkAssessmentExpired: %v", err)
	}
	contact, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("contact snapshot: %v", err)
	}
	if contact.Status != impl.CategoryExpired || contact.Purpose != "support desk" {
		t.Fatalf("contact = %+v, want reverted to support desk", contact)
	}
	billing, err := g.CategorySnapshot("A-1", "billing")
	if err != nil {
		t.Fatalf("billing snapshot: %v", err)
	}
	if billing.Status != impl.CategoryEffective || billing.Purpose != "external crm" {
		t.Fatalf("billing = %+v, want unaffected by other category expiry", billing)
	}
}

func TestExpiredAssessmentCannotReleaseNewCategory(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	assessmentID := mustOpenAssessment(t, g, "C-1", "contact")
	mustConclude(t, g, assessmentID, true)
	if err := g.MarkAssessmentExpired(assessmentID, privacyBaseTime.Add(24*time.Hour)); err != nil {
		t.Fatalf("MarkAssessmentExpired: %v", err)
	}
	err := g.ReleaseCategory("C-1", "contact", privacyBaseTime.Add(48*time.Hour))
	if !errors.Is(err, impl.ErrAssessmentExpired) {
		t.Fatalf("ReleaseCategory err = %v, want ErrAssessmentExpired", err)
	}
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("CategorySnapshot: %v", err)
	}
	if state.Status != impl.CategoryPending || state.Purpose != "support desk" {
		t.Fatalf("state = %+v, want pending baseline", state)
	}
}

func TestDeactivateActivityRejectsNewChange(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	if err := g.DeactivateActivity("A-1"); err != nil {
		t.Fatalf("DeactivateActivity: %v", err)
	}
	err := g.SubmitChange("C-1", "A-1", []string{"contact"}, "external crm", privacyBaseTime)
	if !errors.Is(err, impl.ErrActivityInactive) {
		t.Fatalf("SubmitChange after deactivation err = %v, want ErrActivityInactive", err)
	}
	if err := g.DeactivateActivity("A-missing"); !errors.Is(err, impl.ErrActivityNotFound) {
		t.Fatalf("DeactivateActivity missing err = %v, want ErrActivityNotFound", err)
	}
	state, err := g.CategorySnapshot("A-1", "contact")
	if err != nil {
		t.Fatalf("CategorySnapshot: %v", err)
	}
	if state.Purpose != "support desk" {
		t.Fatalf("purpose = %q, want baseline retained", state.Purpose)
	}
}

func TestExportLedgerRecordsAssessmentsAndReleases(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	assessmentID := mustOpenAssessment(t, g, "C-1", "contact")
	mustConclude(t, g, assessmentID, true)
	if err := g.ReleaseCategory("C-1", "contact", privacyBaseTime); err != nil {
		t.Fatalf("ReleaseCategory: %v", err)
	}
	ledger := g.ExportLedger()
	if len(ledger) != 5 {
		t.Fatalf("len(ledger) = %d, want 5", len(ledger))
	}
	wantActions := []string{"register_activity", "submit_change", "open_assessment", "conclude_assessment", "release_category"}
	for i, want := range wantActions {
		if ledger[i].Action != want {
			t.Fatalf("ledger[%d].Action = %q, want %q", i, ledger[i].Action, want)
		}
	}
	if ledger[4].AssessmentID != assessmentID || ledger[4].Category != "contact" {
		t.Fatalf("release entry = %+v, want assessment %q category contact", ledger[4], assessmentID)
	}
}

func TestConcurrentOpenAssessmentReturnsSingle(t *testing.T) {
	g := newPrivacyGate(t)
	mustRegisterActivity(t, g, "A-1", map[string]string{"contact": "support desk"})
	mustSubmitChange(t, g, "C-1", "A-1", []string{"contact"}, "external crm")
	const workers = 16
	var wg sync.WaitGroup
	idCh := make(chan string, workers)
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := g.OpenAssessment("C-1", "contact", privacyBaseTime)
			if err != nil {
				errCh <- err
				return
			}
			idCh <- id
		}()
	}
	wg.Wait()
	close(idCh)
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent OpenAssessment: %v", err)
	}
	var first string
	count := 0
	for id := range idCh {
		if count == 0 {
			first = id
		} else if id != first {
			t.Fatalf("assessment ids differ: %q and %q", first, id)
		}
		count++
	}
	if count != workers {
		t.Fatalf("successful opens = %d, want %d", count, workers)
	}
	if got := len(g.AssessmentsFor("C-1")); got != 1 {
		t.Fatalf("len(AssessmentsFor) = %d, want 1", got)
	}
}
