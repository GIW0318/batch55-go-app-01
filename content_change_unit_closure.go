package task

import "errors"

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

// ContentChangeUnitClosure 管理变更单元依赖图与发布批次。
type ContentChangeUnitClosure struct {
	maxUnitsPerBatch int
}

// NewContentChangeUnitClosure 创建变更单元管理器。
func NewContentChangeUnitClosure(maxUnitsPerBatch int) *ContentChangeUnitClosure {
	return &ContentChangeUnitClosure{maxUnitsPerBatch: maxUnitsPerBatch}
}

// CreateUnit 新建一个草稿单元。
func (c *ContentChangeUnitClosure) CreateUnit(unitID string) error {
	return ErrNotImplemented
}

// DeclareDependency 声明 unitID 依赖 dependsOn。
func (c *ContentChangeUnitClosure) DeclareDependency(unitID, dependsOn string) error {
	return ErrNotImplemented
}

// DiscardUnit 丢弃一个草稿单元。
func (c *ContentChangeUnitClosure) DiscardUnit(unitID string) error {
	return ErrNotImplemented
}

// SelectUnits 建立或追加发布批次的单元选择。
func (c *ContentChangeUnitClosure) SelectUnits(batchID string, unitIDs []string) (PublishBatch, error) {
	return PublishBatch{}, ErrNotImplemented
}

// Validate 计算批次的依赖缺口。
func (c *ContentChangeUnitClosure) Validate(batchID string) (ValidationResult, error) {
	return ValidationResult{}, ErrNotImplemented
}

// Confirm 确认批次并声明补齐模式。
func (c *ContentChangeUnitClosure) Confirm(batchID, mode string) (ConfirmResult, error) {
	return ConfirmResult{}, ErrNotImplemented
}

// Apply 应用已确认批次。
func (c *ContentChangeUnitClosure) Apply(batchID string) (ApplyResult, error) {
	return ApplyResult{}, ErrNotImplemented
}

// Cancel 取消未应用的批次。
func (c *ContentChangeUnitClosure) Cancel(batchID string) error {
	return ErrNotImplemented
}

// OnlineVersion 返回当前线上版本。
func (c *ContentChangeUnitClosure) OnlineVersion() int {
	return 0
}

// UnitStatus 返回单元状态。
func (c *ContentChangeUnitClosure) UnitStatus(unitID string) (string, error) {
	return "", ErrNotImplemented
}

// BatchStatus 返回批次状态。
func (c *ContentChangeUnitClosure) BatchStatus(batchID string) (string, error) {
	return "", ErrNotImplemented
}

// ExportSnapshot 导出单元状态、依赖边与线上版本。
func (c *ContentChangeUnitClosure) ExportSnapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// RestoreSnapshot 从快照恢复。
func (c *ContentChangeUnitClosure) RestoreSnapshot(data []byte) error {
	return ErrNotImplemented
}
