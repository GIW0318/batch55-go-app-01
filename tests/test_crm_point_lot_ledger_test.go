package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-02"
)

func testLedger() *impl.CrmPointLotLedger {
	return impl.NewCrmPointLotLedger(impl.LedgerConfig{
		MaxActiveLots:    16,
		MaxEntriesPerLot: 16,
		PageSize:         4,
		CompensationTTL:  30 * 24 * time.Hour,
	})
}

func mustAccrue(t *testing.T, l *impl.CrmPointLotLedger, member string, points int64, effectiveAt, expiresAt time.Time) impl.PointLot {
	t.Helper()
	lot, err := l.Accrue(member, points, effectiveAt, expiresAt)
	if err != nil {
		t.Fatalf("accrue %d points: %v", points, err)
	}
	if lot.ID == "" {
		t.Fatal("accrue returned an empty lot id")
	}
	return lot
}

func findLot(t *testing.T, l *impl.CrmPointLotLedger, member, lotID string) impl.PointLot {
	t.Helper()
	for _, lot := range l.Lots(member) {
		if lot.ID == lotID {
			return lot
		}
	}
	t.Fatalf("lot %s not found for member %s", lotID, member)
	return impl.PointLot{}
}

func TestAccruePendingLotBecomesEffective(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)

	lot, err := l.Accrue("m1", 100, effectiveAt, expiresAt)
	if err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if lot.Status != impl.LotStatusPending {
		t.Fatalf("new lot status = %q, want %q", lot.Status, impl.LotStatusPending)
	}
	if got := l.Balance("m1", effectiveAt.Add(-time.Hour)); got != 0 {
		t.Fatalf("balance before effective time = %d, want 0", got)
	}
	if got := l.Balance("m1", effectiveAt); got != 100 {
		t.Fatalf("balance at effective time = %d, want 100", got)
	}
	if got := l.Balance("m1", expiresAt); got != 0 {
		t.Fatalf("balance at expiry instant = %d, want 0", got)
	}
}

func TestDeductConsumesEarliestExpiryFirst(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lotA := mustAccrue(t, l, "m1", 50, effectiveAt, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	lotB := mustAccrue(t, l, "m1", 80, effectiveAt, time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC))

	entries, err := l.Deduct("m1", 60, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("deduct entries = %d, want 2", len(entries))
	}
	if entries[0].LotID != lotA.ID || entries[0].Points != -50 || entries[0].Kind != impl.EntryKindDeduct {
		t.Fatalf("first entry = %+v, want -50 from %s", entries[0], lotA.ID)
	}
	if entries[1].LotID != lotB.ID || entries[1].Points != -10 || entries[1].Kind != impl.EntryKindDeduct {
		t.Fatalf("second entry = %+v, want -10 from %s", entries[1], lotB.ID)
	}
	if got := l.Balance("m1", time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); got != 70 {
		t.Fatalf("balance after deduct = %d, want 70", got)
	}
	if got := findLot(t, l, "m1", lotA.ID).Status; got != impl.LotStatusExhausted {
		t.Fatalf("early lot status = %q, want %q", got, impl.LotStatusExhausted)
	}
	if got := findLot(t, l, "m1", lotB.ID).Status; got != impl.LotStatusPartial {
		t.Fatalf("late lot status = %q, want %q", got, impl.LotStatusPartial)
	}
}

func TestDeductInsufficientIsAtomic(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lot := mustAccrue(t, l, "m1", 20, effectiveAt, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))

	_, err := l.Deduct("m1", 21, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrInsufficientPoints) {
		t.Fatalf("deduct error = %v, want ErrInsufficientPoints", err)
	}
	if got := l.Balance("m1", time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); got != 20 {
		t.Fatalf("balance after rejected deduct = %d, want 20", got)
	}
	if got := len(l.History("m1")); got != 1 {
		t.Fatalf("history length after rejected deduct = %d, want 1", got)
	}
	if got := findLot(t, l, "m1", lot.ID).Remaining; got != 20 {
		t.Fatalf("lot remaining after rejected deduct = %d, want 20", got)
	}
}

func TestReverseActiveLotRestoresOriginalExpiry(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	lot := mustAccrue(t, l, "m1", 100, effectiveAt, expiresAt)
	if _, err := l.Deduct("m1", 40, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("deduct: %v", err)
	}

	result, err := l.Reverse("m1", lot.ID, 25, time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("reverse: %v", err)
	}
	if !result.Restored || result.Reversed != 25 || result.CompensationLotID != "" {
		t.Fatalf("reverse result = %+v, want restored 25 without compensation", result)
	}
	restored := findLot(t, l, "m1", lot.ID)
	if restored.Remaining != 85 {
		t.Fatalf("restored remaining = %d, want 85", restored.Remaining)
	}
	if !restored.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("restored expiry = %v, want %v", restored.ExpiresAt, expiresAt)
	}
	history := l.History("m1")
	last := history[len(history)-1]
	if last.Kind != impl.EntryKindReverse || last.Points != 25 || !last.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("last history entry = %+v, want reverse 25 at original expiry", last)
	}
}

func TestReverseCapUsesOriginalDeductionNotBalance(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lot := mustAccrue(t, l, "m1", 100, effectiveAt, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if _, err := l.Deduct("m1", 30, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if _, err := l.Reverse("m1", lot.ID, 20, time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("first reverse: %v", err)
	}
	if got := l.Balance("m1", time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)); got != 90 {
		t.Fatalf("balance before second reverse = %d, want 90", got)
	}

	_, err := l.Reverse("m1", lot.ID, 11, time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrReverseExceeds) {
		t.Fatalf("second reverse error = %v, want ErrReverseExceeds", err)
	}
	if got := l.Balance("m1", time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC)); got != 90 {
		t.Fatalf("balance after rejected reverse = %d, want 90", got)
	}
}

func TestReverseExhaustedLotCreatesCompensation(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	lot := mustAccrue(t, l, "m1", 50, effectiveAt, expiresAt)
	if _, err := l.Deduct("m1", 50, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("deduct: %v", err)
	}

	at := time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)
	result, err := l.Reverse("m1", lot.ID, 20, at)
	if err != nil {
		t.Fatalf("reverse: %v", err)
	}
	if result.Restored || result.Reversed != 20 || result.CompensationLotID == "" {
		t.Fatalf("reverse result = %+v, want compensation of 20", result)
	}
	wantExpiry := at.Add(30 * 24 * time.Hour)
	if !result.CompensationExpiresAt.Equal(wantExpiry) {
		t.Fatalf("compensation expiry = %v, want %v", result.CompensationExpiresAt, wantExpiry)
	}
	original := findLot(t, l, "m1", lot.ID)
	if original.Status != impl.LotStatusExhausted || original.Remaining != 0 {
		t.Fatalf("original lot = %+v, want exhausted with zero remaining", original)
	}
	var compensation impl.PointLot
	for _, candidate := range l.Lots("m1") {
		if candidate.Compensation {
			compensation = candidate
		}
	}
	if compensation.ID != result.CompensationLotID || compensation.SourceLotID != lot.ID || compensation.Remaining != 20 {
		t.Fatalf("compensation lot = %+v, want source %s with 20 points", compensation, lot.ID)
	}
	if got := l.Balance("m1", at); got != 20 {
		t.Fatalf("balance after compensation = %d, want 20", got)
	}
}

func TestReverseExpiredLotCreatesCompensation(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	lot := mustAccrue(t, l, "m1", 40, effectiveAt, expiresAt)
	if _, err := l.ExpireDue(time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC), "", 10); err != nil {
		t.Fatalf("expire due: %v", err)
	}

	at := time.Date(2026, 1, 12, 0, 0, 0, 0, time.UTC)
	result, err := l.Reverse("m1", lot.ID, 30, at)
	if err != nil {
		t.Fatalf("reverse expired lot: %v", err)
	}
	if result.Restored || result.CompensationLotID == "" || result.Reversed != 30 {
		t.Fatalf("reverse result = %+v, want compensated 30", result)
	}
	original := findLot(t, l, "m1", lot.ID)
	if original.Status != impl.LotStatusExpired || original.Remaining != 0 || !original.ExpiresAt.Equal(expiresAt) {
		t.Fatalf("original expired lot = %+v, want read-only expired batch", original)
	}
	compensation := findLot(t, l, "m1", result.CompensationLotID)
	if !compensation.Compensation || compensation.SourceLotID != lot.ID || compensation.Remaining != 30 {
		t.Fatalf("compensation = %+v, want 30 points sourced from %s", compensation, lot.ID)
	}
	if got := l.Balance("m1", at); got != 30 {
		t.Fatalf("balance after expired reversal = %d, want 30", got)
	}
}

func TestExpireDueIsIdempotent(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mustAccrue(t, l, "m1", 10, effectiveAt, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	mustAccrue(t, l, "m1", 20, effectiveAt, time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC))
	mustAccrue(t, l, "m1", 30, effectiveAt, time.Date(2026, 1, 12, 0, 0, 0, 0, time.UTC))

	now := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	first, err := l.ExpireDue(now, "", 10)
	if err != nil {
		t.Fatalf("first expiry scan: %v", err)
	}
	if first.ExpiredLots != 3 || first.PointsRemoved != 60 || first.More {
		t.Fatalf("first report = %+v, want 3 lots and 60 points", first)
	}
	second, err := l.ExpireDue(now, "", 10)
	if err != nil {
		t.Fatalf("second expiry scan: %v", err)
	}
	if second.ExpiredLots != 0 || second.PointsRemoved != 0 {
		t.Fatalf("second report = %+v, want no work", second)
	}
	if got := l.Balance("m1", now); got != 0 {
		t.Fatalf("balance after repeated expiry = %d, want 0", got)
	}
	expireEntries := 0
	for _, entry := range l.History("m1") {
		if entry.Kind == impl.EntryKindExpire {
			expireEntries++
		}
	}
	if expireEntries != 3 {
		t.Fatalf("expire entries = %d, want 3", expireEntries)
	}
}

func TestExpireDuePagesAndResumes(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for day := 5; day <= 9; day++ {
		mustAccrue(t, l, "m1", 10, effectiveAt, time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC))
	}
	now := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)

	first, err := l.ExpireDue(now, "", 2)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if first.ExpiredLots != 2 || !first.More || first.NextCursor == "" {
		t.Fatalf("first page = %+v, want 2 lots and a cursor", first)
	}
	second, err := l.ExpireDue(now, first.NextCursor, 2)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if second.ExpiredLots != 2 || !second.More {
		t.Fatalf("second page = %+v, want 2 more lots", second)
	}
	third, err := l.ExpireDue(now, second.NextCursor, 2)
	if err != nil {
		t.Fatalf("third page: %v", err)
	}
	if third.ExpiredLots != 1 || third.More {
		t.Fatalf("third page = %+v, want the last lot", third)
	}
	if got := l.Balance("m1", now); got != 0 {
		t.Fatalf("balance after paged expiry = %d, want 0", got)
	}
}

func TestActiveLotLimitRejectsNewAccrualInsteadOfMerging(t *testing.T) {
	l := impl.NewCrmPointLotLedger(impl.LedgerConfig{
		MaxActiveLots:    2,
		MaxEntriesPerLot: 10,
		PageSize:         4,
		CompensationTTL:  30 * 24 * time.Hour,
	})
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mustAccrue(t, l, "m1", 10, effectiveAt, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	mustAccrue(t, l, "m1", 10, effectiveAt, time.Date(2026, 2, 2, 0, 0, 0, 0, time.UTC))

	_, err := l.Accrue("m1", 10, effectiveAt, time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrActiveLotLimit) {
		t.Fatalf("third accrual error = %v, want ErrActiveLotLimit", err)
	}
	if got := len(l.Lots("m1")); got != 2 {
		t.Fatalf("lot count = %d, want 2 without merging", got)
	}
	if got := l.Balance("m1", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)); got != 20 {
		t.Fatalf("balance = %d, want 20", got)
	}
}

func TestLotEntryLimitRejectsDeduct(t *testing.T) {
	l := impl.NewCrmPointLotLedger(impl.LedgerConfig{
		MaxActiveLots:    4,
		MaxEntriesPerLot: 3,
		PageSize:         4,
		CompensationTTL:  30 * 24 * time.Hour,
	})
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lot := mustAccrue(t, l, "m1", 100, effectiveAt, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	if _, err := l.Deduct("m1", 10, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("first deduct: %v", err)
	}
	if _, err := l.Deduct("m1", 10, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("second deduct: %v", err)
	}

	_, err := l.Deduct("m1", 10, time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrLotEntryLimit) {
		t.Fatalf("third deduct error = %v, want ErrLotEntryLimit", err)
	}
	if got := findLot(t, l, "m1", lot.ID).Remaining; got != 80 {
		t.Fatalf("remaining after rejected deduct = %d, want 80", got)
	}
	if got := len(l.History("m1")); got != 3 {
		t.Fatalf("history length = %d, want 3", got)
	}
}

func TestBalanceExcludesExpiredLotsBeforeScan(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mustAccrue(t, l, "m1", 25, effectiveAt, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))

	if got := l.Balance("m1", time.Date(2026, 1, 9, 23, 0, 0, 0, time.UTC)); got != 25 {
		t.Fatalf("balance before expiry = %d, want 25", got)
	}
	if got := l.Balance("m1", time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)); got != 0 {
		t.Fatalf("balance at expiry = %d, want 0", got)
	}
	report, err := l.ExpireDue(time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), "", 10)
	if err != nil {
		t.Fatalf("expire due: %v", err)
	}
	if report.ExpiredLots != 1 || report.PointsRemoved != 25 {
		t.Fatalf("expiry report = %+v, want one lot and 25 points", report)
	}
}

func TestSnapshotRestorePreservesLotsAndIdempotentExpiry(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lotA := mustAccrue(t, l, "m1", 40, effectiveAt, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	mustAccrue(t, l, "m1", 60, effectiveAt, time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC))
	if _, err := l.Deduct("m1", 20, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if _, err := l.ExpireDue(time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC), "", 10); err != nil {
		t.Fatalf("expire due: %v", err)
	}

	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot is empty")
	}
	restored := impl.NewCrmPointLotLedger(impl.LedgerConfig{
		MaxActiveLots:    16,
		MaxEntriesPerLot: 16,
		PageSize:         4,
		CompensationTTL:  30 * 24 * time.Hour,
	})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := restored.Balance("m1", time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)); got != 60 {
		t.Fatalf("restored balance = %d, want 60", got)
	}
	if got := findLot(t, restored, "m1", lotA.ID).Status; got != impl.LotStatusExpired {
		t.Fatalf("restored expired lot status = %q, want %q", got, impl.LotStatusExpired)
	}
	again, err := restored.ExpireDue(time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC), "", 10)
	if err != nil {
		t.Fatalf("expire after restore: %v", err)
	}
	if again.ExpiredLots != 0 || again.PointsRemoved != 0 {
		t.Fatalf("expire after restore = %+v, want no second removal", again)
	}
	if _, err := restored.Deduct("m1", 10, time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("deduct after restore: %v", err)
	}
	if got := restored.Balance("m1", time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)); got != 50 {
		t.Fatalf("balance after restored deduct = %d, want 50", got)
	}
}

func TestConcurrentDeductNeverOverdraws(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	mustAccrue(t, l, "m1", 100, effectiveAt, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	at := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)

	const workers = 10
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = l.Deduct("m1", 10, at)
		}(i)
	}
	wg.Wait()

	succeeded := 0
	for _, err := range errs {
		if err == nil {
			succeeded++
		}
	}
	if succeeded != workers {
		t.Fatalf("successful concurrent deducts = %d, want %d (errors: %v)", succeeded, workers, errs)
	}
	if got := l.Balance("m1", at); got != 0 {
		t.Fatalf("balance after concurrent deducts = %d, want 0", got)
	}
	if got := len(l.History("m1")); got != workers+1 {
		t.Fatalf("history length = %d, want %d", got, workers+1)
	}
}

func TestHistoryKeepsKindOrderAndSequence(t *testing.T) {
	l := testLedger()
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresA := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	expiresB := time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC)
	lotA := mustAccrue(t, l, "m1", 50, effectiveAt, expiresA)
	lotB := mustAccrue(t, l, "m1", 50, effectiveAt, expiresB)
	if _, err := l.Deduct("m1", 60, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if _, err := l.Reverse("m1", lotB.ID, 10, time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("reverse: %v", err)
	}

	history := l.History("m1")
	if len(history) != 5 {
		t.Fatalf("history length = %d, want 5", len(history))
	}
	wantKinds := []string{impl.EntryKindAccrue, impl.EntryKindAccrue, impl.EntryKindDeduct, impl.EntryKindDeduct, impl.EntryKindReverse}
	seenIDs := map[string]bool{}
	for i, entry := range history {
		if entry.Kind != wantKinds[i] {
			t.Fatalf("history[%d].Kind = %q, want %q", i, entry.Kind, wantKinds[i])
		}
		if i > 0 && entry.Seq <= history[i-1].Seq {
			t.Fatalf("history sequence not increasing at %d: %d then %d", i, history[i-1].Seq, entry.Seq)
		}
		if seenIDs[entry.ID] {
			t.Fatalf("duplicate entry id %q", entry.ID)
		}
		seenIDs[entry.ID] = true
	}
	if history[2].LotID != lotA.ID || history[3].LotID != lotB.ID {
		t.Fatalf("deduct entry lot targets = %s,%s, want %s,%s", history[2].LotID, history[3].LotID, lotA.ID, lotB.ID)
	}
	if got := findLot(t, l, "m1", lotB.ID).Remaining; got != 50 {
		t.Fatalf("late lot remaining after reversal = %d, want 50", got)
	}
}
