package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-02"
)

func newOrg() *impl.OrgSpendDelegationLimit {
	return impl.NewOrgSpendDelegationLimit()
}

func publishMatrix(t *testing.T, o *impl.OrgSpendDelegationLimit, version int, limits map[string]int64) {
	t.Helper()
	if err := o.PublishMatrix(version, limits); err != nil {
		t.Fatalf("publish matrix v%d: %v", version, err)
	}
}

func mustRegister(t *testing.T, o *impl.OrgSpendDelegationLimit, id, principal, delegate, costCenter string, startsAt, endsAt, at time.Time) impl.Delegation {
	t.Helper()
	delegation, err := o.RegisterDelegation(id, principal, delegate, costCenter, startsAt, endsAt, at)
	if err != nil {
		t.Fatalf("register delegation %s: %v", id, err)
	}
	if delegation.ID != id {
		t.Fatalf("delegation id = %q, want %q", delegation.ID, id)
	}
	return delegation
}

func mustSubmit(t *testing.T, o *impl.OrgSpendDelegationLimit, id, applicant, costCenter string, amount int64, approvers []string, at time.Time) impl.SpendRequest {
	t.Helper()
	request, err := o.SubmitRequest(id, applicant, costCenter, amount, approvers, at)
	if err != nil {
		t.Fatalf("submit request %s: %v", id, err)
	}
	if request.ID != id {
		t.Fatalf("request id = %q, want %q", request.ID, id)
	}
	return request
}

func TestPublishMatrixRequiresIncreasingVersion(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "C": 800})
	matrix := o.Matrix()
	if matrix.Version != 1 || matrix.Limits["A"] != 1000 || matrix.Limits["C"] != 800 {
		t.Fatalf("matrix = %+v, want version 1 limits A=1000 C=800", matrix)
	}
	if err := o.PublishMatrix(1, map[string]int64{"A": 500}); !errors.Is(err, impl.ErrMatrixVersion) {
		t.Fatalf("republish same version error = %v, want ErrMatrixVersion", err)
	}
	if err := o.PublishMatrix(0, map[string]int64{"A": 500}); !errors.Is(err, impl.ErrMatrixVersion) {
		t.Fatalf("publish lower version error = %v, want ErrMatrixVersion", err)
	}
	publishMatrix(t, o, 2, map[string]int64{"A": 2000})
	if got := o.Matrix().Limits["A"]; got != 2000 {
		t.Fatalf("matrix after v2 A limit = %d, want 2000", got)
	}
}

func TestRegisterDelegationWindowStatus(t *testing.T) {
	o := newOrg()
	active := mustRegister(t, o, "d1", "A", "B", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if active.Status != impl.DelegationStatusEffective || active.PrincipalID != "A" || active.DelegateID != "B" {
		t.Fatalf("active delegation = %+v, want effective A to B", active)
	}
	future := mustRegister(t, o, "d2", "C", "D", "CC1",
		time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 30, 0, 0, 0, 0, time.UTC))
	if future.Status != impl.DelegationStatusRegistered {
		t.Fatalf("future delegation status = %q, want %q", future.Status, impl.DelegationStatusRegistered)
	}
	if got, ok := o.Delegation("d1"); !ok || got.DelegateID != "B" {
		t.Fatalf("stored delegation = %+v, ok=%v, want A to B", got, ok)
	}
}

func TestRegisterDelegationRejectsSubDelegation(t *testing.T) {
	o := newOrg()
	mustRegister(t, o, "d1", "A", "B", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	_, err := o.RegisterDelegation("d2", "B", "C", "CC1",
		time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrSubDelegation) {
		t.Fatalf("sub delegation error = %v, want ErrSubDelegation", err)
	}
}

func TestRegisterDelegationRejectsOverlap(t *testing.T) {
	o := newOrg()
	mustRegister(t, o, "d1", "A", "B", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	_, err := o.RegisterDelegation("d2", "A", "C", "CC1",
		time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrDelegationOverlap) {
		t.Fatalf("overlap error = %v, want ErrDelegationOverlap", err)
	}
}

func TestSubmitRejectsApplicantAsApprover(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000})
	_, err := o.SubmitRequest("r1", "A", "CC1", 100, []string{"A"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrSelfApproval) {
		t.Fatalf("self approval error = %v, want ErrSelfApproval", err)
	}
	if _, ok := o.Request("r1"); ok {
		t.Fatal("rejected request was stored")
	}
}

func TestSubmitResolvesDelegateAndInheritedLimit(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000})
	mustRegister(t, o, "d1", "A", "B", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	request := mustSubmit(t, o, "r1", "U", "CC1", 400, []string{"A"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if request.Status != impl.RequestStatusApproving || request.MatrixVersion != 1 || request.CurrentNode != 0 {
		t.Fatalf("request = %+v, want approving at node 0 under matrix v1", request)
	}
	if len(request.Nodes) != 1 {
		t.Fatalf("nodes = %d, want 1", len(request.Nodes))
	}
	node := request.Nodes[0]
	if node.PrincipalID != "A" || node.ActorID != "B" || node.DelegationID != "d1" {
		t.Fatalf("node = %+v, want principal A resolved to delegate B", node)
	}
	if node.LimitAtEntry != 1000 || node.Status != impl.NodeStatusPending {
		t.Fatalf("node limit/status = %d/%q, want 1000/pending", node.LimitAtEntry, node.Status)
	}
}

func TestDelegateCannotUseOwnHigherLimit(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "B": 5000})
	first := mustSubmit(t, o, "r1", "U", "CC1", 700, []string{"A"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if _, err := o.AdvanceRequest(first.ID, impl.DecisionApprove, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("approve first request: %v", err)
	}
	mustRegister(t, o, "d1", "A", "B", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC))

	_, err := o.SubmitRequest("r2", "U", "CC1", 400, []string{"A"}, time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC))
	var limitErr *impl.LimitExceededError
	if !errors.As(err, &limitErr) {
		t.Fatalf("submit over delegated limit error = %v, want LimitExceededError", err)
	}
	if limitErr.PrincipalID != "A" || limitErr.ActorID != "B" || limitErr.Available != 300 || limitErr.Required != 400 {
		t.Fatalf("limit error = %+v, want principal A delegate B available 300", limitErr)
	}
	if _, ok := o.Request("r2"); ok {
		t.Fatal("over-limit request was stored")
	}
}

func TestAdvanceApprovesAllNodes(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "C": 800})
	request := mustSubmit(t, o, "r1", "U", "CC1", 300, []string{"A", "C"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))

	afterFirst, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("first approve: %v", err)
	}
	if afterFirst.Status != impl.RequestStatusApproving || afterFirst.CurrentNode != 1 {
		t.Fatalf("after first node = %+v, want approving at node 1", afterFirst)
	}
	if afterFirst.Nodes[0].Status != impl.NodeStatusPassed || afterFirst.Nodes[1].Status != impl.NodeStatusPending {
		t.Fatalf("node statuses = %q,%q, want passed,pending", afterFirst.Nodes[0].Status, afterFirst.Nodes[1].Status)
	}

	afterSecond, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("second approve: %v", err)
	}
	if afterSecond.Status != impl.RequestStatusApproved {
		t.Fatalf("final status = %q, want approved", afterSecond.Status)
	}
	for i, node := range afterSecond.Nodes {
		if node.Status != impl.NodeStatusPassed || node.Decision != impl.DecisionApprove {
			t.Fatalf("node[%d] = %+v, want passed approve", i, node)
		}
	}
	decisions := 0
	for _, trace := range o.Trace(request.ID) {
		if trace.Action == impl.DecisionApprove {
			decisions++
		}
	}
	if decisions != 2 {
		t.Fatalf("approve traces = %d, want 2", decisions)
	}
}

func TestAdvanceRejectStopsChain(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "C": 800})
	request := mustSubmit(t, o, "r1", "U", "CC1", 300, []string{"A", "C"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))

	rejected, err := o.AdvanceRequest(request.ID, impl.DecisionReject, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("reject: %v", err)
	}
	if rejected.Status != impl.RequestStatusRejected {
		t.Fatalf("status = %q, want rejected", rejected.Status)
	}
	if rejected.Nodes[0].Status != impl.NodeStatusRejected || rejected.Nodes[0].Decision != impl.DecisionReject {
		t.Fatalf("rejected node = %+v, want rejected reject", rejected.Nodes[0])
	}
	if rejected.Nodes[1].Status != impl.NodeStatusPending {
		t.Fatalf("later node status = %q, want pending and untouched", rejected.Nodes[1].Status)
	}
}

func TestDelegationExpiryLeavesDecidedChainIntact(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "D": 2000})
	mustRegister(t, o, "d1", "D", "E", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	request := mustSubmit(t, o, "r1", "U", "CC1", 300, []string{"A", "D"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if request.Nodes[1].ActorID != "E" {
		t.Fatalf("second node actor = %q, want E", request.Nodes[1].ActorID)
	}
	if _, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("approve first node: %v", err)
	}
	if _, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("approve second node: %v", err)
	}

	sweep, err := o.ExpireDelegations(time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("expire delegations: %v", err)
	}
	if sweep.Expired != 1 || sweep.InvalidatedNodes != 0 {
		t.Fatalf("sweep = %+v, want one expired delegation and no invalidated node", sweep)
	}
	kept, ok := o.Request(request.ID)
	if !ok {
		t.Fatal("request missing after delegation expiry")
	}
	if kept.Status != impl.RequestStatusApproved {
		t.Fatalf("request status = %q, want approved", kept.Status)
	}
	if kept.Nodes[1].ActorID != "E" || kept.Nodes[1].DelegationID != "d1" || kept.Nodes[1].Status != impl.NodeStatusPassed {
		t.Fatalf("decided node changed after expiry: %+v", kept.Nodes[1])
	}
	if kept.Nodes[0].ActorID != "A" || kept.Nodes[0].Status != impl.NodeStatusPassed {
		t.Fatalf("first node changed after expiry: %+v", kept.Nodes[0])
	}

	next := mustSubmit(t, o, "r2", "U", "CC1", 300, []string{"A", "D"}, time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC))
	if next.Nodes[1].ActorID != "D" || next.Nodes[1].DelegationID != "" {
		t.Fatalf("node after expiry = %+v, want principal D without delegation", next.Nodes[1])
	}
}

func TestAdvanceAfterExpiryUsesPrincipal(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "D": 2000})
	mustRegister(t, o, "d1", "D", "E", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	if _, err := o.ExpireDelegations(time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("expire delegations: %v", err)
	}
	if got, _ := o.Delegation("d1"); got.Status != impl.DelegationStatusExpired {
		t.Fatalf("delegation status = %q, want expired", got.Status)
	}

	request := mustSubmit(t, o, "r1", "U", "CC1", 300, []string{"A", "D"}, time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC))
	if request.Nodes[1].ActorID != "D" || request.Nodes[1].DelegationID != "" {
		t.Fatalf("second node actor = %q delegation = %q, want principal D", request.Nodes[1].ActorID, request.Nodes[1].DelegationID)
	}
	if _, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("approve first node: %v", err)
	}

	decided, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 9, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("advance after expiry: %v", err)
	}
	if decided.Nodes[1].ActorID != "D" || decided.Nodes[1].Decision != impl.DecisionApprove {
		t.Fatalf("second node after expiry = %+v, want principal D approval", decided.Nodes[1])
	}
	if decided.Nodes[1].LimitAtEntry != 2000 {
		t.Fatalf("second node limit = %d, want 2000 from principal D", decided.Nodes[1].LimitAtEntry)
	}
	if decided.Status != impl.RequestStatusApproved {
		t.Fatalf("request status = %q, want approved", decided.Status)
	}
	if decided.Nodes[0].ActorID != "A" || decided.Nodes[0].Status != impl.NodeStatusPassed {
		t.Fatalf("first node changed after expiry: %+v", decided.Nodes[0])
	}
}

func TestChangeCostCenterReResolvesPendingOnly(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "D": 2000})
	mustRegister(t, o, "d1", "D", "E", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	request := mustSubmit(t, o, "r1", "U", "CC1", 300, []string{"A", "D"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if request.Nodes[1].ActorID != "E" {
		t.Fatalf("second node actor = %q, want E before cost center change", request.Nodes[1].ActorID)
	}
	if _, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("approve first node: %v", err)
	}

	moved, err := o.ChangeCostCenter(request.ID, "CC2", time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("change cost center: %v", err)
	}
	if moved.CostCenter != "CC2" {
		t.Fatalf("cost center = %q, want CC2", moved.CostCenter)
	}
	if moved.Nodes[1].ActorID != "D" || moved.Nodes[1].DelegationID != "" || moved.Nodes[1].Status != impl.NodeStatusPending {
		t.Fatalf("pending node after move = %+v, want principal D pending", moved.Nodes[1])
	}
	if moved.Nodes[0].ActorID != "A" || moved.Nodes[0].Status != impl.NodeStatusPassed {
		t.Fatalf("passed node changed after move: %+v", moved.Nodes[0])
	}
}

func TestExpireAndRevokeDelegations(t *testing.T) {
	o := newOrg()
	mustRegister(t, o, "d1", "A", "B", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	mustRegister(t, o, "d2", "C", "D", "CC2",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	sweep, err := o.ExpireDelegations(time.Date(2026, 1, 6, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("expire: %v", err)
	}
	if sweep.Expired != 1 {
		t.Fatalf("expired count = %d, want 1", sweep.Expired)
	}
	if got, _ := o.Delegation("d1"); got.Status != impl.DelegationStatusExpired {
		t.Fatalf("d1 status = %q, want expired", got.Status)
	}
	if got, _ := o.Delegation("d2"); got.Status != impl.DelegationStatusEffective {
		t.Fatalf("d2 status = %q, want still effective", got.Status)
	}

	revoked, err := o.RevokeDelegation("d2", time.Date(2026, 1, 7, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if revoked.Status != impl.DelegationStatusRevoked {
		t.Fatalf("revoked status = %q, want revoked", revoked.Status)
	}
	second, err := o.ExpireDelegations(time.Date(2026, 1, 8, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("second expire: %v", err)
	}
	if second.Expired != 0 {
		t.Fatalf("second expire count = %d, want 0", second.Expired)
	}
}

func TestConcurrentDecisionLeavesSingleFinalState(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000})
	request := mustSubmit(t, o, "r1", "U", "CC1", 100, []string{"A"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))

	const workers = 2
	decisions := []string{impl.DecisionApprove, impl.DecisionReject}
	errs := make([]error, workers)
	results := make([]impl.SpendRequest, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			results[index], errs[index] = o.AdvanceRequest(request.ID, decisions[index], time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC))
		}(i)
	}
	wg.Wait()

	succeeded := -1
	for i, err := range errs {
		if err == nil {
			if succeeded >= 0 {
				t.Fatalf("more than one decision succeeded: %d and %d", succeeded, i)
			}
			succeeded = i
		} else if !errors.Is(err, impl.ErrNodeAlreadyDecided) {
			t.Fatalf("unexpected decision error: %v", err)
		}
	}
	if succeeded < 0 {
		t.Fatalf("no decision succeeded, errors: %v", errs)
	}
	final, ok := o.Request(request.ID)
	if !ok {
		t.Fatal("request missing after concurrent decision")
	}
	if final.Nodes[0].Decision != decisions[succeeded] {
		t.Fatalf("final node decision = %q, want winner %q", final.Nodes[0].Decision, decisions[succeeded])
	}
	if final.Status == impl.RequestStatusApproved && decisions[succeeded] != impl.DecisionApprove {
		t.Fatalf("final status approved but winner was %q", decisions[succeeded])
	}
	if final.Status == impl.RequestStatusRejected && decisions[succeeded] != impl.DecisionReject {
		t.Fatalf("final status rejected but winner was %q", decisions[succeeded])
	}
}

func TestTraceRecordsActorDelegationAndLimit(t *testing.T) {
	o := newOrg()
	publishMatrix(t, o, 1, map[string]int64{"A": 1000, "D": 2000})
	mustRegister(t, o, "d1", "D", "E", "CC1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	request := mustSubmit(t, o, "r1", "U", "CC1", 300, []string{"A", "D"}, time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if _, err := o.AdvanceRequest(request.ID, impl.DecisionApprove, time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("approve first node: %v", err)
	}
	if _, err := o.AdvanceRequest(request.ID, impl.DecisionReject, time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("reject second node: %v", err)
	}

	var approveTrace, rejectTrace *impl.ApprovalTrace
	trace := o.Trace(request.ID)
	for i := range trace {
		switch trace[i].Action {
		case impl.DecisionApprove:
			approveTrace = &trace[i]
		case impl.DecisionReject:
			rejectTrace = &trace[i]
		}
	}
	if approveTrace == nil || rejectTrace == nil {
		t.Fatalf("trace = %+v, want both approve and reject entries", trace)
	}
	if approveTrace.NodeIndex != 0 || approveTrace.ActorID != "A" || approveTrace.Amount != 300 || approveTrace.Limit != 1000 {
		t.Fatalf("approve trace = %+v, want node 0 actor A limit 1000", approveTrace)
	}
	if rejectTrace.NodeIndex != 1 || rejectTrace.ActorID != "E" || rejectTrace.DelegationID != "d1" || rejectTrace.Limit != 2000 {
		t.Fatalf("reject trace = %+v, want node 1 delegate E with 2000 limit", rejectTrace)
	}
}
