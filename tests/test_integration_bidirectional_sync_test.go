package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-integration-06"
)

func seededSync(t *testing.T) *impl.IntegrationBidirectionalSync {
	t.Helper()
	syncStore := impl.NewIntegrationBidirectionalSync()
	if err := syncStore.DeclareOwnership("address", impl.SideUpstream); err != nil {
		t.Fatalf("declare address ownership: %v", err)
	}
	if err := syncStore.Seed("cust-1", map[string]string{"address": "old-address"}); err != nil {
		t.Fatalf("seed record: %v", err)
	}
	return syncStore
}

func conflictedSync(t *testing.T) *impl.IntegrationBidirectionalSync {
	t.Helper()
	syncStore := seededSync(t)
	candidate, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideDownstream, Value: "candidate-address", BaseVersion: 0,
	})
	if err != nil || candidate.Outcome != impl.OutcomeOverridden {
		t.Fatalf("candidate change = %+v err = %v, want overridden", candidate, err)
	}
	conflict, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideUpstream, Value: "owner-address", BaseVersion: 0,
	})
	if err != nil || conflict.Outcome != impl.OutcomeConflict {
		t.Fatalf("owner change = %+v err = %v, want conflict", conflict, err)
	}
	return syncStore
}

func TestDeclareOwnershipIsExclusive(t *testing.T) {
	syncStore := impl.NewIntegrationBidirectionalSync()
	if err := syncStore.DeclareOwnership("address", impl.SideUpstream); err != nil {
		t.Fatalf("declare ownership: %v", err)
	}
	owner, version, ok := syncStore.Ownership("address")
	if !ok || owner != impl.SideUpstream || version != 1 {
		t.Fatalf("ownership = %q version %d ok %v, want upstream version 1", owner, version, ok)
	}
	err := syncStore.DeclareOwnership("address", impl.SideDownstream)
	if !errors.Is(err, impl.ErrOwnershipExists) {
		t.Fatalf("second declaration err = %v, want ErrOwnershipExists", err)
	}
	if got := syncStore.OwnershipVersion(); got != 1 {
		t.Fatalf("ownership version = %d, want 1", got)
	}
}

func TestUndeclaredFieldChangeRejected(t *testing.T) {
	syncStore := impl.NewIntegrationBidirectionalSync()
	if err := syncStore.Seed("cust-1", map[string]string{"phone": "10086"}); err != nil {
		t.Fatalf("seed record: %v", err)
	}
	_, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "phone", Side: impl.SideUpstream, Value: "10010", BaseVersion: 0,
	})
	if !errors.Is(err, impl.ErrOwnershipNotDeclared) {
		t.Fatalf("change err = %v, want ErrOwnershipNotDeclared", err)
	}
}

func TestOwnerChangeApplies(t *testing.T) {
	syncStore := seededSync(t)
	decision, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideUpstream, Value: "new-address", BaseVersion: 0,
	})
	if err != nil {
		t.Fatalf("owner change: %v", err)
	}
	if decision.Outcome != impl.OutcomeApplied || !decision.Applied || decision.Version != 1 {
		t.Fatalf("decision = %+v, want applied at version 1", decision)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.Values["address"] != "new-address" || view.Sources["address"] != impl.SideUpstream {
		t.Fatalf("view = %+v, want new address from upstream", view)
	}
	if view.Versions["address"] != 1 || view.State != impl.RecordConsistent || view.SyncPaused {
		t.Fatalf("view = %+v, want version 1 consistent and open", view)
	}
}

func TestNonOwnerChangeOnlyRecordsCandidate(t *testing.T) {
	syncStore := seededSync(t)
	decision, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideDownstream, Value: "evil-address", BaseVersion: 0,
	})
	if err != nil {
		t.Fatalf("non-owner change: %v", err)
	}
	if decision.Outcome != impl.OutcomeOverridden || decision.Applied {
		t.Fatalf("decision = %+v, want overridden and not applied", decision)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.Values["address"] != "old-address" || view.Versions["address"] != 0 {
		t.Fatalf("view = %+v, want old address at version 0", view)
	}
	if _, ok := syncStore.PendingConflict("cust-1"); ok {
		t.Fatalf("single-side change created a conflict")
	}
}

func TestBothSidesChangingOwnedFieldConflicts(t *testing.T) {
	syncStore := conflictedSync(t)
	conflict, ok := syncStore.PendingConflict("cust-1")
	if !ok {
		t.Fatalf("conflict not registered")
	}
	if conflict.Field != "address" || conflict.OwnerSide != impl.SideUpstream || conflict.OtherSide != impl.SideDownstream {
		t.Fatalf("conflict = %+v, want address between upstream and downstream", conflict)
	}
	if conflict.OwnerValue != "owner-address" || conflict.OtherValue != "candidate-address" {
		t.Fatalf("conflict values = %+v, want both proposed values", conflict)
	}
	if conflict.Status != impl.ConflictPending {
		t.Fatalf("conflict status = %q, want pending", conflict.Status)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.State != impl.RecordConflict || !view.SyncPaused {
		t.Fatalf("view = %+v, want conflict and paused", view)
	}
	if view.Values["address"] != "old-address" {
		t.Fatalf("address = %q, want old-address while conflict pending", view.Values["address"])
	}
}

func TestChangeRejectedWhileConflictPending(t *testing.T) {
	syncStore := conflictedSync(t)
	_, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideUpstream, Value: "third-value", BaseVersion: 0,
	})
	if !errors.Is(err, impl.ErrSyncPaused) {
		t.Fatalf("change while paused err = %v, want ErrSyncPaused", err)
	}
}

func TestResolveConflictKeepingOwnerSide(t *testing.T) {
	syncStore := conflictedSync(t)
	decision, err := syncStore.ResolveConflict("cust-1", "address", impl.SideUpstream)
	if err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	if decision.Outcome != impl.OutcomeResolved || !decision.Applied || decision.Version != 1 {
		t.Fatalf("decision = %+v, want resolved at version 1", decision)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.Values["address"] != "owner-address" || view.Sources["address"] != impl.SideUpstream {
		t.Fatalf("view = %+v, want owner address from upstream", view)
	}
	conflict, ok := syncStore.PendingConflict("cust-1")
	if !ok || conflict.Status != impl.ConflictResolved {
		t.Fatalf("conflict = %+v ok = %v, want resolved", conflict, ok)
	}
	if !view.SyncPaused {
		t.Fatalf("record resumed before explicit Resume")
	}
}

func TestResolveConflictKeepingCandidateSide(t *testing.T) {
	syncStore := conflictedSync(t)
	if _, err := syncStore.ResolveConflict("cust-1", "address", impl.SideDownstream); err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.Values["address"] != "candidate-address" || view.Sources["address"] != impl.SideDownstream {
		t.Fatalf("view = %+v, want candidate address from downstream", view)
	}
	if view.Versions["address"] != 1 {
		t.Fatalf("version = %d, want 1", view.Versions["address"])
	}
}

func TestConflictResolutionAppliesOnce(t *testing.T) {
	syncStore := conflictedSync(t)
	if _, err := syncStore.ResolveConflict("cust-1", "address", impl.SideUpstream); err != nil {
		t.Fatalf("first resolve: %v", err)
	}
	_, err := syncStore.ResolveConflict("cust-1", "address", impl.SideDownstream)
	if !errors.Is(err, impl.ErrConflictResolved) {
		t.Fatalf("second resolve err = %v, want ErrConflictResolved", err)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.Values["address"] != "owner-address" || view.Versions["address"] != 1 {
		t.Fatalf("view = %+v, want first resolution preserved", view)
	}
}

func TestResumeAfterResolutionAllowsSync(t *testing.T) {
	syncStore := conflictedSync(t)
	if _, err := syncStore.ResolveConflict("cust-1", "address", impl.SideUpstream); err != nil {
		t.Fatalf("resolve conflict: %v", err)
	}
	if err := syncStore.Resume("cust-1"); err != nil {
		t.Fatalf("resume: %v", err)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.SyncPaused || view.State != impl.RecordConsistent {
		t.Fatalf("view = %+v, want consistent and open", view)
	}
	decision, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideUpstream, Value: "after-resume", BaseVersion: 1,
	})
	if err != nil || decision.Outcome != impl.OutcomeApplied || decision.Version != 2 {
		t.Fatalf("post-resume change = %+v err = %v, want applied at version 2", decision, err)
	}
}

func TestResumeBeforeResolutionRejected(t *testing.T) {
	syncStore := conflictedSync(t)
	err := syncStore.Resume("cust-1")
	if !errors.Is(err, impl.ErrConflictPending) {
		t.Fatalf("resume err = %v, want ErrConflictPending", err)
	}
}

func TestStaleOwnerChangeRejected(t *testing.T) {
	syncStore := seededSync(t)
	if _, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideUpstream, Value: "first", BaseVersion: 0,
	}); err != nil {
		t.Fatalf("first owner change: %v", err)
	}
	_, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideUpstream, Value: "stale", BaseVersion: 0,
	})
	if !errors.Is(err, impl.ErrStaleChange) {
		t.Fatalf("stale change err = %v, want ErrStaleChange", err)
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.Values["address"] != "first" || view.Versions["address"] != 1 {
		t.Fatalf("view = %+v, want first at version 1", view)
	}
}

func TestFieldsHaveIndependentOwners(t *testing.T) {
	syncStore := seededSync(t)
	if err := syncStore.DeclareOwnership("phone", impl.SideDownstream); err != nil {
		t.Fatalf("declare phone ownership: %v", err)
	}
	if err := syncStore.Seed("cust-2", map[string]string{"address": "old-a", "phone": "old-p"}); err != nil {
		t.Fatalf("seed cust-2: %v", err)
	}
	if _, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-2", Field: "address", Side: impl.SideUpstream, Value: "new-a", BaseVersion: 0,
	}); err != nil {
		t.Fatalf("address change: %v", err)
	}
	if _, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-2", Field: "phone", Side: impl.SideDownstream, Value: "new-p", BaseVersion: 0,
	}); err != nil {
		t.Fatalf("phone change: %v", err)
	}
	addressSource, err := syncStore.FieldSource("cust-2", "address")
	if err != nil || addressSource != impl.SideUpstream {
		t.Fatalf("address source = %q err = %v, want upstream", addressSource, err)
	}
	phoneSource, err := syncStore.FieldSource("cust-2", "phone")
	if err != nil || phoneSource != impl.SideDownstream {
		t.Fatalf("phone source = %q err = %v, want downstream", phoneSource, err)
	}
}

func TestConflictPausesWholeRecord(t *testing.T) {
	syncStore := seededSync(t)
	if err := syncStore.DeclareOwnership("phone", impl.SideDownstream); err != nil {
		t.Fatalf("declare phone ownership: %v", err)
	}
	if _, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideDownstream, Value: "candidate-address", BaseVersion: 0,
	}); err != nil {
		t.Fatalf("candidate change: %v", err)
	}
	if _, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "address", Side: impl.SideUpstream, Value: "owner-address", BaseVersion: 0,
	}); err != nil {
		t.Fatalf("owner change: %v", err)
	}
	_, err := syncStore.ReceiveChange(impl.ChangeRequest{
		RecordID: "cust-1", Field: "phone", Side: impl.SideDownstream, Value: "10010", BaseVersion: 0,
	})
	if !errors.Is(err, impl.ErrSyncPaused) {
		t.Fatalf("change on another field err = %v, want ErrSyncPaused", err)
	}
}

func TestConcurrentCandidateChangesStayOverridden(t *testing.T) {
	syncStore := seededSync(t)
	const workers = 8
	var wg sync.WaitGroup
	outcomes := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			decision, err := syncStore.ReceiveChange(impl.ChangeRequest{
				RecordID: "cust-1", Field: "address", Side: impl.SideDownstream, Value: "candidate", BaseVersion: 0,
			})
			outcomes <- decision.Outcome
			errs <- err
		}(i)
	}
	wg.Wait()
	close(outcomes)
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("candidate change err = %v", err)
		}
	}
	for outcome := range outcomes {
		if outcome != impl.OutcomeOverridden {
			t.Fatalf("outcome = %q, want overridden", outcome)
		}
	}
	view, err := syncStore.RecordView("cust-1")
	if err != nil {
		t.Fatalf("record view: %v", err)
	}
	if view.Values["address"] != "old-address" || view.Versions["address"] != 0 {
		t.Fatalf("view = %+v, want old address at version 0", view)
	}
	if _, ok := syncStore.PendingConflict("cust-1"); ok {
		t.Fatalf("candidate-only changes created a conflict")
	}
}
