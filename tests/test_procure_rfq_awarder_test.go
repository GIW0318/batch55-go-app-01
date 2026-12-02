package task

import (
	"errors"
	"strconv"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-02"
)

var rfqBase = time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)

func rfqLines() []impl.RfqLine {
	return []impl.RfqLine{
		{LineID: "L1", Description: "Cat6 cable", Quantity: 100},
		{LineID: "L2", Description: "Patch panel", Quantity: 8},
	}
}

func openedAwarder(t *testing.T) *impl.ProcureRfqAwarder {
	t.Helper()
	awarder := impl.NewProcureRfqAwarder()
	if _, err := awarder.CreateRfq("rfq-1", "Network refresh", rfqLines(), rfqBase.Add(2*time.Hour)); err != nil {
		t.Fatalf("CreateRfq failed: %v", err)
	}
	if err := awarder.InviteSuppliers("rfq-1", []string{"alpha", "beta"}); err != nil {
		t.Fatalf("InviteSuppliers failed: %v", err)
	}
	if _, err := awarder.OpenRfq("rfq-1"); err != nil {
		t.Fatalf("OpenRfq failed: %v", err)
	}
	return awarder
}

func mustSubmit(t *testing.T, awarder *impl.ProcureRfqAwarder, supplier, lineID string, amount int64) impl.BidView {
	t.Helper()
	bid, err := awarder.SubmitBid("rfq-1", supplier, lineID, amount, rfqBase.Add(time.Hour))
	if err != nil {
		t.Fatalf("SubmitBid(%s, %s, %d) failed: %v", supplier, lineID, amount, err)
	}
	return bid
}

func mustClose(t *testing.T, awarder *impl.ProcureRfqAwarder) {
	t.Helper()
	view, err := awarder.CloseRfq("rfq-1", rfqBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CloseRfq failed: %v", err)
	}
	if view.State != impl.RfqStateClosed {
		t.Fatalf("rfq state = %q, want closed", view.State)
	}
}

func findComparison(t *testing.T, comparisons []impl.LineComparison, lineID string) impl.LineComparison {
	t.Helper()
	for _, comparison := range comparisons {
		if comparison.LineID == lineID {
			return comparison
		}
	}
	t.Fatalf("line %q missing from comparison", lineID)
	return impl.LineComparison{}
}

func TestCreateAndOpenRfq(t *testing.T) {
	awarder := impl.NewProcureRfqAwarder()
	created, err := awarder.CreateRfq("rfq-1", "Network refresh", rfqLines(), rfqBase.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("CreateRfq failed: %v", err)
	}
	if created.State != impl.RfqStateDraft {
		t.Fatalf("state = %q, want draft", created.State)
	}
	if len(created.Lines) != 2 {
		t.Fatalf("line count = %d, want 2", len(created.Lines))
	}
	opened, err := awarder.OpenRfq("rfq-1")
	if err != nil {
		t.Fatalf("OpenRfq failed: %v", err)
	}
	if opened.State != impl.RfqStateOpen {
		t.Fatalf("state = %q, want open", opened.State)
	}
	if len(opened.Suppliers) != 2 {
		t.Fatalf("supplier count = %d, want 2", len(opened.Suppliers))
	}
}

func TestSubmitBidRecordsVersionOne(t *testing.T) {
	awarder := openedAwarder(t)
	bid := mustSubmit(t, awarder, "alpha", "L1", 100)
	if bid.Version != 1 {
		t.Fatalf("bid version = %d, want 1", bid.Version)
	}
	if bid.State != impl.BidStateSubmitted {
		t.Fatalf("bid state = %q, want submitted", bid.State)
	}
	if bid.Amount != 100 || bid.Supplier != "alpha" || bid.LineID != "L1" {
		t.Fatalf("bid = %+v, want alpha/L1/100", bid)
	}
	history, err := awarder.BidHistory("rfq-1", "alpha", "L1")
	if err != nil {
		t.Fatalf("BidHistory failed: %v", err)
	}
	if len(history) != 1 || history[0].Version != 1 {
		t.Fatalf("history = %+v, want one version", history)
	}
}

func TestPreCloseQueryIsSealedPerSupplier(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	mustSubmit(t, awarder, "beta", "L1", 90)
	bids, err := awarder.SupplierBids("rfq-1", "alpha")
	if err != nil {
		t.Fatalf("SupplierBids failed: %v", err)
	}
	if len(bids) != 1 {
		t.Fatalf("visible bids = %d, want 1", len(bids))
	}
	if bids[0].Supplier != "alpha" || bids[0].Amount != 100 {
		t.Fatalf("visible bid = %+v, want only alpha at 100", bids[0])
	}
}

func TestModifyBidSupersedesOldVersion(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	revised, err := awarder.ModifyBid("rfq-1", "alpha", "L1", 90, rfqBase.Add(90*time.Minute))
	if err != nil {
		t.Fatalf("ModifyBid failed: %v", err)
	}
	if revised.Version != 2 || revised.Amount != 90 || revised.State != impl.BidStateSubmitted {
		t.Fatalf("revised bid = %+v, want version 2 amount 90 submitted", revised)
	}
	history, err := awarder.BidHistory("rfq-1", "alpha", "L1")
	if err != nil {
		t.Fatalf("BidHistory failed: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("history length = %d, want 2", len(history))
	}
	if history[0].State != impl.BidStateSuperseded || history[0].Version != 1 {
		t.Fatalf("old version = %+v, want superseded version 1", history[0])
	}
	if history[1].State != impl.BidStateSubmitted || history[1].Version != 2 {
		t.Fatalf("new version = %+v, want submitted version 2", history[1])
	}
}

func TestUninvitedSupplierRejected(t *testing.T) {
	awarder := openedAwarder(t)
	if _, err := awarder.SubmitBid("rfq-1", "gamma", "L1", 80, rfqBase.Add(time.Hour)); !errors.Is(err, impl.ErrSupplierNotInvited) {
		t.Fatalf("SubmitBid error = %v, want ErrSupplierNotInvited", err)
	}
}

func TestCloseRfqMovesToClosed(t *testing.T) {
	awarder := openedAwarder(t)
	mustClose(t, awarder)
	view, ok := awarder.Rfq("rfq-1")
	if !ok {
		t.Fatal("rfq not found after close")
	}
	if view.State != impl.RfqStateClosed {
		t.Fatalf("state = %q, want closed", view.State)
	}
}

func TestComparisonBeforeCloseRejected(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	if _, err := awarder.OpenComparison("rfq-1"); !errors.Is(err, impl.ErrRfqNotClosed) {
		t.Fatalf("OpenComparison error = %v, want ErrRfqNotClosed", err)
	}
}

func TestComparisonSortedAndUsesLatest(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	mustSubmit(t, awarder, "beta", "L1", 90)
	if _, err := awarder.ModifyBid("rfq-1", "alpha", "L1", 95, rfqBase.Add(90*time.Minute)); err != nil {
		t.Fatalf("ModifyBid failed: %v", err)
	}
	mustClose(t, awarder)
	comparisons, err := awarder.OpenComparison("rfq-1")
	if err != nil {
		t.Fatalf("OpenComparison failed: %v", err)
	}
	line := findComparison(t, comparisons, "L1")
	if len(line.Bids) != 2 {
		t.Fatalf("L1 bid count = %d, want 2", len(line.Bids))
	}
	if line.Bids[0].Supplier != "beta" || line.Bids[0].Amount != 90 {
		t.Fatalf("first bid = %+v, want beta at 90", line.Bids[0])
	}
	if line.Bids[1].Supplier != "alpha" || line.Bids[1].Amount != 95 || line.Bids[1].Version != 2 {
		t.Fatalf("second bid = %+v, want alpha version 2 at 95", line.Bids[1])
	}
}

func TestLateBidExcludedFromComparison(t *testing.T) {
	awarder := openedAwarder(t)
	if err := awarder.InviteSuppliers("rfq-1", []string{"gamma"}); err != nil {
		t.Fatalf("InviteSuppliers failed: %v", err)
	}
	mustSubmit(t, awarder, "alpha", "L1", 100)
	mustClose(t, awarder)
	if _, err := awarder.SubmitBid("rfq-1", "gamma", "L1", 50, rfqBase.Add(2*time.Hour+time.Minute)); !errors.Is(err, impl.ErrBidLate) {
		t.Fatalf("late SubmitBid error = %v, want ErrBidLate", err)
	}
	late := awarder.LateBids("rfq-1")
	if len(late) != 1 || late[0].Supplier != "gamma" || late[0].State != impl.BidStateLate {
		t.Fatalf("late bids = %+v, want gamma in late state", late)
	}
	comparisons, err := awarder.OpenComparison("rfq-1")
	if err != nil {
		t.Fatalf("OpenComparison failed: %v", err)
	}
	line := findComparison(t, comparisons, "L1")
	if len(line.Bids) != 1 || line.Bids[0].Supplier != "alpha" {
		t.Fatalf("L1 bids = %+v, want only alpha", line.Bids)
	}
}

func TestAwardLineSelectsSupplier(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	mustSubmit(t, awarder, "beta", "L1", 90)
	mustClose(t, awarder)
	record, err := awarder.AwardLine("rfq-1", "L1", "beta", rfqBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("AwardLine failed: %v", err)
	}
	if record.Supplier != "beta" || record.Amount != 90 || record.LineID != "L1" {
		t.Fatalf("award = %+v, want beta at 90 on L1", record)
	}
	comparisons, err := awarder.OpenComparison("rfq-1")
	if err != nil {
		t.Fatalf("OpenComparison failed: %v", err)
	}
	line := findComparison(t, comparisons, "L1")
	if line.AwardedTo != "beta" {
		t.Fatalf("awarded to = %q, want beta", line.AwardedTo)
	}
}

func TestDuplicateAwardReturnsFirstResult(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	mustClose(t, awarder)
	first, err := awarder.AwardLine("rfq-1", "L1", "alpha", rfqBase.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("first AwardLine failed: %v", err)
	}
	second, err := awarder.AwardLine("rfq-1", "L1", "alpha", rfqBase.Add(4*time.Hour))
	if err != nil {
		t.Fatalf("second AwardLine failed: %v", err)
	}
	if second.Supplier != first.Supplier || second.Amount != first.Amount || !second.AwardedAt.Equal(first.AwardedAt) {
		t.Fatalf("second award = %+v, want first award %+v", second, first)
	}
	if got := len(awarder.Awards("rfq-1")); got != 1 {
		t.Fatalf("award count = %d, want 1", got)
	}
}

func TestSecondSupplierAwardRejected(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	mustSubmit(t, awarder, "beta", "L1", 90)
	mustClose(t, awarder)
	if _, err := awarder.AwardLine("rfq-1", "L1", "alpha", rfqBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("first AwardLine failed: %v", err)
	}
	if _, err := awarder.AwardLine("rfq-1", "L1", "beta", rfqBase.Add(4*time.Hour)); !errors.Is(err, impl.ErrLineAlreadyAwarded) {
		t.Fatalf("second supplier award error = %v, want ErrLineAlreadyAwarded", err)
	}
}

func TestSupplierLimitEnforced(t *testing.T) {
	awarder := impl.NewProcureRfqAwarder()
	if _, err := awarder.CreateRfq("rfq-1", "Small rfq", []impl.RfqLine{{LineID: "L1", Quantity: 1}}, rfqBase.Add(time.Hour)); err != nil {
		t.Fatalf("CreateRfq failed: %v", err)
	}
	suppliers := make([]string, impl.MaxSuppliers+1)
	for i := range suppliers {
		suppliers[i] = "supplier-" + strconv.Itoa(i)
	}
	if err := awarder.InviteSuppliers("rfq-1", suppliers); !errors.Is(err, impl.ErrSupplierLimit) {
		t.Fatalf("InviteSuppliers error = %v, want ErrSupplierLimit", err)
	}
}

func TestCancelRejectsNewBid(t *testing.T) {
	awarder := openedAwarder(t)
	if err := awarder.CancelRfq("rfq-1"); err != nil {
		t.Fatalf("CancelRfq failed: %v", err)
	}
	view, ok := awarder.Rfq("rfq-1")
	if !ok {
		t.Fatal("rfq not found after cancel")
	}
	if view.State != impl.RfqStateCancelled {
		t.Fatalf("state = %q, want cancelled", view.State)
	}
	if _, err := awarder.SubmitBid("rfq-1", "alpha", "L1", 100, rfqBase.Add(time.Hour)); !errors.Is(err, impl.ErrRfqCancelled) {
		t.Fatalf("SubmitBid after cancel error = %v, want ErrRfqCancelled", err)
	}
}

func TestSnapshotRestorePreservesAwards(t *testing.T) {
	awarder := openedAwarder(t)
	mustSubmit(t, awarder, "alpha", "L1", 100)
	mustClose(t, awarder)
	if _, err := awarder.AwardLine("rfq-1", "L1", "alpha", rfqBase.Add(3*time.Hour)); err != nil {
		t.Fatalf("AwardLine failed: %v", err)
	}
	payload, err := awarder.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewProcureRfqAwarder()
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	awards := restored.Awards("rfq-1")
	if len(awards) != 1 || awards[0].Supplier != "alpha" || awards[0].Amount != 100 {
		t.Fatalf("restored awards = %+v, want one alpha award at 100", awards)
	}
	if _, ok := restored.Rfq("rfq-1"); !ok {
		t.Fatal("restored rfq missing")
	}
}
