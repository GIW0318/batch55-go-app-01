package task

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-org-07"
)

// TestSupplementConcurrentSubmitsIndependentSnapshots 验证同一提交人并发提交
// 多张单时，每张单各自冻结完整且一致的三级链快照。
func TestSupplementConcurrentSubmitsIndependentSnapshots(t *testing.T) {
	o := newOrgChain(t)
	const n = 32

	var wg sync.WaitGroup
	errCh := make(chan error, n)
	viewCh := make(chan impl.ApprovalView, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("CC-SUB-%03d", i)
			view, err := o.Submit(id, "E-100", 100+i, impl.FallbackManual, 9000+int64(i))
			if err != nil {
				errCh <- err
				return
			}
			viewCh <- view
		}(i)
	}
	wg.Wait()
	close(errCh)
	close(viewCh)

	for err := range errCh {
		t.Fatalf("concurrent Submit error: %v", err)
	}
	count := 0
	for view := range viewCh {
		count++
		if len(view.Chain) != 3 {
			t.Fatalf("%s chain length = %d, want 3", view.RequestID, len(view.Chain))
		}
		want := []string{"M-1", "M-2", "M-3"}
		for i, wantID := range want {
			if view.Chain[i].EmployeeID != wantID || view.Chain[i].Level != i+1 {
				t.Fatalf("%s chain[%d] = %+v, want %s@L%d", view.RequestID, i, view.Chain[i], wantID, i+1)
			}
			if view.Chain[i].SourceEdgeID == "" {
				t.Fatalf("%s chain[%d] missing source edge", view.RequestID, i)
			}
		}
		if view.CurrentApprover != "M-1" {
			t.Fatalf("%s current = %q, want M-1", view.RequestID, view.CurrentApprover)
		}
	}
	if count != n {
		t.Fatalf("collected views = %d, want %d", count, n)
	}
	for i := 0; i < n; i++ {
		chain, err := o.Chain(fmt.Sprintf("CC-SUB-%03d", i))
		if err != nil {
			t.Fatalf("Chain: %v", err)
		}
		if len(chain) != 3 || chain[0].EmployeeID != "M-1" || chain[2].EmployeeID != "M-3" {
			t.Fatalf("stored chain for CC-SUB-%03d = %+v", i, chain)
		}
	}
}

// TestSupplementConcurrentInvalidateAndApprove 在并发失效与并发审批混合压力下，
// 断言所有单据最终进入终态、冻结链节点顺序永不改写、快照恢复后状态一致。
func TestSupplementConcurrentInvalidateAndApprove(t *testing.T) {
	o := newOrgChain(t)
	const n = 12
	for i := 0; i < n; i++ {
		if _, err := o.Submit(fmt.Sprintf("CC-RACE-%02d", i), "E-100", 100, impl.FallbackManual, 5000); err != nil {
			t.Fatalf("Submit %d: %v", i, err)
		}
	}

	var wg sync.WaitGroup
	for _, approver := range []string{"M-1", "M-2", "M-3"} {
		wg.Add(1)
		go func(approver string) {
			defer wg.Done()
			for k := 0; k < 8; k++ {
				if _, err := o.InvalidateApprover(approver, 5200+int64(k)); err != nil {
					t.Errorf("concurrent InvalidateApprover(%s): %v", approver, err)
					return
				}
			}
		}(approver)
	}
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("CC-RACE-%02d", i)
			for step := 0; step < 256; step++ {
				view, err := o.Request(id)
				if err != nil {
					t.Errorf("Request %s: %v", id, err)
					return
				}
				switch view.State {
				case impl.ApprovalApproved, impl.ApprovalRejected, impl.ApprovalExhausted, impl.ApprovalWithdrawn:
					return
				}
				if view.CurrentApprover == "" {
					return
				}
				if _, err := o.Approve(id, view.CurrentApprover, 6000+int64(step)); err != nil {
					if errors.Is(err, impl.ErrNotCurrentApprover) || errors.Is(err, impl.ErrInvalidTransition) {
						continue
					}
					t.Errorf("Approve %s by %s: %v", id, view.CurrentApprover, err)
					return
				}
			}
		}(i)
	}
	wg.Wait()

	// 主协程串行补跑：把仍在途的单据推进到终态（模拟恢复后的继续审批）。
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("CC-RACE-%02d", i)
		for step := 0; step < 32; step++ {
			view, err := o.Request(id)
			if err != nil {
				t.Fatalf("drain Request %s: %v", id, err)
			}
			switch view.State {
			case impl.ApprovalApproved, impl.ApprovalRejected, impl.ApprovalExhausted, impl.ApprovalWithdrawn:
				goto terminal
			}
			if view.CurrentApprover == "" {
				t.Fatalf("%s active but no current approver", id)
			}
			if _, err := o.Approve(id, view.CurrentApprover, 6500+int64(step)); err != nil {
				if errors.Is(err, impl.ErrNotCurrentApprover) {
					continue
				}
				t.Fatalf("drain Approve %s: %v", id, err)
			}
		}
		t.Fatalf("%s did not reach terminal state", id)
	terminal:
	}

	for i := 0; i < n; i++ {
		id := fmt.Sprintf("CC-RACE-%02d", i)
		view, err := o.Request(id)
		if err != nil {
			t.Fatalf("final Request %s: %v", id, err)
		}
		if view.State != impl.ApprovalApproved && view.State != impl.ApprovalRejected && view.State != impl.ApprovalExhausted {
			t.Fatalf("%s final state = %v, want terminal", id, view.State)
		}
		chain, err := o.Chain(id)
		if err != nil {
			t.Fatalf("Chain %s: %v", id, err)
		}
		if len(chain) != 3 || chain[0].EmployeeID != "M-1" || chain[1].EmployeeID != "M-2" || chain[2].EmployeeID != "M-3" {
			t.Fatalf("%s frozen chain rewritten under concurrency: %+v", id, chain)
		}
	}

	data, err := o.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewOrgManagementChainSnapshot()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("CC-RACE-%02d", i)
		before, _ := o.Request(id)
		after, err := restored.Request(id)
		if err != nil {
			t.Fatalf("restored Request %s: %v", id, err)
		}
		if after.State != before.State || after.CurrentApprover != before.CurrentApprover ||
			len(after.Decisions) != len(before.Decisions) || len(after.Traces) != len(before.Traces) {
			t.Fatalf("restore mismatch for %s: before=%+v after=%+v", id, before, after)
		}
		chainBefore, _ := o.Chain(id)
		chainAfter, _ := restored.Chain(id)
		for j := range chainBefore {
			if chainAfter[j].EmployeeID != chainBefore[j].EmployeeID || chainAfter[j].State != chainBefore[j].State {
				t.Fatalf("restored chain mismatch for %s at %d", id, j)
			}
		}
	}
}

// TestSupplementRestoreContinuesAfterInvalidation 验证失效降级后快照落盘、
// 恢复到新实例仍按冻结链从当前节点继续，且跳过痕迹与节点顺序保留。
func TestSupplementRestoreContinuesAfterInvalidation(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "CR-1", impl.FallbackManual)
	mustSubmit(t, o, "CR-2", impl.FallbackManual)
	for _, id := range []string{"CR-1", "CR-2"} {
		if _, err := o.Approve(id, "M-1", 6000); err != nil {
			t.Fatalf("Approve M-1 %s: %v", id, err)
		}
	}
	if count, err := o.InvalidateApprover("M-2", 6100); err != nil || count != 2 {
		t.Fatalf("InvalidateApprover(M-2) count=%d err=%v, want 2", count, err)
	}
	for _, id := range []string{"CR-1", "CR-2"} {
		view, err := o.Request(id)
		if err != nil {
			t.Fatalf("Request %s: %v", id, err)
		}
		if view.CurrentApprover != "M-3" {
			t.Fatalf("%s current = %q, want M-3 after snapshot-local degradation", id, view.CurrentApprover)
		}
		foundSkip := false
		for _, trace := range view.Traces {
			if trace.Kind == impl.TraceDegradeSkip && trace.ApproverID == "M-2" && trace.ToApprover == "M-3" {
				foundSkip = true
			}
		}
		if !foundSkip {
			t.Fatalf("%s missing degrade_skip trace for M-2 -> M-3: %+v", id, view.Traces)
		}
	}

	data, err := o.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := impl.NewOrgManagementChainSnapshot()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	for _, id := range []string{"CR-1", "CR-2"} {
		view, err := restored.Request(id)
		if err != nil {
			t.Fatalf("restored Request %s: %v", id, err)
		}
		if view.CurrentApprover != "M-3" {
			t.Fatalf("restored %s current = %q, want M-3 (no rollback)", id, view.CurrentApprover)
		}
		if _, err := restored.Approve(id, "M-3", 7000); err != nil {
			t.Fatalf("restored Approve M-3 %s: %v", id, err)
		}
		done, err := restored.Request(id)
		if err != nil {
			t.Fatalf("restored final Request %s: %v", id, err)
		}
		if done.State != impl.ApprovalApproved {
			t.Fatalf("restored %s state = %v, want approved", id, done.State)
		}
		chain, err := restored.Chain(id)
		if err != nil {
			t.Fatalf("restored Chain %s: %v", id, err)
		}
		if len(chain) != 3 || chain[1].EmployeeID != "M-2" || chain[1].State != impl.NodeInvalid {
			t.Fatalf("restored frozen chain must retain invalidated M-2 in order: %+v", chain)
		}
	}
}

// TestSupplementConcurrentEdgeChurnSingleEffectiveEdge 并发边更替与并发提交
// 混合时，同一员工始终至多一条生效边，且每张成功提交的链层级完整。
func TestSupplementConcurrentEdgeChurnSingleEffectiveEdge(t *testing.T) {
	o := impl.NewOrgManagementChainSnapshot()
	seed, err := o.RegisterEdge("E-900", "CM-1", 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.ActivateEdge(seed.EdgeID, 200); err != nil {
		t.Fatal(err)
	}
	up1, err := o.RegisterEdge("CM-1", "CM-UP", 101)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.ActivateEdge(up1.EdgeID, 201); err != nil {
		t.Fatal(err)
	}
	up2, err := o.RegisterEdge("CM-UP", "CM-UP2", 102)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.ActivateEdge(up2.EdgeID, 202); err != nil {
		t.Fatal(err)
	}
	for k := 0; k < 20; k++ {
		edge, err := o.RegisterEdge(fmt.Sprintf("CM-N%d", k), "CM-UP", 1000+int64(k))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := o.ActivateEdge(edge.EdgeID, 1100+int64(k)); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for k := 0; k < 20; k++ {
			next, err := o.RegisterEdge("E-900", fmt.Sprintf("CM-N%d", k), 2000+int64(k))
			if err != nil {
				t.Errorf("churn RegisterEdge: %v", err)
				return
			}
			if _, err := o.RetireEdge("E-900", 3000+int64(k)); err != nil {
				t.Errorf("churn RetireEdge: %v", err)
				return
			}
			if _, err := o.ActivateEdge(next.EdgeID, 3100+int64(k)); err != nil {
				t.Errorf("churn ActivateEdge: %v", err)
				return
			}
		}
	}()

	const submitters = 16
	for i := 0; i < submitters; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("CHURN-%02d", i)
			var view impl.ApprovalView
			var err error
			for attempt := 0; attempt < 100; attempt++ {
				view, err = o.Submit(id, "E-900", 1, impl.FallbackManual, 4000+int64(i))
				if err == nil {
					break
				}
				if !errors.Is(err, impl.ErrNoEffectiveEdge) {
					t.Errorf("churn Submit %s: %v", id, err)
					return
				}
				runtime.Gosched()
			}
			if err != nil {
				t.Errorf("churn Submit %s gave up: %v", id, err)
				return
			}
			if len(view.Chain) != 3 || view.Chain[0].Level != 1 || view.Chain[1].EmployeeID != "CM-UP" || view.Chain[2].EmployeeID != "CM-UP2" {
				t.Errorf("churn %s inconsistent chain: %+v", id, view.Chain)
			}
			for _, node := range view.Chain {
				if node.SourceEdgeID == "" {
					t.Errorf("churn %s node %s missing source edge", id, node.EmployeeID)
				}
			}
		}(i)
	}
	wg.Wait()

	effective, err := o.EffectiveEdge("E-900", 99999)
	if err != nil {
		t.Fatalf("EffectiveEdge after churn: %v", err)
	}
	if effective.ManagerID != "CM-N19" {
		t.Fatalf("final effective manager = %q, want CM-N19", effective.ManagerID)
	}
	duplicate, err := o.RegisterEdge("E-900", "CM-X", 99999)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.ActivateEdge(duplicate.EdgeID, 100001); !errors.Is(err, impl.ErrEffectiveEdgeExists) {
		t.Fatalf("duplicate activation error = %v, want ErrEffectiveEdgeExists", err)
	}
}

// TestSupplementInvalidBeforeSubmitFallback 验证提交前链上节点已全部失效时，
// 提交即按单据兜底策略处理并留痕。
func TestSupplementInvalidBeforeSubmitFallback(t *testing.T) {
	o := newOrgChain(t)
	for _, approver := range []string{"M-1", "M-2", "M-3"} {
		if _, err := o.InvalidateApprover(approver, 4000); err != nil {
			t.Fatalf("pre-submit InvalidateApprover(%s): %v", approver, err)
		}
	}

	auto, err := o.Submit("PRE-AUTO", "E-100", 10, impl.FallbackAutoReject, 5000)
	if err != nil {
		t.Fatalf("Submit PRE-AUTO: %v", err)
	}
	if auto.State != impl.ApprovalRejected {
		t.Fatalf("PRE-AUTO state = %v, want rejected", auto.State)
	}
	if auto.FallbackAt != 5000 || auto.Reason == "" || auto.ExhaustionReason == "" {
		t.Fatalf("auto fallback must record policy time and exhaustion cause: %+v", auto)
	}

	manual, err := o.Submit("PRE-MANUAL", "E-100", 10, impl.FallbackManual, 5001)
	if err != nil {
		t.Fatalf("Submit PRE-MANUAL: %v", err)
	}
	if manual.State != impl.ApprovalExhausted {
		t.Fatalf("PRE-MANUAL state = %v, want exhausted", manual.State)
	}
	if manual.FallbackAt != 5001 || manual.Reason == "" {
		t.Fatalf("manual fallback must be traced: %+v", manual)
	}
}

// TestSupplementVacationProxyNotInSnapshot 验证休假代理期内代理不会写入快照，
// 快照节点始终是真实管理边指向的主管。
func TestSupplementVacationProxyNotInSnapshot(t *testing.T) {
	o := newOrgChain(t)
	if err := o.RegisterVacation("M-1", "P-VAC", 5000, 9000); err != nil {
		t.Fatalf("RegisterVacation: %v", err)
	}
	proxy, onLeave := o.VacationProxy("M-1", 5000)
	if !onLeave || proxy != "P-VAC" {
		t.Fatalf("VacationProxy = (%q,%v), want (P-VAC,true)", proxy, onLeave)
	}
	view := mustSubmit(t, o, "VAC-1", impl.FallbackManual)
	for _, node := range view.Chain {
		if node.EmployeeID == "P-VAC" {
			t.Fatalf("vacation proxy must not be written into snapshot: %+v", view.Chain)
		}
	}
	if view.Chain[0].EmployeeID != "M-1" {
		t.Fatalf("chain[0] = %q, want real manager M-1", view.Chain[0].EmployeeID)
	}
	foundNote := false
	for _, trace := range view.Traces {
		if trace.Kind == impl.TraceVacationNote && trace.ApproverID == "M-1" {
			foundNote = true
		}
	}
	if !foundNote {
		t.Fatalf("vacation exclusion must leave an audit note: %+v", view.Traces)
	}
}

// TestSupplementWithdrawBlocksDegrade 验证撤回后不能再审批、不能再降级，
// 快照与当前节点位置保留。
func TestSupplementWithdrawBlocksDegrade(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "W-1", impl.FallbackManual)
	if _, err := o.Withdraw("W-1", "E-100", 5500); err != nil {
		t.Fatalf("Withdraw: %v", err)
	}
	count, err := o.InvalidateApprover("M-1", 5600)
	if err != nil {
		t.Fatalf("InvalidateApprover after withdraw: %v", err)
	}
	if count != 0 {
		t.Fatalf("invalidating after withdraw affected %d requests, want 0", count)
	}
	view, err := o.Request("W-1")
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if view.State != impl.ApprovalWithdrawn || view.CurrentApprover != "M-1" {
		t.Fatalf("withdrawn request moved: state=%v current=%q", view.State, view.CurrentApprover)
	}
	if _, err := o.Approve("W-1", "M-1", 6000); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("Approve after withdraw error = %v, want ErrInvalidTransition", err)
	}
}

// TestSupplementWithdrawOnlySubmitter 验证撤回权限归属提交人。
func TestSupplementWithdrawOnlySubmitter(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "W-2", impl.FallbackManual)
	if _, err := o.Withdraw("W-2", "E-OTHER", 5500); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("non-submitter withdraw error = %v, want ErrInvalidArgument", err)
	}
	view, _ := o.Request("W-2")
	if view.State != impl.ApprovalSubmitted {
		t.Fatalf("state after failed withdraw = %v, want submitted", view.State)
	}
	if _, err := o.Withdraw("W-2", "E-100", 5600); err != nil {
		t.Fatalf("submitter withdraw: %v", err)
	}
}
