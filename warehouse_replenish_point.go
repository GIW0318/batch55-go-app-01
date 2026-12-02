package task

import (
	"errors"
	"sync"
)

// PointTTLSeconds 是补货点快照的有效期。
const PointTTLSeconds int64 = 24 * 60 * 60

var (
	ErrNotImplemented   = errors.New("warehouse_replenish_point: not implemented")
	ErrInvalidArgument  = errors.New("warehouse_replenish_point: invalid argument")
	ErrPointExpired     = errors.New("warehouse_replenish_point: replenish point expired")
	ErrNoReplenishment  = errors.New("warehouse_replenish_point: no replenishment needed")
	ErrCapacityExceeded = errors.New("warehouse_replenish_point: bin capacity exceeded")
	ErrOpenTaskExists   = errors.New("warehouse_replenish_point: open replenishment task exists")
	ErrTaskNotFound     = errors.New("warehouse_replenish_point: task not found")
	ErrReservationMiss  = errors.New("warehouse_replenish_point: reservation not found")
)

// ReplenishPoint 是按需求窗口、提前期与安全库存算出的补货点快照。
type ReplenishPoint struct {
	BinID        string
	SKU          string
	Point        int
	DemandTotal  int
	WindowDays   int
	LeadTimeDays int
	SafetyStock  int
	ComputedAt   int64
	ExpiresAt    int64
	Valid        bool
}

// ReplenishSuggestion 是补货建议。
type ReplenishSuggestion struct {
	BinID      string
	SKU        string
	Point      int
	Available  int
	InTransit  int
	Quantity   int
	PointValid bool
	Reason     string
}

// TaskState 描述补货任务的生命周期状态。
type TaskState int

const (
	TaskProposed  TaskState = iota // 建议
	TaskReleased                   // 已释放
	TaskExecuting                  // 执行中
	TaskCompleted                  // 已完成
	TaskCancelled                  // 已取消
	TaskMerged                     // 已合并
)

// ReplenishTask 是补货任务。
type ReplenishTask struct {
	TaskID          string
	BinID           string
	SKU             string
	Quantity        int
	State           TaskState
	FrozenPoint     int
	FrozenAvailable int
	FrozenInTransit int
	ReservedVolume  int
	ReservedWeight  int
	CreatedAt       int64
	ReleasedAt      int64
}

// ReservationState 描述容量预占的状态。
type ReservationState int

const (
	ReservationNone     ReservationState = iota
	ReservationHeld                      // 已预占
	ReservationConsumed                  // 已消耗
	ReservationReleased                  // 已释放
)

// CapacityReservation 是目标库位容量预占。
type CapacityReservation struct {
	TaskID string
	BinID  string
	Volume int
	Weight int
	State  ReservationState
}

// BinCapacity 是库位的体积与承重容量。
type BinCapacity struct {
	TotalVolume    int
	TotalWeight    int
	UsedVolume     int
	UsedWeight     int
	ReservedVolume int
	ReservedWeight int
}

// WarehouseReplenishPoint 管理补货点快照、补货任务与库位容量预占。
type WarehouseReplenishPoint struct {
	mu sync.RWMutex
}

func NewWarehouseReplenishPoint() *WarehouseReplenishPoint {
	return &WarehouseReplenishPoint{}
}

func (w *WarehouseReplenishPoint) SetBinCapacity(binID string, volume, weight int) error {
	return ErrNotImplemented
}

func (w *WarehouseReplenishPoint) SetSKUProfile(sku string, unitVolume, unitWeight int) error {
	return ErrNotImplemented
}

func (w *WarehouseReplenishPoint) RecordReceipt(binID, sku string, qty int, at int64) error {
	return ErrNotImplemented
}

func (w *WarehouseReplenishPoint) RecordConsumption(binID, sku string, qty int, at int64) error {
	return ErrNotImplemented
}

func (w *WarehouseReplenishPoint) RecordInbound(binID, sku string, qty int, expectedAt int64) error {
	return ErrNotImplemented
}

func (w *WarehouseReplenishPoint) ComputePoint(binID, sku string, windowDays, leadTimeDays, safetyStock int, at int64) (ReplenishPoint, error) {
	return ReplenishPoint{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) Point(binID, sku string, at int64) (ReplenishPoint, error) {
	return ReplenishPoint{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) Suggestion(binID, sku string, at int64) (ReplenishSuggestion, error) {
	return ReplenishSuggestion{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) ProposeTask(binID, sku string, at int64) (ReplenishTask, error) {
	return ReplenishTask{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) ReleaseTask(taskID string, at int64) (ReplenishTask, error) {
	return ReplenishTask{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) StartTask(taskID string, at int64) (ReplenishTask, error) {
	return ReplenishTask{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) CompleteTask(taskID string, actualVolume, actualWeight int, at int64) (ReplenishTask, error) {
	return ReplenishTask{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) CancelTask(taskID string, at int64) (ReplenishTask, error) {
	return ReplenishTask{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) MergeTasks(taskIDs []string, at int64) (ReplenishTask, error) {
	return ReplenishTask{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) InTransit(binID, sku string, at int64) int {
	return 0
}

func (w *WarehouseReplenishPoint) Task(taskID string) (ReplenishTask, error) {
	return ReplenishTask{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) Reservation(taskID string) (CapacityReservation, error) {
	return CapacityReservation{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) BinUsage(binID string) (BinCapacity, error) {
	return BinCapacity{}, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) Available(binID, sku string) int {
	return 0
}

func (w *WarehouseReplenishPoint) OpenTask(binID, sku string) (ReplenishTask, bool) {
	return ReplenishTask{}, false
}

func (w *WarehouseReplenishPoint) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (w *WarehouseReplenishPoint) Restore(data []byte) error {
	return ErrNotImplemented
}
