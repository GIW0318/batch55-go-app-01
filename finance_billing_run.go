package task

import "errors"

// 账单批次、版本与发送链路的错误码。
var (
	ErrNotImplemented      = errors.New("not implemented")
	ErrBatchNotFound       = errors.New("batch not found")
	ErrVersionNotFound     = errors.New("version not found")
	ErrBatchNotCalculating = errors.New("batch not calculating")
	ErrReviewRequired      = errors.New("review required")
	ErrVersionNotDraft     = errors.New("version not draft")
	ErrVersionNotCurrent   = errors.New("version not current")
	ErrVersionAlreadySent  = errors.New("version already sent")
	ErrVersionVoided       = errors.New("version voided")
	ErrNoCurrentVersion    = errors.New("no current version")
	ErrCreditOnUnsent      = errors.New("credit requires sent version")
	ErrInvalidLine         = errors.New("invalid bill line")
	ErrInvalidState        = errors.New("invalid state")
)

// 版本状态。
const (
	VersionDraft      = "draft"
	VersionCurrent    = "current"
	VersionSent       = "sent_readonly"
	VersionVoided     = "voided"
	VersionSuperseded = "superseded"
)

// 批次状态。
const (
	BatchDraft         = "draft"
	BatchCalculating   = "calculating"
	BatchPendingReview = "pending_review"
	BatchEffective     = "effective"
)

// BillLine 是一条账单行。
type BillLine struct {
	LineID      string
	Description string
	Amount      int64
}

// BillVersion 是一个账单版本。
type BillVersion struct {
	ID         string
	BatchID    string
	Period     string
	Number     int
	Status     string
	Lines      []BillLine
	SnapshotAt int64
}

// BillingBatch 是一个账期账单批次。
type BillingBatch struct {
	ID               string
	Period           string
	Status           string
	CurrentVersionID string
	VersionCount     int
}

// CreditAdjustment 是已发送账单上的贷项调整。
type CreditAdjustment struct {
	ID     string
	Amount int64
	Reason string
}

// SentBill 是已发送账单的只读视图。
type SentBill struct {
	VersionID string
	Period    string
	Status    string
	Lines     []BillLine
	Credits   []CreditAdjustment
}

// ActivationResult 是一次版本激活的结果。
type ActivationResult struct {
	Version          BillVersion
	VoidedVersionID  string
	CurrentVersionID string
}

// FinanceBillingRun 管理账期账单批次、版本与发送标记。
type FinanceBillingRun struct{}

// NewFinanceBillingRun 创建账期账单管理器。
func NewFinanceBillingRun() *FinanceBillingRun {
	return &FinanceBillingRun{}
}

// CreateBatch 创建账单批次。
func (f *FinanceBillingRun) CreateBatch(batchID, period string) (BillingBatch, error) {
	return BillingBatch{}, ErrNotImplemented
}

// Calculate 计算账单并生成草稿版本。
func (f *FinanceBillingRun) Calculate(batchID string, lines []BillLine) (BillVersion, error) {
	return BillVersion{}, ErrNotImplemented
}

// SubmitReview 提交批次复核。
func (f *FinanceBillingRun) SubmitReview(batchID string) error {
	return ErrNotImplemented
}

// ActivateVersion 激活一个草稿版本。
func (f *FinanceBillingRun) ActivateVersion(batchID, versionID string) (ActivationResult, error) {
	return ActivationResult{}, ErrNotImplemented
}

// MarkSent 标记当前版本已发送并冻结账单行。
func (f *FinanceBillingRun) MarkSent(batchID, versionID string) (SentBill, error) {
	return SentBill{}, ErrNotImplemented
}

// CurrentVersion 返回账期当前未发送版本。
func (f *FinanceBillingRun) CurrentVersion(period string) (BillVersion, bool, error) {
	return BillVersion{}, false, ErrNotImplemented
}

// VersionStatus 返回版本状态。
func (f *FinanceBillingRun) VersionStatus(versionID string) (string, error) {
	return "", ErrNotImplemented
}

// ExportBill 导出账单明细。
func (f *FinanceBillingRun) ExportBill(versionID string) ([]BillLine, error) {
	return nil, ErrNotImplemented
}

// AppendCredit 在已发送账单上追加贷项调整。
func (f *FinanceBillingRun) AppendCredit(versionID string, credit CreditAdjustment) (SentBill, error) {
	return SentBill{}, ErrNotImplemented
}

// Rerun 重跑批次并生成新的草稿版本。
func (f *FinanceBillingRun) Rerun(batchID string) (BillVersion, error) {
	return BillVersion{}, ErrNotImplemented
}

// CancelCalculation 取消正在计算的批次。
func (f *FinanceBillingRun) CancelCalculation(batchID string) error {
	return ErrNotImplemented
}

// BatchStatus 返回批次状态。
func (f *FinanceBillingRun) BatchStatus(batchID string) (string, error) {
	return "", ErrNotImplemented
}

// Snapshot 导出批次、版本与发送状态。
func (f *FinanceBillingRun) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore 从快照恢复。
func (f *FinanceBillingRun) Restore(data []byte) error {
	return ErrNotImplemented
}
