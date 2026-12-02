// Command attribution_query 是 GrowthFirstExposureLedger 的归因查询样例：
// 分配预留 -> 首次有效曝光写锁 -> 重复上报幂等 -> 同变体跟进不改首锁 ->
// 第二变体写冲突台账 -> 实验结束后曝光写迟到台账 -> ExplainAttribution 汇总三类记录。
//
// 运行（缓存目录需可写）：
//
//	GOCACHE=/tmp/gocache-growth go run ./examples/attribution_query
package main

import (
	"fmt"
	"os"

	task "gsb/batch55-go-app-growth-02"
)

func check(cond bool, message string) {
	if !cond {
		fmt.Fprintf(os.Stderr, "ASSERT FAILED: %s\n", message)
		os.Exit(1)
	}
}

func main() {
	const day = int64(86400)
	const hour = int64(3600)

	ledger := task.NewGrowthFirstExposureLedger(7, 24)
	experiment := "exp-growth-02"

	fmt.Println("== 增长首曝归因查询样例 ==")
	fmt.Printf("构造参数: reclaimDays=7 (回收窗口 %ds), lateWindowHours=24 (迟到窗口 %ds)\n\n", 7*day, 24*hour)

	// 1) 分配预留：只写预留账，不进分析队列。
	assignment1, err := ledger.ReserveAssignment(experiment, "user-001", "A", 0)
	check(err == nil, "reserve user-001")
	assignment2, err := ledger.ReserveAssignment(experiment, "user-002", "A", 0)
	check(err == nil, "reserve user-002")
	assignment3, err := ledger.ReserveAssignment(experiment, "user-003", "B", 0)
	check(err == nil, "reserve user-003")

	// 同一用户同一实验重复预留：返回原预留（即使传入不同变体）。
	duplicateReserve, err := ledger.ReserveAssignment(experiment, "user-001", "B", 100)
	check(err == nil && duplicateReserve.ID == assignment1.ID && duplicateReserve.Variant == "A", "duplicate reserve returns the original assignment")

	fmt.Println("[ReserveAssignment] 预留只入账、不入分析队列")
	fmt.Printf("  user-001 id=%s variant=%s reservedAt=0 expiresAt=%d status=%s (重复预留返回同一条)\n",
		assignment1.ID, assignment1.Variant, assignment1.ExpiresAt, assignment1.Status)
	fmt.Printf("  user-002 id=%s variant=%s expiresAt=%d status=%s\n",
		assignment2.ID, assignment2.Variant, assignment2.ExpiresAt, assignment2.Status)
	fmt.Printf("  user-003 id=%s variant=%s expiresAt=%d status=%s (仅预留，无曝光)\n\n",
		assignment3.ID, assignment3.Variant, assignment3.ExpiresAt, assignment3.Status)

	// 2) 首次有效曝光：携带分配标识且变体一致，写入唯一首曝锁并进入分析队列。
	firstEvent := task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-001", Variant: "A",
		AssignmentID: assignment1.ID, ExposureID: "evt-001-first", At: hour,
	}
	firstResult, err := ledger.RecordExposure(firstEvent)
	check(err == nil && firstResult.Status == task.ExposureValid, "first exposure status valid")
	check(firstResult.Lock.Variant == "A" && firstResult.Lock.ExposureID == "evt-001-first", "first lock fields")
	fmt.Printf("[RecordExposure] user-001 首次有效曝光 -> 写首锁 variant=%s exposureID=%s at=%d\n",
		firstResult.Lock.Variant, firstResult.Lock.ExposureID, firstResult.Lock.At)

	// 3) 同一曝光事件重复上报：按 实验/用户/曝光标识 幂等，返回首次的锁并标记重复。
	replayResult, err := ledger.RecordExposure(firstEvent)
	check(err == nil && replayResult.Duplicate && replayResult.Status == task.ExposureDuplicate, "exact replay is marked duplicate")
	check(replayResult.Lock.ExposureID == "evt-001-first", "replay returns first lock")
	fmt.Printf("[RecordExposure] 同一事件重试 -> status=%s duplicate=%v，仍返回首锁 exposureID=%s\n",
		replayResult.Status, replayResult.Duplicate, replayResult.Lock.ExposureID)

	// 4) 同变体的新曝光标识：不得改写首锁，也不得让用户第二次入队。
	followUp, err := ledger.RecordExposure(task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-001", Variant: "A",
		AssignmentID: assignment1.ID, ExposureID: "evt-001-repeat", At: 2 * hour,
	})
	check(err == nil && followUp.Lock.ExposureID == "evt-001-first", "same-variant follow-up does not rewrite lock")
	fmt.Printf("[RecordExposure] 同变体后续曝光(evt-001-repeat) -> 首锁保持 exposureID=%s\n\n", followUp.Lock.ExposureID)

	// 5) 同一用户出现第二个变体：只写冲突台账，主分析保留首锁。
	conflictB, err := ledger.RecordConflictExposure(task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-001", Variant: "B",
		AssignmentID: assignment1.ID, ExposureID: "evt-001-conflict-B", At: 3 * hour,
	})
	check(err == nil && conflictB.FirstVariant == "A" && conflictB.ConflictingVariant == "B", "conflict A->B recorded")
	conflictBRetry, err := ledger.RecordConflictExposure(task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-001", Variant: "B",
		AssignmentID: assignment1.ID, ExposureID: "evt-001-conflict-B", At: 3 * hour,
	})
	check(err == nil && conflictBRetry == conflictB, "conflict event retry is idempotent")
	conflictC, err := ledger.RecordConflictExposure(task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-001", Variant: "C",
		AssignmentID: assignment1.ID, ExposureID: "evt-001-conflict-C", At: 4 * hour,
	})
	check(err == nil && conflictC.FirstVariant == "A" && conflictC.ConflictingVariant == "C", "conflict A->C recorded")
	fmt.Println("[RecordConflictExposure] 第二变体曝光只追加冲突记录，不覆盖首锁")
	fmt.Printf("  conflict#1 exp=%s user=%s first=%s conflicting=%s exposureID=%s at=%d (重试幂等)\n",
		conflictB.ExperimentID, conflictB.UserID, conflictB.FirstVariant, conflictB.ConflictingVariant, conflictB.ExposureID, conflictB.At)
	fmt.Printf("  conflict#2 exp=%s user=%s first=%s conflicting=%s exposureID=%s at=%d\n\n",
		conflictC.ExperimentID, conflictC.UserID, conflictC.FirstVariant, conflictC.ConflictingVariant, conflictC.ExposureID, conflictC.At)

	// 6) 实验结束后的曝光：窗口内外都只追加迟到台账，不改锁、不进主分析。
	endAt := int64(30 * day)
	check(ledger.EndExperiment(experiment, endAt) == nil, "end experiment")
	state, err := ledger.ExperimentState(experiment)
	check(err == nil && state == task.ExperimentEnded, "experiment state ended")

	lateInWindow, err := ledger.RecordExposure(task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-001", Variant: "B",
		AssignmentID: assignment1.ID, ExposureID: "evt-001-late-within-24h", At: endAt + 12*hour,
	})
	check(err == nil && lateInWindow.Status == task.ExposureLate, "late exposure within 24h window")
	lateOutsideWindow, err := ledger.RecordExposure(task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-002", Variant: "A",
		AssignmentID: assignment2.ID, ExposureID: "evt-002-late-outside-24h", At: endAt + 25*hour,
	})
	check(err == nil && lateOutsideWindow.Status == task.ExposureLate, "late exposure outside 24h window")
	// 迟到事件重复上报同样幂等。
	lateReplay, err := ledger.RecordExposure(task.ExposureEvent{
		ExperimentID: experiment, UserID: "user-002", Variant: "A",
		AssignmentID: assignment2.ID, ExposureID: "evt-002-late-outside-24h", At: endAt + 25*hour,
	})
	check(err == nil && lateReplay.Duplicate, "late event replay idempotent")

	fmt.Printf("[EndExperiment] experiment=%s endedAt=%d state=%s\n", experiment, endAt, state)
	fmt.Printf("[RecordExposure] 窗口内(+12h) user-001 -> status=%s，仅追加迟到台账\n", lateInWindow.Status)
	fmt.Printf("[RecordExposure] 窗口外(+25h) user-002 -> status=%s，仅追加迟到台账；重放 duplicate=%v\n\n",
		lateOutsideWindow.Status, lateReplay.Duplicate)

	// 7) 归因查询：首锁 + 冲突 + 迟到三类记录一次可见，顺序稳定。
	attribution1, err := ledger.ExplainAttribution(experiment, "user-001")
	check(err == nil, "ExplainAttribution user-001")
	fmt.Println("== 归因查询 ExplainAttribution(exp-growth-02, user-001) ==")
	fmt.Printf("  locked=%-5v variant=%s firstExposureID=%s\n", attribution1.Locked, attribution1.Variant, attribution1.ExposureID)
	fmt.Printf("  conflicts (%d 条，按到达顺序):\n", len(attribution1.Conflicts))
	for _, record := range attribution1.Conflicts {
		fmt.Printf("    - experiment=%s user=%s firstVariant=%s conflictingVariant=%s exposureID=%s arrivedAt=%d\n",
			record.ExperimentID, record.UserID, record.FirstVariant, record.ConflictingVariant, record.ExposureID, record.At)
	}
	fmt.Printf("  late (%d 条，按到达顺序):\n", len(attribution1.Late))
	for _, record := range attribution1.Late {
		fmt.Printf("    - experiment=%s user=%s variant=%s exposureID=%s arrivedAt=%d\n",
			record.ExperimentID, record.UserID, record.Variant, record.ExposureID, record.At)
	}

	attribution2, err := ledger.ExplainAttribution(experiment, "user-002")
	check(err == nil, "ExplainAttribution user-002")
	fmt.Printf("\n== 归因查询 ExplainAttribution(exp-growth-02, user-002) ==\n")
	fmt.Printf("  locked=%v variant=%q late=%d 条（结束后曝光，未写锁、未进分析队列）\n",
		attribution2.Locked, attribution2.Variant, len(attribution2.Late))

	queue := ledger.AnalysisQueue(experiment)
	fmt.Printf("\n[AnalysisQueue] %v —— 仅首曝锁用户各出现一次；纯预留 user-003 与迟到 user-002 不在队列\n", queue)
	check(len(queue) == 1 && queue[0] == "user-001", "analysis queue contains exactly user-001 once")

	snapshot := ledger.SnapshotLedger()
	fmt.Printf("\n[SnapshotLedger] assignments=%d locks=%d conflicts=%d late=%d（均为完整副本）\n",
		len(snapshot.Assignments), len(snapshot.Locks), len(snapshot.Conflicts), len(snapshot.Late))

	// 8) 副本隔离：篡改快照与归因返回值不得污染内部账。
	snapshot.Locks[0].Variant = "TAMPERED-LOCK"
	snapshot.Conflicts[0].ConflictingVariant = "TAMPERED-CONFLICT"
	snapshot.Late[0].ExposureID = "TAMPERED-LATE"
	attribution1.Conflicts[0].ConflictingVariant = "TAMPERED-ATTR"
	afterTamper, err := ledger.ExplainAttribution(experiment, "user-001")
	check(err == nil, "Explain after tamper")
	check(afterTamper.Variant == "A", "internal lock variant isolated from snapshot mutation")
	check(afterTamper.Conflicts[0].ConflictingVariant == "B", "internal conflict isolated from returned copy mutation")
	check(afterTamper.Late[0].ExposureID == "evt-001-late-within-24h", "internal late isolated from snapshot mutation")
	fmt.Println("[isolation] 修改 Snapshot/Explain 返回值后，内部首锁、冲突、迟到台账均未被污染")

	fmt.Println("\nATTRIBUTION_QUERY_SAMPLE_OK")
}
