package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-recommend-08"
)

func newEdgeService(t *testing.T, requestID string) *impl.RecommendAvailabilitySubstitution {
	t.Helper()
	svc := impl.NewRecommendAvailabilitySubstitution()
	if _, err := svc.CreateRequest(requestID); err != nil {
		t.Fatalf("CreateRequest: %v", err)
	}
	return svc
}

func edgeResult(t *testing.T, svc *impl.RecommendAvailabilitySubstitution, requestID, slotID string) impl.SlotResult {
	t.Helper()
	result, ok := findSlotResult(svc.Results(requestID), slotID)
	if !ok {
		t.Fatalf("slot %s missing", slotID)
	}
	return result
}

// 行为9：同组下一个候选也不可售时保留占位，不再看第三个候选，也不写替换记录。
func TestEdgeSubstituteUnavailableCandidateStopsAtNext(t *testing.T) {
	svc := newEdgeService(t, "req-9")
	mustNoError(t, svc.AddSlot("req-9", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddCandidate("req-9", "g1", "o2", "phones"))
	mustNoError(t, svc.AddCandidate("req-9", "g1", "o3", "phones"))
	mustNoError(t, svc.SetAvailability("req-9", "o1", false))
	mustNoError(t, svc.SetAvailability("req-9", "o2", false))

	results, err := svc.CheckAvailability("req-9")
	mustNoError(t, err)
	if len(results) != 1 || results[0].Status != impl.SlotUnavailable {
		t.Fatalf("check results = %+v", results)
	}

	outcome, err := svc.SubstituteOnce("req-9", "s1")
	mustNoError(t, err)
	if outcome.Status != impl.SlotPlaceholder || outcome.Reason != impl.ReasonCandidateUnavailable {
		t.Fatalf("outcome = %+v, want placeholder %s", outcome, impl.ReasonCandidateUnavailable)
	}
	slot := edgeResult(t, svc, "req-9", "s1")
	if slot.Status != impl.SlotPlaceholder || slot.ObjectID != "o1" || slot.PlaceholderReason != impl.ReasonCandidateUnavailable {
		t.Fatalf("slot = %+v, want placeholder on original o1", slot)
	}
	if records := svc.RecordSubstitution("req-9"); len(records) != 0 {
		t.Fatalf("records = %+v, want none for failed substitution", records)
	}

	published, err := svc.Publish("req-9")
	mustNoError(t, err)
	if published.ExposureBudget != 0 || len(published.Items) != 1 || !published.Items[0].Placeholder {
		t.Fatalf("publish = %+v, want single placeholder with zero budget", published)
	}
}

// 行为10：替补对象已在其他槽位展示时拒绝替换并转占位，不尝试下一个候选。
func TestEdgeSubstituteDuplicateCandidateRejected(t *testing.T) {
	svc := newEdgeService(t, "req-10")
	mustNoError(t, svc.AddSlot("req-10", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddSlot("req-10", "s2", "g2", "phones", "o2"))
	mustNoError(t, svc.AddCandidate("req-10", "g1", "o2", "phones"))
	mustNoError(t, svc.AddCandidate("req-10", "g1", "o3", "phones"))
	mustNoError(t, svc.SetAvailability("req-10", "o1", false))

	if _, err := svc.CheckAvailability("req-10"); err != nil {
		t.Fatal(err)
	}
	outcome, err := svc.SubstituteOnce("req-10", "s1")
	mustNoError(t, err)
	if outcome.Status != impl.SlotPlaceholder || outcome.Reason != impl.ReasonDuplicateObject {
		t.Fatalf("outcome = %+v, want placeholder %s", outcome, impl.ReasonDuplicateObject)
	}
	slot := edgeResult(t, svc, "req-10", "s1")
	if slot.Status != impl.SlotPlaceholder || slot.ObjectID != "o1" {
		t.Fatalf("slot = %+v, want placeholder keeping original o1", slot)
	}
	if records := svc.RecordSubstitution("req-10"); len(records) != 0 {
		t.Fatalf("records = %+v, want none", records)
	}
}

// 行为11：复核后原对象恢复可售，不回滚已经完成的替换。
func TestEdgeRecoveryAfterReviewDoesNotRollback(t *testing.T) {
	svc := newEdgeService(t, "req-11")
	mustNoError(t, svc.AddSlot("req-11", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddCandidate("req-11", "g1", "o2", "phones"))
	mustNoError(t, svc.SetAvailability("req-11", "o1", false))

	if _, err := svc.CheckAvailability("req-11"); err != nil {
		t.Fatal(err)
	}
	outcome, err := svc.SubstituteOnce("req-11", "s1")
	mustNoError(t, err)
	if outcome.Status != impl.SlotSubstituted || outcome.SubstituteObject != "o2" {
		t.Fatalf("substitution outcome = %+v", outcome)
	}

	mustNoError(t, svc.SetAvailability("req-11", "o1", true))
	if _, err := svc.CheckAvailability("req-11"); err != nil {
		t.Fatal(err)
	}

	slot := edgeResult(t, svc, "req-11", "s1")
	if slot.Status != impl.SlotSubstituted || slot.ObjectID != "o2" || slot.SubstitutionCount != 1 {
		t.Fatalf("slot after recovery = %+v, want substituted o2 count 1", slot)
	}
	records := svc.RecordSubstitution("req-11")
	if len(records) != 1 || records[0].OriginalObject != "o1" || records[0].SubstituteObject != "o2" {
		t.Fatalf("records = %+v", records)
	}
	published, err := svc.Publish("req-11")
	mustNoError(t, err)
	if published.ExposureBudget != 1 || published.Items[0].ObjectID != "o2" || published.Items[0].Placeholder {
		t.Fatalf("published = %+v, want o2 exposed", published)
	}
}

// 行为12：错误哨兵与请求/槽位/上限校验。
func TestEdgeErrorSentinels(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	if err := svc.AddSlot("req-missing", "s1", "g1", "c", "o1"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("AddSlot missing request err = %v", err)
	}
	if err := svc.AddCandidate("req-missing", "g1", "o1", "c"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("AddCandidate missing request err = %v", err)
	}
	if err := svc.SetAvailability("req-missing", "o1", true); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("SetAvailability missing request err = %v", err)
	}
	if _, err := svc.CheckAvailability("req-missing"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("Check missing request err = %v", err)
	}
	if _, err := svc.SubstituteOnce("req-missing", "s1"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("Substitute missing request err = %v", err)
	}
	if _, err := svc.Revalidate("req-missing", nil); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("Revalidate missing request err = %v", err)
	}
	if _, err := svc.Publish("req-missing"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("Publish missing request err = %v", err)
	}
	if err := svc.Placeholder("req-missing", "s1", "x"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("Placeholder missing request err = %v", err)
	}

	if _, err := svc.CreateRequest("req-err"); err != nil {
		t.Fatalf("CreateRequest req-err: %v", err)
	}
	mustNoError(t, svc.AddSlot("req-err", "s1", "g1", "phones", "o1"))
	if _, err := svc.SubstituteOnce("req-err", "no-slot"); !errors.Is(err, impl.ErrSlotNotFound) {
		t.Fatalf("Substitute missing slot err = %v", err)
	}
	if err := svc.Placeholder("req-err", "no-slot", "x"); !errors.Is(err, impl.ErrSlotNotFound) {
		t.Fatalf("Placeholder missing slot err = %v", err)
	}
	if err := svc.AddSlot("req-err", "s1", "g1", "phones", "o1"); !errors.Is(err, impl.ErrSlotExists) {
		t.Fatalf("duplicate slot err = %v, want ErrSlotExists", err)
	}
	mustNoError(t, svc.AddCandidate("req-err", "g1", "o2", "phones"))
	if err := svc.AddCandidate("req-err", "g1", "o2", "phones"); !errors.Is(err, impl.ErrCandidateExists) {
		t.Fatalf("duplicate candidate err = %v, want ErrCandidateExists", err)
	}

	for _, limit := range []int{0, -1, -100} {
		_, err := svc.Revalidate("req-err", map[string]int{"phones": limit})
		if !errors.Is(err, impl.ErrInvalidLimit) {
			t.Fatalf("Revalidate limit %d err = %v, want ErrInvalidLimit", limit, err)
		}
	}
	// 非法上限不得产生任何降级副作用。
	slot := edgeResult(t, svc, "req-err", "s1")
	if slot.Status != impl.SlotSelected {
		t.Fatalf("slot status after invalid limit = %q, want selected", slot.Status)
	}
}

// 硬约束：单请求槽位数与同组候选数有上限，超出拒绝。
func TestEdgeRegistrationLimits(t *testing.T) {
	svc := newEdgeService(t, "req-limits")
	for i := 0; i < impl.MaxSlotsPerRequest; i++ {
		slotID := fmt.Sprintf("slot-%04d", i)
		if err := svc.AddSlot("req-limits", slotID, "g-shared", "cat", "obj-"+slotID); err != nil {
			t.Fatalf("AddSlot %d within cap: %v", i, err)
		}
	}
	if err := svc.AddSlot("req-limits", "slot-over", "g-shared", "cat", "obj-over"); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("overflow slot err = %v, want ErrLimitExceeded", err)
	}

	candSvc := newEdgeService(t, "req-cand-limit")
	mustNoError(t, candSvc.AddSlot("req-cand-limit", "s1", "g1", "phones", "o1"))
	for i := 0; i < impl.MaxCandidatesPerGroup; i++ {
		if err := candSvc.AddCandidate("req-cand-limit", "g1", fmt.Sprintf("cand-%03d", i), "phones"); err != nil {
			t.Fatalf("AddCandidate %d within cap: %v", i, err)
		}
	}
	if err := candSvc.AddCandidate("req-cand-limit", "g1", "cand-over", "phones"); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("overflow candidate err = %v, want ErrLimitExceeded", err)
	}
	candidates := candSvc.Candidates("req-cand-limit", "g1")
	if len(candidates) != impl.MaxCandidatesPerGroup || candidates[0].ObjectID != "cand-000" || candidates[len(candidates)-1].ObjectID != fmt.Sprintf("cand-%03d", impl.MaxCandidatesPerGroup-1) {
		t.Fatalf("candidate order/count wrong: len=%d first=%s last=%s", len(candidates), candidates[0].ObjectID, candidates[len(candidates)-1].ObjectID)
	}
}

// 端到端：复核 -> 替补 -> 重校验通过 -> 发布，对象与快照版本一致。
func TestEdgeHappyPathFullFlow(t *testing.T) {
	svc := newEdgeService(t, "req-flow")
	mustNoError(t, svc.AddSlot("req-flow", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddSlot("req-flow", "s2", "g2", "phones", "o9"))
	mustNoError(t, svc.AddSlot("req-flow", "s3", "g3", "electronics", "e1"))
	mustNoError(t, svc.AddCandidate("req-flow", "g1", "o2", "phones"))
	mustNoError(t, svc.SetAvailability("req-flow", "o1", false))
	mustNoError(t, svc.SetObjectSnapshot("req-flow", "o1", 1999, 3))
	mustNoError(t, svc.SetObjectSnapshot("req-flow", "o2", 2999, 12))

	if _, err := svc.CheckAvailability("req-flow"); err != nil {
		t.Fatal(err)
	}
	outcome, err := svc.SubstituteOnce("req-flow", "s1")
	mustNoError(t, err)
	if outcome.SnapshotVersion != 1 || outcome.SubstituteObject != "o2" {
		t.Fatalf("outcome = %+v", outcome)
	}
	snapshot, ok := svc.ObjectSnapshot("req-flow", "o2")
	if !ok || snapshot.Price != 2999 || snapshot.Stock != 12 || snapshot.SnapshotVersion != 1 {
		t.Fatalf("substitute snapshot = %+v ok=%v, want o2 price/stock bound to v1", snapshot, ok)
	}

	report, err := svc.Revalidate("req-flow", map[string]int{"phones": 2, "electronics": 1})
	mustNoError(t, err)
	if len(report.Demoted) != 0 || len(report.Passed) != 3 || report.SnapshotVersion != 1 {
		t.Fatalf("report = %+v", report)
	}
	published, err := svc.Publish("req-flow")
	mustNoError(t, err)
	if published.SnapshotVersion != 1 || published.ExposureBudget != 3 || len(published.Items) != 3 {
		t.Fatalf("published = %+v", published)
	}
	bySlot := map[string]impl.PublishedItem{}
	for _, item := range published.Items {
		bySlot[item.SlotID] = item
	}
	if bySlot["s1"].ObjectID != "o2" || bySlot["s1"].Placeholder {
		t.Fatalf("s1 published item = %+v, want o2 exposed", bySlot["s1"])
	}
	if len(svc.RecordSubstitution("req-flow")) != 1 {
		t.Fatal("want exactly one audit record")
	}
}

// 替补后类目上限溢出：重校验把第二个槽位降级为占位，发布预算只计活跃项。
func TestEdgeRevalidateAfterSubstitutionCategoryOverflow(t *testing.T) {
	svc := newEdgeService(t, "req-overflow")
	mustNoError(t, svc.AddSlot("req-overflow", "s1", "g1", "phones", "o1"))
	mustNoError(t, svc.AddSlot("req-overflow", "s2", "g2", "phones", "o9"))
	mustNoError(t, svc.AddCandidate("req-overflow", "g1", "o2", "phones"))
	mustNoError(t, svc.SetAvailability("req-overflow", "o1", false))
	if _, err := svc.CheckAvailability("req-overflow"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SubstituteOnce("req-overflow", "s1"); err != nil {
		t.Fatal(err)
	}
	report, err := svc.Revalidate("req-overflow", map[string]int{"phones": 1})
	mustNoError(t, err)
	if !containsString(report.Demoted, "s2") || report.Reasons["s2"] != impl.ReasonCategoryLimit {
		t.Fatalf("report = %+v", report)
	}
	// 再次重校验：占位槽不参与计数，s1 仍通过，Demoted 为空。
	again, err := svc.Revalidate("req-overflow", map[string]int{"phones": 1})
	mustNoError(t, err)
	if len(again.Demoted) != 0 || !containsString(again.Passed, "s1") || containsString(again.Passed, "s2") {
		t.Fatalf("second report = %+v", again)
	}
	published, err := svc.Publish("req-overflow")
	mustNoError(t, err)
	if published.ExposureBudget != 1 {
		t.Fatalf("budget = %d, want 1", published.ExposureBudget)
	}
	if published.Items[1].SlotID != "s2" || !published.Items[1].Placeholder || published.Items[1].Reason != impl.ReasonCategoryLimit {
		t.Fatalf("s2 item = %+v", published.Items[1])
	}
}

// 快照映射返回副本，调用方篡改不影响服务状态。
func TestEdgeSnapshotMapIsCopy(t *testing.T) {
	svc := setupUnavailableSlot(t)
	snapshot := svc.SnapshotAvailability("req-1")
	snapshot["o1"] = true
	snapshot["o2"] = false
	again := svc.SnapshotAvailability("req-1")
	if again["o1"] != false || again["o2"] != true {
		t.Fatalf("internal snapshot mutated through returned map: %+v", again)
	}
}

// 复核结果不跨请求复用：同一对象在两个请求中可用性不同。
func TestEdgeCheckDoesNotCrossReuse(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	if _, err := svc.CreateRequest("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRequest("b"); err != nil {
		t.Fatal(err)
	}
	mustNoError(t, svc.AddSlot("a", "s1", "g", "c", "o1"))
	mustNoError(t, svc.AddSlot("b", "s1", "g", "c", "o1"))
	mustNoError(t, svc.SetAvailability("a", "o1", false))

	ra, err := svc.CheckAvailability("a")
	mustNoError(t, err)
	rb, err := svc.CheckAvailability("b")
	mustNoError(t, err)
	if ra[0].Available || ra[0].Status != impl.SlotUnavailable {
		t.Fatalf("request a result = %+v", ra[0])
	}
	if !rb[0].Available || rb[0].Status != impl.SlotAvailable {
		t.Fatalf("request b result = %+v", rb[0])
	}
}

// 同一请求的操作串行：不同槽位并发替补全部成功；同一槽位并发替补只有一次成功。
func TestEdgeConcurrentPerRequestSerialization(t *testing.T) {
	svc := newEdgeService(t, "req-conc")
	const slotCount = 20
	for i := 0; i < slotCount; i++ {
		slotID := fmt.Sprintf("s-%02d", i)
		groupID := fmt.Sprintf("g-%02d", i)
		original := fmt.Sprintf("o-%02d-orig", i)
		substitute := fmt.Sprintf("o-%02d-next", i)
		mustNoError(t, svc.AddSlot("req-conc", slotID, groupID, "cat", original))
		mustNoError(t, svc.AddCandidate("req-conc", groupID, substitute, "cat"))
		mustNoError(t, svc.SetAvailability("req-conc", original, false))
	}
	if _, err := svc.CheckAvailability("req-conc"); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errs := make(chan error, slotCount)
	for i := 0; i < slotCount; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			slotID := fmt.Sprintf("s-%02d", i)
			outcome, err := svc.SubstituteOnce("req-conc", slotID)
			if err != nil {
				errs <- err
				return
			}
			if outcome.Status != impl.SlotSubstituted {
				errs <- fmt.Errorf("slot %s status %q", slotID, outcome.Status)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent substitute: %v", err)
	}
	if records := svc.RecordSubstitution("req-conc"); len(records) != slotCount {
		t.Fatalf("records = %d, want %d", len(records), slotCount)
	}
	published, err := svc.Publish("req-conc")
	mustNoError(t, err)
	if published.ExposureBudget != slotCount {
		t.Fatalf("budget = %d, want %d", published.ExposureBudget, slotCount)
	}

	// 同一槽位两个并发替补：恰好一个成功，另一个收到 ErrAlreadySubstituted。
	svc2 := newEdgeService(t, "req-conc-same")
	mustNoError(t, svc2.AddSlot("req-conc-same", "s1", "g1", "c", "o1"))
	mustNoError(t, svc2.AddCandidate("req-conc-same", "g1", "o2", "c"))
	mustNoError(t, svc2.SetAvailability("req-conc-same", "o1", false))
	if _, err := svc2.CheckAvailability("req-conc-same"); err != nil {
		t.Fatal(err)
	}
	var wg2 sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			_, err := svc2.SubstituteOnce("req-conc-same", "s1")
			results <- err
		}()
	}
	wg2.Wait()
	close(results)
	successes, already := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrAlreadySubstituted):
			already++
		default:
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if successes != 1 || already != 1 {
		t.Fatalf("same-slot concurrent outcomes success=%d already=%d, want 1/1", successes, already)
	}
	if len(svc2.RecordSubstitution("req-conc-same")) != 1 {
		t.Fatal("exactly one record expected")
	}
}

// 快照版本在创建请求时固定，服务内从 1 递增；同一请求四步都绑定自己的版本。
func TestEdgeSnapshotVersionFixedPerRequest(t *testing.T) {
	svc := impl.NewRecommendAvailabilitySubstitution()
	v1, err := svc.CreateRequest("req-v1")
	mustNoError(t, err)
	v2, err := svc.CreateRequest("req-v2")
	mustNoError(t, err)
	if v1 != 1 || v2 != 2 {
		t.Fatalf("versions = %d,%d, want 1,2", v1, v2)
	}
	mustNoError(t, svc.AddSlot("req-v2", "s1", "g1", "phones", "o1"))
	if _, err := svc.CheckAvailability("req-v2"); err != nil {
		t.Fatalf("CheckAvailability req-v2: %v", err)
	}
	report, err := svc.Revalidate("req-v2", nil)
	mustNoError(t, err)
	if report.SnapshotVersion != 2 {
		t.Fatalf("revalidate version = %d, want 2", report.SnapshotVersion)
	}
	published, err := svc.Publish("req-v2")
	mustNoError(t, err)
	if published.SnapshotVersion != 2 {
		t.Fatalf("publish version = %d, want 2", published.SnapshotVersion)
	}
}
