package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-crm-02"
)

func edgeLedger(cfg impl.LedgerConfig) *impl.CrmPointLotLedger {
	if cfg.MaxActiveLots == 0 {
		cfg.MaxActiveLots = 16
	}
	if cfg.MaxEntriesPerLot == 0 {
		cfg.MaxEntriesPerLot = 16
	}
	if cfg.PageSize == 0 {
		cfg.PageSize = 4
	}
	if cfg.CompensationTTL == 0 {
		cfg.CompensationTTL = 30 * 24 * time.Hour
	}
	return impl.NewCrmPointLotLedger(cfg)
}

func edgeAccrue(t *testing.T, ledger *impl.CrmPointLotLedger, member string, points int64, effectiveAt, expiresAt time.Time) impl.PointLot {
	t.Helper()
	lot, err := ledger.Accrue(member, points, effectiveAt, expiresAt)
	if err != nil {
		t.Fatalf("accrue: %v", err)
	}
	return lot
}

func TestSameSecondOrderAndClosedCompensation(t *testing.T) {
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	order := edgeLedger(impl.LedgerConfig{})
	first := edgeAccrue(t, order, "m1", 10, effectiveAt, expiresAt)
	second := edgeAccrue(t, order, "m1", 20, effectiveAt, expiresAt)
	entries, err := order.Deduct("m1", 15, effectiveAt.Add(4*24*time.Hour))
	if err != nil {
		t.Fatalf("deduct: %v", err)
	}
	if entries[0].LotID != first.ID || entries[1].LotID != second.ID {
		t.Fatalf("same-second order = %s,%s; want %s,%s", entries[0].LotID, entries[1].LotID, first.ID, second.ID)
	}

	closed := edgeLedger(impl.LedgerConfig{ClosedBefore: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)})
	lot := edgeAccrue(t, closed, "m1", 100, effectiveAt, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if _, err := closed.Deduct("m1", 40, effectiveAt.Add(4*24*time.Hour)); err != nil {
		t.Fatalf("deduct closed member: %v", err)
	}
	result, err := closed.Reverse("m1", lot.ID, 25, effectiveAt.Add(6*24*time.Hour))
	if err != nil {
		t.Fatalf("closed reverse: %v", err)
	}
	if result.Restored || !result.ClosedPeriod || result.CompensationLotID == "" {
		t.Fatalf("closed reverse result = %+v", result)
	}
	original := closed.Lots("m1")[0]
	if original.Remaining != 60 || !original.ExpiresAt.Equal(lot.ExpiresAt) {
		t.Fatalf("closed reverse changed original lot: %+v", original)
	}
	history := closed.History("m1")
	if last := history[len(history)-1]; last.Kind != impl.EntryKindCompensate || last.ClosedPeriod == "" {
		t.Fatalf("closed compensation entry = %+v", last)
	}
}

func TestReverseUnscannedExpiredLot(t *testing.T) {
	ledger := edgeLedger(impl.LedgerConfig{})
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lot := edgeAccrue(t, ledger, "m1", 100, effectiveAt, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	if _, err := ledger.Deduct("m1", 30, effectiveAt.Add(4*24*time.Hour)); err != nil {
		t.Fatalf("deduct: %v", err)
	}
	at := time.Date(2026, 1, 12, 0, 0, 0, 0, time.UTC)
	result, err := ledger.Reverse("m1", lot.ID, 50, at)
	if err != nil {
		t.Fatalf("reverse unscanned expired lot: %v", err)
	}
	if result.Restored || result.CompensationLotID == "" {
		t.Fatalf("reverse result = %+v", result)
	}
	original := ledger.Lots("m1")[0]
	if original.Status != impl.LotStatusExpired || original.Remaining != 0 {
		t.Fatalf("unscanned expired original = %+v", original)
	}
	if got := ledger.Balance("m1", at); got != 50 {
		t.Fatalf("balance = %d, want 50", got)
	}
}

func TestSnapshotCompensationReplayAndSummary(t *testing.T) {
	ledger := edgeLedger(impl.LedgerConfig{})
	effectiveAt := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	lot := edgeAccrue(t, ledger, "m1", 100, effectiveAt, time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC))
	if _, err := ledger.Deduct("m1", 100, effectiveAt.Add(4*24*time.Hour)); err != nil {
		t.Fatalf("deduct: %v", err)
	}
	at := time.Date(2026, 1, 12, 0, 0, 0, 0, time.UTC)
	result, err := ledger.Reverse("m1", lot.ID, 100, at)
	if err != nil {
		t.Fatalf("reverse: %v", err)
	}
	if result.CompensationLotID == "" {
		t.Fatal("expected compensation lot")
	}
	data, err := ledger.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	restored := edgeLedger(impl.LedgerConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := restored.Reverse("m1", lot.ID, 100, at.Add(time.Hour)); !errors.Is(err, impl.ErrReverseExceeds) {
		t.Fatalf("replayed reverse error = %v, want ErrReverseExceeds", err)
	}
	compensations := 0
	for _, candidate := range restored.Lots("m1") {
		if candidate.Compensation {
			compensations++
		}
	}
	if compensations != 1 {
		t.Fatalf("compensation lot count = %d, want 1", compensations)
	}

	summaryLedger := edgeLedger(impl.LedgerConfig{})
	edgeAccrue(t, summaryLedger, "m2", 10, effectiveAt, time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	edgeAccrue(t, summaryLedger, "m2", 20, effectiveAt, time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	summary := summaryLedger.MemberSummary("m2", effectiveAt.Add(4*24*time.Hour))
	if summary.Balance != 30 || summary.ActiveLots != 2 || summary.ExpiringSoon != 1 {
		t.Fatalf("summary = %+v, want balance 30, 2 active, 1 expiring soon", summary)
	}
}
