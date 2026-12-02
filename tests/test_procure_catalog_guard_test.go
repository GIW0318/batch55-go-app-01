package task

import (
	"errors"
	"fmt"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-07"
)

var procureNow = time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)

func newProcureGuard(t *testing.T) *impl.ProcureCatalogGuard {
	t.Helper()
	g := impl.NewProcureCatalogGuard()
	if err := g.RegisterSupplier(impl.Supplier{ID: "sup-1", Name: "Acme", Active: true}); err != nil {
		t.Fatalf("RegisterSupplier(sup-1) failed: %v", err)
	}
	return g
}

func registerItem(t *testing.T, g *impl.ProcureCatalogGuard, itemID string, revision int, supplierID string, price int64, from, to time.Time) {
	t.Helper()
	err := g.RegisterItem(impl.CatalogItem{
		ItemID:     itemID,
		Revision:   revision,
		SupplierID: supplierID,
		PriceCents: price,
		ValidFrom:  from,
		ValidTo:    to,
	})
	if err != nil {
		t.Fatalf("RegisterItem(%s/%d) failed: %v", itemID, revision, err)
	}
}

func purchaseLine(lineID, orderID, itemID, supplierID string, price int64) impl.PurchaseLine {
	return impl.PurchaseLine{
		LineID:         lineID,
		OrderID:        orderID,
		ItemID:         itemID,
		SupplierID:     supplierID,
		UnitPriceCents: price,
		Quantity:       1,
	}
}

func TestRegisterItemAndDuplicateRevision(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))

	if size := g.CatalogSize(); size != 1 {
		t.Fatalf("CatalogSize = %d, want 1", size)
	}
	err := g.RegisterItem(impl.CatalogItem{
		ItemID:     "item-1",
		Revision:   1,
		SupplierID: "sup-1",
		PriceCents: 10000,
		ValidFrom:  procureNow,
		ValidTo:    procureNow.Add(48 * time.Hour),
	})
	if !errors.Is(err, impl.ErrItemExists) {
		t.Fatalf("duplicate revision error = %v, want ErrItemExists", err)
	}
	err = g.RegisterItem(impl.CatalogItem{
		ItemID:     "item-2",
		Revision:   1,
		SupplierID: "sup-missing",
		PriceCents: 10000,
		ValidFrom:  procureNow,
		ValidTo:    procureNow.Add(time.Hour),
	})
	if !errors.Is(err, impl.ErrSupplierUnknown) {
		t.Fatalf("unknown supplier error = %v, want ErrSupplierUnknown", err)
	}
}

func TestCatalogCapAtFiveThousandItems(t *testing.T) {
	g := newProcureGuard(t)
	for i := 0; i < 5000; i++ {
		registerItem(t, g, fmt.Sprintf("item-%04d", i), 1, "sup-1", 100, procureNow, procureNow.Add(24*time.Hour))
	}
	if size := g.CatalogSize(); size != 5000 {
		t.Fatalf("CatalogSize = %d, want 5000", size)
	}
	err := g.RegisterItem(impl.CatalogItem{
		ItemID:     "item-overflow",
		Revision:   1,
		SupplierID: "sup-1",
		PriceCents: 100,
		ValidFrom:  procureNow,
		ValidTo:    procureNow.Add(time.Hour),
	})
	if !errors.Is(err, impl.ErrCatalogFull) {
		t.Fatalf("catalog overflow error = %v, want ErrCatalogFull", err)
	}
	if size := g.CatalogSize(); size != 5000 {
		t.Fatalf("CatalogSize after rejected item = %d, want 5000", size)
	}
}

func TestValidityWindowBoundary(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(24*time.Hour))

	atStart, err := g.ValidateLine(purchaseLine("line-start", "order-1", "item-1", "sup-1", 10000), procureNow)
	if err != nil {
		t.Fatalf("ValidateLine at valid-from failed: %v", err)
	}
	if atStart.Status != impl.LineStatusCompliant {
		t.Fatalf("verdict at valid-from = %+v, want compliant", atStart)
	}

	atEnd, err := g.ValidateLine(purchaseLine("line-end", "order-1", "item-1", "sup-1", 10000), procureNow.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine at valid-to failed: %v", err)
	}
	if atEnd.Status != impl.LineStatusBlocked || atEnd.Reason != impl.ReasonItemNotEffective {
		t.Fatalf("verdict at valid-to = %+v, want blocked item_not_effective", atEnd)
	}

	atMissing, err := g.ValidateLine(purchaseLine("line-missing", "order-1", "item-404", "sup-1", 10000), procureNow)
	if err != nil {
		t.Fatalf("ValidateLine unknown item failed: %v", err)
	}
	if atMissing.Status != impl.LineStatusBlocked || atMissing.Reason != impl.ReasonItemMissing {
		t.Fatalf("verdict for unknown item = %+v, want blocked item_missing", atMissing)
	}
}

func TestActiveCatalogAndSupplierCompliant(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 12500, procureNow, procureNow.Add(72*time.Hour))

	verdict, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-1", 12500), procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	if verdict.Status != impl.LineStatusCompliant || verdict.Reason != "" {
		t.Fatalf("verdict = %+v, want compliant without reason", verdict)
	}
	if verdict.Snapshot.ItemID != "item-1" || verdict.Snapshot.Revision != 1 || verdict.Snapshot.PriceCents != 12500 || verdict.Snapshot.SupplierID != "sup-1" {
		t.Fatalf("verdict snapshot = %+v, want catalog revision 1 at 12500 from sup-1", verdict.Snapshot)
	}
	if verdict.Snapshot.CapturedAt.IsZero() {
		t.Fatal("verdict snapshot has no capture time")
	}
}

func TestExpiredCatalogItemBlocks(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow.Add(-48*time.Hour), procureNow.Add(-time.Minute))

	verdict, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-1", 10000), procureNow)
	if err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	if verdict.Status != impl.LineStatusBlocked || verdict.Reason != impl.ReasonItemNotEffective {
		t.Fatalf("verdict = %+v, want blocked item_not_effective", verdict)
	}
}

func TestSupplierInactiveBlocksNewLine(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))
	if err := g.SetSupplierActive("sup-1", false); err != nil {
		t.Fatalf("SetSupplierActive failed: %v", err)
	}

	verdict, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-1", 10000), procureNow)
	if err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	if verdict.Status != impl.LineStatusBlocked || verdict.Reason != impl.ReasonSupplierInactive {
		t.Fatalf("verdict = %+v, want blocked supplier_inactive", verdict)
	}
}

func TestSupplierMismatchBlocks(t *testing.T) {
	g := newProcureGuard(t)
	if err := g.RegisterSupplier(impl.Supplier{ID: "sup-2", Name: "Other", Active: true}); err != nil {
		t.Fatalf("RegisterSupplier(sup-2) failed: %v", err)
	}
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))

	verdict, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-2", 10000), procureNow)
	if err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	if verdict.Status != impl.LineStatusBlocked || verdict.Reason != impl.ReasonSupplierMismatch {
		t.Fatalf("verdict = %+v, want blocked supplier_mismatch", verdict)
	}
}

func TestPriceMismatchBlocks(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))

	verdict, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-1", 9900), procureNow)
	if err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	if verdict.Status != impl.LineStatusBlocked || verdict.Reason != impl.ReasonPriceMismatch {
		t.Fatalf("verdict = %+v, want blocked price_mismatch", verdict)
	}
}

func TestHighestEffectiveRevisionWins(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(10*time.Hour))
	registerItem(t, g, "item-1", 2, "sup-1", 12000, procureNow.Add(2*time.Hour), procureNow.Add(10*time.Hour))

	early, err := g.ValidateLine(purchaseLine("line-early", "order-1", "item-1", "sup-1", 10000), procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine before revision 2 failed: %v", err)
	}
	if early.Status != impl.LineStatusCompliant || early.Snapshot.Revision != 1 {
		t.Fatalf("early verdict = %+v, want compliant revision 1", early)
	}

	late, err := g.ValidateLine(purchaseLine("line-late", "order-1", "item-1", "sup-1", 12000), procureNow.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine after revision 2 failed: %v", err)
	}
	if late.Status != impl.LineStatusCompliant || late.Snapshot.Revision != 2 || late.Snapshot.PriceCents != 12000 {
		t.Fatalf("late verdict = %+v, want compliant revision 2 at 12000", late)
	}

	stale, err := g.ValidateLine(purchaseLine("line-stale", "order-1", "item-1", "sup-1", 10000), procureNow.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine stale price failed: %v", err)
	}
	if stale.Status != impl.LineStatusBlocked || stale.Reason != impl.ReasonPriceMismatch {
		t.Fatalf("stale price verdict = %+v, want blocked price_mismatch", stale)
	}
}

func TestRevisePriceAppendsRevision(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))

	revised, err := g.RevisePrice("item-1", 13000, procureNow.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("RevisePrice failed: %v", err)
	}
	if revised.Revision != 2 || revised.PriceCents != 13000 || revised.SupplierID != "sup-1" {
		t.Fatalf("revised item = %+v, want revision 2 at 13000 from sup-1", revised)
	}
	if size := g.CatalogSize(); size != 1 {
		t.Fatalf("CatalogSize after revision = %d, want 1", size)
	}

	stale, err := g.ValidateLine(purchaseLine("line-stale", "order-1", "item-1", "sup-1", 10000), procureNow.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine stale price failed: %v", err)
	}
	if stale.Status != impl.LineStatusBlocked || stale.Reason != impl.ReasonPriceMismatch {
		t.Fatalf("stale price verdict = %+v, want blocked price_mismatch", stale)
	}
	current, err := g.ValidateLine(purchaseLine("line-current", "order-1", "item-1", "sup-1", 13000), procureNow.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine current price failed: %v", err)
	}
	if current.Status != impl.LineStatusCompliant || current.Snapshot.Revision != 2 || current.Snapshot.PriceCents != 13000 {
		t.Fatalf("current price verdict = %+v, want compliant revision 2 at 13000", current)
	}
}

func TestIssueExceptionBindsOrderAndLine(t *testing.T) {
	g := newProcureGuard(t)
	credentialID, err := g.IssueException("order-1", "line-1", procureNow, procureNow.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}
	if credentialID == "" {
		t.Fatal("exception credential identifier is empty")
	}
	credential, ok := g.Credential(credentialID)
	if !ok {
		t.Fatalf("Credential(%s) not found", credentialID)
	}
	if credential.OrderID != "order-1" || credential.LineID != "line-1" {
		t.Fatalf("credential binding = %+v, want order-1/line-1", credential)
	}
	if credential.Status != impl.CredentialStatusIssued {
		t.Fatalf("credential status = %q, want issued", credential.Status)
	}
	if !credential.ExpiresAt.Equal(procureNow.Add(24 * time.Hour)) {
		t.Fatalf("credential expiry = %v, want %v", credential.ExpiresAt, procureNow.Add(24*time.Hour))
	}
}

func TestExceptionUseApprovesOnlyBoundLine(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))

	blockedA, err := g.ValidateLine(purchaseLine("line-a", "order-1", "item-1", "sup-1", 9000), procureNow)
	if err != nil {
		t.Fatalf("ValidateLine(line-a) failed: %v", err)
	}
	if blockedA.Status != impl.LineStatusBlocked {
		t.Fatalf("line-a initial verdict = %+v, want blocked", blockedA)
	}
	credentialID, err := g.IssueException("order-1", "line-a", procureNow, procureNow.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}

	approved, err := g.UseException(credentialID, purchaseLine("line-a", "order-1", "item-1", "sup-1", 9000), procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("UseException failed: %v", err)
	}
	if approved.Status != impl.LineStatusException {
		t.Fatalf("exception verdict = %+v, want exception_approved", approved)
	}

	other, err := g.ValidateLine(purchaseLine("line-b", "order-1", "item-1", "sup-1", 9000), procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine(line-b) failed: %v", err)
	}
	if other.Status != impl.LineStatusBlocked {
		t.Fatalf("line-b verdict = %+v, want still blocked", other)
	}

	credential, ok := g.Credential(credentialID)
	if !ok || credential.Status != impl.CredentialStatusUsed {
		t.Fatalf("credential after use = %+v ok=%v, want used", credential, ok)
	}
}

func TestExceptionCredentialSingleUse(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))
	credentialID, err := g.IssueException("order-1", "line-a", procureNow, procureNow.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}
	line := purchaseLine("line-a", "order-1", "item-1", "sup-1", 9000)
	if _, err := g.UseException(credentialID, line, procureNow.Add(time.Hour)); err != nil {
		t.Fatalf("first UseException failed: %v", err)
	}

	if _, err := g.UseException(credentialID, line, procureNow.Add(2*time.Hour)); !errors.Is(err, impl.ErrCredentialUsed) {
		t.Fatalf("second UseException error = %v, want ErrCredentialUsed", err)
	}
	stored, ok := g.LineResult("line-a")
	if !ok || stored.Status != impl.LineStatusException {
		t.Fatalf("line-a verdict after rejected reuse = %+v ok=%v, want exception_approved", stored, ok)
	}
}

func TestExceptionCredentialCrossLineOrOrderRejected(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))
	credentialID, err := g.IssueException("order-1", "line-a", procureNow, procureNow.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}

	if _, err := g.UseException(credentialID, purchaseLine("line-b", "order-1", "item-1", "sup-1", 9000), procureNow.Add(time.Hour)); !errors.Is(err, impl.ErrCredentialMismatch) {
		t.Fatalf("cross line error = %v, want ErrCredentialMismatch", err)
	}
	if _, err := g.UseException(credentialID, purchaseLine("line-a", "order-2", "item-1", "sup-1", 9000), procureNow.Add(time.Hour)); !errors.Is(err, impl.ErrCredentialMismatch) {
		t.Fatalf("cross order error = %v, want ErrCredentialMismatch", err)
	}
	if _, err := g.UseException("cred-404", purchaseLine("line-a", "order-1", "item-1", "sup-1", 9000), procureNow.Add(time.Hour)); !errors.Is(err, impl.ErrCredentialUnknown) {
		t.Fatalf("unknown credential error = %v, want ErrCredentialUnknown", err)
	}
	credential, ok := g.Credential(credentialID)
	if !ok || credential.Status != impl.CredentialStatusIssued {
		t.Fatalf("credential after rejected uses = %+v ok=%v, want still issued", credential, ok)
	}
}

func TestSnapshotRestoreKeepsCatalogAndCredentials(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))
	if _, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-1", 10000), procureNow.Add(time.Hour)); err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	credentialID, err := g.IssueException("order-1", "line-2", procureNow, procureNow.Add(24*time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}

	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewProcureCatalogGuard()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if size := restored.CatalogSize(); size != 1 {
		t.Fatalf("restored CatalogSize = %d, want 1", size)
	}
	stored, ok := restored.LineResult("line-1")
	if !ok || stored.Status != impl.LineStatusCompliant || stored.Snapshot.PriceCents != 10000 {
		t.Fatalf("restored verdict = %+v ok=%v, want compliant at 10000", stored, ok)
	}
	credential, ok := restored.Credential(credentialID)
	if !ok || credential.Status != impl.CredentialStatusIssued || credential.LineID != "line-2" {
		t.Fatalf("restored credential = %+v ok=%v, want issued for line-2", credential, ok)
	}
	replayed, err := restored.ValidateLine(purchaseLine("line-3", "order-2", "item-1", "sup-1", 10000), procureNow.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine after restore failed: %v", err)
	}
	if replayed.Status != impl.LineStatusCompliant {
		t.Fatalf("verdict after restore = %+v, want compliant", replayed)
	}
}
