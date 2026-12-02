package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-content-03"
)

func mustLedger(t *testing.T, contentID string, revision int) *impl.ContentSyndicationLedger {
	t.Helper()
	l, err := impl.NewLedger(contentID, revision)
	if err != nil {
		t.Fatalf("NewLedger returned error: %v", err)
	}
	return l
}

func mustPartner(t *testing.T, l *impl.ContentSyndicationLedger, partnerID string) {
	t.Helper()
	if err := l.RegisterPartner(partnerID); err != nil {
		t.Fatalf("RegisterPartner(%q) returned error: %v", partnerID, err)
	}
}

func mustPublish(t *testing.T, l *impl.ContentSyndicationLedger, partnerID string) impl.PartnerVersion {
	t.Helper()
	v, err := l.PublishVersion(partnerID)
	if err != nil {
		t.Fatalf("PublishVersion(%q) returned error: %v", partnerID, err)
	}
	return v
}

func mustDeliver(t *testing.T, l *impl.ContentSyndicationLedger, partnerID string) impl.PartnerVersion {
	t.Helper()
	v, err := l.Deliver(partnerID)
	if err != nil {
		t.Fatalf("Deliver(%q) returned error: %v", partnerID, err)
	}
	return v
}

func TestRegisterPartnerRejectsDuplicate(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	if err := l.RegisterPartner("partner-1"); !errors.Is(err, impl.ErrPartnerAlreadyRegistered) {
		t.Fatalf("duplicate RegisterPartner error = %v, want %v", err, impl.ErrPartnerAlreadyRegistered)
	}
}

func TestRegisterPartnerCapacity(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	for i := 0; i < impl.MaxPartnersPerContent; i++ {
		mustPartner(t, l, "partner-"+string(rune('a'+i%26))+"-"+string(rune('a'+i/26)))
	}
	if err := l.RegisterPartner("partner-over-limit"); !errors.Is(err, impl.ErrPartnerCapacityExceeded) {
		t.Fatalf("overflow RegisterPartner error = %v, want %v", err, impl.ErrPartnerCapacityExceeded)
	}
}

func TestPublishBindsCurrentRevision(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	if err := l.AdvanceContentRevision(2); err != nil {
		t.Fatalf("AdvanceContentRevision returned error: %v", err)
	}
	v := mustPublish(t, l, "partner-1")
	if v.Revision != 2 {
		t.Fatalf("published revision = %d, want 2", v.Revision)
	}
	if v.State != impl.VersionPendingDelivery {
		t.Fatalf("published state = %q, want %q", v.State, impl.VersionPendingDelivery)
	}
	if v.ContentID != "content-1" || v.PartnerID != "partner-1" {
		t.Fatalf("published version = %+v, want content-1/partner-1", v)
	}
}

func TestRepublishSameRevisionReturnsSameVersion(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	first := mustPublish(t, l, "partner-1")
	second := mustPublish(t, l, "partner-1")
	if second.VersionID != first.VersionID {
		t.Fatalf("republished version = %q, want same as %q", second.VersionID, first.VersionID)
	}
	versions, err := l.ListVersions()
	if err != nil {
		t.Fatalf("ListVersions returned error: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("version count = %d, want 1", len(versions))
	}
}

func TestAdvanceRevisionKeepsDeliveredVersionRevision(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	published := mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	if err := l.AdvanceContentRevision(2); err != nil {
		t.Fatalf("AdvanceContentRevision returned error: %v", err)
	}
	status, err := l.PartnerStatus("partner-1")
	if err != nil {
		t.Fatalf("PartnerStatus returned error: %v", err)
	}
	if status.Revision != published.Revision {
		t.Fatalf("delivered revision = %d, want %d", status.Revision, published.Revision)
	}
	if status.State != impl.VersionDelivered {
		t.Fatalf("delivered state = %q, want %q", status.State, impl.VersionDelivered)
	}
}

func TestConfirmedVersionAllowsNewRevisionVersion(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	first := mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	confirmed, err := l.RecordReceipt("partner-1", "receipt-1", 100)
	if err != nil {
		t.Fatalf("RecordReceipt returned error: %v", err)
	}
	if confirmed.State != impl.VersionConfirmed {
		t.Fatalf("receipt state = %q, want %q", confirmed.State, impl.VersionConfirmed)
	}
	if err := l.AdvanceContentRevision(2); err != nil {
		t.Fatalf("AdvanceContentRevision returned error: %v", err)
	}
	second := mustPublish(t, l, "partner-1")
	if second.Revision != 2 || second.VersionID == first.VersionID {
		t.Fatalf("second version = %+v, want new version at revision 2", second)
	}
	versions, err := l.ListVersions()
	if err != nil {
		t.Fatalf("ListVersions returned error: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("version count = %d, want 2", len(versions))
	}
}

func TestDeliverRequiresPublishedVersion(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	if _, err := l.Deliver("partner-1"); !errors.Is(err, impl.ErrVersionNotFound) {
		t.Fatalf("Deliver without version error = %v, want %v", err, impl.ErrVersionNotFound)
	}
}

func TestReceiptConfirmsDeliveredVersion(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	v, err := l.RecordReceipt("partner-1", "receipt-42", 500)
	if err != nil {
		t.Fatalf("RecordReceipt returned error: %v", err)
	}
	if v.State != impl.VersionConfirmed || v.ReceiptID != "receipt-42" {
		t.Fatalf("confirmed version = %+v, want confirmed with receipt-42", v)
	}
}

func TestBeginWithdrawalFreezesVersion(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	withdrawal, err := l.BeginWithdrawal("partner-1", 1000)
	if err != nil {
		t.Fatalf("BeginWithdrawal returned error: %v", err)
	}
	if withdrawal.State != impl.VersionFrozen {
		t.Fatalf("withdrawal state = %q, want %q", withdrawal.State, impl.VersionFrozen)
	}
	if withdrawal.FrozenAt != 1000 {
		t.Fatalf("frozen at = %d, want 1000", withdrawal.FrozenAt)
	}
	wantDeadline := int64(1000) + impl.WithdrawalWindowSeconds
	if withdrawal.Deadline != wantDeadline {
		t.Fatalf("deadline = %d, want %d", withdrawal.Deadline, wantDeadline)
	}
	status, err := l.PartnerStatus("partner-1")
	if err != nil {
		t.Fatalf("PartnerStatus returned error: %v", err)
	}
	if status.State != impl.VersionFrozen || status.FrozenAt != 1000 {
		t.Fatalf("frozen version = %+v, want frozen at 1000", status)
	}
}

func TestDeliverRejectedWhileFrozen(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	if _, err := l.BeginWithdrawal("partner-1", 1000); err != nil {
		t.Fatalf("BeginWithdrawal returned error: %v", err)
	}
	if _, err := l.Deliver("partner-1"); !errors.Is(err, impl.ErrVersionFrozen) {
		t.Fatalf("Deliver while frozen error = %v, want %v", err, impl.ErrVersionFrozen)
	}
}

func TestReceiptWithinWindowWithdraws(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	withdrawal, err := l.BeginWithdrawal("partner-1", 1000)
	if err != nil {
		t.Fatalf("BeginWithdrawal returned error: %v", err)
	}
	v, err := l.RecordReceipt("partner-1", "receipt-in-window", withdrawal.Deadline)
	if err != nil {
		t.Fatalf("RecordReceipt at deadline returned error: %v", err)
	}
	if v.State != impl.VersionWithdrawn {
		t.Fatalf("state = %q, want %q", v.State, impl.VersionWithdrawn)
	}
}

func TestSweepAfterWindowMovesToPendingReconciliation(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	withdrawal, err := l.BeginWithdrawal("partner-1", 1000)
	if err != nil {
		t.Fatalf("BeginWithdrawal returned error: %v", err)
	}
	cases, err := l.Sweep(withdrawal.Deadline)
	if err != nil {
		t.Fatalf("Sweep at deadline returned error: %v", err)
	}
	if len(cases) != 0 {
		t.Fatalf("Sweep at deadline moved %d cases, want 0", len(cases))
	}
	cases, err = l.Sweep(withdrawal.Deadline + 1)
	if err != nil {
		t.Fatalf("Sweep after deadline returned error: %v", err)
	}
	if len(cases) != 1 || cases[0].State != impl.VersionPendingReconciliation {
		t.Fatalf("swept cases = %+v, want one pending reconciliation", cases)
	}
	status, err := l.PartnerStatus("partner-1")
	if err != nil {
		t.Fatalf("PartnerStatus returned error: %v", err)
	}
	if status.State != impl.VersionPendingReconciliation {
		t.Fatalf("state = %q, want %q", status.State, impl.VersionPendingReconciliation)
	}
}

func TestLateReceiptAfterPendingReconciliationWithdraws(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	withdrawal, err := l.BeginWithdrawal("partner-1", 1000)
	if err != nil {
		t.Fatalf("BeginWithdrawal returned error: %v", err)
	}
	if _, err := l.Sweep(withdrawal.Deadline + 1); err != nil {
		t.Fatalf("Sweep returned error: %v", err)
	}
	v, err := l.RecordReceipt("partner-1", "receipt-late", withdrawal.Deadline+10)
	if err != nil {
		t.Fatalf("late RecordReceipt returned error: %v", err)
	}
	if v.State != impl.VersionWithdrawn {
		t.Fatalf("late state = %q, want %q", v.State, impl.VersionWithdrawn)
	}
}

func TestReconcileCannotWithdrawTerminates(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	withdrawal, err := l.BeginWithdrawal("partner-1", 1000)
	if err != nil {
		t.Fatalf("BeginWithdrawal returned error: %v", err)
	}
	if _, err := l.Sweep(withdrawal.Deadline + 1); err != nil {
		t.Fatalf("Sweep returned error: %v", err)
	}
	if _, err := l.ReconcilePending("partner-1", impl.ReconciliationWithdrawn, withdrawal.Deadline+20); !errors.Is(err, impl.ErrReceiptRequired) {
		t.Fatalf("direct withdrawn conclusion error = %v, want %v", err, impl.ErrReceiptRequired)
	}
	v, err := l.ReconcilePending("partner-1", impl.ReconciliationCannotWithdraw, withdrawal.Deadline+20)
	if err != nil {
		t.Fatalf("ReconcilePending returned error: %v", err)
	}
	if v.State != impl.VersionTerminated {
		t.Fatalf("reconciled state = %q, want %q", v.State, impl.VersionTerminated)
	}
}

func TestExportRestoreKeepsDeadlineAndLateReceiptWithdraws(t *testing.T) {
	l := mustLedger(t, "content-1", 1)
	mustPartner(t, l, "partner-1")
	if err := l.AdvanceContentRevision(2); err != nil {
		t.Fatalf("AdvanceContentRevision returned error: %v", err)
	}
	mustPublish(t, l, "partner-1")
	mustDeliver(t, l, "partner-1")
	withdrawal, err := l.BeginWithdrawal("partner-1", 5000)
	if err != nil {
		t.Fatalf("BeginWithdrawal returned error: %v", err)
	}
	data, err := l.Export()
	if err != nil {
		t.Fatalf("Export returned error: %v", err)
	}
	restored, err := impl.NewLedger("content-1", 1)
	if err != nil {
		t.Fatalf("NewLedger returned error: %v", err)
	}
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	restoredCase, err := restored.WithdrawalCase("partner-1")
	if err != nil {
		t.Fatalf("WithdrawalCase returned error: %v", err)
	}
	if restoredCase.Deadline != withdrawal.Deadline {
		t.Fatalf("restored deadline = %d, want %d", restoredCase.Deadline, withdrawal.Deadline)
	}
	status, err := restored.PartnerStatus("partner-1")
	if err != nil {
		t.Fatalf("PartnerStatus returned error: %v", err)
	}
	if status.Revision != 2 || status.State != impl.VersionFrozen {
		t.Fatalf("restored status = %+v, want revision 2 frozen", status)
	}
	if _, err := restored.Sweep(restoredCase.Deadline); err != nil {
		t.Fatalf("Sweep at deadline returned error: %v", err)
	}
	if _, err := restored.Sweep(restoredCase.Deadline + 1); err != nil {
		t.Fatalf("Sweep after deadline returned error: %v", err)
	}
	v, err := restored.RecordReceipt("partner-1", "receipt-after-restore", restoredCase.Deadline+5)
	if err != nil {
		t.Fatalf("late RecordReceipt returned error: %v", err)
	}
	if v.State != impl.VersionWithdrawn {
		t.Fatalf("late state = %q, want %q", v.State, impl.VersionWithdrawn)
	}
}
