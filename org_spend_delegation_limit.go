package task

import (
	"errors"
	"fmt"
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
	ErrRequestNotApproving = errors.New("spend request is not approving")
	ErrNodeAlreadyDecided  = errors.New("approval node already decided")
	ErrInvalidDecision     = errors.New("invalid approval decision")
	errNotImplemented      = errors.New("not implemented")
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

// OrgSpendDelegationLimit manages limit matrices, delegations and node
// resolution for spend approvals.
type OrgSpendDelegationLimit struct {
}

func NewOrgSpendDelegationLimit() *OrgSpendDelegationLimit {
	return &OrgSpendDelegationLimit{}
}

func (o *OrgSpendDelegationLimit) PublishMatrix(version int, limits map[string]int64) error {
	return errNotImplemented
}

func (o *OrgSpendDelegationLimit) Matrix() LimitMatrix {
	return LimitMatrix{}
}

func (o *OrgSpendDelegationLimit) RemainingLimit(principalID, costCenter string) int64 {
	return 0
}

func (o *OrgSpendDelegationLimit) RegisterDelegation(id, principalID, delegateID, costCenter string, startsAt, endsAt, at time.Time) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) RevokeDelegation(id string, at time.Time) (Delegation, error) {
	return Delegation{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) Delegation(id string) (Delegation, bool) {
	return Delegation{}, false
}

func (o *OrgSpendDelegationLimit) ExpireDelegations(now time.Time) (DelegationSweep, error) {
	return DelegationSweep{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) LeaveOrganization(principalID string, at time.Time) (DelegationSweep, error) {
	return DelegationSweep{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) SubmitRequest(id, applicantID, costCenter string, amount int64, approvers []string, at time.Time) (SpendRequest, error) {
	return SpendRequest{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) AdvanceRequest(requestID, decision string, at time.Time) (SpendRequest, error) {
	return SpendRequest{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) ResolvePending(requestID string, at time.Time) (SpendRequest, error) {
	return SpendRequest{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) ChangeCostCenter(requestID, costCenter string, at time.Time) (SpendRequest, error) {
	return SpendRequest{}, errNotImplemented
}

func (o *OrgSpendDelegationLimit) Request(requestID string) (SpendRequest, bool) {
	return SpendRequest{}, false
}

func (o *OrgSpendDelegationLimit) Trace(requestID string) []ApprovalTrace {
	return nil
}
