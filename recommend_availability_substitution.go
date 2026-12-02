package task

import (
	"errors"
	"fmt"
	"sync"
)

var (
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
	// ErrInvalidArgument 表示登记入参为空或非法。
	ErrInvalidArgument = errors.New("recommend availability: invalid argument")
	// ErrLimitExceeded 表示单请求槽位数或同组候选数超过上限。
	ErrLimitExceeded = errors.New("recommend availability: registration limit exceeded")
)

const (
	// snapshotVersionInitial 是创建展示请求时固定下来的快照版本号。
	snapshotVersionInitial = 1

	// MaxSlotsPerRequest 限制单个展示请求允许登记的槽位数量。
	MaxSlotsPerRequest = 256
	// MaxCandidatesPerGroup 限制单个分组允许登记的候选数量。
	MaxCandidatesPerGroup = 64
)

// 占位与替换原因码在复核、替换、重校验、发布之间保持一致，便于审计与客服反查。
const (
	// ReasonOriginalUnavailable 替换原因：原选中对象在复核快照中不可售。
	ReasonOriginalUnavailable = "original_unavailable"
	// ReasonNoNextCandidate 占位原因：同组登记顺序中没有下一个候选。
	ReasonNoNextCandidate = "no_next_candidate"
	// ReasonCandidateUnavailable 占位原因：唯一的下一个候选在本次快照中也不可售。
	ReasonCandidateUnavailable = "candidate_unavailable"
	// ReasonDuplicateObject 占位/降级原因：对象已在其他槽位展示。
	ReasonDuplicateObject = "duplicate_object"
	// ReasonCategoryLimit 占位/降级原因：类目展示数量超过上限。
	ReasonCategoryLimit = "category_limit"
	// ReasonManualHold 人工占位且未给出原因时使用的默认原因。
	ReasonManualHold = "manual_hold"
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

// Candidate 是同组内的一个候选对象，顺序即登记顺序。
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

// SlotResult 是槽位的当前结果快照。
type SlotResult struct {
	SlotID            string
	ObjectID          string
	Category          string
	Status            SlotStatus
	SubstitutionCount int
	PlaceholderReason string
}

// ObjectSnapshot 是对象在请求快照中的价格与库存切片，与快照版本绑定。
// 替补生效后槽位读取的是替补对象自己的快照，不沿用原对象。
type ObjectSnapshot struct {
	ObjectID        string
	Price           int64
	Stock           int
	SnapshotVersion int
}

// groupState 保存一个分组内按登记顺序排列的候选。
type groupState struct {
	category   string
	candidates []Candidate
}

// requestState 是单个展示请求的完整状态。
// 同一个请求的所有操作都在 mu 下串行，保证发布读到的清单是完整一致的快照。
type requestState struct {
	id              string
	snapshotVersion int
	mu              sync.Mutex
	slots           []*Slot
	slotIndex       map[string]*Slot
	groups          map[string]*groupState
	availability    map[string]bool
	objectSnapshots map[string]ObjectSnapshot
	records         []SubstitutionRecord
}

// RecommendAvailabilitySubstitution 负责发布前的可用性复核与一次性替补。
type RecommendAvailabilitySubstitution struct {
	mu                  sync.Mutex
	requests            map[string]*requestState
	nextSnapshotVersion int
}

// NewRecommendAvailabilitySubstitution 创建推荐展示复核服务。
func NewRecommendAvailabilitySubstitution() *RecommendAvailabilitySubstitution {
	return &RecommendAvailabilitySubstitution{
		requests:            make(map[string]*requestState),
		nextSnapshotVersion: snapshotVersionInitial,
	}
}

// getRequest 按标识取请求状态。注册表锁只保护 map 查找；
// 请求内部的串行化由 requestState.mu 负责。
func (r *RecommendAvailabilitySubstitution) getRequest(requestID string) (*requestState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	req := r.requests[requestID]
	if req == nil {
		return nil, ErrRequestNotFound
	}
	return req, nil
}

func validateRegistrationIDs(requestID, slotID, groupID, category, objectID string) error {
	if requestID == "" || slotID == "" || groupID == "" || category == "" || objectID == "" {
		return fmt.Errorf("%w: request, slot, group, category and object id must be non-empty", ErrInvalidArgument)
	}
	return nil
}

func ensureGroupLocked(req *requestState, groupID, category string) *groupState {
	group := req.groups[groupID]
	if group == nil {
		group = &groupState{category: category, candidates: make([]Candidate, 0)}
		req.groups[groupID] = group
	} else if group.category == "" {
		group.category = category
	}
	return group
}

// ensureAvailabilityLocked 让已登记对象在快照中有默认值：未显式写入时视为可售。
func ensureAvailabilityLocked(req *requestState, objectID string) {
	if _, ok := req.availability[objectID]; !ok {
		req.availability[objectID] = true
	}
}

func ensureObjectSnapshotLocked(req *requestState, objectID string) {
	if _, ok := req.objectSnapshots[objectID]; !ok {
		req.objectSnapshots[objectID] = ObjectSnapshot{
			ObjectID:        objectID,
			SnapshotVersion: req.snapshotVersion,
		}
	}
}

func markPlaceholderLocked(slot *Slot, reason string) {
	if reason == "" {
		reason = ReasonManualHold
	}
	slot.Status = SlotPlaceholder
	slot.PlaceholderReason = reason
}

// nextCandidateLocked 返回同组登记顺序中、当前对象之后的第一个候选。
// 调用方只被授权使用这一个“下一个候选”；它失败后不得继续查看第三个候选。
func nextCandidateLocked(group *groupState, currentObjectID string) (Candidate, bool) {
	if group == nil || len(group.candidates) == 0 {
		return Candidate{}, false
	}
	start := 0
	for index, candidate := range group.candidates {
		if candidate.ObjectID == currentObjectID {
			start = index + 1
			break
		}
	}
	if start >= len(group.candidates) {
		return Candidate{}, false
	}
	return group.candidates[start], true
}

// objectDisplayedByOtherSlotLocked 判断对象是否仍被其他非占位槽位展示。
// 占位项不是曝光，因此不参与跨槽去重占用。
func (r *RecommendAvailabilitySubstitution) objectDisplayedByOtherSlotLocked(req *requestState, objectID, currentSlotID string) bool {
	for _, other := range req.slots {
		if other.SlotID == currentSlotID || other.Status == SlotPlaceholder {
			continue
		}
		if other.ObjectID == objectID {
			return true
		}
	}
	return false
}

// CreateRequest 创建一次展示请求并固定快照版本。
func (r *RecommendAvailabilitySubstitution) CreateRequest(requestID string) (int, error) {
	if requestID == "" {
		return 0, fmt.Errorf("%w: request id is empty", ErrInvalidArgument)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.requests[requestID]; exists {
		return 0, ErrRequestExists
	}
	version := r.nextSnapshotVersion
	r.nextSnapshotVersion++
	req := &requestState{
		id:              requestID,
		snapshotVersion: version,
		slotIndex:       make(map[string]*Slot),
		groups:          make(map[string]*groupState),
		availability:    make(map[string]bool),
		objectSnapshots: make(map[string]ObjectSnapshot),
		records:         make([]SubstitutionRecord, 0),
	}
	r.requests[requestID] = req
	return req.snapshotVersion, nil
}

// AddSlot 登记槽位、分组与已选对象，槽位初始为 selected 态。
func (r *RecommendAvailabilitySubstitution) AddSlot(requestID, slotID, groupID, category, objectID string) error {
	if err := validateRegistrationIDs(requestID, slotID, groupID, category, objectID); err != nil {
		return err
	}
	req, err := r.getRequest(requestID)
	if err != nil {
		return err
	}
	req.mu.Lock()
	defer req.mu.Unlock()

	if _, exists := req.slotIndex[slotID]; exists {
		return ErrSlotExists
	}
	if len(req.slots) >= MaxSlotsPerRequest {
		return fmt.Errorf("%w: request %s already has %d slots (max %d)",
			ErrLimitExceeded, requestID, len(req.slots), MaxSlotsPerRequest)
	}

	slot := &Slot{
		SlotID:   slotID,
		GroupID:  groupID,
		Category: category,
		ObjectID: objectID,
		Status:   SlotSelected,
	}
	req.slots = append(req.slots, slot)
	req.slotIndex[slotID] = slot
	ensureGroupLocked(req, groupID, category)
	ensureAvailabilityLocked(req, objectID)
	ensureObjectSnapshotLocked(req, objectID)
	return nil
}

// AddCandidate 按登记顺序向分组追加候选。
func (r *RecommendAvailabilitySubstitution) AddCandidate(requestID, groupID, objectID, category string) error {
	if requestID == "" || groupID == "" || objectID == "" || category == "" {
		return fmt.Errorf("%w: request, group, candidate object and category must be non-empty", ErrInvalidArgument)
	}
	req, err := r.getRequest(requestID)
	if err != nil {
		return err
	}
	req.mu.Lock()
	defer req.mu.Unlock()

	group := ensureGroupLocked(req, groupID, category)
	if len(group.candidates) >= MaxCandidatesPerGroup {
		return fmt.Errorf("%w: group %s already has %d candidates (max %d)",
			ErrLimitExceeded, groupID, len(group.candidates), MaxCandidatesPerGroup)
	}
	for _, candidate := range group.candidates {
		if candidate.ObjectID == objectID {
			return ErrCandidateExists
		}
	}
	group.candidates = append(group.candidates, Candidate{
		ObjectID: objectID,
		GroupID:  groupID,
		Category: category,
	})
	ensureAvailabilityLocked(req, objectID)
	ensureObjectSnapshotLocked(req, objectID)
	return nil
}

// Candidates 返回分组内按登记顺序排列的候选副本。
func (r *RecommendAvailabilitySubstitution) Candidates(requestID, groupID string) []Candidate {
	req, err := r.getRequest(requestID)
	if err != nil {
		return []Candidate{}
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	group := req.groups[groupID]
	if group == nil {
		return []Candidate{}
	}
	candidates := make([]Candidate, len(group.candidates))
	copy(candidates, group.candidates)
	return candidates
}

// SetAvailability 在同一请求快照内写入对象可用性。
func (r *RecommendAvailabilitySubstitution) SetAvailability(requestID, objectID string, available bool) error {
	if objectID == "" {
		return fmt.Errorf("%w: object id is empty", ErrInvalidArgument)
	}
	req, err := r.getRequest(requestID)
	if err != nil {
		return err
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	req.availability[objectID] = available
	ensureObjectSnapshotLocked(req, objectID)
	return nil
}

// SetObjectSnapshot 写入对象的价格与库存快照；快照版本固定为请求版本。
func (r *RecommendAvailabilitySubstitution) SetObjectSnapshot(requestID, objectID string, price int64, stock int) error {
	if objectID == "" {
		return fmt.Errorf("%w: object id is empty", ErrInvalidArgument)
	}
	if stock < 0 || price < 0 {
		return fmt.Errorf("%w: price and stock must be non-negative", ErrInvalidArgument)
	}
	req, err := r.getRequest(requestID)
	if err != nil {
		return err
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	req.objectSnapshots[objectID] = ObjectSnapshot{
		ObjectID:        objectID,
		Price:           price,
		Stock:           stock,
		SnapshotVersion: req.snapshotVersion,
	}
	ensureAvailabilityLocked(req, objectID)
	return nil
}

// ObjectSnapshot 返回对象绑定到请求快照版本的价格与库存。
func (r *RecommendAvailabilitySubstitution) ObjectSnapshot(requestID, objectID string) (ObjectSnapshot, bool) {
	req, err := r.getRequest(requestID)
	if err != nil {
		return ObjectSnapshot{}, false
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	snapshot, ok := req.objectSnapshots[objectID]
	return snapshot, ok
}

// CheckAvailability 按登记顺序逐项复核槽位当前对象的可用性。
// 复核结果只属于当前请求，不跨请求复用；已完成替换/占位的终态槽位不会被重复复核回滚。
func (r *RecommendAvailabilitySubstitution) CheckAvailability(requestID string) ([]AvailabilityResult, error) {
	req, err := r.getRequest(requestID)
	if err != nil {
		return nil, err
	}
	req.mu.Lock()
	defer req.mu.Unlock()

	results := make([]AvailabilityResult, 0, len(req.slots))
	for _, slot := range req.slots {
		available := req.availability[slot.ObjectID]
		result := AvailabilityResult{
			SlotID:    slot.SlotID,
			ObjectID:  slot.ObjectID,
			Available: available,
		}
		switch slot.Status {
		case SlotSubstituted, SlotPlaceholder:
			// 复核时刻之后已经落定的替换/占位结果保持不变（含复核后恢复可售也不回滚）。
			result.Status = slot.Status
		default:
			if available {
				slot.Status = SlotAvailable
			} else {
				slot.Status = SlotUnavailable
			}
			result.Status = slot.Status
		}
		results = append(results, result)
	}
	return results, nil
}

// SubstituteOnce 在同组内对不可用槽位做至多一次替补。
// 成功时切换槽位对象并追加一条与快照版本绑定的审计记录；
// 任何失败都把槽位收敛为带原因的占位，不再继续顺延候选。
func (r *RecommendAvailabilitySubstitution) SubstituteOnce(requestID, slotID string) (SubstitutionOutcome, error) {
	req, err := r.getRequest(requestID)
	if err != nil {
		return SubstitutionOutcome{}, err
	}
	req.mu.Lock()
	defer req.mu.Unlock()

	slot := req.slotIndex[slotID]
	if slot == nil {
		return SubstitutionOutcome{}, ErrSlotNotFound
	}
	if slot.SubstitutionCount > 0 {
		return SubstitutionOutcome{}, ErrAlreadySubstituted
	}
	if slot.Status != SlotUnavailable {
		return SubstitutionOutcome{}, ErrSlotNotUnavailable
	}

	version := req.snapshotVersion
	originalObject := slot.ObjectID
	outcome := SubstitutionOutcome{
		SlotID:          slotID,
		OriginalObject:  originalObject,
		SnapshotVersion: version,
	}

	group := req.groups[slot.GroupID]
	chosen, hasNext := nextCandidateLocked(group, originalObject)
	if !hasNext {
		markPlaceholderLocked(slot, ReasonNoNextCandidate)
		outcome.Status = SlotPlaceholder
		outcome.Reason = ReasonNoNextCandidate
		return outcome, nil
	}
	outcome.SubstituteObject = chosen.ObjectID

	// 唯一下一个候选在本次快照中也不可售：保留占位，不看第三个候选，也不写替换记录。
	if !req.availability[chosen.ObjectID] {
		markPlaceholderLocked(slot, ReasonCandidateUnavailable)
		outcome.Status = SlotPlaceholder
		outcome.Reason = ReasonCandidateUnavailable
		return outcome, nil
	}

	// 替补对象已在其他槽位展示：拒绝替换并转占位，不再尝试下一个候选。
	if r.objectDisplayedByOtherSlotLocked(req, chosen.ObjectID, slot.SlotID) {
		markPlaceholderLocked(slot, ReasonDuplicateObject)
		outcome.Status = SlotPlaceholder
		outcome.Reason = ReasonDuplicateObject
		return outcome, nil
	}

	// 合格替补：槽位切换到替补对象自身的快照（价格/库存按新对象读取），
	// 替换计数与审计记录在同一临界区内落定，对外发布不会看到半成品。
	ensureObjectSnapshotLocked(req, chosen.ObjectID)
	slot.ObjectID = chosen.ObjectID
	slot.Status = SlotSubstituted
	slot.SubstitutionCount = 1
	slot.PlaceholderReason = ""

	record := SubstitutionRecord{
		SlotID:           slot.SlotID,
		OriginalObject:   originalObject,
		SubstituteObject: chosen.ObjectID,
		Reason:           ReasonOriginalUnavailable,
		SnapshotVersion:  version,
	}
	req.records = append(req.records, record)

	outcome.Status = SlotSubstituted
	outcome.Reason = ReasonOriginalUnavailable
	return outcome, nil
}

// Revalidate 重跑跨槽去重与类目上限校验；任一不通过的槽位转为带原因占位。
func (r *RecommendAvailabilitySubstitution) Revalidate(requestID string, categoryLimits map[string]int) (RevalidationReport, error) {
	req, err := r.getRequest(requestID)
	if err != nil {
		return RevalidationReport{}, err
	}
	for category, limit := range categoryLimits {
		if limit <= 0 {
			return RevalidationReport{}, fmt.Errorf("%w: category %q limit %d", ErrInvalidLimit, category, limit)
		}
	}

	req.mu.Lock()
	defer req.mu.Unlock()

	report := RevalidationReport{
		RequestID:       requestID,
		SnapshotVersion: req.snapshotVersion,
		Passed:          make([]string, 0, len(req.slots)),
		Demoted:         make([]string, 0),
		Reasons:         make(map[string]string),
	}

	seenObjects := make(map[string]string)
	categoryCounts := make(map[string]int)
	for _, slot := range req.slots {
		if slot.Status == SlotPlaceholder {
			// 占位不曝光、不占用去重对象，也不参与类目计数。
			continue
		}

		if _, duplicated := seenObjects[slot.ObjectID]; duplicated {
			markPlaceholderLocked(slot, ReasonDuplicateObject)
			report.Demoted = append(report.Demoted, slot.SlotID)
			report.Reasons[slot.SlotID] = ReasonDuplicateObject
			continue
		}

		if limit, hasLimit := categoryLimits[slot.Category]; hasLimit && categoryCounts[slot.Category]+1 > limit {
			markPlaceholderLocked(slot, ReasonCategoryLimit)
			report.Demoted = append(report.Demoted, slot.SlotID)
			report.Reasons[slot.SlotID] = ReasonCategoryLimit
			continue
		}

		seenObjects[slot.ObjectID] = slot.SlotID
		categoryCounts[slot.Category]++
		report.Passed = append(report.Passed, slot.SlotID)
	}
	return report, nil
}

// Placeholder 把槽位标记为占位并记录原因（如人工冻结 manual_hold）。
func (r *RecommendAvailabilitySubstitution) Placeholder(requestID, slotID, reason string) error {
	req, err := r.getRequest(requestID)
	if err != nil {
		return err
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	slot := req.slotIndex[slotID]
	if slot == nil {
		return ErrSlotNotFound
	}
	markPlaceholderLocked(slot, reason)
	return nil
}

// Publish 发布复核完成的完整清单；仍有 selected/reviewing 槽位时拒绝发布。
// 占位项保留在清单中供客服解释，但不计入曝光预算。
func (r *RecommendAvailabilitySubstitution) Publish(requestID string) (PublishedList, error) {
	req, err := r.getRequest(requestID)
	if err != nil {
		return PublishedList{}, err
	}
	req.mu.Lock()
	defer req.mu.Unlock()

	for _, slot := range req.slots {
		if slot.Status == SlotSelected || slot.Status == SlotReviewing {
			return PublishedList{}, ErrPublishIncomplete
		}
	}

	items := make([]PublishedItem, 0, len(req.slots))
	exposureBudget := 0
	for _, slot := range req.slots {
		item := PublishedItem{
			SlotID:   slot.SlotID,
			ObjectID: slot.ObjectID,
			Category: slot.Category,
		}
		if slot.Status == SlotPlaceholder {
			item.Placeholder = true
			item.Reason = slot.PlaceholderReason
		} else {
			exposureBudget++
		}
		items = append(items, item)
	}

	return PublishedList{
		RequestID:       requestID,
		SnapshotVersion: req.snapshotVersion,
		Items:           items,
		ExposureBudget:  exposureBudget,
	}, nil
}

// RecordSubstitution 返回审计用替换记录的副本，顺序与替换发生顺序一致。
func (r *RecommendAvailabilitySubstitution) RecordSubstitution(requestID string) []SubstitutionRecord {
	req, err := r.getRequest(requestID)
	if err != nil {
		return []SubstitutionRecord{}
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	records := make([]SubstitutionRecord, len(req.records))
	copy(records, req.records)
	return records
}

// SnapshotAvailability 返回请求快照中对象可用性映射的副本。
func (r *RecommendAvailabilitySubstitution) SnapshotAvailability(requestID string) map[string]bool {
	req, err := r.getRequest(requestID)
	if err != nil {
		return map[string]bool{}
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	snapshot := make(map[string]bool, len(req.availability))
	for objectID, available := range req.availability {
		snapshot[objectID] = available
	}
	return snapshot
}

// Results 返回全部槽位的当前结果副本，按槽位登记顺序排列。
func (r *RecommendAvailabilitySubstitution) Results(requestID string) []SlotResult {
	req, err := r.getRequest(requestID)
	if err != nil {
		return []SlotResult{}
	}
	req.mu.Lock()
	defer req.mu.Unlock()
	results := make([]SlotResult, 0, len(req.slots))
	for _, slot := range req.slots {
		results = append(results, SlotResult{
			SlotID:            slot.SlotID,
			ObjectID:          slot.ObjectID,
			Category:          slot.Category,
			Status:            slot.Status,
			SubstitutionCount: slot.SubstitutionCount,
			PlaceholderReason: slot.PlaceholderReason,
		})
	}
	return results
}
