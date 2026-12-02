package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-procure-03"
)

func poLines() []impl.POLine {
	return []impl.POLine{
		{LineID: "L1", SKU: "SKU-1", Quantity: 10, UnitPriceCents: 1_000_000},
		{LineID: "L2", SKU: "SKU-2", Quantity: 5, UnitPriceCents: 1_000_000},
		{LineID: "L3", SKU: "SKU-3", Quantity: 2, UnitPriceCents: 2_000_000, ReceivedQty: 1},
	}
}

func mustPO(t *testing.T, svc *impl.ProcurePoChangeOrder, poID string) *impl.PurchaseOrder {
	t.Helper()
	po, err := svc.CreatePurchaseOrder(poID, poLines(), 2)
	if err != nil {
		t.Fatalf("CreatePurchaseOrder(%q): %v", poID, err)
	}
	if po == nil {
		t.Fatalf("CreatePurchaseOrder(%q) returned nil", poID)
	}
	return po
}

func mustIssuedPO(t *testing.T, svc *impl.ProcurePoChangeOrder, poID string) *impl.PurchaseOrder {
	t.Helper()
	mustPO(t, svc, poID)
	po, err := svc.IssuePurchaseOrder(poID)
	if err != nil {
		t.Fatalf("IssuePurchaseOrder(%q): %v", poID, err)
	}
	return po
}

func mustChange(t *testing.T, svc *impl.ProcurePoChangeOrder, changeID, poID string) *impl.ChangeOrder {
	t.Helper()
	mustIssuedPO(t, svc, poID)
	co, err := svc.OpenChangeOrder(changeID, poID)
	if err != nil {
		t.Fatalf("OpenChangeOrder(%q,%q): %v", changeID, poID, err)
	}
	if co == nil {
		t.Fatalf("OpenChangeOrder(%q,%q) returned nil", changeID, poID)
	}
	return co
}

func findLine(t *testing.T, po *impl.PurchaseOrder, lineID string) impl.POLine {
	t.Helper()
	for _, line := range po.Lines {
		if line.LineID == lineID {
			return line
		}
	}
	t.Fatalf("line %q not found in %+v", lineID, po.Lines)
	return impl.POLine{}
}

func TestCreatePurchaseOrderLocksReceivedLines(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	po := mustPO(t, svc, "PO-1")
	if po.Status != "draft" || po.Version != 1 {
		t.Fatalf("new PO should be draft version 1, got %+v", po)
	}
	if po.TotalCents != 19_000_000 {
		t.Fatalf("unexpected total, got %d", po.TotalCents)
	}
	if po.ApprovedLayers != 2 {
		t.Fatalf("approved layers should be preserved as 2, got %d", po.ApprovedLayers)
	}
	if findLine(t, po, "L1").Locked {
		t.Fatalf("line without receipts must stay unlocked")
	}
	if !findLine(t, po, "L3").Locked {
		t.Fatalf("line with received quantity must be locked")
	}
}

func TestIssuePurchaseOrderMarksIssued(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	po := mustIssuedPO(t, svc, "PO-1")
	if po.Status != "issued" {
		t.Fatalf("issued PO should have status issued, got %q", po.Status)
	}
	if _, err := svc.IssuePurchaseOrder("missing"); !errors.Is(err, impl.ErrPONotFound) {
		t.Fatalf("issuing unknown PO: want ErrPONotFound, got %v", err)
	}
}

func TestOpenChangeOrderRequiresIssuedPurchaseOrder(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustPO(t, svc, "PO-1")
	_, err := svc.OpenChangeOrder("C1", "PO-1")
	if !errors.Is(err, impl.ErrPONotIssued) {
		t.Fatalf("change order on draft PO: want ErrPONotIssued, got %v", err)
	}
}

func TestOpenChangeOrderRejectsSecondOpenChange(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustIssuedPO(t, svc, "PO-1")
	if _, err := svc.OpenChangeOrder("C1", "PO-1"); err != nil {
		t.Fatalf("first OpenChangeOrder: %v", err)
	}
	_, err := svc.OpenChangeOrder("C2", "PO-1")
	if !errors.Is(err, impl.ErrChangeOpen) {
		t.Fatalf("second open change: want ErrChangeOpen, got %v", err)
	}
}

func TestDeclareLineChangeRejectsLockedLine(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	err := svc.DeclareLineChange("C1", "L3", 3, 2_100_000)
	if !errors.Is(err, impl.ErrLineLocked) {
		t.Fatalf("changing a received line: want ErrLineLocked, got %v", err)
	}
}

func TestComputeNetIncreaseCountsUnlockedLines(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 18, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange: %v", err)
	}
	if err := svc.DeclareLineChange("C1", "L2", 4, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange on L2: %v", err)
	}
	net, err := svc.ComputeNetIncrease("C1")
	if err != nil {
		t.Fatalf("ComputeNetIncrease: %v", err)
	}
	if net != 7_000_000 {
		t.Fatalf("net increase should be 7,000,000 cents, got %d", net)
	}
}

func TestSubmitChangeRequiresAtLeastOneChange(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	_, err := svc.SubmitChange("C1")
	if !errors.Is(err, impl.ErrNoChanges) {
		t.Fatalf("submit empty change: want ErrNoChanges, got %v", err)
	}
}

func TestSubmitChangeAddsLayersForEightyThousandYuan(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 18, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange: %v", err)
	}
	co, err := svc.SubmitChange("C1")
	if err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	if co.Status != "pending_approval" {
		t.Fatalf("submitted change should wait for approval, got %q", co.Status)
	}
	if co.NetIncreaseCents != 8_000_000 || co.AddedLayers != 2 {
		t.Fatalf("80,000 yuan increase should add 2 layers, got net=%d layers=%d", co.NetIncreaseCents, co.AddedLayers)
	}
	approved, err := svc.ApproveChange("C1")
	if err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	if approved.Status != "pending_ack" {
		t.Fatalf("approved change should wait for supplier receipt, got %q", approved.Status)
	}
}

func TestEffectiveVersionStaysOldBeforeAck(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 18, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange: %v", err)
	}
	if _, err := svc.SubmitChange("C1"); err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	if _, err := svc.ApproveChange("C1"); err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	eff, err := svc.EffectiveVersion("PO-1")
	if err != nil {
		t.Fatalf("EffectiveVersion: %v", err)
	}
	if eff.Version != 1 || findLine(t, eff, "L1").Quantity != 10 {
		t.Fatalf("before supplier ack the old version must stay effective, got %+v", eff)
	}
	if eff.ApprovedLayers != 2 {
		t.Fatalf("approved layers must not move before ack, got %d", eff.ApprovedLayers)
	}
}

func TestAcknowledgeSwitchesVersionAndIsIdempotent(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 18, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange: %v", err)
	}
	if _, err := svc.SubmitChange("C1"); err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	if _, err := svc.ApproveChange("C1"); err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	co, err := svc.AcknowledgeChange("C1")
	if err != nil {
		t.Fatalf("AcknowledgeChange: %v", err)
	}
	if co.Status != "effective" {
		t.Fatalf("acknowledged change should be effective, got %q", co.Status)
	}
	eff, err := svc.EffectiveVersion("PO-1")
	if err != nil {
		t.Fatalf("EffectiveVersion: %v", err)
	}
	if eff.Version != 2 || findLine(t, eff, "L1").Quantity != 18 {
		t.Fatalf("ack should switch to version 2 with L1 quantity 18, got %+v", eff)
	}
	if eff.ApprovedLayers != 4 {
		t.Fatalf("existing 2 approved layers plus 2 new layers should make 4, got %d", eff.ApprovedLayers)
	}
	if _, err := svc.AcknowledgeChange("C1"); err != nil {
		t.Fatalf("repeated AcknowledgeChange should be idempotent: %v", err)
	}
	versions, err := svc.Versions("PO-1")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(versions) != 2 || versions[0].Version != 1 || versions[1].Version != 2 {
		t.Fatalf("expected versions [1 2], got %+v", versions)
	}
	if findLine(t, &versions[0], "L1").Quantity != 10 {
		t.Fatalf("old version must remain unchanged, got %+v", versions[0])
	}
}

func TestPriceDropDoesNotReduceApprovedLayers(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 10, 1_200_000); err != nil {
		t.Fatalf("DeclareLineChange L1: %v", err)
	}
	if err := svc.DeclareLineChange("C1", "L2", 5, 800_000); err != nil {
		t.Fatalf("DeclareLineChange L2: %v", err)
	}
	co, err := svc.SubmitChange("C1")
	if err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	if co.NetIncreaseCents != 1_000_000 || co.AddedLayers != 1 {
		t.Fatalf("net 10,000 yuan should add one layer, got net=%d layers=%d", co.NetIncreaseCents, co.AddedLayers)
	}
	if _, err := svc.ApproveChange("C1"); err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	if _, err := svc.AcknowledgeChange("C1"); err != nil {
		t.Fatalf("AcknowledgeChange: %v", err)
	}
	eff, err := svc.EffectiveVersion("PO-1")
	if err != nil {
		t.Fatalf("EffectiveVersion: %v", err)
	}
	if eff.ApprovedLayers != 3 {
		t.Fatalf("approved layers should rise from 2 to 3, got %d", eff.ApprovedLayers)
	}
	if findLine(t, eff, "L2").UnitPriceCents != 800_000 {
		t.Fatalf("price drop should be applied to the new version, got %+v", eff.Lines)
	}
}

func TestAddReplacementLineInsteadOfChangingLockedLine(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.AddReplacementLine("C1", "L3", "L4", "SKU-4", 1, 3_000_000); err != nil {
		t.Fatalf("AddReplacementLine: %v", err)
	}
	if _, err := svc.SubmitChange("C1"); err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	if _, err := svc.ApproveChange("C1"); err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	if _, err := svc.AcknowledgeChange("C1"); err != nil {
		t.Fatalf("AcknowledgeChange: %v", err)
	}
	eff, err := svc.EffectiveVersion("PO-1")
	if err != nil {
		t.Fatalf("EffectiveVersion: %v", err)
	}
	old := findLine(t, eff, "L3")
	if old.Quantity != 2 || old.UnitPriceCents != 2_000_000 || old.ReceivedQty != 1 {
		t.Fatalf("received line must stay untouched, got %+v", old)
	}
	added := findLine(t, eff, "L4")
	if added.Quantity != 1 || added.UnitPriceCents != 3_000_000 {
		t.Fatalf("replacement line should be added, got %+v", added)
	}
}

func TestWithdrawBeforeAckCreatesNoVersion(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 18, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange: %v", err)
	}
	if _, err := svc.SubmitChange("C1"); err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	co, err := svc.WithdrawChange("C1")
	if err != nil {
		t.Fatalf("WithdrawChange: %v", err)
	}
	if co.Status != "withdrawn" {
		t.Fatalf("withdrawn change should be withdrawn, got %q", co.Status)
	}
	eff, err := svc.EffectiveVersion("PO-1")
	if err != nil {
		t.Fatalf("EffectiveVersion: %v", err)
	}
	if eff.Version != 1 || findLine(t, eff, "L1").Quantity != 10 {
		t.Fatalf("withdraw must not create a new version, got %+v", eff)
	}
	versions, err := svc.Versions("PO-1")
	if err != nil {
		t.Fatalf("Versions: %v", err)
	}
	if len(versions) != 1 {
		t.Fatalf("withdraw must not append a version, got %d", len(versions))
	}
}

func TestWithdrawAfterEffectiveIsRejected(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 18, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange: %v", err)
	}
	if _, err := svc.SubmitChange("C1"); err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	if _, err := svc.ApproveChange("C1"); err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	if _, err := svc.AcknowledgeChange("C1"); err != nil {
		t.Fatalf("AcknowledgeChange: %v", err)
	}
	_, err := svc.WithdrawChange("C1")
	if !errors.Is(err, impl.ErrChangeEffective) {
		t.Fatalf("withdraw after ack: want ErrChangeEffective, got %v", err)
	}
}

func TestSnapshotRestoreKeepsEffectiveVersion(t *testing.T) {
	svc := impl.NewProcurePoChangeOrder()
	mustChange(t, svc, "C1", "PO-1")
	if err := svc.DeclareLineChange("C1", "L1", 18, 1_000_000); err != nil {
		t.Fatalf("DeclareLineChange: %v", err)
	}
	if _, err := svc.SubmitChange("C1"); err != nil {
		t.Fatalf("SubmitChange: %v", err)
	}
	if _, err := svc.ApproveChange("C1"); err != nil {
		t.Fatalf("ApproveChange: %v", err)
	}
	if _, err := svc.AcknowledgeChange("C1"); err != nil {
		t.Fatalf("AcknowledgeChange: %v", err)
	}
	data, err := svc.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot: %v", err)
	}
	restored := impl.NewProcurePoChangeOrder()
	if err := restored.RestoreSnapshot(data); err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	eff, err := restored.EffectiveVersion("PO-1")
	if err != nil {
		t.Fatalf("EffectiveVersion after restore: %v", err)
	}
	if eff.Version != 2 || findLine(t, eff, "L1").Quantity != 18 || eff.ApprovedLayers != 4 {
		t.Fatalf("restored effective version mismatch: %+v", eff)
	}
	co, err := restored.Change("C1")
	if err != nil {
		t.Fatalf("Change after restore: %v", err)
	}
	if co.Status != "effective" {
		t.Fatalf("restored change status should be effective, got %q", co.Status)
	}
	versions, err := restored.Versions("PO-1")
	if err != nil {
		t.Fatalf("Versions after restore: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("restored version chain should have two entries, got %d", len(versions))
	}
}
