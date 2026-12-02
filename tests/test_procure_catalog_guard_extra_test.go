package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-07"
)

func TestLineVerdictIsFrozenAcrossCatalogAndSupplierChanges(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(5*time.Hour))

	original := purchaseLine("line-frozen", "order-1", "item-1", "sup-1", 10000)
	first, err := g.ValidateLine(original, procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("first ValidateLine failed: %v", err)
	}
	if first.Status != impl.LineStatusCompliant || first.Snapshot.Revision != 1 {
		t.Fatalf("first verdict = %+v, want compliant revision 1", first)
	}

	if _, err := g.RevisePrice("item-1", 12000, procureNow.Add(2*time.Hour)); err != nil {
		t.Fatalf("RevisePrice failed: %v", err)
	}
	if err := g.SetSupplierActive("sup-1", false); err != nil {
		t.Fatalf("SetSupplierActive failed: %v", err)
	}

	replayed, err := g.ValidateLine(original, procureNow.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("replayed ValidateLine failed: %v", err)
	}
	if replayed.Status != impl.LineStatusCompliant || replayed.Snapshot.Revision != 1 || replayed.Snapshot.PriceCents != 10000 {
		t.Fatalf("replayed verdict = %+v, want frozen compliant revision 1 at 10000", replayed)
	}
	if !replayed.Snapshot.CapturedAt.Equal(first.Snapshot.CapturedAt) {
		t.Fatalf("capture time moved from %v to %v", first.Snapshot.CapturedAt, replayed.Snapshot.CapturedAt)
	}

	newLine, err := g.ValidateLine(purchaseLine("line-new", "order-2", "item-1", "sup-1", 12000), procureNow.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("new line ValidateLine failed: %v", err)
	}
	if newLine.Status != impl.LineStatusBlocked || newLine.Reason != impl.ReasonSupplierInactive {
		t.Fatalf("new line verdict = %+v, want blocked supplier_inactive", newLine)
	}
}

func TestHigherRevisionExpiryDoesNotFallBackToOldPrice(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(10*time.Hour))
	registerItem(t, g, "item-1", 2, "sup-1", 12000, procureNow.Add(2*time.Hour), procureNow.Add(4*time.Hour))

	verdict, err := g.ValidateLine(purchaseLine("line-after-rev2", "order-1", "item-1", "sup-1", 10000), procureNow.Add(5*time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	if verdict.Status != impl.LineStatusBlocked || verdict.Reason != impl.ReasonItemNotEffective {
		t.Fatalf("verdict = %+v, want blocked item_not_effective", verdict)
	}
}

func TestExceptionLifecycleRejectsActiveDuplicateExpiryAndReuse(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))
	line := purchaseLine("line-a", "order-1", "item-1", "sup-1", 9000)
	if verdict, err := g.ValidateLine(line, procureNow); err != nil || verdict.Status != impl.LineStatusBlocked {
		t.Fatalf("initial verdict = %+v err=%v, want blocked", verdict, err)
	}

	credentialID, err := g.IssueException("order-1", "line-a", procureNow, procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}
	if _, err := g.IssueException("order-1", "line-a", procureNow, procureNow.Add(time.Hour)); !errors.Is(err, impl.ErrCredentialActive) {
		t.Fatalf("duplicate issue error = %v, want ErrCredentialActive", err)
	}
	if _, err := g.UseException(credentialID, line, procureNow.Add(time.Hour)); !errors.Is(err, impl.ErrCredentialExpired) {
		t.Fatalf("expiry-boundary use error = %v, want ErrCredentialExpired", err)
	}
	if stored, ok := g.LineResult("line-a"); !ok || stored.Status != impl.LineStatusBlocked {
		t.Fatalf("expired credential changed verdict = %+v ok=%v", stored, ok)
	}

	if err := g.CloseException(credentialID); err != nil {
		t.Fatalf("CloseException failed: %v", err)
	}
	if err := g.CloseException(credentialID); !errors.Is(err, impl.ErrCredentialClosed) {
		t.Fatalf("second close error = %v, want ErrCredentialClosed", err)
	}
	if _, err := g.UseException(credentialID, line, procureNow.Add(2*time.Hour)); !errors.Is(err, impl.ErrCredentialClosed) {
		t.Fatalf("closed credential error = %v, want ErrCredentialClosed", err)
	}

	nextID, err := g.IssueException("order-1", "line-a", procureNow.Add(2*time.Hour), procureNow.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("issue after close failed: %v", err)
	}
	approved, err := g.UseException(nextID, line, procureNow.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("UseException after reissue failed: %v", err)
	}
	if approved.Status != impl.LineStatusException {
		t.Fatalf("approved verdict = %+v, want exception_approved", approved)
	}
}

func TestRestoreRejectsMalformedSnapshotWithoutChangingState(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))
	if _, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-1", 10000), procureNow); err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}

	for _, payload := range [][]byte{nil, []byte("not json"), []byte(`{"version":1,"items":[{"item_id":"item-1","revision":0}]}`)} {
		if err := g.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
	if g.CatalogSize() != 1 {
		t.Fatalf("CatalogSize after failed restore = %d, want 1", g.CatalogSize())
	}
	if verdict, ok := g.LineResult("line-1"); !ok || verdict.Status != impl.LineStatusCompliant {
		t.Fatalf("verdict after failed restore = %+v ok=%v", verdict, ok)
	}
}

func TestPriceAndApprovalLedgersAreSeparateAndTraceable(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))
	if _, err := g.ValidateLine(purchaseLine("line-1", "order-1", "item-1", "sup-1", 9000), procureNow); err != nil {
		t.Fatalf("ValidateLine failed: %v", err)
	}
	if _, err := g.RevisePrice("item-1", 12000, procureNow.Add(time.Hour)); err != nil {
		t.Fatalf("RevisePrice failed: %v", err)
	}
	credentialID, err := g.IssueException("order-1", "line-1", procureNow.Add(2*time.Hour), procureNow.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}
	if _, err := g.UseException(credentialID, purchaseLine("line-1", "order-1", "item-1", "sup-1", 9000), procureNow.Add(3*time.Hour)); err != nil {
		t.Fatalf("UseException failed: %v", err)
	}

	prices := g.PriceHistory("item-1")
	if len(prices) != 2 || prices[0].Revision != 1 || prices[1].Revision != 2 || prices[1].PriceCents != 12000 || !prices[1].EffectiveAt.Equal(procureNow.Add(time.Hour)) {
		t.Fatalf("price history = %+v, want revisions 1/2", prices)
	}
	approvals := g.ApprovalHistory("line-1")
	if len(approvals) != 2 || approvals[0].Status != impl.LineStatusBlocked || approvals[1].Status != impl.LineStatusException || approvals[1].CredentialID != credentialID {
		t.Fatalf("approval history = %+v, want blocked then exception", approvals)
	}
	if !approvals[0].SubmittedAt.Equal(procureNow) || !approvals[1].ProcessedAt.Equal(procureNow.Add(3*time.Hour)) {
		t.Fatalf("approval timestamps = %+v", approvals)
	}
	uses := g.ExceptionUsageList()
	if len(uses) != 1 || uses[0].CredentialID != credentialID || !uses[0].UsedAt.Equal(procureNow.Add(3*time.Hour)) {
		t.Fatalf("exception usage list = %+v", uses)
	}
}

func TestConcurrentValidationIsAtomic(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-1", 1, "sup-1", 10000, procureNow, procureNow.Add(48*time.Hour))

	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			lineID := "line-" + time.Duration(i).String()
			if _, err := g.ValidateLine(purchaseLine(lineID, "order-1", "item-1", "sup-1", 10000), procureNow); err != nil {
				t.Errorf("ValidateLine(%s) failed: %v", lineID, err)
			}
			if _, err := g.RevisePrice("item-1", int64(10000+i), procureNow.Add(time.Hour)); err != nil && !errors.Is(err, impl.ErrInvalidWindow) {
				t.Errorf("RevisePrice failed: %v", err)
			}
		}(i)
	}
	wg.Wait()

	if size := g.CatalogSize(); size != 1 {
		t.Fatalf("CatalogSize = %d, want 1", size)
	}
}

func TestSplitLineAllocatesQuantityAndAmountPerCatalogItem(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-a", 1, "sup-1", 100, procureNow, procureNow.Add(48*time.Hour))
	registerItem(t, g, "item-b", 1, "sup-1", 200, procureNow, procureNow.Add(48*time.Hour))

	line := impl.PurchaseLine{
		LineID:     "line-split",
		OrderID:    "order-1",
		SupplierID: "sup-1",
		Quantity:   5,
		Splits: []impl.PurchaseLineSplit{
			{ItemID: "item-a", Quantity: 2, UnitPriceCents: 100},
			{ItemID: "item-b", Quantity: 3, UnitPriceCents: 200},
		},
	}
	verdict, err := g.ValidateLine(line, procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("ValidateLine(split) failed: %v", err)
	}
	if verdict.Status != impl.LineStatusCompliant || verdict.TotalQuantity != 5 || verdict.TotalAmountCents != 800 {
		t.Fatalf("split verdict = %+v, want compliant qty 5 amount 800", verdict)
	}
	if len(verdict.SplitVerdicts) != 2 {
		t.Fatalf("split verdict count = %d, want 2", len(verdict.SplitVerdicts))
	}
	for _, split := range verdict.SplitVerdicts {
		if split.Status != impl.LineStatusCompliant || split.Snapshot.CapturedAt.IsZero() {
			t.Fatalf("split result = %+v, want compliant with snapshot", split)
		}
	}
	if verdict.SplitVerdicts[0].AmountCents != 200 || verdict.SplitVerdicts[1].AmountCents != 600 {
		t.Fatalf("split amounts = %d/%d, want 200/600", verdict.SplitVerdicts[0].AmountCents, verdict.SplitVerdicts[1].AmountCents)
	}

	bad := line
	bad.LineID = "line-split-bad-quantity"
	bad.Quantity = 4
	if _, err := g.ValidateLine(bad, procureNow.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("split quantity mismatch error = %v, want ErrInvalidLine", err)
	}
}

func TestSnapshotRestoreKeepsUsedCredentialAndSplitVerdict(t *testing.T) {
	g := newProcureGuard(t)
	registerItem(t, g, "item-a", 1, "sup-1", 100, procureNow, procureNow.Add(48*time.Hour))
	registerItem(t, g, "item-b", 1, "sup-1", 200, procureNow, procureNow.Add(48*time.Hour))
	line := impl.PurchaseLine{
		LineID:     "line-split",
		OrderID:    "order-1",
		SupplierID: "sup-1",
		Quantity:   2,
		Splits: []impl.PurchaseLineSplit{
			{ItemID: "item-a", Quantity: 1, UnitPriceCents: 100},
			{ItemID: "item-b", Quantity: 1, UnitPriceCents: 200},
		},
	}
	if _, err := g.ValidateLine(line, procureNow); err != nil {
		t.Fatalf("ValidateLine(split) failed: %v", err)
	}
	credentialID, err := g.IssueException("order-1", "line-split", procureNow, procureNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("IssueException failed: %v", err)
	}
	approved, err := g.UseException(credentialID, line, procureNow.Add(time.Minute))
	if err != nil {
		t.Fatalf("UseException failed: %v", err)
	}
	if approved.Status != impl.LineStatusException || approved.TotalAmountCents != 300 || len(approved.SplitVerdicts) != 2 {
		t.Fatalf("exception split verdict = %+v", approved)
	}

	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewProcureCatalogGuard()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stored, ok := restored.LineResult("line-split")
	if !ok || stored.Status != impl.LineStatusException || stored.TotalAmountCents != 300 || len(stored.SplitVerdicts) != 2 {
		t.Fatalf("restored split verdict = %+v ok=%v", stored, ok)
	}
	credential, ok := restored.Credential(credentialID)
	if !ok || credential.Status != impl.CredentialStatusUsed || !credential.UsedAt.Equal(procureNow.Add(time.Minute)) {
		t.Fatalf("restored credential = %+v ok=%v", credential, ok)
	}
	if uses := restored.ExceptionUsageList(); len(uses) != 1 || uses[0].CredentialID != credentialID {
		t.Fatalf("restored exception usage = %+v", uses)
	}
}
