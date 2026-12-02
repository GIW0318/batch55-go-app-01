package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	// ErrRequestNotFound 表示展示请求不存在。
	ErrRequestNotFound = errors.New("recommend availability: request not found")
	// ErrRequestExists 表示展示请求标识重复。
	ErrRequestExists = errors.New("recommend availability: request already exists")
	// ErrSlotNotFound 表示槽位不存在。
	ErrSlotNotFound = errors.New("recommend availability: slot not found")
	// ErrSlotExists 表示槽位标识重复。
	ErrSlotExists = errors.New("recommend availability: slot already exists")
	// ErrCandidateExists 表示同组候选重复登记。
	ErrCandidateExists = errors.New("recommend availability: candidate already registered")
	// ErrSlotNotUnavailable 表示槽位当前不需要替换。
	ErrSlotNotUnavailable = errors.New("recommend availability: slot is not unavailable")
	// ErrAlreadySubstituted 表示该槽位已经替换过一次。
	ErrAlreadySubstituted = errors.New("recommend availability: slot already substituted once")
	// ErrPublishIncomplete 表示仍有槽位未完成复核。
	ErrPublishIncomplete = errors.New("recommend availability: slots still under review")
	// ErrInvalidLimit 表示类目上限不是正数。
	ErrInvalidLimit = errors.New("recommend availability: invalid category limit")
)

// SlotStatus 描述一个展示槽位的复核状态。
type SlotStatus string

const (
	SlotSelected    SlotStatus = "selected"
	SlotReviewing   SlotStatus = "reviewing"
	SlotAvailable   SlotStatus = "available"
	SlotUnavailable SlotStatus = "unavailable"
	SlotSubstituted SlotStatus = "substituted"
	SlotPlaceholder SlotStatus = "placeholder"
)

// Candidate 是同组内的一个候选对象。
type Candidate struct {
	ObjectID string
	GroupID  string
	Category string
}

// Slot 是一个展示位。
type Slot struct {
	SlotID            string
	GroupID           string
	Category          string
	ObjectID          string
	Status            SlotStatus
	SubstitutionCount int
	PlaceholderReason string
}

// AvailabilityResult 是单个槽位的可用性复核结果。
type AvailabilityResult struct {
	SlotID    string
	ObjectID  string
	Available bool
	Status    SlotStatus
}

// SubstitutionOutcome 是一次同组替补的结论。
type SubstitutionOutcome struct {
	SlotID           string
	Status           SlotStatus
	OriginalObject   string
	SubstituteObject string
	Reason           string
	SnapshotVersion  int
}

// SubstitutionRecord 是留给审计的替换记录。
type SubstitutionRecord struct {
	SlotID           string
	OriginalObject   string
	SubstituteObject string
	Reason           string
	SnapshotVersion  int
}

// RevalidationReport 是替换后的跨槽去重与类目上限复核结果。
type RevalidationReport struct {
	RequestID       string
	SnapshotVersion int
	Passed          []string
	Demoted         []string
	Reasons         map[string]string
}

// PublishedItem 是最终发布清单中的一项。
type PublishedItem struct {
	SlotID      string
	ObjectID    string
	Category    string
	Placeholder bool
	Reason      string
}

// PublishedList 是发布结果。
type PublishedList struct {
	RequestID       string
	SnapshotVersion int
	Items           []PublishedItem
	ExposureBudget  int
}

// SlotResult 是槽位的当前结果。
type SlotResult struct {
	SlotID            string
	ObjectID          string
	Category          string
	Status            SlotStatus
	SubstitutionCount int
	PlaceholderReason string
}

// RecommendAvailabilitySubstitution 负责发布前的可用性复核与一次性替补。
type RecommendAvailabilitySubstitution struct {
}

// NewRecommendAvailabilitySubstitution 创建推荐展示复核服务。
func NewRecommendAvailabilitySubstitution() *RecommendAvailabilitySubstitution {
	return &RecommendAvailabilitySubstitution{}
}

// CreateRequest 创建一次展示请求并固定快照版本。
func (r *RecommendAvailabilitySubstitution) CreateRequest(requestID string) (int, error) {
	return 0, errNotImplemented
}

// AddSlot 登记槽位、分组与已选对象。
func (r *RecommendAvailabilitySubstitution) AddSlot(requestID, slotID, groupID, category, objectID string) error {
	return errNotImplemented
}

// AddCandidate 按登记顺序向分组追加候选。
func (r *RecommendAvailabilitySubstitution) AddCandidate(requestID, groupID, objectID, category string) error {
	return errNotImplemented
}

// Candidates 返回分组内按登记顺序排列的候选。
func (r *RecommendAvailabilitySubstitution) Candidates(requestID, groupID string) []Candidate {
	return nil
}

// SetAvailability 在同一请求快照内写入对象可用性。
func (r *RecommendAvailabilitySubstitution) SetAvailability(requestID, objectID string, available bool) error {
	return errNotImplemented
}

// CheckAvailability 按快照逐项复核槽位。
func (r *RecommendAvailabilitySubstitution) CheckAvailability(requestID string) ([]AvailabilityResult, error) {
	return nil, errNotImplemented
}

// SubstituteOnce 在同组内做至多一次替补。
func (r *RecommendAvailabilitySubstitution) SubstituteOnce(requestID, slotID string) (SubstitutionOutcome, error) {
	return SubstitutionOutcome{}, errNotImplemented
}

// Revalidate 重跑跨槽去重与类目上限校验。
func (r *RecommendAvailabilitySubstitution) Revalidate(requestID string, categoryLimits map[string]int) (RevalidationReport, error) {
	return RevalidationReport{}, errNotImplemented
}

// Placeholder 把槽位标记为占位并记录原因。
func (r *RecommendAvailabilitySubstitution) Placeholder(requestID, slotID, reason string) error {
	return errNotImplemented
}

// Publish 发布复核完成的最终清单。
func (r *RecommendAvailabilitySubstitution) Publish(requestID string) (PublishedList, error) {
	return PublishedList{}, errNotImplemented
}

// RecordSubstitution 返回审计用替换记录。
func (r *RecommendAvailabilitySubstitution) RecordSubstitution(requestID string) []SubstitutionRecord {
	return nil
}

// SnapshotAvailability 返回请求快照中的对象可用性映射。
func (r *RecommendAvailabilitySubstitution) SnapshotAvailability(requestID string) map[string]bool {
	return nil
}

// Results 返回全部槽位的当前结果。
func (r *RecommendAvailabilitySubstitution) Results(requestID string) []SlotResult {
	return nil
}
