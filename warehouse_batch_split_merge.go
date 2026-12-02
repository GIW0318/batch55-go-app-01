package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	// ErrBatchNotFound 表示批次节点不存在。
	ErrBatchNotFound = errors.New("warehouse batch: batch not found")
	// ErrBatchExists 表示批次标识已被占用。
	ErrBatchExists = errors.New("warehouse batch: batch already exists")
	// ErrInvalidQuantity 表示数量不是正整数或超出可用量。
	ErrInvalidQuantity = errors.New("warehouse batch: invalid quantity")
	// ErrSplitOrderNotFound 表示拆分单不存在。
	ErrSplitOrderNotFound = errors.New("warehouse batch: split order not found")
	// ErrMergeOrderNotFound 表示合并单不存在。
	ErrMergeOrderNotFound = errors.New("warehouse batch: merge order not found")
	// ErrStaleVersion 表示单据捕获的批次版本已经过期。
	ErrStaleVersion = errors.New("warehouse batch: stale batch version")
	// ErrIncompatibleMerge 表示来源批次不满足同 SKU、同效期、同质检状态。
	ErrIncompatibleMerge = errors.New("warehouse batch: incompatible merge sources")
	// ErrBatchNotAvailable 表示批次当前状态不允许该操作。
	ErrBatchNotAvailable = errors.New("warehouse batch: batch not available")
	// ErrBatchReserved 表示批次存在预留。
	ErrBatchReserved = errors.New("warehouse batch: batch has reservation")
	// ErrBatchShipped 表示批次已经发生出库。
	ErrBatchShipped = errors.New("warehouse batch: batch already shipped")
	// ErrOrderState 表示单据状态不允许当前操作。
	ErrOrderState = errors.New("warehouse batch: order state does not allow operation")
)

// BatchStatus 描述批次节点在批次树上的状态。
type BatchStatus string

const (
	BatchPendingInspection BatchStatus = "pending_inspection"
	BatchAvailable         BatchStatus = "available"
	BatchPartialSplit      BatchStatus = "partial_split"
	BatchSplit             BatchStatus = "split"
	BatchMerged            BatchStatus = "merged"
	BatchExhausted         BatchStatus = "exhausted"
	BatchCancelled         BatchStatus = "cancelled"
)

// OrderStatus 描述拆分单或合并单的状态。
type OrderStatus string

const (
	OrderDraft     OrderStatus = "draft"
	OrderExecuted  OrderStatus = "executed"
	OrderCancelled OrderStatus = "cancelled"
)

// BatchNode 是批次树上的一个节点。
type BatchNode struct {
	BatchID   string
	SKU       string
	Quantity  int
	Reserved  int
	Shipped   int
	Expiry    time.Time
	QCStatus  string
	Status    BatchStatus
	ParentID  string
	SourceIDs []string
	Version   int
}

// SplitOrder 记录一次批次拆分。
type SplitOrder struct {
	OrderID         string
	ParentBatchID   string
	ParentVersion   int
	ChildQuantities []int
	ChildBatchIDs   []string
	Status          OrderStatus
}

// MergeOrder 记录一次批次合并。
type MergeOrder struct {
	OrderID        string
	SourceBatchIDs []string
	SourceVersions []int
	MergedBatchID  string
	Status         OrderStatus
}

// WarehouseBatchSplitMerge 管理批次树的拆分、合并与可用量。
type WarehouseBatchSplitMerge struct {
}

// NewWarehouseBatchSplitMerge 创建批次树服务。
func NewWarehouseBatchSplitMerge() *WarehouseBatchSplitMerge {
	return &WarehouseBatchSplitMerge{}
}

// ReceiveBatch 登记一笔收货批次。
func (w *WarehouseBatchSplitMerge) ReceiveBatch(batchID, sku string, quantity int, expiry time.Time, qcStatus string) (BatchNode, error) {
	return BatchNode{}, errNotImplemented
}

// SubmitSplit 为批次提交拆分单，记录父批次版本与子批次数量。
func (w *WarehouseBatchSplitMerge) SubmitSplit(batchID string, childQuantities []int) (SplitOrder, error) {
	return SplitOrder{}, errNotImplemented
}

// ExecuteSplit 执行拆分单，扣减父批次并生成继承字段的子批次。
func (w *WarehouseBatchSplitMerge) ExecuteSplit(orderID string) (SplitOrder, error) {
	return SplitOrder{}, errNotImplemented
}

// CancelSplit 在子批次未出库且无预留时撤销拆分。
func (w *WarehouseBatchSplitMerge) CancelSplit(orderID string) error {
	return errNotImplemented
}

// SubmitMerge 提交合并单，来源批次必须同 SKU、同效期、同质检状态且无预留。
func (w *WarehouseBatchSplitMerge) SubmitMerge(batchIDs []string) (MergeOrder, error) {
	return MergeOrder{}, errNotImplemented
}

// ExecuteMerge 执行合并，生成新批次并把来源置为已归并。
func (w *WarehouseBatchSplitMerge) ExecuteMerge(orderID string) (MergeOrder, error) {
	return MergeOrder{}, errNotImplemented
}

// CancelMerge 在合并批次未动用时撤销合并。
func (w *WarehouseBatchSplitMerge) CancelMerge(orderID string) error {
	return errNotImplemented
}

// Reserve 为批次登记预留数量。
func (w *WarehouseBatchSplitMerge) Reserve(batchID string, quantity int) error {
	return errNotImplemented
}

// Ship 为批次登记出库数量。
func (w *WarehouseBatchSplitMerge) Ship(batchID string, quantity int) error {
	return errNotImplemented
}

// BatchTree 返回以给定批次为根的批次树节点。
func (w *WarehouseBatchSplitMerge) BatchTree(rootBatchID string) []BatchNode {
	return nil
}

// AvailableQty 返回批次当前可用量。
func (w *WarehouseBatchSplitMerge) AvailableQty(batchID string) (int, error) {
	return 0, errNotImplemented
}

// Node 返回单个批次节点。
func (w *WarehouseBatchSplitMerge) Node(batchID string) (BatchNode, bool) {
	return BatchNode{}, false
}
