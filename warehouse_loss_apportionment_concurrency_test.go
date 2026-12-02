package task

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestContractAtKeepsHistoricalSnapshotAfterReplacement(t *testing.T) {
	w := NewWarehouseLossApportionment()
	for _, contract := range []CarrierContractVersion{
		{
			CarrierID:      "carrier-a",
			Version:        1,
			LiabilityRatio: 70,
			Deductible:     200,
			PayableCap:     10000,
			EffectiveAt:    time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			CarrierID:      "carrier-a",
			Version:        2,
			LiabilityRatio: 50,
			Deductible:     100,
			PayableCap:     9000,
			EffectiveAt:    time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC),
		},
	} {
		if err := w.RegisterContractVersion(contract); err != nil {
			t.Fatalf("register contract v%d: %v", contract.Version, err)
		}
		if err := w.ActivateContract(contract.CarrierID, contract.Version, contract.EffectiveAt); err != nil {
			t.Fatalf("activate contract v%d: %v", contract.Version, err)
		}
	}

	historical, err := w.ContractAt("carrier-a", time.Date(2026, 5, 5, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("contract at historical time: %v", err)
	}
	if historical.Version != 1 || historical.LiabilityRatio != 70 || historical.Deductible != 200 {
		t.Fatalf("historical contract = %+v, want version 1 terms", historical)
	}
}

func TestConcurrentAssessmentAndSettlementProducesSingleSet(t *testing.T) {
	w := NewWarehouseLossApportionment()
	effectiveAt := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	if err := w.RegisterContractVersion(CarrierContractVersion{
		CarrierID:      "carrier-a",
		Version:        1,
		LiabilityRatio: 70,
		Deductible:     200,
		PayableCap:     10000,
		EffectiveAt:    effectiveAt,
	}); err != nil {
		t.Fatalf("register contract: %v", err)
	}
	if err := w.ActivateContract("carrier-a", 1, effectiveAt); err != nil {
		t.Fatalf("activate contract: %v", err)
	}
	if _, err := w.RegisterLossItem(LossItem{
		ID:         "li-1",
		CarrierID:  "carrier-a",
		ShipmentID: "ship-1",
		LossAt:     time.Date(2026, 5, 5, 9, 0, 0, 0, time.UTC),
		LossAmount: 1000,
	}); err != nil {
		t.Fatalf("register item: %v", err)
	}
	if _, err := w.SubmitEvidence("li-1", EvidenceItem{ID: "ev-1", Kind: "photo"}); err != nil {
		t.Fatalf("submit evidence: %v", err)
	}
	if err := w.AcceptEvidence("li-1", "ev-1"); err != nil {
		t.Fatalf("accept evidence: %v", err)
	}

	const workers = 32
	var assessments atomic.Int32
	var assessmentErrors atomic.Int32
	runConcurrent(workers, func() {
		if _, err := w.AssessItem("li-1"); err == nil {
			assessments.Add(1)
		} else if !errors.Is(err, ErrAlreadyAssessed) {
			assessmentErrors.Add(1)
		}
	})
	if assessments.Load() != 1 || assessmentErrors.Load() != 0 {
		t.Fatalf("assessments=%d unexpectedErrors=%d, want 1/0", assessments.Load(), assessmentErrors.Load())
	}

	var payments atomic.Int32
	var paymentErrors atomic.Int32
	runConcurrent(workers, func() {
		if _, err := w.CreatePaymentEntry("li-1"); err == nil {
			payments.Add(1)
		} else if !errors.Is(err, ErrEntryExists) {
			paymentErrors.Add(1)
		}
	})
	if payments.Load() != 1 || paymentErrors.Load() != 0 {
		t.Fatalf("payments=%d unexpectedErrors=%d, want 1/0", payments.Load(), paymentErrors.Load())
	}

	var writeOffs atomic.Int32
	var writeOffErrors atomic.Int32
	runConcurrent(workers, func() {
		if _, err := w.CreateWriteOffEntry("li-1"); err == nil {
			writeOffs.Add(1)
		} else if !errors.Is(err, ErrEntryExists) {
			writeOffErrors.Add(1)
		}
	})
	if writeOffs.Load() != 1 || writeOffErrors.Load() != 0 {
		t.Fatalf("writeOffs=%d unexpectedErrors=%d, want 1/0", writeOffs.Load(), writeOffErrors.Load())
	}

	var posts atomic.Int32
	var postErrors atomic.Int32
	runConcurrent(workers, func() {
		if pair, err := w.PairAndPost("li-1"); err == nil {
			if pair.Status != PairStatusPosted {
				postErrors.Add(1)
				return
			}
			posts.Add(1)
		} else if !errors.Is(err, ErrAlreadySettled) {
			postErrors.Add(1)
		}
	})
	if posts.Load() != 1 || postErrors.Load() != 0 {
		t.Fatalf("posts=%d unexpectedErrors=%d, want 1/0", posts.Load(), postErrors.Load())
	}

	detail, err := w.Apportionment("li-1")
	if err != nil {
		t.Fatalf("apportionment: %v", err)
	}
	written, err := w.InventoryWrittenOff("li-1")
	if err != nil {
		t.Fatalf("inventory written off: %v", err)
	}
	if written != detail.OurShare {
		t.Fatalf("written off=%d, want one item share %d", written, detail.OurShare)
	}

	payment, ok, err := w.PaymentEntryOf("li-1")
	if err != nil || !ok || payment.Status != EntryStatusPosted {
		t.Fatalf("payment entry=%+v present=%v err=%v, want one posted entry", payment, ok, err)
	}
	ledger, err := w.PaymentLedger("carrier-a")
	if err != nil {
		t.Fatalf("payment ledger: %v", err)
	}
	if len(ledger) != 1 || ledger[0].Amount != detail.Payable {
		t.Fatalf("ledger=%+v, want one payable %d", ledger, detail.Payable)
	}
}

func runConcurrent(workers int, operation func()) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			<-start
			operation()
		}()
	}
	close(start)
	wg.Wait()
}
