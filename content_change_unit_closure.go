package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

// 变更单元、依赖闭包与发布批次的错误码。
var (
	ErrNotImplemented      = errors.New("not implemented")
	ErrUnitNotFound        = errors.New("unit not found")
	ErrUnitDiscarded       = errors.New("unit discarded")
	ErrUnitPublished       = errors.New("unit published")
	ErrDependencyCycle     = errors.New("dependency cycle")
	ErrBatchNotFound       = errors.New("batch not found")
	ErrBatchNotValidated   = errors.New("batch not validated")
	ErrBatchAlreadyApplied = errors.New("batch already applied")
	ErrMissingDependencies = errors.New("missing dependencies")
	ErrModeRequired        = errors.New("completion mode required")
	ErrModeConflict        = errors.New("completion mode conflict")
	ErrBatchUnitLimit      = errors.New("batch unit limit exceeded")
	ErrInvalidBatchState   = errors.New("invalid batch state")
	ErrInvalidUnitID       = errors.New("unit id must not be empty")
	ErrBadSnapshot         = errors.New("invalid closure snapshot")
)

// 单元状态。
const (
	UnitDraft     = "draft"
	UnitSelected  = "selected"
	UnitPublished = "published"
	UnitDiscarded = "discarded"
)

// 批次状态。
const (
	BatchDraft     = "draft"
	BatchValidated = "validated"
	BatchConfirmed = "confirmed"
	BatchApplied   = "applied"
	BatchCancelled = "cancelled"
)

// 补齐模式。
const (
	ModeAutoComplete = "auto_complete"
	ModeExplicitSet  = "explicit_set"
)

// snapshotFormat 是快照字节的格式标识，恢复时据此识别本管理器的快照。
const snapshotFormat = "content-change-unit-closure-snapshot"

// PublishBatch 描述一次发布批次。
type PublishBatch struct {
	ID      string
	Units   []string
	Status  string
	Mode    string
	Version int
}

// ValidationResult 是闭包校验的缺口清单。
type ValidationResult struct {
	BatchID           string
	OK                bool
	DirectMissing     []string
	TransitiveMissing []string
	FinalSet          []string
}

// ConfirmResult 是确认后的最终集合。
type ConfirmResult struct {
	BatchID  string
	Mode     string
	FinalSet []string
	Status   string
}

// ApplyResult 是发布应用的结果。
type ApplyResult struct {
	BatchID        string
	PublishedUnits []string
	Version        int
	Status         string
}

// unitRecord 是变更单元的内部状态；Deps 保存直接依赖边（unitID -> dependsOn）。
type unitRecord struct {
	ID      string   `json:"id"`
	Status  string   `json:"status"`
	Deps    []string `json:"deps"`
	BatchID string   `json:"batch_id,omitempty"`
}

// appliedRecord 缓存批次首次应用的结果，保证重复应用返回首次结果。
type appliedRecord struct {
	BatchID        string   `json:"batch_id"`
	PublishedUnits []string `json:"published_units"`
	Version        int      `json:"version"`
	Status         string   `json:"status"`
}

// batchRecord 是发布批次的内部状态。FinalSet 在 Confirm 时冻结，Apply 只使用它。
type batchRecord struct {
	ID       string         `json:"id"`
	Units    []string       `json:"units"`
	Status   string         `json:"status"`
	Mode     string         `json:"mode,omitempty"`
	FinalSet []string       `json:"final_set,omitempty"`
	Reviewed bool           `json:"reviewed,omitempty"`
	Version  int            `json:"version,omitempty"`
	Applied  *appliedRecord `json:"applied,omitempty"`
}

// snapshotEnvelope 覆盖单元状态、依赖边、批次状态与线上版本。
type snapshotEnvelope struct {
	Format           string        `json:"format"`
	SchemaVersion    int           `json:"schema_version"`
	MaxUnitsPerBatch int           `json:"max_units_per_batch"`
	OnlineVersion    int           `json:"online_version"`
	Units            []unitRecord  `json:"units"`
	Batches          []batchRecord `json:"batches"`
}

// closureAnalysis 是一次依赖闭包分析的确定性结果。所有切片均按标识排序，
// 因此同一批次重复校验或校验与确认之间的口径完全稳定。
type closureAnalysis struct {
	roots      []string
	closure    []string
	direct     []string
	transitive []string
	satisfied  []string
	blocked    []string
}

// ContentChangeUnitClosure 管理变更单元依赖图与发布批次。
type ContentChangeUnitClosure struct {
	mu               sync.Mutex
	maxUnitsPerBatch int
	onlineVersion    int
	units            map[string]*unitRecord
	batches          map[string]*batchRecord
}

// NewContentChangeUnitClosure 创建变更单元管理器。maxUnitsPerBatch 是单批
// 去重后允许的最大单元数；确认、应用与快照恢复共用同一把临界区锁。
func NewContentChangeUnitClosure(maxUnitsPerBatch int) *ContentChangeUnitClosure {
	return &ContentChangeUnitClosure{
		maxUnitsPerBatch: maxUnitsPerBatch,
		units:            make(map[string]*unitRecord),
		batches:          make(map[string]*batchRecord),
	}
}

// CreateUnit 新建一个草稿单元；标识为空或重复时返回错误。
func (c *ContentChangeUnitClosure) CreateUnit(unitID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if unitID == "" {
		return ErrInvalidUnitID
	}
	if _, exists := c.units[unitID]; exists {
		return fmt.Errorf("unit %q already exists", unitID)
	}
	c.units[unitID] = &unitRecord{
		ID:     unitID,
		Status: UnitDraft,
		Deps:   []string{},
	}
	return nil
}

// DeclareDependency 声明 unitID 直接依赖 dependsOn。两端必须存在；自依赖或
// 加入该边会形成环时返回 ErrDependencyCycle，且不会写入这条边。
func (c *ContentChangeUnitClosure) DeclareDependency(unitID, dependsOn string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if unitID == "" || dependsOn == "" {
		return ErrUnitNotFound
	}
	unit, ok := c.units[unitID]
	if !ok {
		return ErrUnitNotFound
	}
	if _, ok := c.units[dependsOn]; !ok {
		return ErrUnitNotFound
	}
	if unitID == dependsOn {
		return ErrDependencyCycle
	}
	for _, dep := range unit.Deps {
		if dep == dependsOn {
			return nil
		}
	}
	// 已发布单元是只读的，不能再追加依赖边；其上游（已发布依赖）则允许被新草稿引用。
	if unit.Status == UnitPublished {
		return ErrUnitPublished
	}
	// 新边 unitID -> dependsOn 成环，当且仅当当前图中已存在 dependsOn -> unitID 的路径。
	if c.reachesLocked(dependsOn, unitID) {
		return ErrDependencyCycle
	}
	unit.Deps = append(unit.Deps, dependsOn)
	return nil
}

// DiscardUnit 丢弃一个草稿单元。已发布单元只读不可丢弃；正被未应用批次占用
// 的选中单元需先取消对应批次。丢弃记录与依赖边保留在图中，供闭包分析留痕。
func (c *ContentChangeUnitClosure) DiscardUnit(unitID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	unit, ok := c.units[unitID]
	if !ok {
		return ErrUnitNotFound
	}
	switch unit.Status {
	case UnitDiscarded:
		return nil
	case UnitPublished:
		return ErrUnitPublished
	case UnitSelected:
		return ErrInvalidBatchState
	default:
		unit.Status = UnitDiscarded
		return nil
	}
}

// SelectUnits 建立批次或向草稿/已校验批次追加选择。返回的批次单元按选择顺序
// 去重；超上限、单元不存在、已发布或已丢弃时整体拒绝，不产生半批写入。
func (c *ContentChangeUnitClosure) SelectUnits(batchID string, unitIDs []string) (PublishBatch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if batchID == "" {
		return PublishBatch{}, ErrBatchNotFound
	}
	batch, exists := c.batches[batchID]
	if !exists {
		batch = &batchRecord{
			ID:     batchID,
			Units:  []string{},
			Status: BatchDraft,
		}
	} else {
		switch batch.Status {
		case BatchApplied:
			return PublishBatch{}, ErrBatchAlreadyApplied
		case BatchCancelled:
			return PublishBatch{}, ErrInvalidBatchState
		case BatchConfirmed:
			return PublishBatch{}, ErrInvalidBatchState
		}
	}

	merged := append([]string{}, batch.Units...)
	seen := make(map[string]struct{}, len(merged)+len(unitIDs))
	for _, id := range merged {
		seen[id] = struct{}{}
	}
	for _, unitID := range unitIDs {
		if unitID == "" {
			return PublishBatch{}, ErrUnitNotFound
		}
		unit, ok := c.units[unitID]
		if !ok {
			return PublishBatch{}, ErrUnitNotFound
		}
		switch unit.Status {
		case UnitPublished:
			return PublishBatch{}, ErrUnitPublished
		case UnitDiscarded:
			return PublishBatch{}, ErrUnitDiscarded
		}
		if _, duplicated := seen[unitID]; duplicated {
			continue
		}
		seen[unitID] = struct{}{}
		merged = append(merged, unitID)
	}

	if len(merged) > c.maxUnitsPerBatch {
		return PublishBatch{}, ErrBatchUnitLimit
	}

	if !exists {
		c.batches[batchID] = batch
	}
	batch.Units = merged
	for _, unitID := range batch.Units {
		unit := c.units[unitID]
		if unit != nil && unit.Status == UnitDraft {
			unit.Status = UnitSelected
			unit.BatchID = batchID
		}
	}
	return c.publishBatchLocked(batch), nil
}

// Validate 只计算缺口，绝不替调用方拒绝批次。直接缺失是勾选单元的一层直接
// 依赖；传递缺失是更远的间接上游。已发布上游按统一口径视为已满足，不进入
// 缺口清单但保留在 FinalSet 闭包中；已丢弃上游属于无法补齐的缺口。所有结果
// 切片按单元标识稳定排序，重复调用与跨方法口径保持一致。
func (c *ContentChangeUnitClosure) Validate(batchID string) (ValidationResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	batch, ok := c.batches[batchID]
	if !ok {
		return ValidationResult{}, ErrBatchNotFound
	}
	analysis := c.analyzeLocked(batch)
	if batch.Status == BatchDraft {
		batch.Status = BatchValidated
	}

	return ValidationResult{
		BatchID:           batchID,
		OK:                len(analysis.direct) == 0 && len(analysis.transitive) == 0,
		DirectMissing:     cloneStrings(analysis.direct),
		TransitiveMissing: cloneStrings(analysis.transitive),
		FinalSet:          cloneStrings(analysis.closure),
	}, nil
}

// Confirm 显式声明补齐模式并冻结最终集合。
//   - ModeExplicitSet：调用方提交的勾选集合即完整集合，闭包中仍有未满足
//     依赖时返回 ErrMissingDependencies 且不写入任何确认状态。
//   - ModeAutoComplete：系统沿依赖边补全全部未发布上游，冻结为 FinalSet 并
//     随 ConfirmResult 回传；含已丢弃上游时返回 ErrUnitDiscarded。
//
// 同一批次重复以相同模式确认是幂等的复核回执；换一种模式返回 ErrModeConflict；
// 缺模式或未知模式返回 ErrModeRequired。
func (c *ContentChangeUnitClosure) Confirm(batchID, mode string) (ConfirmResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if mode != ModeAutoComplete && mode != ModeExplicitSet {
		return ConfirmResult{}, ErrModeRequired
	}
	batch, ok := c.batches[batchID]
	if !ok {
		return ConfirmResult{}, ErrBatchNotFound
	}
	switch batch.Status {
	case BatchApplied:
		return ConfirmResult{}, ErrBatchAlreadyApplied
	case BatchCancelled:
		return ConfirmResult{}, ErrInvalidBatchState
	case BatchConfirmed:
		if batch.Mode == mode {
			return c.confirmResultLocked(batch), nil
		}
		return ConfirmResult{}, ErrModeConflict
	}

	analysis := c.analyzeLocked(batch)
	if mode == ModeExplicitSet {
		if len(analysis.direct) > 0 || len(analysis.transitive) > 0 {
			return ConfirmResult{}, ErrMissingDependencies
		}
		finalSet := sortedUnique(batch.Units)
		c.bindFinalSetLocked(batch, ModeExplicitSet, finalSet, true)
		return c.confirmResultLocked(batch), nil
	}

	if len(analysis.blocked) > 0 {
		return ConfirmResult{}, ErrUnitDiscarded
	}
	finalSet := sortedUnique(batch.Units, analysis.direct, analysis.transitive)
	c.bindFinalSetLocked(batch, ModeAutoComplete, finalSet, false)
	return c.confirmResultLocked(batch), nil
}

// ReviewFinalSet 是调用方核对自动补齐回传集合后的复核回执。它是可选的检查点：
// Confirm 回传的 FinalSet 已冻结，Apply 始终以该集合为准，不会再隐式扩大。
func (c *ContentChangeUnitClosure) ReviewFinalSet(batchID string) (ConfirmResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	batch, ok := c.batches[batchID]
	if !ok {
		return ConfirmResult{}, ErrBatchNotFound
	}
	if batch.Status != BatchConfirmed {
		return ConfirmResult{}, ErrInvalidBatchState
	}
	batch.Reviewed = true
	return c.confirmResultLocked(batch), nil
}

// Apply 应用已确认批次：线上版本恰好前进一次，最终集合中的单元转只读并成为
// 已发布单元。重复或并发应用同一批次返回首次结果，版本号不再增加。
func (c *ContentChangeUnitClosure) Apply(batchID string) (ApplyResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	batch, ok := c.batches[batchID]
	if !ok {
		return ApplyResult{}, ErrBatchNotFound
	}
	if batch.Status == BatchApplied && batch.Applied != nil {
		return cloneApplyResult(batch.Applied), nil
	}
	if batch.Status == BatchCancelled {
		return ApplyResult{}, ErrInvalidBatchState
	}
	if batch.Status != BatchConfirmed {
		return ApplyResult{}, ErrBatchNotValidated
	}
	if len(batch.FinalSet) == 0 {
		return ApplyResult{}, ErrInvalidBatchState
	}

	// 提交前整体校验，任何异常都不得产生半个版本或半批状态。
	for _, unitID := range batch.FinalSet {
		unit, exists := c.units[unitID]
		if !exists {
			return ApplyResult{}, ErrUnitNotFound
		}
		if unit.Status == UnitDiscarded {
			return ApplyResult{}, ErrUnitDiscarded
		}
	}

	published := cloneStrings(batch.FinalSet)
	for _, unitID := range published {
		unit := c.units[unitID]
		unit.Status = UnitPublished
		unit.BatchID = ""
	}
	c.onlineVersion++
	batch.Status = BatchApplied
	batch.Version = c.onlineVersion
	batch.Applied = &appliedRecord{
		BatchID:        batchID,
		PublishedUnits: cloneStrings(published),
		Version:        c.onlineVersion,
		Status:         BatchApplied,
	}
	return cloneApplyResult(batch.Applied), nil
}

// Cancel 取消尚未应用的批次：批次转为已取消，占用的单元回到草稿，依赖边原样
// 保留。已应用批次不能取消；取消后的批次不能再确认或应用。
func (c *ContentChangeUnitClosure) Cancel(batchID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	batch, ok := c.batches[batchID]
	if !ok {
		return ErrBatchNotFound
	}
	switch batch.Status {
	case BatchApplied:
		return ErrBatchAlreadyApplied
	case BatchCancelled:
		return ErrInvalidBatchState
	}

	claimed := batch.Units
	if len(batch.FinalSet) > 0 {
		claimed = batch.FinalSet
	}
	for _, unitID := range claimed {
		unit := c.units[unitID]
		if unit != nil && unit.Status == UnitSelected && unit.BatchID == batchID {
			unit.Status = UnitDraft
			unit.BatchID = ""
		}
	}
	batch.Status = BatchCancelled
	return nil
}

// OnlineVersion 返回当前线上版本。
func (c *ContentChangeUnitClosure) OnlineVersion() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.onlineVersion
}

// UnitStatus 返回单元状态；单元不存在时返回 ErrUnitNotFound。
func (c *ContentChangeUnitClosure) UnitStatus(unitID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	unit, ok := c.units[unitID]
	if !ok {
		return "", ErrUnitNotFound
	}
	return unit.Status, nil
}

// BatchStatus 返回批次状态；批次不存在时返回 ErrBatchNotFound。
func (c *ContentChangeUnitClosure) BatchStatus(batchID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	batch, ok := c.batches[batchID]
	if !ok {
		return "", ErrBatchNotFound
	}
	return batch.Status, nil
}

// ExportSnapshot 导出覆盖单元状态、依赖边、批次状态与线上版本的 JSON 快照。
func (c *ContentChangeUnitClosure) ExportSnapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	envelope := c.buildSnapshotLocked()
	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// RestoreSnapshot 从快照整体恢复：单元、依赖边、批次与线上版本一起回到快照
// 时刻，已应用批次的首次结果缓存也一并恢复。恢复在同一临界区内完成。
func (c *ContentChangeUnitClosure) RestoreSnapshot(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if envelope.Format != snapshotFormat {
		return fmt.Errorf("%w: unknown format %q", ErrBadSnapshot, envelope.Format)
	}

	units := make(map[string]*unitRecord, len(envelope.Units))
	for i := range envelope.Units {
		unit := envelope.Units[i]
		if unit.Deps == nil {
			unit.Deps = []string{}
		}
		if unit.ID == "" {
			return fmt.Errorf("%w: unit with empty id", ErrBadSnapshot)
		}
		units[unit.ID] = &unit
	}
	batches := make(map[string]*batchRecord, len(envelope.Batches))
	for i := range envelope.Batches {
		batch := envelope.Batches[i]
		if batch.Units == nil {
			batch.Units = []string{}
		}
		if batch.FinalSet == nil {
			batch.FinalSet = []string{}
		}
		batches[batch.ID] = &batch
	}

	c.units = units
	c.batches = batches
	c.onlineVersion = envelope.OnlineVersion
	if envelope.MaxUnitsPerBatch > 0 {
		c.maxUnitsPerBatch = envelope.MaxUnitsPerBatch
	}
	return nil
}

// reachesLocked 判断沿依赖边是否存在 from -> target 的路径。调用方持有锁。
func (c *ContentChangeUnitClosure) reachesLocked(from, target string) bool {
	visited := map[string]bool{from: true}
	queue := []string{from}
	for head := 0; head < len(queue); head++ {
		current := queue[head]
		if current == target {
			return true
		}
		unit := c.units[current]
		if unit == nil {
			continue
		}
		for _, dep := range unit.Deps {
			if !visited[dep] {
				visited[dep] = true
				queue = append(queue, dep)
			}
		}
	}
	return false
}

// analyzeLocked 计算批次勾选集合的依赖闭包并完成直接/传递/已满足/已丢弃分类。
// 距离按从勾选根集合出发的最短边数计：距离 1 为直接缺失，距离 >=2 为传递缺失。
// 调用方持有锁。
func (c *ContentChangeUnitClosure) analyzeLocked(batch *batchRecord) closureAnalysis {
	roots := dedupePreserve(batch.Units)
	distance := make(map[string]int, len(roots))
	queue := make([]string, 0, len(roots))
	for _, id := range roots {
		if _, seen := distance[id]; seen {
			continue
		}
		distance[id] = 0
		queue = append(queue, id)
	}

	for head := 0; head < len(queue); head++ {
		current := queue[head]
		unit := c.units[current]
		if unit == nil {
			continue
		}
		for _, dep := range unit.Deps {
			if _, seen := distance[dep]; seen {
				continue
			}
			distance[dep] = distance[current] + 1
			queue = append(queue, dep)
		}
	}

	analysis := closureAnalysis{roots: roots}
	for id, dist := range distance {
		analysis.closure = append(analysis.closure, id)
		if dist == 0 {
			continue
		}
		status := ""
		if unit := c.units[id]; unit != nil {
			status = unit.Status
		}
		switch status {
		case UnitPublished:
			// 已发布上游在线上已满足，按统一口径不计入缺口。
			analysis.satisfied = append(analysis.satisfied, id)
		case UnitDiscarded:
			analysis.blocked = append(analysis.blocked, id)
			if dist == 1 {
				analysis.direct = append(analysis.direct, id)
			} else {
				analysis.transitive = append(analysis.transitive, id)
			}
		default:
			if dist == 1 {
				analysis.direct = append(analysis.direct, id)
			} else {
				analysis.transitive = append(analysis.transitive, id)
			}
		}
	}

	sort.Strings(analysis.closure)
	sort.Strings(analysis.direct)
	sort.Strings(analysis.transitive)
	sort.Strings(analysis.satisfied)
	sort.Strings(analysis.blocked)
	return analysis
}

// bindFinalSetLocked 冻结确认边界，并把最终集合中的单元登记为批次占用
// （UnitSelected + BatchID）：占用中的单元不能被 DiscardUnit 丢弃，取消批次时
// 按归属把它们还原为草稿。调用方持有锁。
func (c *ContentChangeUnitClosure) bindFinalSetLocked(batch *batchRecord, mode string, finalSet []string, reviewed bool) {
	batch.Mode = mode
	batch.FinalSet = cloneStrings(finalSet)
	batch.Status = BatchConfirmed
	batch.Reviewed = reviewed
	for _, unitID := range batch.FinalSet {
		unit := c.units[unitID]
		if unit != nil && unit.Status == UnitDraft {
			unit.Status = UnitSelected
			unit.BatchID = batch.ID
		}
	}
}

func (c *ContentChangeUnitClosure) confirmResultLocked(batch *batchRecord) ConfirmResult {
	return ConfirmResult{
		BatchID:  batch.ID,
		Mode:     batch.Mode,
		FinalSet: cloneStrings(batch.FinalSet),
		Status:   batch.Status,
	}
}

func (c *ContentChangeUnitClosure) publishBatchLocked(batch *batchRecord) PublishBatch {
	return PublishBatch{
		ID:      batch.ID,
		Units:   cloneStrings(batch.Units),
		Status:  batch.Status,
		Mode:    batch.Mode,
		Version: batch.Version,
	}
}

func (c *ContentChangeUnitClosure) buildSnapshotLocked() snapshotEnvelope {
	unitIDs := make([]string, 0, len(c.units))
	for id := range c.units {
		unitIDs = append(unitIDs, id)
	}
	sort.Strings(unitIDs)
	units := make([]unitRecord, 0, len(unitIDs))
	for _, id := range unitIDs {
		unit := c.units[id]
		units = append(units, unitRecord{
			ID:      unit.ID,
			Status:  unit.Status,
			Deps:    cloneStrings(unit.Deps),
			BatchID: unit.BatchID,
		})
	}

	batchIDs := make([]string, 0, len(c.batches))
	for id := range c.batches {
		batchIDs = append(batchIDs, id)
	}
	sort.Strings(batchIDs)
	batches := make([]batchRecord, 0, len(batchIDs))
	for _, id := range batchIDs {
		batch := c.batches[id]
		record := batchRecord{
			ID:       batch.ID,
			Units:    cloneStrings(batch.Units),
			Status:   batch.Status,
			Mode:     batch.Mode,
			FinalSet: cloneStrings(batch.FinalSet),
			Reviewed: batch.Reviewed,
			Version:  batch.Version,
		}
		if batch.Applied != nil {
			record.Applied = &appliedRecord{
				BatchID:        batch.Applied.BatchID,
				PublishedUnits: cloneStrings(batch.Applied.PublishedUnits),
				Version:        batch.Applied.Version,
				Status:         batch.Applied.Status,
			}
		}
		batches = append(batches, record)
	}

	return snapshotEnvelope{
		Format:           snapshotFormat,
		SchemaVersion:    1,
		MaxUnitsPerBatch: c.maxUnitsPerBatch,
		OnlineVersion:    c.onlineVersion,
		Units:            units,
		Batches:          batches,
	}
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return []string{}
	}
	return append([]string{}, values...)
}

func dedupePreserve(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func sortedUnique(values ...[]string) []string {
	seen := make(map[string]struct{})
	result := []string{}
	for _, group := range values {
		for _, value := range group {
			if _, ok := seen[value]; ok {
				continue
			}
			seen[value] = struct{}{}
			result = append(result, value)
		}
	}
	sort.Strings(result)
	return result
}

func cloneApplyResult(record *appliedRecord) ApplyResult {
	return ApplyResult{
		BatchID:        record.BatchID,
		PublishedUnits: cloneStrings(record.PublishedUnits),
		Version:        record.Version,
		Status:         record.Status,
	}
}
