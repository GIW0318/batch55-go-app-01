package task

import (
	"errors"
	"testing"
	"time"
)

// This internal test holds the per-serial gate exactly the way TransferOwnership
// holds it while a handover is in progress, giving a deterministic execution
// path for the ErrTransferConflict hard constraint (a black-box test cannot
// pause inside TransferOwnership).
func TestZZInternalTransferConflictGate(t *testing.T) {
	s := NewSupportWarrantyCoverage(WarrantyConfig{
		DefaultWarrantyDays:    365,
		MaxProofsPerSerial:     2,
		MaxExtensionsPerSerial: 2,
	})
	base := time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC)
	if _, err := s.Register("SN-ZZ-GATE", "alice", base.AddDate(0, 0, -30)); err != nil {
		t.Fatalf("Register: %v", err)
	}
	s.SetNow(base.AddDate(0, 0, 5))

	gate := s.serialGate("SN-ZZ-GATE")
	gate.Lock()
	_, err := s.Evaluate("SN-ZZ-GATE", "alice", "FT-ZZ-GATE-BUSY")
	if !errors.Is(err, ErrTransferConflict) {
		t.Fatalf("Evaluate while transfer gate held: err = %v, want ErrTransferConflict", err)
	}
	gate.Unlock()

	decision, err := s.Evaluate("SN-ZZ-GATE", "alice", "FT-ZZ-GATE-OK")
	if err != nil {
		t.Fatalf("Evaluate after gate release: %v", err)
	}
	if decision.State != DecisionStateCovered {
		t.Fatalf("post-gate decision state = %q, want covered (fallback interval)", decision.State)
	}

	// The conflict must not have created a decision for the rejected ticket.
	if _, ok := s.Decision("FT-ZZ-GATE-BUSY"); ok {
		t.Fatal("conflicted evaluation must not be stored in the ledger")
	}
}

// Restore validation must be all-or-nothing at the map swap boundary.
func TestZZInternalRestoreBuildsFreshState(t *testing.T) {
	s := NewSupportWarrantyCoverage(WarrantyConfig{DefaultWarrantyDays: 365, MaxProofsPerSerial: 2, MaxExtensionsPerSerial: 2})
	if _, err := s.Register("SN-ZZ-RESTORE", "alice", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore([]byte(`{"format":"wrong","version":1}`)); !errors.Is(err, ErrBadSnapshot) {
		t.Fatalf("bad restore err = %v, want ErrBadSnapshot", err)
	}
	if _, ok := s.Profile("SN-ZZ-RESTORE"); !ok {
		t.Fatal("existing profile vanished after rejected restore")
	}
}
