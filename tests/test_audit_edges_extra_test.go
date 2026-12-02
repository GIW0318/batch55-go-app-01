package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-02"
)

// TestAuditSortTieBreakAndDeadlineBoundary pins the two deterministic
// ordering rules the audit asks about: equal amounts sort by supplier id,
// and the deadline instant itself is the late boundary.
func TestAuditSortTieBreakAndDeadlineBoundary(t *testing.T) {
	deadline := auditBase.Add(2 * time.Hour)

	tie := auditNewRfq(t, "audit-tie", deadline)
	auditInviteOpen(t, tie, "audit-tie", []string{"gamma", "beta", "alpha"})
	for _, supplier := range []string{"gamma", "beta", "alpha"} {
		auditMustBid(t, tie, "audit-tie", supplier, "L1", 100, auditBase.Add(time.Hour))
	}
	auditClose(t, tie, "audit-tie", deadline)
	line := auditComparisonLine(t, tie, "audit-tie", "L1")
	if len(line.Bids) != 3 {
		t.Fatalf("tie comparison bids = %d, want 3", len(line.Bids))
	}
	wantSuppliers := []string{"alpha", "beta", "gamma"}
	for i, want := range wantSuppliers {
		if line.Bids[i].Supplier != want || line.Bids[i].Amount != 100 {
			t.Fatalf("tie position %d = %s/%d, want %s/100", i, line.Bids[i].Supplier, line.Bids[i].Amount, want)
		}
	}

	boundary := auditNewRfq(t, "audit-boundary", deadline)
	auditInviteOpen(t, boundary, "audit-boundary", []string{"alpha", "beta"})
	if _, err := boundary.SubmitBid("audit-boundary", "alpha", "L1", 100, deadline); !errors.Is(err, impl.ErrBidLate) {
		t.Fatalf("bid exactly at deadline error = %v, want ErrBidLate", err)
	}
	if late := boundary.LateBids("audit-boundary"); len(late) != 1 || late[0].Supplier != "alpha" {
		t.Fatalf("boundary late list = %+v", late)
	}
	before := deadline.Add(-time.Nanosecond)
	bid := auditMustBid(t, boundary, "audit-boundary", "beta", "L1", 100, before)
	if bid.Version != 1 || bid.State != impl.BidStateSubmitted {
		t.Fatalf("bid one nanosecond before deadline = %+v", bid)
	}
}

// TestAuditAdmissionErrorBranches exercises the validation and state gates
// that the original 15 tests do not all reach.
func TestAuditAdmissionErrorBranches(t *testing.T) {
	if _, err := impl.NewProcureRfqAwarder().CreateRfq("x", "t", nil, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("empty lines error = %v, want ErrInvalidLine", err)
	}
	dupLines := []impl.RfqLine{{LineID: "L1"}, {LineID: "L1"}}
	if _, err := impl.NewProcureRfqAwarder().CreateRfq("x", "t", dupLines, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("duplicate lines error = %v, want ErrInvalidLine", err)
	}
	badLineID := []impl.RfqLine{{LineID: ""}}
	if _, err := impl.NewProcureRfqAwarder().CreateRfq("x", "t", badLineID, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidLine) {
		t.Fatalf("blank line id error = %v, want ErrInvalidLine", err)
	}
	awarder := auditNewRfq(t, "audit-dup", auditBase.Add(2*time.Hour))
	if _, err := awarder.CreateRfq("audit-dup", "again", auditLines(), auditBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrRfqExists) {
		t.Fatalf("duplicate rfq error = %v, want ErrRfqExists", err)
	}
	if _, err := awarder.CreateRfq("", "t", auditLines(), auditBase.Add(time.Hour)); err == nil {
		t.Fatal("blank rfq id should be rejected")
	}

	draft := auditNewRfq(t, "audit-draft-gate", auditBase.Add(2*time.Hour))
	if _, err := draft.OpenRfq("missing"); !errors.Is(err, impl.ErrRfqNotFound) {
		t.Fatalf("Open missing rfq error = %v, want ErrRfqNotFound", err)
	}
	if _, err := draft.CloseRfq("audit-draft-gate", auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrRfqNotOpen) {
		t.Fatalf("close draft error = %v, want ErrRfqNotOpen", err)
	}
	if _, err := draft.OpenComparison("audit-draft-gate"); !errors.Is(err, impl.ErrRfqNotClosed) {
		t.Fatalf("comparison in draft error = %v, want ErrRfqNotClosed", err)
	}
	if _, err := draft.AwardLine("audit-draft-gate", "L1", "alpha", auditBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrRfqNotClosed) {
		t.Fatalf("award in draft error = %v, want ErrRfqNotClosed", err)
	}

	awarder = auditNewRfq(t, "audit-edges", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-edges", []string{"alpha", "beta"})
	if _, err := awarder.SubmitBid("audit-edges", "alpha", "NOPE", 100, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("unknown line submit error = %v, want ErrLineNotFound", err)
	}
	if _, err := awarder.SubmitBid("audit-edges", "alpha", "L1", 0, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("zero amount error = %v, want ErrInvalidAmount", err)
	}
	if _, err := awarder.SubmitBid("audit-edges", "alpha", "L1", -5, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidAmount) {
		t.Fatalf("negative amount error = %v, want ErrInvalidAmount", err)
	}
	auditMustBid(t, awarder, "audit-edges", "alpha", "L1", 100, auditBase.Add(time.Hour))
	if _, err := awarder.SubmitBid("audit-edges", "alpha", "L1", 101, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrBidExists) {
		t.Fatalf("second submit error = %v, want ErrBidExists", err)
	}
	if _, err := awarder.ModifyBid("audit-edges", "beta", "L1", 90, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrBidNotFound) {
		t.Fatalf("modify without submit error = %v, want ErrBidNotFound", err)
	}
	if _, err := awarder.BidHistory("audit-edges", "gamma", "L1"); !errors.Is(err, impl.ErrSupplierNotInvited) {
		t.Fatalf("history by outsider error = %v, want ErrSupplierNotInvited", err)
	}
	if _, err := awarder.BidHistory("audit-edges", "alpha", "NOPE"); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("history unknown line error = %v, want ErrLineNotFound", err)
	}
	emptyOwn, err := awarder.SupplierBids("audit-edges", "beta")
	if err != nil || len(emptyOwn) != 0 {
		t.Fatalf("beta own bids = %+v err=%v, want empty", emptyOwn, err)
	}
	emptyHistory, err := awarder.BidHistory("audit-edges", "beta", "L1")
	if err != nil || len(emptyHistory) != 0 {
		t.Fatalf("beta history = %+v err=%v, want empty", emptyHistory, err)
	}

	auditClose(t, awarder, "audit-edges", auditBase.Add(2*time.Hour))
	if _, err := awarder.AwardLine("audit-edges", "NOPE", "alpha", auditBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrLineNotFound) {
		t.Fatalf("award unknown line error = %v, want ErrLineNotFound", err)
	}
	if _, err := awarder.AwardLine("audit-edges", "L1", "beta", auditBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrBidNotFound) {
		t.Fatalf("award supplier without bid error = %v, want ErrBidNotFound", err)
	}
}

// TestAuditEmptySnapshotRoundTrip checks a snapshot of an empty service is
// a valid envelope and restores to an empty usable awarder.
func TestAuditEmptySnapshotRoundTrip(t *testing.T) {
	empty := impl.NewProcureRfqAwarder()
	payload, err := empty.Snapshot()
	if err != nil {
		t.Fatalf("empty Snapshot failed: %v", err)
	}
	restored := impl.NewProcureRfqAwarder()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore empty snapshot failed: %v", err)
	}
	if _, ok := restored.Rfq("anything"); ok {
		t.Fatal("restored empty service should not contain rfqs")
	}
	if _, err := restored.OpenComparison("anything"); !errors.Is(err, impl.ErrRfqNotFound) {
		t.Fatalf("comparison on missing rfq error = %v, want ErrRfqNotFound", err)
	}
}

// TestAuditTimeAndValueCopies ensures returned views are copies the caller
// cannot mutate into the aggregate.
func TestAuditTimeAndValueCopies(t *testing.T) {
	awarder := auditNewRfq(t, "audit-copy", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-copy", []string{"alpha"})
	bid := auditMustBid(t, awarder, "audit-copy", "alpha", "L1", 100, auditBase.Add(time.Hour))
	bid.Amount = 1
	bid.State = impl.BidStateLate
	again, err := awarder.SupplierBids("audit-copy", "alpha")
	if err != nil || again[0].Amount != 100 || again[0].State != impl.BidStateSubmitted {
		t.Fatalf("returned bid mutation leaked into aggregate: %+v err=%v", again, err)
	}
	view, _ := awarder.Rfq("audit-copy")
	view.Suppliers[0] = "tampered"
	view.Lines[0].LineID = "TAMPERED"
	fresh, _ := awarder.Rfq("audit-copy")
	if fresh.Suppliers[0] != "alpha" || fresh.Lines[0].LineID != "L1" {
		t.Fatalf("returned view mutation leaked: %+v", fresh)
	}
}

// TestAuditWithdrawalNotesSurviveSnapshot verifies audit remarks are part
// of the snapshot and remain queryable after restore without changing awards.
func TestAuditWithdrawalNotesSurviveSnapshot(t *testing.T) {
	awarder := auditNewRfq(t, "audit-withdraw-snap", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-withdraw-snap", []string{"alpha", "beta"})
	auditMustBid(t, awarder, "audit-withdraw-snap", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-withdraw-snap", "beta", "L1", 90, auditBase.Add(time.Hour))
	auditClose(t, awarder, "audit-withdraw-snap", auditBase.Add(2*time.Hour))
	if _, err := awarder.AwardLine("audit-withdraw-snap", "L1", "beta", auditBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("AwardLine failed: %v", err)
	}
	note, err := awarder.WithdrawBid("audit-withdraw-snap", "alpha", "L1", auditBase.Add(3*time.Hour+30*time.Minute), "supplier recalls quote after seal")
	if err != nil {
		t.Fatalf("WithdrawBid failed: %v", err)
	}
	payload, err := awarder.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewProcureRfqAwarder()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	notes := restored.WithdrawalNotes("audit-withdraw-snap")
	if len(notes) != 1 || notes[0] != note {
		t.Fatalf("restored withdrawal notes = %+v, want %+v", notes, note)
	}
	awards := restored.Awards("audit-withdraw-snap")
	if len(awards) != 1 || awards[0].Supplier != "beta" || awards[0].Amount != 90 {
		t.Fatalf("award changed by withdrawal/restore: %+v", awards)
	}
	line := auditComparisonLine(t, restored, "audit-withdraw-snap", "L1")
	if line.AwardedTo != "beta" || len(line.Bids) != 2 {
		t.Fatalf("comparison after restore+withdrawal = %+v", line)
	}
}
