package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-06"
)

var orgBase = time.Date(2026, 5, 11, 9, 0, 0, 0, time.UTC)

func newOrgLedger(t *testing.T) *impl.OrgTransferAccessRebaseline {
	t.Helper()
	return impl.NewOrgTransferAccessRebaseline(impl.OrgConfig{MaxExceptionRetention: 90 * 24 * time.Hour})
}

func ent(id, system string) impl.BaselineEntitlement {
	return impl.BaselineEntitlement{ID: id, System: system}
}

func mustPublish(t *testing.T, o *impl.OrgTransferAccessRebaseline, positionID, version string, list ...impl.BaselineEntitlement) {
	t.Helper()
	if err := o.PublishBaseline(positionID, version, list); err != nil {
		t.Fatalf("PublishBaseline(%q, %q) error: %v", positionID, version, err)
	}
}

func mustAssign(t *testing.T, o *impl.OrgTransferAccessRebaseline, employeeID, positionID string) {
	t.Helper()
	if err := o.AssignPosition(employeeID, positionID); err != nil {
		t.Fatalf("AssignPosition(%q, %q) error: %v", employeeID, positionID, err)
	}
}

func mustTransfer(t *testing.T, o *impl.OrgTransferAccessRebaseline, transferID, employeeID, from, to string, effectiveAt time.Time) impl.TransferOrder {
	t.Helper()
	order, err := o.RegisterTransfer(transferID, employeeID, from, to, effectiveAt)
	if err != nil {
		t.Fatalf("RegisterTransfer(%q) error: %v", transferID, err)
	}
	return order
}

func grantIDs(grants []impl.EntitlementGrant) []string {
	ids := make([]string, 0, len(grants))
	for _, grant := range grants {
		ids = append(ids, grant.ID)
	}
	return ids
}

func hasGrant(grants []impl.EntitlementGrant, id string) bool {
	for _, grant := range grants {
		if grant.ID == id {
			return true
		}
	}
	return false
}

func baselineIDs(list []impl.BaselineEntitlement) []string {
	ids := make([]string, 0, len(list))
	for _, item := range list {
		ids = append(ids, item.ID)
	}
	return ids
}

func equalIDs(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range want {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestPublishBaselineRejectsDuplicateVersion(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e2", "erp"))
	if err := o.PublishBaseline("pos-a", "v1", []impl.BaselineEntitlement{ent("e9", "crm")}); !errors.Is(err, impl.ErrBaselineVersionConflict) {
		t.Fatalf("duplicate baseline version error = %v, want %v", err, impl.ErrBaselineVersionConflict)
	}
	if err := o.PublishBaseline("", "v1", nil); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty position error = %v, want %v", err, impl.ErrInvalidInput)
	}
	if err := o.PublishBaseline("pos-a", "v2", []impl.BaselineEntitlement{{ID: "", System: "crm"}}); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("empty entitlement id error = %v, want %v", err, impl.ErrInvalidInput)
	}
}

func TestRegisterTransferCapturesBaselines(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e2", "erp"))
	mustPublish(t, o, "pos-b", "v3", ent("e2", "erp"), ent("e3", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)

	order := mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)
	if order.State != impl.TransferPending {
		t.Fatalf("transfer state = %q, want %q", order.State, impl.TransferPending)
	}
	if order.FromVersion != "v1" || order.ToVersion != "v3" {
		t.Fatalf("captured versions = %q/%q, want v1/v3", order.FromVersion, order.ToVersion)
	}
	if !order.EffectiveAt.Equal(effectiveAt) {
		t.Fatalf("effective at %v, want %v", order.EffectiveAt, effectiveAt)
	}
	if _, err := o.RegisterTransfer("tr-1", "emp-1", "pos-a", "pos-b", effectiveAt); !errors.Is(err, impl.ErrTransferExists) {
		t.Fatalf("duplicate transfer error = %v, want %v", err, impl.ErrTransferExists)
	}
	if _, err := o.RegisterTransfer("tr-2", "emp-1", "pos-missing", "pos-b", effectiveAt); !errors.Is(err, impl.ErrBaselineNotFound) {
		t.Fatalf("missing baseline error = %v, want %v", err, impl.ErrBaselineNotFound)
	}
}

func TestPreviewDifferenceSplitsRevokeGrantKeep(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e2", "erp"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "erp"), ent("e3", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", orgBase.Add(24*time.Hour))

	diff, err := o.PreviewDifference("tr-1")
	if err != nil {
		t.Fatalf("PreviewDifference error: %v", err)
	}
	if !equalIDs(baselineIDs(diff.Revoke), "e1") {
		t.Fatalf("revoke set = %v, want [e1]", baselineIDs(diff.Revoke))
	}
	if !equalIDs(baselineIDs(diff.Grant), "e3") {
		t.Fatalf("grant set = %v, want [e3]", baselineIDs(diff.Grant))
	}
	if !equalIDs(baselineIDs(diff.Keep), "e2") {
		t.Fatalf("keep set = %v, want [e2]", baselineIDs(diff.Keep))
	}
	seen := map[string]bool{}
	for _, item := range diff.Revoke {
		seen[item.ID] = true
	}
	for _, item := range diff.Grant {
		if seen[item.ID] {
			t.Fatalf("entitlement %q appears in both revoke and grant", item.ID)
		}
	}
}

func TestRevokeTransferBeforeEffectiveLeavesEntitlements(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e2", "erp"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "erp"), ent("e3", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	if got := grantIDs(o.EntitlementsOf("emp-1")); !equalIDs(got, "e1", "e2") {
		t.Fatalf("initial entitlements = %v, want [e1 e2]", got)
	}
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", orgBase.Add(24*time.Hour))

	if err := o.RevokeTransfer("tr-1", orgBase); err != nil {
		t.Fatalf("RevokeTransfer error: %v", err)
	}
	order, ok := o.TransferOf("tr-1")
	if !ok || order.State != impl.TransferRevoked {
		t.Fatalf("revoked transfer = %+v ok=%v", order, ok)
	}
	if got := grantIDs(o.EntitlementsOf("emp-1")); !equalIDs(got, "e1", "e2") {
		t.Fatalf("entitlements after revoke = %v, want unchanged [e1 e2]", got)
	}
	if err := o.RevokeTransfer("tr-1", orgBase.Add(time.Hour)); !errors.Is(err, impl.ErrTransferState) {
		t.Fatalf("second RevokeTransfer error = %v, want %v", err, impl.ErrTransferState)
	}
}

func TestApplyTransferBeforeEffectiveRejected(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)

	if _, err := o.ApplyTransfer("tr-1", effectiveAt.Add(-time.Second)); !errors.Is(err, impl.ErrEffectiveTooEarly) {
		t.Fatalf("early apply error = %v, want %v", err, impl.ErrEffectiveTooEarly)
	}
	order, ok := o.TransferOf("tr-1")
	if !ok || order.State != impl.TransferPending {
		t.Fatalf("transfer after early apply = %+v ok=%v, want pending", order, ok)
	}
	if got := grantIDs(o.EntitlementsOf("emp-1")); !equalIDs(got, "e1") {
		t.Fatalf("entitlements after early apply = %v, want [e1]", got)
	}
}

func TestApplyRevokesFirstThenGrants(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e2", "erp"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "erp"), ent("e3", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)

	result, err := o.ApplyTransfer("tr-1", effectiveAt)
	if err != nil {
		t.Fatalf("ApplyTransfer error: %v", err)
	}
	if result.Transfer.State != impl.TransferApplying {
		t.Fatalf("state after apply start = %q, want %q", result.Transfer.State, impl.TransferApplying)
	}
	if !equalIDs(baselineIDs(result.PendingRevokes), "e1") {
		t.Fatalf("pending revokes = %v, want [e1]", baselineIDs(result.PendingRevokes))
	}
	if len(result.Granted) != 0 {
		t.Fatalf("granted before revoke receipts = %v, want none", baselineIDs(result.Granted))
	}
	if got := grantIDs(o.EntitlementsOf("emp-1")); !equalIDs(got, "e1", "e2") {
		t.Fatalf("entitlements before receipts = %v, want old baseline only", got)
	}

	receipt, err := o.RecordReceipt("tr-1", "e1", "crm", true, effectiveAt.Add(time.Hour))
	if err != nil {
		t.Fatalf("RecordReceipt error: %v", err)
	}
	if !receipt.OK || receipt.System != "crm" {
		t.Fatalf("receipt = %+v, want ok crm", receipt)
	}
	order, ok := o.TransferOf("tr-1")
	if !ok || order.State != impl.TransferEffective {
		t.Fatalf("transfer after all receipts = %+v ok=%v, want effective", order, ok)
	}
	if got := grantIDs(o.EntitlementsOf("emp-1")); !equalIDs(got, "e2", "e3") {
		t.Fatalf("entitlements after effective = %v, want [e2 e3]", got)
	}
}

func TestPartialReceiptKeepsDualPermissions(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e3", "erp"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)

	if _, err := o.ApplyTransfer("tr-1", effectiveAt); err != nil {
		t.Fatalf("ApplyTransfer error: %v", err)
	}
	if _, err := o.RecordReceipt("tr-1", "e1", "crm", true, effectiveAt.Add(time.Hour)); err != nil {
		t.Fatalf("receipt for e1 error: %v", err)
	}
	if _, err := o.RecordReceipt("tr-1", "e3", "erp", false, effectiveAt.Add(2*time.Hour)); err != nil {
		t.Fatalf("receipt for e3 error: %v", err)
	}
	order, ok := o.TransferOf("tr-1")
	if !ok || order.State != impl.TransferApplying {
		t.Fatalf("transfer with failed revoke = %+v ok=%v, want applying", order, ok)
	}
	grants := o.EntitlementsOf("emp-1")
	if !hasGrant(grants, "e2") || !hasGrant(grants, "e3") {
		t.Fatalf("dual permissions missing: %v", grantIDs(grants))
	}
	if hasGrant(grants, "e1") {
		t.Fatalf("revoked entitlement e1 is still active: %v", grantIDs(grants))
	}
	result, err := o.ApplyTransfer("tr-1", effectiveAt.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("ApplyTransfer while applying error: %v", err)
	}
	if !equalIDs(baselineIDs(result.PendingRevokes), "e3") {
		t.Fatalf("pending revokes = %v, want [e3]", baselineIDs(result.PendingRevokes))
	}
	if !equalIDs(baselineIDs(result.Granted), "e2") {
		t.Fatalf("granted = %v, want [e2]", baselineIDs(result.Granted))
	}
}

func TestCommonEntitlementNotDuplicated(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e2", "erp"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "erp"), ent("e3", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)
	if _, err := o.ApplyTransfer("tr-1", effectiveAt); err != nil {
		t.Fatalf("ApplyTransfer error: %v", err)
	}
	if _, err := o.RecordReceipt("tr-1", "e1", "crm", true, effectiveAt.Add(time.Hour)); err != nil {
		t.Fatalf("RecordReceipt error: %v", err)
	}
	grants := o.EntitlementsOf("emp-1")
	if len(grants) != 2 {
		t.Fatalf("entitlement count = %d (%v), want 2", len(grants), grantIDs(grants))
	}
	counts := map[string]int{}
	for _, grant := range grants {
		counts[grant.ID]++
	}
	if counts["e2"] != 1 || counts["e3"] != 1 {
		t.Fatalf("entitlement counts = %+v, want e2=1 e3=1", counts)
	}
}

func TestExceptionRetainsOnlyWithOwner(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)

	exception, err := o.BindException("tr-1", "e1", "alice", effectiveAt.Add(30*24*time.Hour))
	if err != nil {
		t.Fatalf("BindException error: %v", err)
	}
	if exception.State != impl.ExceptionRetained || exception.OwnerID != "alice" {
		t.Fatalf("exception = %+v, want retained by alice", exception)
	}
	result, err := o.ApplyTransfer("tr-1", effectiveAt)
	if err != nil {
		t.Fatalf("ApplyTransfer error: %v", err)
	}
	if len(result.PendingRevokes) != 0 {
		t.Fatalf("pending revokes = %v, want none for excepted entitlement", baselineIDs(result.PendingRevokes))
	}
	if result.Transfer.State != impl.TransferEffective {
		t.Fatalf("state = %q, want %q", result.Transfer.State, impl.TransferEffective)
	}
	grants := o.EntitlementsOf("emp-1")
	if !hasGrant(grants, "e1") || !hasGrant(grants, "e2") {
		t.Fatalf("entitlements after exception apply = %v, want e1 and e2", grantIDs(grants))
	}
	exceptions := o.ExceptionsOf("tr-1")
	if len(exceptions) != 1 || exceptions[0].State != impl.ExceptionRetained {
		t.Fatalf("exceptions = %+v, want one retained", exceptions)
	}
}

func TestExceptionRequiresOwnerAndRespectsRetention(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)

	if _, err := o.BindException("tr-1", "e1", "", effectiveAt.Add(10*24*time.Hour)); !errors.Is(err, impl.ErrExceptionNotOwned) {
		t.Fatalf("ownerless exception error = %v, want %v", err, impl.ErrExceptionNotOwned)
	}
	if got := len(o.ExceptionsOf("tr-1")); got != 0 {
		t.Fatalf("ownerless exception was stored, count = %d", got)
	}
	if _, err := o.BindException("tr-1", "e1", "alice", effectiveAt.Add(91*24*time.Hour)); !errors.Is(err, impl.ErrInvalidInput) {
		t.Fatalf("overlong exception error = %v, want %v", err, impl.ErrInvalidInput)
	}
	if _, err := o.BindException("tr-1", "e1", "alice", effectiveAt.Add(30*24*time.Hour)); err != nil {
		t.Fatalf("valid exception error: %v", err)
	}
}

func TestApplyTwiceStableUntilReceipts(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)

	first, err := o.ApplyTransfer("tr-1", effectiveAt)
	if err != nil {
		t.Fatalf("first ApplyTransfer error: %v", err)
	}
	second, err := o.ApplyTransfer("tr-1", effectiveAt.Add(time.Minute))
	if err != nil {
		t.Fatalf("second ApplyTransfer error: %v", err)
	}
	if second.Transfer.State != impl.TransferApplying || len(second.Granted) != 0 {
		t.Fatalf("second apply result = %+v", second)
	}
	if !equalIDs(baselineIDs(first.PendingRevokes), baselineIDs(second.PendingRevokes)...) {
		t.Fatalf("pending revokes changed between applies: %v vs %v", baselineIDs(first.PendingRevokes), baselineIDs(second.PendingRevokes))
	}
	if _, err := o.RecordReceipt("tr-1", "e1", "crm", true, effectiveAt.Add(2*time.Minute)); err != nil {
		t.Fatalf("RecordReceipt error: %v", err)
	}
	if _, err := o.ApplyTransfer("tr-1", effectiveAt.Add(3*time.Minute)); !errors.Is(err, impl.ErrTransferState) {
		t.Fatalf("apply after effective error = %v, want %v", err, impl.ErrTransferState)
	}
}

func TestReceiptForUnknownEntitlementRejected(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)
	if _, err := o.ApplyTransfer("tr-1", effectiveAt); err != nil {
		t.Fatalf("ApplyTransfer error: %v", err)
	}

	if _, err := o.RecordReceipt("tr-1", "e-missing", "crm", true, effectiveAt); !errors.Is(err, impl.ErrReceiptUnknown) {
		t.Fatalf("unknown entitlement receipt error = %v, want %v", err, impl.ErrReceiptUnknown)
	}
	if _, err := o.RecordReceipt("tr-1", "e1", "wrong-system", true, effectiveAt); !errors.Is(err, impl.ErrReceiptUnknown) {
		t.Fatalf("wrong system receipt error = %v, want %v", err, impl.ErrReceiptUnknown)
	}
	order, ok := o.TransferOf("tr-1")
	if !ok || order.State != impl.TransferApplying {
		t.Fatalf("transfer after rejected receipts = %+v ok=%v, want applying", order, ok)
	}
	if got := grantIDs(o.EntitlementsOf("emp-1")); !equalIDs(got, "e1") {
		t.Fatalf("entitlements after rejected receipts = %v, want [e1]", got)
	}
}

func TestSnapshotRestoreKeepsReceiptProgress(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e3", "erp"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)
	if _, err := o.ApplyTransfer("tr-1", effectiveAt); err != nil {
		t.Fatalf("ApplyTransfer error: %v", err)
	}
	if _, err := o.RecordReceipt("tr-1", "e1", "crm", true, effectiveAt.Add(time.Hour)); err != nil {
		t.Fatalf("RecordReceipt error: %v", err)
	}

	data, err := o.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}
	restored := newOrgLedger(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	order, ok := restored.TransferOf("tr-1")
	if !ok || order.State != impl.TransferApplying {
		t.Fatalf("restored transfer = %+v ok=%v, want applying", order, ok)
	}
	if got := grantIDs(restored.EntitlementsOf("emp-1")); !equalIDs(got, "e3") {
		t.Fatalf("restored entitlements = %v, want [e3]", got)
	}
	if _, err := restored.RecordReceipt("tr-1", "e3", "erp", true, effectiveAt.Add(2*time.Hour)); err != nil {
		t.Fatalf("RecordReceipt after restore error: %v", err)
	}
	if got := grantIDs(restored.EntitlementsOf("emp-1")); !equalIDs(got, "e2") {
		t.Fatalf("entitlements after restored completion = %v, want [e2]", got)
	}
	if err := restored.Restore([]byte("broken-access-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if _, ok := restored.TransferOf("tr-1"); !ok {
		t.Fatalf("transfer disappeared after rejected restore")
	}
}

func TestRevokeTransferAfterEffectiveRejected(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)
	if _, err := o.ApplyTransfer("tr-1", effectiveAt); err != nil {
		t.Fatalf("ApplyTransfer error: %v", err)
	}
	if _, err := o.RecordReceipt("tr-1", "e1", "crm", true, effectiveAt.Add(time.Hour)); err != nil {
		t.Fatalf("RecordReceipt error: %v", err)
	}
	if err := o.RevokeTransfer("tr-1", effectiveAt.Add(2*time.Hour)); !errors.Is(err, impl.ErrTransferState) {
		t.Fatalf("revoke effective transfer error = %v, want %v", err, impl.ErrTransferState)
	}
	order, ok := o.TransferOf("tr-1")
	if !ok || order.State != impl.TransferEffective {
		t.Fatalf("transfer after rejected revoke = %+v ok=%v, want effective", order, ok)
	}
	if got := grantIDs(o.EntitlementsOf("emp-1")); !equalIDs(got, "e2") {
		t.Fatalf("entitlements after rejected revoke = %v, want [e2]", got)
	}
}

func TestConcurrentApplyDoesNotDuplicateGrants(t *testing.T) {
	o := newOrgLedger(t)
	mustPublish(t, o, "pos-a", "v1", ent("e1", "crm"), ent("e2", "erp"))
	mustPublish(t, o, "pos-b", "v1", ent("e2", "erp"), ent("e3", "crm"))
	mustAssign(t, o, "emp-1", "pos-a")
	effectiveAt := orgBase.Add(24 * time.Hour)
	mustTransfer(t, o, "tr-1", "emp-1", "pos-a", "pos-b", effectiveAt)

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	failures := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := o.ApplyTransfer("tr-1", effectiveAt)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failures++
				return
			}
			successes++
		}()
	}
	wg.Wait()

	if successes != workers || failures != 0 {
		t.Fatalf("concurrent apply outcomes: success=%d failure=%d, want %d/0", successes, failures, workers)
	}
	order, ok := o.TransferOf("tr-1")
	if !ok || order.State != impl.TransferApplying {
		t.Fatalf("transfer after concurrent apply = %+v ok=%v, want applying", order, ok)
	}
	grants := o.EntitlementsOf("emp-1")
	if len(grants) != 2 {
		t.Fatalf("entitlement count = %d (%v), want 2", len(grants), grantIDs(grants))
	}
	counts := map[string]int{}
	for _, grant := range grants {
		counts[grant.ID]++
	}
	if counts["e1"] != 1 || counts["e2"] != 1 {
		t.Fatalf("entitlement counts = %+v, want e1=1 e2=1", counts)
	}
}
