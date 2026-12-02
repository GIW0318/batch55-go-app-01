package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
)

// 首曝归因账与分配预留的错误码。
var (
	ErrNotImplemented        = errors.New("not implemented")
	ErrAssignmentNotFound    = errors.New("assignment not found")
	ErrAssignmentNotReserved = errors.New("assignment not reserved")
	ErrAssignmentExists      = errors.New("assignment already exists")
	ErrVariantMismatch       = errors.New("variant mismatch")
	ErrExperimentEnded       = errors.New("experiment ended")
	ErrLockNotFound          = errors.New("exposure lock not found")
	ErrAssignmentLocked      = errors.New("assignment already locked")
)

// 分配状态。
const (
	AssignmentReserved  = "reserved"
	AssignmentLocked    = "locked"
	AssignmentReclaimed = "reclaimed"
	AssignmentExpired   = "expired"
)

// 曝光事件状态。
const (
	ExposureValid           = "valid"
	ExposureDuplicate       = "duplicate"
	ExposureVariantConflict = "variant_conflict"
	ExposureLate            = "late"
)

// 实验状态。
const (
	ExperimentRunning = "running"
	ExperimentEnded   = "ended"
)

// 时间换算常量：事件时间戳与到期时刻均以秒为单位。
const (
	secondsPerHour = int64(3600)
	secondsPerDay  = int64(24 * secondsPerHour)
)

// Assignment 是一条分配预留。
type Assignment struct {
	ID           string
	ExperimentID string
	UserID       string
	Variant      string
	ReservedAt   int64
	ExpiresAt    int64
	Status       string
}

// ExposureEvent 是一条曝光事件。
type ExposureEvent struct {
	ExperimentID string
	UserID       string
	Variant      string
	AssignmentID string
	ExposureID   string
	At           int64
}

// Lock 是唯一曝光锁。
type Lock struct {
	ExperimentID string
	UserID       string
	Variant      string
	ExposureID   string
	At           int64
}

// ExposureResult 是曝光记账结果。
type ExposureResult struct {
	Status    string
	Lock      Lock
	Duplicate bool
}

// ConflictRecord 是异变体曝光冲突记录。
type ConflictRecord struct {
	ExperimentID       string
	UserID             string
	FirstVariant       string
	ConflictingVariant string
	ExposureID         string
	At                 int64
}

// LateRecord 是迟到曝光记录。
type LateRecord struct {
	ExperimentID string
	UserID       string
	Variant      string
	ExposureID   string
	At           int64
}

// ReclaimResult 是未曝光预留回收结果。
type ReclaimResult struct {
	Reclaimed int
	Users     []string
}

// Attribution 是分析侧读取的归因解释。
type Attribution struct {
	ExperimentID string
	UserID       string
	Variant      string
	Locked       bool
	ExposureID   string
	Conflicts    []ConflictRecord
	Late         []LateRecord
}

// LedgerSnapshot 是首曝归因账快照。
type LedgerSnapshot struct {
	Assignments []Assignment
	Locks       []Lock
	Conflicts   []ConflictRecord
	Late        []LateRecord
}

// assignmentIDCounter 生成进程内唯一的分配标识。
var assignmentIDCounter atomic.Int64

// userExperimentKey 标识一个实验下的一个用户。
type userExperimentKey struct {
	experimentID string
	userID       string
}

// exposureEventKey 是曝光事件幂等键：实验、用户、曝光标识。
type exposureEventKey struct {
	experimentID string
	userID       string
	exposureID   string
}

// exposureOutcome 缓存一次曝光事件的首次裁决结果，用于幂等重放。
type exposureOutcome struct {
	result   ExposureResult
	conflict *ConflictRecord
	late     *LateRecord
}

// GrowthFirstExposureLedger 管理分配预留与首曝归因账。
//
// 所有裁决（预留、首锁写入、冲突记账、迟到记账、回收）都在同一把互斥锁的
// 临界区内完成，因此并发首曝只有一个调用能写入唯一锁。
type GrowthFirstExposureLedger struct {
	mu sync.Mutex

	reclaimDays     int
	lateWindowHours int

	// assignmentsByID 保留所有已签发的预留（含已回收记录），
	// 以便区分“分配标识不存在”与“分配已回收”。
	assignmentsByID map[string]*Assignment
	// currentAssignment 记录每个实验/用户对当前生效预留的标识。
	currentAssignment map[userExperimentKey]string

	// locks 每个实验/用户最多一把首曝锁。
	locks map[userExperimentKey]*Lock
	// lockOrder 记录首锁写入顺序，保证快照顺序稳定。
	lockOrder []userExperimentKey
	// analysisQueue 是进入分析队列的用户，按首次上锁顺序排列。
	analysisQueue map[string][]string

	// outcomes 按曝光幂等键缓存首次裁决。
	outcomes map[exposureEventKey]*exposureOutcome

	// conflicts 与 late 是只追加台账，按实验/用户分组。
	conflicts map[userExperimentKey][]ConflictRecord
	late      map[userExperimentKey][]LateRecord

	// experimentEnds 记录实验结束时刻；存在即表示实验已结束。
	experimentEnds map[string]int64
}

// NewGrowthFirstExposureLedger 创建首曝归因账。
// reclaimDays 为未曝光预留的回收天数（硬性约束为 7 天），
// lateWindowHours 为实验结束后的迟到窗口小时数（硬性约束为 24 小时）。
func NewGrowthFirstExposureLedger(reclaimDays, lateWindowHours int) *GrowthFirstExposureLedger {
	return &GrowthFirstExposureLedger{
		reclaimDays:       reclaimDays,
		lateWindowHours:   lateWindowHours,
		assignmentsByID:   make(map[string]*Assignment),
		currentAssignment: make(map[userExperimentKey]string),
		locks:             make(map[userExperimentKey]*Lock),
		analysisQueue:     make(map[string][]string),
		outcomes:          make(map[exposureEventKey]*exposureOutcome),
		conflicts:         make(map[userExperimentKey][]ConflictRecord),
		late:              make(map[userExperimentKey][]LateRecord),
		experimentEnds:    make(map[string]int64),
	}
}

func (g *GrowthFirstExposureLedger) reclaimWindowSeconds() int64 {
	return int64(g.reclaimDays) * secondsPerDay
}

func (g *GrowthFirstExposureLedger) lateWindowSeconds() int64 {
	return int64(g.lateWindowHours) * secondsPerHour
}

func newAssignmentID() string {
	return fmt.Sprintf("asg-%d", assignmentIDCounter.Add(1))
}

func eventKeyOf(event ExposureEvent) exposureEventKey {
	return exposureEventKey{
		experimentID: event.ExperimentID,
		userID:       event.UserID,
		exposureID:   event.ExposureID,
	}
}

func userKeyOf(experimentID, userID string) userExperimentKey {
	return userExperimentKey{experimentID: experimentID, userID: userID}
}

func validateExposureIdentity(event ExposureEvent) error {
	if event.ExperimentID == "" {
		return errors.New("exposure event requires a non-empty ExperimentID")
	}
	if event.UserID == "" {
		return errors.New("exposure event requires a non-empty UserID")
	}
	if event.ExposureID == "" {
		return errors.New("exposure event requires a non-empty ExposureID")
	}
	return nil
}

// ReserveAssignment 只写入分配预留，不进入分析队列。
// 同一实验/用户已有有效预留时返回原预留；重复预留按到期时刻裁决：
// 仍在到期时刻之前则返回原预留，已到回收期限则将旧预留置为回收并签发新预留。
func (g *GrowthFirstExposureLedger) ReserveAssignment(experimentID, userID, variant string, at int64) (Assignment, error) {
	if experimentID == "" {
		return Assignment{}, errors.New("ReserveAssignment: experimentID must not be empty")
	}
	if userID == "" {
		return Assignment{}, errors.New("ReserveAssignment: userID must not be empty")
	}
	if variant == "" {
		return Assignment{}, errors.New("ReserveAssignment: variant must not be empty")
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := userKeyOf(experimentID, userID)
	if currentID, exists := g.currentAssignment[key]; exists {
		current := g.assignmentsByID[currentID]
		if current != nil {
			switch current.Status {
			case AssignmentReserved:
				if at < current.ExpiresAt {
					return *current, nil
				}
				// 已到回收期限但尚未显式回收：先裁决回收，再允许重新预留。
				current.Status = AssignmentReclaimed
			case AssignmentLocked:
				// 已锁定分配始终是该实验/用户的唯一预留，返回原记录。
				return *current, nil
			case AssignmentReclaimed:
				// 旧预留已回收，落到下方签发新预留。
			default:
				// 过期等终态同样允许重新预留。
			}
		}
	}

	assignment := Assignment{
		ID:           newAssignmentID(),
		ExperimentID: experimentID,
		UserID:       userID,
		Variant:      variant,
		ReservedAt:   at,
		ExpiresAt:    at + g.reclaimWindowSeconds(),
		Status:       AssignmentReserved,
	}
	g.assignmentsByID[assignment.ID] = &assignment
	g.currentAssignment[key] = assignment.ID
	return assignment, nil
}

// RecordExposure 校验并记录一次曝光。
// 仅当分配标识存在、预留未回收且变体一致时才写入唯一首曝锁；
// 实验结束后的曝光只追加迟到台账；同一曝光事件按三元组幂等。
func (g *GrowthFirstExposureLedger) RecordExposure(event ExposureEvent) (ExposureResult, error) {
	if err := validateExposureIdentity(event); err != nil {
		return ExposureResult{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	return g.recordExposureLocked(event)
}

func (g *GrowthFirstExposureLedger) recordExposureLocked(event ExposureEvent) (ExposureResult, error) {
	eventKey := eventKeyOf(event)

	// 幂等：重复上报返回首次裁决对应的锁，并显式标记重复。
	if outcome, exists := g.outcomes[eventKey]; exists {
		return ExposureResult{
			Status:    ExposureDuplicate,
			Lock:      outcome.result.Lock,
			Duplicate: true,
		}, nil
	}

	// 实验结束（含结束窗口内外）后的曝光只记迟到台账，绝不回写分组。
	if endAt, ended := g.experimentEnds[event.ExperimentID]; ended && event.At >= endAt {
		record := g.appendLateLocked(event)
		result := ExposureResult{Status: ExposureLate}
		g.outcomes[eventKey] = &exposureOutcome{result: result, late: &record}
		return result, nil
	}

	assignment, err := g.resolveAssignmentLocked(event)
	if err != nil {
		return ExposureResult{}, err
	}

	key := userKeyOf(event.ExperimentID, event.UserID)
	if existing, locked := g.locks[key]; locked {
		// 首锁已固定：后续同变体曝光回传首锁，不改写、不重复入队。
		result := ExposureResult{Status: ExposureValid, Lock: *existing}
		g.outcomes[eventKey] = &exposureOutcome{result: result}
		return result, nil
	}

	return g.writeFirstLockLocked(event, assignment), nil
}

// LockFirstExposure 是首曝锁写入的对外原语，与 RecordExposure 共用同一裁决。
func (g *GrowthFirstExposureLedger) LockFirstExposure(event ExposureEvent) (Lock, error) {
	result, err := g.RecordExposure(event)
	if err != nil {
		return Lock{}, err
	}
	return result.Lock, nil
}

// resolveAssignmentLocked 按分配标识校验预留并返回副本。
// 三种失败分别对应三个哨兵错误，且拒绝时不写任何锁。
func (g *GrowthFirstExposureLedger) resolveAssignmentLocked(event ExposureEvent) (Assignment, error) {
	assignment, found := g.assignmentsByID[event.AssignmentID]
	if !found {
		return Assignment{}, ErrAssignmentNotFound
	}
	switch assignment.Status {
	case AssignmentReclaimed, AssignmentExpired:
		return Assignment{}, ErrAssignmentNotReserved
	case AssignmentReserved, AssignmentLocked:
		// 可用于曝光校验。
	default:
		return Assignment{}, ErrAssignmentNotReserved
	}
	if assignment.Variant != event.Variant {
		return Assignment{}, ErrVariantMismatch
	}
	return *assignment, nil
}

// writeFirstLockLocked 在临界区内写入该实验/用户的唯一首曝锁并把用户加入分析队列。
func (g *GrowthFirstExposureLedger) writeFirstLockLocked(event ExposureEvent, assignment Assignment) ExposureResult {
	lock := Lock{
		ExperimentID: event.ExperimentID,
		UserID:       event.UserID,
		Variant:      event.Variant,
		ExposureID:   event.ExposureID,
		At:           event.At,
	}
	key := userKeyOf(event.ExperimentID, event.UserID)
	storedLock := lock
	g.locks[key] = &storedLock
	g.lockOrder = append(g.lockOrder, key)
	g.analysisQueue[event.ExperimentID] = append(g.analysisQueue[event.ExperimentID], event.UserID)

	if stored, ok := g.assignmentsByID[assignment.ID]; ok {
		stored.Status = AssignmentLocked
	}

	result := ExposureResult{Status: ExposureValid, Lock: lock}
	g.outcomes[eventKeyOf(event)] = &exposureOutcome{result: result}
	return result
}

// ReclaimUnexposed 回收指定实验中满回收天数且仍未曝光的预留。
// 只处理该实验；已锁定分配与其他实验均不受影响；回收用户按标识稳定排序。
func (g *GrowthFirstExposureLedger) ReclaimUnexposed(experimentID string, at int64) (ReclaimResult, error) {
	if experimentID == "" {
		return ReclaimResult{}, errors.New("ReclaimUnexposed: experimentID must not be empty")
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	window := g.reclaimWindowSeconds()
	users := make([]string, 0)
	for key, currentID := range g.currentAssignment {
		if key.experimentID != experimentID {
			continue
		}
		assignment := g.assignmentsByID[currentID]
		if assignment == nil || assignment.Status != AssignmentReserved {
			continue
		}
		if at-assignment.ReservedAt >= window {
			assignment.Status = AssignmentReclaimed
			users = append(users, key.userID)
		}
	}
	sort.Strings(users)

	return ReclaimResult{Reclaimed: len(users), Users: users}, nil
}

// RecordConflictExposure 记录同一用户在同一实验出现的第二个变体曝光。
// 冲突只追加台账，首锁与分析队列保持不变；同一冲突事件重复上报只记一次。
func (g *GrowthFirstExposureLedger) RecordConflictExposure(event ExposureEvent) (ConflictRecord, error) {
	if err := validateExposureIdentity(event); err != nil {
		return ConflictRecord{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	eventKey := eventKeyOf(event)
	if outcome, exists := g.outcomes[eventKey]; exists && outcome.conflict != nil {
		return *outcome.conflict, nil
	}

	key := userKeyOf(event.ExperimentID, event.UserID)
	firstLock, locked := g.locks[key]
	if !locked {
		return ConflictRecord{}, ErrLockNotFound
	}

	for _, existing := range g.conflicts[key] {
		if existing.ExposureID == event.ExposureID {
			return existing, nil
		}
	}

	record := g.appendConflictLocked(event, firstLock)
	g.outcomes[eventKey] = &exposureOutcome{
		result:   ExposureResult{Status: ExposureVariantConflict, Lock: *firstLock},
		conflict: &record,
	}
	return record, nil
}

// appendConflictLocked 在临界区内追加一条冲突记录。
func (g *GrowthFirstExposureLedger) appendConflictLocked(event ExposureEvent, firstLock *Lock) ConflictRecord {
	record := ConflictRecord{
		ExperimentID:       event.ExperimentID,
		UserID:             event.UserID,
		FirstVariant:       firstLock.Variant,
		ConflictingVariant: event.Variant,
		ExposureID:         event.ExposureID,
		At:                 event.At,
	}
	key := userKeyOf(event.ExperimentID, event.UserID)
	g.conflicts[key] = append(g.conflicts[key], record)
	return record
}

// MarkLateExposure 显式追加一条迟到曝光台账；重复事件按曝光标识幂等。
func (g *GrowthFirstExposureLedger) MarkLateExposure(event ExposureEvent) (LateRecord, error) {
	if err := validateExposureIdentity(event); err != nil {
		return LateRecord{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	eventKey := eventKeyOf(event)
	if outcome, exists := g.outcomes[eventKey]; exists && outcome.late != nil {
		return *outcome.late, nil
	}

	key := userKeyOf(event.ExperimentID, event.UserID)
	for _, existing := range g.late[key] {
		if existing.ExposureID == event.ExposureID {
			return existing, nil
		}
	}

	record := g.appendLateLocked(event)
	g.outcomes[eventKey] = &exposureOutcome{late: &record}
	return record, nil
}

// appendLateLocked 在临界区内追加一条迟到记录。
func (g *GrowthFirstExposureLedger) appendLateLocked(event ExposureEvent) LateRecord {
	record := LateRecord{
		ExperimentID: event.ExperimentID,
		UserID:       event.UserID,
		Variant:      event.Variant,
		ExposureID:   event.ExposureID,
		At:           event.At,
	}
	key := userKeyOf(event.ExperimentID, event.UserID)
	g.late[key] = append(g.late[key], record)
	return record
}

// SnapshotLedger 返回预留、首锁、冲突与迟到台账的完整深拷贝，
// 调用方修改返回值不会污染内部账。
func (g *GrowthFirstExposureLedger) SnapshotLedger() LedgerSnapshot {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := LedgerSnapshot{
		Assignments: make([]Assignment, 0, len(g.assignmentsByID)),
		Locks:       make([]Lock, 0, len(g.lockOrder)),
		Conflicts:   make([]ConflictRecord, 0),
		Late:        make([]LateRecord, 0),
	}

	for _, assignment := range g.assignmentsByID {
		snapshot.Assignments = append(snapshot.Assignments, *assignment)
	}
	sort.Slice(snapshot.Assignments, func(i, j int) bool {
		left, right := snapshot.Assignments[i], snapshot.Assignments[j]
		if left.ExperimentID != right.ExperimentID {
			return left.ExperimentID < right.ExperimentID
		}
		if left.UserID != right.UserID {
			return left.UserID < right.UserID
		}
		if left.ReservedAt != right.ReservedAt {
			return left.ReservedAt < right.ReservedAt
		}
		return left.ID < right.ID
	})

	for _, key := range g.lockOrder {
		if lock, exists := g.locks[key]; exists {
			snapshot.Locks = append(snapshot.Locks, *lock)
		}
	}

	conflictKeys := make([]userExperimentKey, 0, len(g.conflicts))
	for key := range g.conflicts {
		conflictKeys = append(conflictKeys, key)
	}
	sort.Slice(conflictKeys, func(i, j int) bool {
		if conflictKeys[i].experimentID != conflictKeys[j].experimentID {
			return conflictKeys[i].experimentID < conflictKeys[j].experimentID
		}
		return conflictKeys[i].userID < conflictKeys[j].userID
	})
	for _, key := range conflictKeys {
		snapshot.Conflicts = append(snapshot.Conflicts, g.conflicts[key]...)
	}

	lateKeys := make([]userExperimentKey, 0, len(g.late))
	for key := range g.late {
		lateKeys = append(lateKeys, key)
	}
	sort.Slice(lateKeys, func(i, j int) bool {
		if lateKeys[i].experimentID != lateKeys[j].experimentID {
			return lateKeys[i].experimentID < lateKeys[j].experimentID
		}
		return lateKeys[i].userID < lateKeys[j].userID
	})
	for _, key := range lateKeys {
		snapshot.Late = append(snapshot.Late, g.late[key]...)
	}

	return snapshot
}

// RestoreSnapshot 用 SnapshotLedger 产出的快照重建内部状态，
// 恢复后三类记录、分析队列与预留当前状态保持一致。
func (g *GrowthFirstExposureLedger) RestoreSnapshot(snapshot LedgerSnapshot) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.assignmentsByID = make(map[string]*Assignment, len(snapshot.Assignments))
	g.currentAssignment = make(map[userExperimentKey]string)
	for i := range snapshot.Assignments {
		assignment := snapshot.Assignments[i]
		stored := assignment
		g.assignmentsByID[assignment.ID] = &stored

		key := userKeyOf(assignment.ExperimentID, assignment.UserID)
		currentID, exists := g.currentAssignment[key]
		if !exists {
			g.currentAssignment[key] = assignment.ID
			continue
		}
		current := g.assignmentsByID[currentID]
		if assignment.ReservedAt > current.ReservedAt ||
			(assignment.ReservedAt == current.ReservedAt && assignment.ID > current.ID) {
			g.currentAssignment[key] = assignment.ID
		}
	}

	g.locks = make(map[userExperimentKey]*Lock, len(snapshot.Locks))
	g.lockOrder = make([]userExperimentKey, 0, len(snapshot.Locks))
	g.analysisQueue = make(map[string][]string)
	g.outcomes = make(map[exposureEventKey]*exposureOutcome)
	for i := range snapshot.Locks {
		lock := snapshot.Locks[i]
		stored := lock
		key := userKeyOf(lock.ExperimentID, lock.UserID)
		g.locks[key] = &stored
		g.lockOrder = append(g.lockOrder, key)
		g.analysisQueue[lock.ExperimentID] = append(g.analysisQueue[lock.ExperimentID], lock.UserID)
		g.outcomes[eventKeyOf(ExposureEvent{
			ExperimentID: lock.ExperimentID,
			UserID:       lock.UserID,
			ExposureID:   lock.ExposureID,
		})] = &exposureOutcome{result: ExposureResult{Status: ExposureValid, Lock: lock}}
	}

	g.conflicts = make(map[userExperimentKey][]ConflictRecord)
	for i := range snapshot.Conflicts {
		record := snapshot.Conflicts[i]
		key := userKeyOf(record.ExperimentID, record.UserID)
		g.conflicts[key] = append(g.conflicts[key], record)
		stored := record
		outcome := &exposureOutcome{conflict: &stored, result: ExposureResult{Status: ExposureVariantConflict}}
		if firstLock, exists := g.locks[key]; exists {
			outcome.result.Lock = *firstLock
		}
		g.outcomes[exposureEventKey{
			experimentID: record.ExperimentID,
			userID:       record.UserID,
			exposureID:   record.ExposureID,
		}] = outcome
	}

	g.late = make(map[userExperimentKey][]LateRecord)
	for i := range snapshot.Late {
		record := snapshot.Late[i]
		key := userKeyOf(record.ExperimentID, record.UserID)
		g.late[key] = append(g.late[key], record)
		stored := record
		g.outcomes[exposureEventKey{
			experimentID: record.ExperimentID,
			userID:       record.UserID,
			exposureID:   record.ExposureID,
		}] = &exposureOutcome{late: &stored}
	}

	// 快照不携带实验结束状态，恢复后实验按运行态处理；预留与台账以快照为准。
	g.experimentEnds = make(map[string]int64)
}

// ExplainAttribution 汇总一个用户在一个实验中的首锁、冲突与迟到记录。
// 返回的切片为完整副本，顺序为台账追加顺序（稳定）。
func (g *GrowthFirstExposureLedger) ExplainAttribution(experimentID, userID string) (Attribution, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := userKeyOf(experimentID, userID)
	attribution := Attribution{ExperimentID: experimentID, UserID: userID}

	if lock, exists := g.locks[key]; exists {
		attribution.Locked = true
		attribution.Variant = lock.Variant
		attribution.ExposureID = lock.ExposureID
	}
	if records, exists := g.conflicts[key]; exists && len(records) > 0 {
		attribution.Conflicts = append([]ConflictRecord(nil), records...)
	}
	if records, exists := g.late[key]; exists && len(records) > 0 {
		attribution.Late = append([]LateRecord(nil), records...)
	}
	return attribution, nil
}

// AnalysisQueue 返回某实验进入主分析队列的用户副本。
func (g *GrowthFirstExposureLedger) AnalysisQueue(experimentID string) []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.analysisQueue[experimentID]...)
}

// AssignmentStatus 返回某实验/用户当前预留的状态。
func (g *GrowthFirstExposureLedger) AssignmentStatus(experimentID, userID string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	key := userKeyOf(experimentID, userID)
	currentID, exists := g.currentAssignment[key]
	if !exists {
		return "", ErrAssignmentNotFound
	}
	assignment := g.assignmentsByID[currentID]
	if assignment == nil {
		return "", ErrAssignmentNotFound
	}
	return assignment.Status, nil
}

// EndExperiment 记录实验结束时刻，此后的曝光进入迟到台账。
func (g *GrowthFirstExposureLedger) EndExperiment(experimentID string, at int64) error {
	if experimentID == "" {
		return errors.New("EndExperiment: experimentID must not be empty")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.experimentEnds[experimentID] = at
	return nil
}

// ExperimentState 返回实验状态（running/ended）。
func (g *GrowthFirstExposureLedger) ExperimentState(experimentID string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ended := g.experimentEnds[experimentID]; ended {
		return ExperimentEnded, nil
	}
	return ExperimentRunning, nil
}
