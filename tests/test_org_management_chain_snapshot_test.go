package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-org-07"
)

func newOrgChain(t *testing.T) *impl.OrgManagementChainSnapshot {
	t.Helper()
	o := impl.NewOrgManagementChainSnapshot()
	pairs := [][2]string{
		{"E-100", "M-1"},
		{"M-1", "M-2"},
		{"M-2", "M-3"},
	}
	for i, pair := range pairs {
		edge, err := o.RegisterEdge(pair[0], pair[1], int64(100+i))
		if err != nil {
			t.Fatalf("RegisterEdge(%s->%s) returned error: %v", pair[0], pair[1], err)
		}
		if _, err := o.ActivateEdge(edge.EdgeID, int64(200+i)); err != nil {
			t.Fatalf("ActivateEdge(%s) returned error: %v", edge.EdgeID, err)
		}
	}
	return o
}

func mustSubmit(t *testing.T, o *impl.OrgManagementChainSnapshot, requestID string, fallback impl.FallbackPolicy) impl.ApprovalView {
	t.Helper()
	v, err := o.Submit(requestID, "E-100", 1000, fallback, 5000)
	if err != nil {
		t.Fatalf("Submit returned error: %v", err)
	}
	return v
}

func TestRegisterEdgePending(t *testing.T) {
	o := impl.NewOrgManagementChainSnapshot()
	edge, err := o.RegisterEdge("E-100", "M-1", 100)
	if err != nil {
		t.Fatalf("RegisterEdge returned error: %v", err)
	}
	if edge.State != impl.EdgePending {
		t.Fatalf("state = %v, want pending", edge.State)
	}
	if edge.EdgeID == "" {
		t.Fatal("edge ID must not be empty")
	}
	if _, err := o.EffectiveEdge("E-100", 100); !errors.Is(err, impl.ErrNoEffectiveEdge) {
		t.Fatalf("error = %v, want ErrNoEffectiveEdge before activation", err)
	}
}

func TestActivateEdgeBecomesEffective(t *testing.T) {
	o := impl.NewOrgManagementChainSnapshot()
	edge, err := o.RegisterEdge("E-100", "M-1", 100)
	if err != nil {
		t.Fatalf("RegisterEdge returned error: %v", err)
	}
	active, err := o.ActivateEdge(edge.EdgeID, 200)
	if err != nil {
		t.Fatalf("ActivateEdge returned error: %v", err)
	}
	if active.State != impl.EdgeEffective {
		t.Fatalf("state = %v, want effective", active.State)
	}
	resolved, err := o.EffectiveEdge("E-100", 300)
	if err != nil {
		t.Fatalf("EffectiveEdge returned error: %v", err)
	}
	if resolved.ManagerID != "M-1" {
		t.Fatalf("manager = %q, want M-1", resolved.ManagerID)
	}
}

func TestSecondEffectiveEdgeRejected(t *testing.T) {
	o := impl.NewOrgManagementChainSnapshot()
	first, err := o.RegisterEdge("E-100", "M-1", 100)
	if err != nil {
		t.Fatalf("first RegisterEdge returned error: %v", err)
	}
	if _, err := o.ActivateEdge(first.EdgeID, 200); err != nil {
		t.Fatalf("first ActivateEdge returned error: %v", err)
	}
	second, err := o.RegisterEdge("E-100", "M-9", 300)
	if err != nil {
		t.Fatalf("second RegisterEdge returned error: %v", err)
	}
	if _, err := o.ActivateEdge(second.EdgeID, 400); !errors.Is(err, impl.ErrEffectiveEdgeExists) {
		t.Fatalf("error = %v, want ErrEffectiveEdgeExists", err)
	}
	resolved, err := o.EffectiveEdge("E-100", 500)
	if err != nil {
		t.Fatalf("EffectiveEdge returned error: %v", err)
	}
	if resolved.ManagerID != "M-1" {
		t.Fatalf("manager = %q, want original M-1", resolved.ManagerID)
	}
}

func TestRetireThenActivateNewEdge(t *testing.T) {
	o := impl.NewOrgManagementChainSnapshot()
	first, err := o.RegisterEdge("E-100", "M-1", 100)
	if err != nil {
		t.Fatalf("first RegisterEdge returned error: %v", err)
	}
	if _, err := o.ActivateEdge(first.EdgeID, 200); err != nil {
		t.Fatalf("first ActivateEdge returned error: %v", err)
	}
	second, err := o.RegisterEdge("E-100", "M-9", 300)
	if err != nil {
		t.Fatalf("second RegisterEdge returned error: %v", err)
	}
	retired, err := o.RetireEdge("E-100", 400)
	if err != nil {
		t.Fatalf("RetireEdge returned error: %v", err)
	}
	if retired.State != impl.EdgeSuperseded {
		t.Fatalf("retired state = %v, want superseded", retired.State)
	}
	if _, err := o.ActivateEdge(second.EdgeID, 500); err != nil {
		t.Fatalf("ActivateEdge after retire returned error: %v", err)
	}
	resolved, err := o.EffectiveEdge("E-100", 600)
	if err != nil {
		t.Fatalf("EffectiveEdge returned error: %v", err)
	}
	if resolved.ManagerID != "M-9" {
		t.Fatalf("manager = %q, want M-9", resolved.ManagerID)
	}
}

func TestSubmitFreezesChain(t *testing.T) {
	o := newOrgChain(t)
	v := mustSubmit(t, o, "R-1", impl.FallbackManual)
	if v.State != impl.ApprovalSubmitted {
		t.Fatalf("state = %v, want submitted", v.State)
	}
	if len(v.Chain) != 3 {
		t.Fatalf("chain length = %d, want 3", len(v.Chain))
	}
	want := []string{"M-1", "M-2", "M-3"}
	for i, id := range want {
		if v.Chain[i].EmployeeID != id {
			t.Fatalf("chain[%d] = %q, want %q", i, v.Chain[i].EmployeeID, id)
		}
	}
	if v.CurrentApprover != "M-1" {
		t.Fatalf("current approver = %q, want M-1", v.CurrentApprover)
	}
	chain, err := o.Chain("R-1")
	if err != nil {
		t.Fatalf("Chain returned error: %v", err)
	}
	if len(chain) != 3 || chain[2].EmployeeID != "M-3" {
		t.Fatalf("stored chain = %+v, want three frozen nodes", chain)
	}
}

func TestSubmitWithoutManagerRejected(t *testing.T) {
	o := impl.NewOrgManagementChainSnapshot()
	_, err := o.Submit("R-1", "E-100", 1000, impl.FallbackManual, 5000)
	if !errors.Is(err, impl.ErrNoEffectiveEdge) {
		t.Fatalf("error = %v, want ErrNoEffectiveEdge", err)
	}
}

func TestApproveInOrder(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	if _, err := o.Approve("R-1", "M-2", 6000); !errors.Is(err, impl.ErrNotCurrentApprover) {
		t.Fatalf("out of order error = %v, want ErrNotCurrentApprover", err)
	}
	v, err := o.Approve("R-1", "M-1", 6100)
	if err != nil {
		t.Fatalf("first Approve returned error: %v", err)
	}
	if v.CurrentApprover != "M-2" || v.State != impl.ApprovalInProgress {
		t.Fatalf("after first approval = %+v, want current M-2 in progress", v)
	}
	if _, err := o.Approve("R-1", "M-2", 6200); err != nil {
		t.Fatalf("second Approve returned error: %v", err)
	}
	v, err = o.Approve("R-1", "M-3", 6300)
	if err != nil {
		t.Fatalf("third Approve returned error: %v", err)
	}
	if v.State != impl.ApprovalApproved {
		t.Fatalf("state = %v, want approved", v.State)
	}
}

func TestOrgChangeDoesNotAlterSubmitted(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	if _, err := o.RetireEdge("E-100", 5200); err != nil {
		t.Fatalf("RetireEdge returned error: %v", err)
	}
	edge, err := o.RegisterEdge("E-100", "M-9", 5300)
	if err != nil {
		t.Fatalf("RegisterEdge returned error: %v", err)
	}
	if _, err := o.ActivateEdge(edge.EdgeID, 5400); err != nil {
		t.Fatalf("ActivateEdge returned error: %v", err)
	}
	chain, err := o.Chain("R-1")
	if err != nil {
		t.Fatalf("Chain returned error: %v", err)
	}
	if len(chain) != 3 || chain[0].EmployeeID != "M-1" || chain[2].EmployeeID != "M-3" {
		t.Fatalf("chain after org change = %+v, want old snapshot", chain)
	}
	for _, approver := range []string{"M-1", "M-2"} {
		if _, err := o.Approve("R-1", approver, 6000); err != nil {
			t.Fatalf("Approve(%s) returned error: %v", approver, err)
		}
	}
	v, err := o.Approve("R-1", "M-3", 6100)
	if err != nil {
		t.Fatalf("final Approve returned error: %v", err)
	}
	if v.State != impl.ApprovalApproved {
		t.Fatalf("state = %v, want approved via old snapshot", v.State)
	}
}

func TestInvalidateCurrentApproverDegrades(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	count, err := o.InvalidateApprover("M-1", 5200)
	if err != nil {
		t.Fatalf("InvalidateApprover returned error: %v", err)
	}
	if count != 1 {
		t.Fatalf("affected requests = %d, want 1", count)
	}
	v, err := o.Request("R-1")
	if err != nil {
		t.Fatalf("Request returned error: %v", err)
	}
	if v.CurrentApprover != "M-2" {
		t.Fatalf("current approver = %q, want M-2 after M-1 invalidated", v.CurrentApprover)
	}
	if _, err := o.Approve("R-1", "M-2", 6000); err != nil {
		t.Fatalf("Approve(M-2) returned error: %v", err)
	}
	done, err := o.Approve("R-1", "M-3", 6100)
	if err != nil {
		t.Fatalf("Approve(M-3) returned error: %v", err)
	}
	if done.State != impl.ApprovalApproved {
		t.Fatalf("state = %v, want approved", done.State)
	}
}

func TestInvalidateUsesSnapshotNotNewOrg(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	if _, err := o.InvalidateApprover("M-2", 5200); err != nil {
		t.Fatalf("InvalidateApprover returned error: %v", err)
	}
	if _, err := o.RetireEdge("E-100", 5300); err != nil {
		t.Fatalf("RetireEdge returned error: %v", err)
	}
	edge, err := o.RegisterEdge("E-100", "M-9", 5400)
	if err != nil {
		t.Fatalf("RegisterEdge returned error: %v", err)
	}
	if _, err := o.ActivateEdge(edge.EdgeID, 5500); err != nil {
		t.Fatalf("ActivateEdge returned error: %v", err)
	}
	v, err := o.Approve("R-1", "M-1", 6000)
	if err != nil {
		t.Fatalf("Approve(M-1) returned error: %v", err)
	}
	if v.CurrentApprover != "M-3" {
		t.Fatalf("current approver = %q, want M-3 from old snapshot", v.CurrentApprover)
	}
	done, err := o.Approve("R-1", "M-3", 6100)
	if err != nil {
		t.Fatalf("Approve(M-3) returned error: %v", err)
	}
	if done.State != impl.ApprovalApproved {
		t.Fatalf("state = %v, want approved", done.State)
	}
}

func TestAllInvalidAutoReject(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackAutoReject)
	for _, approver := range []string{"M-1", "M-2", "M-3"} {
		if _, err := o.InvalidateApprover(approver, 5200); err != nil {
			t.Fatalf("InvalidateApprover(%s) returned error: %v", approver, err)
		}
	}
	v, err := o.Request("R-1")
	if err != nil {
		t.Fatalf("Request returned error: %v", err)
	}
	if v.State != impl.ApprovalRejected {
		t.Fatalf("state = %v, want rejected", v.State)
	}
	if v.Reason == "" {
		t.Fatal("auto-reject fallback must record chain exhaustion")
	}
}

func TestAllInvalidManualFallback(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	for _, approver := range []string{"M-1", "M-2", "M-3"} {
		if _, err := o.InvalidateApprover(approver, 5200); err != nil {
			t.Fatalf("InvalidateApprover(%s) returned error: %v", approver, err)
		}
	}
	v, err := o.Request("R-1")
	if err != nil {
		t.Fatalf("Request returned error: %v", err)
	}
	if v.State != impl.ApprovalExhausted {
		t.Fatalf("state = %v, want exhausted", v.State)
	}
	if v.Reason == "" {
		t.Fatal("reason must record chain exhaustion")
	}
}

func TestWithdrawRequest(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	v, err := o.Withdraw("R-1", "E-100", 5500)
	if err != nil {
		t.Fatalf("Withdraw returned error: %v", err)
	}
	if v.State != impl.ApprovalWithdrawn {
		t.Fatalf("state = %v, want withdrawn", v.State)
	}
	if _, err := o.Approve("R-1", "M-1", 6000); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("approve after withdraw error = %v, want ErrInvalidTransition", err)
	}
}

func TestInFlightOnlyUnfinished(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	mustSubmit(t, o, "R-2", impl.FallbackManual)
	for _, approver := range []string{"M-1", "M-2", "M-3"} {
		if _, err := o.Approve("R-1", approver, 6000); err != nil {
			t.Fatalf("Approve(%s) returned error: %v", approver, err)
		}
	}
	inFlight := o.InFlight("E-100")
	if len(inFlight) != 1 {
		t.Fatalf("in flight = %d, want 1", len(inFlight))
	}
	if inFlight[0].RequestID != "R-2" {
		t.Fatalf("in flight request = %q, want R-2", inFlight[0].RequestID)
	}
}

func TestSnapshotRestore(t *testing.T) {
	o := newOrgChain(t)
	mustSubmit(t, o, "R-1", impl.FallbackManual)
	if _, err := o.Approve("R-1", "M-1", 6000); err != nil {
		t.Fatalf("Approve(M-1) returned error: %v", err)
	}
	data, err := o.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot returned error: %v", err)
	}
	restored := impl.NewOrgManagementChainSnapshot()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore returned error: %v", err)
	}
	v, err := restored.Request("R-1")
	if err != nil {
		t.Fatalf("restored Request returned error: %v", err)
	}
	if v.CurrentApprover != "M-2" {
		t.Fatalf("restored current approver = %q, want M-2", v.CurrentApprover)
	}
	if _, err := restored.Approve("R-1", "M-2", 7000); err != nil {
		t.Fatalf("restored Approve(M-2) returned error: %v", err)
	}
	done, err := restored.Approve("R-1", "M-3", 7100)
	if err != nil {
		t.Fatalf("restored Approve(M-3) returned error: %v", err)
	}
	if done.State != impl.ApprovalApproved {
		t.Fatalf("state = %v, want approved", done.State)
	}
	chain, err := restored.Chain("R-1")
	if err != nil {
		t.Fatalf("restored Chain returned error: %v", err)
	}
	if len(chain) != 3 {
		t.Fatalf("restored chain length = %d, want 3", len(chain))
	}
}
