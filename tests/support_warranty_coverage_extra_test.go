package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-05"
)

// This extra suite exercises the behaviours called out in the task brief that
// the shipped 15 tests only cover partially (fallback warranty, parallel-import
// region boundary, max-of-endpoints synthesis, transfer conflict gate, snapshot
// atomicity, cascading invalidation and the remaining validation branches).
// It reuses the fixtures declared in test_support_warranty_coverage_test.go.

func zzMustErrIs(t *testing.T, err error, target error, label string) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("%s: error = %v, want %v", label, err, target)
	}
}

func TestZZExtraFallbackWithoutProofUsesManufactureDays(t *testing.T) {
	s := newWarranty(365, 2, 2)
	manufactured := warrantyBase.AddDate(0, 0, -30)
	profile := mustRegister(t, s, "SN-ZZ-FB", "alice")
	if !profile.ManufacturedAt.Equal(manufactured) {
		t.Fatalf("manufacturedAt = %s, want %s", profile.ManufacturedAt, manufactured)
	}

	s.SetNow(warrantyBase.AddDate(0, 0, 5))
	covered := mustEvaluate(t, s, "SN-ZZ-FB", "alice", "FT-ZZ-FB-1")
	if covered.State != impl.DecisionStateCovered {
		t.Fatalf("fallback decision state = %q, want covered_in (reasons=%v)", covered.State, covered.Reasons)
	}
	if !covered.CoveredFrom.Equal(manufactured) {
		t.Fatalf("fallback from = %s, want manufacture %s", covered.CoveredFrom, manufactured)
	}
	wantUntil := manufactured.AddDate(0, 0, 365)
	if !covered.CoveredUntil.Equal(wantUntil) {
		t.Fatalf("fallback until = %s, want mfg+365d %s", covered.CoveredUntil, wantUntil)
	}
	if covered.EvidenceVersion != 1 {
		t.Fatalf("fallback evidence version = %d, want baseline 1", covered.EvidenceVersion)
	}

	s.SetNow(wantUntil.AddDate(0, 0, 1))
	expired := mustEvaluate(t, s, "SN-ZZ-FB", "alice", "FT-ZZ-FB-2")
	if expired.State != impl.DecisionStateExcluded {
		t.Fatalf("post-fallback decision state = %q, want covered_out", expired.State)
	}
}

func TestZZExtraParallelImportRegionBoundaryGoesReview(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-ZZ-REG", "alice")

	proof := validProof("PR-ZZ-REG", "SN-ZZ-REG", "alice", warrantyBase.AddDate(0, 0, 100))
	proof.Region = "US"
	proof.Scope.Regions = []string{"CN"}
	mustAttachProof(t, s, proof)

	s.SetNow(warrantyBase.AddDate(0, 0, 10))
	decision := mustEvaluate(t, s, "SN-ZZ-REG", "alice", "FT-ZZ-REG")
	if decision.State != impl.DecisionStateReview {
		t.Fatalf("parallel import decision state = %q, want review_required (reasons=%v)", decision.State, decision.Reasons)
	}
	if len(decision.Reasons) == 0 {
		t.Fatal("review decision must carry reasons")
	}

	replay := mustEvaluate(t, s, "SN-ZZ-REG", "alice", "FT-ZZ-REG")
	if replay.DecisionID != decision.DecisionID || replay.State != impl.DecisionStateReview {
		t.Fatalf("review replay = %+v, want frozen %+v", replay, decision)
	}

	// The mirrored mismatch (registration CN, scope US) is also out of region.
	mustRegister(t, s, "SN-ZZ-REG2", "bob")
	proof2 := validProof("PR-ZZ-REG2", "SN-ZZ-REG2", "bob", warrantyBase.AddDate(0, 0, 100))
	proof2.Region = "CN"
	proof2.Scope.Regions = []string{"US"}
	mustAttachProof(t, s, proof2)
	review2 := mustEvaluate(t, s, "SN-ZZ-REG2", "bob", "FT-ZZ-REG2")
	if review2.State != impl.DecisionStateReview {
		t.Fatalf("mirrored region decision state = %q, want review_required", review2.State)
	}

	// A self-consistent regional proof stays covered.
	mustRegister(t, s, "SN-ZZ-REG3", "carol")
	mustAttachProof(t, s, validProof("PR-ZZ-REG3", "SN-ZZ-REG3", "carol", warrantyBase.AddDate(0, 0, 100)))
	ok := mustEvaluate(t, s, "SN-ZZ-REG3", "carol", "FT-ZZ-REG3")
	if ok.State != impl.DecisionStateCovered {
		t.Fatalf("consistent region decision state = %q, want covered_in (reasons=%v)", ok.State, ok.Reasons)
	}
}

func TestZZExtraSynthesisUsesLatestEndpointNotSum(t *testing.T) {
	s := newWarranty(365, 2, 3)
	mustRegister(t, s, "SN-ZZ-SUM", "alice")
	proofUntil := warrantyBase.AddDate(0, 0, 100)
	mustAttachProof(t, s, validProof("PR-ZZ-SUM", "SN-ZZ-SUM", "alice", proofUntil))

	ext1End := warrantyBase.AddDate(0, 0, 200)
	ext2End := warrantyBase.AddDate(0, 0, 260)
	mustAttachExtension(t, s, validExtension("EX-ZZ-1", "SN-ZZ-SUM", "alice", ext1End))
	ext2 := validExtension("EX-ZZ-2", "SN-ZZ-SUM", "alice", ext2End)
	ext2.StartsAt = warrantyBase.AddDate(0, 0, 120)
	mustAttachExtension(t, s, ext2)

	judgeAt := warrantyBase.AddDate(0, 0, 150)
	s.SetNow(judgeAt)
	if affected, err := s.Expire(judgeAt); err != nil || affected != 0 {
		t.Fatalf("Expire while extensions open: affected=%d err=%v, want 0,nil", affected, err)
	}

	decision := mustEvaluate(t, s, "SN-ZZ-SUM", "alice", "FT-ZZ-SUM")
	if decision.State != impl.DecisionStateCovered {
		t.Fatalf("synthesized decision state = %q, want covered_in (reasons=%v)", decision.State, decision.Reasons)
	}
	wantFrom := warrantyBase.AddDate(0, 0, -20)
	if !decision.CoveredFrom.Equal(wantFrom) {
		t.Fatalf("covered from = %s, want proof purchase %s", decision.CoveredFrom, wantFrom)
	}
	if !decision.CoveredUntil.Equal(ext2End) {
		t.Fatalf("covered until = %s, want latest contract end %s (max synthesis)", decision.CoveredUntil, ext2End)
	}
	if decision.CoveredUntil.After(ext2End) {
		t.Fatal("synthesized endpoint must never exceed the latest contract end")
	}
	if decision.EvidenceVersion != 3 {
		t.Fatalf("evidence version = %d, want 3 (1 proof + 2 extensions)", decision.EvidenceVersion)
	}

	// After the latest contract ends the ticket is excluded, with the same
	// synthesized endpoint retained for review.
	s.SetNow(ext2End.AddDate(0, 0, 1))
	later := mustEvaluate(t, s, "SN-ZZ-SUM", "alice", "FT-ZZ-SUM-LATE")
	if later.State != impl.DecisionStateExcluded {
		t.Fatalf("post-end decision state = %q, want covered_out", later.State)
	}
	if !later.CoveredUntil.Equal(ext2End) {
		t.Fatalf("later covered until = %s, want %s", later.CoveredUntil, ext2End)
	}
}

func TestZZExtraEvidenceVersionFreezesPerTicket(t *testing.T) {
	s := newWarranty(365, 3, 3)
	mustRegister(t, s, "SN-ZZ-VER", "alice")

	afterProof := mustAttachProof(t, s, validProof("PR-ZZ-V1", "SN-ZZ-VER", "alice", warrantyBase.AddDate(0, 0, 100)))
	if afterProof.EvidenceVersion != 2 {
		t.Fatalf("profile evidence version after first proof = %d, want monotonic 2 (start 1)", afterProof.EvidenceVersion)
	}

	s.SetNow(warrantyBase.AddDate(0, 0, 10))
	first := mustEvaluate(t, s, "SN-ZZ-VER", "alice", "FT-ZZ-VER-1")
	if first.EvidenceVersion != 1 {
		t.Fatalf("first decision version = %d, want 1", first.EvidenceVersion)
	}

	mustAttachProof(t, s, validProof("PR-ZZ-V2", "SN-ZZ-VER", "alice", warrantyBase.AddDate(0, 0, 200)))
	mustAttachExtension(t, s, validExtension("EX-ZZ-V1", "SN-ZZ-VER", "alice", warrantyBase.AddDate(0, 0, 300)))

	replay := mustEvaluate(t, s, "SN-ZZ-VER", "alice", "FT-ZZ-VER-1")
	if replay.DecisionID != first.DecisionID || replay.EvidenceVersion != first.EvidenceVersion {
		t.Fatalf("replay changed frozen decision: %+v vs %+v", replay, first)
	}
	stored, ok := s.Decision("FT-ZZ-VER-1")
	if !ok || stored.EvidenceVersion != 1 || stored.DecisionID != first.DecisionID {
		t.Fatalf("stored first decision = %+v ok=%v", stored, ok)
	}

	fresh := mustEvaluate(t, s, "SN-ZZ-VER", "alice", "FT-ZZ-VER-2")
	if fresh.EvidenceVersion != 3 {
		t.Fatalf("fresh decision version = %d, want 3 (two proofs + one extension)", fresh.EvidenceVersion)
	}
	if fresh.DecisionID == first.DecisionID {
		t.Fatal("distinct tickets must get distinct decision ids")
	}
}

func TestZZExtraTransferConflictStressAndInvariants(t *testing.T) {
	s := newWarranty(365, 2, 2)

	const rounds = 48
	var conflictObservations int
	var unexpectedErr error
	var mu sync.Mutex

	for round := 0; round < rounds; round++ {
		serial := fmt.Sprintf("SN-ZZ-RACE-%03d", round)
		mustRegister(t, s, serial, "alice")
		mustAttachProof(t, s, validProof(
			fmt.Sprintf("PR-ZZ-RACE-%03d", round), serial, "alice", warrantyBase.AddDate(0, 0, 100)))

		var wg sync.WaitGroup
		wg.Add(1 + 16)
		go func() {
			defer wg.Done()
			if _, err := s.TransferOwnership(serial, fmt.Sprintf("buyer-%03d", round)); err != nil {
				mu.Lock()
				unexpectedErr = fmt.Errorf("transfer round %d: %w", round, err)
				mu.Unlock()
			}
		}()
		for worker := 0; worker < 16; worker++ {
			go func(worker int) {
				defer wg.Done()
				ticket := fmt.Sprintf("FT-ZZ-RACE-%03d-%02d", round, worker)
				_, err := s.Evaluate(serial, "alice", ticket)
				if err == nil {
					return
				}
				if errors.Is(err, impl.ErrTransferConflict) {
					mu.Lock()
					conflictObservations++
					mu.Unlock()
					return
				}
				mu.Lock()
				unexpectedErr = fmt.Errorf("evaluate round %d worker %d: %w", round, worker, err)
				mu.Unlock()
			}(worker)
		}
		wg.Wait()
		if unexpectedErr != nil {
			t.Fatalf("unexpected concurrency error: %v", unexpectedErr)
		}
	}
	t.Logf("transfer/evaluate stress observed %d ErrTransferConflict outcomes", conflictObservations)

	// Same-ticket fan-out on a quiet serial still yields exactly one decision id.
	quiet := "SN-ZZ-RACE-Q"
	mustRegister(t, s, quiet, "alice")
	mustAttachProof(t, s, validProof("PR-ZZ-RACE-Q", quiet, "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 10))
	const workers = 24
	start := make(chan struct{})
	ids := make([]string, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			decision, err := s.Evaluate(quiet, "alice", "FT-ZZ-RACE-Q")
			if err != nil {
				t.Errorf("quiet concurrent evaluate worker %d: %v", i, err)
				return
			}
			ids[i] = decision.DecisionID
		}(i)
	}
	close(start)
	wg.Wait()
	for i := 1; i < workers; i++ {
		if ids[i] != ids[0] || ids[0] == "" {
			t.Fatalf("same-ticket ids diverged: %v", ids)
		}
	}
}

func TestZZExtraSnapshotCorruptPayloadLeavesStateIntact(t *testing.T) {
	s := newWarranty(365, 3, 3)
	mustRegister(t, s, "SN-ZZ-BAD", "alice")
	mustAttachProof(t, s, validProof("PR-ZZ-BAD", "SN-ZZ-BAD", "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 10))
	keep := mustEvaluate(t, s, "SN-ZZ-BAD", "alice", "FT-ZZ-KEEP")
	if _, err := s.RecordRepair("SN-ZZ-BAD", "RP-ZZ-1", "kept repair"); err != nil {
		t.Fatal(err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	restored := newWarranty(365, 3, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("baseline restore failed: %v", err)
	}
	before, ok := restored.Decision("FT-ZZ-KEEP")
	if !ok || before.DecisionID != keep.DecisionID {
		t.Fatalf("baseline decision missing after restore: %+v ok=%v", before, ok)
	}

	corrupt := [][]byte{
		nil,
		{},
		[]byte(""),
		[]byte(`{"profiles":[`),
		[]byte("not-json-at-all"),
		[]byte(`{"format":"unknown-format","version":1}`),
		[]byte(`{"format":"gsb/batch55-go-app-support-05/warranty-coverage","version":99}`),
		[]byte(`{"format":"gsb/batch55-go-app-support-05/warranty-coverage","version":1,"profiles":[{"Serial":""}]}`),
		[]byte(`{"format":"gsb/batch55-go-app-support-05/warranty-coverage","version":1,"decisions":[{"FaultTicket":""}]}`),
	}
	for i, payload := range corrupt {
		if err := restored.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("corrupt payload #%d error = %v, want ErrBadSnapshot", i, err)
		}
		stored, ok := restored.Decision("FT-ZZ-KEEP")
		if !ok || stored.DecisionID != keep.DecisionID || stored.State != keep.State {
			t.Fatalf("state changed after corrupt payload #%d: %+v ok=%v", i, stored, ok)
		}
		if repairs := restored.Repairs("SN-ZZ-BAD"); len(repairs) != 1 {
			t.Fatalf("repairs changed after corrupt payload #%d: %+v", i, repairs)
		}
	}

	again := mustEvaluate(t, restored, "SN-ZZ-BAD", "alice", "FT-ZZ-KEEP")
	if again.DecisionID != keep.DecisionID {
		t.Fatalf("replay after rejected restores changed id: %q vs %q", again.DecisionID, keep.DecisionID)
	}
}

func TestZZExtraSnapshotRoundTripPreservesEverything(t *testing.T) {
	s := newWarranty(365, 3, 3)
	mustRegister(t, s, "SN-ZZ-RT", "alice")
	mustAttachProof(t, s, validProof("PR-ZZ-RT", "SN-ZZ-RT", "alice", warrantyBase.AddDate(0, 0, 100)))
	mustAttachExtension(t, s, validExtension("EX-ZZ-RT", "SN-ZZ-RT", "alice", warrantyBase.AddDate(0, 0, 250)))
	if _, err := s.RecordRepair("SN-ZZ-RT", "RP-ZZ-1", "screen"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordRepair("SN-ZZ-RT", "RP-ZZ-2", "battery"); err != nil {
		t.Fatal(err)
	}
	s.SetNow(warrantyBase.AddDate(0, 0, 10))
	covered := mustEvaluate(t, s, "SN-ZZ-RT", "alice", "FT-ZZ-RT-1")
	mustEvaluate(t, s, "SN-ZZ-RT", "mallory", "FT-ZZ-RT-2")

	sourceProfile, ok := s.Profile("SN-ZZ-RT")
	if !ok {
		t.Fatal("source profile missing")
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	restored := newWarranty(365, 3, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	gotProfile, ok := restored.Profile("SN-ZZ-RT")
	if !ok {
		t.Fatal("restored profile missing")
	}
	if gotProfile.Holder != sourceProfile.Holder || gotProfile.State != sourceProfile.State ||
		gotProfile.EvidenceVersion != sourceProfile.EvidenceVersion ||
		!gotProfile.ManufacturedAt.Equal(sourceProfile.ManufacturedAt) {
		t.Fatalf("restored profile mismatch: %+v vs %+v", gotProfile, sourceProfile)
	}
	if len(gotProfile.Proofs) != 1 || gotProfile.Proofs[0].ProofID != "PR-ZZ-RT" ||
		len(gotProfile.Proofs[0].Scope.Regions) != 1 || gotProfile.Proofs[0].Scope.Regions[0] != "CN" {
		t.Fatalf("restored proofs mismatch: %+v", gotProfile.Proofs)
	}
	if len(gotProfile.Extensions) != 1 || gotProfile.Extensions[0].ContractID != "EX-ZZ-RT" ||
		!gotProfile.Extensions[0].EndsAt.Equal(warrantyBase.AddDate(0, 0, 250)) {
		t.Fatalf("restored extensions mismatch: %+v", gotProfile.Extensions)
	}
	if repairs := restored.Repairs("SN-ZZ-RT"); len(repairs) != 2 || repairs[1].Holder != "alice" {
		t.Fatalf("restored repairs mismatch: %+v", repairs)
	}
	storedCovered, ok := restored.Decision("FT-ZZ-RT-1")
	if !ok || storedCovered.DecisionID != covered.DecisionID ||
		storedCovered.EvidenceVersion != covered.EvidenceVersion ||
		storedCovered.State != impl.DecisionStateCovered ||
		!storedCovered.CoveredUntil.Equal(covered.CoveredUntil) {
		t.Fatalf("restored covered decision mismatch: %+v vs %+v", storedCovered, covered)
	}
	storedMismatch, ok := restored.Decision("FT-ZZ-RT-2")
	if !ok || storedMismatch.State != impl.DecisionStateExcluded || len(storedMismatch.Reasons) == 0 {
		t.Fatalf("restored mismatch decision mismatch: %+v ok=%v", storedMismatch, ok)
	}
	replay := mustEvaluate(t, restored, "SN-ZZ-RT", "alice", "FT-ZZ-RT-1")
	if replay.DecisionID != covered.DecisionID {
		t.Fatalf("post-restore replay id %q want %q", replay.DecisionID, covered.DecisionID)
	}
	if ledger := restored.DecisionLedger(); len(ledger) != 2 {
		t.Fatalf("restored ledger length = %d, want 2", len(ledger))
	}
}

func TestZZExtraTransferCascadesInvalidationAndSecondHandover(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-ZZ-X2", "alice")
	mustAttachProof(t, s, validProof("PR-ZZ-X2", "SN-ZZ-X2", "alice", warrantyBase.AddDate(0, 0, 100)))
	if _, err := s.RecordRepair("SN-ZZ-X2", "RP-ZZ-1", "before transfer"); err != nil {
		t.Fatal(err)
	}
	s.SetNow(warrantyBase.AddDate(0, 0, 5))
	firstA := mustEvaluate(t, s, "SN-ZZ-X2", "alice", "FT-ZZ-X2-A")
	firstB := mustEvaluate(t, s, "SN-ZZ-X2", "alice", "FT-ZZ-X2-B")

	transferred, err := s.TransferOwnership("SN-ZZ-X2", "bob")
	if err != nil {
		t.Fatalf("first transfer: %v", err)
	}
	if transferred.Holder != "bob" || transferred.State != impl.ProfileStateTransferred {
		t.Fatalf("transfer profile = %+v", transferred)
	}
	for ticket, original := range map[string]impl.CoverageDecision{
		"FT-ZZ-X2-A": firstA,
		"FT-ZZ-X2-B": firstB,
	} {
		stored, ok := s.Decision(ticket)
		if !ok || stored.State != impl.DecisionStateInvalidated {
			t.Fatalf("%s after transfer = %+v ok=%v, want invalidated", ticket, stored, ok)
		}
		if stored.DecisionID != original.DecisionID {
			t.Fatalf("%s id changed on invalidation", ticket)
		}
	}

	if repairs := s.Repairs("SN-ZZ-X2"); len(repairs) != 1 || repairs[0].Holder != "alice" {
		t.Fatalf("history before second repair lost or misattributed: %+v", repairs)
	}
	postRepair, err := s.RecordRepair("SN-ZZ-X2", "RP-ZZ-2", "after first transfer")
	if err != nil || postRepair.Holder != "bob" {
		t.Fatalf("post-transfer repair = %+v err=%v, want holder bob", postRepair, err)
	}

	bobDecision := mustEvaluate(t, s, "SN-ZZ-X2", "bob", "FT-ZZ-X2-BOB")
	if bobDecision.State != impl.DecisionStateCovered {
		t.Fatalf("new holder decision = %q reasons=%v, want covered_in", bobDecision.State, bobDecision.Reasons)
	}
	oldHolderDecision := mustEvaluate(t, s, "SN-ZZ-X2", "alice", "FT-ZZ-X2-ALICE")
	if oldHolderDecision.State != impl.DecisionStateExcluded || len(oldHolderDecision.Reasons) == 0 {
		t.Fatalf("old holder fresh decision = %+v, want excluded with reasons", oldHolderDecision)
	}

	if _, err := s.TransferOwnership("SN-ZZ-X2", "carol"); err != nil {
		t.Fatalf("second transfer bob->carol should be allowed: %v", err)
	}
	bobStored, ok := s.Decision("FT-ZZ-X2-BOB")
	if !ok || bobStored.State != impl.DecisionStateInvalidated {
		t.Fatalf("bob decision after second transfer = %+v ok=%v, want invalidated", bobStored, ok)
	}
	if _, err := s.TransferOwnership("SN-ZZ-X2", "carol"); !errors.Is(err, impl.ErrAlreadyTransferred) {
		t.Fatalf("same-holder retransfer error = %v, want ErrAlreadyTransferred", err)
	}
	if repairs := s.Repairs("SN-ZZ-X2"); len(repairs) != 2 {
		t.Fatalf("repair history length = %d, want 2 across handovers", len(repairs))
	}
}

func TestZZExtraLimitOverflowIsNonMutatingHardBoundary(t *testing.T) {
	s := newWarranty(365, 1, 1)
	mustRegister(t, s, "SN-ZZ-LIM", "alice")
	first := mustAttachProof(t, s, validProof("PR-ZZ-LIM-A", "SN-ZZ-LIM", "alice", warrantyBase.AddDate(0, 0, 90)))

	_, err := s.AttachProof(validProof("PR-ZZ-LIM-B", "SN-ZZ-LIM", "alice", warrantyBase.AddDate(0, 0, 120)))
	zzMustErrIs(t, err, impl.ErrManualReview, "second proof at cap")
	profile, _ := s.Profile("SN-ZZ-LIM")
	if len(profile.Proofs) != 1 || profile.EvidenceVersion != first.EvidenceVersion || profile.State == impl.ProfileStateDenied {
		t.Fatalf("proof overflow mutated profile: proofs=%d version=%d state=%q", len(profile.Proofs), profile.EvidenceVersion, profile.State)
	}

	mustAttachExtension(t, s, validExtension("EX-ZZ-LIM-A", "SN-ZZ-LIM", "alice", warrantyBase.AddDate(0, 0, 200)))
	afterExt, _ := s.Profile("SN-ZZ-LIM")
	_, err = s.AddExtension(validExtension("EX-ZZ-LIM-B", "SN-ZZ-LIM", "alice", warrantyBase.AddDate(0, 0, 250)))
	zzMustErrIs(t, err, impl.ErrManualReview, "second extension at cap")
	profile, _ = s.Profile("SN-ZZ-LIM")
	if len(profile.Extensions) != 1 || profile.EvidenceVersion != afterExt.EvidenceVersion {
		t.Fatalf("extension overflow mutated profile: exts=%d version=%d (want %d)", len(profile.Extensions), profile.EvidenceVersion, afterExt.EvidenceVersion)
	}
}

func TestZZExtraValidationBranches(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-ZZ-VAL", "alice")
	mustAttachProof(t, s, validProof("PR-ZZ-VAL", "SN-ZZ-VAL", "alice", warrantyBase.AddDate(0, 0, 100)))

	_, err := s.AttachProof(validProof("PR-ZZ-NOPE", "SN-ZZ-UNKNOWN", "alice", warrantyBase.AddDate(0, 0, 100)))
	zzMustErrIs(t, err, impl.ErrProfileNotFound, "proof unknown serial")

	blankID := validProof("", "SN-ZZ-VAL", "alice", warrantyBase.AddDate(0, 0, 100))
	_, err = s.AttachProof(blankID)
	zzMustErrIs(t, err, impl.ErrInvalidProof, "blank proof id")

	_, err = s.AddExtension(validExtension("EX-ZZ-NOPE", "SN-ZZ-UNKNOWN", "alice", warrantyBase.AddDate(0, 0, 200)))
	zzMustErrIs(t, err, impl.ErrProfileNotFound, "extension unknown serial")

	inverted := validExtension("EX-ZZ-INV", "SN-ZZ-VAL", "alice", warrantyBase.AddDate(0, 0, 100))
	inverted.StartsAt = warrantyBase.AddDate(0, 0, 200)
	_, err = s.AddExtension(inverted)
	zzMustErrIs(t, err, impl.ErrInvalidExtension, "inverted extension interval")

	zeroEnd := validExtension("EX-ZZ-ZERO", "SN-ZZ-VAL", "alice", warrantyBase.AddDate(0, 0, 100))
	zeroEnd.EndsAt = time.Time{}
	_, err = s.AddExtension(zeroEnd)
	zzMustErrIs(t, err, impl.ErrInvalidExtension, "zero extension end")

	tooShort := validExtension("EX-ZZ-SHORT", "SN-ZZ-VAL", "alice", warrantyBase.AddDate(0, 0, 50))
	_, err = s.AddExtension(tooShort)
	zzMustErrIs(t, err, impl.ErrInvalidExtension, "extension ending before base end")

	good := validExtension("EX-ZZ-DUP", "SN-ZZ-VAL", "alice", warrantyBase.AddDate(0, 0, 200))
	mustAttachExtension(t, s, good)
	_, err = s.AddExtension(good)
	zzMustErrIs(t, err, impl.ErrExtensionExists, "duplicate extension contract")

	wideRegion := validExtension("EX-ZZ-REG", "SN-ZZ-VAL", "alice", warrantyBase.AddDate(0, 0, 200))
	wideRegion.Scope.Regions = []string{"US"}
	_, err = s.AddExtension(wideRegion)
	zzMustErrIs(t, err, impl.ErrScopeNotAllowed, "region outside base scope")

	if _, err := s.Evaluate("SN-ZZ-UNKNOWN", "alice", "FT-ZZ-UNKNOWN"); !errors.Is(err, impl.ErrProfileNotFound) {
		t.Fatalf("evaluate unknown serial error = %v, want ErrProfileNotFound", err)
	}
}

func TestZZExtraExpireCountIsTransitionBased(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-ZZ-EXP", "alice")
	mustAttachProof(t, s, validProof("PR-ZZ-EXP", "SN-ZZ-EXP", "alice", warrantyBase.AddDate(0, 0, 10)))
	mustAttachExtension(t, s, validExtension("EX-ZZ-EXP", "SN-ZZ-EXP", "alice", warrantyBase.AddDate(0, 0, 50)))

	activeAt := warrantyBase.AddDate(0, 0, 30)
	count, err := s.Expire(activeAt)
	if err != nil || count != 0 {
		t.Fatalf("Expire active = (%d,%v), want (0,nil)", count, err)
	}
	profile, _ := s.Profile("SN-ZZ-EXP")
	if profile.Extensions[0].State != impl.ExtensionStateActive {
		t.Fatalf("extension state = %q, want active", profile.Extensions[0].State)
	}
	if profile.State != impl.ProfileStateCovered {
		t.Fatalf("profile state while extension open = %q, want covered", profile.State)
	}

	late := warrantyBase.AddDate(0, 0, 80)
	count, err = s.Expire(late)
	if err != nil || count != 1 {
		t.Fatalf("Expire late = (%d,%v), want (1,nil)", count, err)
	}
	profile, _ = s.Profile("SN-ZZ-EXP")
	if profile.State != impl.ProfileStateExpired || profile.Extensions[0].State != impl.ExtensionStateExpired {
		t.Fatalf("late states profile=%q ext=%q, want expired/expired", profile.State, profile.Extensions[0].State)
	}

	count, err = s.Expire(late)
	if err != nil || count != 0 {
		t.Fatalf("repeat Expire = (%d,%v), want transition count 0", count, err)
	}
}

func TestZZExtraLedgerRecordsCreationOrder(t *testing.T) {
	s := newWarranty(365, 2, 2)
	mustRegister(t, s, "SN-ZZ-LED", "alice")
	mustAttachProof(t, s, validProof("PR-ZZ-LED", "SN-ZZ-LED", "alice", warrantyBase.AddDate(0, 0, 100)))
	s.SetNow(warrantyBase.AddDate(0, 0, 5))
	tickets := []string{"FT-ZZ-L1", "FT-ZZ-L2", "FT-ZZ-L3"}
	for _, ticket := range tickets {
		mustEvaluate(t, s, "SN-ZZ-LED", "alice", ticket)
	}
	ledger := s.DecisionLedger()
	if len(ledger) != 3 {
		t.Fatalf("ledger length = %d, want 3", len(ledger))
	}
	for i, ticket := range tickets {
		if ledger[i].FaultTicket != ticket {
			t.Fatalf("ledger[%d] ticket = %q, want %q (order)", i, ledger[i].FaultTicket, ticket)
		}
	}
}
