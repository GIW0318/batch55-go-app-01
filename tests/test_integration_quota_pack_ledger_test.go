package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-integration-05"
)

var quotaBase = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

func newQuotaBook(t *testing.T) *impl.IntegrationQuotaPackLedger {
	t.Helper()
	return impl.NewIntegrationQuotaPackLedger(30 * time.Minute)
}

func creditPack(t *testing.T, l *impl.IntegrationQuotaPackLedger, packID, clientID string, units int64, expiresAt time.Time) {
	t.Helper()
	if err := l.CreditPack(packID, clientID, units, expiresAt); err != nil {
		t.Fatalf("CreditPack(%s): %v", packID, err)
	}
}

func reserveCall(t *testing.T, l *impl.IntegrationQuotaPackLedger, callID, clientID string, declared int64, at time.Time) impl.Reservation {
	t.Helper()
	reservation, err := l.Reserve(callID, clientID, declared, at)
	if err != nil {
		t.Fatalf("Reserve(%s): %v", callID, err)
	}
	return reservation
}

func TestCreditPackMakesUnitsAvailable(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	available, err := l.AvailableUnits("client-a", quotaBase)
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 100 {
		t.Fatalf("available = %d, want 100", available)
	}
	balance, err := l.PackBalance("p1")
	if err != nil {
		t.Fatalf("PackBalance: %v", err)
	}
	if balance.Units != 100 || balance.Used != 0 || balance.Reserved != 0 || balance.Available != 100 {
		t.Fatalf("pack balance = %+v, want 100/0/0/100", balance)
	}
	if balance.Status != impl.PackActive {
		t.Fatalf("pack status = %q, want %q", balance.Status, impl.PackActive)
	}
}

func TestReserveHoldsDeclaredUnits(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reservation := reserveCall(t, l, "c1", "client-a", 60, quotaBase.Add(time.Minute))
	if reservation.Status != impl.ReservationReserved || reservation.Declared != 60 {
		t.Fatalf("reservation = %+v, want reserved declared 60", reservation)
	}
	if len(reservation.Allocations) != 1 || reservation.Allocations[0].PackID != "p1" || reservation.Allocations[0].Units != 60 {
		t.Fatalf("allocations = %+v, want 60 from p1", reservation.Allocations)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 40 {
		t.Fatalf("available = %d, want 40", available)
	}
	balance, err := l.PackBalance("p1")
	if err != nil {
		t.Fatalf("PackBalance: %v", err)
	}
	if balance.Reserved != 60 || balance.Used != 0 {
		t.Fatalf("pack balance = %+v, want reserved 60 used 0", balance)
	}
}

func TestSettleBelowDeclaredRefundsDifference(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 60, quotaBase.Add(time.Minute))
	settlement, err := l.Settle("c1", 50, quotaBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if settlement.Refunded != 10 || settlement.Extra != 0 || settlement.Actual != 50 {
		t.Fatalf("settlement = %+v, want actual 50 refunded 10", settlement)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 50 {
		t.Fatalf("available = %d, want 50", available)
	}
	entries, err := l.Ledger("client-a")
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	if len(entries) != 1 || entries[0].Units != 50 || entries[0].Status != impl.LedgerSettled {
		t.Fatalf("ledger = %+v, want one settled entry of 50", entries)
	}
}

func TestSettleAboveDeclaredChargesExtra(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 40, quotaBase.Add(time.Minute))
	settlement, err := l.Settle("c1", 60, quotaBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	if settlement.Extra != 20 || settlement.Refunded != 0 || settlement.Actual != 60 {
		t.Fatalf("settlement = %+v, want actual 60 extra 20", settlement)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 40 {
		t.Fatalf("available = %d, want 40", available)
	}
}

func TestSettleTwiceIsIdempotent(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 40, quotaBase.Add(time.Minute))
	first, err := l.Settle("c1", 40, quotaBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("first Settle: %v", err)
	}
	second, err := l.Settle("c1", 40, quotaBase.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("second Settle: %v", err)
	}
	if first != second {
		t.Fatalf("second settlement = %+v, want identical to %+v", second, first)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 60 {
		t.Fatalf("available = %d, want 60", available)
	}
	entries, err := l.Ledger("client-a")
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("ledger entries = %d, want 1", len(entries))
	}
}

func TestReleaseReturnsUnitsToOriginalPack(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 60, quotaBase.Add(time.Minute))
	if err := l.Release("c1", quotaBase.Add(2*time.Minute)); err != nil {
		t.Fatalf("Release: %v", err)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 100 {
		t.Fatalf("available = %d, want 100", available)
	}
	reservation, err := l.Reservation("c1")
	if err != nil {
		t.Fatalf("Reservation: %v", err)
	}
	if reservation.Status != impl.ReservationReleased {
		t.Fatalf("reservation status = %q, want %q", reservation.Status, impl.ReservationReleased)
	}
	entries, err := l.Ledger("client-a")
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	if len(entries) != 1 || entries[0].Status != impl.LedgerReleased || entries[0].Units != 0 {
		t.Fatalf("ledger = %+v, want one released zero-unit entry", entries)
	}
}

func TestReleaseTwiceDoesNotDoubleRefund(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 60, quotaBase.Add(time.Minute))
	if err := l.Release("c1", quotaBase.Add(2*time.Minute)); err != nil {
		t.Fatalf("first Release: %v", err)
	}
	if err := l.Release("c1", quotaBase.Add(3*time.Minute)); err != nil {
		t.Fatalf("second Release: %v", err)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 100 {
		t.Fatalf("available = %d, want 100", available)
	}
	entries, err := l.Ledger("client-a")
	if err != nil {
		t.Fatalf("Ledger: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("ledger entries = %d, want 1", len(entries))
	}
}

func TestReserveInsufficientQuotaIsAtomic(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	_, err := l.Reserve("c1", "client-a", 101, quotaBase.Add(time.Minute))
	if !errors.Is(err, impl.ErrInsufficientQuota) {
		t.Fatalf("Reserve error = %v, want ErrInsufficientQuota", err)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 100 {
		t.Fatalf("available = %d, want unchanged 100", available)
	}
	balance, err := l.PackBalance("p1")
	if err != nil {
		t.Fatalf("PackBalance: %v", err)
	}
	if balance.Reserved != 0 {
		t.Fatalf("reserved = %d, want 0", balance.Reserved)
	}
	if _, err := l.Reservation("c1"); !errors.Is(err, impl.ErrReservationNotFound) {
		t.Fatalf("Reservation error = %v, want ErrReservationNotFound", err)
	}
}

func TestExpiredPackRejectsNewReservation(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(time.Hour))
	expired, err := l.ExpirePacks(quotaBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("ExpirePacks: %v", err)
	}
	if len(expired) != 1 || expired[0] != "p1" {
		t.Fatalf("expired packs = %v, want [p1]", expired)
	}
	status, err := l.PackStatus("p1")
	if err != nil {
		t.Fatalf("PackStatus: %v", err)
	}
	if status != impl.PackExpired {
		t.Fatalf("pack status = %q, want %q", status, impl.PackExpired)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 0 {
		t.Fatalf("available = %d, want 0 after expiry", available)
	}
	_, err = l.Reserve("c1", "client-a", 1, quotaBase.Add(time.Hour))
	if !errors.Is(err, impl.ErrInsufficientQuota) {
		t.Fatalf("Reserve error = %v, want ErrInsufficientQuota", err)
	}
}

func TestDeductionUsesEarliestExpiryFirst(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "late", "client-a", 100, quotaBase.Add(2*time.Hour))
	creditPack(t, l, "early", "client-a", 100, quotaBase.Add(time.Hour))
	first := reserveCall(t, l, "c1", "client-a", 100, quotaBase.Add(time.Minute))
	if len(first.Allocations) != 1 || first.Allocations[0].PackID != "early" {
		t.Fatalf("first allocations = %+v, want early pack", first.Allocations)
	}
	if _, err := l.Settle("c1", 100, quotaBase.Add(2*time.Minute)); err != nil {
		t.Fatalf("Settle c1: %v", err)
	}
	second := reserveCall(t, l, "c2", "client-a", 100, quotaBase.Add(3*time.Minute))
	if len(second.Allocations) != 1 || second.Allocations[0].PackID != "late" {
		t.Fatalf("second allocations = %+v, want late pack", second.Allocations)
	}
}

func TestReapTimedOutReleasesReservation(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 60, quotaBase)
	reaped, err := l.ReapTimedOut(quotaBase.Add(31 * time.Minute))
	if err != nil {
		t.Fatalf("ReapTimedOut: %v", err)
	}
	if len(reaped) != 1 || reaped[0] != "c1" {
		t.Fatalf("reaped = %v, want [c1]", reaped)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(32*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 100 {
		t.Fatalf("available = %d, want 100", available)
	}
	reservation, err := l.Reservation("c1")
	if err != nil {
		t.Fatalf("Reservation: %v", err)
	}
	if reservation.Status != impl.ReservationTimedOut {
		t.Fatalf("reservation status = %q, want %q", reservation.Status, impl.ReservationTimedOut)
	}
}

func TestReapBeforeTimeoutKeepsReservation(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 60, quotaBase)
	reaped, err := l.ReapTimedOut(quotaBase.Add(29 * time.Minute))
	if err != nil {
		t.Fatalf("ReapTimedOut: %v", err)
	}
	if len(reaped) != 0 {
		t.Fatalf("reaped = %v, want none", reaped)
	}
	available, err := l.AvailableUnits("client-a", quotaBase.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 40 {
		t.Fatalf("available = %d, want 40", available)
	}
}

func TestUnknownClientAndPackRejected(t *testing.T) {
	l := newQuotaBook(t)
	if _, err := l.AvailableUnits("nobody", quotaBase); !errors.Is(err, impl.ErrClientNotFound) {
		t.Fatalf("AvailableUnits error = %v, want ErrClientNotFound", err)
	}
	if _, err := l.PackBalance("missing"); !errors.Is(err, impl.ErrPackNotFound) {
		t.Fatalf("PackBalance error = %v, want ErrPackNotFound", err)
	}
}

func TestDuplicatePackCreditRejected(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	err := l.CreditPack("p1", "client-a", 50, quotaBase.Add(48*time.Hour))
	if !errors.Is(err, impl.ErrPackExists) {
		t.Fatalf("CreditPack error = %v, want ErrPackExists", err)
	}
	available, err := l.AvailableUnits("client-a", quotaBase)
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 100 {
		t.Fatalf("available = %d, want unchanged 100", available)
	}
}

func TestSnapshotRestorePreservesReservation(t *testing.T) {
	l := newQuotaBook(t)
	creditPack(t, l, "p1", "client-a", 100, quotaBase.Add(24*time.Hour))
	reserveCall(t, l, "c1", "client-a", 60, quotaBase.Add(time.Minute))
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewIntegrationQuotaPackLedger(30 * time.Minute)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	available, err := restored.AvailableUnits("client-a", quotaBase.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("AvailableUnits: %v", err)
	}
	if available != 40 {
		t.Fatalf("available = %d, want 40", available)
	}
	balance, err := restored.PackBalance("p1")
	if err != nil {
		t.Fatalf("PackBalance: %v", err)
	}
	if balance.Reserved != 60 {
		t.Fatalf("reserved = %d, want 60", balance.Reserved)
	}
	if _, err := restored.Settle("c1", 60, quotaBase.Add(3*time.Minute)); err != nil {
		t.Fatalf("Settle after restore: %v", err)
	}
}
