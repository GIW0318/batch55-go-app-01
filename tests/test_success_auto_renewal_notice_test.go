package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-07"
)

var renewalAt = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

func newSuccessModule(t *testing.T) *impl.SuccessAutoRenewalNotice {
	t.Helper()
	m := impl.NewSuccessAutoRenewalNotice()
	if err := m.AddContract(impl.RenewalContract{
		ID:                "contract-1",
		CustomerID:        "customer-1",
		TimeZone:          "UTC",
		CurrentPriceCents: 10000,
		RenewalAt:         renewalAt,
	}); err != nil {
		t.Fatalf("AddContract(contract-1) failed: %v", err)
	}
	return m
}

func scheduleNotice(t *testing.T, m *impl.SuccessAutoRenewalNotice, contractID, cycle string, newPrice int64, disclose bool) impl.RenewalNotice {
	t.Helper()
	notice, err := m.ScheduleNotice(contractID, cycle, newPrice, disclose, renewalAt.AddDate(0, 0, -60))
	if err != nil {
		t.Fatalf("ScheduleNotice(%s/%s) failed: %v", contractID, cycle, err)
	}
	if notice.ID == "" {
		t.Fatal("scheduled notice has an empty identifier")
	}
	return notice
}

func sendNotice(t *testing.T, m *impl.SuccessAutoRenewalNotice, contractID, cycle string) {
	t.Helper()
	if err := m.SendNotice(contractID, cycle, renewalAt.AddDate(0, 0, -60)); err != nil {
		t.Fatalf("SendNotice(%s/%s) failed: %v", contractID, cycle, err)
	}
}

func TestScheduleNoticeSetsDeadlinesAndPrice(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)

	wantIssued := time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC)
	wantDeadline := time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
	if !notice.IssuedAt.Equal(wantIssued) {
		t.Fatalf("notice issued at = %v, want %v", notice.IssuedAt, wantIssued)
	}
	if !notice.OptOutDeadline.Equal(wantDeadline) {
		t.Fatalf("opt-out deadline = %v, want %v", notice.OptOutDeadline, wantDeadline)
	}
	if notice.OldPriceCents != 10000 || notice.NewPriceCents != 12000 || notice.ListedPriceCents != 12000 {
		t.Fatalf("notice prices = old %d new %d listed %d, want 10000/12000/12000", notice.OldPriceCents, notice.NewPriceCents, notice.ListedPriceCents)
	}
	if !notice.PriceDisclosed {
		t.Fatal("disclosed price increase marked as undisclosed")
	}
	if notice.State != impl.NoticeStatePending {
		t.Fatalf("notice state = %q, want pending", notice.State)
	}
}

func TestDuplicateNoticeRejected(t *testing.T) {
	m := newSuccessModule(t)
	first := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)

	if _, err := m.ScheduleNotice("contract-1", "2026-06", 15000, true, renewalAt.AddDate(0, 0, -55)); !errors.Is(err, impl.ErrNoticeExists) {
		t.Fatalf("duplicate notice error = %v, want ErrNoticeExists", err)
	}
	stored, ok := m.Notice("contract-1", "2026-06")
	if !ok || stored.ID != first.ID || stored.NewPriceCents != 12000 {
		t.Fatalf("stored notice = %+v ok=%v, want the first notice at 12000", stored, ok)
	}
}

func TestOptOutRejectedBeforeNoticeSent(t *testing.T) {
	m := newSuccessModule(t)
	scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)

	if _, err := m.SubmitOptOut("contract-1", "2026-06", renewalAt.AddDate(0, 0, -45)); !errors.Is(err, impl.ErrNoticeNotSent) {
		t.Fatalf("opt-out before send error = %v, want ErrNoticeNotSent", err)
	}
}

func TestOptOutBeforeDeadlineIsEffective(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	request, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(-time.Hour))
	if err != nil {
		t.Fatalf("SubmitOptOut failed: %v", err)
	}
	if request.State != impl.OptOutStateEffective {
		t.Fatalf("opt-out state = %q, want effective", request.State)
	}
	if request.TargetCycle != "" {
		t.Fatalf("effective opt-out target cycle = %q, want empty", request.TargetCycle)
	}

	result, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline)
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if result.Outcome != impl.OutcomeOptedOut || result.BilledPriceCents != 0 || !result.NextCycleRenewal {
		t.Fatalf("renewal result = %+v, want opted out with no charge and normal next cycle", result)
	}
	if got, err := m.Result("contract-1", "2026-06"); err != nil || got != impl.OutcomeOptedOut {
		t.Fatalf("Result = %q, %v; want opted_out", got, err)
	}
}

func TestOptOutAfterDeadlineDefersToNextCycle(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	request, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(time.Hour))
	if err != nil {
		t.Fatalf("SubmitOptOut failed: %v", err)
	}
	if request.State != impl.OptOutStateDeferred {
		t.Fatalf("late opt-out state = %q, want deferred", request.State)
	}
	if request.TargetCycle != "2026-07" {
		t.Fatalf("late opt-out target cycle = %q, want 2026-07", request.TargetCycle)
	}

	result, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline.Add(time.Hour))
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if result.Outcome != impl.OutcomeRenewed || result.BilledPriceCents != 12000 {
		t.Fatalf("renewal result = %+v, want renewed at 12000", result)
	}
	if result.NextCycleRenewal {
		t.Fatal("deferred opt-out still marks the next cycle as renewing")
	}
}

func TestDeferOptOutRequiresDeferredRequest(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")
	if _, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(-time.Hour)); err != nil {
		t.Fatalf("SubmitOptOut(effective) failed: %v", err)
	}
	if _, err := m.DeferOptOut("contract-1", "2026-06"); !errors.Is(err, impl.ErrOptOutNotDeferred) {
		t.Fatalf("DeferOptOut(effective) error = %v, want ErrOptOutNotDeferred", err)
	}

	if err := m.AddContract(impl.RenewalContract{
		ID:                "contract-2",
		CustomerID:        "customer-2",
		TimeZone:          "UTC",
		CurrentPriceCents: 5000,
		RenewalAt:         renewalAt,
	}); err != nil {
		t.Fatalf("AddContract(contract-2) failed: %v", err)
	}
	notice2 := scheduleNotice(t, m, "contract-2", "2026-06", 5000, true)
	sendNotice(t, m, "contract-2", "2026-06")
	if _, err := m.SubmitOptOut("contract-2", "2026-06", notice2.OptOutDeadline.Add(time.Hour)); err != nil {
		t.Fatalf("SubmitOptOut(deferred) failed: %v", err)
	}
	deferred, err := m.DeferOptOut("contract-2", "2026-06")
	if err != nil {
		t.Fatalf("DeferOptOut(deferred) failed: %v", err)
	}
	if deferred.State != impl.OptOutStateDeferred || deferred.TargetCycle != "2026-07" {
		t.Fatalf("deferred request = %+v, want deferred to 2026-07", deferred)
	}
}

func TestDuplicateOptOutIsIdempotent(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	first, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(-2*time.Hour))
	if err != nil {
		t.Fatalf("first SubmitOptOut failed: %v", err)
	}
	second, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(-time.Hour))
	if err != nil {
		t.Fatalf("second SubmitOptOut failed: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("duplicate opt-out changed id from %q to %q", first.ID, second.ID)
	}
	if requests := m.OptOuts(); len(requests) != 1 {
		t.Fatalf("opt-out count = %d, want 1", len(requests))
	}
	if stored, ok := m.OptOut("contract-1", "2026-06"); !ok || stored.State != impl.OptOutStateEffective {
		t.Fatalf("stored opt-out = %+v ok=%v, want effective", stored, ok)
	}
}

func TestRenewBeforeDeadlineRejected(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	if _, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline.Add(-time.Hour)); !errors.Is(err, impl.ErrWindowOpen) {
		t.Fatalf("early renew error = %v, want ErrWindowOpen", err)
	}
	stored, ok := m.Notice("contract-1", "2026-06")
	if !ok || stored.State != impl.NoticeStateSent {
		t.Fatalf("notice after rejected renew = %+v ok=%v, want still sent", stored, ok)
	}
}

func TestRenewBillsDisclosedNewPrice(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	result, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline)
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if result.Outcome != impl.OutcomeRenewed || result.BilledPriceCents != 12000 || !result.NextCycleRenewal {
		t.Fatalf("renewal result = %+v, want renewed at 12000", result)
	}
	explanation, err := m.ExplainPrice("contract-1", "2026-06")
	if err != nil {
		t.Fatalf("ExplainPrice failed: %v", err)
	}
	if explanation.BilledPriceCents != 12000 || explanation.ListedPriceCents != 12000 || !explanation.Disclosed || explanation.Reason != "" {
		t.Fatalf("price explanation = %+v, want billed and listed at 12000 without reason", explanation)
	}
}

func TestRenewBillsOldPriceWhenIncreaseUndisclosed(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, false)
	if notice.ListedPriceCents != 10000 || notice.PriceDisclosed {
		t.Fatalf("undisclosed notice = %+v, want listed at 10000 with disclosure false", notice)
	}
	sendNotice(t, m, "contract-1", "2026-06")

	result, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline)
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if result.Outcome != impl.OutcomeRenewed || result.BilledPriceCents != 10000 {
		t.Fatalf("renewal result = %+v, want renewed at the old price 10000", result)
	}
	explanation, err := m.ExplainPrice("contract-1", "2026-06")
	if err != nil {
		t.Fatalf("ExplainPrice failed: %v", err)
	}
	if explanation.BilledPriceCents != 10000 || explanation.ListedPriceCents != 10000 || explanation.Disclosed || explanation.Reason != impl.ReasonPriceUndisclosed {
		t.Fatalf("price explanation = %+v, want old price with undisclosed reason", explanation)
	}
}

func TestRenewBillsLowerPriceWithoutDisclosure(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 9000, false)
	if notice.ListedPriceCents != 9000 || !notice.PriceDisclosed {
		t.Fatalf("price decrease notice = %+v, want listed at 9000 and treated as disclosed", notice)
	}
	sendNotice(t, m, "contract-1", "2026-06")

	result, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline)
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if result.BilledPriceCents != 9000 {
		t.Fatalf("renewal billed price = %d, want 9000", result.BilledPriceCents)
	}
	explanation, err := m.ExplainPrice("contract-1", "2026-06")
	if err != nil {
		t.Fatalf("ExplainPrice failed: %v", err)
	}
	if explanation.Reason != "" || !explanation.Disclosed {
		t.Fatalf("price explanation = %+v, want lower price without a disclosure issue", explanation)
	}
}

func TestRenewIsIdempotent(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	first, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline)
	if err != nil {
		t.Fatalf("first Renew failed: %v", err)
	}
	second, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline.Add(time.Hour))
	if err != nil {
		t.Fatalf("second Renew failed: %v", err)
	}
	if first.Outcome != second.Outcome || first.BilledPriceCents != second.BilledPriceCents || first.NextCycleRenewal != second.NextCycleRenewal {
		t.Fatalf("renew results differ: first %+v second %+v", first, second)
	}
	if got, err := m.Result("contract-1", "2026-06"); err != nil || got != impl.OutcomeRenewed {
		t.Fatalf("Result = %q, %v; want renewed", got, err)
	}
}

func TestConcurrentOptOutCreatesOneRecord(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	const workers = 12
	ids := make([]string, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(index int) {
			defer wg.Done()
			request, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(-time.Hour))
			ids[index] = request.ID
			errs[index] = err
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent SubmitOptOut[%d] failed: %v", i, err)
		}
		if ids[i] != ids[0] {
			t.Fatalf("concurrent opt-out[%d] id = %q, want %q", i, ids[i], ids[0])
		}
	}
	if requests := m.OptOuts(); len(requests) != 1 {
		t.Fatalf("opt-out count = %d, want 1", len(requests))
	}
}

func TestSnapshotRestoreKeepsNoticeAndOptOut(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")
	if _, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(-time.Hour)); err != nil {
		t.Fatalf("SubmitOptOut failed: %v", err)
	}

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSuccessAutoRenewalNotice()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	contract, ok := restored.Contract("contract-1")
	if !ok || contract.CurrentPriceCents != 10000 || !contract.RenewalAt.Equal(renewalAt) {
		t.Fatalf("restored contract = %+v ok=%v, want the original contract", contract, ok)
	}
	storedNotice, ok := restored.Notice("contract-1", "2026-06")
	if !ok || storedNotice.State != impl.NoticeStateSent || !storedNotice.OptOutDeadline.Equal(notice.OptOutDeadline) {
		t.Fatalf("restored notice = %+v ok=%v, want sent notice with the same deadline", storedNotice, ok)
	}
	storedOptOut, ok := restored.OptOut("contract-1", "2026-06")
	if !ok || storedOptOut.State != impl.OptOutStateEffective {
		t.Fatalf("restored opt-out = %+v ok=%v, want effective", storedOptOut, ok)
	}
	result, err := restored.Renew("contract-1", "2026-06", notice.OptOutDeadline)
	if err != nil {
		t.Fatalf("Renew after restore failed: %v", err)
	}
	if result.Outcome != impl.OutcomeOptedOut || result.BilledPriceCents != 0 {
		t.Fatalf("renewal after restore = %+v, want opted out with no charge", result)
	}
}

func TestUnknownContractAndNoticeErrors(t *testing.T) {
	m := newSuccessModule(t)
	if _, err := m.ScheduleNotice("contract-404", "2026-06", 12000, true, renewalAt); !errors.Is(err, impl.ErrContractNotFound) {
		t.Fatalf("unknown contract schedule error = %v, want ErrContractNotFound", err)
	}
	if err := m.SendNotice("contract-1", "2026-06", renewalAt); !errors.Is(err, impl.ErrNoticeNotFound) {
		t.Fatalf("send without notice error = %v, want ErrNoticeNotFound", err)
	}
	if _, err := m.Renew("contract-1", "2026-06", renewalAt); !errors.Is(err, impl.ErrNoticeNotFound) {
		t.Fatalf("renew without notice error = %v, want ErrNoticeNotFound", err)
	}
	if _, err := m.DeferOptOut("contract-1", "2026-06"); !errors.Is(err, impl.ErrOptOutNotFound) {
		t.Fatalf("defer without opt-out error = %v, want ErrOptOutNotFound", err)
	}
	if _, err := m.ExplainPrice("contract-1", "2026-06"); !errors.Is(err, impl.ErrNotRenewed) {
		t.Fatalf("explain before renew error = %v, want ErrNotRenewed", err)
	}
	if _, err := m.Result("contract-1", "2026-06"); !errors.Is(err, impl.ErrResultNotFound) {
		t.Fatalf("result without notice error = %v, want ErrResultNotFound", err)
	}
	if err := m.AddContract(impl.RenewalContract{
		ID:                "contract-1",
		CustomerID:        "customer-1",
		TimeZone:          "UTC",
		CurrentPriceCents: 10000,
		RenewalAt:         renewalAt,
	}); !errors.Is(err, impl.ErrContractExists) {
		t.Fatalf("duplicate contract error = %v, want ErrContractExists", err)
	}
}
