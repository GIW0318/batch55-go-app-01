package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-finance-05"
)

func newFxBook(t *testing.T) *impl.FinanceFxRevaluation {
	t.Helper()
	return impl.NewFinanceFxRevaluation()
}

func registerFXAccount(t *testing.T, f *impl.FinanceFxRevaluation, accountID string, balance int64, bookRate float64) {
	t.Helper()
	if err := f.RegisterAccount(accountID, "USD", balance, bookRate); err != nil {
		t.Fatalf("RegisterAccount(%s): %v", accountID, err)
	}
}

func setFXRate(t *testing.T, f *impl.FinanceFxRevaluation, period string, rate float64) {
	t.Helper()
	if err := f.SetPeriodRate("USD", period, rate); err != nil {
		t.Fatalf("SetPeriodRate(%s): %v", period, err)
	}
}

func calculateFX(t *testing.T, f *impl.FinanceFxRevaluation, accountID, period string) impl.RevaluationBatch {
	t.Helper()
	batch, err := f.CalculateRevaluation(accountID, period)
	if err != nil {
		t.Fatalf("CalculateRevaluation(%s, %s): %v", accountID, period, err)
	}
	return batch
}

func TestCalculateRevaluationGainAndMirrorReversal(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	batch := calculateFX(t, f, "a1", "2026-01")
	if batch.Amount != 200 {
		t.Fatalf("batch amount = %d, want 200", batch.Amount)
	}
	if batch.Status != impl.BatchCalculated {
		t.Fatalf("batch status = %q, want %q", batch.Status, impl.BatchCalculated)
	}
	if batch.RevaluationEntry.Period != "2026-01" || batch.RevaluationEntry.Amount != 200 {
		t.Fatalf("revaluation entry = %+v, want period 2026-01 amount 200", batch.RevaluationEntry)
	}
	if batch.ReversalEntry.Period != "2026-02" {
		t.Fatalf("reversal period = %q, want 2026-02", batch.ReversalEntry.Period)
	}
	if batch.ReversalEntry.Amount != -200 {
		t.Fatalf("reversal amount = %d, want -200", batch.ReversalEntry.Amount)
	}
	wantDate := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	if !batch.ReversalEntry.Date.Equal(wantDate) {
		t.Fatalf("reversal date = %v, want %v", batch.ReversalEntry.Date, wantDate)
	}
	if batch.ReversalEntry.Status != impl.EntryScheduled {
		t.Fatalf("reversal status = %q, want %q", batch.ReversalEntry.Status, impl.EntryScheduled)
	}
}

func TestPostBatchAppliesPeriodRate(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	batch := calculateFX(t, f, "a1", "2026-01")
	if err := f.PostBatch(batch.ID); err != nil {
		t.Fatalf("PostBatch: %v", err)
	}
	value, err := f.BookValue("a1")
	if err != nil {
		t.Fatalf("BookValue: %v", err)
	}
	if value != 7200 {
		t.Fatalf("book value = %d, want 7200", value)
	}
	stored, err := f.Batch("a1", "2026-01")
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if stored.Status != impl.BatchPosted {
		t.Fatalf("batch status = %q, want %q", stored.Status, impl.BatchPosted)
	}
	current, err := f.PeriodEntries("2026-01")
	if err != nil {
		t.Fatalf("PeriodEntries 2026-01: %v", err)
	}
	if len(current) != 1 || current[0].Status != impl.EntryPostedState {
		t.Fatalf("current period entries = %+v, want one posted entry", current)
	}
	future, err := f.PeriodEntries("2026-02")
	if err != nil {
		t.Fatalf("PeriodEntries 2026-02: %v", err)
	}
	if len(future) != 1 || future[0].Status != impl.EntryScheduled {
		t.Fatalf("future period entries = %+v, want one scheduled reversal", future)
	}
}

func TestReversalRestoresOriginalBookRate(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	batch := calculateFX(t, f, "a1", "2026-01")
	if err := f.PostBatch(batch.ID); err != nil {
		t.Fatalf("PostBatch: %v", err)
	}
	applied, err := f.RunReversals("2026-02")
	if err != nil {
		t.Fatalf("RunReversals: %v", err)
	}
	if len(applied) != 1 || applied[0].Type != impl.EntryReversal {
		t.Fatalf("applied reversals = %+v, want one reversal entry", applied)
	}
	value, err := f.BookValue("a1")
	if err != nil {
		t.Fatalf("BookValue: %v", err)
	}
	if value != 7000 {
		t.Fatalf("book value after reversal = %d, want 7000", value)
	}
	stored, err := f.Batch("a1", "2026-01")
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if stored.Status != impl.BatchReversed {
		t.Fatalf("batch status = %q, want %q", stored.Status, impl.BatchReversed)
	}
}

func TestReversalBeforeNextPeriodDoesNothing(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	batch := calculateFX(t, f, "a1", "2026-01")
	if err := f.PostBatch(batch.ID); err != nil {
		t.Fatalf("PostBatch: %v", err)
	}
	applied, err := f.RunReversals("2026-01")
	if err != nil {
		t.Fatalf("RunReversals: %v", err)
	}
	if len(applied) != 0 {
		t.Fatalf("applied reversals = %d, want 0", len(applied))
	}
	value, err := f.BookValue("a1")
	if err != nil {
		t.Fatalf("BookValue: %v", err)
	}
	if value != 7200 {
		t.Fatalf("book value = %d, want 7200", value)
	}
	stored, err := f.Batch("a1", "2026-01")
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if stored.Status != impl.BatchPosted {
		t.Fatalf("batch status = %q, want %q", stored.Status, impl.BatchPosted)
	}
}

func TestSecondBatchForSamePeriodRejected(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	calculateFX(t, f, "a1", "2026-01")
	_, err := f.CalculateRevaluation("a1", "2026-01")
	if !errors.Is(err, impl.ErrBatchExists) {
		t.Fatalf("second CalculateRevaluation error = %v, want ErrBatchExists", err)
	}
}

func TestPostBatchTwiceRejected(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	batch := calculateFX(t, f, "a1", "2026-01")
	if err := f.PostBatch(batch.ID); err != nil {
		t.Fatalf("first PostBatch: %v", err)
	}
	err := f.PostBatch(batch.ID)
	if !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second PostBatch error = %v, want ErrInvalidState", err)
	}
}

func TestCalculateWithoutPeriodRateRejected(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	_, err := f.CalculateRevaluation("a1", "2026-01")
	if !errors.Is(err, impl.ErrRateNotFound) {
		t.Fatalf("CalculateRevaluation error = %v, want ErrRateNotFound", err)
	}
}

func TestSettlementUsesBookRateForUnrevaluedBalance(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	result, err := f.RegisterSettlement("a1", 400, 7.1)
	if err != nil {
		t.Fatalf("RegisterSettlement: %v", err)
	}
	if result.PnL != 40 {
		t.Fatalf("settlement pnl = %d, want 40", result.PnL)
	}
	if result.Remaining != 600 {
		t.Fatalf("remaining balance = %d, want 600", result.Remaining)
	}
	if result.BookValue != 4200 {
		t.Fatalf("book value = %d, want 4200", result.BookValue)
	}
}

func TestSettlementAfterRevaluationDoesNotDoubleCount(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	batch := calculateFX(t, f, "a1", "2026-01")
	if err := f.PostBatch(batch.ID); err != nil {
		t.Fatalf("PostBatch: %v", err)
	}
	result, err := f.RegisterSettlement("a1", 400, 7.1)
	if err != nil {
		t.Fatalf("RegisterSettlement: %v", err)
	}
	if result.PnL != 0 {
		t.Fatalf("settlement pnl = %d, want 0 on already revalued balance", result.PnL)
	}
	if result.Remaining != 600 {
		t.Fatalf("remaining balance = %d, want 600", result.Remaining)
	}
	if result.BookValue != 4320 {
		t.Fatalf("book value = %d, want 4320", result.BookValue)
	}
}

func TestSettlementExceedingBalanceRejected(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	_, err := f.RegisterSettlement("a1", 1001, 7.1)
	if !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("RegisterSettlement error = %v, want ErrInvalidAmount", err)
	}
	balance, err := f.Balance("a1")
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	if balance != 1000 {
		t.Fatalf("balance = %d, want unchanged 1000", balance)
	}
}

func TestSequentialSettlementsAccumulatePnL(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	first, err := f.RegisterSettlement("a1", 400, 7.1)
	if err != nil {
		t.Fatalf("first settlement: %v", err)
	}
	second, err := f.RegisterSettlement("a1", 600, 6.9)
	if err != nil {
		t.Fatalf("second settlement: %v", err)
	}
	if first.PnL+second.PnL != -20 {
		t.Fatalf("total pnl = %d, want -20", first.PnL+second.PnL)
	}
	if second.Remaining != 0 {
		t.Fatalf("remaining balance = %d, want 0", second.Remaining)
	}
	if second.BookValue != 0 {
		t.Fatalf("book value = %d, want 0", second.BookValue)
	}
}

func TestBatchLookupBeforePosting(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	calculateFX(t, f, "a1", "2026-01")
	stored, err := f.Batch("a1", "2026-01")
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if stored.Status != impl.BatchCalculated || stored.Amount != 200 {
		t.Fatalf("batch = %+v, want calculated amount 200", stored)
	}
	if stored.PeriodRate != 7.2 || stored.BookRate != 7.0 {
		t.Fatalf("batch rates = %v/%v, want 7.0/7.2", stored.BookRate, stored.PeriodRate)
	}
}

func TestInvalidPeriodRejected(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	if err := f.SetPeriodRate("USD", "2026-13", 7.2); !errors.Is(err, impl.ErrInvalidPeriod) {
		t.Fatalf("SetPeriodRate error = %v, want ErrInvalidPeriod", err)
	}
	if _, err := f.CalculateRevaluation("a1", "bad-period"); !errors.Is(err, impl.ErrInvalidPeriod) {
		t.Fatalf("CalculateRevaluation error = %v, want ErrInvalidPeriod", err)
	}
}

func TestSnapshotRestorePreservesPostedBatch(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	batch := calculateFX(t, f, "a1", "2026-01")
	if err := f.PostBatch(batch.ID); err != nil {
		t.Fatalf("PostBatch: %v", err)
	}
	data, err := f.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewFinanceFxRevaluation()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	value, err := restored.BookValue("a1")
	if err != nil {
		t.Fatalf("BookValue: %v", err)
	}
	if value != 7200 {
		t.Fatalf("restored book value = %d, want 7200", value)
	}
	stored, err := restored.Batch("a1", "2026-01")
	if err != nil {
		t.Fatalf("Batch: %v", err)
	}
	if stored.Status != impl.BatchPosted || stored.Amount != 200 {
		t.Fatalf("restored batch = %+v, want posted amount 200", stored)
	}
}

func TestNextPeriodRevaluationUsesRestoredBookRate(t *testing.T) {
	f := newFxBook(t)
	registerFXAccount(t, f, "a1", 1000, 7.0)
	setFXRate(t, f, "2026-01", 7.2)
	first := calculateFX(t, f, "a1", "2026-01")
	if err := f.PostBatch(first.ID); err != nil {
		t.Fatalf("PostBatch first: %v", err)
	}
	if _, err := f.RunReversals("2026-02"); err != nil {
		t.Fatalf("RunReversals: %v", err)
	}
	setFXRate(t, f, "2026-02", 7.3)
	second := calculateFX(t, f, "a1", "2026-02")
	if second.Amount != 300 {
		t.Fatalf("second revaluation amount = %d, want 300", second.Amount)
	}
	if err := f.PostBatch(second.ID); err != nil {
		t.Fatalf("PostBatch second: %v", err)
	}
	value, err := f.BookValue("a1")
	if err != nil {
		t.Fatalf("BookValue: %v", err)
	}
	if value != 7300 {
		t.Fatalf("book value = %d, want 7300", value)
	}
}
