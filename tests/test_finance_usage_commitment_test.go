package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-finance-09"
)

var finOccurredAt = time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)

func finTiers() []impl.Tier {
	return []impl.Tier{
		{UpTo: 500, UnitPriceCents: 10},
		{UpTo: 1000, UnitPriceCents: 8},
	}
}

func finNew(t *testing.T) *impl.FinanceUsageCommitment {
	t.Helper()
	f, err := impl.NewFinanceUsageCommitment(1000, finTiers())
	if err != nil {
		t.Fatalf("NewFinanceUsageCommitment error: %v", err)
	}
	if err := f.RegisterMeter("m-1", "requests"); err != nil {
		t.Fatalf("RegisterMeter error: %v", err)
	}
	return f
}

func finRecordAssigned(t *testing.T, f *impl.FinanceUsageCommitment, period string, units int64, key string) impl.UsageRecord {
	t.Helper()
	record, err := f.RecordUsage("m-1", units, finOccurredAt, key)
	if err != nil {
		t.Fatalf("RecordUsage(%q) error: %v", key, err)
	}
	assigned, err := f.AssignPeriod(record.ID, period)
	if err != nil {
		t.Fatalf("AssignPeriod(%q, %q) error: %v", record.ID, period, err)
	}
	return assigned
}

func TestNewRejectsNonIncreasingTiers(t *testing.T) {
	_, err := impl.NewFinanceUsageCommitment(1000, []impl.Tier{
		{UpTo: 500, UnitPriceCents: 10},
		{UpTo: 500, UnitPriceCents: 8},
	})
	if !errors.Is(err, impl.ErrInvalidTiers) {
		t.Fatalf("NewFinanceUsageCommitment duplicate bound error = %v, want %v", err, impl.ErrInvalidTiers)
	}
}

func TestRegisterMeterRejectsDuplicate(t *testing.T) {
	f := finNew(t)
	err := f.RegisterMeter("m-1", "requests")
	if !errors.Is(err, impl.ErrMeterExists) {
		t.Fatalf("second RegisterMeter error = %v, want %v", err, impl.ErrMeterExists)
	}
}

func TestRecordUsageIdempotentByRecordKey(t *testing.T) {
	f := finNew(t)
	first, err := f.RecordUsage("m-1", 300, finOccurredAt, "key-1")
	if err != nil {
		t.Fatalf("first RecordUsage error: %v", err)
	}
	second, err := f.RecordUsage("m-1", 999, finOccurredAt, "key-1")
	if err != nil {
		t.Fatalf("second RecordUsage error: %v", err)
	}
	if first.ID == "" || second.ID != first.ID {
		t.Fatalf("record ids = %q and %q, want same non-empty id", first.ID, second.ID)
	}
	if second.Units != 300 {
		t.Fatalf("duplicate units = %d, want original 300", second.Units)
	}
}

func TestAssignPeriodIsIdempotent(t *testing.T) {
	f := finNew(t)
	record, err := f.RecordUsage("m-1", 300, finOccurredAt, "key-1")
	if err != nil {
		t.Fatalf("RecordUsage error: %v", err)
	}
	first, err := f.AssignPeriod(record.ID, "2026-01")
	if err != nil {
		t.Fatalf("first AssignPeriod error: %v", err)
	}
	second, err := f.AssignPeriod(record.ID, "2026-01")
	if err != nil {
		t.Fatalf("second AssignPeriod error: %v", err)
	}
	if first.Period != "2026-01" || second.Period != "2026-01" {
		t.Fatalf("assigned periods = %q and %q, want 2026-01", first.Period, second.Period)
	}
	usage, err := f.PeriodUsage("m-1", "2026-01")
	if err != nil {
		t.Fatalf("PeriodUsage error: %v", err)
	}
	if usage.AssignedUnits != 300 {
		t.Fatalf("assigned units = %d, want 300", usage.AssignedUnits)
	}
}

func TestLateUsageGoesToNextPeriodCredit(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 500, "key-jan")
	if _, err := f.ClosePeriod("m-1", "2026-01"); err != nil {
		t.Fatalf("ClosePeriod error: %v", err)
	}
	late, err := f.RecordUsage("m-1", 100, finOccurredAt, "key-late")
	if err != nil {
		t.Fatalf("late RecordUsage error: %v", err)
	}
	if _, err := f.AssignPeriod(late.ID, "2026-01"); !errors.Is(err, impl.ErrPeriodClosed) {
		t.Fatalf("AssignPeriod to closed period error = %v, want %v", err, impl.ErrPeriodClosed)
	}
	next, err := f.PeriodUsage("m-1", "2026-02")
	if err != nil {
		t.Fatalf("next PeriodUsage error: %v", err)
	}
	if next.CreditedUnits != 100 {
		t.Fatalf("next period credited units = %d, want 100", next.CreditedUnits)
	}
}

func TestClosePeriodComputesTierAmounts(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 800, "key-jan")
	bill, err := f.ClosePeriod("m-1", "2026-01")
	if err != nil {
		t.Fatalf("ClosePeriod error: %v", err)
	}
	if bill.UsageUnits != 800 {
		t.Fatalf("bill usage units = %d, want 800", bill.UsageUnits)
	}
	if bill.AmountCents != 7400 {
		t.Fatalf("bill amount cents = %d, want 7400", bill.AmountCents)
	}
	if len(bill.TierLines) != 2 {
		t.Fatalf("tier line count = %d, want 2", len(bill.TierLines))
	}
	if bill.TierLines[0].Units != 500 || bill.TierLines[1].Units != 300 {
		t.Fatalf("tier units = %d and %d, want 500 and 300", bill.TierLines[0].Units, bill.TierLines[1].Units)
	}
}

func TestClosePeriodComputesCommitmentShortfall(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 800, "key-jan")
	bill, err := f.ClosePeriod("m-1", "2026-01")
	if err != nil {
		t.Fatalf("ClosePeriod error: %v", err)
	}
	if bill.ShortfallUnits != 200 {
		t.Fatalf("shortfall units = %d, want 200", bill.ShortfallUnits)
	}
	if bill.CommitmentAmountCents != 1600 {
		t.Fatalf("commitment amount cents = %d, want 1600", bill.CommitmentAmountCents)
	}
	if bill.TotalAmountCents != 9000 {
		t.Fatalf("total amount cents = %d, want 9000", bill.TotalAmountCents)
	}
}

func TestClosedPeriodStaysReadOnly(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 800, "key-jan")
	if _, err := f.ClosePeriod("m-1", "2026-01"); err != nil {
		t.Fatalf("ClosePeriod error: %v", err)
	}
	late, err := f.RecordUsage("m-1", 100, finOccurredAt, "key-late")
	if err != nil {
		t.Fatalf("late RecordUsage error: %v", err)
	}
	if _, err := f.AssignPeriod(late.ID, "2026-01"); !errors.Is(err, impl.ErrPeriodClosed) {
		t.Fatalf("late AssignPeriod error = %v, want %v", err, impl.ErrPeriodClosed)
	}
	lines, err := f.ExportPricing("m-1", "2026-01")
	if err != nil {
		t.Fatalf("ExportPricing error: %v", err)
	}
	if len(lines) != 2 || lines[0].Units != 500 || lines[1].Units != 300 {
		t.Fatalf("frozen tier lines = %+v, want 500 then 300", lines)
	}
	if lines[0].AmountCents+lines[1].AmountCents != 7400 {
		t.Fatalf("frozen tier amount = %d, want 7400", lines[0].AmountCents+lines[1].AmountCents)
	}
	usage, err := f.PeriodUsage("m-1", "2026-01")
	if err != nil {
		t.Fatalf("PeriodUsage error: %v", err)
	}
	if !usage.Closed || usage.AssignedUnits != 800 {
		t.Fatalf("closed period usage = %+v, want closed with 800 units", usage)
	}
}

func TestNextPeriodAppliesCredit(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 700, "key-jan")
	if _, err := f.ClosePeriod("m-1", "2026-01"); err != nil {
		t.Fatalf("ClosePeriod error: %v", err)
	}
	late, err := f.RecordUsage("m-1", 100, finOccurredAt, "key-late")
	if err != nil {
		t.Fatalf("late RecordUsage error: %v", err)
	}
	if _, err := f.AssignPeriod(late.ID, "2026-01"); !errors.Is(err, impl.ErrPeriodClosed) {
		t.Fatalf("late AssignPeriod error = %v, want %v", err, impl.ErrPeriodClosed)
	}
	finRecordAssigned(t, f, "2026-02", 900, "key-feb")
	usage, err := f.PeriodUsage("m-1", "2026-02")
	if err != nil {
		t.Fatalf("PeriodUsage error: %v", err)
	}
	if usage.EffectiveUnits != 800 {
		t.Fatalf("effective units = %d, want 800", usage.EffectiveUnits)
	}
	bill, err := f.ClosePeriod("m-1", "2026-02")
	if err != nil {
		t.Fatalf("ClosePeriod error: %v", err)
	}
	if bill.UsageUnits != 800 || bill.AmountCents != 7400 {
		t.Fatalf("next bill = (%d, %d), want (800, 7400)", bill.UsageUnits, bill.AmountCents)
	}
}

func TestClosePeriodTwiceRejected(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 500, "key-jan")
	if _, err := f.ClosePeriod("m-1", "2026-01"); err != nil {
		t.Fatalf("first ClosePeriod error: %v", err)
	}
	if _, err := f.ClosePeriod("m-1", "2026-01"); !errors.Is(err, impl.ErrPeriodClosed) {
		t.Fatalf("second ClosePeriod error = %v, want %v", err, impl.ErrPeriodClosed)
	}
}

func TestComputeCommitmentBeforeCloseRejected(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 800, "key-jan")
	if _, err := f.ComputeCommitment("m-1", "2026-01"); !errors.Is(err, impl.ErrNotClosed) {
		t.Fatalf("ComputeCommitment before close error = %v, want %v", err, impl.ErrNotClosed)
	}
}

func TestConcurrentCloseProducesSingleBill(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 800, "key-jan")
	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = f.ClosePeriod("m-1", "2026-01")
		}(i)
	}
	wg.Wait()
	success := 0
	for i := 0; i < workers; i++ {
		if errs[i] == nil {
			success++
		} else if !errors.Is(errs[i], impl.ErrPeriodClosed) {
			t.Fatalf("worker %d close error = %v, want %v", i, errs[i], impl.ErrPeriodClosed)
		}
	}
	if success != 1 {
		t.Fatalf("successful closes = %d, want 1", success)
	}
}

func TestSnapshotRestoresClosedPeriod(t *testing.T) {
	f := finNew(t)
	finRecordAssigned(t, f, "2026-01", 800, "key-jan")
	if _, err := f.ClosePeriod("m-1", "2026-01"); err != nil {
		t.Fatalf("ClosePeriod error: %v", err)
	}
	payload, err := f.ExportSnapshot()
	if err != nil {
		t.Fatalf("ExportSnapshot error: %v", err)
	}
	restored, err := impl.NewFinanceUsageCommitment(1000, finTiers())
	if err != nil {
		t.Fatalf("restored NewFinanceUsageCommitment error: %v", err)
	}
	if err := restored.RestoreSnapshot(payload); err != nil {
		t.Fatalf("RestoreSnapshot error: %v", err)
	}
	usage, err := restored.PeriodUsage("m-1", "2026-01")
	if err != nil {
		t.Fatalf("restored PeriodUsage error: %v", err)
	}
	if !usage.Closed || usage.AssignedUnits != 800 {
		t.Fatalf("restored usage = %+v, want closed with 800 units", usage)
	}
	lines, err := restored.ExportPricing("m-1", "2026-01")
	if err != nil {
		t.Fatalf("restored ExportPricing error: %v", err)
	}
	if len(lines) != 2 || lines[0].AmountCents+lines[1].AmountCents != 7400 {
		t.Fatalf("restored tier amount = %+v, want 7400 total", lines)
	}
}

func TestRecordUsageRejectsUnknownMeter(t *testing.T) {
	f, err := impl.NewFinanceUsageCommitment(1000, finTiers())
	if err != nil {
		t.Fatalf("NewFinanceUsageCommitment error: %v", err)
	}
	_, err = f.RecordUsage("missing", 10, finOccurredAt, "key-x")
	if !errors.Is(err, impl.ErrUnknownMeter) {
		t.Fatalf("RecordUsage unknown meter error = %v, want %v", err, impl.ErrUnknownMeter)
	}
}

func TestExportPricingBeforeCloseRejected(t *testing.T) {
	f := finNew(t)
	_, err := f.ExportPricing("m-1", "2026-01")
	if !errors.Is(err, impl.ErrNotClosed) {
		t.Fatalf("ExportPricing before close error = %v, want %v", err, impl.ErrNotClosed)
	}
}
