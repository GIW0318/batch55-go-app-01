package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-01"
)

func privacyTime(minute int) time.Time {
	return time.Date(2026, time.December, 2, 10, minute, 0, 0, time.UTC)
}

func setupPrivacyRequest(t *testing.T) (*impl.PrivacyDsarPackage, string) {
	t.Helper()
	p := impl.NewPrivacyDsarPackage()
	req := "DSAR-1"
	if err := p.OpenRequest(req, "SUBJ-1"); err != nil {
		t.Fatalf("OpenRequest() error = %v", err)
	}
	for _, replica := range []struct {
		id     string
		system string
		region string
	}{
		{"r1", "crm", "eu"},
		{"r2", "billing", "eu"},
		{"r3", "support", "us"},
	} {
		if err := p.RegisterReplica(req, replica.id, replica.system, replica.region); err != nil {
			t.Fatalf("RegisterReplica(%q) error = %v", replica.id, err)
		}
	}
	if err := p.ExpandScope(req); err != nil {
		t.Fatalf("ExpandScope() error = %v", err)
	}
	if err := p.BeginCollection(req); err != nil {
		t.Fatalf("BeginCollection() error = %v", err)
	}
	return p, req
}

func hitReceipt(replicaID string, itemIDs ...string) impl.ReplicaReceipt {
	items := make([]impl.ReceiptItem, 0, len(itemIDs))
	for _, itemID := range itemIDs {
		items = append(items, impl.ReceiptItem{
			ItemID:    itemID,
			SubjectID: "SUBJ-1",
			Payload:   "payload-" + itemID,
		})
	}
	return impl.ReplicaReceipt{
		ReplicaID:  replicaID,
		Hit:        true,
		Items:      items,
		ReceivedAt: privacyTime(5),
	}
}

func submitAllHits(t *testing.T, p *impl.PrivacyDsarPackage, req string) {
	t.Helper()
	for _, replicaID := range []string{"r1", "r2", "r3"} {
		if err := p.SubmitReceipt(req, replicaID, hitReceipt(replicaID, replicaID+"-i1")); err != nil {
			t.Fatalf("SubmitReceipt(%q) error = %v", replicaID, err)
		}
	}
}

func TestRegisterAndExpandScopeStartsCollection(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	progress, err := p.RequestProgress(req)
	if err != nil {
		t.Fatalf("RequestProgress() error = %v", err)
	}
	if progress.State != impl.RequestCollecting {
		t.Errorf("request state = %q, want %q", progress.State, impl.RequestCollecting)
	}
	if progress.Replicas != 3 || progress.Pending != 3 {
		t.Errorf("replicas=%d pending=%d, want 3 and 3", progress.Replicas, progress.Pending)
	}
	states := p.ReplicaStates(req)
	for _, replicaID := range []string{"r1", "r2", "r3"} {
		if states[replicaID] != impl.ReplicaPending {
			t.Errorf("replica %q state = %q, want %q", replicaID, states[replicaID], impl.ReplicaPending)
		}
	}
}

func TestHitReceiptMarksReplicaHit(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.SubmitReceipt(req, "r1", hitReceipt("r1", "doc-1", "doc-2")); err != nil {
		t.Fatalf("SubmitReceipt() error = %v", err)
	}
	progress, err := p.RequestProgress(req)
	if err != nil {
		t.Fatalf("RequestProgress() error = %v", err)
	}
	if progress.Hits != 1 {
		t.Errorf("hits = %d, want 1", progress.Hits)
	}
	if progress.Pending != 2 {
		t.Errorf("pending = %d, want 2", progress.Pending)
	}
	if got := p.ReplicaStates(req)["r1"]; got != impl.ReplicaHit {
		t.Errorf("replica r1 state = %q, want %q", got, impl.ReplicaHit)
	}
}

func TestNoDataReceiptIsAConclusion(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	receipt := impl.ReplicaReceipt{ReplicaID: "r1", Hit: false, ReceivedAt: privacyTime(6)}
	if err := p.SubmitReceipt(req, "r1", receipt); err != nil {
		t.Fatalf("SubmitReceipt() error = %v", err)
	}
	progress, err := p.RequestProgress(req)
	if err != nil {
		t.Fatalf("RequestProgress() error = %v", err)
	}
	if progress.NoData != 1 {
		t.Errorf("no-data conclusions = %d, want 1", progress.NoData)
	}
	if progress.Gaps != 0 {
		t.Errorf("gaps = %d, want 0", progress.Gaps)
	}
	if got := p.ReplicaStates(req)["r1"]; got != impl.ReplicaNoData {
		t.Errorf("replica r1 state = %q, want %q", got, impl.ReplicaNoData)
	}
}

func TestUnregisteredGapBlocksSeal(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.SubmitReceipt(req, "r1", hitReceipt("r1", "doc-1")); err != nil {
		t.Fatalf("SubmitReceipt(r1) error = %v", err)
	}
	if err := p.SubmitReceipt(req, "r3", hitReceipt("r3", "note-1")); err != nil {
		t.Fatalf("SubmitReceipt(r3) error = %v", err)
	}
	if err := p.MarkTimeout(req, "r2"); err != nil {
		t.Fatalf("MarkTimeout() error = %v", err)
	}

	_, err := p.SealPackage(req, privacyTime(10))
	if err == nil {
		t.Fatal("SealPackage() succeeded while r2 had no conclusion")
	}
	var coverage *impl.IncompleteCoverageError
	if !errors.As(err, &coverage) {
		t.Fatalf("SealPackage() error = %v, want IncompleteCoverageError", err)
	}
	missing := coverage.Missing()
	if len(missing) != 1 || missing[0] != "r2" {
		t.Errorf("missing replicas = %v, want [r2]", missing)
	}
}

func TestGapRegistrationAllowsSeal(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.SubmitReceipt(req, "r1", hitReceipt("r1", "doc-1", "doc-2")); err != nil {
		t.Fatalf("SubmitReceipt(r1) error = %v", err)
	}
	if err := p.MarkTimeout(req, "r2"); err != nil {
		t.Fatalf("MarkTimeout() error = %v", err)
	}
	if err := p.RegisterGap(req, "r2", "query timeout after 30s"); err != nil {
		t.Fatalf("RegisterGap() error = %v", err)
	}
	noData := impl.ReplicaReceipt{ReplicaID: "r3", Hit: false, ReceivedAt: privacyTime(7)}
	if err := p.SubmitReceipt(req, "r3", noData); err != nil {
		t.Fatalf("SubmitReceipt(r3) error = %v", err)
	}

	pkg, err := p.SealPackage(req, privacyTime(10))
	if err != nil {
		t.Fatalf("SealPackage() error = %v", err)
	}
	if pkg.State != impl.PackageSealed {
		t.Errorf("package state = %q, want %q", pkg.State, impl.PackageSealed)
	}
	if len(pkg.Items) != 2 {
		t.Errorf("package items = %d, want 2", len(pkg.Items))
	}
	if len(pkg.Gaps) != 1 || pkg.Gaps[0].ReplicaID != "r2" {
		t.Errorf("package gaps = %+v, want one gap for r2", pkg.Gaps)
	}
	if len(pkg.Coverage) != 3 {
		t.Errorf("coverage = %v, want three replicas", pkg.Coverage)
	}
	progress, err := p.RequestProgress(req)
	if err != nil {
		t.Fatalf("RequestProgress() error = %v", err)
	}
	if progress.State != impl.RequestPendingSeal {
		t.Errorf("request state = %q, want %q", progress.State, impl.RequestPendingSeal)
	}
	if progress.Hits != 1 || progress.NoData != 1 || progress.Gaps != 1 || progress.Pending != 0 {
		t.Errorf("progress = %+v, want hits 1 no-data 1 gaps 1 pending 0", progress)
	}
}

func TestGapOnPendingReplicaRejected(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.RegisterGap(req, "r2", "vendor did not answer"); !errors.Is(err, impl.ErrReplicaNotTimedOut) {
		t.Fatalf("RegisterGap() error = %v, want ErrReplicaNotTimedOut", err)
	}
	if got := p.ReplicaStates(req)["r2"]; got != impl.ReplicaPending {
		t.Errorf("replica r2 state = %q, want %q", got, impl.ReplicaPending)
	}
}

func TestSealTwiceRejected(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	submitAllHits(t, p, req)
	first, err := p.SealPackage(req, privacyTime(10))
	if err != nil {
		t.Fatalf("first SealPackage() error = %v", err)
	}
	if _, err := p.SealPackage(req, privacyTime(11)); !errors.Is(err, impl.ErrPackageSealed) {
		t.Fatalf("second SealPackage() error = %v, want ErrPackageSealed", err)
	}
	again, err := p.PackageForRequest(req)
	if err != nil {
		t.Fatalf("PackageForRequest() error = %v", err)
	}
	if again.ID != first.ID {
		t.Errorf("package ID = %q, want %q", again.ID, first.ID)
	}
}

func TestDuplicateReplicaRegistrationRejected(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.RegisterReplica(req, "r1", "crm-copy", "eu"); !errors.Is(err, impl.ErrReplicaExists) {
		t.Fatalf("RegisterReplica() error = %v, want ErrReplicaExists", err)
	}
	if got := len(p.ReplicaStates(req)); got != 3 {
		t.Errorf("registered replicas = %d, want 3", got)
	}
}

func TestDuplicateReceiptRejected(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.SubmitReceipt(req, "r1", hitReceipt("r1", "doc-1")); err != nil {
		t.Fatalf("first SubmitReceipt() error = %v", err)
	}
	if err := p.SubmitReceipt(req, "r1", hitReceipt("r1", "doc-2")); !errors.Is(err, impl.ErrReplicaAlreadyConcluded) {
		t.Fatalf("second SubmitReceipt() error = %v, want ErrReplicaAlreadyConcluded", err)
	}
	progress, err := p.RequestProgress(req)
	if err != nil {
		t.Fatalf("RequestProgress() error = %v", err)
	}
	if progress.Hits != 1 {
		t.Errorf("hits = %d, want 1", progress.Hits)
	}
}

func TestPackageItemsDedupedWithinReplica(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.SubmitReceipt(req, "r1", hitReceipt("r1", "dup-1", "dup-1")); err != nil {
		t.Fatalf("SubmitReceipt(r1) error = %v", err)
	}
	if err := p.SubmitReceipt(req, "r2", hitReceipt("r2", "dup-1")); err != nil {
		t.Fatalf("SubmitReceipt(r2) error = %v", err)
	}
	noData := impl.ReplicaReceipt{ReplicaID: "r3", Hit: false, ReceivedAt: privacyTime(7)}
	if err := p.SubmitReceipt(req, "r3", noData); err != nil {
		t.Fatalf("SubmitReceipt(r3) error = %v", err)
	}
	pkg, err := p.SealPackage(req, privacyTime(10))
	if err != nil {
		t.Fatalf("SealPackage() error = %v", err)
	}
	if len(pkg.Items) != 2 {
		t.Fatalf("package items = %d, want 2 (one per replica source)", len(pkg.Items))
	}
	if pkg.Items[0].ReplicaID == pkg.Items[1].ReplicaID {
		t.Errorf("package kept duplicate items from one replica: %+v", pkg.Items)
	}
}

func TestSealedPackageItemsAreReadOnly(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	submitAllHits(t, p, req)
	pkg, err := p.SealPackage(req, privacyTime(10))
	if err != nil {
		t.Fatalf("SealPackage() error = %v", err)
	}
	items := p.PackageItems(pkg.ID)
	if len(items) != 3 {
		t.Fatalf("PackageItems() length = %d, want 3", len(items))
	}
	original := items[0].ItemID
	items[0].ItemID = "tampered"
	again := p.PackageItems(pkg.ID)
	if again[0].ItemID != original {
		t.Errorf("sealed item changed to %q, want %q", again[0].ItemID, original)
	}
}

func TestDownloadCredentialIsOneTime(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	submitAllHits(t, p, req)
	if _, err := p.SealPackage(req, privacyTime(10)); err != nil {
		t.Fatalf("SealPackage() error = %v", err)
	}
	credential, err := p.IssueCredential(req, 2*time.Hour, privacyTime(11))
	if err != nil {
		t.Fatalf("IssueCredential() error = %v", err)
	}
	if credential.Token == "" {
		t.Fatal("IssueCredential() returned an empty token")
	}
	pkg, err := p.RedeemDownload(credential.Token, privacyTime(12))
	if err != nil {
		t.Fatalf("first RedeemDownload() error = %v", err)
	}
	if pkg.State != impl.PackageDelivered {
		t.Errorf("package state = %q, want %q", pkg.State, impl.PackageDelivered)
	}
	if _, err := p.RedeemDownload(credential.Token, privacyTime(12).Add(30*time.Minute)); !errors.Is(err, impl.ErrCredentialUsed) {
		t.Fatalf("second RedeemDownload() error = %v, want ErrCredentialUsed", err)
	}
}

func TestDownloadCredentialExpires(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	submitAllHits(t, p, req)
	if _, err := p.SealPackage(req, privacyTime(10)); err != nil {
		t.Fatalf("SealPackage() error = %v", err)
	}
	credential, err := p.IssueCredential(req, 10*time.Minute, privacyTime(11))
	if err != nil {
		t.Fatalf("IssueCredential() error = %v", err)
	}
	if _, err := p.RedeemDownload(credential.Token, privacyTime(22)); !errors.Is(err, impl.ErrCredentialExpired) {
		t.Fatalf("RedeemDownload() error = %v, want ErrCredentialExpired", err)
	}
	pkg, err := p.PackageForRequest(req)
	if err != nil {
		t.Fatalf("PackageForRequest() error = %v", err)
	}
	if pkg.State != impl.PackageSealed {
		t.Errorf("package state after expiry = %q, want %q", pkg.State, impl.PackageSealed)
	}
}

func TestConcurrentSealProducesOnePackage(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	submitAllHits(t, p, req)

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = p.SealPackage(req, privacyTime(10))
		}(i)
	}
	wg.Wait()

	success := 0
	sealed := 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrPackageSealed):
			sealed++
		}
	}
	if success != 1 {
		t.Errorf("successful seals = %d, want 1", success)
	}
	if sealed != workers-1 {
		t.Errorf("already-sealed errors = %d, want %d", sealed, workers-1)
	}
	pkg, err := p.PackageForRequest(req)
	if err != nil {
		t.Fatalf("PackageForRequest() error = %v", err)
	}
	if pkg.State != impl.PackageSealed {
		t.Errorf("sealed package state = %q, want %q", pkg.State, impl.PackageSealed)
	}
}

func TestSnapshotRestoreKeepsReplicaConclusions(t *testing.T) {
	p, req := setupPrivacyRequest(t)
	if err := p.SubmitReceipt(req, "r1", hitReceipt("r1", "doc-1")); err != nil {
		t.Fatalf("SubmitReceipt() error = %v", err)
	}
	if err := p.MarkTimeout(req, "r2"); err != nil {
		t.Fatalf("MarkTimeout() error = %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}

	restored := impl.NewPrivacyDsarPackage()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	states := restored.ReplicaStates(req)
	if states["r1"] != impl.ReplicaHit || states["r2"] != impl.ReplicaTimedOut || states["r3"] != impl.ReplicaPending {
		t.Errorf("restored states = %v", states)
	}
	if err := restored.RegisterGap(req, "r2", "timeout survived restore"); err != nil {
		t.Fatalf("RegisterGap() after restore error = %v", err)
	}
	noData := impl.ReplicaReceipt{ReplicaID: "r3", Hit: false, ReceivedAt: privacyTime(8)}
	if err := restored.SubmitReceipt(req, "r3", noData); err != nil {
		t.Fatalf("SubmitReceipt() after restore error = %v", err)
	}
	pkg, err := restored.SealPackage(req, privacyTime(10))
	if err != nil {
		t.Fatalf("SealPackage() after restore error = %v", err)
	}
	if len(pkg.Items) != 1 || len(pkg.Gaps) != 1 {
		t.Errorf("restored package = %d items, %d gaps, want 1 and 1", len(pkg.Items), len(pkg.Gaps))
	}
}
