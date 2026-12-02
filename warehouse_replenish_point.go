package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// PointTTLSeconds 是补货点快照的有效期（24 小时，单位秒）。
// 需求窗口按“天”换算时间区间时同样使用该基准：windowSeconds = windowDays * PointTTLSeconds。
const PointTTLSeconds int64 = 24 * 60 * 60

var (
	ErrNotImplemented   = errors.New("warehouse_replenish_point: not implemented")
	ErrInvalidArgument  = errors.New("warehouse_replenish_point: invalid argument")
	ErrPointExpired     = errors.New("warehouse_replenish_point: replenish point expired")
	ErrPointNotFound    = errors.New("warehouse_replenish_point: replenish point snapshot not found")
	ErrNoReplenishment  = errors.New("warehouse_replenish_point: no replenishment needed")
	ErrCapacityExceeded = errors.New("warehouse_replenish_point: bin capacity exceeded")
	ErrOpenTaskExists   = errors.New("warehouse_replenish_point: open replenishment task exists")
	ErrTaskNotFound     = errors.New("warehouse_replenish_point: task not found")
	ErrReservationMiss  = errors.New("warehouse_replenish_point: reservation not found")
	ErrBinNotFound      = errors.New("warehouse_replenish_point: bin capacity not found")
	ErrTaskState        = errors.New("warehouse_replenish_point: task state does not allow this operation")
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
	TaskProposed  TaskState = iota // 建议（草稿，尚未释放、无容量预占）
	TaskReleased                   // 已释放（数量冻结、容量已预占）
	TaskExecuting                  // 执行中（已开始入库作业）
	TaskCompleted                  // 已完成（预占按实际入库结算）
	TaskCancelled                  // 已取消（预占全部归还）
	TaskMerged                     // 已合并（源任务关闭，由合并任务承接）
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
	FrozenExpiresAt int64
}

// ReservationState 描述容量预占的状态。
type ReservationState int

const (
	ReservationNone     ReservationState = iota
	ReservationHeld                      // 已预占
	ReservationConsumed                  // 已消耗（完成结算）
	ReservationReleased                  // 已释放（取消或合并归还）
)

// CapacityReservation 是目标库位容量预占。
type CapacityReservation struct {
	TaskID string
	BinID  string
	Volume int
	Weight int
	State  ReservationState
}

// BinCapacity 是库位的体积与承重容量台账：Total 为配置上限，
// Reserved 为开放任务的 Held 预占，Used 为已完成任务按实际入库结算的占用。
type BinCapacity struct {
	TotalVolume    int
	TotalWeight    int
	UsedVolume     int
	UsedWeight     int
	ReservedVolume int
	ReservedWeight int
}

// SKUProfile 描述 SKU 单件存储的体积与承重用量。
type SKUProfile struct {
	SKU        string
	UnitVolume int
	UnitWeight int
}

// CapacitySettlement 记录任务完成时“预占量 vs 实际入库量”的差额处理，供审计查询。
type CapacitySettlement struct {
	TaskID        string
	BinID         string
	SKU           string
	PlannedVolume int
	PlannedWeight int
	ActualVolume  int
	ActualWeight  int
	DiffVolume    int
	DiffWeight    int
	At            int64
}

// SafetyAllocation 记录共享安全库存向“库位 + SKU”的分摊结果，随补货点快照留痕。
type SafetyAllocation struct {
	SKU         string
	BinID       string
	SafetyStock int
	Point       int
	ComputedAt  int64
}

// SafetyStockPool 描述同一 SKU 在多个库位间共享的安全库存池及分摊份额。
type SafetyStockPool struct {
	SKU    string
	Total  int
	BinIDs []string
	Shares map[string]int
}

// MergeRecord 记录一次任务合并的来源与结果。
type MergeRecord struct {
	MergedTaskID  string
	SourceTaskIDs []string
	SKU           string
	BinID         string
	Quantity      int
	At            int64
}

// stockReceipt 是已确认入库的库存增加记录（数量账）。
type stockReceipt struct {
	BinID string
	SKU   string
	Qty   int
	At    int64
}

// stockConsumption 是需求窗口内已登记的出库消耗记录（数量账 + 需求依据）。
type stockConsumption struct {
	BinID string
	SKU   string
	Qty   int
	At    int64
}

// inboundBatch 是已登记但尚未到期望入库时刻的在途批次。
type inboundBatch struct {
	BinID      string
	SKU        string
	Qty        int
	ExpectedAt int64
}

type binSKUKey struct {
	BinID string
	SKU   string
}

// snapshotDTO 是快照序列化结构，只包含可重建全部台账的原始记录与状态。
type snapshotDTO struct {
	Version      int                     `json:"version"`
	NextTaskSeq  int                     `json:"next_task_seq"`
	Bins         map[string]*BinCapacity `json:"bins"`
	Profiles     map[string]SKUProfile   `json:"profiles"`
	Receipts     []stockReceipt          `json:"receipts"`
	Consumptions []stockConsumption      `json:"consumptions"`
	Inbounds     []inboundBatch          `json:"inbounds"`
	Points       []ReplenishPoint        `json:"points"`
	Tasks        []ReplenishTask         `json:"tasks"`
	Reservations []CapacityReservation   `json:"reservations"`
	Settlements  []CapacitySettlement    `json:"settlements"`
	Allocations  []SafetyAllocation      `json:"allocations"`
	Merges       []MergeRecord           `json:"merges"`
	Pools        []SafetyStockPool       `json:"pools"`
	TaskOrder    []string                `json:"task_order"`
}

// WarehouseReplenishPoint 管理补货点快照、补货任务与库位容量预占。
//
// 所有导出方法都在同一把互斥锁内完成“检查 + 变更”，因此容量检查与预占
// 原子完成，同一库位同一 SKU 的释放与取消互斥，并发下不会重复预占或漏归还。
type WarehouseReplenishPoint struct {
	mu sync.Mutex

	bins         map[string]*BinCapacity
	profiles     map[string]SKUProfile
	receipts     []stockReceipt
	consumptions []stockConsumption
	inbounds     []inboundBatch
	points       map[binSKUKey][]ReplenishPoint
	tasks        map[string]*ReplenishTask
	taskOrder    []string
	reservations map[string]*CapacityReservation
	settlements  []CapacitySettlement
	allocations  []SafetyAllocation
	merges       []MergeRecord
	pools        map[string]*SafetyStockPool
	nextTaskSeq  int
}

func NewWarehouseReplenishPoint() *WarehouseReplenishPoint {
	return &WarehouseReplenishPoint{
		bins:         make(map[string]*BinCapacity),
		profiles:     make(map[string]SKUProfile),
		points:       make(map[binSKUKey][]ReplenishPoint),
		tasks:        make(map[string]*ReplenishTask),
		reservations: make(map[string]*CapacityReservation),
		pools:        make(map[string]*SafetyStockPool),
	}
}

func binSKUKeyOf(binID, sku string) binSKUKey {
	return binSKUKey{BinID: binID, SKU: sku}
}

// unitUsageLocked 返回 SKU 单件体积/承重用量；未配置档案时按 1:1 兜底。
// 调用方必须持有 w.mu。
func (w *WarehouseReplenishPoint) unitUsageLocked(sku string) (int, int) {
	if profile, ok := w.profiles[sku]; ok {
		return profile.UnitVolume, profile.UnitWeight
	}
	return 1, 1
}

// availableLocked 计算当前可用数量 = 已确认入库累计 - 已登记出库消耗累计。
// 调用方必须持有 w.mu。
func (w *WarehouseReplenishPoint) availableLocked(binID, sku string) int {
	available := 0
	for _, receipt := range w.receipts {
		if receipt.BinID == binID && receipt.SKU == sku {
			available += receipt.Qty
		}
	}
	for _, consumption := range w.consumptions {
		if consumption.BinID == binID && consumption.SKU == sku {
			available -= consumption.Qty
		}
	}
	return available
}

// inTransitLocked 计算在途量：
//  1. 已登记且尚未到期望入库时刻的 inbound 批次（按 ExpectedAt 与查询时刻比较）；
//  2. 已释放/执行中补货任务的冻结数量——任务释放即形成补货在途，
//     任务完成或取消/合并关闭后才移出。
//
// 两类来源互不重叠：inbound 批次是独立登记的到货计划，任务是本轮开出的补货单。
// 调用方必须持有 w.mu。
func (w *WarehouseReplenishPoint) inTransitLocked(binID, sku string, at int64) int {
	inTransit := 0
	for _, batch := range w.inbounds {
		if batch.BinID == binID && batch.SKU == sku && at < batch.ExpectedAt {
			inTransit += batch.Qty
		}
	}
	for _, task := range w.tasks {
		if task.BinID == binID && task.SKU == sku &&
			(task.State == TaskReleased || task.State == TaskExecuting) {
			inTransit += task.Quantity
		}
	}
	return inTransit
}

// latestValidPointLocked 取最近一次补货点快照并校验 24 小时有效期。
// 过期时返回快照副本（Valid=false）与 ErrPointExpired；从无快照返回 ErrPointNotFound。
// 调用方必须持有 w.mu。
func (w *WarehouseReplenishPoint) latestValidPointLocked(binID, sku string, at int64) (ReplenishPoint, error) {
	points := w.points[binSKUKeyOf(binID, sku)]
	if len(points) == 0 {
		return ReplenishPoint{}, ErrPointNotFound
	}
	point := points[len(points)-1]
	if at > point.ExpiresAt {
		point.Valid = false
		return point, ErrPointExpired
	}
	point.Valid = true
	return point, nil
}

// buildSuggestionLocked 按固定口径计算建议：建议量 = 补货点 - 可用量 - 在途量，
// 在途只扣一次。调用方必须持有 w.mu。
func (w *WarehouseReplenishPoint) buildSuggestionLocked(binID, sku string, at int64) (ReplenishSuggestion, ReplenishPoint, error) {
	point, err := w.latestValidPointLocked(binID, sku, at)
	if err != nil {
		return ReplenishSuggestion{}, ReplenishPoint{}, err
	}
	available := w.availableLocked(binID, sku)
	inTransit := w.inTransitLocked(binID, sku, at)
	quantity := point.Point - available - inTransit
	suggestion := ReplenishSuggestion{
		BinID:      binID,
		SKU:        sku,
		Point:      point.Point,
		Available:  available,
		InTransit:  inTransit,
		Quantity:   quantity,
		PointValid: true,
	}
	if quantity > 0 {
		suggestion.Reason = fmt.Sprintf(
			"建议量 = 补货点 %d - 可用 %d - 在途 %d = %d（在途只扣一次）",
			point.Point, available, inTransit, quantity)
		return suggestion, point, nil
	}
	suggestion.Reason = fmt.Sprintf(
		"无需补货：补货点 %d - 可用 %d - 在途 %d = %d <= 0，不释放零数量任务",
		point.Point, available, inTransit, quantity)
	return suggestion, point, fmt.Errorf("%w: %s", ErrNoReplenishment, suggestion.Reason)
}

// activeTaskLocked 返回同库位同 SKU 处于已释放/执行中的任务（即持有容量预占的开放任务）。
// 调用方必须持有 w.mu。
func (w *WarehouseReplenishPoint) activeTaskLocked(binID, sku, excludeTaskID string) *ReplenishTask {
	for _, taskID := range w.taskOrder {
		task := w.tasks[taskID]
		if task == nil || task.TaskID == excludeTaskID {
			continue
		}
		if task.BinID == binID && task.SKU == sku &&
			(task.State == TaskReleased || task.State == TaskExecuting) {
			return task
		}
	}
	return nil
}

// SetBinCapacity 设置目标库位的总体积与承重容量。
func (w *WarehouseReplenishPoint) SetBinCapacity(binID string, volume, weight int) error {
	if binID == "" || volume < 0 || weight < 0 {
		return fmt.Errorf("%w: binID required and capacity must be non-negative", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	bin := w.bins[binID]
	if bin == nil {
		bin = &BinCapacity{}
		w.bins[binID] = bin
	}
	bin.TotalVolume = volume
	bin.TotalWeight = weight
	return nil
}

// SetSKUProfile 设置 SKU 的单件存储体积与承重用量，容量预占按 单位用量 × 任务数量 计算。
func (w *WarehouseReplenishPoint) SetSKUProfile(sku string, unitVolume, unitWeight int) error {
	if sku == "" || unitVolume < 0 || unitWeight < 0 {
		return fmt.Errorf("%w: sku required and unit usage must be non-negative", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.profiles[sku] = SKUProfile{SKU: sku, UnitVolume: unitVolume, UnitWeight: unitWeight}
	return nil
}

// RecordReceipt 登记已确认入库，增加可用数量（数量账）。
// 数量账与库位容量账分离：容量只由补货任务的预占/完成结算驱动，
// 已登记库存不直接改写 BinCapacity.Used。
func (w *WarehouseReplenishPoint) RecordReceipt(binID, sku string, qty int, at int64) error {
	if binID == "" || sku == "" || qty <= 0 {
		return fmt.Errorf("%w: receipt requires binID, sku and positive qty", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.receipts = append(w.receipts, stockReceipt{BinID: binID, SKU: sku, Qty: qty, At: at})
	return nil
}

// RecordConsumption 登记一笔出库消耗；补货点只统计 ComputePoint 时间窗口内的记录。
func (w *WarehouseReplenishPoint) RecordConsumption(binID, sku string, qty int, at int64) error {
	if binID == "" || sku == "" || qty <= 0 {
		return fmt.Errorf("%w: consumption requires binID, sku and positive qty", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.consumptions = append(w.consumptions, stockConsumption{BinID: binID, SKU: sku, Qty: qty, At: at})
	return nil
}

// RecordInbound 登记一笔在途批次及其期望入库时刻；到达时刻之前计入 InTransit。
func (w *WarehouseReplenishPoint) RecordInbound(binID, sku string, qty int, expectedAt int64) error {
	if binID == "" || sku == "" || qty <= 0 {
		return fmt.Errorf("%w: inbound requires binID, sku and positive qty", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.inbounds = append(w.inbounds, inboundBatch{
		BinID:      binID,
		SKU:        sku,
		Qty:        qty,
		ExpectedAt: expectedAt,
	})
	return nil
}

// ComputePoint 按口径计算并保存补货点快照：
//
//	窗口日均需求（向上取整）= ceil(窗口内出库消耗总量 / 窗口天数)
//	补货点 = ceil(日均需求) * 提前期天数 + 安全库存
//
// 补货点只随需求窗口、提前期与安全库存变化，不读取、不抬高在途量。
// 每次计算都追加一条历史快照（旧快照保留可供历史查询），新快照有效期 24 小时。
func (w *WarehouseReplenishPoint) ComputePoint(binID, sku string, windowDays, leadTimeDays, safetyStock int, at int64) (ReplenishPoint, error) {
	if binID == "" || sku == "" || windowDays <= 0 || leadTimeDays < 0 || safetyStock < 0 {
		return ReplenishPoint{}, fmt.Errorf("%w: invalid point parameters", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	windowStart := at - int64(windowDays)*PointTTLSeconds
	demandTotal := 0
	for _, consumption := range w.consumptions {
		if consumption.BinID == binID && consumption.SKU == sku &&
			consumption.At >= windowStart && consumption.At <= at {
			demandTotal += consumption.Qty
		}
	}
	dailyAverageCeil := (demandTotal + windowDays - 1) / windowDays
	point := dailyAverageCeil*leadTimeDays + safetyStock

	snapshot := ReplenishPoint{
		BinID:        binID,
		SKU:          sku,
		Point:        point,
		DemandTotal:  demandTotal,
		WindowDays:   windowDays,
		LeadTimeDays: leadTimeDays,
		SafetyStock:  safetyStock,
		ComputedAt:   at,
		ExpiresAt:    at + PointTTLSeconds,
		Valid:        true,
	}
	key := binSKUKeyOf(binID, sku)
	w.points[key] = append(w.points[key], snapshot)
	w.allocations = append(w.allocations, SafetyAllocation{
		SKU:         sku,
		BinID:       binID,
		SafetyStock: safetyStock,
		Point:       point,
		ComputedAt:  at,
	})
	return snapshot, nil
}

// Point 返回最近一次补货点快照（含按 at 计算的 Valid 标志），不做过期错误拦截，
// 过期快照仍可用于历史查询；业务出建议/释放请走 Suggestion/ProposeTask/ReleaseTask。
func (w *WarehouseReplenishPoint) Point(binID, sku string, at int64) (ReplenishPoint, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	points := w.points[binSKUKeyOf(binID, sku)]
	if len(points) == 0 {
		return ReplenishPoint{}, ErrPointNotFound
	}
	point := points[len(points)-1]
	point.Valid = at <= point.ExpiresAt
	return point, nil
}

// PointHistory 返回同一库位同一 SKU 的全部补货点快照（按计算先后），供历史查询。
func (w *WarehouseReplenishPoint) PointHistory(binID, sku string) []ReplenishPoint {
	w.mu.Lock()
	defer w.mu.Unlock()
	points := w.points[binSKUKeyOf(binID, sku)]
	return append([]ReplenishPoint(nil), points...)
}

// Suggestion 返回当前建议。快照过期返回 ErrPointExpired；建议量 <= 0 时
// 返回带计算明细的建议与 ErrNoReplenishment，调用方不得据此开出零数量任务。
func (w *WarehouseReplenishPoint) Suggestion(binID, sku string, at int64) (ReplenishSuggestion, error) {
	if binID == "" || sku == "" {
		return ReplenishSuggestion{}, ErrInvalidArgument
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	suggestion, _, err := w.buildSuggestionLocked(binID, sku, at)
	return suggestion, err
}

// Available 返回当前可用数量（数量账：已确认入库 - 已登记出库）。
func (w *WarehouseReplenishPoint) Available(binID, sku string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.availableLocked(binID, sku)
}

// InTransit 返回指定时刻的在途可抵扣量（在途批次 + 已释放未完结任务）。
func (w *WarehouseReplenishPoint) InTransit(binID, sku string, at int64) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.inTransitLocked(binID, sku, at)
}

// ProposeTask 按当前有效建议创建草稿任务，任务数量取当前建议量，并冻结计算依据
// （补货点/可用/在途及快照到期时间）。草稿不占容量、不限制同键多草稿；
// 建议量不足时返回 ErrNoReplenishment，不创建任何任务。
func (w *WarehouseReplenishPoint) ProposeTask(binID, sku string, at int64) (ReplenishTask, error) {
	if binID == "" || sku == "" {
		return ReplenishTask{}, ErrInvalidArgument
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	suggestion, point, err := w.buildSuggestionLocked(binID, sku, at)
	if err != nil {
		return ReplenishTask{}, err
	}
	w.nextTaskSeq++
	task := &ReplenishTask{
		TaskID:          fmt.Sprintf("RP-%06d", w.nextTaskSeq),
		BinID:           binID,
		SKU:             sku,
		Quantity:        suggestion.Quantity,
		State:           TaskProposed,
		FrozenPoint:     suggestion.Point,
		FrozenAvailable: suggestion.Available,
		FrozenInTransit: suggestion.InTransit,
		CreatedAt:       at,
		FrozenExpiresAt: point.ExpiresAt,
	}
	w.tasks[task.TaskID] = task
	w.taskOrder = append(w.taskOrder, task.TaskID)
	return *task, nil
}

// ReleaseTask 释放草稿任务：
//  1. 任务必须处于 TaskProposed，且其依据快照仍在 24 小时有效期内；
//  2. 同库位同 SKU 不得已有已释放/执行中的开放任务（否则 ErrOpenTaskExists）；
//  3. 按 单位用量×任务数量 检查目标库位剩余体积/承重，任一不足返回 ErrCapacityExceeded；
//  4. 检查与预占在同一临界区原子完成：失败不留预占、不改变任务状态；
//  5. 成功后冻结数量与计算依据，建立 Held 容量预占，任务转 TaskReleased。
//
// 释放后需求窗口或库存变化只影响下一轮建议，绝不改写本任务数量。
func (w *WarehouseReplenishPoint) ReleaseTask(taskID string, at int64) (ReplenishTask, error) {
	if taskID == "" {
		return ReplenishTask{}, ErrInvalidArgument
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	task := w.tasks[taskID]
	if task == nil {
		return ReplenishTask{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	if task.State != TaskProposed {
		return *task, fmt.Errorf("%w: task %s state=%v", ErrTaskState, taskID, task.State)
	}
	if task.FrozenExpiresAt != 0 && at > task.FrozenExpiresAt {
		return *task, ErrPointExpired
	}
	if active := w.activeTaskLocked(task.BinID, task.SKU, task.TaskID); active != nil {
		return *task, fmt.Errorf("%w: %s/%s already has task %s",
			ErrOpenTaskExists, task.BinID, task.SKU, active.TaskID)
	}

	unitVolume, unitWeight := w.unitUsageLocked(task.SKU)
	needVolume := task.Quantity * unitVolume
	needWeight := task.Quantity * unitWeight

	var totalVolume, totalWeight, usedVolume, usedWeight, reservedVolume, reservedWeight int
	bin := w.bins[task.BinID]
	if bin != nil {
		totalVolume = bin.TotalVolume
		totalWeight = bin.TotalWeight
		usedVolume = bin.UsedVolume
		usedWeight = bin.UsedWeight
		reservedVolume = bin.ReservedVolume
		reservedWeight = bin.ReservedWeight
	}
	remainingVolume := totalVolume - usedVolume - reservedVolume
	remainingWeight := totalWeight - usedWeight - reservedWeight
	if needVolume > remainingVolume || needWeight > remainingWeight {
		return *task, fmt.Errorf("%w: bin %s need volume/weight=(%d,%d), remaining=(%d,%d)",
			ErrCapacityExceeded, task.BinID, needVolume, needWeight, remainingVolume, remainingWeight)
	}

	// 所有校验通过后才提交：计数器、预占记录、任务状态一次性变更。
	if bin == nil {
		bin = &BinCapacity{}
		w.bins[task.BinID] = bin
	}
	bin.ReservedVolume += needVolume
	bin.ReservedWeight += needWeight
	w.reservations[taskID] = &CapacityReservation{
		TaskID: taskID,
		BinID:  task.BinID,
		Volume: needVolume,
		Weight: needWeight,
		State:  ReservationHeld,
	}
	task.ReservedVolume = needVolume
	task.ReservedWeight = needWeight
	task.State = TaskReleased
	task.ReleasedAt = at
	return *task, nil
}

// StartTask 将已释放任务转为执行中；预占继续保持 Held。
func (w *WarehouseReplenishPoint) StartTask(taskID string, at int64) (ReplenishTask, error) {
	if taskID == "" {
		return ReplenishTask{}, ErrInvalidArgument
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	task := w.tasks[taskID]
	if task == nil {
		return ReplenishTask{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	if task.State != TaskReleased {
		return *task, fmt.Errorf("%w: task %s state=%v, want released", ErrTaskState, taskID, task.State)
	}
	task.State = TaskExecuting
	return *task, nil
}

// CompleteTask 按实际入库体积/承重结算预占：
//   - 归还（核销）原 Held 预占的计划量，库位 Used 增加实际入库量；
//   - 预占记录转为 Consumed 并保留原计划值，实际与计划的差额写入 CapacitySettlement 可查；
//   - 任务转 Completed，数量始终保持释放时冻结值。
func (w *WarehouseReplenishPoint) CompleteTask(taskID string, actualVolume, actualWeight int, at int64) (ReplenishTask, error) {
	if taskID == "" {
		return ReplenishTask{}, ErrInvalidArgument
	}
	if actualVolume < 0 || actualWeight < 0 {
		return ReplenishTask{}, fmt.Errorf("%w: actual volume/weight must be non-negative", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	task := w.tasks[taskID]
	if task == nil {
		return ReplenishTask{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	if task.State != TaskReleased && task.State != TaskExecuting {
		return *task, fmt.Errorf("%w: task %s state=%v cannot complete", ErrTaskState, taskID, task.State)
	}
	reservation := w.reservations[taskID]
	if reservation == nil {
		return *task, fmt.Errorf("%w: task %s", ErrReservationMiss, taskID)
	}
	if reservation.State != ReservationHeld {
		return *task, fmt.Errorf("%w: reservation %s state=%v", ErrTaskState, taskID, reservation.State)
	}

	plannedVolume, plannedWeight := reservation.Volume, reservation.Weight
	if bin := w.bins[task.BinID]; bin != nil {
		bin.ReservedVolume -= plannedVolume
		bin.ReservedWeight -= plannedWeight
		bin.UsedVolume += actualVolume
		bin.UsedWeight += actualWeight
	}
	reservation.State = ReservationConsumed
	w.settlements = append(w.settlements, CapacitySettlement{
		TaskID:        taskID,
		BinID:         task.BinID,
		SKU:           task.SKU,
		PlannedVolume: plannedVolume,
		PlannedWeight: plannedWeight,
		ActualVolume:  actualVolume,
		ActualWeight:  actualWeight,
		DiffVolume:    actualVolume - plannedVolume,
		DiffWeight:    actualWeight - plannedWeight,
		At:            at,
	})
	task.State = TaskCompleted
	return *task, nil
}

// CancelTask 取消任务并归还全部容量预占：
//   - 草稿任务直接转 Cancelled（本就没有预占）；
//   - 已释放/执行中任务把 Held 预占全额从库位 Reserved 扣回，预占记录转 Released；
//   - 已取消/已完成/已合并的任务不可再取消。
func (w *WarehouseReplenishPoint) CancelTask(taskID string, at int64) (ReplenishTask, error) {
	if taskID == "" {
		return ReplenishTask{}, ErrInvalidArgument
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	task := w.tasks[taskID]
	if task == nil {
		return ReplenishTask{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	switch task.State {
	case TaskCancelled:
		return *task, fmt.Errorf("%w: task %s already cancelled", ErrTaskState, taskID)
	case TaskCompleted, TaskMerged:
		return *task, fmt.Errorf("%w: task %s terminal state=%v cannot cancel", ErrTaskState, taskID, task.State)
	case TaskProposed:
		task.State = TaskCancelled
		return *task, nil
	case TaskReleased, TaskExecuting:
		reservation := w.reservations[taskID]
		if reservation != nil && reservation.State == ReservationHeld {
			if bin := w.bins[task.BinID]; bin != nil {
				bin.ReservedVolume -= reservation.Volume
				bin.ReservedWeight -= reservation.Weight
			}
			reservation.State = ReservationReleased
		}
		task.State = TaskCancelled
		return *task, nil
	default:
		return *task, fmt.Errorf("%w: task %s unknown state=%v", ErrTaskState, taskID, task.State)
	}
}

// MergeTasks 合并同一 SKU 的开放任务（草稿/已释放/执行中均可）：
//   - 数量求和，生成一条新的合并任务，原任务全部转 TaskMerged；
//   - 仅允许同一 SKU；重复 ID、不存在或已终结的任务拒绝；
//   - 若来源含已释放任务，先归还各源预占，再按合并数量×单位用量在目标库位
//     原子重算一条预占，不重复占用容量；容量不足或目标键已有集合外开放任务时整体拒绝。
//
// 合并任务的目标库位取第一个来源任务的库位，合并明细写入 MergeRecord 可查。
func (w *WarehouseReplenishPoint) MergeTasks(taskIDs []string, at int64) (ReplenishTask, error) {
	if len(taskIDs) < 2 {
		return ReplenishTask{}, fmt.Errorf("%w: merge requires at least two tasks", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()

	seen := make(map[string]struct{}, len(taskIDs))
	sources := make([]*ReplenishTask, 0, len(taskIDs))
	sku := ""
	for _, taskID := range taskIDs {
		if taskID == "" {
			return ReplenishTask{}, ErrInvalidArgument
		}
		if _, duplicated := seen[taskID]; duplicated {
			return ReplenishTask{}, fmt.Errorf("%w: duplicate task id %s", ErrInvalidArgument, taskID)
		}
		seen[taskID] = struct{}{}
		task := w.tasks[taskID]
		if task == nil {
			return ReplenishTask{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
		}
		if task.State != TaskProposed && task.State != TaskReleased && task.State != TaskExecuting {
			return ReplenishTask{}, fmt.Errorf("%w: task %s state=%v is not mergeable", ErrTaskState, taskID, task.State)
		}
		if sku == "" {
			sku = task.SKU
		} else if task.SKU != sku {
			return ReplenishTask{}, fmt.Errorf("%w: merge only allows tasks of the same SKU", ErrInvalidArgument)
		}
		sources = append(sources, task)
	}

	totalQuantity := 0
	hasActiveSource := false
	for _, source := range sources {
		totalQuantity += source.Quantity
		if source.State == TaskReleased || source.State == TaskExecuting {
			hasActiveSource = true
		}
	}
	mergedBinID := sources[0].BinID
	unitVolume, unitWeight := w.unitUsageLocked(sku)
	needVolume := totalQuantity * unitVolume
	needWeight := totalQuantity * unitWeight

	type heldReservation struct {
		reservation *CapacityReservation
		bin         *BinCapacity
	}
	helds := make([]heldReservation, 0)

	if hasActiveSource {
		for _, source := range sources {
			if source.State != TaskReleased && source.State != TaskExecuting {
				continue
			}
			reservation := w.reservations[source.TaskID]
			if reservation == nil || reservation.State != ReservationHeld {
				return ReplenishTask{}, fmt.Errorf("%w: task %s has no held reservation", ErrReservationMiss, source.TaskID)
			}
			bin := w.bins[source.BinID]
			if bin == nil {
				return ReplenishTask{}, fmt.Errorf("%w: bin %s", ErrBinNotFound, source.BinID)
			}
			helds = append(helds, heldReservation{reservation: reservation, bin: bin})
		}

		// 合并目标库位上、来自被合并源任务的预占会先归还，按归还后的余量校验新预占。
		targetBin := w.bins[mergedBinID]
		var releasedOnTargetVolume, releasedOnTargetWeight int
		for _, held := range helds {
			if held.bin == targetBin {
				releasedOnTargetVolume += held.reservation.Volume
				releasedOnTargetWeight += held.reservation.Weight
			}
		}
		if targetBin != nil {
			remainingVolume := targetBin.TotalVolume - targetBin.UsedVolume -
				(targetBin.ReservedVolume - releasedOnTargetVolume)
			remainingWeight := targetBin.TotalWeight - targetBin.UsedWeight -
				(targetBin.ReservedWeight - releasedOnTargetWeight)
			if needVolume > remainingVolume || needWeight > remainingWeight {
				return ReplenishTask{}, fmt.Errorf("%w: merged task need=(%d,%d), target remaining=(%d,%d)",
					ErrCapacityExceeded, needVolume, needWeight, remainingVolume, remainingWeight)
			}
		} else if needVolume > 0 || needWeight > 0 {
			return ReplenishTask{}, fmt.Errorf("%w: target bin %s", ErrCapacityExceeded, mergedBinID)
		}

		// 目标键上不允许存在合并集合之外的开放任务。
		for _, task := range w.tasks {
			if _, inMerge := seen[task.TaskID]; inMerge {
				continue
			}
			if task.BinID == mergedBinID && task.SKU == sku &&
				(task.State == TaskReleased || task.State == TaskExecuting) {
				return ReplenishTask{}, fmt.Errorf("%w: %s/%s has task %s outside merge",
					ErrOpenTaskExists, mergedBinID, sku, task.TaskID)
			}
		}
	}

	// 提交：归还全部源预占（计数器与预占状态）。
	for _, held := range helds {
		held.bin.ReservedVolume -= held.reservation.Volume
		held.bin.ReservedWeight -= held.reservation.Weight
		held.reservation.State = ReservationReleased
	}

	w.nextTaskSeq++
	merged := &ReplenishTask{
		TaskID:          fmt.Sprintf("RP-%06d", w.nextTaskSeq),
		BinID:           mergedBinID,
		SKU:             sku,
		Quantity:        totalQuantity,
		State:           TaskProposed,
		FrozenPoint:     sources[0].FrozenPoint,
		FrozenAvailable: sources[0].FrozenAvailable,
		FrozenInTransit: sources[0].FrozenInTransit,
		CreatedAt:       at,
		FrozenExpiresAt: sources[0].FrozenExpiresAt,
	}
	if hasActiveSource {
		merged.State = TaskReleased
		merged.ReleasedAt = at
		merged.ReservedVolume = needVolume
		merged.ReservedWeight = needWeight
		bin := w.bins[mergedBinID]
		if bin == nil {
			bin = &BinCapacity{}
			w.bins[mergedBinID] = bin
		}
		bin.ReservedVolume += needVolume
		bin.ReservedWeight += needWeight
		w.reservations[merged.TaskID] = &CapacityReservation{
			TaskID: merged.TaskID,
			BinID:  mergedBinID,
			Volume: needVolume,
			Weight: needWeight,
			State:  ReservationHeld,
		}
	}

	w.tasks[merged.TaskID] = merged
	w.taskOrder = append(w.taskOrder, merged.TaskID)
	for _, source := range sources {
		source.State = TaskMerged
	}
	w.merges = append(w.merges, MergeRecord{
		MergedTaskID:  merged.TaskID,
		SourceTaskIDs: append([]string(nil), taskIDs...),
		SKU:           sku,
		BinID:         mergedBinID,
		Quantity:      totalQuantity,
		At:            at,
	})
	return *merged, nil
}

// Task 按 ID 查询任务副本。
func (w *WarehouseReplenishPoint) Task(taskID string) (ReplenishTask, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	task := w.tasks[taskID]
	if task == nil {
		return ReplenishTask{}, fmt.Errorf("%w: %s", ErrTaskNotFound, taskID)
	}
	return *task, nil
}

// Reservation 按任务 ID 查询容量预占副本。
func (w *WarehouseReplenishPoint) Reservation(taskID string) (CapacityReservation, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	reservation := w.reservations[taskID]
	if reservation == nil {
		return CapacityReservation{}, fmt.Errorf("%w: task %s", ErrReservationMiss, taskID)
	}
	return *reservation, nil
}

// Reservations 返回全部容量预占记录副本（含 Held/Consumed/Released），供对账。
func (w *WarehouseReplenishPoint) Reservations() []CapacityReservation {
	w.mu.Lock()
	defer w.mu.Unlock()
	result := make([]CapacityReservation, 0, len(w.reservations))
	for _, taskID := range w.taskOrder {
		if reservation := w.reservations[taskID]; reservation != nil {
			result = append(result, *reservation)
		}
	}
	// 合并任务等也在 taskOrder 中；兜底把不在顺序表里的预占补上。
	listed := make(map[string]struct{}, len(result))
	for _, reservation := range result {
		listed[reservation.TaskID] = struct{}{}
	}
	for taskID, reservation := range w.reservations {
		if _, ok := listed[taskID]; !ok {
			result = append(result, *reservation)
		}
	}
	return result
}

// BinUsage 返回库位容量台账副本（总量/已用/已预占）。
func (w *WarehouseReplenishPoint) BinUsage(binID string) (BinCapacity, error) {
	if binID == "" {
		return BinCapacity{}, ErrInvalidArgument
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	bin := w.bins[binID]
	if bin == nil {
		return BinCapacity{}, fmt.Errorf("%w: %s", ErrBinNotFound, binID)
	}
	return *bin, nil
}

// OpenTask 返回同库位同 SKU 的开放任务：优先返回已释放/执行中的任务，
// 否则返回最近的草稿任务；没有任何非终结任务时返回 false。
func (w *WarehouseReplenishPoint) OpenTask(binID, sku string) (ReplenishTask, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var draft *ReplenishTask
	for _, taskID := range w.taskOrder {
		task := w.tasks[taskID]
		if task == nil || task.BinID != binID || task.SKU != sku {
			continue
		}
		if task.State == TaskReleased || task.State == TaskExecuting {
			return *task, true
		}
		if task.State == TaskProposed && draft == nil {
			draft = task
		}
	}
	if draft != nil {
		return *draft, true
	}
	return ReplenishTask{}, false
}

// ActiveTasks 返回同库位同 SKU 所有已释放/执行中的任务副本（正常至多一条）。
func (w *WarehouseReplenishPoint) ActiveTasks(binID, sku string) []ReplenishTask {
	w.mu.Lock()
	defer w.mu.Unlock()
	result := make([]ReplenishTask, 0, 1)
	for _, taskID := range w.taskOrder {
		task := w.tasks[taskID]
		if task == nil || task.BinID != binID || task.SKU != sku {
			continue
		}
		if task.State == TaskReleased || task.State == TaskExecuting {
			result = append(result, *task)
		}
	}
	return result
}

// Settlement 按任务 ID 查询完成结算差额记录。
func (w *WarehouseReplenishPoint) Settlement(taskID string) (CapacitySettlement, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, settlement := range w.settlements {
		if settlement.TaskID == taskID {
			return settlement, nil
		}
	}
	return CapacitySettlement{}, fmt.Errorf("%w: task %s has no settlement", ErrTaskNotFound, taskID)
}

// Settlements 返回全部容量差额处理记录。
func (w *WarehouseReplenishPoint) Settlements() []CapacitySettlement {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]CapacitySettlement(nil), w.settlements...)
}

// SafetyAllocations 返回某 SKU 在各库位的安全库存分摊/快照留痕。
func (w *WarehouseReplenishPoint) SafetyAllocations(sku string) []SafetyAllocation {
	w.mu.Lock()
	defer w.mu.Unlock()
	result := make([]SafetyAllocation, 0)
	for _, allocation := range w.allocations {
		if allocation.SKU == sku {
			result = append(result, allocation)
		}
	}
	return result
}

// AllAllocations 返回全部安全库存分摊记录。
func (w *WarehouseReplenishPoint) AllAllocations() []SafetyAllocation {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]SafetyAllocation(nil), w.allocations...)
}

// MergeRecords 返回全部合并记录。
func (w *WarehouseReplenishPoint) MergeRecords() []MergeRecord {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]MergeRecord(nil), w.merges...)
}

// SetSharedSafetyStock 登记同一 SKU 跨多库位共享的安全库存池，按库位均摊
// （不能整除时余数按 binIDs 顺序每个库位加 1），返回分摊份额；
// 各库位 ComputePoint 时传入的 safetyStock 即对应份额，分摊过程可通过
// SafetyAllocations 与 SafetyStockPool 查询。
func (w *WarehouseReplenishPoint) SetSharedSafetyStock(sku string, total int, binIDs []string) (map[string]int, error) {
	if sku == "" || total < 0 || len(binIDs) == 0 {
		return nil, fmt.Errorf("%w: shared safety stock requires sku, non-negative total and bins", ErrInvalidArgument)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	shares := make(map[string]int, len(binIDs))
	base := total / len(binIDs)
	remainder := total % len(binIDs)
	for index, binID := range binIDs {
		if binID == "" {
			return nil, fmt.Errorf("%w: empty bin id", ErrInvalidArgument)
		}
		share := base
		if index < remainder {
			share++
		}
		shares[binID] = share
	}
	w.pools[sku] = &SafetyStockPool{
		SKU:    sku,
		Total:  total,
		BinIDs: append([]string(nil), binIDs...),
		Shares: shares,
	}
	return shares, nil
}

// SafetyStockPool 查询共享安全库存池及其分摊份额。
func (w *WarehouseReplenishPoint) SafetyStockPool(sku string) (SafetyStockPool, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	pool := w.pools[sku]
	if pool == nil {
		return SafetyStockPool{}, false
	}
	copied := *pool
	copied.BinIDs = append([]string(nil), pool.BinIDs...)
	copied.Shares = make(map[string]int, len(pool.Shares))
	for binID, share := range pool.Shares {
		copied.Shares[binID] = share
	}
	return copied, true
}

// Snapshot 导出全部台账的 JSON 快照（任务、预占、快照历史、出入库记录、
// 结算差额、分摊与合并记录），可通过 Restore 在新实例恢复且三本账一致。
func (w *WarehouseReplenishPoint) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	dto := snapshotDTO{
		Version:      1,
		NextTaskSeq:  w.nextTaskSeq,
		Bins:         w.bins,
		Profiles:     w.profiles,
		Receipts:     append([]stockReceipt(nil), w.receipts...),
		Consumptions: append([]stockConsumption(nil), w.consumptions...),
		Inbounds:     append([]inboundBatch(nil), w.inbounds...),
		Tasks:        make([]ReplenishTask, 0, len(w.taskOrder)),
		Reservations: make([]CapacityReservation, 0, len(w.reservations)),
		Settlements:  append([]CapacitySettlement(nil), w.settlements...),
		Allocations:  append([]SafetyAllocation(nil), w.allocations...),
		Merges:       append([]MergeRecord(nil), w.merges...),
		TaskOrder:    append([]string(nil), w.taskOrder...),
		Pools:        make([]SafetyStockPool, 0, len(w.pools)),
	}

	pointKeys := make([]binSKUKey, 0, len(w.points))
	for key := range w.points {
		pointKeys = append(pointKeys, key)
	}
	sort.Slice(pointKeys, func(i, j int) bool {
		if pointKeys[i].BinID != pointKeys[j].BinID {
			return pointKeys[i].BinID < pointKeys[j].BinID
		}
		return pointKeys[i].SKU < pointKeys[j].SKU
	})
	for _, key := range pointKeys {
		dto.Points = append(dto.Points, w.points[key]...)
	}

	for _, taskID := range w.taskOrder {
		if task := w.tasks[taskID]; task != nil {
			dto.Tasks = append(dto.Tasks, *task)
		}
	}
	for _, reservation := range w.reservations {
		dto.Reservations = append(dto.Reservations, *reservation)
	}
	for _, pool := range w.pools {
		dto.Pools = append(dto.Pools, *pool)
	}

	data, err := json.Marshal(dto)
	if err != nil {
		return nil, fmt.Errorf("snapshot marshal: %w", err)
	}
	return data, nil
}

// Restore 从 Snapshot 数据重建状态。恢复后以 Held 预占记录为准重建库位
// Reserved 计数器，保证任务状态、容量预占与在途量（由记录派生）一致。
func (w *WarehouseReplenishPoint) Restore(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	var dto snapshotDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return fmt.Errorf("%w: invalid snapshot data: %v", ErrInvalidArgument, err)
	}

	w.bins = make(map[string]*BinCapacity, len(dto.Bins))
	for binID, bin := range dto.Bins {
		if bin == nil {
			continue
		}
		copied := *bin
		w.bins[binID] = &copied
	}
	w.profiles = make(map[string]SKUProfile, len(dto.Profiles))
	for sku, profile := range dto.Profiles {
		w.profiles[sku] = profile
	}
	w.receipts = append([]stockReceipt(nil), dto.Receipts...)
	w.consumptions = append([]stockConsumption(nil), dto.Consumptions...)
	w.inbounds = append([]inboundBatch(nil), dto.Inbounds...)

	w.points = make(map[binSKUKey][]ReplenishPoint)
	for _, point := range dto.Points {
		key := binSKUKeyOf(point.BinID, point.SKU)
		w.points[key] = append(w.points[key], point)
	}

	w.tasks = make(map[string]*ReplenishTask, len(dto.Tasks))
	for index := range dto.Tasks {
		task := dto.Tasks[index]
		w.tasks[task.TaskID] = &task
	}
	w.taskOrder = append([]string(nil), dto.TaskOrder...)
	for _, task := range dto.Tasks {
		if _, ok := w.tasks[task.TaskID]; !ok {
			w.taskOrder = append(w.taskOrder, task.TaskID)
		}
	}

	w.reservations = make(map[string]*CapacityReservation, len(dto.Reservations))
	for index := range dto.Reservations {
		reservation := dto.Reservations[index]
		w.reservations[reservation.TaskID] = &reservation
	}

	w.settlements = append([]CapacitySettlement(nil), dto.Settlements...)
	w.allocations = append([]SafetyAllocation(nil), dto.Allocations...)
	w.merges = append([]MergeRecord(nil), dto.Merges...)
	w.pools = make(map[string]*SafetyStockPool, len(dto.Pools))
	for index := range dto.Pools {
		pool := dto.Pools[index]
		w.pools[pool.SKU] = &pool
	}
	w.nextTaskSeq = dto.NextTaskSeq

	// 容量账对账：预占计数器只由 Held 预占记录派生，避免快照计数漂移。
	for _, bin := range w.bins {
		bin.ReservedVolume = 0
		bin.ReservedWeight = 0
	}
	for _, reservation := range w.reservations {
		if reservation.State != ReservationHeld {
			continue
		}
		if bin := w.bins[reservation.BinID]; bin != nil {
			bin.ReservedVolume += reservation.Volume
			bin.ReservedWeight += reservation.Weight
		}
	}
	return nil
}
