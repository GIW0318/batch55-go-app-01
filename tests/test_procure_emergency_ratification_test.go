package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-procure-08"
)

func TestCreateProvisionalStartsFortyEightHourWindow(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)

	order, err := m.CreateProvisional("EM-1", "SKU-9", 10, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if order.State != impl.OrderProvisional {
		t.Fatalf("order state = %q, want %q", order.State, impl.OrderProvisional)
	}
	if order.Quantity != 10 || order.Key != "EM-1" || order.SKU != "SKU-9" {
		t.Fatalf("order fields = %#v, want key EM-1, sku SKU-9, quantity 10", order)
	}
	if want := base.Add(48 * time.Hour); !order.Deadline.Equal(want) {
		t.Fatalf("ratification deadline = %v, want %v", order.Deadline, want)
	}
}

func TestProvisionalAllowsOrderAndReceipt(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-1", "SKU-9", 10, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if err := m.Order(order.ID, base.Add(30*time.Minute)); err != nil {
		t.Fatalf("place provisional order: %v", err)
	}
	if err := m.Receive(order.ID, 4, base.Add(time.Hour)); err != nil {
		t.Fatalf("receive against provisional order: %v", err)
	}
	if state, err := m.OrderState(order.ID); err != nil || state != impl.OrderProvisional {
		t.Fatalf("order state = %q, err=%v, want %q", state, err, impl.OrderProvisional)
	}
	ordered, received, reversed, err := m.QuantitySummary(order.ID)
	if err != nil {
		t.Fatalf("quantity summary: %v", err)
	}
	if ordered != 10 || received != 4 || reversed != 0 {
		t.Fatalf("quantity summary = (%d,%d,%d), want (10,4,0)", ordered, received, reversed)
	}
}

func TestApproveWithinWindowNormalizesOrder(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-2", "SKU-2", 8, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	rat, err := m.SubmitRatification(order.ID, "alice", base.Add(time.Hour))
	if err != nil {
		t.Fatalf("submit ratification: %v", err)
	}
	if rat.State != impl.RatificationPending {
		t.Fatalf("ratification state = %q, want %q", rat.State, impl.RatificationPending)
	}
	if err := m.ApproveRatification(order.ID, "bob", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("approve ratification: %v", err)
	}
	if state, _ := m.OrderState(order.ID); state != impl.OrderNormal {
		t.Fatalf("order state after approval = %q, want %q", state, impl.OrderNormal)
	}
	if state, _ := m.RatificationState(order.ID); state != impl.RatificationApproved {
		t.Fatalf("ratification state after approval = %q, want %q", state, impl.RatificationApproved)
	}
}

func TestDuplicateSubmitKeepsSingleRatification(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-3", "SKU-3", 5, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	first, err := m.SubmitRatification(order.ID, "alice", base.Add(time.Hour))
	if err != nil {
		t.Fatalf("first submit: %v", err)
	}
	second, err := m.SubmitRatification(order.ID, "alice", base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("second submit: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("ratification ids differ: %q vs %q", first.ID, second.ID)
	}
	if got := len(m.Ratifications()); got != 1 {
		t.Fatalf("ratification count = %d, want 1", got)
	}
}

func TestRejectExecutesImmediateReversal(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-4", "SKU-4", 9, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if _, err := m.SubmitRatification(order.ID, "alice", base.Add(time.Hour)); err != nil {
		t.Fatalf("submit ratification: %v", err)
	}
	reversal, err := m.RejectRatification(order.ID, "budget exceeded", base.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("reject ratification: %v", err)
	}
	if reversal.Quantity != 9 {
		t.Fatalf("reversal quantity = %d, want 9", reversal.Quantity)
	}
	if state, _ := m.OrderState(order.ID); state != impl.OrderReversed {
		t.Fatalf("order state after rejection = %q, want %q", state, impl.OrderReversed)
	}
	if state, _ := m.RatificationState(order.ID); state != impl.RatificationRejected {
		t.Fatalf("ratification state after rejection = %q, want %q", state, impl.RatificationRejected)
	}
	ordered, received, reversed, err := m.QuantitySummary(order.ID)
	if err != nil {
		t.Fatalf("quantity summary: %v", err)
	}
	if ordered != 9 || received != 0 || reversed != 9 {
		t.Fatalf("quantity summary = (%d,%d,%d), want (9,0,9)", ordered, received, reversed)
	}
}

func TestExpireScanBeforeWindowKeepsProvisional(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-5", "SKU-5", 3, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	moved, err := m.ExpireScan(base.Add(47 * time.Hour))
	if err != nil {
		t.Fatalf("expire scan before window: %v", err)
	}
	if len(moved) != 0 {
		t.Fatalf("orders moved before window = %v, want none", moved)
	}
	if state, _ := m.OrderState(order.ID); state != impl.OrderProvisional {
		t.Fatalf("order state before window = %q, want %q", state, impl.OrderProvisional)
	}
}

func TestExpireScanMovesToPendingRevocationOnly(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-6", "SKU-6", 12, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	moved, err := m.ExpireScan(base.Add(48 * time.Hour))
	if err != nil {
		t.Fatalf("expire scan at window: %v", err)
	}
	if len(moved) != 1 || moved[0] != order.ID {
		t.Fatalf("orders moved at window = %v, want [%s]", moved, order.ID)
	}
	state, err := m.OrderState(order.ID)
	if err != nil {
		t.Fatalf("order state after scan: %v", err)
	}
	if state != impl.OrderPendingRevocation {
		t.Fatalf("order state after scan = %q, want %q", state, impl.OrderPendingRevocation)
	}
	if state == impl.OrderReversed {
		t.Fatalf("expire scan must not reverse the order")
	}
}

func TestPendingRevocationBlocksReceipt(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-7", "SKU-7", 10, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if err := m.Receive(order.ID, 3, base.Add(time.Hour)); err != nil {
		t.Fatalf("receive before expiry: %v", err)
	}
	if _, err := m.ExpireScan(base.Add(48 * time.Hour)); err != nil {
		t.Fatalf("expire scan: %v", err)
	}
	if err := m.Receive(order.ID, 2, base.Add(49*time.Hour)); !errors.Is(err, impl.ErrReceiptBlocked) {
		t.Fatalf("receipt after expiry error = %v, want ErrReceiptBlocked", err)
	}
	if _, received, _, err := m.QuantitySummary(order.ID); err != nil || received != 3 {
		t.Fatalf("received after blocked receipt = %d, err=%v, want 3", received, err)
	}
}

func TestPendingRevocationRejectsRatification(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-8", "SKU-8", 6, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if _, err := m.ExpireScan(base.Add(48 * time.Hour)); err != nil {
		t.Fatalf("expire scan: %v", err)
	}
	if _, err := m.SubmitRatification(order.ID, "alice", base.Add(49*time.Hour)); !errors.Is(err, impl.ErrRatificationWindow) {
		t.Fatalf("late ratification error = %v, want ErrRatificationWindow", err)
	}
	if got := len(m.Ratifications()); got != 0 {
		t.Fatalf("ratification count after rejected late submit = %d, want 0", got)
	}
}

func TestReversalRollsBackOnlyUnreceivedWithExceptionLedger(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-9", "SKU-9", 10, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if err := m.Receive(order.ID, 4, base.Add(time.Hour)); err != nil {
		t.Fatalf("receive before expiry: %v", err)
	}
	if _, err := m.ExpireScan(base.Add(48 * time.Hour)); err != nil {
		t.Fatalf("expire scan: %v", err)
	}
	reversal, err := m.StartReversal(order.ID, "dispose emergency stock", base.Add(49*time.Hour))
	if err != nil {
		t.Fatalf("start reversal: %v", err)
	}
	if reversal.Quantity != 6 {
		t.Fatalf("reversed quantity = %d, want 6", reversal.Quantity)
	}
	ordered, received, reversed, err := m.QuantitySummary(order.ID)
	if err != nil {
		t.Fatalf("quantity summary: %v", err)
	}
	if ordered != 10 || received != 4 || reversed != 6 {
		t.Fatalf("quantity summary = (%d,%d,%d), want (10,4,6)", ordered, received, reversed)
	}
	ledger := m.ExceptionLedger()
	if len(ledger) != 1 || ledger[0].OrderID != order.ID || ledger[0].Quantity != 4 {
		t.Fatalf("exception ledger = %#v, want one entry with quantity 4", ledger)
	}
}

func TestRepeatedExpireScanIsIdempotent(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-10", "SKU-10", 4, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if _, err := m.ExpireScan(base.Add(48 * time.Hour)); err != nil {
		t.Fatalf("first expire scan: %v", err)
	}
	moved, err := m.ExpireScan(base.Add(72 * time.Hour))
	if err != nil {
		t.Fatalf("second expire scan: %v", err)
	}
	if len(moved) != 0 {
		t.Fatalf("second scan moved orders = %v, want none", moved)
	}
	if state, _ := m.OrderState(order.ID); state != impl.OrderPendingRevocation {
		t.Fatalf("order state after repeated scan = %q, want %q", state, impl.OrderPendingRevocation)
	}
	if len(m.ExceptionLedger()) != 0 {
		t.Fatalf("repeated scan must not create exception entries")
	}
}

func TestRepeatedReversalIsIdempotent(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-11", "SKU-11", 7, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if err := m.Receive(order.ID, 2, base.Add(time.Hour)); err != nil {
		t.Fatalf("receive before expiry: %v", err)
	}
	if _, err := m.ExpireScan(base.Add(48 * time.Hour)); err != nil {
		t.Fatalf("expire scan: %v", err)
	}
	first, err := m.StartReversal(order.ID, "dispose", base.Add(49*time.Hour))
	if err != nil {
		t.Fatalf("first reversal: %v", err)
	}
	second, err := m.StartReversal(order.ID, "dispose again", base.Add(50*time.Hour))
	if err != nil {
		t.Fatalf("second reversal: %v", err)
	}
	if first.ID != second.ID || second.Quantity != first.Quantity {
		t.Fatalf("repeated reversal changed result: first=%#v second=%#v", first, second)
	}
	_, _, reversed, err := m.QuantitySummary(order.ID)
	if err != nil || reversed != 5 {
		t.Fatalf("reversed quantity after repeated reversal = %d, err=%v, want 5", reversed, err)
	}
	if got := len(m.ExceptionLedger()); got != 1 {
		t.Fatalf("exception ledger count after repeated reversal = %d, want 1", got)
	}
}

func TestReversedOrderIsTerminal(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-12", "SKU-12", 3, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if _, err := m.SubmitRatification(order.ID, "alice", base.Add(time.Hour)); err != nil {
		t.Fatalf("submit ratification: %v", err)
	}
	if _, err := m.RejectRatification(order.ID, "not needed", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("reject ratification: %v", err)
	}
	if state, _ := m.OrderState(order.ID); state != impl.OrderReversed {
		t.Fatalf("precondition failed: order state = %q, want %q", state, impl.OrderReversed)
	}
	if err := m.Order(order.ID, base.Add(3*time.Hour)); !errors.Is(err, impl.ErrInvalidOrderState) {
		t.Fatalf("order on reversed state error = %v, want ErrInvalidOrderState", err)
	}
	if err := m.Receive(order.ID, 1, base.Add(3*time.Hour)); !errors.Is(err, impl.ErrInvalidOrderState) {
		t.Fatalf("receive on reversed state error = %v, want ErrInvalidOrderState", err)
	}
	if _, err := m.SubmitRatification(order.ID, "alice", base.Add(3*time.Hour)); !errors.Is(err, impl.ErrInvalidOrderState) {
		t.Fatalf("submit on reversed state error = %v, want ErrInvalidOrderState", err)
	}
}

func TestSnapshotRestorePreservesProvisionalState(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	order, err := m.CreateProvisional("EM-13", "SKU-13", 8, base)
	if err != nil {
		t.Fatalf("create provisional order: %v", err)
	}
	if err := m.Receive(order.ID, 2, base.Add(time.Hour)); err != nil {
		t.Fatalf("receive: %v", err)
	}
	if _, err := m.SubmitRatification(order.ID, "alice", base.Add(2*time.Hour)); err != nil {
		t.Fatalf("submit ratification: %v", err)
	}
	snap := m.Snapshot()

	if err := m.ApproveRatification(order.ID, "bob", base.Add(3*time.Hour)); err != nil {
		t.Fatalf("approve before restore: %v", err)
	}
	if err := m.Restore(snap); err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if state, _ := m.OrderState(order.ID); state != impl.OrderProvisional {
		t.Fatalf("order state after restore = %q, want %q", state, impl.OrderProvisional)
	}
	if state, _ := m.RatificationState(order.ID); state != impl.RatificationPending {
		t.Fatalf("ratification state after restore = %q, want %q", state, impl.RatificationPending)
	}
	_, received, reversed, err := m.QuantitySummary(order.ID)
	if err != nil {
		t.Fatalf("quantity summary after restore: %v", err)
	}
	if received != 2 || reversed != 0 {
		t.Fatalf("quantities after restore = received %d, reversed %d, want 2 and 0", received, reversed)
	}
	if err := m.ApproveRatification(order.ID, "bob", base.Add(4*time.Hour)); err != nil {
		t.Fatalf("approve after restore: %v", err)
	}
	if state, _ := m.OrderState(order.ID); state != impl.OrderNormal {
		t.Fatalf("order state after post-restore approval = %q, want %q", state, impl.OrderNormal)
	}
}

func TestConcurrentCreateSameKeySingleOrder(t *testing.T) {
	m := impl.NewProcureEmergencyRatification()
	base := time.Date(2026, 4, 10, 9, 0, 0, 0, time.UTC)
	const workers = 24
	type result struct {
		id  string
		err error
	}
	results := make(chan result, workers)
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			order, err := m.CreateProvisional("EM-RACE", "SKU-R", 6, base)
			if err != nil {
				results <- result{err: err}
				return
			}
			results <- result{id: order.ID}
		}()
	}
	wg.Wait()
	close(results)

	var first string
	for res := range results {
		if res.err != nil {
			t.Fatalf("create provisional order: %v", res.err)
		}
		if first == "" {
			first = res.id
			continue
		}
		if res.id != first {
			t.Fatalf("concurrent creates returned different orders: %q vs %q", first, res.id)
		}
	}
	if got := m.OrderCount(); got != 1 {
		t.Fatalf("order count after concurrent creates = %d, want 1", got)
	}
}
