package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// auditLocation 用于审计留痕中把合成时间戳格式化为统一的北京时间，
// 保证 Reason/Trace 中的触发时刻可读且可复现。
var auditLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

func formatAuditTime(at int64) string {
	if at == 0 {
		return "-"
	}
	return time.Unix(at, 0).In(auditLocation).Format("2006-01-02 15:04:05")
}

// MaxChainDepth 是审批链快照向上冻结的最大层级。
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
	EdgePending    EdgeState = iota // 待生效：登记后仅为候选，不参与链解析
	EdgeEffective                   // 生效：同一员工同一时刻唯一一条
	EdgeSuperseded                  // 被替代：保留不删除，供历史链查询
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

// NodeState 描述审批链快照节点的可用性。
type NodeState int

const (
	NodeAvailable NodeState = iota // 可用
	NodeInvalid                    // 失效（离职/停用），仅在快照内被跳过
)

// ChainNode 是审批链快照中的一个节点。快照写入后 EmployeeID/Level/SourceEdgeID
// 不再改写；State 只允许在单据自身快照内从 Available 变为 Invalid。
type ChainNode struct {
	EmployeeID   string
	Level        int
	State        NodeState
	SourceEdgeID string
}

// ApprovalState 描述审批单的生命周期状态。
type ApprovalState int

const (
	ApprovalSubmitted  ApprovalState = iota // 已提交，等待当前节点
	ApprovalInProgress                      // 逐级审批中
	ApprovalApproved                        // 已批准（终态）
	ApprovalRejected                        // 已拒绝（终态，含自动拒绝兜底）
	ApprovalWithdrawn                       // 已撤回（终态）
	ApprovalExhausted                       // 链耗尽，转人工裁决（待裁决）
)

// FallbackPolicy 是快照内节点全部失效后的兜底策略。
type FallbackPolicy int

const (
	FallbackManual     FallbackPolicy = iota // 转人工裁决（待裁决）
	FallbackAutoReject                       // 自动拒绝并记链耗尽
)

// Decision 是一条审批决策。
type Decision struct {
	ApproverID string
	Action     string
	At         int64
}

// TraceKind 标识一条链快照审计痕迹的类型。
type TraceKind string

const (
	TraceNodeInvalid  TraceKind = "node_invalid"            // 快照节点被标记失效
	TraceDegradeSkip  TraceKind = "degrade_skip"            // 降级时跳过某个失效节点
	TraceFallback     TraceKind = "fallback"                // 触发兜底策略
	TraceWithdraw     TraceKind = "withdraw"                // 提交人撤回
	TraceAdjudicate   TraceKind = "adjudicate"              // 人工兜底裁决
	TraceVacationNote TraceKind = "vacation_proxy_excluded" // 休假代理未写入快照
)

// TraceEntry 是一条逐节点的降级/兜底留痕。
type TraceEntry struct {
	Kind          TraceKind      `json:"kind"`
	Level         int            `json:"level,omitempty"`
	ApproverID    string         `json:"approver_id,omitempty"`
	At            int64          `json:"at"`
	InvalidatedAt int64          `json:"invalidated_at,omitempty"`
	FromApprover  string         `json:"from_approver,omitempty"`
	ToApprover    string         `json:"to_approver,omitempty"`
	Policy        FallbackPolicy `json:"policy,omitempty"`
	State         ApprovalState  `json:"state,omitempty"`
	Reason        string         `json:"reason,omitempty"`
}

// VacationPeriod 记录某主管的休假代理期。代理仅用于人事通知，
// 永远不会作为审批节点写入链快照。
type VacationPeriod struct {
	EmployeeID string `json:"employee_id"`
	ProxyID    string `json:"proxy_id"`
	StartAt    int64  `json:"start_at"`
	EndAt      int64  `json:"end_at"`
}

// ApprovalView 是审批单的只读视图（切片均为副本，调用方修改不影响存储）。
type ApprovalView struct {
	RequestID        string
	RequesterID      string
	Amount           int
	State            ApprovalState
	CurrentApprover  string
	Chain            []ChainNode
	Decisions        []Decision
	Fallback         FallbackPolicy
	Reason           string
	SubmittedAt      int64
	Traces           []TraceEntry
	FallbackAt       int64
	WithdrawnAt      int64
	ExhaustionReason string
}

// requestRecord 是单据的内部可变记录。链快照在 Submit 时冻结，
// 之后只有节点 State 与当前位置随串行推进变化，节点顺序与来源边永不改写。
type requestRecord struct {
	RequestID        string         `json:"request_id"`
	RequesterID      string         `json:"requester_id"`
	Amount           int            `json:"amount"`
	Fallback         FallbackPolicy `json:"fallback"`
	SubmittedAt      int64          `json:"submitted_at"`
	State            ApprovalState  `json:"state"`
	CurrentIndex     int            `json:"current_index"`
	Chain            []ChainNode    `json:"chain"`
	Decisions        []Decision     `json:"decisions"`
	Traces           []TraceEntry   `json:"traces"`
	Reason           string         `json:"reason"`
	ExhaustionReason string         `json:"exhaustion_reason"`
	FallbackAt       int64          `json:"fallback_at"`
	WithdrawnAt      int64          `json:"withdrawn_at"`
}

// OrgManagementChainSnapshot 管理汇报关系边与审批链快照。
// 所有状态由同一把互斥锁保护：边切换、快照冻结、审批推进、失效降级
// 全部串行化，因此并发下每张单只会看到完整旧链或完整新链。
type OrgManagementChainSnapshot struct {
	mu sync.RWMutex

	edgeSeq             int64
	edges               map[string]*ManagementEdge
	effectiveByEmployee map[string]string // employeeID -> 当前唯一生效边 EdgeID
	invalidAt           map[string]int64  // approverID -> 首次失效时刻
	requests            map[string]*requestRecord
	vacations           map[string][]VacationPeriod
}

// NewOrgManagementChainSnapshot 创建一个空的链快照管理器。
func NewOrgManagementChainSnapshot() *OrgManagementChainSnapshot {
	return &OrgManagementChainSnapshot{
		edges:               make(map[string]*ManagementEdge),
		effectiveByEmployee: make(map[string]string),
		invalidAt:           make(map[string]int64),
		requests:            make(map[string]*requestRecord),
		vacations:           make(map[string][]VacationPeriod),
	}
}

func (o *OrgManagementChainSnapshot) ensureLocked() {
	if o.edges == nil {
		o.edges = make(map[string]*ManagementEdge)
	}
	if o.effectiveByEmployee == nil {
		o.effectiveByEmployee = make(map[string]string)
	}
	if o.invalidAt == nil {
		o.invalidAt = make(map[string]int64)
	}
	if o.requests == nil {
		o.requests = make(map[string]*requestRecord)
	}
	if o.vacations == nil {
		o.vacations = make(map[string][]VacationPeriod)
	}
}

// RegisterEdge 登记一条管理边。登记后为待生效候选，不参与任何链解析。
func (o *OrgManagementChainSnapshot) RegisterEdge(employeeID, managerID string, effectiveAt int64) (ManagementEdge, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	if employeeID == "" || managerID == "" {
		return ManagementEdge{}, fmt.Errorf("%w: employeeID and managerID are required", ErrInvalidArgument)
	}
	o.edgeSeq++
	edge := &ManagementEdge{
		EdgeID:      fmt.Sprintf("MGMT-EDGE-%08d", o.edgeSeq),
		EmployeeID:  employeeID,
		ManagerID:   managerID,
		State:       EdgePending,
		EffectiveAt: effectiveAt,
	}
	o.edges[edge.EdgeID] = edge
	return *edge, nil
}

// ActivateEdge 激活一条待生效边。同一员工已存在生效边时返回 ErrEffectiveEdgeExists；
// 必须先 RetireEdge 停用旧边。激活是原子的，保证同一员工同一时刻至多一条生效边。
func (o *OrgManagementChainSnapshot) ActivateEdge(edgeID string, now int64) (ManagementEdge, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	edge, ok := o.edges[edgeID]
	if !ok {
		return ManagementEdge{}, fmt.Errorf("%w: %s", ErrEdgeNotFound, edgeID)
	}
	switch edge.State {
	case EdgeEffective:
		return *edge, nil // 幂等：同一条边重复激活不改变不变量
	case EdgeSuperseded:
		return ManagementEdge{}, fmt.Errorf("%w: edge %s is superseded and cannot be reactivated", ErrInvalidTransition, edgeID)
	}
	if currentID, exists := o.effectiveByEmployee[edge.EmployeeID]; exists && currentID != edge.EdgeID {
		return ManagementEdge{}, fmt.Errorf("%w: employee %s already has effective edge %s", ErrEffectiveEdgeExists, edge.EmployeeID, currentID)
	}
	edge.State = EdgeEffective
	edge.EffectiveAt = now
	edge.SupersededAt = 0
	o.effectiveByEmployee[edge.EmployeeID] = edge.EdgeID
	return *edge, nil
}

// RetireEdge 停用员工当前生效边：旧边保留并记录被替代时刻，只影响之后的链解析，
// 不改写任何已提交单据的冻结快照。
func (o *OrgManagementChainSnapshot) RetireEdge(employeeID string, now int64) (ManagementEdge, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	edgeID, ok := o.effectiveByEmployee[employeeID]
	if !ok {
		return ManagementEdge{}, fmt.Errorf("%w: employee %s has no effective edge to retire", ErrNoEffectiveEdge, employeeID)
	}
	edge := o.edges[edgeID]
	edge.State = EdgeSuperseded
	edge.SupersededAt = now
	delete(o.effectiveByEmployee, employeeID)
	return *edge, nil
}

// EffectiveEdge 返回员工在 at 时刻有效的管理边。当前生效边优先；
// at 早于当前边生效时刻时回退到历史被替代边的有效区间，供历史链查询。
func (o *OrgManagementChainSnapshot) EffectiveEdge(employeeID string, at int64) (ManagementEdge, error) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.effectiveEdgeAtLocked(employeeID, at)
}

func (o *OrgManagementChainSnapshot) effectiveEdgeAtLocked(employeeID string, at int64) (ManagementEdge, error) {
	if edgeID, ok := o.effectiveByEmployee[employeeID]; ok {
		edge := o.edges[edgeID]
		if edge.EffectiveAt <= at {
			return *edge, nil
		}
	}
	var historical *ManagementEdge
	for _, edge := range o.edges {
		if edge.EmployeeID != employeeID || edge.State != EdgeSuperseded {
			continue
		}
		if edge.EffectiveAt <= at && (edge.SupersededAt == 0 || at < edge.SupersededAt) {
			if historical == nil || edge.EffectiveAt > historical.EffectiveAt {
				candidate := edge
				historical = candidate
			}
		}
	}
	if historical != nil {
		return *historical, nil
	}
	return ManagementEdge{}, fmt.Errorf("%w: employee %s at ts=%d", ErrNoEffectiveEdge, employeeID, at)
}

// RegisterVacation 登记主管休假代理期。代理不会进入审批链快照。
func (o *OrgManagementChainSnapshot) RegisterVacation(employeeID, proxyID string, startAt, endAt int64) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	if employeeID == "" || proxyID == "" {
		return fmt.Errorf("%w: employeeID and proxyID are required", ErrInvalidArgument)
	}
	if endAt < startAt {
		return fmt.Errorf("%w: vacation end before start", ErrInvalidArgument)
	}
	o.vacations[employeeID] = append(o.vacations[employeeID], VacationPeriod{
		EmployeeID: employeeID, ProxyID: proxyID, StartAt: startAt, EndAt: endAt,
	})
	return nil
}

// VacationProxy 返回员工在 at 时刻休假代理的代理人 ID（若在代理期内）。
func (o *OrgManagementChainSnapshot) VacationProxy(employeeID string, at int64) (string, bool) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	for _, period := range o.vacations[employeeID] {
		if at >= period.StartAt && at <= period.EndAt {
			return period.ProxyID, true
		}
	}
	return "", false
}

// Submit 按提交时刻的生效边向上冻结三级链快照。快照写入节点顺序与来源边，
// 随单据持久化，之后汇报关系变更不再改写它。
func (o *OrgManagementChainSnapshot) Submit(requestID, requesterID string, amount int, fallback FallbackPolicy, now int64) (ApprovalView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	if requestID == "" || requesterID == "" {
		return ApprovalView{}, fmt.Errorf("%w: requestID and requesterID are required", ErrInvalidArgument)
	}
	if _, exists := o.requests[requestID]; exists {
		return ApprovalView{}, fmt.Errorf("%w: %s", ErrDuplicateRequest, requestID)
	}
	if fallback != FallbackManual && fallback != FallbackAutoReject {
		return ApprovalView{}, fmt.Errorf("%w: unknown fallback policy %d", ErrInvalidArgument, fallback)
	}

	chain, err := o.freezeChainLocked(requesterID, now)
	if err != nil {
		return ApprovalView{}, err
	}

	req := &requestRecord{
		RequestID:    requestID,
		RequesterID:  requesterID,
		Amount:       amount,
		Fallback:     fallback,
		SubmittedAt:  now,
		State:        ApprovalSubmitted,
		CurrentIndex: 0,
		Chain:        chain,
	}

	// 提交前已被登记失效的审批人，其节点在冻结时即继承失效状态；
	// 若链上全部节点提交前已失效，立即按单据兜底策略处理并留痕。
	for i := range req.Chain {
		invalidatedAt, alreadyInvalid := o.invalidAt[req.Chain[i].EmployeeID]
		if !alreadyInvalid {
			continue
		}
		req.Chain[i].State = NodeInvalid
		req.Traces = append(req.Traces, TraceEntry{
			Kind: TraceNodeInvalid, Level: req.Chain[i].Level,
			ApproverID: req.Chain[i].EmployeeID, At: now, InvalidatedAt: invalidatedAt,
			Reason: "approver already invalid before submit; invalid state inherited by the frozen snapshot",
		})
	}
	// 休假代理只作为人事信息存在：解析出的节点始终是真实管理边指向的主管，
	// 代理人 ID 不会写入链节点。
	for i := range req.Chain {
		if proxyID, onLeave := o.vacationProxyLocked(req.Chain[i].EmployeeID, now); onLeave {
			req.Traces = append(req.Traces, TraceEntry{
				Kind: TraceVacationNote, Level: req.Chain[i].Level,
				ApproverID: req.Chain[i].EmployeeID, At: now,
				Reason: fmt.Sprintf("manager %s is on vacation with proxy %s; proxy is excluded from the snapshot", req.Chain[i].EmployeeID, proxyID),
			})
		}
	}

	o.requests[requestID] = req
	o.settleCurrentLocked(req, now)
	return o.viewLocked(req), nil
}

// freezeChainLocked 沿提交时刻的唯一生效边向上解析至多 MaxChainDepth 个节点，
// 每个节点记录层级与来源边 ID。整个解析在同一把锁内完成，
// 因此一条链要么全部来自旧组织图，要么全部来自新组织图。
func (o *OrgManagementChainSnapshot) freezeChainLocked(requesterID string, now int64) ([]ChainNode, error) {
	chain := make([]ChainNode, 0, MaxChainDepth)
	currentEmployee := requesterID
	visited := map[string]bool{requesterID: true}
	for level := 1; level <= MaxChainDepth; level++ {
		edge, err := o.effectiveEdgeAtLocked(currentEmployee, now)
		if err != nil {
			if errors.Is(err, ErrNoEffectiveEdge) {
				if level == 1 {
					return nil, err
				}
				break // 汇报线不足三级时冻结已存在的层级
			}
			return nil, err
		}
		if visited[edge.ManagerID] {
			break // 防御汇报环
		}
		visited[edge.ManagerID] = true
		chain = append(chain, ChainNode{
			EmployeeID:   edge.ManagerID,
			Level:        level,
			State:        NodeAvailable,
			SourceEdgeID: edge.EdgeID,
		})
		currentEmployee = edge.ManagerID
	}
	if len(chain) == 0 {
		return nil, fmt.Errorf("%w: requester %s has no manager at submit ts=%d", ErrNoEffectiveEdge, requesterID, now)
	}
	return chain, nil
}

func (o *OrgManagementChainSnapshot) vacationProxyLocked(employeeID string, at int64) (string, bool) {
	for _, period := range o.vacations[employeeID] {
		if at >= period.StartAt && at <= period.EndAt {
			return period.ProxyID, true
		}
	}
	return "", false
}

// Approve 只承认快照当前节点：非当前节点调用返回 ErrNotCurrentApprover，
// 不跳级、不代签；当前节点处理后才按快照顺序推进，遇到失效节点只在快照内跳过。
func (o *OrgManagementChainSnapshot) Approve(requestID, approverID string, now int64) (ApprovalView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	req, err := o.mustRequestLocked(requestID)
	if err != nil {
		return ApprovalView{}, err
	}
	if req.State != ApprovalSubmitted && req.State != ApprovalInProgress {
		return o.viewLocked(req), fmt.Errorf("%w: request %s is terminal (%s)", ErrInvalidTransition, requestID, approvalStateName(req.State))
	}
	if req.CurrentIndex < 0 || req.CurrentIndex >= len(req.Chain) {
		return o.viewLocked(req), fmt.Errorf("%w: request %s has no current approver", ErrInvalidTransition, requestID)
	}
	current := req.Chain[req.CurrentIndex]
	if current.EmployeeID != approverID {
		return o.viewLocked(req), fmt.Errorf("%w: request %s current approver is %s, caller is %s", ErrNotCurrentApprover, requestID, current.EmployeeID, approverID)
	}
	if current.State == NodeInvalid {
		// 理论上失效即降级会立刻结算；这里做防御性结算后按非当前节点拒绝。
		o.settleCurrentLocked(req, now)
		return o.viewLocked(req), fmt.Errorf("%w: current node %s was invalidated and degraded", ErrNotCurrentApprover, current.EmployeeID)
	}

	req.Decisions = append(req.Decisions, Decision{ApproverID: approverID, Action: "approve", At: now})
	if req.CurrentIndex == len(req.Chain)-1 {
		req.State = ApprovalApproved
		req.CurrentIndex = len(req.Chain) // 当前位置移出链尾，决策不可回退
		return o.viewLocked(req), nil
	}
	req.State = ApprovalInProgress
	o.advanceAfterApprovalLocked(req, now)
	return o.viewLocked(req), nil
}

// Reject 由快照当前审批人作出拒绝决策，单据立即进入已拒绝终态。
func (o *OrgManagementChainSnapshot) Reject(requestID, approverID string, now int64) (ApprovalView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	req, err := o.mustRequestLocked(requestID)
	if err != nil {
		return ApprovalView{}, err
	}
	if req.State != ApprovalSubmitted && req.State != ApprovalInProgress {
		return o.viewLocked(req), fmt.Errorf("%w: request %s is terminal (%s)", ErrInvalidTransition, requestID, approvalStateName(req.State))
	}
	if req.CurrentIndex >= len(req.Chain) {
		return o.viewLocked(req), fmt.Errorf("%w: request %s has no current approver", ErrInvalidTransition, requestID)
	}
	current := req.Chain[req.CurrentIndex]
	if current.EmployeeID != approverID {
		return o.viewLocked(req), fmt.Errorf("%w: request %s current approver is %s, caller is %s", ErrNotCurrentApprover, requestID, current.EmployeeID, approverID)
	}
	req.Decisions = append(req.Decisions, Decision{ApproverID: approverID, Action: "reject", At: now})
	req.State = ApprovalRejected
	req.CurrentIndex = len(req.Chain)
	req.Reason = fmt.Sprintf("rejected by current approver %s at ts=%d", approverID, now)
	return o.viewLocked(req), nil
}

// Withdraw 只允许提交人在批准/拒绝之前撤回；撤回后快照保留供查询，节点不再推进。
func (o *OrgManagementChainSnapshot) Withdraw(requestID, requesterID string, now int64) (ApprovalView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	req, err := o.mustRequestLocked(requestID)
	if err != nil {
		return ApprovalView{}, err
	}
	if req.RequesterID != requesterID {
		return o.viewLocked(req), fmt.Errorf("%w: request %s can only be withdrawn by submitter %s", ErrInvalidArgument, requestID, req.RequesterID)
	}
	if req.State != ApprovalSubmitted && req.State != ApprovalInProgress {
		return o.viewLocked(req), fmt.Errorf("%w: request %s already terminal (%s), withdraw only before approval/rejection", ErrInvalidTransition, requestID, approvalStateName(req.State))
	}
	req.State = ApprovalWithdrawn
	req.WithdrawnAt = now
	req.Traces = append(req.Traces, TraceEntry{
		Kind: TraceWithdraw, ApproverID: requesterID, At: now,
		Reason: "withdrawn by submitter before final decision; frozen chain retained for query",
	})
	return o.viewLocked(req), nil
}

// Adjudicate 对链耗尽后转人工裁决的单据作出最终裁决；
// 已批准/已拒绝/已撤回的单据不能再裁决，决策不翻转。
func (o *OrgManagementChainSnapshot) Adjudicate(requestID, adjudicatorID string, approve bool, now int64) (ApprovalView, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	req, err := o.mustRequestLocked(requestID)
	if err != nil {
		return ApprovalView{}, err
	}
	if req.State != ApprovalExhausted {
		return o.viewLocked(req), fmt.Errorf("%w: request %s is %s, only exhausted_manual requests can be adjudicated", ErrInvalidTransition, requestID, approvalStateName(req.State))
	}
	action := "manual_reject"
	newState := ApprovalRejected
	if approve {
		action = "manual_approve"
		newState = ApprovalApproved
	}
	req.Decisions = append(req.Decisions, Decision{ApproverID: adjudicatorID, Action: action, At: now})
	req.State = newState
	req.CurrentIndex = len(req.Chain)
	req.Traces = append(req.Traces, TraceEntry{
		Kind: TraceAdjudicate, ApproverID: adjudicatorID, At: now, State: newState,
		Reason: fmt.Sprintf("manual fallback adjudication: %s", action),
	})
	return o.viewLocked(req), nil
}

// InvalidateApprover 登记审批人失效（离职/停用），并对所有在途单据的
// 各自快照施加影响：只在该单快照内向后找可用者，不跨出快照、不补新人。
// 返回本次调用新命中失效节点的在途单据数（同一单据多节点只计一次）。
func (o *OrgManagementChainSnapshot) InvalidateApprover(employeeID string, now int64) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	if employeeID == "" {
		return 0, fmt.Errorf("%w: employeeID is required", ErrInvalidArgument)
	}
	if _, exists := o.invalidAt[employeeID]; !exists {
		o.invalidAt[employeeID] = now
	}

	affected := 0
	for _, req := range o.requests {
		if req.State != ApprovalSubmitted && req.State != ApprovalInProgress {
			continue // 终态单据（含已撤回/已兜底）不再降级
		}
		touched := false
		for i := range req.Chain {
			node := &req.Chain[i]
			if node.EmployeeID != employeeID || node.State == NodeInvalid {
				continue
			}
			node.State = NodeInvalid
			req.Traces = append(req.Traces, TraceEntry{
				Kind: TraceNodeInvalid, Level: node.Level, ApproverID: employeeID,
				At: now, InvalidatedAt: o.invalidAt[employeeID],
				Reason: fmt.Sprintf("approver %s (chain level %d) invalidated; node stays at its frozen position", employeeID, node.Level),
			})
			touched = true
		}
		if !touched {
			continue
		}
		affected++
		// 仅当失效者正持有当前轮次时立即降级；未来节点只标记，
		// 等审批推进到该位置时再按快照顺序跳过并留痕。
		if req.CurrentIndex < len(req.Chain) && req.Chain[req.CurrentIndex].EmployeeID == employeeID {
			o.settleCurrentLocked(req, now)
		}
	}
	return affected, nil
}

// Chain 返回单据冻结链的副本。
func (o *OrgManagementChainSnapshot) Chain(requestID string) ([]ChainNode, error) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	req, err := o.mustRequestLocked(requestID)
	if err != nil {
		return nil, err
	}
	return append([]ChainNode(nil), req.Chain...), nil
}

// Request 返回单据只读视图。
func (o *OrgManagementChainSnapshot) Request(requestID string) (ApprovalView, error) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	req, err := o.mustRequestLocked(requestID)
	if err != nil {
		return ApprovalView{}, err
	}
	return o.viewLocked(req), nil
}

// InFlight 返回某提交人尚未终态的单据视图（含待人工裁决），按 RequestID 排序。
func (o *OrgManagementChainSnapshot) InFlight(requesterID string) []ApprovalView {
	o.mu.RLock()
	defer o.mu.RUnlock()
	var views []ApprovalView
	for _, req := range o.requests {
		if req.RequesterID != requesterID {
			continue
		}
		if req.State == ApprovalSubmitted || req.State == ApprovalInProgress || req.State == ApprovalExhausted {
			views = append(views, o.viewLocked(req))
		}
	}
	sort.Slice(views, func(i, j int) bool { return views[i].RequestID < views[j].RequestID })
	return views
}

// ListRequests 返回全部单据视图（审计/补跑用），按提交时刻与 ID 排序。
func (o *OrgManagementChainSnapshot) ListRequests() []ApprovalView {
	o.mu.RLock()
	defer o.mu.RUnlock()
	views := make([]ApprovalView, 0, len(o.requests))
	for _, req := range o.requests {
		views = append(views, o.viewLocked(req))
	}
	sort.Slice(views, func(i, j int) bool {
		if views[i].SubmittedAt != views[j].SubmittedAt {
			return views[i].SubmittedAt < views[j].SubmittedAt
		}
		return views[i].RequestID < views[j].RequestID
	})
	return views
}

// Snapshot 序列化全部状态：管理边、生效映射、失效登记、单据链快照/当前位置/
// 决策/痕迹/兜底策略与休假登记，供恢复后按冻结链继续审批。
func (o *OrgManagementChainSnapshot) Snapshot() ([]byte, error) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	payload := snapshotPayload{
		Version:             1,
		EdgeSeq:             o.edgeSeq,
		Edges:               make([]*ManagementEdge, 0, len(o.edges)),
		EffectiveByEmployee: make(map[string]string, len(o.effectiveByEmployee)),
		InvalidAt:           make(map[string]int64, len(o.invalidAt)),
		Requests:            make([]*requestRecord, 0, len(o.requests)),
		Vacations:           make(map[string][]VacationPeriod, len(o.vacations)),
	}
	for _, edge := range o.edges {
		edgeCopy := *edge
		payload.Edges = append(payload.Edges, &edgeCopy)
	}
	for employee, edgeID := range o.effectiveByEmployee {
		payload.EffectiveByEmployee[employee] = edgeID
	}
	for employee, at := range o.invalidAt {
		payload.InvalidAt[employee] = at
	}
	for _, req := range o.requests {
		reqCopy := *req
		payload.Requests = append(payload.Requests, &reqCopy)
	}
	for employee, periods := range o.vacations {
		payload.Vacations[employee] = append([]VacationPeriod(nil), periods...)
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("snapshot marshal: %w", err)
	}
	return data, nil
}

// Restore 从 Snapshot 数据恢复一个新的（或既有）管理器状态。
func (o *OrgManagementChainSnapshot) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("snapshot unmarshal: %w", err)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	o.edgeSeq = payload.EdgeSeq
	o.edges = make(map[string]*ManagementEdge, len(payload.Edges))
	for _, edge := range payload.Edges {
		if edge == nil {
			continue
		}
		edgeCopy := *edge
		o.edges[edgeCopy.EdgeID] = &edgeCopy
	}
	o.effectiveByEmployee = make(map[string]string, len(payload.EffectiveByEmployee))
	for employee, edgeID := range payload.EffectiveByEmployee {
		o.effectiveByEmployee[employee] = edgeID
	}
	o.invalidAt = make(map[string]int64, len(payload.InvalidAt))
	for employee, at := range payload.InvalidAt {
		o.invalidAt[employee] = at
	}
	o.requests = make(map[string]*requestRecord, len(payload.Requests))
	for _, req := range payload.Requests {
		if req == nil {
			continue
		}
		o.requests[req.RequestID] = req
	}
	o.vacations = make(map[string][]VacationPeriod, len(payload.Vacations))
	for employee, periods := range payload.Vacations {
		o.vacations[employee] = append([]VacationPeriod(nil), periods...)
	}
	return nil
}

type snapshotPayload struct {
	Version             int                         `json:"version"`
	EdgeSeq             int64                       `json:"edge_seq"`
	Edges               []*ManagementEdge           `json:"edges"`
	EffectiveByEmployee map[string]string           `json:"effective_by_employee"`
	InvalidAt           map[string]int64            `json:"invalid_at"`
	Requests            []*requestRecord            `json:"requests"`
	Vacations           map[string][]VacationPeriod `json:"vacations"`
}

func (o *OrgManagementChainSnapshot) mustRequestLocked(requestID string) (*requestRecord, error) {
	req, ok := o.requests[requestID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrRequestNotFound, requestID)
	}
	return req, nil
}

func (o *OrgManagementChainSnapshot) viewLocked(req *requestRecord) ApprovalView {
	currentApprover := ""
	if req.CurrentIndex >= 0 && req.CurrentIndex < len(req.Chain) {
		currentApprover = req.Chain[req.CurrentIndex].EmployeeID
	}
	return ApprovalView{
		RequestID:        req.RequestID,
		RequesterID:      req.RequesterID,
		Amount:           req.Amount,
		State:            req.State,
		CurrentApprover:  currentApprover,
		Chain:            append([]ChainNode(nil), req.Chain...),
		Decisions:        append([]Decision(nil), req.Decisions...),
		Fallback:         req.Fallback,
		Reason:           req.Reason,
		SubmittedAt:      req.SubmittedAt,
		Traces:           append([]TraceEntry(nil), req.Traces...),
		FallbackAt:       req.FallbackAt,
		WithdrawnAt:      req.WithdrawnAt,
		ExhaustionReason: req.ExhaustionReason,
	}
}

// crossInvalidLocked 从 start 起沿快照顺序跨过连续失效节点，每个被跳过的节点
// 都追加一条 degrade_skip 痕迹；返回第一个可用节点下标（全部失效时为 len(chain)）。
func (o *OrgManagementChainSnapshot) crossInvalidLocked(req *requestRecord, start int, now int64, fromApprover string) int {
	idx := start
	var crossed []ChainNode
	for idx < len(req.Chain) && req.Chain[idx].State == NodeInvalid {
		crossed = append(crossed, req.Chain[idx])
		idx++
	}
	toApprover := ""
	if idx < len(req.Chain) {
		toApprover = req.Chain[idx].EmployeeID
	}
	for _, node := range crossed {
		invalidatedAt := o.invalidAt[node.EmployeeID]
		detail := fmt.Sprintf("snapshot-only degradation: level-%d approver %s invalidated at %s", node.Level, node.EmployeeID, formatAuditTime(invalidatedAt))
		if toApprover != "" {
			detail += fmt.Sprintf("; skip and degrade to frozen next node %s", toApprover)
		} else {
			detail += "; no available node remains inside the frozen snapshot"
		}
		req.Traces = append(req.Traces, TraceEntry{
			Kind:          TraceDegradeSkip,
			Level:         node.Level,
			ApproverID:    node.EmployeeID,
			At:            now,
			InvalidatedAt: invalidatedAt,
			FromApprover:  fromApprover,
			ToApprover:    toApprover,
			Reason:        detail,
		})
	}
	return idx
}

// settleCurrentLocked 在当前节点已失效（或提交时首位即失效）后，
// 仅沿本单快照向后降级；快照内无可用节点时触发单据兜底策略。
func (o *OrgManagementChainSnapshot) settleCurrentLocked(req *requestRecord, now int64) {
	if req.CurrentIndex < 0 || req.CurrentIndex >= len(req.Chain) {
		return
	}
	if req.Chain[req.CurrentIndex].State != NodeInvalid {
		return
	}
	fromApprover := req.Chain[req.CurrentIndex].EmployeeID
	req.CurrentIndex = o.crossInvalidLocked(req, req.CurrentIndex, now, fromApprover)
	if req.CurrentIndex >= len(req.Chain) {
		o.triggerFallbackLocked(req, now)
	}
}

// advanceAfterApprovalLocked 在当前节点审批通过后，按快照顺序推进到下一可用节点，
// 途中跳过的失效节点逐个留痕；剩余节点全失效则触发兜底。
func (o *OrgManagementChainSnapshot) advanceAfterApprovalLocked(req *requestRecord, now int64) {
	fromApprover := req.Chain[req.CurrentIndex].EmployeeID
	req.CurrentIndex = o.crossInvalidLocked(req, req.CurrentIndex+1, now, fromApprover)
	if req.CurrentIndex >= len(req.Chain) {
		o.triggerFallbackLocked(req, now)
	}
}

func (o *OrgManagementChainSnapshot) triggerFallbackLocked(req *requestRecord, now int64) {
	cause := o.exhaustionCauseLocked(req)
	req.FallbackAt = now
	req.ExhaustionReason = cause
	newState := ApprovalExhausted
	if req.Fallback == FallbackAutoReject {
		newState = ApprovalRejected
	}
	req.State = newState
	req.Reason = fmt.Sprintf(
		"chain exhaustion at %s with fallback policy=%s: %s",
		formatAuditTime(now), fallbackPolicyName(req.Fallback), cause,
	)
	req.Traces = append(req.Traces, TraceEntry{
		Kind:   TraceFallback,
		At:     now,
		Policy: req.Fallback,
		State:  newState,
		Reason: req.Reason,
	})
}

func (o *OrgManagementChainSnapshot) exhaustionCauseLocked(req *requestRecord) string {
	parts := make([]string, 0, len(req.Chain))
	invalidCount := 0
	for _, node := range req.Chain {
		if node.State == NodeInvalid {
			invalidCount++
		}
		parts = append(parts, fmt.Sprintf("L%d=%s[%s,invalidAt=%s]", node.Level, node.EmployeeID, nodeStateName(node.State), formatAuditTime(o.invalidAt[node.EmployeeID])))
	}
	return fmt.Sprintf("frozen snapshot has %d/%d invalid nodes (%s); degradation never leaves the snapshot", invalidCount, len(req.Chain), strings.Join(parts, ", "))
}

func approvalStateName(state ApprovalState) string {
	switch state {
	case ApprovalSubmitted:
		return "submitted"
	case ApprovalInProgress:
		return "in_progress"
	case ApprovalApproved:
		return "approved"
	case ApprovalRejected:
		return "rejected"
	case ApprovalWithdrawn:
		return "withdrawn"
	case ApprovalExhausted:
		return "exhausted_manual"
	default:
		return fmt.Sprintf("unknown(%d)", int(state))
	}
}

func fallbackPolicyName(policy FallbackPolicy) string {
	if policy == FallbackAutoReject {
		return "auto_reject"
	}
	return "manual_adjudication"
}

func nodeStateName(state NodeState) string {
	if state == NodeInvalid {
		return "invalid"
	}
	return "available"
}
