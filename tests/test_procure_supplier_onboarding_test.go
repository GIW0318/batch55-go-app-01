package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-10"
)

var procureBase = time.Date(2026, 5, 11, 8, 0, 0, 0, time.UTC)

func newOnboardingDesk(t *testing.T) *impl.ProcureSupplierOnboarding {
	t.Helper()
	return impl.NewProcureSupplierOnboarding(impl.OnboardingConfig{
		RequiredByCategory: map[string][]string{
			"electronics": {"q-iso", "q-warranty"},
		},
		MaxResubmits: 3,
	})
}

func registerSupplier(t *testing.T, p *impl.ProcureSupplierOnboarding, supplierID, legalEntity, bankAccount string) impl.OnboardingCase {
	t.Helper()
	c, err := p.Register(impl.SupplierRegistration{
		SupplierID:  supplierID,
		Name:        "Supplier " + supplierID,
		Category:    "electronics",
		LegalEntity: legalEntity,
		BankAccount: bankAccount,
	})
	if err != nil {
		t.Fatalf("Register(%q) error: %v", supplierID, err)
	}
	return c
}

func submitBothQualifications(t *testing.T, p *impl.ProcureSupplierOnboarding, supplierID string, validUntil time.Time) {
	t.Helper()
	if _, err := p.SubmitQualification(supplierID, "q-iso", "doc-iso-"+supplierID, validUntil); err != nil {
		t.Fatalf("SubmitQualification iso for %q error: %v", supplierID, err)
	}
	if _, err := p.SubmitQualification(supplierID, "q-warranty", "doc-warranty-"+supplierID, validUntil); err != nil {
		t.Fatalf("SubmitQualification warranty for %q error: %v", supplierID, err)
	}
}

func TestRegisterStartsScreening(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	c := registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if c.State != impl.CaseStateScreening {
		t.Fatalf("new case state = %q, want %q", c.State, impl.CaseStateScreening)
	}
	supplier, ok := p.SupplierState("s-1")
	if !ok || supplier.State != impl.SupplierStatePotential {
		t.Fatalf("new supplier = %+v ok=%v, want potential", supplier, ok)
	}
	if _, err := p.Register(impl.SupplierRegistration{SupplierID: "s-1", Name: "Dup", Category: "electronics", LegalEntity: "LE-9", BankAccount: "BA-9"}); !errors.Is(err, impl.ErrSupplierExists) {
		t.Fatalf("duplicate supplier error = %v, want %v", err, impl.ErrSupplierExists)
	}
	if _, err := p.Register(impl.SupplierRegistration{SupplierID: "s-2", Name: "Food", Category: "food", LegalEntity: "LE-2", BankAccount: "BA-2"}); !errors.Is(err, impl.ErrCategoryUnknown) {
		t.Fatalf("unknown category error = %v, want %v", err, impl.ErrCategoryUnknown)
	}
}

func TestDuplicateLegalEntityEntersReview(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	c := registerSupplier(t, p, "s-2", "LE-1", "BA-2")
	if c.State != impl.CaseStateDuplicateReview {
		t.Fatalf("duplicate case state = %q, want %q", c.State, impl.CaseStateDuplicateReview)
	}
	if !c.HasDuplicate || c.Duplicate.State != impl.DuplicateStatePending {
		t.Fatalf("duplicate review = %+v has=%v, want pending", c.Duplicate, c.HasDuplicate)
	}
	if c.Duplicate.MatchedOn != "legal_entity" || c.Duplicate.MatchedSupplierID != "s-1" {
		t.Fatalf("duplicate match = %+v, want legal entity s-1", c.Duplicate)
	}
}

func TestDuplicateRejectRejectsCase(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	registerSupplier(t, p, "s-2", "LE-1", "BA-2")
	c, err := p.ResolveDuplicate("s-2", "reject")
	if err != nil {
		t.Fatalf("ResolveDuplicate reject error: %v", err)
	}
	if c.State != impl.CaseStateRejected {
		t.Fatalf("case state after reject = %q, want %q", c.State, impl.CaseStateRejected)
	}
	if _, err := p.Activate("s-2"); !errors.Is(err, impl.ErrCaseRejected) {
		t.Fatalf("activate rejected case error = %v, want %v", err, impl.ErrCaseRejected)
	}
}

func TestDuplicateKeepReturnsToScreening(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	registerSupplier(t, p, "s-2", "LE-1", "BA-2")
	c, err := p.ResolveDuplicate("s-2", "keep")
	if err != nil {
		t.Fatalf("ResolveDuplicate keep error: %v", err)
	}
	if c.State != impl.CaseStateScreening {
		t.Fatalf("case state after keep = %q, want %q", c.State, impl.CaseStateScreening)
	}
	submitBothQualifications(t, p, "s-2", procureBase.Add(30*24*time.Hour))
	if _, err := p.Validate("s-2"); err != nil {
		t.Fatalf("Validate after keep error: %v", err)
	}
}

func TestActivateBlockedWhileDuplicatePending(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	registerSupplier(t, p, "s-2", "LE-1", "BA-2")
	if _, err := p.Activate("s-2"); !errors.Is(err, impl.ErrDuplicateReview) {
		t.Fatalf("activate pending duplicate error = %v, want %v", err, impl.ErrDuplicateReview)
	}
}

func TestMissingQualificationStaysPending(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-iso", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatalf("SubmitQualification error: %v", err)
	}
	c, err := p.Validate("s-1")
	if err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	if c.State != impl.CaseStatePendingSupplement || c.Attempts != 1 {
		t.Fatalf("case after missing item = %+v, want pending with one attempt", c)
	}
	if _, err := p.Activate("s-1"); !errors.Is(err, impl.ErrNotQualified) {
		t.Fatalf("activate pending case error = %v, want %v", err, impl.ErrNotQualified)
	}
}

func TestExpiredQualificationDoesNotCount(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-iso", procureBase.Add(-time.Hour)); err != nil {
		t.Fatalf("SubmitQualification iso error: %v", err)
	}
	if _, err := p.SubmitQualification("s-1", "q-warranty", "doc-warranty", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatalf("SubmitQualification warranty error: %v", err)
	}
	c, err := p.Validate("s-1")
	if err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	if c.State != impl.CaseStatePendingSupplement {
		t.Fatalf("case state with expired document = %q, want %q", c.State, impl.CaseStatePendingSupplement)
	}
}

func TestSubmitQualificationIdempotent(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-1", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatalf("first SubmitQualification error: %v", err)
	}
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-1", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatalf("duplicate SubmitQualification error: %v", err)
	}
	quals := p.Qualifications("s-1")
	if len(quals) != 1 || quals[0].DocID != "doc-1" {
		t.Fatalf("qualifications after duplicate = %+v, want one doc-1", quals)
	}
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-2", procureBase.Add(40*24*time.Hour)); err != nil {
		t.Fatalf("replacement SubmitQualification error: %v", err)
	}
	quals = p.Qualifications("s-1")
	if len(quals) != 1 || quals[0].DocID != "doc-2" {
		t.Fatalf("qualifications after replacement = %+v, want one doc-2", quals)
	}
}

func TestValidateAllValidQualifies(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(30*24*time.Hour))
	c, err := p.Validate("s-1")
	if err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	if c.State != impl.CaseStateQualified || !c.QualifiedAt.Equal(procureBase) {
		t.Fatalf("qualified case = %+v, want qualified at %v", c, procureBase)
	}
}

func TestResubmitLimitRejectsCase(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	for i := 0; i < 2; i++ {
		c, err := p.Validate("s-1")
		if err != nil {
			t.Fatalf("Validate attempt %d error: %v", i+1, err)
		}
		if c.State != impl.CaseStatePendingSupplement {
			t.Fatalf("attempt %d state = %q, want pending", i+1, c.State)
		}
	}
	c, err := p.Validate("s-1")
	if err != nil {
		t.Fatalf("third Validate error: %v", err)
	}
	if c.State != impl.CaseStateRejected || c.Attempts != 3 {
		t.Fatalf("third validation case = %+v, want rejected with three attempts", c)
	}
}

func TestActivateRequiresQualified(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(30*24*time.Hour))
	if _, err := p.Activate("s-1"); !errors.Is(err, impl.ErrNotQualified) {
		t.Fatalf("activate before validation error = %v, want %v", err, impl.ErrNotQualified)
	}
}

func TestActivateQualifiedSupplier(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(30*24*time.Hour))
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	supplier, err := p.Activate("s-1")
	if err != nil {
		t.Fatalf("Activate error: %v", err)
	}
	if supplier.State != impl.SupplierStateActive || !supplier.ActivatedAt.Equal(procureBase) {
		t.Fatalf("activated supplier = %+v, want active at %v", supplier, procureBase)
	}
}

func TestSweepExpiredSuspendsSupplier(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(10*24*time.Hour))
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	if _, err := p.Activate("s-1"); err != nil {
		t.Fatalf("Activate error: %v", err)
	}
	later := procureBase.Add(11 * 24 * time.Hour)
	p.SetNow(later)
	suspended, err := p.SweepExpired(later)
	if err != nil {
		t.Fatalf("SweepExpired error: %v", err)
	}
	if suspended != 1 {
		t.Fatalf("suspended count = %d, want 1", suspended)
	}
	supplier, ok := p.SupplierState("s-1")
	if !ok || supplier.State != impl.SupplierStateSuspended || supplier.SuspendReason == "" {
		t.Fatalf("supplier after sweep = %+v ok=%v, want suspended with reason", supplier, ok)
	}
}

func TestSuspendActiveSupplier(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(30*24*time.Hour))
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	if _, err := p.Activate("s-1"); err != nil {
		t.Fatalf("Activate error: %v", err)
	}
	supplier, err := p.Suspend("s-1", "quality audit")
	if err != nil {
		t.Fatalf("Suspend error: %v", err)
	}
	if supplier.State != impl.SupplierStateSuspended || supplier.SuspendReason != "quality audit" {
		t.Fatalf("suspended supplier = %+v, want suspended for quality audit", supplier)
	}
	if _, err := p.Suspend("s-1", "again"); !errors.Is(err, impl.ErrSupplierState) {
		t.Fatalf("second Suspend error = %v, want %v", err, impl.ErrSupplierState)
	}
}

func TestSnapshotRestoreKeepsOnboarding(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(30*24*time.Hour))
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	if _, err := p.Activate("s-1"); err != nil {
		t.Fatalf("Activate error: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newOnboardingDesk(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	c, ok := restored.CaseState("s-1")
	if !ok || c.State != impl.CaseStateQualified {
		t.Fatalf("restored case = %+v ok=%v, want qualified", c, ok)
	}
	if supplier, ok := restored.SupplierState("s-1"); !ok || supplier.State != impl.SupplierStateActive {
		t.Fatalf("restored supplier = %+v ok=%v, want active", supplier, ok)
	}
	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want %v", err, impl.ErrBadSnapshot)
	}
}
