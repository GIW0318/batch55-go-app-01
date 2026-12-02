package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-warehouse-10"
)

func whTime(day, hour int) time.Time {
	return time.Date(2026, 5, day, hour, 0, 0, 0, time.UTC)
}

func whContract(t *testing.T, w *impl.WarehouseLossApportionment, carrier string, version, ratio int, deductible, cap int64, effective time.Time) {
	t.Helper()
	err := w.RegisterContractVersion(impl.CarrierContractVersion{
		CarrierID:      carrier,
		Version:        version,
		LiabilityRatio: ratio,
		Deductible:     deductible,
		PayableCap:     cap,
		EffectiveAt:    effective,
	})
	if err != nil {
		t.Fatalf("register contract version: %v", err)
	}
	if err := w.ActivateContract(carrier, version, effective); err != nil {
		t.Fatalf("activate contract version: %v", err)
	}
}

func whItem(t *testing.T, w *impl.WarehouseLossApportionment, id, carrier string, amount int64, lossAt time.Time) impl.LossItem {
	t.Helper()
	item, err := w.RegisterLossItem(impl.LossItem{
		ID:         id,
		CarrierID:  carrier,
		ShipmentID: "ship-" + id,
		LossAt:     lossAt,
		LossAmount: amount,
	})
	if err != nil {
		t.Fatalf("register loss item: %v", err)
	}
	return item
}

func whEvidence(t *testing.T, w *impl.WarehouseLossApportionment, itemID, evidenceID string) {
	t.Helper()
	if _, err := w.SubmitEvidence(itemID, impl.EvidenceItem{ID: evidenceID, Kind: "photo", At: whTime(6, 9)}); err != nil {
		t.Fatalf("submit evidence: %v", err)
	}
	if err := w.AcceptEvidence(itemID, evidenceID); err != nil {
		t.Fatalf("accept evidence: %v", err)
	}
}

func whAssessed(t *testing.T, w *impl.WarehouseLossApportionment, itemID string) impl.ApportionmentDetail {
	t.Helper()
	detail, err := w.AssessItem(itemID)
	if err != nil {
		t.Fatalf("assess item: %v", err)
	}
	return detail
}

func TestContractVersionsApplyByLossTime(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whContract(t, w, "carrier-a", 2, 50, 100, 9000, whTime(10, 0))
	early, err := w.ContractAt("carrier-a", whTime(5, 9))
	if err != nil {
		t.Fatalf("contract at early time: %v", err)
	}
	if early.Version != 1 {
		t.Fatalf("early version = %d, want 1", early.Version)
	}
	late, err := w.ContractAt("carrier-a", whTime(15, 9))
	if err != nil {
		t.Fatalf("contract at late time: %v", err)
	}
	if late.Version != 2 {
		t.Fatalf("late version = %d, want 2", late.Version)
	}
}

func TestRegisterContractRejectsInvalidRatio(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	err := w.RegisterContractVersion(impl.CarrierContractVersion{
		CarrierID:      "carrier-a",
		Version:        1,
		LiabilityRatio: 120,
		PayableCap:     1000,
		EffectiveAt:    whTime(1, 0),
	})
	if !errors.Is(err, impl.ErrInvalidRatio) {
		t.Fatalf("error = %v, want ErrInvalidRatio", err)
	}
}

func TestAssessRejectsItemWithoutAcceptedEvidence(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	if _, err := w.AssessItem("li-1"); !errors.Is(err, impl.ErrNotAssessable) {
		t.Fatalf("assess error = %v, want ErrNotAssessable", err)
	}
}

func TestAssessAppliesRatioAndDeductible(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	detail := whAssessed(t, w, "li-1")
	if detail.Payable != 500 {
		t.Fatalf("payable = %d, want 500", detail.Payable)
	}
	if detail.CarrierShare != 500 {
		t.Fatalf("carrier share = %d, want 500", detail.CarrierShare)
	}
	if detail.OurShare != 500 {
		t.Fatalf("our share = %d, want 500", detail.OurShare)
	}
	if detail.ContractVersion != 1 {
		t.Fatalf("contract version = %d, want 1", detail.ContractVersion)
	}
	if detail.LiabilityRatio != 70 || detail.Deductible != 200 {
		t.Fatalf("detail = %+v, want ratio 70 and deductible 200", detail)
	}
}

func TestAssessCapsPayableAtItemCeiling(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 90, 0, 800, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	detail := whAssessed(t, w, "li-1")
	if detail.Payable != 800 {
		t.Fatalf("payable = %d, want 800", detail.Payable)
	}
	if detail.OurShare != 200 {
		t.Fatalf("our share = %d, want 200", detail.OurShare)
	}
}

func TestDeductibleAppliesPerItemNotPerShipment(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whItem(t, w, "li-2", "carrier-a", 1000, whTime(5, 10))
	whEvidence(t, w, "li-1", "ev-1")
	whEvidence(t, w, "li-2", "ev-2")
	first := whAssessed(t, w, "li-1")
	second := whAssessed(t, w, "li-2")
	if first.Payable != 500 || second.Payable != 500 {
		t.Fatalf("payables = %d,%d, want 500,500", first.Payable, second.Payable)
	}
	if first.Payable+second.Payable != 1000 {
		t.Fatalf("total payable = %d, want 1000", first.Payable+second.Payable)
	}
}

func TestAssessmentSnapshotsVersionAtLossTime(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whContract(t, w, "carrier-a", 2, 50, 100, 9000, whTime(10, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whItem(t, w, "li-2", "carrier-a", 1000, whTime(15, 9))
	whEvidence(t, w, "li-1", "ev-1")
	whEvidence(t, w, "li-2", "ev-2")
	first := whAssessed(t, w, "li-1")
	second := whAssessed(t, w, "li-2")
	if first.ContractVersion != 1 || first.Payable != 500 {
		t.Fatalf("first = version %d payable %d, want 1/500", first.ContractVersion, first.Payable)
	}
	if second.ContractVersion != 2 || second.Payable != 400 {
		t.Fatalf("second = version %d payable %d, want 2/400", second.ContractVersion, second.Payable)
	}
}

func TestAssessWithoutCoveringContractFails(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whItem(t, w, "li-1", "carrier-b", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	if _, err := w.AssessItem("li-1"); !errors.Is(err, impl.ErrNoContractVersion) {
		t.Fatalf("assess error = %v, want ErrNoContractVersion", err)
	}
}

func TestContractChangeDoesNotRepriceAssessedItem(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	whAssessed(t, w, "li-1")
	whContract(t, w, "carrier-a", 2, 50, 100, 9000, whTime(10, 0))
	if _, err := w.AssessItem("li-1"); !errors.Is(err, impl.ErrAlreadyAssessed) {
		t.Fatalf("reassess error = %v, want ErrAlreadyAssessed", err)
	}
	detail, err := w.Apportionment("li-1")
	if err != nil {
		t.Fatalf("apportionment: %v", err)
	}
	if detail.Payable != 500 || detail.ContractVersion != 1 {
		t.Fatalf("detail = payable %d version %d, want 500/1", detail.Payable, detail.ContractVersion)
	}
}

func TestPaymentEntryIsCreatedOnce(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	whAssessed(t, w, "li-1")
	entry, err := w.CreatePaymentEntry("li-1")
	if err != nil {
		t.Fatalf("create payment entry: %v", err)
	}
	if entry.Amount != 500 {
		t.Fatalf("payment amount = %d, want 500", entry.Amount)
	}
	if _, err := w.CreatePaymentEntry("li-1"); !errors.Is(err, impl.ErrEntryExists) {
		t.Fatalf("duplicate payment error = %v, want ErrEntryExists", err)
	}
	if _, ok, err := w.PaymentEntryOf("li-1"); err != nil || !ok {
		t.Fatalf("payment entry ok=%v err=%v, want present", ok, err)
	}
	ledger, err := w.PaymentLedger("carrier-a")
	if err != nil {
		t.Fatalf("payment ledger: %v", err)
	}
	if len(ledger) != 1 {
		t.Fatalf("ledger size = %d, want 1", len(ledger))
	}
}

func TestPairAndPostRequiresBothEntries(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	whAssessed(t, w, "li-1")
	if _, err := w.CreatePaymentEntry("li-1"); err != nil {
		t.Fatalf("create payment entry: %v", err)
	}
	if _, err := w.PairAndPost("li-1"); !errors.Is(err, impl.ErrEntriesMissing) {
		t.Fatalf("pair error = %v, want ErrEntriesMissing", err)
	}
}

func TestPairAndPostWritesOffInventoryOnce(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	whAssessed(t, w, "li-1")
	if _, err := w.CreatePaymentEntry("li-1"); err != nil {
		t.Fatalf("create payment entry: %v", err)
	}
	writeOff, err := w.CreateWriteOffEntry("li-1")
	if err != nil {
		t.Fatalf("create write-off entry: %v", err)
	}
	if writeOff.Amount != 500 {
		t.Fatalf("write-off amount = %d, want 500", writeOff.Amount)
	}
	pair, err := w.PairAndPost("li-1")
	if err != nil {
		t.Fatalf("pair and post: %v", err)
	}
	if pair.Status != impl.PairStatusPosted {
		t.Fatalf("pair status = %q, want %q", pair.Status, impl.PairStatusPosted)
	}
	written, err := w.InventoryWrittenOff("li-1")
	if err != nil {
		t.Fatalf("inventory written off: %v", err)
	}
	if written != 500 {
		t.Fatalf("written off = %d, want 500", written)
	}
	if _, err := w.PairAndPost("li-1"); !errors.Is(err, impl.ErrAlreadySettled) {
		t.Fatalf("second pair error = %v, want ErrAlreadySettled", err)
	}
	writtenAgain, err := w.InventoryWrittenOff("li-1")
	if err != nil {
		t.Fatalf("inventory written off again: %v", err)
	}
	if writtenAgain != 500 {
		t.Fatalf("written off after retry = %d, want 500", writtenAgain)
	}
	payment, ok, err := w.PaymentEntryOf("li-1")
	if err != nil || !ok {
		t.Fatalf("payment entry ok=%v err=%v, want present", ok, err)
	}
	if payment.Status != impl.EntryStatusPosted {
		t.Fatalf("payment status = %q, want posted", payment.Status)
	}
}

func TestReturnedEvidenceBlocksAssessmentUntilResubmitted(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	if _, err := w.SubmitEvidence("li-1", impl.EvidenceItem{ID: "ev-1", Kind: "photo", At: whTime(6, 9)}); err != nil {
		t.Fatalf("submit evidence: %v", err)
	}
	if err := w.ReturnEvidence("li-1", "ev-1"); err != nil {
		t.Fatalf("return evidence: %v", err)
	}
	status, err := w.ItemStatus("li-1")
	if err != nil {
		t.Fatalf("item status: %v", err)
	}
	if status != impl.ItemStatusEvidenceReturned {
		t.Fatalf("status = %q, want %q", status, impl.ItemStatusEvidenceReturned)
	}
	if _, err := w.AssessItem("li-1"); !errors.Is(err, impl.ErrNotAssessable) {
		t.Fatalf("assess after return error = %v, want ErrNotAssessable", err)
	}
	whEvidence(t, w, "li-1", "ev-2")
	detail := whAssessed(t, w, "li-1")
	if detail.Payable != 500 {
		t.Fatalf("payable = %d, want 500", detail.Payable)
	}
}

func TestReturnedEvidenceDoesNotChangeAssessedItem(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	whAssessed(t, w, "li-1")
	if err := w.ReturnEvidence("li-1", "ev-1"); !errors.Is(err, impl.ErrItemLocked) {
		t.Fatalf("return after assessment error = %v, want ErrItemLocked", err)
	}
	detail, err := w.Apportionment("li-1")
	if err != nil {
		t.Fatalf("apportionment: %v", err)
	}
	if detail.Payable != 500 {
		t.Fatalf("payable = %d, want unchanged 500", detail.Payable)
	}
}

func TestPaymentLedgerFiltersByCarrier(t *testing.T) {
	w := impl.NewWarehouseLossApportionment()
	whContract(t, w, "carrier-a", 1, 70, 200, 10000, whTime(1, 0))
	whContract(t, w, "carrier-b", 1, 50, 100, 10000, whTime(1, 0))
	whItem(t, w, "li-1", "carrier-a", 1000, whTime(5, 9))
	whItem(t, w, "li-2", "carrier-b", 1000, whTime(5, 9))
	whEvidence(t, w, "li-1", "ev-1")
	whEvidence(t, w, "li-2", "ev-2")
	whAssessed(t, w, "li-1")
	whAssessed(t, w, "li-2")
	if _, err := w.CreatePaymentEntry("li-1"); err != nil {
		t.Fatalf("create carrier-a payment: %v", err)
	}
	if _, err := w.CreatePaymentEntry("li-2"); err != nil {
		t.Fatalf("create carrier-b payment: %v", err)
	}
	ledgerA, err := w.PaymentLedger("carrier-a")
	if err != nil {
		t.Fatalf("ledger carrier-a: %v", err)
	}
	if len(ledgerA) != 1 || ledgerA[0].CarrierID != "carrier-a" || ledgerA[0].Amount != 500 {
		t.Fatalf("ledger carrier-a = %+v, want one 500 entry", ledgerA)
	}
	ledgerB, err := w.PaymentLedger("carrier-b")
	if err != nil {
		t.Fatalf("ledger carrier-b: %v", err)
	}
	if len(ledgerB) != 1 || ledgerB[0].CarrierID != "carrier-b" || ledgerB[0].Amount != 400 {
		t.Fatalf("ledger carrier-b = %+v, want one 400 entry", ledgerB)
	}
}
