package task

import (
	"errors"
	"sort"
	"strings"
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
	ErrBadOutcome = errors.New("privacy invalid review outcome")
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
	requestPkg   map[string]string
	currentRule  string
	packageSeqNo int
}

// NewPrivacyDecisionExplanation 创建决策解释管理器。
func NewPrivacyDecisionExplanation() *PrivacyDecisionExplanation {
	return &PrivacyDecisionExplanation{
		decisions:    make(map[string]*DecisionRecord),
		requests:     make(map[string]*ExplanationRequest),
		packages:     make(map[string]*ExplanationPackage),
		reviews:      make(map[string]*Review),
		supersededBy: make(map[string]string),
		requestPkg:   make(map[string]string),
	}
}

// RegisterDecision 登记一条尚未冻结的决策记录。
func (e *PrivacyDecisionExplanation) RegisterDecision(decisionID, subjectID, ruleVersion string, input map[string]string, hits []string) error {
	if isBlank(decisionID) || isBlank(subjectID) || isBlank(ruleVersion) {
		return ErrInvalidArgument
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if _, exists := e.decisions[decisionID]; exists {
		return ErrDuplicateDecision
	}

	e.decisions[decisionID] = &DecisionRecord{
		ID:          decisionID,
		SubjectID:   subjectID,
		RuleVersion: ruleVersion,
		Input:       cloneStringMap(input),
		Hits:        cloneStrings(hits),
		Status:      DecisionActive,
	}
	e.order = append(e.order, decisionID)
	return nil
}

// FreezeDecision 冻结决策记录，冻结后规则版本与输入快照不可改变。
func (e *PrivacyDecisionExplanation) FreezeDecision(decisionID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	rec, ok := e.decisions[decisionID]
	if !ok {
		return ErrDecisionNotFound
	}
	if rec.Frozen {
		return nil
	}

	rec.Frozen = true
	rec.Status = DecisionFrozen
	return nil
}

// SetCurrentRuleVersion 把当前对外规则版本切换到新值。
func (e *PrivacyDecisionExplanation) SetCurrentRuleVersion(version string) error {
	if isBlank(version) {
		return ErrInvalidArgument
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.currentRule = version
	return nil
}

// AcceptExplanationRequest 受理主体针对某条决策记录的解释请求。
func (e *PrivacyDecisionExplanation) AcceptExplanationRequest(requestID, decisionID string) (*ExplanationRequest, error) {
	if isBlank(requestID) || isBlank(decisionID) {
		return nil, ErrInvalidArgument
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if _, exists := e.requests[requestID]; exists {
		return nil, ErrDuplicateRequest
	}
	if _, ok := e.decisions[decisionID]; !ok {
		return nil, ErrDecisionNotFound
	}

	req := &ExplanationRequest{
		ID:         requestID,
		DecisionID: decisionID,
		Status:     RequestAccepted,
	}
	e.requests[requestID] = req
	e.requestSeq = append(e.requestSeq, requestID)

	if pkg := e.undeliveredPackage(decisionID); pkg != nil {
		req.Status = RequestGenerated
		e.requestPkg[requestID] = pkg.ID
	}

	return cloneRequest(req), nil
}

// GenerateExplanation 按冻结时的规则版本与输入快照生成解释包。
func (e *PrivacyDecisionExplanation) GenerateExplanation(requestID string) (*ExplanationPackage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	req, ok := e.requests[requestID]
	if !ok {
		return nil, ErrRequestNotFound
	}
	if req.Status != RequestAccepted {
		return nil, ErrInvalidState
	}

	rec, ok := e.decisions[req.DecisionID]
	if !ok {
		return nil, ErrDecisionNotFound
	}
	if !rec.Frozen {
		return nil, ErrNotFrozen
	}

	fields := make(map[string]string, len(rec.Input))
	masked := make([]string, 0)
	for key, value := range rec.Input {
		if strings.HasPrefix(key, "third_party.") {
			fields[key] = "***"
			masked = append(masked, key)
			continue
		}
		fields[key] = value
	}
	sort.Strings(masked)

	e.packageSeqNo++
	pkg := &ExplanationPackage{
		ID:           "P" + itoa(e.packageSeqNo),
		RequestID:    requestID,
		DecisionID:   req.DecisionID,
		RuleVersion:  rec.RuleVersion,
		Hits:         cloneStrings(rec.Hits),
		Fields:       fields,
		MaskedFields: masked,
	}
	e.packages[pkg.ID] = pkg
	e.packageSeq = append(e.packageSeq, pkg.ID)

	for _, id := range e.requestSeq {
		candidate := e.requests[id]
		if candidate.DecisionID != req.DecisionID || candidate.Status != RequestAccepted {
			continue
		}
		candidate.Status = RequestGenerated
		e.requestPkg[id] = pkg.ID
	}

	return clonePackage(pkg), nil
}

// DeliverExplanation 交付已经生成的解释包。
func (e *PrivacyDecisionExplanation) DeliverExplanation(requestID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	req, ok := e.requests[requestID]
	if !ok {
		return ErrRequestNotFound
	}
	if req.Status != RequestGenerated {
		return ErrInvalidState
	}

	pkgID, ok := e.requestPkg[requestID]
	if !ok {
		return ErrInvalidState
	}
	pkg, ok := e.packages[pkgID]
	if !ok || pkg.Delivered {
		return ErrInvalidState
	}

	pkg.Delivered = true
	for _, id := range e.requestSeq {
		candidate := e.requests[id]
		if e.requestPkg[id] != pkg.ID || candidate.Status != RequestGenerated {
			continue
		}
		candidate.Status = RequestDelivered
	}
	return nil
}

// SubmitReview 为决策链上的最新记录提交人工复核单。
func (e *PrivacyDecisionExplanation) SubmitReview(reviewID, decisionID, reviewer string) (*Review, error) {
	if isBlank(reviewID) || isBlank(decisionID) || isBlank(reviewer) {
		return nil, ErrInvalidArgument
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if _, exists := e.reviews[reviewID]; exists {
		return nil, ErrDuplicateReview
	}
	if _, ok := e.decisions[decisionID]; !ok {
		return nil, ErrDecisionNotFound
	}
	if !e.isLatest(decisionID) {
		return nil, ErrNotLatest
	}

	review := &Review{
		ID:         reviewID,
		DecisionID: decisionID,
		Reviewer:   reviewer,
		Status:     ReviewPending,
	}
	e.reviews[reviewID] = review
	e.reviewSeq = append(e.reviewSeq, reviewID)
	return cloneReview(review), nil
}

// ResolveReview 给出维持或改判结论，改判时关联新的决策记录。
func (e *PrivacyDecisionExplanation) ResolveReview(reviewID, outcome, newDecisionID string) (*Review, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	review, ok := e.reviews[reviewID]
	if !ok {
		return nil, ErrReviewNotFound
	}
	if review.Status != ReviewPending {
		return nil, ErrInvalidState
	}

	decision, ok := e.decisions[review.DecisionID]
	if !ok {
		return nil, ErrDecisionNotFound
	}
	if !e.isLatest(review.DecisionID) {
		return nil, ErrNotLatest
	}

	switch outcome {
	case OutcomeMaintain:
		review.Outcome = OutcomeMaintain
		review.NewDecisionID = ""
		review.Status = ReviewResolved
		decision.Status = DecisionMaintained
	case OutcomeOverturn:
		if isBlank(newDecisionID) || newDecisionID == review.DecisionID {
			return nil, ErrInvalidArgument
		}
		replacement, ok := e.decisions[newDecisionID]
		if !ok {
			return nil, ErrDecisionNotFound
		}
		if replacement.Supersedes != "" || e.supersededBy[newDecisionID] != "" {
			return nil, ErrInvalidState
		}

		decision.Frozen = true
		decision.Status = DecisionSuperseded
		e.supersededBy[decision.ID] = newDecisionID
		replacement.Supersedes = decision.ID
		if !replacement.Frozen {
			replacement.Status = DecisionActive
		}

		review.Outcome = OutcomeOverturn
		review.NewDecisionID = newDecisionID
		review.Status = ReviewResolved
	default:
		return nil, ErrBadOutcome
	}

	return cloneReview(review), nil
}

// DecisionChain 返回从原始记录到最终记录的有序链条。
func (e *PrivacyDecisionExplanation) DecisionChain(decisionID string) ([]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if _, ok := e.decisions[decisionID]; !ok {
		return nil, ErrDecisionNotFound
	}

	root := decisionID
	seen := make(map[string]bool)
	for {
		if seen[root] {
			return nil, ErrInvalidState
		}
		seen[root] = true
		predecessor := e.decisions[root].Supersedes
		if predecessor == "" {
			break
		}
		root = predecessor
	}

	chain := make([]string, 0, 2)
	visited := make(map[string]bool)
	for id := root; id != ""; id = e.supersededBy[id] {
		if visited[id] {
			return nil, ErrInvalidState
		}
		visited[id] = true
		chain = append(chain, id)
	}
	return chain, nil
}

// ExplanationsFor 返回某条决策记录的全部解释包副本。
func (e *PrivacyDecisionExplanation) ExplanationsFor(decisionID string) ([]ExplanationPackage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if _, ok := e.decisions[decisionID]; !ok {
		return nil, ErrDecisionNotFound
	}

	result := make([]ExplanationPackage, 0)
	for _, id := range e.packageSeq {
		pkg := e.packages[id]
		if pkg.DecisionID == decisionID {
			result = append(result, *clonePackage(pkg))
		}
	}
	return result, nil
}

// Records 返回全部决策记录副本，按登记顺序排列。
func (e *PrivacyDecisionExplanation) Records() []DecisionRecord {
	e.mu.Lock()
	defer e.mu.Unlock()

	result := make([]DecisionRecord, 0, len(e.order))
	for _, id := range e.order {
		rec := e.decisions[id]
		result = append(result, DecisionRecord{
			ID:          rec.ID,
			SubjectID:   rec.SubjectID,
			RuleVersion: rec.RuleVersion,
			Input:       cloneStringMap(rec.Input),
			Hits:        cloneStrings(rec.Hits),
			Frozen:      rec.Frozen,
			Status:      rec.Status,
			Supersedes:  rec.Supersedes,
		})
	}
	return result
}

// ExportLedger 按登记顺序导出决策、解释请求与复核台账。
func (e *PrivacyDecisionExplanation) ExportLedger() ([]string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	ledger := make([]string, 0, len(e.order)+len(e.requestSeq)+len(e.reviewSeq))
	for _, id := range e.order {
		rec := e.decisions[id]
		ledger = append(ledger, "decision:"+rec.ID+":"+rec.RuleVersion+":"+rec.Status)
	}
	for _, id := range e.requestSeq {
		req := e.requests[id]
		ledger = append(ledger, "request:"+req.ID+":"+req.DecisionID+":"+req.Status)
	}
	for _, id := range e.reviewSeq {
		review := e.reviews[id]
		ledger = append(ledger, "review:"+review.ID+":"+review.DecisionID+":"+review.Outcome)
	}
	return ledger, nil
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func cloneStringMap(input map[string]string) map[string]string {
	if input == nil {
		return nil
	}
	cloned := make(map[string]string, len(input))
	for key, value := range input {
		cloned[key] = value
	}
	return cloned
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string(nil), values...)
}

func cloneRequest(req *ExplanationRequest) *ExplanationRequest {
	cloned := *req
	return &cloned
}

func clonePackage(pkg *ExplanationPackage) *ExplanationPackage {
	cloned := *pkg
	cloned.Hits = cloneStrings(pkg.Hits)
	cloned.Fields = cloneStringMap(pkg.Fields)
	cloned.MaskedFields = cloneStrings(pkg.MaskedFields)
	return &cloned
}

func cloneReview(review *Review) *Review {
	cloned := *review
	return &cloned
}

func (e *PrivacyDecisionExplanation) undeliveredPackage(decisionID string) *ExplanationPackage {
	for _, id := range e.packageSeq {
		pkg := e.packages[id]
		if pkg.DecisionID == decisionID && !pkg.Delivered {
			return pkg
		}
	}
	return nil
}

func (e *PrivacyDecisionExplanation) isLatest(decisionID string) bool {
	_, superseded := e.supersededBy[decisionID]
	return !superseded
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 10)
	for value > 0 {
		digits = append(digits, byte('0'+value%10))
		value /= 10
	}
	for left, right := 0, len(digits)-1; left < right; left, right = left+1, right-1 {
		digits[left], digits[right] = digits[right], digits[left]
	}
	return string(digits)
}
