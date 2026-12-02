package task

import "errors"

// 促销码批次、分配单与核销链路的错误码。
var (
	ErrNotImplemented         = errors.New("not implemented")
	ErrBatchNotFound          = errors.New("batch not found")
	ErrBatchNotActive         = errors.New("batch not active")
	ErrBatchRevoked           = errors.New("batch revoked")
	ErrCodeNotFound           = errors.New("code not found")
	ErrCodeNotAllocated       = errors.New("code not allocated")
	ErrCodeAlreadyRedeemed    = errors.New("code already redeemed")
	ErrCodeVoided             = errors.New("code voided")
	ErrAllocationNotFound     = errors.New("allocation not found")
	ErrAllocationNotPending   = errors.New("allocation not pending")
	ErrAllocationExceedsBatch = errors.New("allocation exceeds batch capacity")
	ErrDuplicateAllocation    = errors.New("code already allocated")
	ErrBatchCapacityExceeded  = errors.New("batch capacity exceeded")
	ErrIdempotencyConflict    = errors.New("idempotency conflict")
	ErrCrossBatchCode         = errors.New("cross batch code")
	ErrPartnerLimitExceeded   = errors.New("partner allocation limit exceeded")
)

// 批次状态。
const (
	BatchDraft             = "draft"
	BatchGenerated         = "generated"
	BatchActive            = "active"
	BatchPartiallyRedeemed = "partially_redeemed"
	BatchClosed            = "closed"
	BatchRevoked           = "revoked"
)

// 码状态。
const (
	CodeUnallocated = "unallocated"
	CodeAllocated   = "allocated"
	CodeRedeemable  = "redeemable"
	CodeRedeemed    = "redeemed"
	CodeVoided      = "voided"
)

// 分配单状态。
const (
	AllocationPending   = "pending"
	AllocationEffective = "effective"
	AllocationReclaimed = "reclaimed"
)

// PromoCodeBatch 描述一个促销码批次。
type PromoCodeBatch struct {
	ID        string
	Capacity  int
	Status    string
	Generated int
	Redeemed  int
}

// CodeAllocation 描述一条合作方分配单。
type CodeAllocation struct {
	ID        string
	BatchID   string
	PartnerID string
	Codes     []string
	Status    string
}

// Redemption 是已核销码保留的快照。
type Redemption struct {
	Code      string
	BatchID   string
	OrderID   string
	PartnerID string
}

// RevokeResult 汇总一次批次撤销的留痕。
type RevokeResult struct {
	Voided        int
	RedeemedKept  int
	RedeemedCodes []Redemption
}

// FreezeResult 汇总一次批次级冻结的范围。
type FreezeResult struct {
	BatchID string
	Frozen  int
	Skipped []string
}

// ReconcileReport 是批次对账的六项口径。
type ReconcileReport struct {
	Capacity    int
	Generated   int
	Allocated   int
	Redeemed    int
	Voided      int
	Unallocated int
}

// MarketingPromoBatch 管理促销码批次、分配单与核销记录。
type MarketingPromoBatch struct {
	maxCodesPerBatch int
	maxPartnerCodes  int
}

// NewMarketingPromoBatch 创建促销码批次管理器。
func NewMarketingPromoBatch(maxCodesPerBatch, maxPartnerCodes int) *MarketingPromoBatch {
	return &MarketingPromoBatch{maxCodesPerBatch: maxCodesPerBatch, maxPartnerCodes: maxPartnerCodes}
}

// CreateBatch 创建促销码批次。
func (m *MarketingPromoBatch) CreateBatch(batchID string, capacity int) (PromoCodeBatch, error) {
	return PromoCodeBatch{}, ErrNotImplemented
}

// GenerateCodes 为批次生成指定数量的码。
func (m *MarketingPromoBatch) GenerateCodes(batchID string, count int) ([]string, error) {
	return nil, ErrNotImplemented
}

// Allocate 创建一条合作方分配单。
func (m *MarketingPromoBatch) Allocate(allocationID, batchID, partnerID string, codes []string) (CodeAllocation, error) {
	return CodeAllocation{}, ErrNotImplemented
}

// ConfirmAllocation 确认分配单生效。
func (m *MarketingPromoBatch) ConfirmAllocation(allocationID string) (CodeAllocation, error) {
	return CodeAllocation{}, ErrNotImplemented
}

// Activate 激活批次。
func (m *MarketingPromoBatch) Activate(batchID string) error {
	return ErrNotImplemented
}

// Redeem 核销一个码。
func (m *MarketingPromoBatch) Redeem(code, orderID, partnerID string) (Redemption, error) {
	return Redemption{}, ErrNotImplemented
}

// Revoke 撤销批次并保留已核销快照。
func (m *MarketingPromoBatch) Revoke(batchID string) (RevokeResult, error) {
	return RevokeResult{}, ErrNotImplemented
}

// FreezeBatch 按批次冻结泄露码。
func (m *MarketingPromoBatch) FreezeBatch(batchID string) (FreezeResult, error) {
	return FreezeResult{}, ErrNotImplemented
}

// Reconcile 返回批次对账口径。
func (m *MarketingPromoBatch) Reconcile(batchID string) (ReconcileReport, error) {
	return ReconcileReport{}, ErrNotImplemented
}

// BatchStatus 返回批次状态。
func (m *MarketingPromoBatch) BatchStatus(batchID string) (string, error) {
	return "", ErrNotImplemented
}

// CodeStatus 返回码状态。
func (m *MarketingPromoBatch) CodeStatus(code string) (string, error) {
	return "", ErrNotImplemented
}

// AllocationStatus 返回分配单状态。
func (m *MarketingPromoBatch) AllocationStatus(allocationID string) (string, error) {
	return "", ErrNotImplemented
}
