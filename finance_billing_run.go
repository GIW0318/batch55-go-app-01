package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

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

	// 补齐的显式错误码：入参为空、批次标识重复、贷项累计超过可调金额。
	ErrInvalidArgument    = errors.New("invalid argument")
	ErrBatchExists        = errors.New("batch already exists")
	ErrCreditExceedsLimit = errors.New("credit adjustment exceeds adjustable amount")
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

// batchRecord 是批次的运行时状态；BillingBatch 是对外快照值。
type batchRecord struct {
	Batch          BillingBatch
	PendingVersion string
	LastLines      []BillLine
	PreRoundStatus string
	CreatedAt      int64
}

// versionRecord 是版本的运行时状态。Version.Lines 在创建后只通过副本读取，
// 对已发送版本而言它就是冻结行快照；Credits/Trace 只追加，不改写原始行。
type versionRecord struct {
	Version   BillVersion
	Reviewed  bool
	Credits   []CreditAdjustment
	Trace     []string
	BasedOn   string
	SentAt    int64
	FirstSent *SentBill
}

// snapshotEnvelope 是 Snapshot/Restore 的完整持久化结构。
type snapshotEnvelope struct {
	Format        int                    `json:"format"`
	VersionSeq    uint64                 `json:"version_seq"`
	PeriodCurrent map[string]string      `json:"period_current"`
	Batches       map[string]*batchDTO   `json:"batches"`
	Versions      map[string]*versionDTO `json:"versions"`
}

type batchDTO struct {
	Batch          BillingBatch `json:"batch"`
	PendingVersion string       `json:"pending_version"`
	LastLines      []BillLine   `json:"last_lines"`
	PreRoundStatus string       `json:"pre_round_status"`
	CreatedAt      int64        `json:"created_at"`
}

type versionDTO struct {
	Version   BillVersion        `json:"version"`
	Reviewed  bool               `json:"reviewed"`
	Credits   []CreditAdjustment `json:"credits"`
	Trace     []string           `json:"trace"`
	BasedOn   string             `json:"based_on"`
	SentAt    int64              `json:"sent_at"`
	FirstSent *SentBill          `json:"first_sent"`
}

// FinanceBillingRun 管理账期账单批次、版本与发送标记。
// 所有状态变更都在同一把互斥锁的临界区内串行完成；periodCurrent 是
// “同一账期至多一个当前未发送版本”的唯一权威槽位。
type FinanceBillingRun struct {
	mu            sync.Mutex
	batches       map[string]*batchRecord
	versions      map[string]*versionRecord
	periodCurrent map[string]string
	versionSeq    uint64
	clock         func() int64
}

// NewFinanceBillingRun 创建账期账单管理器。
func NewFinanceBillingRun() *FinanceBillingRun {
	return &FinanceBillingRun{
		batches:       make(map[string]*batchRecord),
		versions:      make(map[string]*versionRecord),
		periodCurrent: make(map[string]string),
		clock:         func() int64 { return time.Now().UnixMilli() },
	}
}

// initLocked 兼容零值 FinanceBillingRun（未走构造函数）的懒初始化。
func (f *FinanceBillingRun) initLocked() {
	if f.batches == nil {
		f.batches = make(map[string]*batchRecord)
	}
	if f.versions == nil {
		f.versions = make(map[string]*versionRecord)
	}
	if f.periodCurrent == nil {
		f.periodCurrent = make(map[string]string)
	}
	if f.clock == nil {
		f.clock = func() int64 { return time.Now().UnixMilli() }
	}
}

func cloneBillLines(in []BillLine) []BillLine {
	if in == nil {
		return nil
	}
	out := make([]BillLine, len(in))
	copy(out, in)
	return out
}

func cloneCreditAdjustments(in []CreditAdjustment) []CreditAdjustment {
	if in == nil {
		return nil
	}
	out := make([]CreditAdjustment, len(in))
	copy(out, in)
	return out
}

func cloneStringSlice(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneBillVersion(in BillVersion) BillVersion {
	in.Lines = cloneBillLines(in.Lines)
	return in
}

func cloneSentBill(in *SentBill) SentBill {
	if in == nil {
		return SentBill{}
	}
	return SentBill{
		VersionID: in.VersionID,
		Period:    in.Period,
		Status:    in.Status,
		Lines:     cloneBillLines(in.Lines),
		Credits:   cloneCreditAdjustments(in.Credits),
	}
}

// creditMagnitude 取贷项金额的调减幅度：题面样例用负数表示贷项，
// 同时兼容以正数表示贷项额度的写法。
func creditMagnitude(amount int64) int64 {
	if amount < 0 {
		return -amount
	}
	return amount
}

// validateBillLines 要求至少一行且每行金额为正。
func validateBillLines(lines []BillLine) error {
	if len(lines) == 0 {
		return fmt.Errorf("%w: bill lines must not be empty", ErrInvalidLine)
	}
	for index, line := range lines {
		if line.Amount <= 0 {
			return fmt.Errorf("%w: line %d (%s) amount must be positive, got %d",
				ErrInvalidLine, index+1, line.LineID, line.Amount)
		}
	}
	return nil
}

func (f *FinanceBillingRun) newVersionIDLocked() string {
	for {
		f.versionSeq++
		id := fmt.Sprintf("VB-%06d", f.versionSeq)
		if _, exists := f.versions[id]; !exists {
			return id
		}
	}
}

func (f *FinanceBillingRun) addTraceLocked(rec *versionRecord, message string) {
	rec.Trace = append(rec.Trace, fmt.Sprintf("[%d] %s", f.clock(), message))
}

// CreateBatch 创建账单批次并绑定账期；批次标识全局唯一。
func (f *FinanceBillingRun) CreateBatch(batchID, period string) (BillingBatch, error) {
	if batchID == "" || period == "" {
		return BillingBatch{}, fmt.Errorf("%w: %w: batch id and period must not be empty", ErrInvalidArgument, ErrInvalidState)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	if _, exists := f.batches[batchID]; exists {
		return BillingBatch{}, fmt.Errorf("%w: %w: batch id %q already exists", ErrBatchExists, ErrInvalidState, batchID)
	}
	batch := BillingBatch{
		ID:     batchID,
		Period: period,
		Status: BatchDraft,
	}
	record := &batchRecord{
		Batch:     batch,
		CreatedAt: f.clock(),
	}
	f.batches[batchID] = record
	return record.Batch, nil
}

// Calculate 计算账单并生成草稿版本，批次进入计算中。
func (f *FinanceBillingRun) Calculate(batchID string, lines []BillLine) (BillVersion, error) {
	if err := validateBillLines(lines); err != nil {
		return BillVersion{}, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return BillVersion{}, fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	return f.createDraftVersionLocked(batch, lines, "")
}

// createDraftVersionLocked 在临界区内新建草稿版本。
// 调用方必须持有 f.mu。
func (f *FinanceBillingRun) createDraftVersionLocked(batch *batchRecord, lines []BillLine, basedOn string) (BillVersion, error) {
	lineCopy := cloneBillLines(lines)

	batch.Batch.VersionCount++
	versionID := f.newVersionIDLocked()
	record := &versionRecord{
		Version: BillVersion{
			ID:      versionID,
			BatchID: batch.Batch.ID,
			Period:  batch.Batch.Period,
			Number:  batch.Batch.VersionCount,
			Status:  VersionDraft,
			Lines:   cloneBillLines(lineCopy),
		},
		Credits: []CreditAdjustment{},
		BasedOn: basedOn,
	}
	f.versions[versionID] = record

	batch.PendingVersion = versionID
	batch.PreRoundStatus = batch.Batch.Status
	batch.Batch.Status = BatchCalculating
	batch.LastLines = cloneBillLines(lineCopy)

	// 同账期已发送的只读版本不被改写，只在原版本上追加调整留痕。
	for _, sent := range f.versions {
		if sent == record {
			continue
		}
		if sent.Version.Period == batch.Batch.Period && sent.Version.Status == VersionSent {
			f.addTraceLocked(sent, fmt.Sprintf(
				"new adjustment draft %s (number %d) created from batch %s",
				versionID, record.Version.Number, batch.Batch.ID))
		}
	}
	f.addTraceLocked(record, fmt.Sprintf("draft version %s created", versionID))

	return cloneBillVersion(record.Version), nil
}

// SubmitReview 提交当前计算轮次的草稿进入复核；每个新草稿都必须重新复核。
func (f *FinanceBillingRun) SubmitReview(batchID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	if batch.Batch.Status != BatchCalculating && batch.Batch.Status != BatchPendingReview {
		return fmt.Errorf("%w: batch %q status=%s", ErrBatchNotCalculating, batchID, batch.Batch.Status)
	}
	record := f.versions[batch.PendingVersion]
	if record == nil || record.Version.BatchID != batchID {
		return fmt.Errorf("%w: batch %q has no pending draft", ErrBatchNotCalculating, batchID)
	}
	if record.Version.Status != VersionDraft {
		return fmt.Errorf("%w: pending version %q status=%s", ErrInvalidState, record.Version.ID, record.Version.Status)
	}

	record.Reviewed = true
	batch.Batch.Status = BatchPendingReview
	f.addTraceLocked(record, "review completed")
	return nil
}

// ActivateVersion 原子激活一个已复核草稿：同账期未发送的旧当前版本作废，
// 已发送旧版本保持只读，新版本成为账期唯一当前版本。
func (f *FinanceBillingRun) ActivateVersion(batchID, versionID string) (ActivationResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return ActivationResult{}, fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	record := f.versions[versionID]
	if record == nil {
		return ActivationResult{}, fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	if record.Version.BatchID != batchID {
		return ActivationResult{}, fmt.Errorf("%w: version %q belongs to another batch", ErrInvalidState, versionID)
	}

	switch record.Version.Status {
	case VersionSent:
		return ActivationResult{}, fmt.Errorf("%w: version %q", ErrVersionAlreadySent, versionID)
	case VersionVoided, VersionSuperseded:
		return ActivationResult{}, fmt.Errorf("%w: version %q", ErrVersionVoided, versionID)
	case VersionCurrent:
		// 重复激活同一当前版本：幂等返回，不产生第二个当前版本。
		return ActivationResult{
			Version:          cloneBillVersion(record.Version),
			VoidedVersionID:  "",
			CurrentVersionID: record.Version.ID,
		}, nil
	case VersionDraft:
		if !record.Reviewed {
			return ActivationResult{}, fmt.Errorf("%w: version %q", ErrReviewRequired, versionID)
		}
	default:
		return ActivationResult{}, fmt.Errorf("%w: version %q status=%s", ErrInvalidState, versionID, record.Version.Status)
	}

	// 以下替换全部在同一临界区内完成，且前面的校验已覆盖所有可失败分支，
	// 因此替换不会半途而废：要么完整提交，要么旧状态原封不动。
	period := record.Version.Period
	voidedVersionID := ""
	if oldID := f.periodCurrent[period]; oldID != "" && oldID != record.Version.ID {
		if old := f.versions[oldID]; old != nil && old.Version.Status == VersionCurrent {
			old.Version.Status = VersionVoided
			voidedVersionID = old.Version.ID
			f.addTraceLocked(old, fmt.Sprintf("voided: replaced by activated version %s", record.Version.ID))
			if oldBatch := f.batches[old.Version.BatchID]; oldBatch != nil &&
				oldBatch.Batch.CurrentVersionID == old.Version.ID {
				oldBatch.Batch.CurrentVersionID = ""
			}
		}
	}

	record.Version.Status = VersionCurrent
	record.Reviewed = true
	f.periodCurrent[period] = record.Version.ID
	batch.Batch.CurrentVersionID = record.Version.ID
	batch.Batch.Status = BatchEffective
	f.addTraceLocked(record, fmt.Sprintf("activated as the single current version of period %s", period))

	return ActivationResult{
		Version:          cloneBillVersion(record.Version),
		VoidedVersionID:  voidedVersionID,
		CurrentVersionID: record.Version.ID,
	}, nil
}

// MarkSent 把当前版本的账单行冻结为快照并转已发送只读，同时清空账期当前槽位。
// 重复发送同一版本幂等返回第一次的发送结果；目标已不是当前版本时返回冲突。
func (f *FinanceBillingRun) MarkSent(batchID, versionID string) (SentBill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return SentBill{}, fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	record := f.versions[versionID]
	if record == nil {
		return SentBill{}, fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	if record.Version.BatchID != batchID {
		return SentBill{}, fmt.Errorf("%w: version %q belongs to another batch", ErrInvalidState, versionID)
	}

	// 已发送：幂等返回第一次冻结的发送视图（含当时的行快照与贷项集合）。
	if record.Version.Status == VersionSent {
		if record.FirstSent != nil {
			return cloneSentBill(record.FirstSent), nil
		}
		return f.sentViewLocked(record), nil
	}

	// 只有账期当前槽位指向的版本才能发送；竞态中被新激活替换的旧目标走这里。
	if record.Version.Status != VersionCurrent || f.periodCurrent[record.Version.Period] != versionID {
		return SentBill{}, fmt.Errorf("%w: version %q is not the current version of period %s",
			ErrVersionNotCurrent, versionID, record.Version.Period)
	}

	now := f.clock()
	record.Version.Status = VersionSent
	record.Version.SnapshotAt = now
	record.SentAt = now
	record.Version.Lines = cloneBillLines(record.Version.Lines)

	// 发送与清槽在同一个临界区提交，不存在“半发送”窗口。
	f.periodCurrent[record.Version.Period] = ""
	batch.Batch.CurrentVersionID = ""
	batch.Batch.Status = BatchEffective

	firstView := f.sentViewLocked(record)
	record.FirstSent = &firstView
	f.addTraceLocked(record, fmt.Sprintf("marked sent and frozen at %d", now))

	return cloneSentBill(record.FirstSent), nil
}

func (f *FinanceBillingRun) sentViewLocked(record *versionRecord) SentBill {
	return SentBill{
		VersionID: record.Version.ID,
		Period:    record.Version.Period,
		Status:    VersionSent,
		Lines:     cloneBillLines(record.Version.Lines),
		Credits:   cloneCreditAdjustments(record.Credits),
	}
}

// CurrentVersion 返回账期当前未发送版本；当前位为空时 ok=false 且 err=nil。
// 已发送只读版本永远不会作为当前版本返回。
func (f *FinanceBillingRun) CurrentVersion(period string) (BillVersion, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	versionID := f.periodCurrent[period]
	if versionID == "" {
		return BillVersion{}, false, nil
	}
	record := f.versions[versionID]
	if record == nil || record.Version.Status != VersionCurrent {
		// 自愈：槽位指向了非当前状态（理论上不会发生）。
		delete(f.periodCurrent, period)
		return BillVersion{}, false, nil
	}
	return cloneBillVersion(record.Version), true, nil
}

// VersionStatus 返回版本状态。
func (f *FinanceBillingRun) VersionStatus(versionID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	record := f.versions[versionID]
	if record == nil {
		return "", fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	return record.Version.Status, nil
}

// ExportBill 导出下游可接受的账单明细：仅当前版本与已发送只读版本可导出；
// 草稿返回 ErrVersionNotDraft，作废/被替代返回 ErrVersionVoided，不存在返回 ErrVersionNotFound。
func (f *FinanceBillingRun) ExportBill(versionID string) ([]BillLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	record := f.versions[versionID]
	if record == nil {
		return nil, fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	switch record.Version.Status {
	case VersionCurrent, VersionSent:
		return cloneBillLines(record.Version.Lines), nil
	case VersionDraft:
		return nil, fmt.Errorf("%w: version %q is still in draft and cannot be exported", ErrVersionNotDraft, versionID)
	case VersionVoided, VersionSuperseded:
		return nil, fmt.Errorf("%w: version %q", ErrVersionVoided, versionID)
	default:
		return nil, fmt.Errorf("%w: version %q status=%s", ErrVersionNotFound, versionID, record.Version.Status)
	}
}

// AppendCredit 只能在已发送版本上追加贷项；贷项只追加到版本的贷项账，
// 不改写原始行快照、不参与版本替换；累计贷项幅度超过账单可调总额时整笔拒绝。
func (f *FinanceBillingRun) AppendCredit(versionID string, credit CreditAdjustment) (SentBill, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	record := f.versions[versionID]
	if record == nil {
		return SentBill{}, fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	if record.Version.Status != VersionSent {
		return SentBill{}, fmt.Errorf("%w: version %q status=%s", ErrCreditOnUnsent, versionID, record.Version.Status)
	}

	adjustable := int64(0)
	for _, line := range record.Version.Lines {
		adjustable += line.Amount
	}
	used := int64(0)
	for _, existing := range record.Credits {
		used += creditMagnitude(existing.Amount)
	}
	requested := creditMagnitude(credit.Amount)
	if used+requested > adjustable {
		return SentBill{}, fmt.Errorf("%w: %w: bill_total=%d already_credited=%d requested=%d",
			ErrCreditExceedsLimit, ErrInvalidState, adjustable, used, requested)
	}

	// 校验通过后才追加：超限整笔拒绝，不留下半条贷项。
	record.Credits = append(record.Credits, credit)
	f.addTraceLocked(record, fmt.Sprintf("credit %s amount=%d reason=%q appended",
		credit.ID, credit.Amount, credit.Reason))
	return f.sentViewLocked(record), nil
}

// Rerun 重跑批次：沿用上一轮账单行生成一个全新草稿版本，
// 不修改任何已发送版本的金额、行快照与发送时刻。
func (f *FinanceBillingRun) Rerun(batchID string) (BillVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return BillVersion{}, fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	if len(batch.LastLines) == 0 {
		return BillVersion{}, fmt.Errorf("%w: batch %q has no previous bill lines to rerun", ErrInvalidState, batchID)
	}
	return f.createDraftVersionLocked(batch, batch.LastLines, batch.PendingVersion)
}

// CancelCalculation 取消计算中的批次：删除本轮草稿并把批次状态恢复到本轮之前，
// 不触碰当前槽位与已发送版本；取消后再次计算产生的新草稿必须重新复核。
func (f *FinanceBillingRun) CancelCalculation(batchID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	if batch.Batch.Status != BatchCalculating {
		return fmt.Errorf("%w: batch %q status=%s", ErrBatchNotCalculating, batchID, batch.Batch.Status)
	}

	pendingID := batch.PendingVersion
	if pendingID != "" {
		if pending := f.versions[pendingID]; pending != nil && pending.Version.Status == VersionDraft {
			delete(f.versions, pendingID)
		}
	}
	batch.PendingVersion = ""
	if batch.PreRoundStatus != "" {
		batch.Batch.Status = batch.PreRoundStatus
	} else {
		batch.Batch.Status = BatchDraft
	}
	return nil
}

// BatchStatus 返回批次状态。
func (f *FinanceBillingRun) BatchStatus(batchID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return "", fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	return batch.Batch.Status, nil
}

// GetBatch 返回批次的对外快照值（含当前版本位与版本计数）。
func (f *FinanceBillingRun) GetBatch(batchID string) (BillingBatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	batch := f.batches[batchID]
	if batch == nil {
		return BillingBatch{}, fmt.Errorf("%w: batch %q", ErrBatchNotFound, batchID)
	}
	return batch.Batch, nil
}

// ListPeriodVersions 返回同一账期的全部版本（按版本序号排序），供账期明细导出样例使用。
func (f *FinanceBillingRun) ListPeriodVersions(period string) []BillVersion {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	versions := make([]BillVersion, 0)
	for _, record := range f.versions {
		if record.Version.Period == period {
			versions = append(versions, cloneBillVersion(record.Version))
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		if versions[i].Number != versions[j].Number {
			return versions[i].Number < versions[j].Number
		}
		return versions[i].ID < versions[j].ID
	})
	return versions
}

// GetCredits 返回某版本上的贷项调整副本。
func (f *FinanceBillingRun) GetCredits(versionID string) ([]CreditAdjustment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	record := f.versions[versionID]
	if record == nil {
		return nil, fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	return cloneCreditAdjustments(record.Credits), nil
}

// GetTrace 返回某版本上的留痕记录副本（调整、作废、发送、贷项等）。
func (f *FinanceBillingRun) GetTrace(versionID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	record := f.versions[versionID]
	if record == nil {
		return nil, fmt.Errorf("%w: version %q", ErrVersionNotFound, versionID)
	}
	return cloneStringSlice(record.Trace), nil
}

// Snapshot 导出批次、版本、行快照、贷项、留痕与当前槽位的一致快照。
func (f *FinanceBillingRun) Snapshot() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()

	envelope := snapshotEnvelope{
		Format:        1,
		VersionSeq:    f.versionSeq,
		PeriodCurrent: make(map[string]string, len(f.periodCurrent)),
		Batches:       make(map[string]*batchDTO, len(f.batches)),
		Versions:      make(map[string]*versionDTO, len(f.versions)),
	}
	for period, versionID := range f.periodCurrent {
		envelope.PeriodCurrent[period] = versionID
	}
	for batchID, batch := range f.batches {
		envelope.Batches[batchID] = &batchDTO{
			Batch:          batch.Batch,
			PendingVersion: batch.PendingVersion,
			LastLines:      cloneBillLines(batch.LastLines),
			PreRoundStatus: batch.PreRoundStatus,
			CreatedAt:      batch.CreatedAt,
		}
	}
	for versionID, record := range f.versions {
		dto := &versionDTO{
			Version:  cloneBillVersion(record.Version),
			Reviewed: record.Reviewed,
			Credits:  cloneCreditAdjustments(record.Credits),
			Trace:    cloneStringSlice(record.Trace),
			BasedOn:  record.BasedOn,
			SentAt:   record.SentAt,
		}
		if record.FirstSent != nil {
			first := cloneSentBill(record.FirstSent)
			dto.FirstSent = &first
		}
		envelope.Versions[versionID] = dto
	}
	return json.MarshalIndent(envelope, "", "  ")
}

// Restore 从快照原子恢复全部状态；恢复后当前版本、已发送行金额与贷项回到快照时刻。
func (f *FinanceBillingRun) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("restore finance billing snapshot: %w", err)
	}

	batches := make(map[string]*batchRecord, len(envelope.Batches))
	for batchID, dto := range envelope.Batches {
		batches[batchID] = &batchRecord{
			Batch:          dto.Batch,
			PendingVersion: dto.PendingVersion,
			LastLines:      cloneBillLines(dto.LastLines),
			PreRoundStatus: dto.PreRoundStatus,
			CreatedAt:      dto.CreatedAt,
		}
	}
	versions := make(map[string]*versionRecord, len(envelope.Versions))
	for versionID, dto := range envelope.Versions {
		record := &versionRecord{
			Version:  cloneBillVersion(dto.Version),
			Reviewed: dto.Reviewed,
			Credits:  cloneCreditAdjustments(dto.Credits),
			Trace:    cloneStringSlice(dto.Trace),
			BasedOn:  dto.BasedOn,
			SentAt:   dto.SentAt,
		}
		if dto.FirstSent != nil {
			first := cloneSentBill(dto.FirstSent)
			record.FirstSent = &first
		}
		versions[versionID] = record
	}
	periodCurrent := make(map[string]string, len(envelope.PeriodCurrent))
	for period, versionID := range envelope.PeriodCurrent {
		periodCurrent[period] = versionID
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.initLocked()
	f.batches = batches
	f.versions = versions
	f.periodCurrent = periodCurrent
	f.versionSeq = envelope.VersionSeq
	return nil
}
