package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-07"
)

func TestTimeZoneBoundariesUseLocalCalendar(t *testing.T) {
	m := impl.NewSuccessAutoRenewalNotice()
	renewal := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if err := m.AddContract(impl.RenewalContract{
		ID:                "contract-sh",
		CustomerID:        "customer-1",
		TimeZone:          "Asia/Shanghai",
		CurrentPriceCents: 10000,
		RenewalAt:         renewal,
	}); err != nil {
		t.Fatalf("AddContract failed: %v", err)
	}

	notice, err := m.ScheduleNotice("contract-sh", "2026-06", 12000, true, renewal.AddDate(0, 0, -60))
	if err != nil {
		t.Fatalf("ScheduleNotice failed: %v", err)
	}
	wantIssued := time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC)
	wantDeadline := time.Date(2026, 5, 2, 0, 0, 0, 0, time.UTC)
	if !notice.IssuedAt.Equal(wantIssued) || !notice.OptOutDeadline.Equal(wantDeadline) {
		t.Fatalf("boundaries = issued %v deadline %v, want %v / %v", notice.IssuedAt, notice.OptOutDeadline, wantIssued, wantDeadline)
	}

	restoredModule := impl.NewSuccessAutoRenewalNotice()
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if err := restoredModule.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stored, ok := restoredModule.Notice("contract-sh", "2026-06")
	if !ok || !stored.OptOutDeadline.Equal(wantDeadline) || !stored.PriceDisclosed {
		t.Fatalf("restored notice = %+v ok=%v, want deadline and disclosure kept", stored, ok)
	}
}

func TestReviseContractDoesNotRewriteIssuedNotice(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)

	if err := m.ReviseContract("contract-1", 15000, renewalAt.AddDate(0, 0, -40)); err != nil {
		t.Fatalf("ReviseContract failed: %v", err)
	}
	contract, ok := m.Contract("contract-1")
	if !ok || contract.CurrentPriceCents != 15000 {
		t.Fatalf("contract price = %+v, want revised to 15000", contract)
	}
	stored, ok := m.Notice("contract-1", "2026-06")
	if !ok || stored.NewPriceCents != 12000 || !stored.OptOutDeadline.Equal(notice.OptOutDeadline) {
		t.Fatalf("issued notice = %+v, want locked at 12000 with the original deadline", stored)
	}

	next, err := m.ScheduleNotice("contract-1", "2026-07", 15000, true, renewalAt.AddDate(0, 0, -30))
	if err != nil {
		t.Fatalf("next cycle ScheduleNotice failed: %v", err)
	}
	if next.OldPriceCents != 15000 {
		t.Fatalf("next cycle old price = %d, want revised price 15000", next.OldPriceCents)
	}
}

func TestTransferContractKeepsNoticeAndWindow(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	if err := m.TransferContract("contract-1", "customer-merged"); err != nil {
		t.Fatalf("TransferContract failed: %v", err)
	}
	contract, ok := m.Contract("contract-1")
	if !ok || contract.CustomerID != "customer-merged" {
		t.Fatalf("contract after transfer = %+v, want customer-merged", contract)
	}
	stored, ok := m.Notice("contract-1", "2026-06")
	if !ok || !stored.WindowOpen || stored.State != impl.NoticeStateSent || !stored.SentAt.Equal(renewalAt.AddDate(0, 0, -60)) {
		t.Fatalf("notice after transfer = %+v, want the original sent notice with an open window", stored)
	}

	request, err := m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(-time.Hour))
	if err != nil {
		t.Fatalf("SubmitOptOut after transfer failed: %v", err)
	}
	if request.State != impl.OptOutStateEffective {
		t.Fatalf("opt-out after transfer = %+v, want effective", request)
	}
}

func TestSendNoticeIsIdempotentAndRejectsBadInput(t *testing.T) {
	m := newSuccessModule(t)
	scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)

	if err := m.SendNotice("contract-1", "2026-06", renewalAt.AddDate(0, 0, -60)); err != nil {
		t.Fatalf("first SendNotice failed: %v", err)
	}
	if err := m.SendNotice("contract-1", "2026-06", renewalAt.AddDate(0, 0, -59)); !errors.Is(err, impl.ErrNoticeAlreadySent) {
		t.Fatalf("second SendNotice error = %v, want ErrNoticeAlreadySent", err)
	}
	if _, err := m.ScheduleNotice("contract-1", "bad-cycle", 12000, true, renewalAt); !errors.Is(err, impl.ErrInvalidCycle) {
		t.Fatalf("bad cycle error = %v, want ErrInvalidCycle", err)
	}
	if err := m.AddContract(impl.RenewalContract{
		ID:                "bad-tz",
		CustomerID:        "customer-1",
		TimeZone:          "Mars/Olympus",
		CurrentPriceCents: 10000,
		RenewalAt:         renewalAt,
	}); !errors.Is(err, impl.ErrInvalidTimeZone) {
		t.Fatalf("bad time zone error = %v, want ErrInvalidTimeZone", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	m := impl.NewSuccessAutoRenewalNotice()
	if err := m.Restore([]byte("{not-json")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed payload error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore([]byte(`{"version":1,"notices":[{"id":"x"}]}`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("incomplete notice error = %v, want ErrBadSnapshot", err)
	}
}

func TestConcurrentOptOutAndRenewProduceOneConsistentResult(t *testing.T) {
	m := newSuccessModule(t)
	notice := scheduleNotice(t, m, "contract-1", "2026-06", 12000, true)
	sendNotice(t, m, "contract-1", "2026-06")

	const workers = 20
	var wg sync.WaitGroup
	wg.Add(workers * 2)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			_, _ = m.SubmitOptOut("contract-1", "2026-06", notice.OptOutDeadline.Add(time.Hour))
		}()
		go func() {
			defer wg.Done()
			_, _ = m.Renew("contract-1", "2026-06", notice.OptOutDeadline.Add(time.Hour))
		}()
	}
	wg.Wait()

	if requests := m.OptOuts(); len(requests) != 1 {
		t.Fatalf("opt-out count = %d, want 1", len(requests))
	}
	optOut, ok := m.OptOut("contract-1", "2026-06")
	if !ok || optOut.State != impl.OptOutStateDeferred {
		t.Fatalf("opt-out = %+v ok=%v, want one deferred request", optOut, ok)
	}
	result, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Renew failed: %v", err)
	}
	if result.Outcome != impl.OutcomeRenewed || result.BilledPriceCents != 12000 {
		t.Fatalf("result = %+v, want one renewed charge at 12000", result)
	}
	again, err := m.Renew("contract-1", "2026-06", notice.OptOutDeadline.Add(3*time.Hour))
	if err != nil || again != result {
		t.Fatalf("idempotent Renew = %+v, %v; want %+v", again, err, result)
	}
	// Both serial adjudications are valid: renewal first skips the next-cycle
	// flag flip, opt-out first applies it. Either way the current cycle keeps
	// one single renewed charge and the stored result never changes.
	if !result.NextCycleRenewal && optOut.State != impl.OptOutStateDeferred {
		t.Fatalf("result = %+v opt-out = %+v, inconsistent stored state", result, optOut)
	}
}
