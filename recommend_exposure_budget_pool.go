package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// 曝光预算与候选池的硬边界。
const (
	ExposureWindowSeconds int64 = 24 * 60 * 60
	MaxExposuresPerObject       = 3
	CooldownSeconds       int64 = 6 * 60 * 60
	MaxBackupRatio              = 0.4
	MinPoolSize                 = 20
	FreshnessFloor              = 0.5
)

var (
	ErrNotImplemented    = errors.New("recommend_exposure_budget_pool: not implemented")
	ErrInvalidArgument   = errors.New("recommend_exposure_budget_pool: invalid argument")
	ErrObjectNotFound    = errors.New("recommend_exposure_budget_pool: object not found")
	ErrObjectExists      = errors.New("recommend_exposure_budget_pool: object already registered")
	ErrNoPendingExposure = errors.New("recommend_exposure_budget_pool: no pending exposure")
	ErrRefillNotNeeded   = errors.New("recommend_exposure_budget_pool: refill not needed")
	ErrBackupCapReached  = errors.New("recommend_exposure_budget_pool: backup ratio cap reached")
)

// 拒绝原因码。
const (
	ReasonWindowBudgetExhausted = "window_budget_exhausted"
	ReasonCooldownActive        = "cooldown_active"
	ReasonObjectRetired         = "object_retired"
	ReasonPoolExhausted         = "pool_exhausted"
	ReasonFreshnessBelowFloor   = "freshness_below_floor"
)

// EntryState 描述候选条目的状态。
type EntryState int

const (
	EntryAvailable EntryState = iota // 可曝光
	EntryCooling                     // 冷却中
	EntryRetired                     // 已下架
)

// PoolState 描述候选池的健康状态。
type PoolState int

const (
	PoolHealthy   PoolState = iota // 充足
	PoolTight                      // 紧张
	PoolExhausted                  // 枯竭
)

// ExposureEntry 是候选条目的只读视图。
type ExposureEntry struct {
	ObjectID      string
	State         EntryState
	Source        string
	WindowCount   int
	CooldownUntil int64
	LastExposedAt int64
}

// ExposureResult 是一次曝光请求的结果。
type ExposureResult struct {
	UserID        string
	ObjectID      string
	Allowed       bool
	Reason        string
	Remaining     int
	CooldownUntil int64
	At            int64
}

// PoolHealth 是候选池健康度快照。
type PoolHealth struct {
	State        PoolState
	Total        int
	Available    int
	Cooling      int
	Freshness    float64
	BackupActive int
	BackupRatio  float64
	Reason       string
	At           int64
}

type objectEntry struct {
	source        string // "primary" 或 "backup"
	retired       bool
	cooldownUntil int64
	lastExposedAt int64
}

// RecommendExposureBudgetPool 管理推荐候选池、曝光预算与冷却。
type RecommendExposureBudgetPool struct {
	mu sync.RWMutex

	objects          map[string]*objectEntry
	objectOrder      []string
	events           map[string][]int64 // key: userID+"\x00"+objectID，已提交曝光时间戳
	pending          map[string]int     // key 同上，预扣未落账数量
	backupCandidates []string
	backupSet        map[string]bool
}

func NewRecommendExposureBudgetPool() *RecommendExposureBudgetPool {
	return &RecommendExposureBudgetPool{
		objects:   make(map[string]*objectEntry),
		events:    make(map[string][]int64),
		pending:   make(map[string]int),
		backupSet: make(map[string]bool),
	}
}

func ledgerKey(userID, objectID string) string {
	return userID + "\x00" + objectID
}

// committedInWindow 返回 (user, object) 在滚动窗口 (at-window, +∞) 内已提交的
// 曝光次数。上界不截断：并发下落账时间可能晚于后续请求的 at，预算必须保守计入。
func (r *RecommendExposureBudgetPool) committedInWindow(userID, objectID string, at int64) int {
	events := r.events[ledgerKey(userID, objectID)]
	lo := at - ExposureWindowSeconds
	count := 0
	for _, ts := range events {
		if ts > lo {
			count++
		}
	}
	return count
}

// objectCommittedInWindow 返回对象维度（全部用户）窗口内已提交次数。
func (r *RecommendExposureBudgetPool) objectCommittedInWindow(objectID string, at int64) int {
	lo := at - ExposureWindowSeconds
	count := 0
	for key, events := range r.events {
		if key[len(key)-len(objectID)-1:] == "\x00"+objectID {
			for _, ts := range events {
				if ts > lo {
					count++
				}
			}
		}
	}
	return count
}

func (r *RecommendExposureBudgetPool) entryStateLocked(e *objectEntry, at int64) EntryState {
	if e.retired {
		return EntryRetired
	}
	if e.cooldownUntil > at {
		return EntryCooling
	}
	return EntryAvailable
}

func (r *RecommendExposureBudgetPool) AddObject(objectID string, at int64) error {
	if objectID == "" {
		return ErrInvalidArgument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.objects[objectID]; ok {
		if !e.retired {
			return ErrObjectExists
		}
		// 重新上架：保留冷却记录与曝光账，不因上下架重置。
		e.retired = false
		return nil
	}
	r.objects[objectID] = &objectEntry{source: "primary"}
	r.objectOrder = append(r.objectOrder, objectID)
	return nil
}

func (r *RecommendExposureBudgetPool) RemoveObject(objectID string, at int64) error {
	if objectID == "" {
		return ErrInvalidArgument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.objects[objectID]
	if !ok {
		return ErrObjectNotFound
	}
	// 下架只改状态，冷却记录与曝光账保留。
	e.retired = true
	return nil
}

func (r *RecommendExposureBudgetPool) AddBackupCandidate(objectID string, at int64) error {
	if objectID == "" {
		return ErrInvalidArgument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.backupSet[objectID] {
		return nil
	}
	r.backupSet[objectID] = true
	r.backupCandidates = append(r.backupCandidates, objectID)
	return nil
}

func (r *RecommendExposureBudgetPool) Acquire(userID, objectID string, at int64) (ExposureResult, error) {
	if userID == "" || objectID == "" {
		return ExposureResult{}, ErrInvalidArgument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.objects[objectID]
	if !ok {
		return ExposureResult{}, ErrObjectNotFound
	}
	res := ExposureResult{UserID: userID, ObjectID: objectID, At: at}
	if e.retired {
		res.Reason = ReasonObjectRetired
		res.CooldownUntil = e.cooldownUntil
		return res, nil
	}
	if e.cooldownUntil > at {
		res.Reason = ReasonCooldownActive
		res.CooldownUntil = e.cooldownUntil
		return res, nil
	}
	used := r.committedInWindow(userID, objectID, at) + r.pending[ledgerKey(userID, objectID)]
	if used >= MaxExposuresPerObject {
		// 窗口内第四次请求：进入六小时冷却并移出可曝光池。
		e.cooldownUntil = at + CooldownSeconds
		res.Reason = ReasonWindowBudgetExhausted
		res.CooldownUntil = e.cooldownUntil
		res.Remaining = 0
		return res, nil
	}
	r.pending[ledgerKey(userID, objectID)]++
	res.Allowed = true
	res.Remaining = MaxExposuresPerObject - used - 1
	return res, nil
}

func (r *RecommendExposureBudgetPool) CommitExposure(userID, objectID string, at int64) (ExposureResult, error) {
	if userID == "" || objectID == "" {
		return ExposureResult{}, ErrInvalidArgument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := ledgerKey(userID, objectID)
	if r.pending[key] <= 0 {
		return ExposureResult{}, ErrNoPendingExposure
	}
	// 预扣转落账：同一临界区内完成，不双记。
	r.pending[key]--
	if r.pending[key] == 0 {
		delete(r.pending, key)
	}
	r.events[key] = append(r.events[key], at)
	if e, ok := r.objects[objectID]; ok && at > e.lastExposedAt {
		e.lastExposedAt = at
	}
	used := r.committedInWindow(userID, objectID, at) + r.pending[key]
	return ExposureResult{
		UserID:    userID,
		ObjectID:  objectID,
		Allowed:   true,
		Remaining: MaxExposuresPerObject - used,
		At:        at,
	}, nil
}

func (r *RecommendExposureBudgetPool) RollbackExposure(userID, objectID string) error {
	if userID == "" || objectID == "" {
		return ErrInvalidArgument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := ledgerKey(userID, objectID)
	if r.pending[key] <= 0 {
		return ErrNoPendingExposure
	}
	// 归还预扣：预算立即释放，不留幽灵计数。
	r.pending[key]--
	if r.pending[key] == 0 {
		delete(r.pending, key)
	}
	return nil
}

func (r *RecommendExposureBudgetPool) WindowCount(userID, objectID string, at int64) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.committedInWindow(userID, objectID, at)
}

func (r *RecommendExposureBudgetPool) Entry(objectID string, at int64) (ExposureEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	e, ok := r.objects[objectID]
	if !ok {
		return ExposureEntry{}, ErrObjectNotFound
	}
	return ExposureEntry{
		ObjectID:      objectID,
		State:         r.entryStateLocked(e, at),
		Source:        e.source,
		WindowCount:   r.objectCommittedInWindow(objectID, at),
		CooldownUntil: e.cooldownUntil,
		LastExposedAt: e.lastExposedAt,
	}, nil
}

func (r *RecommendExposureBudgetPool) CooldownUntil(objectID string) int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if e, ok := r.objects[objectID]; ok {
		return e.cooldownUntil
	}
	return 0
}

// healthLocked 计算 at 时刻的池健康度。可用对象 = 未下架且未冷却的不同对象。
func (r *RecommendExposureBudgetPool) healthLocked(at int64) PoolHealth {
	h := PoolHealth{At: at}
	for _, id := range r.objectOrder {
		e := r.objects[id]
		if e.retired {
			continue // 已下架不计入新鲜度
		}
		h.Total++
		if e.source == "backup" {
			h.BackupActive++
		}
		if e.cooldownUntil > at {
			h.Cooling++
		} else {
			h.Available++
		}
	}
	if h.Total > 0 {
		h.Freshness = float64(h.Available) / float64(h.Total)
		h.BackupRatio = float64(h.BackupActive) / float64(h.Total)
	}
	switch {
	case h.Available < MinPoolSize:
		h.State = PoolExhausted
		h.Reason = fmt.Sprintf("%s: available=%d deficit=%d min=%d",
			ReasonPoolExhausted, h.Available, MinPoolSize-h.Available, MinPoolSize)
	case h.Freshness < FreshnessFloor:
		h.State = PoolTight
		h.Reason = fmt.Sprintf("%s: freshness=%.3f floor=%.2f cooling=%d",
			ReasonFreshnessBelowFloor, h.Freshness, FreshnessFloor, h.Cooling)
	default:
		h.State = PoolHealthy
	}
	return h
}

func (r *RecommendExposureBudgetPool) PoolHealth(at int64) (PoolHealth, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.healthLocked(at), nil
}

func (r *RecommendExposureBudgetPool) RefillFromBackup(n int, at int64) (int, error) {
	if n <= 0 {
		return 0, ErrInvalidArgument
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.healthLocked(at)
	if h.Freshness >= FreshnessFloor && h.Available >= MinPoolSize {
		return 0, ErrRefillNotNeeded
	}
	added := 0
	total := h.Total
	backupActive := h.BackupActive
	for _, id := range r.backupCandidates {
		if added >= n {
			break
		}
		// 备用占比按补入后整池计算，超过四成即停止，不降低上限。
		if total+1 > 0 && float64(backupActive+1)/float64(total+1) > MaxBackupRatio+1e-12 {
			break
		}
		if e, ok := r.objects[id]; ok {
			if e.retired {
				continue // 已淘汰项不得充数
			}
			if e.cooldownUntil > at {
				continue // 冷却项不得补入，也不得改标为备用
			}
			if e.source == "backup" {
				continue // 已是备用，不重复计
			}
			e.source = "backup"
		} else {
			r.objects[id] = &objectEntry{source: "backup"}
			r.objectOrder = append(r.objectOrder, id)
		}
		backupActive++
		total++
		added++
	}
	return added, nil
}

func (r *RecommendExposureBudgetPool) DegradeReason(at int64) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	h := r.healthLocked(at)
	if h.State == PoolHealthy {
		return ""
	}
	return h.Reason
}

type objectSnapshot struct {
	Source        string `json:"source"`
	Retired       bool   `json:"retired"`
	CooldownUntil int64  `json:"cooldown_until"`
	LastExposedAt int64  `json:"last_exposed_at"`
}

type poolSnapshot struct {
	Objects          map[string]objectSnapshot `json:"objects"`
	ObjectOrder      []string                  `json:"object_order"`
	Events           map[string][]int64        `json:"events"`
	Pending          map[string]int            `json:"pending"`
	BackupCandidates []string                  `json:"backup_candidates"`
}

func (r *RecommendExposureBudgetPool) Snapshot() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	snap := poolSnapshot{
		Objects:          make(map[string]objectSnapshot, len(r.objects)),
		ObjectOrder:      append([]string(nil), r.objectOrder...),
		Events:           make(map[string][]int64, len(r.events)),
		Pending:          make(map[string]int, len(r.pending)),
		BackupCandidates: append([]string(nil), r.backupCandidates...),
	}
	for id, e := range r.objects {
		snap.Objects[id] = objectSnapshot{
			Source:        e.source,
			Retired:       e.retired,
			CooldownUntil: e.cooldownUntil,
			LastExposedAt: e.lastExposedAt,
		}
	}
	for key, events := range r.events {
		snap.Events[key] = append([]int64(nil), events...)
	}
	for key, count := range r.pending {
		snap.Pending[key] = count
	}
	return json.Marshal(snap)
}

func (r *RecommendExposureBudgetPool) Restore(data []byte) error {
	var snap poolSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("recommend_exposure_budget_pool: restore: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.objects = make(map[string]*objectEntry, len(snap.Objects))
	r.objectOrder = append([]string(nil), snap.ObjectOrder...)
	for id, os := range snap.Objects {
		r.objects[id] = &objectEntry{
			source:        os.Source,
			retired:       os.Retired,
			cooldownUntil: os.CooldownUntil,
			lastExposedAt: os.LastExposedAt,
		}
	}
	// 兼容快照中遗漏顺序表的情况。
	if len(r.objectOrder) == 0 {
		for id := range r.objects {
			r.objectOrder = append(r.objectOrder, id)
		}
		sort.Strings(r.objectOrder)
	}
	r.events = make(map[string][]int64, len(snap.Events))
	for key, events := range snap.Events {
		r.events[key] = append([]int64(nil), events...)
	}
	r.pending = make(map[string]int, len(snap.Pending))
	for key, count := range snap.Pending {
		r.pending[key] = count
	}
	r.backupCandidates = append([]string(nil), snap.BackupCandidates...)
	r.backupSet = make(map[string]bool, len(r.backupCandidates))
	for _, id := range r.backupCandidates {
		r.backupSet[id] = true
	}
	return nil
}
