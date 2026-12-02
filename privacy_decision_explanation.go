package task

import (
	"errors"
	"sync"
)

const (
	DecisionActive     = "active"
	DecisionFrozen     = "frozen"
	DecisionSuperseded = "superseded"
	DecisionMaintained = "maintained"

	RequestAccepted   = "accepted"
	RequestGenerating = "generating"
	RequestGenerated  = "generated"
	RequestDelivered  = "delivered"

	OutcomeMaintain = "maintain"
	OutcomeOverturn = "overturn"

	ReviewPending  = "pending"
	ReviewResolved = "resolved"
)

var (
	// ErrDecisionNotFound 表示决策记录不存在。
	ErrDecisionNotFound = errors.New("privacy decision not found")
	// ErrRequestNotFound 表示解释请求不存在。
	ErrRequestNotFound = errors.New("privacy explanation request not found")
	// ErrReviewNotFound 表示复核单不存在。
	ErrReviewNotFound = errors.New("privacy review not found")
	// ErrInvalidArgument 表示标识、主体或字段为空等入参问题。
	ErrInvalidArgument = errors.New("privacy invalid argument")
	// ErrDuplicateDecision 表示决策记录编号重复。
	ErrDuplicateDecision = errors.New("privacy decision exists")
	// ErrDuplicateRequest 表示解释请求编号重复。
	ErrDuplicateRequest = errors.New("privacy explanation request exists")
	// ErrDuplicateReview 表示复核单编号重复。
	ErrDuplicateReview = errors.New("privacy review exists")
	// ErrNotFrozen 表示决策记录尚未冻结，不能生成解释。
	ErrNotFrozen = errors.New("privacy decision not frozen")
	// ErrInvalidState 表示当前状态不允许该操作。
	ErrInvalidState = errors.New("privacy invalid state")
	// ErrNotLatest 表示只能复核决策链上的最新记录。
	ErrNotLatest = errors.New("privacy decision not latest")
	// ErrBadOutcome 表示复核结论不是维持或改判。
	ErrBadOutcome     = errors.New("privacy invalid review outcome")
	errNotImplemented = errors.New("privacy not implemented")
)

// DecisionRecord 是决策时冻结的判定记录。
type DecisionRecord struct {
	ID          string
	SubjectID   string
	RuleVersion string
	Input       map[string]string
	Hits        []string
	Frozen      bool
	Status      string
	Supersedes  string
}

// ExplanationRequest 是主体提出的一次解释请求。
type ExplanationRequest struct {
	ID         string
	DecisionID string
	Status     string
}

// ExplanationPackage 是按冻结记录重放生成的解释包。
type ExplanationPackage struct {
	ID           string
	RequestID    string
	DecisionID   string
	RuleVersion  string
	Hits         []string
	Fields       map[string]string
	MaskedFields []string
	Delivered    bool
}

// Review 是人工复核单。
type Review struct {
	ID            string
	DecisionID    string
	Reviewer      string
	Outcome       string
	NewDecisionID string
	Status        string
}

// PrivacyDecisionExplanation 维护决策记录、解释包与人工复核。
type PrivacyDecisionExplanation struct {
	mu           sync.Mutex
	decisions    map[string]*DecisionRecord
	order        []string
	requests     map[string]*ExplanationRequest
	requestSeq   []string
	packages     map[string]*ExplanationPackage
	packageSeq   []string
	reviews      map[string]*Review
	reviewSeq    []string
	supersededBy map[string]string
}

// NewPrivacyDecisionExplanation 创建决策解释管理器。
func NewPrivacyDecisionExplanation() *PrivacyDecisionExplanation {
	return &PrivacyDecisionExplanation{
		decisions:    make(map[string]*DecisionRecord),
		requests:     make(map[string]*ExplanationRequest),
		packages:     make(map[string]*ExplanationPackage),
		reviews:      make(map[string]*Review),
		supersededBy: make(map[string]string),
	}
}

// RegisterDecision 登记一条尚未冻结的决策记录。
func (e *PrivacyDecisionExplanation) RegisterDecision(decisionID, subjectID, ruleVersion string, input map[string]string, hits []string) error {
	return errNotImplemented
}

// FreezeDecision 冻结决策记录，冻结后规则版本与输入快照不可改变。
func (e *PrivacyDecisionExplanation) FreezeDecision(decisionID string) error {
	return errNotImplemented
}

// SetCurrentRuleVersion 把当前对外规则版本切换到新值。
func (e *PrivacyDecisionExplanation) SetCurrentRuleVersion(version string) error {
	return errNotImplemented
}

// AcceptExplanationRequest 受理主体针对某条决策记录的解释请求。
func (e *PrivacyDecisionExplanation) AcceptExplanationRequest(requestID, decisionID string) (*ExplanationRequest, error) {
	return nil, errNotImplemented
}

// GenerateExplanation 按冻结时的规则版本与输入快照生成解释包。
func (e *PrivacyDecisionExplanation) GenerateExplanation(requestID string) (*ExplanationPackage, error) {
	return nil, errNotImplemented
}

// DeliverExplanation 交付已经生成的解释包。
func (e *PrivacyDecisionExplanation) DeliverExplanation(requestID string) error {
	return errNotImplemented
}

// SubmitReview 为决策链上的最新记录提交人工复核单。
func (e *PrivacyDecisionExplanation) SubmitReview(reviewID, decisionID, reviewer string) (*Review, error) {
	return nil, errNotImplemented
}

// ResolveReview 给出维持或改判结论，改判时关联新的决策记录。
func (e *PrivacyDecisionExplanation) ResolveReview(reviewID, outcome, newDecisionID string) (*Review, error) {
	return nil, errNotImplemented
}

// DecisionChain 返回从原始记录到最终记录的有序链条。
func (e *PrivacyDecisionExplanation) DecisionChain(decisionID string) ([]string, error) {
	return nil, errNotImplemented
}

// ExplanationsFor 返回某条决策记录的全部解释包副本。
func (e *PrivacyDecisionExplanation) ExplanationsFor(decisionID string) ([]ExplanationPackage, error) {
	return nil, errNotImplemented
}

// Records 返回全部决策记录副本，按登记顺序排列。
func (e *PrivacyDecisionExplanation) Records() []DecisionRecord {
	return nil
}

// ExportLedger 按登记顺序导出决策、解释请求与复核台账。
func (e *PrivacyDecisionExplanation) ExportLedger() ([]string, error) {
	return nil, errNotImplemented
}
