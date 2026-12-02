package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-05"
)

var warrantyBase = time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC)

func newWarranty(defaultDays, maxProofs, maxExtensions int) *impl.SupportWarrantyCoverage {
	return impl.NewSupportWarrantyCoverage(impl.WarrantyConfig{
		DefaultWarrantyDays:    defaultDays,
		MaxProofsPerSerial:     maxProofs,
		MaxExtensionsPerSerial: maxExtensions,
	})
}

func mustRegister(t *testing.T, s *impl.SupportWarrantyCoverage, serial, holder string) impl.WarrantyProfile {
	t.Helper()
	profile, err := s.Register(serial, holder, warrantyBase.AddDate(0, 0, -30))
	if err != nil {
		t.Fatalf("Register(%q, %q) failed: %v", serial, holder, err)
	}
	return profile
}

func validProof(proofID, serial, holder string, validUntil time.Time) impl.PurchaseProof {
	return impl.PurchaseProof{
		ProofID:     proofID,
		Serial:      serial,
		Holder:      holder,
		Region:      "CN",
		PurchasedAt: warrantyBase.AddDate(0, 0, -20),
		ValidUntil:  validUntil,
		Scope: impl.CoverageScope{
			Regions:    []string{"CN"},
			Components: []string{impl.ComponentBattery},
		},
	}
}

func validExtension(contractID, serial, holder string, endsAt time.Time) impl.ExtensionContract {
	return impl.ExtensionContract{
		ContractID: contractID,
		Serial:     serial,
		Holder:     holder,
		StartsAt:   warrantyBase.AddDate(0, 0, -10),
		EndsAt:     endsAt,
		Scope: impl.CoverageScope{
			Regions:    []string{"CN"},
			Components: []string{impl.ComponentBattery},
		},
	}
}

func mustAttachProof(t *testing.T, s *impl.SupportWarrantyCoverage, proof impl.PurchaseProof) impl.WarrantyProfile {
	t.Helper()
	profile, err := s.AttachProof(proof)
	if err != nil {
		t.Fatalf("AttachProof(%q) failed: %v", proof.ProofID, err)
	}
	return profile
}

func mustAttachExtension(t *testing.T, s *impl.SupportWarrantyCoverage, ext impl.ExtensionContract) impl.WarrantyProfile {
	t.Helper()
	profile, err := s.AddExtension(ext)
	if err != nil {
		t.Fatalf("AddExtension(%q) failed: %v", ext.ContractID, err)
	}
	return profile
}

func mustEvaluate(t *testing.T, s *impl.SupportWarrantyCoverage, serial, holder, ticket string) impl.CoverageDecision {
	t.Helper()
	decision, err := s.Evaluate(serial, holder, ticket)
	if err != nil {
		t.Fatalf("Evaluate(%q, %q, %q) failed: %v", serial, holder, ticket, err)
	}
	return decision
}

func TestRegisterRequiresUniqueSerial(t *testing.T) {
	s := newWarranty(365, 2, 2)
	profile := mustRegister(t, s, "SN-100", "alice")
	if profile.State != impl.ProfileStateRegistered {
		t.Fatalf("registered state = %q, want %q", profile.State, impl.ProfileStateRegistered)
	}
	if profile.EvidenceVersion != 1 {
		t.Fatalf("registered evidence version = %d, want 1", profile.EvidenceVersion)
	}
	if _, err := s.Register("SN-100", "bob", warrantyBase); !errors.Is(err, impl.ErrSerialExists) {
		t.Fatalf("duplicate serial error = %v, want ErrSerialExists", err)
	}
	if _, err := s.Register("   ", "bob", warrantyBase); !errors.Is(err, impl.ErrInvalidSerial) {
		t.Fatalf("blank serial error = %v, want ErrInvalidSerial", err)
	}
	if _, err := s.Register("SN-101", "  ", warrantyBase); !errors.Is(err, impl.ErrInvalidHolder) {
		t.Fatalf("blank holder error = %v, want ErrInvalidHolder", err)
	}
	if _, err := s.Register("SN-102", "carol", time.Time{}); !errors.Is(err, impl.ErrInvalidManufacture) {
		t.Fatalf("zero manufacture date error = %v, want ErrInvalidManufacture", err)
	}
}

func TestAttachProofValidatesHolderAndInterval(t *testing.T) {
	s := newWarranty(365, 3, 2)
	mustRegister(t, s, "SN-200", "alice")

	proof := validProof("PR-1", "SN-200", "alice", warrantyBase.AddDate(0, 0, 100))
	mustAttachProof(t, s, proof)

	wrongHolder := validProof("PR-2", "SN-200", "bob", warrantyBase.AddDate(0, 0, 120))
	if _, err := s.AttachProof(wrongHolder); !errors.Is(err, impl.ErrInvalidHolder) {
		t.Fatalf("wrong holder proof error = %v, want ErrInvalidHolder", err)
	}
	badInterval := validProof("PR-3", "SN-200", "alice", warrantyBase.AddDate(0, 0, -60))
	if _, err := s.AttachProof(badInterval); !errors.Is(err, impl.ErrInvalidInterval) {
		t.Fatalf("inverted interval error = %v, want ErrInvalidInterval", err)
	}
	if _, err := s.AttachProof(proof); !errors.Is(err, impl.ErrProofExists) {
		t.Fatalf("duplicate proof error = %v, want ErrProofExists", err)
	}
}

func TestProofLimitGoesToManualReview(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-300", "alice")
	mustAttachProof(t, s, validProof("PR-A", "SN-300", "alice", warrantyBase.AddDate(0, 0, 90)))
	mustAttachProof(t, s, validProof("PR-B", "SN-300", "alice", warrantyBase.AddDate(0, 0, 120)))

	third := validProof("PR-C", "SN-300", "alice", warrantyBase.AddDate(0, 0, 150))
	if _, err := s.AttachProof(third); !errors.Is(err, impl.ErrManualReview) {
		t.Fatalf("third proof error = %v, want ErrManualReview", err)
	}
	profile, ok := s.Profile("SN-300")
	if !ok {
		t.Fatal("profile SN-300 missing after manual review")
	}
	if len(profile.Proofs) != 2 {
		t.Fatalf("proof count = %d, want hard limit 2", len(profile.Proofs))
	}
	if profile.State == impl.ProfileStateDenied {
		t.Fatalf("profile state = %q, must not be denied on limit hit", profile.State)
	}
}

func TestExtensionScopeCannotExceedBase(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-400", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-400", "alice", warrantyBase.AddDate(0, 0, 100)))

	wider := validExtension("EX-1", "SN-400", "alice", warrantyBase.AddDate(0, 0, 200))
	wider.Scope.Components = []string{impl.ComponentWhole}
	if _, err := s.AddExtension(wider); !errors.Is(err, impl.ErrScopeNotAllowed) {
		t.Fatalf("widened scope error = %v, want ErrScopeNotAllowed", err)
	}

	same := validExtension("EX-2", "SN-400", "alice", warrantyBase.AddDate(0, 0, 200))
	profile := mustAttachExtension(t, s, same)
	if len(profile.Extensions) != 1 {
		t.Fatalf("extension count = %d, want 1", len(profile.Extensions))
	}
	if profile.Extensions[0].State != impl.ExtensionStatePending && profile.Extensions[0].State != impl.ExtensionStateActive {
		t.Fatalf("extension state = %q, want pending or active", profile.Extensions[0].State)
	}
}

func TestExtensionLimitGoesToManualReview(t *testing.T) {
	s := newWarranty(365, 2, 1)
	mustRegister(t, s, "SN-500", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-500", "alice", warrantyBase.AddDate(0, 0, 100)))
	mustAttachExtension(t, s, validExtension("EX-1", "SN-500", "alice", warrantyBase.AddDate(0, 0, 200)))

	second := validExtension("EX-2", "SN-500", "alice", warrantyBase.AddDate(0, 0, 250))
	if _, err := s.AddExtension(second); !errors.Is(err, impl.ErrManualReview) {
		t.Fatalf("second extension error = %v, want ErrManualReview", err)
	}
	profile, ok := s.Profile("SN-500")
	if !ok || len(profile.Extensions) != 1 {
		t.Fatalf("profile extensions = %+v ok=%v, want exactly one", profile.Extensions, ok)
	}
}

func TestEvaluateCoveredWithinProof(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-600", "alice")
	until := warrantyBase.AddDate(0, 0, 100)
	mustAttachProof(t, s, validProof("PR-1", "SN-600", "alice", until))
	s.SetNow(warrantyBase.AddDate(0, 0, 10))

	decision := mustEvaluate(t, s, "SN-600", "alice", "FT-600")
	if decision.State != impl.DecisionStateCovered {
		t.Fatalf("decision state = %q, want %q", decision.State, impl.DecisionStateCovered)
	}
	if !decision.CoveredUntil.Equal(until) {
		t.Fatalf("covered until = %s, want %s", decision.CoveredUntil, until)
	}
	if decision.EvidenceVersion != 1 {
		t.Fatalf("decision evidence version = %d, want 1", decision.EvidenceVersion)
	}
	if decision.DecisionID == "" {
		t.Fatal("decision id is empty")
	}
}

func TestEvaluateExpiredProofExcluded(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-700", "alice")
	until := warrantyBase.AddDate(0, 0, 30)
	mustAttachProof(t, s, validProof("PR-1", "SN-700", "alice", until))
	s.SetNow(warrantyBase.AddDate(0, 0, 60))

	decision := mustEvaluate(t, s, "SN-700", "alice", "FT-700")
	if decision.State != impl.DecisionStateExcluded {
		t.Fatalf("decision state = %q, want %q", decision.State, impl.DecisionStateExcluded)
	}
	if !decision.CoveredUntil.Equal(until) {
		t.Fatalf("covered until = %s, want %s", decision.CoveredUntil, until)
	}
}

func TestEvaluateHolderMismatchExcluded(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-800", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-800", "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 5))

	decision := mustEvaluate(t, s, "SN-800", "mallory", "FT-800")
	if decision.State != impl.DecisionStateExcluded {
		t.Fatalf("decision state = %q, want %q", decision.State, impl.DecisionStateExcluded)
	}
	if len(decision.Reasons) == 0 {
		t.Fatal("excluded decision has no reasons")
	}
}

func TestSameFaultTicketReturnsOriginalDecision(t *testing.T) {
	s := newWarranty(365, 3, 2)
	mustRegister(t, s, "SN-900", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-900", "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 10))

	first := mustEvaluate(t, s, "SN-900", "alice", "FT-900")
	mustAttachProof(t, s, validProof("PR-2", "SN-900", "alice", warrantyBase.AddDate(0, 0, 200)))

	again := mustEvaluate(t, s, "SN-900", "alice", "FT-900")
	if again.DecisionID != first.DecisionID {
		t.Fatalf("repeated decision id = %q, want original %q", again.DecisionID, first.DecisionID)
	}
	if again.EvidenceVersion != first.EvidenceVersion {
		t.Fatalf("repeated decision evidence version = %d, want %d", again.EvidenceVersion, first.EvidenceVersion)
	}
	fresh := mustEvaluate(t, s, "SN-900", "alice", "FT-901")
	if fresh.EvidenceVersion != 2 {
		t.Fatalf("fresh decision evidence version = %d, want 2", fresh.EvidenceVersion)
	}
}

func TestTransferInvalidatesOriginalHolder(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-1000", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-1000", "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 5))
	original := mustEvaluate(t, s, "SN-1000", "alice", "FT-1000")

	transferred, err := s.TransferOwnership("SN-1000", "bob")
	if err != nil {
		t.Fatalf("TransferOwnership failed: %v", err)
	}
	if transferred.Holder != "bob" || transferred.State != impl.ProfileStateTransferred {
		t.Fatalf("transferred profile = %+v, want bob transferred", transferred)
	}
	decision := mustEvaluate(t, s, "SN-1000", "alice", "FT-1001")
	if decision.State != impl.DecisionStateExcluded {
		t.Fatalf("original holder decision state = %q, want %q", decision.State, impl.DecisionStateExcluded)
	}
	stored, ok := s.Decision("FT-1000")
	if !ok || stored.State != impl.DecisionStateInvalidated {
		t.Fatalf("original decision = %+v ok=%v, want invalidated", stored, ok)
	}
	if stored.DecisionID != original.DecisionID {
		t.Fatalf("invalidated decision id = %q, want %q", stored.DecisionID, original.DecisionID)
	}
}

func TestTransferRetainsRepairHistory(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-1100", "alice")
	first, err := s.RecordRepair("SN-1100", "RP-1", "battery replaced")
	if err != nil {
		t.Fatalf("first RecordRepair failed: %v", err)
	}
	if first.Holder != "alice" {
		t.Fatalf("first repair holder = %q, want alice", first.Holder)
	}
	if _, err := s.RecordRepair("SN-1100", "RP-2", "port cleaned"); err != nil {
		t.Fatalf("second RecordRepair failed: %v", err)
	}
	if _, err := s.TransferOwnership("SN-1100", "bob"); err != nil {
		t.Fatalf("TransferOwnership failed: %v", err)
	}
	repairs := s.Repairs("SN-1100")
	if len(repairs) != 2 {
		t.Fatalf("repair history length = %d, want 2 after transfer", len(repairs))
	}
	latest, err := s.RecordRepair("SN-1100", "RP-3", "screen replaced")
	if err != nil {
		t.Fatalf("post-transfer RecordRepair failed: %v", err)
	}
	if latest.Holder != "bob" {
		t.Fatalf("post-transfer repair holder = %q, want bob", latest.Holder)
	}
	if got := len(s.Repairs("SN-1100")); got != 3 {
		t.Fatalf("repair history length = %d, want 3", got)
	}
}

func TestExpireAdvancesProfilesAndExtensions(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-1200", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-1200", "alice", warrantyBase.AddDate(0, 0, 10)))
	mustAttachExtension(t, s, validExtension("EX-1", "SN-1200", "alice", warrantyBase.AddDate(0, 0, 50)))

	activeAt := warrantyBase.AddDate(0, 0, 30)
	s.SetNow(activeAt)
	expired, err := s.Expire(activeAt)
	if err != nil {
		t.Fatalf("Expire(active) failed: %v", err)
	}
	if expired != 0 {
		t.Fatalf("expired profile count = %d, want 0 while extension active", expired)
	}
	profile, ok := s.Profile("SN-1200")
	if !ok {
		t.Fatal("profile SN-1200 missing")
	}
	if len(profile.Extensions) != 1 || profile.Extensions[0].State != impl.ExtensionStateActive {
		t.Fatalf("extension state = %+v, want active", profile.Extensions)
	}

	later := warrantyBase.AddDate(0, 0, 80)
	s.SetNow(later)
	expired, err = s.Expire(later)
	if err != nil {
		t.Fatalf("Expire(later) failed: %v", err)
	}
	if expired != 1 {
		t.Fatalf("expired profile count = %d, want 1", expired)
	}
	profile, ok = s.Profile("SN-1200")
	if !ok || profile.State != impl.ProfileStateExpired {
		t.Fatalf("profile state = %q ok=%v, want expired", profile.State, ok)
	}
	if profile.Extensions[0].State != impl.ExtensionStateExpired {
		t.Fatalf("extension state = %q, want expired", profile.Extensions[0].State)
	}
}

func TestSnapshotRestoreKeepsDecisions(t *testing.T) {
	s := newWarranty(365, 3, 2)
	mustRegister(t, s, "SN-1300", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-1300", "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 10))
	decision := mustEvaluate(t, s, "SN-1300", "alice", "FT-1300")
	if _, err := s.RecordRepair("SN-1300", "RP-1", "fan replaced"); err != nil {
		t.Fatalf("RecordRepair failed: %v", err)
	}

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarranty(365, 3, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stored, ok := restored.Decision("FT-1300")
	if !ok || stored.DecisionID != decision.DecisionID || stored.EvidenceVersion != decision.EvidenceVersion {
		t.Fatalf("restored decision = %+v ok=%v, want %+v", stored, ok, decision)
	}
	again := mustEvaluate(t, restored, "SN-1300", "alice", "FT-1300")
	if again.DecisionID != decision.DecisionID {
		t.Fatalf("decision after restore = %q, want %q", again.DecisionID, decision.DecisionID)
	}
	if got := restored.Repairs("SN-1300"); len(got) != 1 {
		t.Fatalf("restored repairs = %+v, want one record", got)
	}
	if err := restored.Restore([]byte(`{"profiles":[`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := restored.Decision("FT-1300"); !ok {
		t.Fatal("decision lost after rejected restore")
	}
}

func TestConcurrentEvaluateSameTicketSingleDecision(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-1400", "alice")
	mustAttachProof(t, s, validProof("PR-1", "SN-1400", "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 10))

	const workers = 16
	start := make(chan struct{})
	ids := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			decision, err := s.Evaluate("SN-1400", "alice", "FT-1400")
			ids[i] = decision.DecisionID
			errs[i] = err
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed: %v", i, err)
		}
	}
	for i := 1; i < workers; i++ {
		if ids[i] != ids[0] {
			t.Fatalf("decision id %q differs from %q at worker %d", ids[i], ids[0], i)
		}
	}
	if ids[0] == "" {
		t.Fatal("decision id is empty")
	}
}

func TestRecordRepairValidation(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-1500", "alice")
	if _, err := s.RecordRepair("SN-missing", "RP-1", "note"); !errors.Is(err, impl.ErrProfileNotFound) {
		t.Fatalf("unknown serial error = %v, want ErrProfileNotFound", err)
	}
	if _, err := s.RecordRepair("SN-1500", "  ", "note"); !errors.Is(err, impl.ErrInvalidRepair) {
		t.Fatalf("blank repair id error = %v, want ErrInvalidRepair", err)
	}
	if _, err := s.RecordRepair("SN-1500", "RP-1", "battery replaced"); err != nil {
		t.Fatalf("valid RecordRepair failed: %v", err)
	}
	if _, err := s.RecordRepair("SN-1500", "RP-1", "duplicate"); !errors.Is(err, impl.ErrRepairExists) {
		t.Fatalf("duplicate repair error = %v, want ErrRepairExists", err)
	}
	if repairs := s.Repairs("SN-1500"); len(repairs) != 1 {
		t.Fatalf("repairs = %+v, want one record", repairs)
	}
}
