package task

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

var (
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
	// ErrTreeLimit 表示批次树节点数或拆并单条数超过上限。
	ErrTreeLimit = errors.New("warehouse batch: tree node or order limit exceeded")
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

// 硬约束上限：单棵批次树的节点数与服务内拆并单总条数都有上限，
// 所有上限校验都在写树之前完成，超限直接拒绝，不产生半成品树。
const (
	maxBatchTreeNodes = 10000
	maxOrders         = 100000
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
//
// 所有状态都以树上的 BatchNode 为准，拆并单只是动作记录。mu 串行化全部
// 读写；单据提交时快照批次版本，执行时在同一把锁内复核版本并一次性
// 完成父子双方落账，版本不一致即返回 ErrStaleVersion 且不写任何节点。
type WarehouseBatchSplitMerge struct {
	mu sync.Mutex

	nodes  map[string]*BatchNode
	splits map[string]*SplitOrder
	merges map[string]*MergeOrder

	// splitKids 记录拆分关系：父批次 ID -> 按生成顺序排列的子批次 ID。
	splitKids map[string][]string
	// mergeKids 记录合并关系：新父批次 ID -> 来源批次 ID。
	mergeKids map[string][]string
	// mergeSourceQty 记录合并执行时各来源的记账数量快照，供撤销反向恢复。
	mergeSourceQty map[string][]int

	splitSeq  int
	mergeSeq  int
	childSeq  int
	mergedSeq int
}

// NewWarehouseBatchSplitMerge 创建批次树服务。
func NewWarehouseBatchSplitMerge() *WarehouseBatchSplitMerge {
	return &WarehouseBatchSplitMerge{
		nodes:          make(map[string]*BatchNode),
		splits:         make(map[string]*SplitOrder),
		merges:         make(map[string]*MergeOrder),
		splitKids:      make(map[string][]string),
		mergeKids:      make(map[string][]string),
		mergeSourceQty: make(map[string][]int),
	}
}

// ReceiveBatch 登记一笔收货批次，生成一个可用根节点，数量与继承字段
// （SKU、效期、质检状态）在此固化，供后续拆分与合并一路继承。
func (w *WarehouseBatchSplitMerge) ReceiveBatch(batchID, sku string, quantity int, expiry time.Time, qcStatus string) (BatchNode, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if quantity <= 0 {
		return BatchNode{}, ErrInvalidQuantity
	}
	if batchID == "" {
		return BatchNode{}, ErrInvalidQuantity
	}
	if _, exists := w.nodes[batchID]; exists {
		return BatchNode{}, ErrBatchExists
	}

	node := &BatchNode{
		BatchID:  batchID,
		SKU:      sku,
		Quantity: quantity,
		Expiry:   expiry,
		QCStatus: qcStatus,
		Status:   BatchAvailable,
		Version:  1,
	}
	w.nodes[batchID] = node
	return cloneBatchNode(node), nil
}

// SubmitSplit 提交拆分单：校验子数量并记录父批次当前版本与子数量快照。
// 提交只登记单据，不改动树上任何数量。
func (w *WarehouseBatchSplitMerge) SubmitSplit(batchID string, childQuantities []int) (SplitOrder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	parent, ok := w.nodes[batchID]
	if !ok {
		return SplitOrder{}, ErrBatchNotFound
	}
	if len(childQuantities) == 0 {
		return SplitOrder{}, ErrInvalidQuantity
	}

	total := 0
	for _, qty := range childQuantities {
		if qty <= 0 {
			return SplitOrder{}, ErrInvalidQuantity
		}
		total += qty
	}
	if total > w.availableLocked(parent) {
		return SplitOrder{}, ErrInvalidQuantity
	}
	if len(w.splits)+len(w.merges) >= maxOrders {
		return SplitOrder{}, ErrTreeLimit
	}

	w.splitSeq++
	order := &SplitOrder{
		OrderID:         fmt.Sprintf("split-order-%d", w.splitSeq),
		ParentBatchID:   batchID,
		ParentVersion:   parent.Version,
		ChildQuantities: append([]int(nil), childQuantities...),
		Status:          OrderDraft,
	}
	w.splits[order.OrderID] = order
	return cloneSplitOrder(order), nil
}

// ExecuteSplit 执行拆分单：复核父批次版本后，在同一个临界区内同时完成
// 父批次扣减/状态迁移与子批次生成，保证父子两边同时落账。
func (w *WarehouseBatchSplitMerge) ExecuteSplit(orderID string) (SplitOrder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	order, ok := w.splits[orderID]
	if !ok {
		return SplitOrder{}, ErrSplitOrderNotFound
	}
	if order.Status == OrderExecuted || order.Status == OrderCancelled {
		return cloneSplitOrder(order), ErrOrderState
	}

	parent, ok := w.nodes[order.ParentBatchID]
	if !ok {
		return cloneSplitOrder(order), ErrBatchNotFound
	}
	if parent.Version != order.ParentVersion {
		return cloneSplitOrder(order), ErrStaleVersion
	}

	total := 0
	for _, qty := range order.ChildQuantities {
		if qty <= 0 {
			return cloneSplitOrder(order), ErrInvalidQuantity
		}
		total += qty
	}
	if total > w.availableLocked(parent) {
		return cloneSplitOrder(order), ErrInvalidQuantity
	}
	if w.treeSizeLocked(order.ParentBatchID)+len(order.ChildQuantities) > maxBatchTreeNodes {
		return cloneSplitOrder(order), ErrTreeLimit
	}

	// 所有校验通过后才开始写树；以下写操作均为内存记账，不会中途失败。
	childIDs := make([]string, 0, len(order.ChildQuantities))
	for _, qty := range order.ChildQuantities {
		w.childSeq++
		childID := fmt.Sprintf("split-child-%d", w.childSeq)
		child := &BatchNode{
			BatchID:   childID,
			SKU:       parent.SKU,
			Quantity:  qty,
			Expiry:    parent.Expiry,
			QCStatus:  parent.QCStatus,
			Status:    BatchAvailable,
			ParentID:  parent.BatchID,
			SourceIDs: []string{parent.BatchID},
			Version:   1,
		}
		w.nodes[childID] = child
		w.splitKids[parent.BatchID] = append(w.splitKids[parent.BatchID], childID)
		childIDs = append(childIDs, childID)
	}

	parent.Quantity -= total
	parent.Version++
	if parent.Quantity == 0 {
		parent.Status = BatchSplit
	} else {
		parent.Status = BatchPartialSplit
	}

	order.ChildBatchIDs = childIDs
	order.Status = OrderExecuted
	return cloneSplitOrder(order), nil
}

// CancelSplit 撤销已执行的拆分：逐个确认子批次未出库、无预留且没有
// 下游拆单后，按单据快照反向记账——子批次作废清零，父批次加回拆分数量。
func (w *WarehouseBatchSplitMerge) CancelSplit(orderID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	order, ok := w.splits[orderID]
	if !ok {
		return ErrSplitOrderNotFound
	}
	if order.Status == OrderCancelled {
		return ErrOrderState
	}
	if order.Status == OrderDraft {
		// 尚未执行的拆分单只是动作记录，撤单不涉及树上数量。
		order.Status = OrderCancelled
		return nil
	}
	if order.Status != OrderExecuted {
		return ErrOrderState
	}

	parent, ok := w.nodes[order.ParentBatchID]
	if !ok {
		return ErrBatchNotFound
	}
	if parent.Status == BatchMerged {
		return ErrBatchNotAvailable
	}

	// 先做全部前置检查，任一不满足都不写树。
	for _, childID := range order.ChildBatchIDs {
		child, ok := w.nodes[childID]
		if !ok {
			return ErrBatchNotFound
		}
		if child.Shipped > 0 {
			return ErrBatchShipped
		}
		if child.Reserved > 0 {
			return ErrBatchReserved
		}
		if w.hasExecutedSplitLocked(childID) {
			// 子批次已有下游拆分时，必须先按相反顺序撤销下游拆单。
			return ErrBatchNotAvailable
		}
	}

	splitTotal := 0
	for _, qty := range order.ChildQuantities {
		splitTotal += qty
	}

	order.Status = OrderCancelled

	for _, childID := range order.ChildBatchIDs {
		child := w.nodes[childID]
		child.Quantity = 0
		child.Status = BatchCancelled
		child.Version++
	}

	parent.Quantity += splitTotal
	parent.Version++
	w.recomputeSplitParentStatusLocked(parent.BatchID)
	return nil
}

// SubmitMerge 提交合并单：来源必须同 SKU、同效期、同质检状态且无预留，
// 同时记录每个来源批次的版本快照；提交阶段不改动树上数量。
func (w *WarehouseBatchSplitMerge) SubmitMerge(batchIDs []string) (MergeOrder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(batchIDs) < 2 {
		return MergeOrder{}, ErrInvalidQuantity
	}
	seen := make(map[string]bool, len(batchIDs))
	for _, batchID := range batchIDs {
		if batchID == "" || seen[batchID] {
			return MergeOrder{}, ErrInvalidQuantity
		}
		seen[batchID] = true
	}
	if len(w.splits)+len(w.merges) >= maxOrders {
		return MergeOrder{}, ErrTreeLimit
	}

	first, ok := w.nodes[batchIDs[0]]
	if !ok {
		return MergeOrder{}, ErrBatchNotFound
	}

	versions := make([]int, len(batchIDs))
	for i, batchID := range batchIDs {
		source, ok := w.nodes[batchID]
		if !ok {
			return MergeOrder{}, ErrBatchNotFound
		}
		versions[i] = source.Version
		if source.SKU != first.SKU || !source.Expiry.Equal(first.Expiry) || source.QCStatus != first.QCStatus {
			return MergeOrder{}, ErrIncompatibleMerge
		}
		// 无预留是合并前提之一，任一前提不符都按题面返回 ErrIncompatibleMerge。
		if source.Reserved > 0 {
			return MergeOrder{}, ErrIncompatibleMerge
		}
		if source.Status == BatchMerged || source.Status == BatchCancelled {
			return MergeOrder{}, ErrBatchNotAvailable
		}
	}

	w.mergeSeq++
	order := &MergeOrder{
		OrderID:        fmt.Sprintf("merge-order-%d", w.mergeSeq),
		SourceBatchIDs: append([]string(nil), batchIDs...),
		SourceVersions: versions,
		Status:         OrderDraft,
	}
	w.merges[order.OrderID] = order
	return cloneMergeOrder(order), nil
}

// ExecuteMerge 执行合并：按提交时的来源版本快照逐个裁决，任一来源版本
// 变化即返回 ErrStaleVersion 且不重算；全部一致时一次性生成新父批次
// 并把来源同时置为已归并、数量清零。
func (w *WarehouseBatchSplitMerge) ExecuteMerge(orderID string) (MergeOrder, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	order, ok := w.merges[orderID]
	if !ok {
		return MergeOrder{}, ErrMergeOrderNotFound
	}
	if order.Status == OrderExecuted || order.Status == OrderCancelled {
		return cloneMergeOrder(order), ErrOrderState
	}

	sources := make([]*BatchNode, 0, len(order.SourceBatchIDs))
	totalQuantity := 0
	for i, sourceID := range order.SourceBatchIDs {
		source, ok := w.nodes[sourceID]
		if !ok {
			return cloneMergeOrder(order), ErrBatchNotFound
		}
		if source.Version != order.SourceVersions[i] {
			return cloneMergeOrder(order), ErrStaleVersion
		}
		sources = append(sources, source)
		totalQuantity += source.Quantity
	}

	first := sources[0]
	for _, source := range sources[1:] {
		if source.SKU != first.SKU || !source.Expiry.Equal(first.Expiry) ||
			source.QCStatus != first.QCStatus || source.Reserved > 0 {
			return cloneMergeOrder(order), ErrIncompatibleMerge
		}
	}
	if w.treeSizeLocked(order.SourceBatchIDs...)+1 > maxBatchTreeNodes {
		return cloneMergeOrder(order), ErrTreeLimit
	}

	w.mergedSeq++
	mergedID := fmt.Sprintf("merged-batch-%d", w.mergedSeq)
	merged := &BatchNode{
		BatchID:   mergedID,
		SKU:       first.SKU,
		Quantity:  totalQuantity,
		Expiry:    first.Expiry,
		QCStatus:  first.QCStatus,
		Status:    BatchAvailable,
		SourceIDs: append([]string(nil), order.SourceBatchIDs...),
		Version:   1,
	}
	w.nodes[mergedID] = merged
	w.mergeKids[mergedID] = append([]string(nil), order.SourceBatchIDs...)

	sourceQuantities := make([]int, len(sources))
	for i, source := range sources {
		sourceQuantities[i] = source.Quantity
		source.Quantity = 0
		source.Status = BatchMerged
		source.Version++
	}
	w.mergeSourceQty[orderID] = sourceQuantities

	order.MergedBatchID = mergedID
	order.Status = OrderExecuted
	return cloneMergeOrder(order), nil
}

// CancelMerge 撤销合并：确认新合并批次未出库、无预留且没有下游拆分后，
// 将合并批次作废清零，并按执行时快照把各来源恢复为可分配。
func (w *WarehouseBatchSplitMerge) CancelMerge(orderID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	order, ok := w.merges[orderID]
	if !ok {
		return ErrMergeOrderNotFound
	}
	if order.Status == OrderCancelled {
		return ErrOrderState
	}
	if order.Status == OrderDraft {
		order.Status = OrderCancelled
		return nil
	}
	if order.Status != OrderExecuted {
		return ErrOrderState
	}

	merged, ok := w.nodes[order.MergedBatchID]
	if !ok {
		return ErrBatchNotFound
	}
	if merged.Shipped > 0 {
		return ErrBatchShipped
	}
	if merged.Reserved > 0 {
		return ErrBatchReserved
	}
	if w.hasExecutedSplitLocked(merged.BatchID) {
		// 合并批次已经再次拆分时，必须先撤销下游拆分再撤销合并。
		return ErrBatchNotAvailable
	}

	sourceQuantities := w.mergeSourceQty[orderID]
	for i, sourceID := range order.SourceBatchIDs {
		source, ok := w.nodes[sourceID]
		if !ok {
			return ErrBatchNotFound
		}
		restored := 0
		if i < len(sourceQuantities) {
			restored = sourceQuantities[i]
		}
		source.Quantity = restored
		source.Status = BatchAvailable
		source.Version++
	}

	merged.Quantity = 0
	merged.Status = BatchCancelled
	merged.Version++

	order.Status = OrderCancelled
	return nil
}

// Reserve 为批次登记预留数量：预留只占用可用量，不改变节点记账数量。
func (w *WarehouseBatchSplitMerge) Reserve(batchID string, quantity int) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[batchID]
	if !ok {
		return ErrBatchNotFound
	}
	if quantity <= 0 {
		return ErrInvalidQuantity
	}
	if !w.isAllocatableLocked(node) {
		return ErrBatchNotAvailable
	}
	if quantity > w.availableLocked(node) {
		return ErrBatchNotAvailable
	}

	node.Reserved += quantity
	node.Version++
	return nil
}

// Ship 为批次登记出库数量：出库直接扣减节点记账数量并累计出库审计量，
// 任何出库都即时回写树上节点，避免单据与树各说各话。
func (w *WarehouseBatchSplitMerge) Ship(batchID string, quantity int) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[batchID]
	if !ok {
		return ErrBatchNotFound
	}
	if quantity <= 0 {
		return ErrInvalidQuantity
	}
	if !w.isAllocatableLocked(node) {
		return ErrBatchNotAvailable
	}
	if quantity > w.availableLocked(node) {
		return ErrBatchNotAvailable
	}

	node.Quantity -= quantity
	node.Shipped += quantity
	node.Version++
	return nil
}

// BatchTree 返回以 rootBatchID 为根的批次树节点（BFS，根在前），
// 同时沿拆分关系与合并关系展开，重复到达的节点只出现一次。
func (w *WarehouseBatchSplitMerge) BatchTree(rootBatchID string) []BatchNode {
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, ok := w.nodes[rootBatchID]; !ok {
		return nil
	}

	visited := map[string]bool{rootBatchID: true}
	queue := []string{rootBatchID}
	tree := make([]BatchNode, 0, 1)
	for len(queue) > 0 {
		batchID := queue[0]
		queue = queue[1:]

		node := w.nodes[batchID]
		if node == nil {
			continue
		}
		tree = append(tree, cloneBatchNode(node))

		for _, childID := range w.childrenLocked(batchID) {
			if !visited[childID] && w.nodes[childID] != nil {
				visited[childID] = true
				queue = append(queue, childID)
			}
		}
	}
	return tree
}

// AvailableQty 返回批次当前可分配量 = 记账数量 - 预留数量。
// 出库已通过扣减记账数量落账，不再重复扣减。
func (w *WarehouseBatchSplitMerge) AvailableQty(batchID string) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[batchID]
	if !ok {
		return 0, ErrBatchNotFound
	}
	return w.availableLocked(node), nil
}

// Node 返回单个批次节点的快照。
func (w *WarehouseBatchSplitMerge) Node(batchID string) (BatchNode, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[batchID]
	if !ok {
		return BatchNode{}, false
	}
	return cloneBatchNode(node), true
}

// availableLocked 返回节点当前可分配量，调用方必须持有 mu。
func (w *WarehouseBatchSplitMerge) availableLocked(node *BatchNode) int {
	return node.Quantity - node.Reserved
}

// isAllocatableLocked 判断节点状态是否允许预留/出库等写操作。
func (w *WarehouseBatchSplitMerge) isAllocatableLocked(node *BatchNode) bool {
	return node.Status == BatchAvailable || node.Status == BatchPartialSplit
}

// childrenLocked 返回某节点在拆分树与合并树上的全部直接后继（按登记顺序）。
func (w *WarehouseBatchSplitMerge) childrenLocked(batchID string) []string {
	splitChildren := w.splitKids[batchID]
	mergeChildren := w.mergeKids[batchID]
	children := make([]string, 0, len(splitChildren)+len(mergeChildren))
	children = append(children, splitChildren...)
	children = append(children, mergeChildren...)
	return children
}

// treeSizeLocked 统计从给定根集合沿拆并关系可达的节点数，用于上限校验。
func (w *WarehouseBatchSplitMerge) treeSizeLocked(roots ...string) int {
	visited := make(map[string]bool)
	queue := make([]string, 0, len(roots))
	for _, root := range roots {
		if root != "" && !visited[root] {
			visited[root] = true
			queue = append(queue, root)
		}
	}

	size := 0
	for len(queue) > 0 {
		batchID := queue[0]
		queue = queue[1:]
		if w.nodes[batchID] == nil {
			continue
		}
		size++
		for _, childID := range w.childrenLocked(batchID) {
			if !visited[childID] && w.nodes[childID] != nil {
				visited[childID] = true
				queue = append(queue, childID)
			}
		}
	}
	return size
}

// hasExecutedSplitLocked 判断某批次是否存在尚未撤销的已执行拆分单。
func (w *WarehouseBatchSplitMerge) hasExecutedSplitLocked(parentBatchID string) bool {
	for _, order := range w.splits {
		if order.ParentBatchID == parentBatchID && order.Status == OrderExecuted {
			return true
		}
	}
	return false
}

// recomputeSplitParentStatusLocked 在撤销拆分后按剩余拆单与数量重算父节点状态，
// 保证部分拆分父节点再次拆分、撤销其中一单后状态仍与树上数量一致。
func (w *WarehouseBatchSplitMerge) recomputeSplitParentStatusLocked(parentBatchID string) {
	parent := w.nodes[parentBatchID]
	if parent == nil || parent.Status == BatchMerged || parent.Status == BatchCancelled {
		return
	}
	if !w.hasExecutedSplitLocked(parentBatchID) {
		parent.Status = BatchAvailable
		return
	}
	if parent.Quantity == 0 {
		parent.Status = BatchSplit
		return
	}
	parent.Status = BatchPartialSplit
}

func cloneBatchNode(node *BatchNode) BatchNode {
	copied := *node
	if node.SourceIDs != nil {
		copied.SourceIDs = append([]string(nil), node.SourceIDs...)
	}
	return copied
}

func cloneSplitOrder(order *SplitOrder) SplitOrder {
	copied := *order
	copied.ChildQuantities = append([]int(nil), order.ChildQuantities...)
	copied.ChildBatchIDs = append([]string(nil), order.ChildBatchIDs...)
	return copied
}

func cloneMergeOrder(order *MergeOrder) MergeOrder {
	copied := *order
	copied.SourceBatchIDs = append([]string(nil), order.SourceBatchIDs...)
	copied.SourceVersions = append([]int(nil), order.SourceVersions...)
	return copied
}
