package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-10"
)

func hardeningClock() time.Time { return procureBase }

func TestHardeningRegisterRejectsMissingFields(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(hardeningClock())
	valid := impl.SupplierRegistration{
		SupplierID: "s", Name: "N", Category: "electronics",
		LegalEntity: "LE", BankAccount: "BA",
	}
	cases := []impl.SupplierRegistration{
		func() impl.SupplierRegistration { r := valid; r.SupplierID = ""; return r }(),
		func() impl.SupplierRegistration { r := valid; r.Name = ""; return r }(),
		func() impl.SupplierRegistration { r := valid; r.Category = ""; return r }(),
		func() impl.SupplierRegistration { r := valid; r.LegalEntity = ""; return r }(),
		func() impl.SupplierRegistration { r := valid; r.BankAccount = ""; return r }(),
	}
	for i, reg := range cases {
		if _, err := p.Register(reg); !errors.Is(err, impl.ErrInvalidSupplier) {
			t.Fatalf("case %d Register error = %v, want ErrInvalidSupplier", i, err)
		}
	}
}

func TestHardeningBankAccountMatchDifferentLegalEntity(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(hardeningClock())
	registerSupplier(t, p, "s-old", "LE-OLD", "BA-SHARED")
	c, err := p.Register(impl.SupplierRegistration{
		SupplierID: "s-bank", Name: "Bank Twin", Category: "electronics",
		LegalEntity: "LE-NEW-ENTITY", BankAccount: "BA-SHARED",
	})
	if err != nil {
		t.Fatalf("Register bank twin error: %v", err)
	}
	if c.State != impl.CaseStateDuplicateReview {
		t.Fatalf("bank twin state = %q, want duplicate_review", c.State)
	}
	if !c.HasDuplicate || c.Duplicate.State != impl.DuplicateStatePending {
		t.Fatalf("review = %+v, want pending", c.Duplicate)
	}
	if c.Duplicate.MatchedOn != "bank_account" || c.Duplicate.MatchedSupplierID != "s-old" {
		t.Fatalf("match = %+v, want bank_account -> s-old", c.Duplicate)
	}

	c2, err := p.Register(impl.SupplierRegistration{
		SupplierID: "s-legal", Name: "Legal Twin", Category: "electronics",
		LegalEntity: "LE-OLD", BankAccount: "BA-OTHER",
	})
	if err != nil {
		t.Fatalf("Register legal twin error: %v", err)
	}
	if c2.Duplicate.MatchedOn != "legal_entity" || c2.Duplicate.MatchedSupplierID != "s-old" {
		t.Fatalf("legal match = %+v, want legal_entity -> s-old", c2.Duplicate)
	}
}

func TestHardeningUnknownQualificationItem(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(hardeningClock())
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if _, err := p.SubmitQualification("s-1", "q-bonus", "doc-x", procureBase.Add(24*time.Hour)); !errors.Is(err, impl.ErrUnknownQualification) {
		t.Fatalf("Submit unknown item error = %v, want ErrUnknownQualification", err)
	}
	if quals := p.Qualifications("s-1"); len(quals) != 0 {
		t.Fatalf("unknown item must not be stored, got %+v", quals)
	}
}

func TestHardeningValidateBlockedWhileDuplicatePending(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(hardeningClock())
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	registerSupplier(t, p, "s-2", "LE-1", "BA-2")
	if _, err := p.Validate("s-2"); !errors.Is(err, impl.ErrDuplicateReview) {
		t.Fatalf("Validate pending duplicate error = %v, want ErrDuplicateReview", err)
	}
	c, ok := p.CaseState("s-2")
	if !ok || c.State != impl.CaseStateDuplicateReview || c.Attempts != 0 {
		t.Fatalf("case after blocked Validate = %+v ok=%v", c, ok)
	}
}

func TestHardeningInvalidAndRepeatedDecision(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(hardeningClock())
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	registerSupplier(t, p, "s-2", "LE-1", "BA-2")

	if _, err := p.ResolveDuplicate("s-2", "maybe"); !errors.Is(err, impl.ErrInvalidDecision) {
		t.Fatalf("invalid decision error = %v, want ErrInvalidDecision", err)
	}
	c, _ := p.CaseState("s-2")
	if c.Duplicate.State != impl.DuplicateStatePending || c.State != impl.CaseStateDuplicateReview {
		t.Fatalf("failed decision mutated review: %+v", c.Duplicate)
	}
	if _, err := p.ResolveDuplicate("s-2", "keep"); err != nil {
		t.Fatalf("keep error: %v", err)
	}
	if _, err := p.ResolveDuplicate("s-2", "reject"); !errors.Is(err, impl.ErrInvalidDecision) {
		t.Fatalf("second decision error = %v, want ErrInvalidDecision", err)
	}
	if _, err := p.ResolveDuplicate("s-1", "keep"); !errors.Is(err, impl.ErrInvalidDecision) {
		t.Fatalf("resolve without review error = %v, want ErrInvalidDecision", err)
	}
}

func TestHardeningReplacementThenValidateSeesNewDoc(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-old", procureBase.Add(-time.Hour)); err != nil {
		t.Fatalf("submit expired iso: %v", err)
	}
	if _, err := p.SubmitQualification("s-1", "q-warranty", "doc-w", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatalf("submit warranty: %v", err)
	}
	c, err := p.Validate("s-1")
	if err != nil || c.State != impl.CaseStatePendingSupplement || c.Attempts != 1 {
		t.Fatalf("first validate = %+v err=%v", c, err)
	}
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-new", procureBase.Add(40*24*time.Hour)); err != nil {
		t.Fatalf("replacement submit: %v", err)
	}
	quals := p.Qualifications("s-1")
	if len(quals) != 2 {
		t.Fatalf("qual count = %d, want 2 (one per item)", len(quals))
	}
	iso := quals[0]
	if iso.ItemCode != "q-iso" || iso.DocID != "doc-new" {
		t.Fatalf("q-iso record after replacement = %+v, want doc-new sorted first", iso)
	}
	c, err = p.Validate("s-1")
	if err != nil {
		t.Fatalf("validate after replacement error: %v", err)
	}
	if c.State != impl.CaseStateQualified || !c.QualifiedAt.Equal(procureBase) {
		t.Fatalf("case after replacement validate = %+v, want qualified at base", c)
	}
}

func TestHardeningActivationRecheckExpiryRollback(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(10*24*time.Hour))
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatalf("validate: %v", err)
	}
	later := procureBase.Add(11 * 24 * time.Hour)
	p.SetNow(later)
	if _, err := p.Activate("s-1"); !errors.Is(err, impl.ErrNotQualified) {
		t.Fatalf("activate after expiry error = %v, want ErrNotQualified", err)
	}
	c, _ := p.CaseState("s-1")
	if c.State != impl.CaseStatePendingSupplement {
		t.Fatalf("case after failed activation = %q, want pending_supplement", c.State)
	}
	supplier, _ := p.SupplierState("s-1")
	if supplier.State != impl.SupplierStatePotential {
		t.Fatalf("supplier after failed activation = %q, want potential", supplier.State)
	}

	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-iso-renew", later.Add(60*24*time.Hour)); err != nil {
		t.Fatalf("renew iso: %v", err)
	}
	if _, err := p.SubmitQualification("s-1", "q-warranty", "doc-war-renew", later.Add(60*24*time.Hour)); err != nil {
		t.Fatalf("renew warranty: %v", err)
	}
	if c, err := p.Validate("s-1"); err != nil || c.State != impl.CaseStateQualified {
		t.Fatalf("re-validate after renewal = %+v err=%v", c, err)
	}
	s, err := p.Activate("s-1")
	if err != nil {
		t.Fatalf("activate after renewal error: %v", err)
	}
	if s.State != impl.SupplierStateActive || !s.ActivatedAt.Equal(later) {
		t.Fatalf("activated = %+v, want active at %v", s, later)
	}
}

func TestHardeningSuspendedReactivationRedoesChecks(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-iso", procureBase.Add(10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SubmitQualification("s-1", "q-warranty", "doc-war", procureBase.Add(300*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Activate("s-1"); err != nil {
		t.Fatalf("first activate: %v", err)
	}
	later := procureBase.Add(11 * 24 * time.Hour)
	p.SetNow(later)
	n, err := p.SweepExpired(later)
	if err != nil || n != 1 {
		t.Fatalf("sweep n=%d err=%v", n, err)
	}
	s, _ := p.SupplierState("s-1")
	if s.State != impl.SupplierStateSuspended || s.SuspendReason == "" {
		t.Fatalf("after sweep = %+v", s)
	}

	if _, err := p.Activate("s-1"); !errors.Is(err, impl.ErrNotQualified) {
		t.Fatalf("reactivate without renewal error = %v, want ErrNotQualified", err)
	}
	s, _ = p.SupplierState("s-1")
	if s.State != impl.SupplierStateSuspended {
		t.Fatalf("failed reactivation changed supplier to %q", s.State)
	}

	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-iso-new", later.Add(60*24*time.Hour)); err != nil {
		t.Fatalf("renew iso: %v", err)
	}
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatalf("re-validate after renewal: %v", err)
	}
	s, err = p.Activate("s-1")
	if err != nil {
		t.Fatalf("reactivate after renewal error: %v", err)
	}
	if s.State != impl.SupplierStateActive || !s.ActivatedAt.Equal(later) {
		t.Fatalf("reactivated supplier = %+v, want active at %v", s, later)
	}
	if s.SuspendReason == "" || s.SuspendedAt.IsZero() {
		t.Fatalf("last suspension reason/time should be retained: %+v", s)
	}
}

func TestHardeningConcurrentActivateOnlyOneSucceeds(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	submitBothQualifications(t, p, "s-1", procureBase.Add(30*24*time.Hour))
	if _, err := p.Validate("s-1"); err != nil {
		t.Fatalf("validate: %v", err)
	}

	const goroutines = 64
	var wg sync.WaitGroup
	errCh := make(chan error, goroutines)
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Activate("s-1")
			errCh <- err
		}()
	}
	wg.Wait()
	close(errCh)

	successes := 0
	for err := range errCh {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrSupplierState) {
			t.Fatalf("concurrent Activate unexpected error: %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent activations succeeded = %d, want exactly 1", successes)
	}
	s, ok := p.SupplierState("s-1")
	if !ok || s.State != impl.SupplierStateActive {
		t.Fatalf("final supplier = %+v ok=%v, want active", s, ok)
	}
}

func TestHardeningSnapshotRestorePreservesReviewAndAttempts(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-old", "LE-OLD", "BA-1")
	registerSupplier(t, p, "s-new", "LE-OLD", "BA-2")
	if _, err := p.ResolveDuplicate("s-new", "keep"); err != nil {
		t.Fatalf("keep: %v", err)
	}
	if _, err := p.SubmitQualification("s-new", "q-iso", "doc-iso", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if c, err := p.Validate("s-new"); err != nil || c.Attempts != 1 || c.State != impl.CaseStatePendingSupplement {
		t.Fatalf("validate pending = %+v err=%v", c, err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	restored := newOnboardingDesk(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	c, ok := restored.CaseState("s-new")
	if !ok {
		t.Fatal("restored case missing")
	}
	if c.Attempts != 1 || c.State != impl.CaseStatePendingSupplement {
		t.Fatalf("restored case = %+v, want attempts=1 pending", c)
	}
	if !c.HasDuplicate || c.Duplicate.State != impl.DuplicateStateKept || c.Duplicate.MatchedOn != "legal_entity" {
		t.Fatalf("restored duplicate = %+v, want kept legal_entity", c.Duplicate)
	}
	if s, ok := restored.SupplierState("s-old"); !ok || s.State != impl.SupplierStatePotential {
		t.Fatalf("restored old supplier = %+v ok=%v", s, ok)
	}

	before, _ := restored.CaseState("s-new")
	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("corrupt restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := restored.CaseState("s-new")
	if !ok || after.Attempts != before.Attempts || after.State != before.State ||
		after.Duplicate.State != before.Duplicate.State {
		t.Fatalf("content changed after failed restore: before=%+v after=%+v", before, after)
	}
}

func TestHardeningQueriesReturnCopiesAndSorted(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)
	registerSupplier(t, p, "s-1", "LE-1", "BA-1")
	if _, err := p.SubmitQualification("s-1", "q-warranty", "doc-w", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SubmitQualification("s-1", "q-iso", "doc-i", procureBase.Add(30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	quals := p.Qualifications("s-1")
	if len(quals) != 2 || quals[0].ItemCode != "q-iso" || quals[1].ItemCode != "q-warranty" {
		t.Fatalf("sorted quals = %+v", quals)
	}
	quals[0].DocID = "MUTATED"
	quals = append(quals, impl.Qualification{ItemCode: "q-evil"})
	again := p.Qualifications("s-1")
	if again[0].DocID != "doc-i" || len(again) != 2 {
		t.Fatalf("Qualifications returned shared backing data: %+v", again)
	}

	c, _ := p.CaseState("s-1")
	c.Qualifications[0].DocID = "MUTATED-CASE"
	c.State = impl.CaseStateRejected
	c2, _ := p.CaseState("s-1")
	if c2.State != impl.CaseStateScreening || c2.Qualifications[0].DocID != "doc-i" {
		t.Fatalf("CaseState returned shared data: %+v", c2)
	}

	s, _ := p.SupplierState("s-1")
	s.State = impl.SupplierStateActive
	s2, _ := p.SupplierState("s-1")
	if s2.State != impl.SupplierStatePotential {
		t.Fatalf("SupplierState returned shared data: %+v", s2)
	}
}

func TestHardeningSweepOnlyActiveAndRecordsReason(t *testing.T) {
	p := newOnboardingDesk(t)
	p.SetNow(procureBase)

	registerSupplier(t, p, "active-expired", "LE-A", "BA-A")
	if _, err := p.SubmitQualification("active-expired", "q-iso", "d", procureBase.Add(10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SubmitQualification("active-expired", "q-warranty", "d", procureBase.Add(10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Validate("active-expired"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Activate("active-expired"); err != nil {
		t.Fatal(err)
	}

	registerSupplier(t, p, "active-healthy", "LE-B", "BA-B")
	submitBothQualifications(t, p, "active-healthy", procureBase.Add(300*24*time.Hour))
	if _, err := p.Validate("active-healthy"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Activate("active-healthy"); err != nil {
		t.Fatal(err)
	}

	registerSupplier(t, p, "suspended-one", "LE-C", "BA-C")
	submitBothQualifications(t, p, "suspended-one", procureBase.Add(300*24*time.Hour))
	if _, err := p.Validate("suspended-one"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Activate("suspended-one"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Suspend("suspended-one", "manual hold"); err != nil {
		t.Fatal(err)
	}

	registerSupplier(t, p, "potential-one", "LE-D", "BA-D")

	later := procureBase.Add(11 * 24 * time.Hour)
	n, err := p.SweepExpired(later)
	if err != nil || n != 1 {
		t.Fatalf("sweep n=%d err=%v, want 1", n, err)
	}
	bad, _ := p.SupplierState("active-expired")
	if bad.State != impl.SupplierStateSuspended || bad.SuspendReason == "" {
		t.Fatalf("expired active supplier = %+v", bad)
	}
	good, _ := p.SupplierState("active-healthy")
	if good.State != impl.SupplierStateActive {
		t.Fatalf("healthy supplier changed to %q", good.State)
	}
	held, _ := p.SupplierState("suspended-one")
	if held.State != impl.SupplierStateSuspended || held.SuspendReason != "manual hold" {
		t.Fatalf("manually suspended supplier altered: %+v", held)
	}
	pot, _ := p.SupplierState("potential-one")
	if pot.State != impl.SupplierStatePotential {
		t.Fatalf("potential supplier changed to %q", pot.State)
	}
	n2, err := p.SweepExpired(later)
	if err != nil || n2 != 0 {
		t.Fatalf("second sweep n=%d err=%v, want 0", n2, err)
	}
}

func TestHardeningUnknownAndMissingRecords(t *testing.T) {
	p := newOnboardingDesk(t)
	if _, ok := p.CaseState("ghost"); ok {
		t.Fatal("CaseState ghost should be false")
	}
	if _, ok := p.SupplierState("ghost"); ok {
		t.Fatal("SupplierState ghost should be false")
	}
	if quals := p.Qualifications("ghost"); quals != nil {
		t.Fatalf("Qualifications ghost = %+v, want nil", quals)
	}
	if _, err := p.Validate("ghost"); !errors.Is(err, impl.ErrSupplierNotFound) {
		t.Fatalf("Validate ghost err = %v", err)
	}
	if _, err := p.Activate("ghost"); !errors.Is(err, impl.ErrSupplierNotFound) {
		t.Fatalf("Activate ghost err = %v", err)
	}
	if _, err := p.Suspend("ghost", "x"); !errors.Is(err, impl.ErrSupplierNotFound) {
		t.Fatalf("Suspend ghost err = %v", err)
	}
	if _, err := p.ResolveDuplicate("ghost", "keep"); !errors.Is(err, impl.ErrSupplierNotFound) {
		t.Fatalf("ResolveDuplicate ghost err = %v", err)
	}
	if _, err := p.SubmitQualification("ghost", "q-iso", "d", time.Now()); !errors.Is(err, impl.ErrSupplierNotFound) {
		t.Fatalf("Submit ghost err = %v", err)
	}
}

func TestHardeningConfigExposed(t *testing.T) {
	cfg := impl.OnboardingConfig{
		RequiredByCategory: map[string][]string{"x": {"q-x"}},
		MaxResubmits:       2,
	}
	p := impl.NewProcureSupplierOnboarding(cfg)
	got := p.Config()
	if got.MaxResubmits != 2 || len(got.RequiredByCategory["x"]) != 1 || got.RequiredByCategory["x"][0] != "q-x" {
		t.Fatalf("Config() = %+v", got)
	}
}
