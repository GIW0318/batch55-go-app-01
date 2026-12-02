package task

import (
	"errors"
	"sync"
	"testing"
)

// seedVerifyFixture 复刻 tests 包中的 50/40/5 种子场景，但容量按用例指定。
func seedVerifyFixture(t *testing.T, w *WarehouseReplenishPoint, binID string, capacityVolume, capacityWeight int) {
	t.Helper()
	if err := w.SetSKUProfile("SKU1", 1, 1); err != nil {
		t.Fatalf("SetSKUProfile: %v", err)
	}
	if err := w.SetBinCapacity(binID, capacityVolume, capacityWeight); err != nil {
		t.Fatalf("SetBinCapacity: %v", err)
	}
	if err := w.RecordReceipt(binID, "SKU1", 140, 0); err != nil {
		t.Fatalf("RecordReceipt: %v", err)
	}
	for i := 0; i < 5; i++ {
		if err := w.RecordConsumption(binID, "SKU1", 20, int64(1000+i*1000)); err != nil {
			t.Fatalf("RecordConsumption: %v", err)
		}
	}
	if err := w.RecordInbound(binID, "SKU1", 5, 1000000); err != nil {
		t.Fatalf("RecordInbound: %v", err)
	}
	if _, err := w.ComputePoint(binID, "SKU1", 5, 2, 10, 5000); err != nil {
		t.Fatalf("ComputePoint: %v", err)
	}
}

// assertLedgerConsistent 核对容量三本账：库位 Reserved 计数器 == 所有 Held 预占之和；
// 同库位同 SKU 至多一条开放任务；开放任务的预占与数量×单位用量一致。
func assertLedgerConsistent(t *testing.T, w *WarehouseReplenishPoint, binID string) {
	t.Helper()
	usage, err := w.BinUsage(binID)
	if err != nil {
		t.Fatalf("BinUsage(%s): %v", binID, err)
	}
	var heldVolume, heldWeight int
	for _, reservation := range w.Reservations() {
		if reservation.State == ReservationHeld {
			heldVolume += reservation.Volume
			heldWeight += reservation.Weight
		}
	}
	if usage.ReservedVolume != heldVolume || usage.ReservedWeight != heldWeight {
		t.Fatalf("reserved counters (%d,%d) != held reservations (%d,%d)",
			usage.ReservedVolume, usage.ReservedWeight, heldVolume, heldWeight)
	}
	if usage.ReservedVolume < 0 || usage.ReservedWeight < 0 {
		t.Fatalf("negative reserved counters: %+v", usage)
	}
	active := w.ActiveTasks(binID, "SKU1")
	if len(active) > 1 {
		t.Fatalf("want at most 1 active task for %s/SKU1, got %d: %+v", binID, len(active), active)
	}
	for _, task := range active {
		reservation, err := w.Reservation(task.TaskID)
		if err != nil {
			t.Fatalf("Reservation for active task %s: %v", task.TaskID, err)
		}
		if reservation.State != ReservationHeld ||
			reservation.Volume != task.Quantity || reservation.Weight != task.Quantity {
			t.Fatalf("active task %s qty=%d inconsistent with reservation %+v",
				task.TaskID, task.Quantity, reservation)
		}
	}
}

// TestVerifyConcurrentReleaseCancel 并发释放竞争 + 多轮并发取消/释放 churn，
// 要求：只有一个释放成功、其余 ErrOpenTaskExists；任何时刻容量账一致、无重复预占/漏归还。
func TestVerifyConcurrentReleaseCancel(t *testing.T) {
	w := NewWarehouseReplenishPoint()
	seedVerifyFixture(t, w, "B1", 10000, 10000)

	const draftCount = 48
	ids := make([]string, 0, draftCount)
	for i := 0; i < draftCount; i++ {
		task, err := w.ProposeTask("B1", "SKU1", 5000)
		if err != nil {
			t.Fatalf("ProposeTask#%d: %v", i, err)
		}
		if task.Quantity != 5 {
			t.Fatalf("proposed quantity = %d, want 5", task.Quantity)
		}
		ids = append(ids, task.TaskID)
	}

	// 阶段一：48 个草稿并发释放同一库位同一 SKU。
	var wg sync.WaitGroup
	var countMu sync.Mutex
	success, openExists, unexpected := 0, 0, 0
	for _, id := range ids {
		wg.Add(1)
		go func(taskID string) {
			defer wg.Done()
			_, err := w.ReleaseTask(taskID, 5100)
			countMu.Lock()
			defer countMu.Unlock()
			switch {
			case err == nil:
				success++
			case errors.Is(err, ErrOpenTaskExists):
				openExists++
			default:
				unexpected++
				t.Errorf("ReleaseTask(%s) unexpected error: %v", taskID, err)
			}
		}(id)
	}
	wg.Wait()
	if success != 1 || openExists != draftCount-1 || unexpected != 0 {
		t.Fatalf("phase1 counts: success=%d want 1, openExists=%d want %d, unexpected=%d",
			success, openExists, draftCount-1, unexpected)
	}
	assertLedgerConsistent(t, w, "B1")

	active := w.ActiveTasks("B1", "SKU1")
	if len(active) != 1 {
		t.Fatalf("after phase1 active tasks = %d, want 1", len(active))
	}
	winnerID := active[0].TaskID
	pool := make([]string, 0, len(ids)-1)
	for _, id := range ids {
		if id != winnerID {
			pool = append(pool, id)
		}
	}

	// 阶段二：多轮“取消当前开放任务”与“并发释放一批新草稿”交叉进行。
	const batchSize = 8
	cycle := 0
	for start := 0; start < len(pool); start += batchSize {
		batch := pool[start:min(start+batchSize, len(pool))]

		targetID := ""
		if current := w.ActiveTasks("B1", "SKU1"); len(current) == 1 {
			targetID = current[0].TaskID
		} else {
			// 上一轮取消胜出且本轮释放全部被挡在取消之前：先同步释放一个草稿建立目标。
			establishID := batch[0]
			if _, err := w.ReleaseTask(establishID, 5200+int64(cycle)); err != nil {
				t.Fatalf("establish active task %s: %v", establishID, err)
			}
			targetID = establishID
			batch = batch[1:]
		}

		var roundWG sync.WaitGroup
		roundWG.Add(1)
		go func(id string) {
			defer roundWG.Done()
			if _, err := w.CancelTask(id, 6000+int64(cycle)); err != nil {
				t.Logf("CancelTask(%s): %v", id, err)
			}
		}(targetID)
		for _, id := range batch {
			roundWG.Add(1)
			go func(taskID string) {
				defer roundWG.Done()
				_, _ = w.ReleaseTask(taskID, 6100+int64(cycle))
			}(id)
		}
		roundWG.Wait()
		assertLedgerConsistent(t, w, "B1")
		cycle++
	}

	// 收尾：取消最后一个开放任务，全部预占必须归还。
	if current := w.ActiveTasks("B1", "SKU1"); len(current) == 1 {
		if _, err := w.CancelTask(current[0].TaskID, 9000); err != nil {
			t.Fatalf("final cancel: %v", err)
		}
	}
	assertLedgerConsistent(t, w, "B1")
	usage, err := w.BinUsage("B1")
	if err != nil {
		t.Fatalf("final BinUsage: %v", err)
	}
	if usage.ReservedVolume != 0 || usage.ReservedWeight != 0 {
		t.Fatalf("final reserved = (%d,%d), want (0,0)", usage.ReservedVolume, usage.ReservedWeight)
	}
}

// TestVerifySnapshotRestoreLifecycle 验证快照恢复后任务/预占/在途一致，
// 以及取消归还、完成差额记录跨快照可查。
func TestVerifySnapshotRestoreLifecycle(t *testing.T) {
	w := NewWarehouseReplenishPoint()
	seedVerifyFixture(t, w, "B1", 1000, 500)
	task, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask: %v", err)
	}
	released, err := w.ReleaseTask(task.TaskID, 5100)
	if err != nil {
		t.Fatalf("ReleaseTask: %v", err)
	}
	if released.ReservedVolume != 5 || released.ReservedWeight != 5 {
		t.Fatalf("task reserved fields = (%d,%d), want (5,5)", released.ReservedVolume, released.ReservedWeight)
	}

	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := NewWarehouseReplenishPoint()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	restoredTask, err := restored.Task(task.TaskID)
	if err != nil {
		t.Fatalf("restored Task: %v", err)
	}
	if restoredTask.State != TaskReleased || restoredTask.Quantity != 5 {
		t.Fatalf("restored task = %+v", restoredTask)
	}
	restoredReservation, err := restored.Reservation(task.TaskID)
	if err != nil {
		t.Fatalf("restored Reservation: %v", err)
	}
	if restoredReservation.State != ReservationHeld ||
		restoredReservation.Volume != 5 || restoredReservation.Weight != 5 {
		t.Fatalf("restored reservation = %+v", restoredReservation)
	}
	if got := restored.Available("B1", "SKU1"); got != 40 {
		t.Fatalf("restored available = %d, want 40", got)
	}
	if got := restored.InTransit("B1", "SKU1", 6000); got != 10 {
		t.Fatalf("restored inTransit = %d, want 10 (5 inbound + 5 released task)", got)
	}
	restoredUsage, err := restored.BinUsage("B1")
	if err != nil {
		t.Fatalf("restored BinUsage: %v", err)
	}
	if restoredUsage.ReservedVolume != 5 || restoredUsage.ReservedWeight != 5 {
		t.Fatalf("restored bin reserved = (%d,%d), want (5,5)",
			restoredUsage.ReservedVolume, restoredUsage.ReservedWeight)
	}

	// 在恢复实例上取消：预占全额归还，在途回落为仅剩 inbound 批次 5。
	if _, err := restored.CancelTask(task.TaskID, 6000); err != nil {
		t.Fatalf("CancelTask on restored: %v", err)
	}
	afterCancelUsage, _ := restored.BinUsage("B1")
	if afterCancelUsage.ReservedVolume != 0 || afterCancelUsage.ReservedWeight != 0 {
		t.Fatalf("after cancel reserved = (%d,%d), want (0,0)",
			afterCancelUsage.ReservedVolume, afterCancelUsage.ReservedWeight)
	}
	cancelledReservation, _ := restored.Reservation(task.TaskID)
	if cancelledReservation.State != ReservationReleased {
		t.Fatalf("reservation state = %v, want released", cancelledReservation.State)
	}
	if got := restored.InTransit("B1", "SKU1", 6001); got != 5 {
		t.Fatalf("inTransit after cancel = %d, want 5", got)
	}

	// 完成结算差额（计划 5x1=5，实际体积 6 / 承重 4）并跨快照查询。
	w3 := NewWarehouseReplenishPoint()
	seedVerifyFixture(t, w3, "B1", 1000, 500)
	completeTask, err := w3.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask#complete: %v", err)
	}
	if _, err := w3.ReleaseTask(completeTask.TaskID, 5100); err != nil {
		t.Fatalf("ReleaseTask#complete: %v", err)
	}
	if _, err := w3.StartTask(completeTask.TaskID, 5200); err != nil {
		t.Fatalf("StartTask: %v", err)
	}
	if _, err := w3.CompleteTask(completeTask.TaskID, 6, 4, 7000); err != nil {
		t.Fatalf("CompleteTask: %v", err)
	}
	settlement, err := w3.Settlement(completeTask.TaskID)
	if err != nil {
		t.Fatalf("Settlement: %v", err)
	}
	if settlement.PlannedVolume != 5 || settlement.PlannedWeight != 5 ||
		settlement.ActualVolume != 6 || settlement.ActualWeight != 4 ||
		settlement.DiffVolume != 1 || settlement.DiffWeight != -1 {
		t.Fatalf("settlement = %+v", settlement)
	}
	completeData, err := w3.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot#complete: %v", err)
	}
	w4 := NewWarehouseReplenishPoint()
	if err := w4.Restore(completeData); err != nil {
		t.Fatalf("Restore#complete: %v", err)
	}
	restoredSettlement, err := w4.Settlement(completeTask.TaskID)
	if err != nil {
		t.Fatalf("restored Settlement: %v", err)
	}
	if restoredSettlement.DiffVolume != 1 || restoredSettlement.DiffWeight != -1 {
		t.Fatalf("restored settlement diff = (%d,%d), want (1,-1)",
			restoredSettlement.DiffVolume, restoredSettlement.DiffWeight)
	}
	completedTask, _ := w4.Task(completeTask.TaskID)
	if completedTask.State != TaskCompleted || completedTask.Quantity != 5 {
		t.Fatalf("restored completed task = %+v", completedTask)
	}
	consumedReservation, _ := w4.Reservation(completeTask.TaskID)
	if consumedReservation.State != ReservationConsumed ||
		consumedReservation.Volume != 5 || consumedReservation.Weight != 5 {
		t.Fatalf("restored consumed reservation = %+v (planned values must be preserved)", consumedReservation)
	}
	completeUsage, _ := w4.BinUsage("B1")
	if completeUsage.ReservedVolume != 0 || completeUsage.ReservedWeight != 0 {
		t.Fatalf("after complete reserved = (%d,%d), want (0,0)",
			completeUsage.ReservedVolume, completeUsage.ReservedWeight)
	}
	// 容量账只由任务结算驱动：完成按实际入库 (6,4) 计入 Used，种子数量账不占用容量台账。
	if completeUsage.UsedVolume != 6 || completeUsage.UsedWeight != 4 {
		t.Fatalf("used = (%d,%d), want (6,4)", completeUsage.UsedVolume, completeUsage.UsedWeight)
	}
}

// TestVerifyPolicyWalkthrough 用题面 50/40/5 数字走一遍口径，并验证释放后
// 第二轮建议为 0、不再开任务。
func TestVerifyPolicyWalkthrough(t *testing.T) {
	w := NewWarehouseReplenishPoint()
	seedVerifyFixture(t, w, "B1", 1000, 500)

	suggestion, err := w.Suggestion("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("Suggestion: %v", err)
	}
	if suggestion.Point != 50 || suggestion.Available != 40 ||
		suggestion.InTransit != 5 || suggestion.Quantity != 5 {
		t.Fatalf("suggestion = %+v, want point=50 available=40 inTransit=5 qty=5", suggestion)
	}

	task, err := w.ProposeTask("B1", "SKU1", 5000)
	if err != nil {
		t.Fatalf("ProposeTask: %v", err)
	}
	if task.Quantity != 5 || task.FrozenPoint != 50 ||
		task.FrozenAvailable != 40 || task.FrozenInTransit != 5 {
		t.Fatalf("proposed task = %+v", task)
	}
	if _, err := w.ReleaseTask(task.TaskID, 5100); err != nil {
		t.Fatalf("ReleaseTask: %v", err)
	}

	// 释放后任务数量本身计入在途：在途 = 原批次 5 + 任务冻结量 5 = 10。
	second, err := w.Suggestion("B1", "SKU1", 5100)
	if !errors.Is(err, ErrNoReplenishment) {
		t.Fatalf("second Suggestion err = %v, want ErrNoReplenishment", err)
	}
	if second.Quantity != 0 || second.InTransit != 10 {
		t.Fatalf("second suggestion = %+v, want qty=0 inTransit=10", second)
	}
	if _, err := w.ProposeTask("B1", "SKU1", 5100); !errors.Is(err, ErrNoReplenishment) {
		t.Fatalf("second ProposeTask err = %v, want ErrNoReplenishment", err)
	}
	if _, ok := w.OpenTask("B1", "SKU1"); !ok {
		t.Fatal("the released task must remain the single open task")
	}
}

// TestVerifySharedSafetyAllocation 验证多库位共享安全库存的分摊与留痕可查。
func TestVerifySharedSafetyAllocation(t *testing.T) {
	w := NewWarehouseReplenishPoint()
	shares, err := w.SetSharedSafetyStock("SKU1", 11, []string{"B1", "B2", "B3"})
	if err != nil {
		t.Fatalf("SetSharedSafetyStock: %v", err)
	}
	if shares["B1"] != 4 || shares["B2"] != 4 || shares["B3"] != 3 {
		t.Fatalf("shares = %+v, want B1=4 B2=4 B3=3", shares)
	}
	pool, ok := w.SafetyStockPool("SKU1")
	if !ok || pool.Total != 11 || len(pool.BinIDs) != 3 {
		t.Fatalf("pool = %+v ok=%v", pool, ok)
	}
	for _, binID := range []string{"B1", "B2", "B3"} {
		point, err := w.ComputePoint(binID, "SKU1", 5, 2, shares[binID], 5000)
		if err != nil {
			t.Fatalf("ComputePoint(%s): %v", binID, err)
		}
		// 窗口内无消耗：日均 ceil=0，补货点 = 0*2 + 分摊安全库存。
		if point.Point != shares[binID] {
			t.Fatalf("point for %s = %d, want safety share %d", binID, point.Point, shares[binID])
		}
	}
	allocations := w.SafetyAllocations("SKU1")
	if len(allocations) != 3 {
		t.Fatalf("safety allocations = %d, want 3", len(allocations))
	}
	sum := 0
	for _, allocation := range allocations {
		sum += allocation.SafetyStock
	}
	if sum != 11 {
		t.Fatalf("allocated safety sum = %d, want pool total 11", sum)
	}
}
