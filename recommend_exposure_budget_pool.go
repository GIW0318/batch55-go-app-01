package task

import (
	"errors"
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

// RecommendExposureBudgetPool 管理推荐候选池、曝光预算与冷却。
type RecommendExposureBudgetPool struct {
	mu sync.RWMutex
}

func NewRecommendExposureBudgetPool() *RecommendExposureBudgetPool {
	return &RecommendExposureBudgetPool{}
}

func (r *RecommendExposureBudgetPool) AddObject(objectID string, at int64) error {
	return ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) RemoveObject(objectID string, at int64) error {
	return ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) AddBackupCandidate(objectID string, at int64) error {
	return ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) Acquire(userID, objectID string, at int64) (ExposureResult, error) {
	return ExposureResult{}, ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) CommitExposure(userID, objectID string, at int64) (ExposureResult, error) {
	return ExposureResult{}, ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) RollbackExposure(userID, objectID string) error {
	return ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) WindowCount(userID, objectID string, at int64) int {
	return 0
}

func (r *RecommendExposureBudgetPool) Entry(objectID string, at int64) (ExposureEntry, error) {
	return ExposureEntry{}, ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) CooldownUntil(objectID string) int64 {
	return 0
}

func (r *RecommendExposureBudgetPool) PoolHealth(at int64) (PoolHealth, error) {
	return PoolHealth{}, ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) RefillFromBackup(n int, at int64) (int, error) {
	return 0, ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) DegradeReason(at int64) string {
	return ""
}

func (r *RecommendExposureBudgetPool) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (r *RecommendExposureBudgetPool) Restore(data []byte) error {
	return ErrNotImplemented
}
