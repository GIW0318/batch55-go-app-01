package task

import (
	"errors"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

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

// 作废原因，用于在审计轨迹中区分撤销作废与泄露冻结。
const (
	voidReasonRevoke = "revoke"
	voidReasonFreeze = "freeze"
)

// codeShardCount 是核销按码分片的锁数量；同一码的哈希恒定落在同一片，
// 因此同码互斥、不同码可并行。
const codeShardCount = 64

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

// CodeTrace 是单条码的全链路追溯视图：码 -> 批次 -> 分配单 -> 订单。
type CodeTrace struct {
	Code             string `json:"code"`
	BatchID          string `json:"batchId"`
	BatchStatus      string `json:"batchStatus"`
	AllocationID     string `json:"allocationId"`
	AllocationStatus string `json:"allocationStatus"`
	PartnerID        string `json:"partnerId"`
	OrderID          string `json:"orderId"`
	CodeStatus       string `json:"codeStatus"`
	Frozen           bool   `json:"frozen"`
	VoidReason       string `json:"voidReason"`
}

// BatchLedger 是一个批次的完整台账导出，包含六项对账、分配单、核销快照与逐码轨迹。
type BatchLedger struct {
	Batch       PromoCodeBatch   `json:"batch"`
	Report      ReconcileReport  `json:"report"`
	Allocations []CodeAllocation `json:"allocations"`
	Redemptions []Redemption     `json:"redemptions"`
	Traces      []CodeTrace      `json:"traces"`
}

// batchRecord 是批次的内部记账记录；mu 是该批次分配/确认/激活/撤销/对账的
// 同一临界区，保证同批次的分配与撤销串行、对账看不到半次操作。
type batchRecord struct {
	id       string
	capacity int

	mu       sync.Mutex
	status   atomic.Pointer[string]
	revoking atomic.Bool
	frozen   bool

	codes     []*codeRecord
	generated int

	lastRevoke *RevokeResult
}

// codeRecord 是单码的全局唯一归属记录；可变状态由该码所属分片锁保护。
type codeRecord struct {
	code       string
	batchID    string
	batch      *batchRecord
	allocID    string
	alloc      *allocationRecord
	status     string
	frozen     bool
	voidReason string
	redemption *Redemption
}

// allocationRecord 是分配单的内部记录；状态用原子指针发布，供核销分片锁内无死锁读取。
type allocationRecord struct {
	id        string
	batchID   string
	batch     *batchRecord
	partnerID string
	codes     []string
	codeRecs  []*codeRecord
	status    atomic.Pointer[string]
}

// MarketingPromoBatch 管理促销码批次、分配单与核销记录。
//
// 锁层次（单向加锁，禁止反向获取）：
//  1. registry RWMutex：保护顶层索引与合作方累计分配量；
//  2. batchRecord.mu：同一批次的分配/确认/激活/撤销/对账临界区；
//  3. codeShards：按码哈希分片，保护单码状态与核销快照。
//
// Redeem 只获取第 3 层分片锁（外加进入前一次性的索引读锁），因此不同码可并行核销、
// 同码串行互斥；它不会反向获取批次锁，故与 Revoke 的“批次锁 -> 分片锁”不会死锁。
type MarketingPromoBatch struct {
	maxCodesPerBatch int
	maxPartnerCodes  int

	registry        sync.RWMutex
	batches         map[string]*batchRecord
	codeIndex       map[string]*codeRecord
	allocationIndex map[string]*allocationRecord
	partnerUsed     map[string]int
	codeSeq         uint64

	codeShards []sync.Mutex
}

// NewMarketingPromoBatch 创建促销码批次管理器。
func NewMarketingPromoBatch(maxCodesPerBatch, maxPartnerCodes int) *MarketingPromoBatch {
	return &MarketingPromoBatch{
		maxCodesPerBatch: maxCodesPerBatch,
		maxPartnerCodes:  maxPartnerCodes,
		batches:          make(map[string]*batchRecord),
		codeIndex:        make(map[string]*codeRecord),
		allocationIndex:  make(map[string]*allocationRecord),
		partnerUsed:      make(map[string]int),
		codeShards:       make([]sync.Mutex, codeShardCount),
	}
}

func storeStatus(target *atomic.Pointer[string], status string) {
	value := status
	target.Store(&value)
}

func loadStatus(target *atomic.Pointer[string]) string {
	if target == nil {
		return ""
	}
	if value := target.Load(); value != nil {
		return *value
	}
	return ""
}

// shardFor 返回码对应的分片锁；同一码永远落在同一片。
func (m *MarketingPromoBatch) shardFor(code string) *sync.Mutex {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(code))
	index := int(hasher.Sum32())
	if size := len(m.codeShards); size > 0 {
		index %= size
	} else {
		index = 0
	}
	return &m.codeShards[index]
}

func sanitizeCodeSegment(segment string) string {
	var builder strings.Builder
	for _, r := range segment {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			builder.WriteRune(r)
		default:
			builder.WriteByte('_')
		}
	}
	if result := builder.String(); result != "" {
		return result
	}
	return "BATCH"
}

func cloneRevokeResult(result *RevokeResult) RevokeResult {
	clone := *result
	if result.RedeemedCodes != nil {
		clone.RedeemedCodes = append([]Redemption(nil), result.RedeemedCodes...)
	}
	return clone
}

// CreateBatch 创建促销码批次。新批次为草稿态；批次标识非空、容量为正。
func (m *MarketingPromoBatch) CreateBatch(batchID string, capacity int) (PromoCodeBatch, error) {
	if batchID == "" {
		return PromoCodeBatch{}, errors.New("batch id must not be empty")
	}
	if capacity <= 0 {
		return PromoCodeBatch{}, errors.New("batch capacity must be positive")
	}

	m.registry.Lock()
	defer m.registry.Unlock()

	if _, exists := m.batches[batchID]; exists {
		return PromoCodeBatch{}, fmt.Errorf("batch %q already exists", batchID)
	}

	batch := &batchRecord{id: batchID, capacity: capacity}
	storeStatus(&batch.status, BatchDraft)
	m.batches[batchID] = batch

	return PromoCodeBatch{ID: batchID, Capacity: capacity, Status: BatchDraft}, nil
}

// GenerateCodes 为批次生成指定数量的码。码全局唯一并带批次归属；
// 累计生成量受批次容量与构造时单批次上限双重硬约束，超限整次拒绝且不产生任何码，
// 也不会复用或挪用其它批次的码段。
func (m *MarketingPromoBatch) GenerateCodes(batchID string, count int) ([]string, error) {
	if count < 0 {
		return nil, errors.New("generate count must not be negative")
	}

	m.registry.Lock()
	defer m.registry.Unlock()

	batch := m.batches[batchID]
	if batch == nil {
		return nil, ErrBatchNotFound
	}

	batch.mu.Lock()
	defer batch.mu.Unlock()

	if loadStatus(&batch.status) == BatchRevoked {
		return nil, ErrBatchRevoked
	}
	if count == 0 {
		return []string{}, nil
	}

	if batch.generated+count > batch.capacity ||
		(m.maxCodesPerBatch > 0 && batch.generated+count > m.maxCodesPerBatch) {
		return nil, ErrBatchCapacityExceeded
	}

	codes := make([]string, 0, count)
	for range count {
		m.codeSeq++
		// 全局单调序号保证跨批次绝对唯一；批次段让码本身可直接归属批次。
		code := fmt.Sprintf("MPB-%s-%08d", sanitizeCodeSegment(batchID), m.codeSeq)
		record := &codeRecord{
			code:    code,
			batchID: batchID,
			batch:   batch,
			status:  CodeUnallocated,
		}
		m.codeIndex[code] = record
		batch.codes = append(batch.codes, record)
		batch.generated++
		codes = append(codes, code)
	}

	if loadStatus(&batch.status) == BatchDraft {
		storeStatus(&batch.status, BatchGenerated)
	}
	return codes, nil
}

// Allocate 创建一条合作方分配单。分配单创建即为待确认，码随即被该单预留为
// CodeAllocated；同一码只能进入一条分配单。整单校验通过后才一次性写入，
// 超批次容量、超合作方累计上限或码重复均整单拒绝。
func (m *MarketingPromoBatch) Allocate(allocationID, batchID, partnerID string, codes []string) (CodeAllocation, error) {
	if allocationID == "" || batchID == "" || partnerID == "" {
		return CodeAllocation{}, errors.New("allocation id, batch id and partner id must not be empty")
	}
	if len(codes) == 0 {
		return CodeAllocation{}, errors.New("allocation must contain at least one code")
	}

	m.registry.Lock()
	defer m.registry.Unlock()

	batch := m.batches[batchID]
	if batch == nil {
		return CodeAllocation{}, ErrBatchNotFound
	}
	batch.mu.Lock()
	defer batch.mu.Unlock()

	if _, exists := m.allocationIndex[allocationID]; exists {
		return CodeAllocation{}, fmt.Errorf("allocation %q already exists", allocationID)
	}
	if loadStatus(&batch.status) == BatchRevoked {
		return CodeAllocation{}, ErrBatchRevoked
	}
	if len(codes) > batch.capacity {
		return CodeAllocation{}, ErrAllocationExceedsBatch
	}
	if m.maxPartnerCodes > 0 && m.partnerUsed[partnerID]+len(codes) > m.maxPartnerCodes {
		return CodeAllocation{}, ErrPartnerLimitExceeded
	}

	requestSeen := make(map[string]struct{}, len(codes))
	records := make([]*codeRecord, 0, len(codes))
	for _, code := range codes {
		if code == "" {
			return CodeAllocation{}, errors.New("allocation contains an empty code")
		}
		if _, duplicated := requestSeen[code]; duplicated {
			return CodeAllocation{}, ErrDuplicateAllocation
		}
		requestSeen[code] = struct{}{}

		record := m.codeIndex[code]
		if record == nil {
			return CodeAllocation{}, ErrCodeNotFound
		}
		if record.batchID != batchID {
			return CodeAllocation{}, ErrCrossBatchCode
		}

		shard := m.shardFor(code)
		shard.Lock()
		if record.allocID != "" {
			shard.Unlock()
			return CodeAllocation{}, ErrDuplicateAllocation
		}
		if record.status == CodeVoided {
			shard.Unlock()
			return CodeAllocation{}, ErrCodeVoided
		}
		shard.Unlock()

		records = append(records, record)
	}

	storedCodes := append([]string(nil), codes...)
	allocation := &allocationRecord{
		id:        allocationID,
		batchID:   batchID,
		batch:     batch,
		partnerID: partnerID,
		codes:     storedCodes,
		codeRecs:  records,
	}
	storeStatus(&allocation.status, AllocationPending)
	m.allocationIndex[allocationID] = allocation
	m.partnerUsed[partnerID] += len(codes)

	for _, record := range records {
		shard := m.shardFor(record.code)
		shard.Lock()
		record.allocID = allocationID
		record.alloc = allocation
		record.status = CodeAllocated
		shard.Unlock()
	}

	return CodeAllocation{
		ID:        allocationID,
		BatchID:   batchID,
		PartnerID: partnerID,
		Codes:     append([]string(nil), codes...),
		Status:    AllocationPending,
	}, nil
}

// ConfirmAllocation 确认分配单生效，把单内码从 CodeAllocated 推进到 CodeRedeemable。
// 只有待确认单可确认；确认与同批次撤销在同一批次临界区内串行。
func (m *MarketingPromoBatch) ConfirmAllocation(allocationID string) (CodeAllocation, error) {
	m.registry.RLock()
	allocation := m.allocationIndex[allocationID]
	m.registry.RUnlock()
	if allocation == nil {
		return CodeAllocation{}, ErrAllocationNotFound
	}

	batch := allocation.batch
	batch.mu.Lock()
	defer batch.mu.Unlock()

	if loadStatus(&batch.status) == BatchRevoked {
		return CodeAllocation{}, ErrBatchRevoked
	}
	if loadStatus(&allocation.status) != AllocationPending {
		return CodeAllocation{}, ErrAllocationNotPending
	}

	// 先校验整单所有码仍处于待确认预留态，再统一推进，避免半单生效。
	for _, record := range allocation.codeRecs {
		shard := m.shardFor(record.code)
		shard.Lock()
		consistent := record.alloc == allocation && record.status == CodeAllocated
		shard.Unlock()
		if !consistent {
			return CodeAllocation{}, ErrAllocationNotPending
		}
	}
	for _, record := range allocation.codeRecs {
		shard := m.shardFor(record.code)
		shard.Lock()
		record.status = CodeRedeemable
		shard.Unlock()
	}

	storeStatus(&allocation.status, AllocationEffective)
	return CodeAllocation{
		ID:        allocation.id,
		BatchID:   allocation.batchID,
		PartnerID: allocation.partnerID,
		Codes:     append([]string(nil), allocation.codes...),
		Status:    AllocationEffective,
	}, nil
}

// Activate 激活批次；批次激活是码可核销的唯一前提。
func (m *MarketingPromoBatch) Activate(batchID string) error {
	m.registry.RLock()
	batch := m.batches[batchID]
	m.registry.RUnlock()
	if batch == nil {
		return ErrBatchNotFound
	}

	batch.mu.Lock()
	defer batch.mu.Unlock()

	switch loadStatus(&batch.status) {
	case BatchRevoked:
		return ErrBatchRevoked
	case BatchActive, BatchPartiallyRedeemed:
		return nil
	default:
		storeStatus(&batch.status, BatchActive)
		return nil
	}
}

// Redeem 核销一个码。幂等键固定为 (code, orderID)：同码同订单返回第一次快照且只计一次；
// 同码换订单返回 ErrCodeAlreadyRedeemed。同码由分片锁互斥，跨合作方/跨批次校验保证
// 只有码的归属合作方能核销成功。
func (m *MarketingPromoBatch) Redeem(code, orderID, partnerID string) (Redemption, error) {
	if code == "" || orderID == "" || partnerID == "" {
		return Redemption{}, errors.New("code, order id and partner id must not be empty")
	}

	m.registry.RLock()
	record := m.codeIndex[code]
	m.registry.RUnlock()
	if record == nil {
		return Redemption{}, ErrCodeNotFound
	}

	shard := m.shardFor(code)
	shard.Lock()
	defer shard.Unlock()

	// 已作废（撤销作废或泄露冻结）的码永久拒绝。
	if record.status == CodeVoided {
		return Redemption{}, ErrCodeVoided
	}

	batch := record.batch
	batchStatus := loadStatus(&batch.status)
	// 未激活（草稿/已生成/关闭）批次一律拒绝，码状态与计数保持不变。
	if batchStatus != BatchActive && batchStatus != BatchPartiallyRedeemed && batchStatus != BatchRevoked {
		return Redemption{}, ErrBatchNotActive
	}

	allocation := record.alloc
	if allocation == nil || loadStatus(&allocation.status) != AllocationEffective {
		return Redemption{}, ErrCodeNotAllocated
	}
	// 核销只接受本批次且已分配给该合作方的码；归属链不一致按跨批次/跨方处理。
	if allocation.partnerID != partnerID || allocation.batchID != record.batchID {
		return Redemption{}, ErrCrossBatchCode
	}

	if record.status == CodeRedeemed {
		if snapshot := record.redemption; snapshot != nil && snapshot.OrderID == orderID {
			// 幂等重放：返回第一次的核销快照，不重复落账。
			return *snapshot, nil
		}
		return Redemption{}, ErrCodeAlreadyRedeemed
	}

	if record.status != CodeRedeemable {
		// 待确认分配单预留的 CodeAllocated 等状态在此被拦下。
		return Redemption{}, ErrCodeNotAllocated
	}

	// 撤销补偿已开始时先冻结核销通道，避免对账期间产生新核销。
	if batch.revoking.Load() {
		return Redemption{}, ErrBatchRevoked
	}

	snapshot := Redemption{
		Code:      code,
		BatchID:   record.batchID,
		OrderID:   orderID,
		PartnerID: partnerID,
	}
	record.redemption = &snapshot
	record.status = CodeRedeemed

	if loadStatus(&batch.status) == BatchActive {
		next := BatchPartiallyRedeemed
		batch.status.CompareAndSwap(batch.status.Load(), &next)
	}
	return snapshot, nil
}

// Revoke 撤销批次。补偿严格按“先冻结新核销 -> 核对已核销快照 -> 最后作废未核销码”
// 的顺序推进：已核销码保留合作方、订单与批次快照且不可改写，未核销码统一作废，
// 批次状态转为已撤销。结果分别给出本次作废数与保留的核销清单。
func (m *MarketingPromoBatch) Revoke(batchID string) (RevokeResult, error) {
	m.registry.RLock()
	batch := m.batches[batchID]
	m.registry.RUnlock()
	if batch == nil {
		return RevokeResult{}, ErrBatchNotFound
	}

	batch.mu.Lock()
	defer batch.mu.Unlock()

	if batch.lastRevoke != nil {
		return cloneRevokeResult(batch.lastRevoke), nil
	}

	// 第 0 步：建立撤销屏障，冻结该批次的新核销通道（只影响本批次）。
	batch.revoking.Store(true)

	// 第 1 步：先冻结/封存新核销快照（合作方离线补传的核销记录在此冻结入账并保护）。
	kept := make([]Redemption, 0)
	for _, record := range batch.codes {
		shard := m.shardFor(record.code)
		shard.Lock()
		if record.status == CodeRedeemed && record.redemption != nil {
			kept = append(kept, *record.redemption)
		}
		shard.Unlock()
	}

	// 第 2 步：核对已核销快照，确认每条都能按码追到批次与订单（分配单经码归属链可达）。
	for _, snapshot := range kept {
		if snapshot.Code == "" || snapshot.BatchID != batch.id ||
			snapshot.OrderID == "" || snapshot.PartnerID == "" {
			return RevokeResult{}, fmt.Errorf("revoke reconciliation: incomplete redemption snapshot %+v", snapshot)
		}
	}

	// 第 3 步：最后作废未核销码；已核销码保留快照，已因泄露冻结/此前作废的码保持原态。
	voided := 0
	for _, record := range batch.codes {
		shard := m.shardFor(record.code)
		shard.Lock()
		switch record.status {
		case CodeRedeemed:
			// 已在第 1、2 步核对并保留。
		case CodeVoided:
			// 冻结或既有作废，维持作废状态，不计入本次新作废。
		default:
			record.status = CodeVoided
			record.voidReason = voidReasonRevoke
			voided++
		}
		shard.Unlock()
	}

	result := RevokeResult{
		Voided:        voided,
		RedeemedKept:  len(kept),
		RedeemedCodes: kept,
	}
	stored := result
	batch.lastRevoke = &stored
	storeStatus(&batch.status, BatchRevoked)

	return cloneRevokeResult(batch.lastRevoke), nil
}

// FreezeBatch 按批次冻结泄露码：只冻结指定批次内尚未核销的码，已核销快照原样保留
// （列入 Skipped），不影响同一合作方其它批次的分配与核销，也不扩大到整个合作方。
// 冻结后的码在状态机上进入 CodeVoided（审计原因记为 freeze），核销返回 ErrCodeVoided。
func (m *MarketingPromoBatch) FreezeBatch(batchID string) (FreezeResult, error) {
	m.registry.RLock()
	batch := m.batches[batchID]
	m.registry.RUnlock()
	if batch == nil {
		return FreezeResult{}, ErrBatchNotFound
	}

	batch.mu.Lock()
	defer batch.mu.Unlock()

	result := FreezeResult{BatchID: batchID, Skipped: []string{}}
	for _, record := range batch.codes {
		shard := m.shardFor(record.code)
		shard.Lock()
		switch record.status {
		case CodeRedeemed, CodeVoided:
			result.Skipped = append(result.Skipped, record.code)
		default:
			record.frozen = true
			record.voidReason = voidReasonFreeze
			record.status = CodeVoided
			result.Frozen++
		}
		shard.Unlock()
	}
	batch.frozen = true
	return result, nil
}

// reconcileBatch 在持有批次临界区时汇总六项口径；逐码加分片锁读取，
// 因此不会看到半次分配或半次核销。
func (m *MarketingPromoBatch) reconcileBatch(batch *batchRecord) ReconcileReport {
	report := ReconcileReport{Capacity: batch.capacity}
	report.Generated = len(batch.codes)

	for _, record := range batch.codes {
		shard := m.shardFor(record.code)
		shard.Lock()
		switch record.status {
		case CodeRedeemed:
			report.Redeemed++
		case CodeVoided:
			report.Voided++
		}
		if record.allocID == "" {
			report.Unallocated++
		} else {
			report.Allocated++
		}
		shard.Unlock()
	}
	return report
}

// Reconcile 返回批次对账的六项口径：容量、生成、分配、核销、作废与未分配。
func (m *MarketingPromoBatch) Reconcile(batchID string) (ReconcileReport, error) {
	m.registry.RLock()
	batch := m.batches[batchID]
	m.registry.RUnlock()
	if batch == nil {
		return ReconcileReport{}, ErrBatchNotFound
	}

	batch.mu.Lock()
	defer batch.mu.Unlock()
	return m.reconcileBatch(batch), nil
}

// BatchStatus 返回批次状态。
func (m *MarketingPromoBatch) BatchStatus(batchID string) (string, error) {
	m.registry.RLock()
	batch := m.batches[batchID]
	m.registry.RUnlock()
	if batch == nil {
		return "", ErrBatchNotFound
	}
	return loadStatus(&batch.status), nil
}

// CodeStatus 返回码状态。
func (m *MarketingPromoBatch) CodeStatus(code string) (string, error) {
	m.registry.RLock()
	record := m.codeIndex[code]
	m.registry.RUnlock()
	if record == nil {
		return "", ErrCodeNotFound
	}

	shard := m.shardFor(code)
	shard.Lock()
	status := record.status
	shard.Unlock()
	return status, nil
}

// AllocationStatus 返回分配单状态。
func (m *MarketingPromoBatch) AllocationStatus(allocationID string) (string, error) {
	m.registry.RLock()
	allocation := m.allocationIndex[allocationID]
	m.registry.RUnlock()
	if allocation == nil {
		return "", ErrAllocationNotFound
	}
	return loadStatus(&allocation.status), nil
}

// TraceCode 返回单码的全链路追溯清单，可按码追到批次、分配单与订单。
func (m *MarketingPromoBatch) TraceCode(code string) (CodeTrace, error) {
	m.registry.RLock()
	record := m.codeIndex[code]
	m.registry.RUnlock()
	if record == nil {
		return CodeTrace{}, ErrCodeNotFound
	}

	shard := m.shardFor(code)
	shard.Lock()
	defer shard.Unlock()

	trace := CodeTrace{
		Code:       record.code,
		BatchID:    record.batchID,
		CodeStatus: record.status,
		Frozen:     record.frozen,
		VoidReason: record.voidReason,
	}
	if record.batch != nil {
		trace.BatchStatus = loadStatus(&record.batch.status)
	}
	if record.alloc != nil {
		trace.AllocationID = record.alloc.id
		trace.AllocationStatus = loadStatus(&record.alloc.status)
		trace.PartnerID = record.alloc.partnerID
	}
	if record.redemption != nil {
		trace.OrderID = record.redemption.OrderID
	}
	return trace, nil
}

// ExportBatchLedger 导出一个批次的完整台账：对账六项、分配单、核销快照与逐码轨迹，
// 作为“分配与核销记录”的可交付口径。
func (m *MarketingPromoBatch) ExportBatchLedger(batchID string) (BatchLedger, error) {
	m.registry.RLock()
	batch := m.batches[batchID]
	m.registry.RUnlock()
	if batch == nil {
		return BatchLedger{}, ErrBatchNotFound
	}

	batch.mu.Lock()
	defer batch.mu.Unlock()

	ledger := BatchLedger{
		Batch: PromoCodeBatch{
			ID:        batch.id,
			Capacity:  batch.capacity,
			Status:    loadStatus(&batch.status),
			Generated: batch.generated,
		},
		Report:      m.reconcileBatch(batch),
		Allocations: []CodeAllocation{},
		Redemptions: []Redemption{},
		Traces:      []CodeTrace{},
	}
	allocationSeen := make(map[string]struct{})

	for _, record := range batch.codes {
		shard := m.shardFor(record.code)
		shard.Lock()

		trace := CodeTrace{
			Code:       record.code,
			BatchID:    record.batchID,
			CodeStatus: record.status,
			Frozen:     record.frozen,
			VoidReason: record.voidReason,
		}
		trace.BatchStatus = loadStatus(&batch.status)
		if record.alloc != nil {
			trace.AllocationID = record.alloc.id
			trace.AllocationStatus = loadStatus(&record.alloc.status)
			trace.PartnerID = record.alloc.partnerID

			if _, seen := allocationSeen[record.alloc.id]; !seen {
				allocationSeen[record.alloc.id] = struct{}{}
				ledger.Allocations = append(ledger.Allocations, CodeAllocation{
					ID:        record.alloc.id,
					BatchID:   record.alloc.batchID,
					PartnerID: record.alloc.partnerID,
					Codes:     append([]string(nil), record.alloc.codes...),
					Status:    loadStatus(&record.alloc.status),
				})
			}
		}
		if record.redemption != nil {
			trace.OrderID = record.redemption.OrderID
			ledger.Redemptions = append(ledger.Redemptions, *record.redemption)
		}
		ledger.Traces = append(ledger.Traces, trace)

		shard.Unlock()
	}

	return ledger, nil
}

// ListAllocations 导出管理器内全部分配单记录。
func (m *MarketingPromoBatch) ListAllocations() []CodeAllocation {
	m.registry.RLock()
	allocations := make([]*allocationRecord, 0, len(m.allocationIndex))
	for _, allocation := range m.allocationIndex {
		allocations = append(allocations, allocation)
	}
	m.registry.RUnlock()

	result := make([]CodeAllocation, 0, len(allocations))
	for _, allocation := range allocations {
		result = append(result, CodeAllocation{
			ID:        allocation.id,
			BatchID:   allocation.batchID,
			PartnerID: allocation.partnerID,
			Codes:     append([]string(nil), allocation.codes...),
			Status:    loadStatus(&allocation.status),
		})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}

// ListRedemptions 导出管理器内全部核销快照记录（每码至多一条）。
func (m *MarketingPromoBatch) ListRedemptions() []Redemption {
	m.registry.RLock()
	records := make([]*codeRecord, 0, len(m.codeIndex))
	for _, record := range m.codeIndex {
		records = append(records, record)
	}
	m.registry.RUnlock()

	result := []Redemption{}
	for _, record := range records {
		shard := m.shardFor(record.code)
		shard.Lock()
		if record.redemption != nil {
			result = append(result, *record.redemption)
		}
		shard.Unlock()
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Code < result[j].Code })
	return result
}
