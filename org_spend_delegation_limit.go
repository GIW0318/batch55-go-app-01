package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

const (
	RequestStatusDraft     = "draft"
	RequestStatusApproving = "approving"
	RequestStatusApproved  = "approved"
	RequestStatusRejected  = "rejected"
	RequestStatusWithdrawn = "withdrawn"

	NodeStatusPending     = "pending"
	NodeStatusPassed      = "passed"
	NodeStatusRejected    = "rejected"
	NodeStatusSkipped     = "skipped"
	NodeStatusInvalidated = "invalidated"

	DelegationStatusRegistered = "registered"
	DelegationStatusEffective  = "effective"
	DelegationStatusExpired    = "expired"
	DelegationStatusRevoked    = "revoked"

	DecisionApprove = "approve"
	DecisionReject  = "reject"

	TraceActionResolve     = "resolve"
	TraceActionInvalidated = "invalidated"
)

var (
	ErrMatrixVersion       = errors.New("matrix version must increase")
	ErrDelegationExists    = errors.New("delegation already exists")
	ErrDelegationOverlap   = errors.New("delegation overlaps an effective delegation")
	ErrSubDelegation       = errors.New("delegation cannot be re-delegated")
	ErrInvalidDelegation   = errors.New("invalid delegation window")
	ErrDelegationNotFound  = errors.New("delegation not found")
	ErrRequestExists       = errors.New("spend request already exists")
	ErrRequestNotFound     = errors.New("spend request not found")
	ErrSelfApproval        = errors.New("applicant cannot approve own request")
	ErrInvalidApprovers    = errors.New("invalid approval chain")
	ErrInvalidAmount       = errors.New("invalid spend amount")
	ErrInvalidRequest      = errors.New("invalid spend request")
	ErrInvalidCostCenter   = errors.New("invalid cost center")
	ErrRequestNotApproving = errors.New("spend request is not approving")
	ErrNodeAlreadyDecided  = errors.New("approval node already decided")
	ErrInvalidDecision     = errors.New("invalid approval decision")
)

// LimitMatrix is the per-principal approval limit table for one version.
type LimitMatrix struct {
	Version int
	Limits  map[string]int64
}

// Delegation grants one principal's approval authority to a delegate for a
// cost center and time window.
type Delegation struct {
	ID          string
	PrincipalID string
	DelegateID  string
	CostCenter  string
	StartsAt    time.Time
	EndsAt      time.Time
	CreatedAt   time.Time
	Status      string
}

// ApprovalNode is one position in an approval chain. The actor is resolved
// only when the node is entered.
type ApprovalNode struct {
	Index        int
	PrincipalID  string
	ActorID      string
	DelegationID string
	Status       string
	Decision     string
	LimitAtEntry int64
	EnteredAt    time.Time
	DecidedAt    time.Time
}

// SpendRequest is one spend approval request and its node chain.
type SpendRequest struct {
	ID            string
	ApplicantID   string
	CostCenter    string
	Amount        int64
	Status        string
	CurrentNode   int
	MatrixVersion int
	Nodes         []ApprovalNode
}

// ApprovalTrace is one auditable resolution or decision event.
type ApprovalTrace struct {
	RequestID    string
	NodeIndex    int
	PrincipalID  string
	ActorID      string
	DelegationID string
	Action       string
	Amount       int64
	Limit        int64
	At           time.Time
}

// DelegationSweep reports one expiry sweep.
type DelegationSweep struct {
	Expired          int
	InvalidatedNodes int
}

// LimitExceededError reports the principal whose remaining limit blocks the
// request and the amount that could still be approved.
type LimitExceededError struct {
	PrincipalID string
	ActorID     string
	Required    int64
	Available   int64
}

func (e *LimitExceededError) Error() string {
	return fmt.Sprintf("principal %s remaining limit %d is below required %d", e.PrincipalID, e.Available, e.Required)
}

type resolvedApprover struct {
	actorID      string
	delegationID string
	remaining    int64
}

// OrgSpendDelegationLimit manages limit matrices, delegations and node
// resolution for spend approvals.
type OrgSpendDelegationLimit struct {
	mu sync.Mutex

	matrixVersion int
	matrixLimits  map[string]int64

	delegations map[string]*Delegation
	revokedAt   map[string]time.Time

	requests        map[string]*SpendRequest
	nodeCostCenters map[string][]string
	nodeLocks       map[string][]*sync.Mutex
	traces          map[string][]ApprovalTrace

	approvedSpend   map[string]map[string]int64
	frozenRemaining map[string]int64
	leftAt          map[string]time.Time
	costCenters     map[string]struct{}
}

func NewOrgSpendDelegationLimit() *OrgSpendDelegationLimit {
	return &OrgSpendDelegationLimit{
		matrixLimits:    make(map[string]int64),
		delegations:     make(map[string]*Delegation),
		revokedAt:       make(map[string]time.Time),
		requests:        make(map[string]*SpendRequest),
		nodeCostCenters: make(map[string][]string),
		nodeLocks:       make(map[string][]*sync.Mutex),
		traces:          make(map[string][]ApprovalTrace),
		approvedSpend:   make(map[string]map[string]int64),
		frozenRemaining: make(map[string]int64),
		leftAt:          make(map[string]time.Time),
		costCenters:     make(map[string]struct{}),
	}
}

func (o *OrgSpendDelegationLimit) ensureLocked() {
	if o.matrixLimits == nil {
		o.matrixLimits = make(map[string]int64)
	}
	if o.delegations == nil {
		o.delegations = make(map[string]*Delegation)
	}
	if o.revokedAt == nil {
		o.revokedAt = make(map[string]time.Time)
	}
	if o.requests == nil {
		o.requests = make(map[string]*SpendRequest)
	}
	if o.nodeCostCenters == nil {
		o.nodeCostCenters = make(map[string][]string)
	}
	if o.nodeLocks == nil {
		o.nodeLocks = make(map[string][]*sync.Mutex)
	}
	if o.traces == nil {
		o.traces = make(map[string][]ApprovalTrace)
	}
	if o.approvedSpend == nil {
		o.approvedSpend = make(map[string]map[string]int64)
	}
	if o.frozenRemaining == nil {
		o.frozenRemaining = make(map[string]int64)
	}
	if o.leftAt == nil {
		o.leftAt = make(map[string]time.Time)
	}
	if o.costCenters == nil {
		o.costCenters = make(map[string]struct{})
	}
}

func cloneLimits(source map[string]int64) map[string]int64 {
	if source == nil {
		return nil
	}
	copied := make(map[string]int64, len(source))
	for principalID, limit := range source {
		copied[principalID] = limit
	}
	return copied
}

func cloneRequest(source SpendRequest) SpendRequest {
	copied := source
	copied.Nodes = make([]ApprovalNode, len(source.Nodes))
	copy(copied.Nodes, source.Nodes)
	return copied
}

func cloneTraces(source []ApprovalTrace) []ApprovalTrace {
	if source == nil {
		return nil
	}
	copied := make([]ApprovalTrace, len(source))
	copy(copied, source)
	return copied
}

func ledgerKey(principalID, costCenter string) string {
	return principalID + "\x00" + costCenter
}

// delegationActiveAt uses the half-open window [StartsAt, EndsAt). The end
// instant is the boundary at which the delegation has expired.
func delegationActiveAt(delegation *Delegation, revokedAt time.Time, at time.Time) bool {
	if delegation.Status == DelegationStatusRevoked {
		if revokedAt.IsZero() || !at.Before(revokedAt) {
			return false
		}
	}
	return !at.Before(delegation.StartsAt) && at.Before(delegation.EndsAt)
}

func delegationEffectiveEnd(delegation *Delegation, revokedAt time.Time) time.Time {
	end := delegation.EndsAt
	if delegation.Status == DelegationStatusRevoked && !revokedAt.IsZero() && revokedAt.Before(end) {
		return revokedAt
	}
	return end
}

func intervalsOverlap(startOne, endOne, startTwo, endTwo time.Time) bool {
	return startOne.Before(endTwo) && startTwo.Before(endOne)
}

func delegationStatusAt(delegation Delegation, at time.Time) string {
	switch {
	case at.Before(delegation.StartsAt):
		return DelegationStatusRegistered
	case at.Before(delegation.EndsAt):
		return DelegationStatusEffective
	default:
		return DelegationStatusExpired
	}
}

func (o *OrgSpendDelegationLimit) PublishMatrix(version int, limits map[string]int64) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	if version <= o.matrixVersion {
		return ErrMatrixVersion
	}
	o.matrixVersion = version
	o.matrixLimits = cloneLimits(limits)
	return nil
}

func (o *OrgSpendDelegationLimit) Matrix() LimitMatrix {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	return LimitMatrix{
		Version: o.matrixVersion,
		Limits:  cloneLimits(o.matrixLimits),
	}
}

func (o *OrgSpendDelegationLimit) remainingLimitLocked(principalID, costCenter string) int64 {
	key := ledgerKey(principalID, costCenter)
	if remaining, frozen := o.frozenRemaining[key]; frozen {
		return remaining
	}
	return o.matrixLimits[principalID] - o.approvedSpend[principalID][costCenter]
}

func (o *OrgSpendDelegationLimit) RemainingLimit(principalID, costCenter string) int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	return o.remainingLimitLocked(principalID, costCenter)
}

func (o *OrgSpendDelegationLimit) addApprovedSpendLocked(principalID, costCenter string, amount int64) {
	if o.approvedSpend[principalID] == nil {
		o.approvedSpend[principalID] = make(map[string]int64)
	}
	o.approvedSpend[principalID][costCenter] += amount
	o.costCenters[costCenter] = struct{}{}
}

func (o *OrgSpendDelegationLimit) resolveLocked(principalID, costCenter string, at time.Time) resolvedApprover {
	resolved := resolvedApprover{
		actorID:   principalID,
		remaining: o.remainingLimitLocked(principalID, costCenter),
	}

	var chosen *Delegation
	for _, delegation := range o.delegations {
		if delegation.PrincipalID != principalID || delegation.CostCenter != costCenter {
			continue
		}
		if !delegationActiveAt(delegation, o.revokedAt[delegation.ID], at) {
			continue
		}
		if chosen == nil || delegation.StartsAt.After(chosen.StartsAt) ||
			(delegation.StartsAt.Equal(chosen.StartsAt) && delegation.ID > chosen.ID) {
			chosen = delegation
		}
	}

	if chosen != nil {
		resolved.actorID = chosen.DelegateID
		resolved.delegationID = chosen.ID
	}
	return resolved
}

func (o *OrgSpendDelegationLimit) appendTraceLocked(requestID string, trace ApprovalTrace) {
	o.traces[requestID] = append(o.traces[requestID], trace)
}

func (o *OrgSpendDelegationLimit) invalidateNodesForDelegationLocked(delegationID string, at time.Time) int {
	invalidated := 0
	for _, request := range o.requests {
		if request.Status != RequestStatusApproving {
			continue
		}
		for nodeIndex := range request.Nodes {
			node := &request.Nodes[nodeIndex]
			if node.DelegationID != delegationID || node.Status != NodeStatusPending {
				continue
			}

			node.Status = NodeStatusInvalidated
			invalidated++
			o.appendTraceLocked(request.ID, ApprovalTrace{
				RequestID:    request.ID,
				NodeIndex:    nodeIndex,
				PrincipalID:  node.PrincipalID,
				ActorID:      node.ActorID,
				DelegationID: node.DelegationID,
				Action:       TraceActionInvalidated,
				Amount:       request.Amount,
				Limit:        node.LimitAtEntry,
				At:           at,
			})
		}
	}
	return invalidated
}

func (o *OrgSpendDelegationLimit) freezePrincipalRemainingLocked(principalID string) {
	costCenters := make(map[string]struct{})
	for costCenter := range o.costCenters {
		costCenters[costCenter] = struct{}{}
	}
	for _, delegation := range o.delegations {
		if delegation.PrincipalID == principalID {
			costCenters[delegation.CostCenter] = struct{}{}
		}
	}
	for _, nodeCostCenters := range o.nodeCostCenters {
		for _, costCenter := range nodeCostCenters {
			costCenters[costCenter] = struct{}{}
		}
	}
	for costCenter := range o.approvedSpend[principalID] {
		costCenters[costCenter] = struct{}{}
	}

	for costCenter := range costCenters {
		key := ledgerKey(principalID, costCenter)
		if _, frozen := o.frozenRemaining[key]; frozen {
			continue
		}
		o.frozenRemaining[key] = o.remainingLimitLocked(principalID, costCenter)
	}
}

func (o *OrgSpendDelegationLimit) RegisterDelegation(id, principalID, delegateID, costCenter string, startsAt, endsAt, at time.Time) (Delegation, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	if id == "" || principalID == "" || delegateID == "" || costCenter == "" || !endsAt.After(startsAt) {
		return Delegation{}, ErrInvalidDelegation
	}
	if _, exists := o.delegations[id]; exists {
		return Delegation{}, ErrDelegationExists
	}

	for _, existing := range o.delegations {
		if existing.PrincipalID != principalID || existing.CostCenter != costCenter {
			continue
		}
		if existing.Status == DelegationStatusRevoked {
			continue
		}
		existingEnd := delegationEffectiveEnd(existing, o.revokedAt[existing.ID])
		if intervalsOverlap(startsAt, endsAt, existing.StartsAt, existingEnd) {
			return Delegation{}, ErrDelegationOverlap
		}
	}

	for _, upstream := range o.delegations {
		if upstream.DelegateID != principalID || upstream.CostCenter != costCenter || upstream.ID == id {
			continue
		}
		upstreamEnd := delegationEffectiveEnd(upstream, o.revokedAt[upstream.ID])
		activeAtRegistration := delegationActiveAt(upstream, o.revokedAt[upstream.ID], at)
		overlappingWindow := intervalsOverlap(startsAt, endsAt, upstream.StartsAt, upstreamEnd)
		if activeAtRegistration || overlappingWindow {
			return Delegation{}, ErrSubDelegation
		}
	}

	delegation := Delegation{
		ID:          id,
		PrincipalID: principalID,
		DelegateID:  delegateID,
		CostCenter:  costCenter,
		StartsAt:    startsAt,
		EndsAt:      endsAt,
		CreatedAt:   at,
		Status:      delegationStatusAt(Delegation{StartsAt: startsAt, EndsAt: endsAt}, at),
	}
	o.delegations[id] = &delegation
	o.costCenters[costCenter] = struct{}{}
	return delegation, nil
}

func (o *OrgSpendDelegationLimit) Delegation(id string) (Delegation, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	delegation, ok := o.delegations[id]
	if !ok {
		return Delegation{}, false
	}
	return *delegation, true
}

func (o *OrgSpendDelegationLimit) RevokeDelegation(id string, at time.Time) (Delegation, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	delegation, ok := o.delegations[id]
	if !ok {
		return Delegation{}, ErrDelegationNotFound
	}

	if delegation.Status != DelegationStatusRevoked {
		delegation.Status = DelegationStatusRevoked
		o.revokedAt[id] = at
	}
	o.invalidateNodesForDelegationLocked(id, at)
	return *delegation, nil
}

func (o *OrgSpendDelegationLimit) ExpireDelegations(now time.Time) (DelegationSweep, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	sweep := DelegationSweep{}
	for _, delegation := range o.delegations {
		if delegation.Status == DelegationStatusRevoked {
			continue
		}

		if now.Before(delegation.EndsAt) {
			if delegation.Status == DelegationStatusRegistered && !now.Before(delegation.StartsAt) {
				delegation.Status = DelegationStatusEffective
			}
			continue
		}

		if delegation.Status != DelegationStatusExpired {
			delegation.Status = DelegationStatusExpired
			sweep.Expired++
			sweep.InvalidatedNodes += o.invalidateNodesForDelegationLocked(delegation.ID, now)
		}
	}
	return sweep, nil
}

func (o *OrgSpendDelegationLimit) LeaveOrganization(principalID string, at time.Time) (DelegationSweep, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	if principalID == "" {
		return DelegationSweep{}, ErrInvalidRequest
	}

	o.freezePrincipalRemainingLocked(principalID)
	o.leftAt[principalID] = at

	sweep := DelegationSweep{}
	for _, delegation := range o.delegations {
		if delegation.PrincipalID != principalID {
			continue
		}

		if delegation.Status != DelegationStatusRevoked && delegation.Status != DelegationStatusExpired {
			delegation.Status = DelegationStatusRevoked
			o.revokedAt[delegation.ID] = at
			sweep.Expired++
		}
		sweep.InvalidatedNodes += o.invalidateNodesForDelegationLocked(delegation.ID, at)
	}
	return sweep, nil
}

func (o *OrgSpendDelegationLimit) planNodeResolutionForCostCenterLocked(request *SpendRequest, nodeIndex int, costCenter string, at time.Time) (ApprovalNode, ApprovalTrace, error) {
	source := request.Nodes[nodeIndex]
	resolved := o.resolveLocked(source.PrincipalID, costCenter, at)

	if resolved.actorID == request.ApplicantID {
		return ApprovalNode{}, ApprovalTrace{}, ErrSelfApproval
	}
	if request.Amount > resolved.remaining {
		return ApprovalNode{}, ApprovalTrace{}, &LimitExceededError{
			PrincipalID: source.PrincipalID,
			ActorID:     resolved.actorID,
			Required:    request.Amount,
			Available:   resolved.remaining,
		}
	}

	updated := source
	updated.ActorID = resolved.actorID
	updated.DelegationID = resolved.delegationID
	updated.LimitAtEntry = resolved.remaining

	trace := ApprovalTrace{
		RequestID:    request.ID,
		NodeIndex:    nodeIndex,
		PrincipalID:  source.PrincipalID,
		ActorID:      resolved.actorID,
		DelegationID: resolved.delegationID,
		Action:       TraceActionResolve,
		Amount:       request.Amount,
		Limit:        resolved.remaining,
		At:           at,
	}
	return updated, trace, nil
}

func (o *OrgSpendDelegationLimit) SubmitRequest(id, applicantID, costCenter string, amount int64, approvers []string, at time.Time) (SpendRequest, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	if _, exists := o.requests[id]; exists {
		return SpendRequest{}, ErrRequestExists
	}
	if id == "" || applicantID == "" || costCenter == "" {
		return SpendRequest{}, ErrInvalidRequest
	}
	if amount <= 0 {
		return SpendRequest{}, ErrInvalidAmount
	}
	if len(approvers) == 0 {
		return SpendRequest{}, ErrInvalidApprovers
	}
	for _, approver := range approvers {
		if approver == "" {
			return SpendRequest{}, ErrInvalidApprovers
		}
		if approver == applicantID {
			return SpendRequest{}, ErrSelfApproval
		}
	}

	nodes := make([]ApprovalNode, 0, len(approvers))
	traces := make([]ApprovalTrace, 0, len(approvers))
	nodeCostCenters := make([]string, len(approvers))
	nodeLocks := make([]*sync.Mutex, len(approvers))

	for nodeIndex, principalID := range approvers {
		resolved := o.resolveLocked(principalID, costCenter, at)
		if resolved.actorID == applicantID {
			return SpendRequest{}, ErrSelfApproval
		}
		if amount > resolved.remaining {
			return SpendRequest{}, &LimitExceededError{
				PrincipalID: principalID,
				ActorID:     resolved.actorID,
				Required:    amount,
				Available:   resolved.remaining,
			}
		}

		nodes = append(nodes, ApprovalNode{
			Index:        nodeIndex,
			PrincipalID:  principalID,
			ActorID:      resolved.actorID,
			DelegationID: resolved.delegationID,
			Status:       NodeStatusPending,
			LimitAtEntry: resolved.remaining,
		})
		traces = append(traces, ApprovalTrace{
			RequestID:    id,
			NodeIndex:    nodeIndex,
			PrincipalID:  principalID,
			ActorID:      resolved.actorID,
			DelegationID: resolved.delegationID,
			Action:       TraceActionResolve,
			Amount:       amount,
			Limit:        resolved.remaining,
			At:           at,
		})
		nodeCostCenters[nodeIndex] = costCenter
		nodeLocks[nodeIndex] = &sync.Mutex{}
	}

	request := &SpendRequest{
		ID:            id,
		ApplicantID:   applicantID,
		CostCenter:    costCenter,
		Amount:        amount,
		Status:        RequestStatusApproving,
		CurrentNode:   0,
		MatrixVersion: o.matrixVersion,
		Nodes:         nodes,
	}
	o.requests[id] = request
	o.nodeCostCenters[id] = nodeCostCenters
	o.nodeLocks[id] = nodeLocks
	o.traces[id] = traces
	o.costCenters[costCenter] = struct{}{}

	return cloneRequest(*request), nil
}

func (o *OrgSpendDelegationLimit) Request(requestID string) (SpendRequest, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	request, ok := o.requests[requestID]
	if !ok {
		return SpendRequest{}, false
	}
	return cloneRequest(*request), true
}

func (o *OrgSpendDelegationLimit) Trace(requestID string) []ApprovalTrace {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	return cloneTraces(o.traces[requestID])
}

func (o *OrgSpendDelegationLimit) ResolvePending(requestID string, at time.Time) (SpendRequest, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	request, ok := o.requests[requestID]
	if !ok {
		return SpendRequest{}, ErrRequestNotFound
	}
	if request.Status != RequestStatusApproving {
		return SpendRequest{}, ErrRequestNotApproving
	}

	type resolvedNode struct {
		index int
		node  ApprovalNode
		trace ApprovalTrace
	}
	plans := make([]resolvedNode, 0, len(request.Nodes))
	for nodeIndex := range request.Nodes {
		status := request.Nodes[nodeIndex].Status
		if status != NodeStatusPending && status != NodeStatusInvalidated {
			continue
		}
		costCenter := o.nodeCostCenters[requestID][nodeIndex]
		updatedNode, trace, err := o.planNodeResolutionForCostCenterLocked(request, nodeIndex, costCenter, at)
		if err != nil {
			return SpendRequest{}, err
		}
		plans = append(plans, resolvedNode{index: nodeIndex, node: updatedNode, trace: trace})
	}

	for _, plan := range plans {
		node := &request.Nodes[plan.index]
		node.ActorID = plan.node.ActorID
		node.DelegationID = plan.node.DelegationID
		node.LimitAtEntry = plan.node.LimitAtEntry
		if node.Status == NodeStatusInvalidated {
			node.Status = NodeStatusPending
		}
		o.appendTraceLocked(requestID, plan.trace)
	}

	return cloneRequest(*request), nil
}

func (o *OrgSpendDelegationLimit) ChangeCostCenter(requestID, costCenter string, at time.Time) (SpendRequest, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	if costCenter == "" {
		return SpendRequest{}, ErrInvalidCostCenter
	}
	request, ok := o.requests[requestID]
	if !ok {
		return SpendRequest{}, ErrRequestNotFound
	}
	if request.Status != RequestStatusApproving {
		return SpendRequest{}, ErrRequestNotApproving
	}

	type resolvedNode struct {
		index int
		node  ApprovalNode
		trace ApprovalTrace
	}
	plans := make([]resolvedNode, 0, len(request.Nodes))
	for nodeIndex := range request.Nodes {
		status := request.Nodes[nodeIndex].Status
		if status != NodeStatusPending && status != NodeStatusInvalidated {
			continue
		}
		updatedNode, trace, err := o.planNodeResolutionForCostCenterLocked(request, nodeIndex, costCenter, at)
		if err != nil {
			return SpendRequest{}, err
		}
		plans = append(plans, resolvedNode{index: nodeIndex, node: updatedNode, trace: trace})
	}

	for _, plan := range plans {
		node := &request.Nodes[plan.index]
		node.ActorID = plan.node.ActorID
		node.DelegationID = plan.node.DelegationID
		node.LimitAtEntry = plan.node.LimitAtEntry
		if node.Status == NodeStatusInvalidated {
			node.Status = NodeStatusPending
		}
		o.nodeCostCenters[requestID][plan.index] = costCenter
		o.appendTraceLocked(requestID, plan.trace)
	}

	request.CostCenter = costCenter
	o.costCenters[costCenter] = struct{}{}
	return cloneRequest(*request), nil
}

func (o *OrgSpendDelegationLimit) AdvanceRequest(requestID, decision string, at time.Time) (SpendRequest, error) {
	o.mu.Lock()
	o.ensureLocked()

	request := o.requests[requestID]
	if request == nil {
		o.mu.Unlock()
		return SpendRequest{}, ErrRequestNotFound
	}
	if decision != DecisionApprove && decision != DecisionReject {
		o.mu.Unlock()
		return SpendRequest{}, ErrInvalidDecision
	}
	if request.Status != RequestStatusApproving {
		o.mu.Unlock()
		return SpendRequest{}, ErrNodeAlreadyDecided
	}

	nodeIndex := request.CurrentNode
	if nodeIndex < 0 || nodeIndex >= len(request.Nodes) {
		o.mu.Unlock()
		return SpendRequest{}, ErrNodeAlreadyDecided
	}
	currentNode := &request.Nodes[nodeIndex]
	if currentNode.Status == NodeStatusPassed || currentNode.Status == NodeStatusRejected {
		o.mu.Unlock()
		return SpendRequest{}, ErrNodeAlreadyDecided
	}

	nodeLocks := o.nodeLocks[requestID]
	if nodeIndex >= len(nodeLocks) || nodeLocks[nodeIndex] == nil {
		o.mu.Unlock()
		return SpendRequest{}, ErrNodeAlreadyDecided
	}
	nodeMu := nodeLocks[nodeIndex]
	o.mu.Unlock()

	nodeMu.Lock()
	defer nodeMu.Unlock()

	o.mu.Lock()
	defer o.mu.Unlock()

	request = o.requests[requestID]
	if request == nil {
		return SpendRequest{}, ErrRequestNotFound
	}
	if request.Status != RequestStatusApproving || request.CurrentNode != nodeIndex {
		return SpendRequest{}, ErrNodeAlreadyDecided
	}
	currentNode = &request.Nodes[nodeIndex]
	if currentNode.Status == NodeStatusPassed || currentNode.Status == NodeStatusRejected {
		return cloneRequest(*request), ErrNodeAlreadyDecided
	}

	costCenter := o.nodeCostCenters[requestID][nodeIndex]
	plannedNode, resolveTrace, err := o.planNodeResolutionForCostCenterLocked(request, nodeIndex, costCenter, at)
	if err != nil {
		return SpendRequest{}, err
	}

	currentNode.ActorID = plannedNode.ActorID
	currentNode.DelegationID = plannedNode.DelegationID
	currentNode.LimitAtEntry = plannedNode.LimitAtEntry
	currentNode.EnteredAt = at

	decisionTrace := ApprovalTrace{
		RequestID:    requestID,
		NodeIndex:    nodeIndex,
		PrincipalID:  currentNode.PrincipalID,
		ActorID:      currentNode.ActorID,
		DelegationID: currentNode.DelegationID,
		Action:       decision,
		Amount:       request.Amount,
		Limit:        currentNode.LimitAtEntry,
		At:           at,
	}
	o.traces[requestID] = append(o.traces[requestID], resolveTrace, decisionTrace)

	currentNode.Decision = decision
	currentNode.DecidedAt = at

	if decision == DecisionApprove {
		currentNode.Status = NodeStatusPassed
		o.addApprovedSpendLocked(currentNode.PrincipalID, costCenter, request.Amount)

		if nodeIndex+1 >= len(request.Nodes) {
			request.Status = RequestStatusApproved
			request.CurrentNode = len(request.Nodes)
		} else {
			request.CurrentNode = nodeIndex + 1
		}
	} else {
		currentNode.Status = NodeStatusRejected
		request.Status = RequestStatusRejected
	}

	return cloneRequest(*request), nil
}
