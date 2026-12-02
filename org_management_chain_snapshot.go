package task

import (
	"errors"
	"sync"
)

// MaxChainDepth 是审批链快照的最大层级。
const MaxChainDepth = 3

var (
	ErrNotImplemented      = errors.New("org_management_chain_snapshot: not implemented")
	ErrInvalidArgument     = errors.New("org_management_chain_snapshot: invalid argument")
	ErrNoEffectiveEdge     = errors.New("org_management_chain_snapshot: no effective management edge")
	ErrEffectiveEdgeExists = errors.New("org_management_chain_snapshot: effective management edge already exists")
	ErrEdgeNotFound        = errors.New("org_management_chain_snapshot: management edge not found")
	ErrRequestNotFound     = errors.New("org_management_chain_snapshot: approval request not found")
	ErrNotCurrentApprover  = errors.New("org_management_chain_snapshot: not the current approver")
	ErrInvalidTransition   = errors.New("org_management_chain_snapshot: invalid state transition")
	ErrDuplicateRequest    = errors.New("org_management_chain_snapshot: duplicate approval request")
)

// EdgeState 描述管理关系边的状态。
type EdgeState int

const (
	EdgePending    EdgeState = iota // 待生效
	EdgeEffective                   // 生效
	EdgeSuperseded                  // 被替代
)

// ManagementEdge 是一条汇报关系边。
type ManagementEdge struct {
	EdgeID       string
	EmployeeID   string
	ManagerID    string
	State        EdgeState
	EffectiveAt  int64
	SupersededAt int64
}

// NodeState 描述审批链节点的可用性。
type NodeState int

const (
	NodeAvailable NodeState = iota // 可用
	NodeInvalid                    // 失效
)

// ChainNode 是审批链快照中的一个节点。
type ChainNode struct {
	EmployeeID string
	Level      int
	State      NodeState
}

// ApprovalState 描述审批单的生命周期状态。
type ApprovalState int

const (
	ApprovalSubmitted  ApprovalState = iota // 已提交
	ApprovalInProgress                      // 逐级审批中
	ApprovalApproved                        // 已批准
	ApprovalRejected                        // 已拒绝
	ApprovalWithdrawn                       // 已撤回
	ApprovalExhausted                       // 链耗尽待人工
)

// FallbackPolicy 是链耗尽后的兜底策略。
type FallbackPolicy int

const (
	FallbackManual     FallbackPolicy = iota // 转人工裁决
	FallbackAutoReject                       // 自动拒绝
)

// Decision 是一条审批决策。
type Decision struct {
	ApproverID string
	Action     string
	At         int64
}

// ApprovalView 是审批单的只读视图。
type ApprovalView struct {
	RequestID       string
	RequesterID     string
	Amount          int
	State           ApprovalState
	CurrentApprover string
	Chain           []ChainNode
	Decisions       []Decision
	Fallback        FallbackPolicy
	Reason          string
	SubmittedAt     int64
}

// OrgManagementChainSnapshot 管理汇报关系边与审批链快照。
type OrgManagementChainSnapshot struct {
	mu sync.RWMutex
}

func NewOrgManagementChainSnapshot() *OrgManagementChainSnapshot {
	return &OrgManagementChainSnapshot{}
}

func (o *OrgManagementChainSnapshot) RegisterEdge(employeeID, managerID string, effectiveAt int64) (ManagementEdge, error) {
	return ManagementEdge{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) ActivateEdge(edgeID string, now int64) (ManagementEdge, error) {
	return ManagementEdge{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) RetireEdge(employeeID string, now int64) (ManagementEdge, error) {
	return ManagementEdge{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) EffectiveEdge(employeeID string, at int64) (ManagementEdge, error) {
	return ManagementEdge{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) Submit(requestID, requesterID string, amount int, fallback FallbackPolicy, now int64) (ApprovalView, error) {
	return ApprovalView{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) Approve(requestID, approverID string, now int64) (ApprovalView, error) {
	return ApprovalView{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) Reject(requestID, approverID string, now int64) (ApprovalView, error) {
	return ApprovalView{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) Withdraw(requestID, requesterID string, now int64) (ApprovalView, error) {
	return ApprovalView{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) InvalidateApprover(employeeID string, now int64) (int, error) {
	return 0, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) Chain(requestID string) ([]ChainNode, error) {
	return nil, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) Request(requestID string) (ApprovalView, error) {
	return ApprovalView{}, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) InFlight(requesterID string) []ApprovalView {
	return nil
}

func (o *OrgManagementChainSnapshot) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (o *OrgManagementChainSnapshot) Restore(data []byte) error {
	return ErrNotImplemented
}
