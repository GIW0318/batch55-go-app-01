package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-02"
)

var auditBase = time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)

func auditLines() []impl.RfqLine {
	return []impl.RfqLine{
		{LineID: "L1", Description: "Cat6 cable", Quantity: 100},
		{LineID: "L2", Description: "Patch panel", Quantity: 8},
	}
}

func auditNewRfq(t *testing.T, id string, deadline time.Time) *impl.ProcureRfqAwarder {
	t.Helper()
	awarder := impl.NewProcureRfqAwarder()
	if _, err := awarder.CreateRfq(id, "Network device refresh", auditLines(), deadline); err != nil {
		t.Fatalf("CreateRfq(%s) failed: %v", id, err)
	}
	return awarder
}

func auditInviteOpen(t *testing.T, awarder *impl.ProcureRfqAwarder, id string, suppliers []string) {
	t.Helper()
	if err := awarder.InviteSuppliers(id, suppliers); err != nil {
		t.Fatalf("InviteSuppliers failed: %v", err)
	}
	if _, err := awarder.OpenRfq(id); err != nil {
		t.Fatalf("OpenRfq failed: %v", err)
	}
}

func auditMustBid(t *testing.T, awarder *impl.ProcureRfqAwarder, id, supplier, line string, amount int64, at time.Time) impl.BidView {
	t.Helper()
	bid, err := awarder.SubmitBid(id, supplier, line, amount, at)
	if err != nil {
		t.Fatalf("SubmitBid(%s,%s,%s,%d) failed: %v", id, supplier, line, amount, err)
	}
	return bid
}

func auditMustModify(t *testing.T, awarder *impl.ProcureRfqAwarder, id, supplier, line string, amount int64, at time.Time) impl.BidView {
	t.Helper()
	bid, err := awarder.ModifyBid(id, supplier, line, amount, at)
	if err != nil {
		t.Fatalf("ModifyBid(%s,%s,%s,%d) failed: %v", id, supplier, line, amount, err)
	}
	return bid
}

func auditClose(t *testing.T, awarder *impl.ProcureRfqAwarder, id string, at time.Time) {
	t.Helper()
	if _, err := awarder.CloseRfq(id, at); err != nil {
		t.Fatalf("CloseRfq failed: %v", err)
	}
}

func auditComparisonLine(t *testing.T, awarder *impl.ProcureRfqAwarder, id, lineID string) impl.LineComparison {
	t.Helper()
	comparisons, err := awarder.OpenComparison(id)
	if err != nil {
		t.Fatalf("OpenComparison failed: %v", err)
	}
	for _, comparison := range comparisons {
		if comparison.LineID == lineID {
			return comparison
		}
	}
	t.Fatalf("line %s missing from comparison", lineID)
	return impl.LineComparison{}
}

// TestAuditFourSuppliersSealedThenComparison reproduces the audit page:
// before close each supplier sees only its own latest quote; after close the
// per-line comparison lists every supplier's newest version sorted by price.
func TestAuditFourSuppliersSealedThenComparison(t *testing.T) {
	awarder := auditNewRfq(t, "audit-4", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-4", []string{"alpha", "beta", "gamma", "delta"})

	auditMustBid(t, awarder, "audit-4", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditMustModify(t, awarder, "audit-4", "alpha", "L1", 99, auditBase.Add(70*time.Minute))
	auditMustModify(t, awarder, "audit-4", "alpha", "L1", 97, auditBase.Add(80*time.Minute))
	alphaLatest := auditMustModify(t, awarder, "audit-4", "alpha", "L1", 95, auditBase.Add(90*time.Minute))
	if alphaLatest.Version != 4 || alphaLatest.State != impl.BidStateSubmitted {
		t.Fatalf("alpha latest = %+v, want v4 submitted", alphaLatest)
	}
	auditMustBid(t, awarder, "audit-4", "beta", "L1", 90, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-4", "gamma", "L1", 85, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-4", "delta", "L1", 88, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-4", "alpha", "L2", 200, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-4", "beta", "L2", 180, auditBase.Add(time.Hour))

	own, err := awarder.SupplierBids("audit-4", "alpha")
	if err != nil {
		t.Fatalf("SupplierBids alpha failed: %v", err)
	}
	if len(own) != 2 {
		t.Fatalf("alpha visible bids = %d, want one latest per line (2)", len(own))
	}
	for _, bid := range own {
		if bid.Supplier != "alpha" {
			t.Fatalf("sealed query leaked supplier %q", bid.Supplier)
		}
	}
	l1 := own[0]
	if l1.LineID != "L1" || l1.Amount != 95 || l1.Version != 4 {
		t.Fatalf("alpha L1 view = %+v, want L1 v4 amount 95", l1)
	}
	if _, err := awarder.SupplierBids("audit-4", "epsilon"); !errors.Is(err, impl.ErrSupplierNotInvited) {
		t.Fatalf("query by outsider error = %v, want ErrSupplierNotInvited", err)
	}
	if _, err := awarder.OpenComparison("audit-4"); !errors.Is(err, impl.ErrRfqNotClosed) {
		t.Fatalf("pre-close comparison error = %v, want ErrRfqNotClosed", err)
	}
	history, err := awarder.BidHistory("audit-4", "alpha", "L1")
	if err != nil || len(history) != 4 {
		t.Fatalf("alpha L1 history len=%d err=%v, want 4 versions", len(history), err)
	}
	for i, wantAmount := range []int64{100, 99, 97, 95} {
		if history[i].Version != i+1 || history[i].Amount != wantAmount {
			t.Fatalf("history[%d] = v%d amount %d, want v%d amount %d", i, history[i].Version, history[i].Amount, i+1, wantAmount)
		}
	}
	if history[0].State != impl.BidStateSuperseded || history[3].State != impl.BidStateSubmitted {
		t.Fatalf("history states = %q,%q; want superseded then submitted", history[0].State, history[3].State)
	}

	auditClose(t, awarder, "audit-4", auditBase.Add(2*time.Hour))
	line1 := auditComparisonLine(t, awarder, "audit-4", "L1")
	if len(line1.Bids) != 4 {
		t.Fatalf("L1 comparison bids = %d, want 4 latest bids", len(line1.Bids))
	}
	wantOrder := []struct {
		supplier string
		amount   int64
		version  int
	}{
		{"gamma", 85, 1},
		{"delta", 88, 1},
		{"beta", 90, 1},
		{"alpha", 95, 4},
	}
	for i, want := range wantOrder {
		got := line1.Bids[i]
		if got.Supplier != want.supplier || got.Amount != want.amount || got.Version != want.version {
			t.Fatalf("sort position %d = %s/%d/v%d, want %s/%d/v%d", i, got.Supplier, got.Amount, got.Version, want.supplier, want.amount, want.version)
		}
	}
	line2 := auditComparisonLine(t, awarder, "audit-4", "L2")
	if len(line2.Bids) != 2 || line2.Bids[0].Supplier != "beta" || line2.Bids[0].Amount != 180 {
		t.Fatalf("L2 comparison = %+v, want beta 180 first", line2.Bids)
	}

	award1, err := awarder.AwardLine("audit-4", "L1", "gamma", auditBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("AwardLine L1 gamma failed: %v", err)
	}
	if award1.Amount != 85 || award1.Version != 1 {
		t.Fatalf("L1 award = %+v, want gamma 85 v1", award1)
	}
	view, _ := awarder.Rfq("audit-4")
	if view.State != impl.RfqStateClosed {
		t.Fatalf("state after one line award = %q, want closed", view.State)
	}
	award2, err := awarder.AwardLine("audit-4", "L2", "beta", auditBase.Add(3*time.Hour+30*time.Minute))
	if err != nil {
		t.Fatalf("AwardLine L2 beta failed: %v", err)
	}
	if award2.Amount != 180 {
		t.Fatalf("L2 award amount = %d, want 180", award2.Amount)
	}
	view, _ = awarder.Rfq("audit-4")
	if view.State != impl.RfqStateAwarded {
		t.Fatalf("state after all lines awarded = %q, want awarded", view.State)
	}
	awards := awarder.Awards("audit-4")
	if len(awards) != 2 || awards[0].LineID != "L1" || awards[1].LineID != "L2" {
		t.Fatalf("awards = %+v, want L1 then L2", awards)
	}
}

// TestAuditAwardUsesLatestVersion proves the award records the newest
// version amount, not the first quote amount from the audit story.
func TestAuditAwardUsesLatestVersion(t *testing.T) {
	awarder := auditNewRfq(t, "audit-version", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-version", []string{"alpha", "beta"})
	auditMustBid(t, awarder, "audit-version", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditMustModify(t, awarder, "audit-version", "alpha", "L1", 90, auditBase.Add(80*time.Minute))
	auditMustModify(t, awarder, "audit-version", "alpha", "L1", 80, auditBase.Add(90*time.Minute))
	auditMustBid(t, awarder, "audit-version", "beta", "L1", 95, auditBase.Add(time.Hour))
	auditClose(t, awarder, "audit-version", auditBase.Add(2*time.Hour))

	record, err := awarder.AwardLine("audit-version", "L1", "alpha", auditBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("AwardLine failed: %v", err)
	}
	if record.Amount != 80 || record.Version != 3 {
		t.Fatalf("award = amount %d version %d, want latest v3 at 80", record.Amount, record.Version)
	}
	line := auditComparisonLine(t, awarder, "audit-version", "L1")
	if line.Bids[0].Supplier != "alpha" || line.Bids[0].Amount != 80 || line.Bids[0].Version != 3 {
		t.Fatalf("comparison leader = %+v, want alpha v3 80", line.Bids[0])
	}
}

// TestAuditAwardUniqueness combines the duplicate-same and second-supplier
// cases in one line history.
func TestAuditAwardUniqueness(t *testing.T) {
	awarder := auditNewRfq(t, "audit-award", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-award", []string{"alpha", "beta"})
	auditMustBid(t, awarder, "audit-award", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-award", "beta", "L1", 90, auditBase.Add(time.Hour))
	auditClose(t, awarder, "audit-award", auditBase.Add(2*time.Hour))

	first, err := awarder.AwardLine("audit-award", "L1", "alpha", auditBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("first award failed: %v", err)
	}
	again, err := awarder.AwardLine("audit-award", "L1", "alpha", auditBase.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("duplicate same-supplier award failed: %v", err)
	}
	if again != first {
		t.Fatalf("duplicate award = %+v, want identical first record %+v", again, first)
	}
	if _, err := awarder.AwardLine("audit-award", "L1", "beta", auditBase.Add(5*time.Hour)); !errors.Is(err, impl.ErrLineAlreadyAwarded) {
		t.Fatalf("second supplier award error = %v, want ErrLineAlreadyAwarded", err)
	}
	if got := awarder.Awards("audit-award"); len(got) != 1 {
		t.Fatalf("award count = %d, want exactly 1", len(got))
	}
	line := auditComparisonLine(t, awarder, "audit-award", "L1")
	if line.AwardedTo != "alpha" {
		t.Fatalf("AwardedTo = %q, want alpha", line.AwardedTo)
	}
}

// TestAuditLateChainFreezeAndWithdrawal covers both manifest blind spots:
// post-close writes become late without touching the version chain, and a
// post-deadline withdrawal is a note only.
func TestAuditLateChainFreezeAndWithdrawal(t *testing.T) {
	awarder := auditNewRfq(t, "audit-late", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-late", []string{"alpha", "beta", "gamma"})
	auditMustBid(t, awarder, "audit-late", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditMustModify(t, awarder, "audit-late", "alpha", "L1", 95, auditBase.Add(90*time.Minute))
	auditClose(t, awarder, "audit-late", auditBase.Add(2*time.Hour))

	late, err := awarder.SubmitBid("audit-late", "gamma", "L1", 50, auditBase.Add(2*time.Hour+time.Minute))
	if !errors.Is(err, impl.ErrBidLate) {
		t.Fatalf("late submit error = %v, want ErrBidLate", err)
	}
	if late.State != impl.BidStateLate || late.Amount != 50 {
		t.Fatalf("late view = %+v, want gamma/50/late", late)
	}

	if _, err := awarder.ModifyBid("audit-late", "alpha", "L1", 90, auditBase.Add(2*time.Hour+5*time.Minute)); !errors.Is(err, impl.ErrBidLate) {
		t.Fatalf("post-close modify error = %v, want ErrBidLate", err)
	}
	history, err := awarder.BidHistory("audit-late", "alpha", "L1")
	if err != nil || len(history) != 2 {
		t.Fatalf("alpha history len=%d err=%v, chain must stay at 2 versions", len(history), err)
	}
	if history[1].Amount != 95 || history[1].Version != 2 || history[1].State != impl.BidStateSubmitted {
		t.Fatalf("alpha chain head = %+v, want v2/95/submitted unchanged", history[1])
	}

	note, err := awarder.WithdrawBid("audit-late", "alpha", "L1", auditBase.Add(3*time.Hour), "budget frozen, withdraw quote")
	if err != nil {
		t.Fatalf("WithdrawBid failed: %v", err)
	}
	if note.Supplier != "alpha" || note.Reason == "" {
		t.Fatalf("withdrawal note = %+v", note)
	}
	notes := awarder.WithdrawalNotes("audit-late")
	if len(notes) != 1 || notes[0].LineID != "L1" {
		t.Fatalf("withdrawal notes = %+v", notes)
	}

	line := auditComparisonLine(t, awarder, "audit-late", "L1")
	if len(line.Bids) != 1 || line.Bids[0].Supplier != "alpha" || line.Bids[0].Amount != 95 {
		t.Fatalf("comparison after withdrawal = %+v, want alpha v2 95 untouched", line.Bids)
	}
	record, err := awarder.AwardLine("audit-late", "L1", "alpha", auditBase.Add(3*time.Hour+30*time.Minute))
	if err != nil {
		t.Fatalf("AwardLine after withdrawal failed: %v", err)
	}
	if record.Amount != 95 || record.Version != 2 {
		t.Fatalf("award after withdrawal = %+v, want alpha v2 95", record)
	}

	if _, err := awarder.ModifyBid("audit-late", "alpha", "L1", 80, auditBase.Add(4*time.Hour)); !errors.Is(err, impl.ErrBidLate) {
		t.Fatalf("post-award modify error = %v, want ErrBidLate", err)
	}
	history, _ = awarder.BidHistory("audit-late", "alpha", "L1")
	if len(history) != 2 || history[1].Amount != 95 {
		t.Fatalf("awarded chain changed: %+v", history)
	}
	lateList := awarder.LateBids("audit-late")
	if len(lateList) != 3 {
		t.Fatalf("late list len = %d, want gamma submit + two alpha modify attempts", len(lateList))
	}
	wantLateAmounts := []int64{50, 90, 80}
	for i, wantAmount := range wantLateAmounts {
		if lateList[i].State != impl.BidStateLate || lateList[i].Amount != wantAmount {
			t.Fatalf("late[%d] = %+v, want late amount %d", i, lateList[i], wantAmount)
		}
	}
}

// TestAuditCancelFreezesAllWritesButKeepsLate proves cancellation rejects
// bid/comparison/award/invite while the late list survives.
func TestAuditCancelFreezesAllWritesButKeepsLate(t *testing.T) {
	awarder := auditNewRfq(t, "audit-cancel", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-cancel", []string{"alpha", "gamma"})
	auditMustBid(t, awarder, "audit-cancel", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditClose(t, awarder, "audit-cancel", auditBase.Add(2*time.Hour))
	if _, err := awarder.SubmitBid("audit-cancel", "gamma", "L1", 50, auditBase.Add(2*time.Hour+time.Minute)); !errors.Is(err, impl.ErrBidLate) {
		t.Fatalf("late submit error = %v", err)
	}
	if err := awarder.CancelRfq("audit-cancel"); err != nil {
		t.Fatalf("CancelRfq failed: %v", err)
	}
	view, ok := awarder.Rfq("audit-cancel")
	if !ok || view.State != impl.RfqStateCancelled {
		t.Fatalf("rfq view = %+v ok=%v, want cancelled", view, ok)
	}
	if late := awarder.LateBids("audit-cancel"); len(late) != 1 {
		t.Fatalf("late list after cancel = %d, want 1 retained", len(late))
	}
	if _, err := awarder.OpenComparison("audit-cancel"); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("comparison after cancel error = %v, want ErrRfqCancelled", err)
	}
	if _, err := awarder.AwardLine("audit-cancel", "L1", "alpha", auditBase.Add(3*time.Hour)); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("award after cancel error = %v, want ErrRfqCancelled", err)
	}
	if _, err := awarder.SubmitBid("audit-cancel", "alpha", "L1", 90, auditBase.Add(time.Hour)); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("submit after cancel error = %v, want ErrRfqCancelled", err)
	}
	if _, err := awarder.ModifyBid("audit-cancel", "alpha", "L1", 90, auditBase.Add(90*time.Minute)); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("modify after cancel error = %v, want ErrRfqCancelled", err)
	}
	if err := awarder.InviteSuppliers("audit-cancel", []string{"delta"}); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("invite after cancel error = %v, want ErrRfqCancelled", err)
	}
	if err := awarder.CancelRfq("audit-cancel"); err != nil {
		t.Fatalf("idempotent cancel failed: %v", err)
	}

	payload, err := awarder.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot after cancel failed: %v", err)
	}
	restored := impl.NewProcureRfqAwarder()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore cancelled snapshot failed: %v", err)
	}
	if late := restored.LateBids("audit-cancel"); len(late) != 1 {
		t.Fatalf("restored late list = %d, want 1", len(late))
	}
	if _, err := restored.OpenComparison("audit-cancel"); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("restored comparison error = %v, want ErrRfqCancelled", err)
	}
}

// TestAuditSnapshotRestoreAwardRecheck verifies the post-restore award
// lookup record, continuation of the workflow and corrupted payload handling.
func TestAuditSnapshotRestoreAwardRecheck(t *testing.T) {
	awarder := auditNewRfq(t, "audit-snap", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-snap", []string{"alpha", "beta", "gamma", "delta"})
	auditMustBid(t, awarder, "audit-snap", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditMustModify(t, awarder, "audit-snap", "alpha", "L1", 96, auditBase.Add(80*time.Minute))
	auditMustModify(t, awarder, "audit-snap", "alpha", "L1", 92, auditBase.Add(90*time.Minute))
	auditMustBid(t, awarder, "audit-snap", "beta", "L1", 90, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-snap", "alpha", "L2", 210, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-snap", "beta", "L2", 190, auditBase.Add(time.Hour))
	auditClose(t, awarder, "audit-snap", auditBase.Add(2*time.Hour))
	if _, err := awarder.SubmitBid("audit-snap", "gamma", "L1", 40, auditBase.Add(2*time.Hour+time.Minute)); !errors.Is(err, impl.ErrBidLate) {
		t.Fatalf("late bid error = %v", err)
	}
	firstAward, err := awarder.AwardLine("audit-snap", "L1", "beta", auditBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("AwardLine L1 failed: %v", err)
	}
	if firstAward.Amount != 90 || firstAward.Version != 1 {
		t.Fatalf("first award = %+v, want beta 90 v1", firstAward)
	}

	payload, err := awarder.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewProcureRfqAwarder()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	view, ok := restored.Rfq("audit-snap")
	if !ok || view.State != impl.RfqStateClosed || len(view.Lines) != 2 || len(view.Suppliers) != 4 {
		t.Fatalf("restored rfq view = %+v ok=%v", view, ok)
	}
	awards := restored.Awards("audit-snap")
	if len(awards) != 1 || awards[0] != firstAward {
		t.Fatalf("restored awards = %+v, want exactly %+v", awards, firstAward)
	}
	if late := restored.LateBids("audit-snap"); len(late) != 1 || late[0].Supplier != "gamma" {
		t.Fatalf("restored late = %+v", late)
	}
	history, err := restored.BidHistory("audit-snap", "alpha", "L1")
	if err != nil || len(history) != 3 || history[2].Amount != 92 {
		t.Fatalf("restored history = %+v err=%v", history, err)
	}
	line1 := auditComparisonLine(t, restored, "audit-snap", "L1")
	if len(line1.Bids) != 2 || line1.Bids[0].Supplier != "beta" || line1.Bids[0].Amount != 90 {
		t.Fatalf("restored L1 comparison = %+v", line1.Bids)
	}
	if line1.AwardedTo != "beta" {
		t.Fatalf("restored AwardedTo = %q, want beta", line1.AwardedTo)
	}

	secondAward, err := restored.AwardLine("audit-snap", "L2", "beta", auditBase.Add(3*time.Hour+30*time.Minute))
	if err != nil {
		t.Fatalf("post-restore AwardLine L2 failed: %v", err)
	}
	if secondAward.Amount != 190 {
		t.Fatalf("L2 award = %+v, want beta 190", secondAward)
	}
	view, _ = restored.Rfq("audit-snap")
	if view.State != impl.RfqStateAwarded {
		t.Fatalf("restored workflow state = %q, want awarded", view.State)
	}

	payload2, err := restored.Snapshot()
	if err != nil {
		t.Fatalf("second Snapshot failed: %v", err)
	}
	again := impl.NewProcureRfqAwarder()
	if err := again.Restore(payload2); err != nil {
		t.Fatalf("second Restore failed: %v", err)
	}
	if got := again.Awards("audit-snap"); len(got) != 2 || got[0] != firstAward || got[1].LineID != "L2" {
		t.Fatalf("second restore awards = %+v", got)
	}
	dup, err := again.AwardLine("audit-snap", "L1", "beta", auditBase.Add(5*time.Hour))
	if err != nil || dup != firstAward {
		t.Fatalf("post-restore duplicate award = %+v err=%v, want first record", dup, err)
	}

	for _, corrupt := range [][]byte{
		nil,
		[]byte("not-json"),
		[]byte(`{"version":99,"rfqs":[]}`),
		[]byte(`{"version":1,"rfqs":[{"rfq_id":"bad","state":"draft","lines":[]}]}`),
		[]byte(`{"version":1,"rfqs":[{"rfq_id":"bad","state":"draft","lines":[{"LineID":"L1"}],"awards":[{"LineID":"L1"},{"LineID":"L1"}]}]}`),
	} {
		if err := restored.Restore(corrupt); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", string(corrupt), err)
		}
	}
	if got := restored.Awards("audit-snap"); len(got) != 2 {
		t.Fatalf("live state mutated by failed Restore: awards=%d, want 2", len(got))
	}
}

// TestAuditSupplierRosterRules covers dedup, the 50 cap and state gates.
func TestAuditSupplierRosterRules(t *testing.T) {
	awarder := auditNewRfq(t, "audit-roster", auditBase.Add(time.Hour))
	if err := awarder.InviteSuppliers("audit-roster", []string{"a", "a", "b", "b", "c"}); err != nil {
		t.Fatalf("dedup invite failed: %v", err)
	}
	view, _ := awarder.Rfq("audit-roster")
	if fmt.Sprintf("%v", view.Suppliers) != "[a b c]" {
		t.Fatalf("suppliers = %v, want [a b c] in first-seen order", view.Suppliers)
	}
	extra := make([]string, 47)
	for i := range extra {
		extra[i] = fmt.Sprintf("d%02d", i)
	}
	if err := awarder.InviteSuppliers("audit-roster", extra); err != nil {
		t.Fatalf("invite to exactly 50 failed: %v", err)
	}
	if err := awarder.InviteSuppliers("audit-roster", []string{"zzz"}); !errors.Is(err, impl.ErrSupplierLimit) {
		t.Fatalf("51st supplier error = %v, want ErrSupplierLimit", err)
	}
	view, _ = awarder.Rfq("audit-roster")
	if len(view.Suppliers) != impl.MaxSuppliers {
		t.Fatalf("roster size = %d, want %d after rejected overflow", len(view.Suppliers), impl.MaxSuppliers)
	}

	closed := auditNewRfq(t, "audit-roster-closed", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, closed, "audit-roster-closed", []string{"a"})
	auditClose(t, closed, "audit-roster-closed", auditBase.Add(2*time.Hour))
	if err := closed.InviteSuppliers("audit-roster-closed", []string{"b"}); !errors.Is(err, impl.ErrRfqNotOpen) {
		t.Fatalf("invite after close error = %v, want ErrRfqNotOpen", err)
	}
	if _, err := closed.OpenRfq("audit-roster-closed"); !errors.Is(err, impl.ErrRfqNotOpen) {
		t.Fatalf("reopen closed error = %v, want ErrRfqNotOpen", err)
	}

	cancelled := auditNewRfq(t, "audit-roster-cancel", auditBase.Add(2*time.Hour))
	if err := cancelled.CancelRfq("audit-roster-cancel"); err != nil {
		t.Fatalf("cancel draft failed: %v", err)
	}
	if err := cancelled.InviteSuppliers("audit-roster-cancel", []string{"a"}); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("invite cancelled error = %v, want ErrRfqCancelled", err)
	}
}

// TestAuditConcurrentAwardSingleWinner hammers the same line from many
// goroutines while snapshots run; the line must end with exactly one award.
func TestAuditConcurrentAwardSingleWinner(t *testing.T) {
	awarder := auditNewRfq(t, "audit-race", auditBase.Add(2*time.Hour))
	suppliers := make([]string, 20)
	for i := range suppliers {
		suppliers[i] = fmt.Sprintf("s%02d", i)
	}
	auditInviteOpen(t, awarder, "audit-race", suppliers)
	for i, supplier := range suppliers {
		auditMustBid(t, awarder, "audit-race", supplier, "L1", int64(100+i), auditBase.Add(time.Hour))
	}
	auditClose(t, awarder, "audit-race", auditBase.Add(2*time.Hour))

	var wg sync.WaitGroup
	var awardMu sync.Mutex
	var unexpected []error
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			supplier := suppliers[g%len(suppliers)]
			_, err := awarder.AwardLine("audit-race", "L1", supplier, auditBase.Add(3*time.Hour))
			if err != nil && !errors.Is(err, impl.ErrLineAlreadyAwarded) {
				awardMu.Lock()
				unexpected = append(unexpected, err)
				awardMu.Unlock()
			}
		}(g)
	}
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			payload, err := awarder.Snapshot()
			if err != nil {
				awardMu.Lock()
				unexpected = append(unexpected, err)
				awardMu.Unlock()
				return
			}
			restored := impl.NewProcureRfqAwarder()
			if err := restored.Restore(payload); err != nil {
				awardMu.Lock()
				unexpected = append(unexpected, err)
				awardMu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(unexpected) != 0 {
		t.Fatalf("unexpected concurrent errors: %v", unexpected)
	}
	awards := awarder.Awards("audit-race")
	if len(awards) != 1 {
		t.Fatalf("concurrent awards = %d, want exactly 1", len(awards))
	}
	line := auditComparisonLine(t, awarder, "audit-race", "L1")
	if line.AwardedTo != awards[0].Supplier {
		t.Fatalf("comparison AwardedTo %q != award supplier %q", line.AwardedTo, awards[0].Supplier)
	}
}

// TestAuditDeliverableRecords emits the concrete before/after query
// comparison, sorting basis and post-restore award lookup used in the
// delivery write-up.
func TestAuditDeliverableRecords(t *testing.T) {
	awarder := auditNewRfq(t, "audit-page", auditBase.Add(2*time.Hour))
	auditInviteOpen(t, awarder, "audit-page", []string{"alpha", "beta", "gamma", "delta"})
	auditMustBid(t, awarder, "audit-page", "alpha", "L1", 100, auditBase.Add(time.Hour))
	auditMustModify(t, awarder, "audit-page", "alpha", "L1", 96, auditBase.Add(80*time.Minute))
	auditMustModify(t, awarder, "audit-page", "alpha", "L1", 92, auditBase.Add(90*time.Minute))
	auditMustBid(t, awarder, "audit-page", "beta", "L1", 90, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-page", "gamma", "L1", 85, auditBase.Add(time.Hour))
	auditMustBid(t, awarder, "audit-page", "delta", "L1", 88, auditBase.Add(time.Hour))

	t.Logf("AUDIT_RECORD_BEGIN rfq=audit-page deadline=%s", auditBase.Add(2*time.Hour).Format(time.RFC3339))
	pre, err := awarder.SupplierBids("audit-page", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	for _, bid := range pre {
		t.Logf("PRE_CLOSE SupplierBids(alpha): line=%s supplier=%s version=%d amount=%d state=%s",
			bid.LineID, bid.Supplier, bid.Version, bid.Amount, bid.State)
	}
	if _, err := awarder.OpenComparison("audit-page"); err != nil {
		t.Logf("PRE_CLOSE OpenComparison -> %v", err)
	}
	history, _ := awarder.BidHistory("audit-page", "alpha", "L1")
	for _, bid := range history {
		t.Logf("VERSION_CHAIN alpha/L1: v%d amount=%d state=%s at=%s",
			bid.Version, bid.Amount, bid.State, bid.SubmittedAt.Format("15:04"))
	}

	auditClose(t, awarder, "audit-page", auditBase.Add(2*time.Hour))
	comparisons, err := awarder.OpenComparison("audit-page")
	if err != nil {
		t.Fatal(err)
	}
	for _, comparison := range comparisons {
		for _, bid := range comparison.Bids {
			t.Logf("POST_CLOSE comparison line=%s supplier=%s version=%d amount=%d state=%s",
				comparison.LineID, bid.Supplier, bid.Version, bid.Amount, bid.State)
		}
	}
	record, err := awarder.AwardLine("audit-page", "L1", "gamma", auditBase.Add(3*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("AWARD line=L1 supplier=%s amount=%d version=%d at=%s",
		record.Supplier, record.Amount, record.Version, record.AwardedAt.Format(time.RFC3339))

	payload, err := awarder.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	restored := impl.NewProcureRfqAwarder()
	if err := restored.Restore(payload); err != nil {
		t.Fatal(err)
	}
	for _, award := range restored.Awards("audit-page") {
		t.Logf("RESTORED_AWARD rfq=%s line=%s supplier=%s amount=%d version=%d awardedAt=%s",
			award.RfqID, award.LineID, award.Supplier, award.Amount, award.Version, award.AwardedAt.Format(time.RFC3339))
	}
	line := auditComparisonLine(t, restored, "audit-page", "L1")
	t.Logf("RESTORED_COMPARISON L1 awardedTo=%s bidCount=%d", line.AwardedTo, len(line.Bids))
	t.Logf("AUDIT_RECORD_END snapshotBytes=%d", len(payload))
}
