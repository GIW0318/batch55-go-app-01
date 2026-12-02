// Command reclaim_window 运行未曝光预留的 7 天回收窗口时间线，
// 产出“回收窗口运行记录”，覆盖：窗口前不回收、满 7 天边界回收、按用户稳定排序、
// 不跨实验、不动已锁定分配、重复回收幂等、回收后可再次预留，以及两实验并行回收。
//
// 运行（缓存目录需可写）：
//
//	GOCACHE=/tmp/gocache-growth go run ./examples/reclaim_window
package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"sync"

	task "gsb/batch55-go-app-growth-02"
)

func check(cond bool, message string) {
	if !cond {
		fmt.Fprintf(os.Stderr, "ASSERT FAILED: %s\n", message)
		os.Exit(1)
	}
}

func statusOf(ledger *task.GrowthFirstExposureLedger, experiment, user string) string {
	status, err := ledger.AssignmentStatus(experiment, user)
	check(err == nil, fmt.Sprintf("AssignmentStatus(%s,%s)", experiment, user))
	return status
}

func main() {
	const day = int64(86400)

	ledger := task.NewGrowthFirstExposureLedger(7, 24)
	fmt.Println("== 回收窗口运行记录 ==")
	fmt.Println("策略: 未曝光预留满 7 天(reclaimDays=7, 窗口=604800s)由 ReclaimUnexposed 回收;")
	fmt.Println("      回收不跨实验、不清理已锁定分配; 回收结果按用户标识升序稳定返回。")
	fmt.Println()

	// ---- 阶段一：单实验窗口时间线 + 跨实验隔离 ----
	fmt.Println("[phase 1] 预留写入 (t=0)")
	alpha := mustReserve(ledger, "exp-a", "user-alpha", "A", 0)
	mid := mustReserve(ledger, "exp-a", "user-mid", "A", 0)
	zeta := mustReserve(ledger, "exp-a", "user-zeta", "A", 0)
	ten := mustReserve(ledger, "exp-a", "user-ten", "A", 0)
	lockedAssignment := mustReserve(ledger, "exp-a", "user-locked", "A", 0)
	beta := mustReserve(ledger, "exp-b", "user-beta", "B", 0)
	fmt.Printf("  exp-a 预留: user-alpha(id=%s expiresAt=%d) user-mid(id=%s) user-zeta(id=%s) user-ten(id=%s)\n",
		alpha.ID, alpha.ExpiresAt, mid.ID, zeta.ID, ten.ID)
	fmt.Printf("  exp-a 预留: user-locked(id=%s) 随后产生首曝锁\n", lockedAssignment.ID)
	fmt.Printf("  exp-b 预留: user-beta(id=%s variant=%s)\n\n", beta.ID, beta.Variant)

	lockResult, err := ledger.RecordExposure(task.ExposureEvent{
		ExperimentID: "exp-a", UserID: "user-locked", Variant: "A",
		AssignmentID: lockedAssignment.ID, ExposureID: "exposure-locked-1", At: 10,
	})
	check(err == nil && lockResult.Lock.ExposureID == "exposure-locked-1", "lock user-locked")
	fmt.Printf("[exposure] exp-a/user-locked 写首锁 exposureID=exposure-locked-1 -> 预留状态 %s\n\n",
		statusOf(ledger, "exp-a", "user-locked"))

	fmt.Println("[timeline] t=6d (518400s, 未满 7 天)")
	before, err := ledger.ReclaimUnexposed("exp-a", 6*day)
	check(err == nil, "reclaim at 6d")
	fmt.Printf("  ReclaimUnexposed(exp-a, 6d) => Reclaimed=%d Users=%v\n", before.Reclaimed, before.Users)
	check(before.Reclaimed == 0 && len(before.Users) == 0, "no reclaim before window")
	check(statusOf(ledger, "exp-a", "user-alpha") == task.AssignmentReserved, "alpha still reserved at 6d")
	fmt.Printf("  抽查 user-alpha 状态=%s（仍为 reserved）\n\n", statusOf(ledger, "exp-a", "user-alpha"))

	fmt.Println("[timeline] t=7d (604800s, 恰好满回收天数边界, 判定 >=)")
	atWindow, err := ledger.ReclaimUnexposed("exp-a", 7*day)
	check(err == nil, "reclaim at 7d")
	wantUsers := []string{"user-alpha", "user-mid", "user-ten", "user-zeta"}
	sort.Strings(wantUsers)
	check(atWindow.Reclaimed == 4, "reclaim 4 unexposed at boundary")
	check(fmt.Sprint(atWindow.Users) == fmt.Sprint(wantUsers), fmt.Sprintf("stable sorted users, got %v want %v", atWindow.Users, wantUsers))
	fmt.Printf("  ReclaimUnexposed(exp-a, 7d) => Reclaimed=%d Users=%v (按用户稳定排序)\n", atWindow.Reclaimed, atWindow.Users)
	for _, user := range wantUsers {
		fmt.Printf("    %-12s status=%s\n", user, statusOf(ledger, "exp-a", user))
	}
	fmt.Printf("    %-12s status=%s（已锁定，不回收）\n", "user-locked", statusOf(ledger, "exp-a", "user-locked"))
	check(statusOf(ledger, "exp-a", "user-locked") == task.AssignmentLocked, "locked assignment not reclaimed")
	check(len(ledger.AnalysisQueue("exp-a")) == 1 && ledger.AnalysisQueue("exp-a")[0] == "user-locked", "analysis queue untouched by reclaim")
	fmt.Printf("  AnalysisQueue(exp-a)=%v（回收未缩短分析队列）\n\n", ledger.AnalysisQueue("exp-a"))

	fmt.Println("[isolation] t=8d 回收 exp-b，验证回收不跨实验")
	expBResult, err := ledger.ReclaimUnexposed("exp-b", 8*day)
	check(err == nil, "reclaim exp-b")
	fmt.Printf("  ReclaimUnexposed(exp-b, 8d) => Reclaimed=%d Users=%v\n", expBResult.Reclaimed, expBResult.Users)
	check(expBResult.Reclaimed == 1 && expBResult.Users[0] == "user-beta", "exp-b reclaimed independently")
	check(statusOf(ledger, "exp-b", "user-beta") == task.AssignmentReclaimed, "exp-b beta reclaimed")
	check(statusOf(ledger, "exp-a", "user-alpha") == task.AssignmentReclaimed, "exp-a alpha remains reclaimed")
	fmt.Printf("  exp-b/user-beta status=%s; exp-a/user-alpha status=%s（互不影响）\n\n",
		statusOf(ledger, "exp-b", "user-beta"), statusOf(ledger, "exp-a", "user-alpha"))

	fmt.Println("[idempotent] t=8d 再次回收 exp-a（已回收的不再计数）")
	again, err := ledger.ReclaimUnexposed("exp-a", 8*day)
	check(err == nil, "repeat reclaim")
	fmt.Printf("  ReclaimUnexposed(exp-a, 8d) => Reclaimed=%d Users=%v\n", again.Reclaimed, again.Users)
	check(again.Reclaimed == 0 && len(again.Users) == 0, "repeat reclaim is a no-op")

	fmt.Println("[re-reserve] 回收后同一用户可再次预留（只认传入变体）")
	alphaNew, err := ledger.ReserveAssignment("exp-a", "user-alpha", "B", 8*day)
	check(err == nil, "re-reserve alpha")
	check(alphaNew.ID != alpha.ID && alphaNew.Variant == "B", "fresh assignment after reclaim with new variant")
	fmt.Printf("  user-alpha 旧预留 id=%s status=reclaimed -> 新预留 id=%s variant=%s reservedAt=%d expiresAt=%d status=%s\n",
		alpha.ID, alphaNew.ID, alphaNew.Variant, alphaNew.ReservedAt, alphaNew.ExpiresAt, statusOf(ledger, "exp-a", "user-alpha"))

	fmt.Println("[guard] 对已回收的旧分配标识上报曝光 -> ErrAssignmentNotReserved，且不写锁")
	_, err = ledger.RecordExposure(task.ExposureEvent{
		ExperimentID: "exp-a", UserID: "user-alpha", Variant: "A",
		AssignmentID: alpha.ID, ExposureID: "exposure-after-reclaim", At: 9 * day,
	})
	check(errors.Is(err, task.ErrAssignmentNotReserved), "reclaimed assignment exposure returns ErrAssignmentNotReserved")
	fmt.Printf("  RecordExposure(oldAssignmentID=%s) => error=%v\n\n", alpha.ID, err)

	// ---- 阶段二：两个实验并行回收 ----
	fmt.Println("[phase 2] 两个实验并行回收（并发 ReclaimUnexposed，同一临界区裁决）")
	parallel := task.NewGrowthFirstExposureLedger(7, 24)
	mustReserve(parallel, "exp-p1", "user-p1-a", "A", 0)
	mustReserve(parallel, "exp-p1", "user-p1-b", "A", 0)
	p1Locked := mustReserve(parallel, "exp-p1", "user-p1-locked", "A", 0)
	mustReserve(parallel, "exp-p2", "user-p2-c", "B", 0)
	_, err = parallel.RecordExposure(task.ExposureEvent{
		ExperimentID: "exp-p1", UserID: "user-p1-locked", Variant: "A",
		AssignmentID: p1Locked.ID, ExposureID: "p1-lock", At: 5,
	})
	check(err == nil, "p1 locked exposure")

	var (
		wg           sync.WaitGroup
		resultP1     task.ReclaimResult
		resultP2     task.ReclaimResult
		errP1, errP2 error
	)
	wg.Add(2)
	go func() { defer wg.Done(); resultP1, errP1 = parallel.ReclaimUnexposed("exp-p1", 8*day) }()
	go func() { defer wg.Done(); resultP2, errP2 = parallel.ReclaimUnexposed("exp-p2", 8*day) }()
	wg.Wait()

	check(errP1 == nil && errP2 == nil, "parallel reclaim errors")
	check(resultP1.Reclaimed == 2 && fmt.Sprint(resultP1.Users) == "[user-p1-a user-p1-b]", fmt.Sprintf("p1 result %+v", resultP1))
	check(resultP2.Reclaimed == 1 && fmt.Sprint(resultP2.Users) == "[user-p2-c]", fmt.Sprintf("p2 result %+v", resultP2))
	fmt.Printf("  goroutine exp-p1 => Reclaimed=%d Users=%v\n", resultP1.Reclaimed, resultP1.Users)
	fmt.Printf("  goroutine exp-p2 => Reclaimed=%d Users=%v\n", resultP2.Reclaimed, resultP2.Users)
	check(statusOf(parallel, "exp-p1", "user-p1-locked") == task.AssignmentLocked, "parallel reclaim keeps lock")
	check(fmt.Sprint(parallel.AnalysisQueue("exp-p1")) == "[user-p1-locked]", "parallel reclaim keeps queue")
	fmt.Printf("  exp-p1/user-p1-locked status=%s; AnalysisQueue(exp-p1)=%v\n\n",
		statusOf(parallel, "exp-p1", "user-p1-locked"), parallel.AnalysisQueue("exp-p1"))

	fmt.Println("RECLAIM_WINDOW_RUN_OK")
}

func mustReserve(ledger *task.GrowthFirstExposureLedger, experiment, user, variant string, at int64) task.Assignment {
	assignment, err := ledger.ReserveAssignment(experiment, user, variant, at)
	check(err == nil, fmt.Sprintf("ReserveAssignment(%s,%s)", experiment, user))
	return assignment
}
