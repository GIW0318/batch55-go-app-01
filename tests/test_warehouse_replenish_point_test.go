package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-warehouse-07"
)

// seedBin 准备一个补货点 50、可用 40、在途 5 的库位。
func seedBin(t *testing.T, w *impl.WarehouseReplenishPoint, binID string, capacityVolume, capacityWeight int) {
	t.Helper()
	if err := w.SetBinCapacity(binID, capacityVolume, capacityWeight); err != nil {
		t.Fatalf("SetBinCapacity(%s) returned error: %v", binID, err)
	}
	if err := w.RecordReceipt(binID, "SKU1", 140, 0); err != nil {
		t.Fatalf("RecordReceipt(%s) returned error: %v", binID, err)
	}
	for i := 0; i < 5; i++ {
		if err := w.RecordConsumption(binID, "SKU1", 20, int64(1000+i*1000)); err != nil {
			t.Fatalf("RecordConsumption(%s) returned error: %v", binID, err)
		}
	}
	if err := w.RecordInbound(binID, "SKU1", 5, 1000000); err != nil {
		t.Fatalf("RecordInbound(%s) returned error: %v", binID, err)
	}
	if _, err := w.ComputePoint(binID, "SKU1", 5, 2, 10, 5000); err != nil {
		t.Fatalf("ComputePoint(%s) returned error: %v", binID, err)
	}
}

func newWarehouseFixture(t *testing.T) *impl.WarehouseReplenishPoint {
	t.Helper()
	w := impl.NewWarehouseReplenishPoint()
	if err := w.SetSKUProfile("SKU1", 1, 1); err != nil {
		t.Fatalf("SetSKUProfile returned error: %v", err)
	}
	seedBin(t, w, "B1", 1000, 500)
	return w
}

func TestComputePointFormula(t *testing.T) {
	w := newWarehouseFixture(t)
	point, err := w.ComputePoint("B1", "SKU1", 5, 2, 10, 5000)
	if err != nil {
		t.Fatalf("ComputePoint returned error: %v", err)
	}
	if point.Point != 50 {
		t.Fatalf("point = %d, want 50", point.Point)
	}
	if point.DemandTotal != 100 {
		t.Fatalf("demand total = %d, want 100", point.DemandTotal)
	}
	if !point.Valid {
		t.Fatal("fresh point must be valid")
	}
	if point.ExpiresAt != 5000+impl.PointTTLSeconds {
		t.Fatalf("expires at = %d, want %d", point.ExpiresAt, 5000+impl.PointTTLSeconds)
	}
}

func TestSuggestionSubtractsTransitOnce(t *testing.T) {
	w := newWarehouseFixture(t)
	s, err := w.Suggestion("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("Suggestion returned error: %v", err)
	}
	if s.Point != 50 {
		t.Fatalf("point = %d, want 50", s.Point)
	}
	if s.Available != 40 {
		t.Fatalf("available = %d, want 40", s.Available)
	}
	if s.InTransit != 5 {
		t.Fatalf("in transit = %d, want 5", s.InTransit)
	}
	if s.Quantity != 5 {
		t.Fatalf("quantity = %d, want 5 (50-40-5)", s.Quantity)
	}
	if !s.PointValid {
		t.Fatal("point must be valid")
	}
}

func TestInTransitCountsOnce(t *testing.T) {
	w := newWarehouseFixture(t)
	if got := w.InTransit("B1", "SKU1", 5000); got != 5 {
		t.Fatalf("in transit = %d, want 5", got)
	}
}

func TestReleaseFreezesQuantity(t *testing.T) {
	w := newWarehouseFixture(t)
	proposed, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask returned error: %v", err)
	}
	if proposed.Quantity != 5 {
		t.Fatalf("proposed quantity = %d, want 5", proposed.Quantity)
	}
	released, err := w.ReleaseTask(proposed.TaskID, 5100)
	if err != nil {
		t.Fatalf("ReleaseTask returned error: %v", err)
	}
	if released.Quantity != 5 {
		t.Fatalf("released quantity = %d, want 5", released.Quantity)
	}
	if err := w.RecordConsumption("B1", "SKU1", 10, 6000); err != nil {
		t.Fatalf("RecordConsumption returned error: %v", err)
	}
	after, err := w.Task(proposed.TaskID)
	if err != nil {
		t.Fatalf("Task returned error: %v", err)
	}
	if after.Quantity != 5 {
		t.Fatalf("quantity after demand change = %d, want frozen 5", after.Quantity)
	}
	if after.FrozenPoint != 50 || after.FrozenAvailable != 40 || after.FrozenInTransit != 5 {
		t.Fatalf("frozen basis = (%d,%d,%d), want (50,40,5)", after.FrozenPoint, after.FrozenAvailable, after.FrozenInTransit)
	}
}

func TestReleaseRequiresCapacity(t *testing.T) {
	w := impl.NewWarehouseReplenishPoint()
	if err := w.SetSKUProfile("SKU1", 1, 1); err != nil {
		t.Fatalf("SetSKUProfile returned error: %v", err)
	}
	seedBin(t, w, "B2", 3, 100)
	proposed, err := w.ProposeTask("B2", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask returned error: %v", err)
	}
	_, err = w.ReleaseTask(proposed.TaskID, 5100)
	if !errors.Is(err, impl.ErrCapacityExceeded) {
		t.Fatalf("error = %v, want ErrCapacityExceeded", err)
	}
	task, err := w.Task(proposed.TaskID)
	if err != nil {
		t.Fatalf("Task returned error: %v", err)
	}
	if task.State != impl.TaskProposed {
		t.Fatalf("state = %v, want proposed after refused release", task.State)
	}
	if _, err := w.Reservation(proposed.TaskID); !errors.Is(err, impl.ErrReservationMiss) {
		t.Fatalf("reservation error = %v, want ErrReservationMiss", err)
	}
}

func TestOneOpenTaskPerBinSKU(t *testing.T) {
	w := newWarehouseFixture(t)
	first, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("first ProposeTask returned error: %v", err)
	}
	second, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("second ProposeTask returned error: %v", err)
	}
	if _, err := w.ReleaseTask(first.TaskID, 5100); err != nil {
		t.Fatalf("first ReleaseTask returned error: %v", err)
	}
	_, err = w.ReleaseTask(second.TaskID, 5200)
	if !errors.Is(err, impl.ErrOpenTaskExists) {
		t.Fatalf("error = %v, want ErrOpenTaskExists", err)
	}
	task, err := w.Task(second.TaskID)
	if err != nil {
		t.Fatalf("Task returned error: %v", err)
	}
	if task.State != impl.TaskProposed {
		t.Fatalf("second task state = %v, want proposed", task.State)
	}
}

func TestCancelReleasesReservation(t *testing.T) {
	w := newWarehouseFixture(t)
	proposed, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask returned error: %v", err)
	}
	released, err := w.ReleaseTask(proposed.TaskID, 5100)
	if err != nil {
		t.Fatalf("ReleaseTask returned error: %v", err)
	}
	if released.State != impl.TaskReleased {
		t.Fatalf("state = %v, want released", released.State)
	}
	cancelled, err := w.CancelTask(proposed.TaskID, 6000)
	if err != nil {
		t.Fatalf("CancelTask returned error: %v", err)
	}
	if cancelled.State != impl.TaskCancelled {
		t.Fatalf("state = %v, want cancelled", cancelled.State)
	}
	res, err := w.Reservation(proposed.TaskID)
	if err != nil {
		t.Fatalf("Reservation returned error: %v", err)
	}
	if res.State != impl.ReservationReleased {
		t.Fatalf("reservation state = %v, want released", res.State)
	}
	usage, err := w.BinUsage("B1")
	if err != nil {
		t.Fatalf("BinUsage returned error: %v", err)
	}
	if usage.ReservedVolume != 0 || usage.ReservedWeight != 0 {
		t.Fatalf("reserved = (%d,%d), want (0,0)", usage.ReservedVolume, usage.ReservedWeight)
	}
}

func TestStartAndCompleteTask(t *testing.T) {
	w := newWarehouseFixture(t)
	proposed, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask returned error: %v", err)
	}
	if _, err := w.ReleaseTask(proposed.TaskID, 5100); err != nil {
		t.Fatalf("ReleaseTask returned error: %v", err)
	}
	running, err := w.StartTask(proposed.TaskID, 5200)
	if err != nil {
		t.Fatalf("StartTask returned error: %v", err)
	}
	if running.State != impl.TaskExecuting {
		t.Fatalf("state = %v, want executing", running.State)
	}
	done, err := w.CompleteTask(proposed.TaskID, 5, 5, 7000)
	if err != nil {
		t.Fatalf("CompleteTask returned error: %v", err)
	}
	if done.State != impl.TaskCompleted {
		t.Fatalf("state = %v, want completed", done.State)
	}
	res, err := w.Reservation(proposed.TaskID)
	if err != nil {
		t.Fatalf("Reservation returned error: %v", err)
	}
	if res.State != impl.ReservationConsumed {
		t.Fatalf("reservation state = %v, want consumed", res.State)
	}
}

func TestReservationHeldOnRelease(t *testing.T) {
	w := newWarehouseFixture(t)
	proposed, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask returned error: %v", err)
	}
	if _, err := w.ReleaseTask(proposed.TaskID, 5100); err != nil {
		t.Fatalf("ReleaseTask returned error: %v", err)
	}
	res, err := w.Reservation(proposed.TaskID)
	if err != nil {
		t.Fatalf("Reservation returned error: %v", err)
	}
	if res.State != impl.ReservationHeld {
		t.Fatalf("reservation state = %v, want held", res.State)
	}
	if res.Volume != 5 || res.Weight != 5 {
		t.Fatalf("reserved = (%d,%d), want (5,5)", res.Volume, res.Weight)
	}
	usage, err := w.BinUsage("B1")
	if err != nil {
		t.Fatalf("BinUsage returned error: %v", err)
	}
	if usage.ReservedVolume != 5 || usage.ReservedWeight != 5 {
		t.Fatalf("bin reserved = (%d,%d), want (5,5)", usage.ReservedVolume, usage.ReservedWeight)
	}
}

func TestReservationUsesUnitProfile(t *testing.T) {
	w := impl.NewWarehouseReplenishPoint()
	if err := w.SetSKUProfile("SKU1", 2, 3); err != nil {
		t.Fatalf("SetSKUProfile returned error: %v", err)
	}
	seedBin(t, w, "B1", 1000, 500)
	proposed, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask returned error: %v", err)
	}
	if proposed.Quantity != 5 {
		t.Fatalf("quantity = %d, want 5", proposed.Quantity)
	}
	if _, err := w.ReleaseTask(proposed.TaskID, 5100); err != nil {
		t.Fatalf("ReleaseTask returned error: %v", err)
	}
	res, err := w.Reservation(proposed.TaskID)
	if err != nil {
		t.Fatalf("Reservation returned error: %v", err)
	}
	if res.Volume != 10 || res.Weight != 15 {
		t.Fatalf("reserved = (%d,%d), want (10,15) from unit profile", res.Volume, res.Weight)
	}
	usage, err := w.BinUsage("B1")
	if err != nil {
		t.Fatalf("BinUsage returned error: %v", err)
	}
	if usage.ReservedVolume != 10 || usage.ReservedWeight != 15 {
		t.Fatalf("bin reserved = (%d,%d), want (10,15)", usage.ReservedVolume, usage.ReservedWeight)
	}
}

func TestPointExpires(t *testing.T) {
	w := newWarehouseFixture(t)
	expiredAt := 5000 + impl.PointTTLSeconds + 1
	if _, err := w.Suggestion("B1", "SKU1", expiredAt); !errors.Is(err, impl.ErrPointExpired) {
		t.Fatalf("suggestion error = %v, want ErrPointExpired", err)
	}
}

func TestInTransitByExpectedArrival(t *testing.T) {
	w := newWarehouseFixture(t)
	if got := w.InTransit("B1", "SKU1", 5000); got != 5 {
		t.Fatalf("in transit before arrival = %d, want 5", got)
	}
	if got := w.InTransit("B1", "SKU1", 1000001); got != 0 {
		t.Fatalf("in transit after arrival = %d, want 0", got)
	}
}

func TestMergeProposedTasks(t *testing.T) {
	w := impl.NewWarehouseReplenishPoint()
	if err := w.SetSKUProfile("SKU1", 1, 1); err != nil {
		t.Fatalf("SetSKUProfile returned error: %v", err)
	}
	seedBin(t, w, "B1", 1000, 500)
	seedBin(t, w, "B2", 1000, 500)
	first, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("first ProposeTask returned error: %v", err)
	}
	second, err := w.ProposeTask("B2", "SKU1", 5000)
	if err != nil {
		t.Fatalf("second ProposeTask returned error: %v", err)
	}
	merged, err := w.MergeTasks([]string{first.TaskID, second.TaskID}, 6000)
	if err != nil {
		t.Fatalf("MergeTasks returned error: %v", err)
	}
	if merged.State != impl.TaskProposed {
		t.Fatalf("merged state = %v, want proposed", merged.State)
	}
	if merged.Quantity != 10 {
		t.Fatalf("merged quantity = %d, want 10", merged.Quantity)
	}
	for _, id := range []string{first.TaskID, second.TaskID} {
		task, err := w.Task(id)
		if err != nil {
			t.Fatalf("Task(%s) returned error: %v", id, err)
		}
		if task.State != impl.TaskMerged {
			t.Fatalf("task %s state = %v, want merged", id, task.State)
		}
	}
}

func TestSnapshotRestore(t *testing.T) {
	w := newWarehouseFixture(t)
	proposed, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask returned error: %v", err)
	}
	if _, err := w.ReleaseTask(proposed.TaskID, 5100); err != nil {
		t.Fatalf("ReleaseTask returned error: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewWarehouseReplenishPoint()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	task, err := restored.Task(proposed.TaskID)
	if err != nil {
		t.Fatalf("restored Task returned error: %v", err)
	}
	if task.State != impl.TaskReleased || task.Quantity != 5 {
		t.Fatalf("restored task = %+v, want released quantity 5", task)
	}
	res, err := restored.Reservation(proposed.TaskID)
	if err != nil {
		t.Fatalf("restored Reservation returned error: %v", err)
	}
	if res.State != impl.ReservationHeld || res.Volume != 5 {
		t.Fatalf("restored reservation = %+v, want held volume 5", res)
	}
	if got := restored.Available("B1", "SKU1"); got != 40 {
		t.Fatalf("restored available = %d, want 40", got)
	}
	if got := restored.InTransit("B1", "SKU1", 6000); got != 10 {
		t.Fatalf("restored in transit = %d, want 10", got)
	}
}

func TestAvailableAfterConsumption(t *testing.T) {
	w := newWarehouseFixture(t)
	if got := w.Available("B1", "SKU1"); got != 40 {
		t.Fatalf("available = %d, want 40", got)
	}
	if err := w.RecordReceipt("B1", "SKU1", 7, 6000); err != nil {
		t.Fatalf("RecordReceipt returned error: %v", err)
	}
	if got := w.Available("B1", "SKU1"); got != 47 {
		t.Fatalf("available after receipt = %d, want 47", got)
	}
}
