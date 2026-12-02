package task

import (
	"errors"
	"sync"
)

// 阻塞案按严重级别设定的处理窗口，单位秒。
const (
	SeverityOneWindowSeconds   int64 = 4 * 60 * 60
	SeverityTwoWindowSeconds   int64 = 8 * 60 * 60
	SeverityThreeWindowSeconds int64 = 24 * 60 * 60
	MaxSeverity                      = 3
	MaxEscalations                   = 2
)

var (
	ErrNotImplemented    = errors.New("project_impediment_case: not implemented")
	ErrInvalidArgument   = errors.New("project_impediment_case: invalid argument")
	ErrCaseNotFound      = errors.New("project_impediment_case: case not found")
	ErrInvalidTransition = errors.New("project_impediment_case: invalid state transition")
	ErrEvidenceRequired  = errors.New("project_impediment_case: verification evidence required")
)

// CaseState 描述阻塞案的生命周期状态。
type CaseState int

const (
	CaseRegistered CaseState = iota // 已登记
	CaseGraded                      // 已定级
	CaseInProgress                  // 处理中
	CaseResolved                    // 已解决
	CaseVerified                    // 已验证
	CaseClosed                      // 已关闭
)

// CaseView 是阻塞案的只读视图。
type CaseView struct {
	CaseID      string
	TaskID      string
	Reason      string
	Severity    int
	State       CaseState
	Deadline    int64
	Owner       string
	Evidence    string
	Escalations int
	OpenedAt    int64
}

// TaskBlockStatus 汇总任务当前的阻塞状态。
type TaskBlockStatus struct {
	TaskID              string
	Blocked             bool
	ActiveCases         int
	PendingVerification int
	VerifiedCases       int
	ClosedCases         int
	Reasons             []string
}

// Escalation 记录一次超时升级。
type Escalation struct {
	CaseID       string
	TaskID       string
	FromSeverity int
	ToSeverity   int
	NewDeadline  int64
	At           int64
}

// ProjectImpedimentCase 管理任务的阻塞案、升级时钟与解除验证。
type ProjectImpedimentCase struct {
	mu sync.RWMutex
}

func NewProjectImpedimentCase() *ProjectImpedimentCase {
	return &ProjectImpedimentCase{}
}

func (p *ProjectImpedimentCase) Register(taskID, reason string, severity int, now int64) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) Grade(caseID string, severity int, now int64) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) Claim(caseID, owner string, now int64) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) MarkResolved(caseID string, now int64) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) SubmitVerification(caseID, evidence string, now int64) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) Close(caseID string, now int64) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) Case(caseID string) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) ActiveCases(taskID string) []CaseView {
	return nil
}

func (p *ProjectImpedimentCase) TaskStatus(taskID string) (TaskBlockStatus, error) {
	return TaskBlockStatus{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) ScanDue(now int64) ([]Escalation, error) {
	return nil, ErrNotImplemented
}

func (p *ProjectImpedimentCase) Reopen(caseID, evidence string, now int64) (CaseView, error) {
	return CaseView{}, ErrNotImplemented
}

func (p *ProjectImpedimentCase) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (p *ProjectImpedimentCase) Restore(data []byte) error {
	return ErrNotImplemented
}
