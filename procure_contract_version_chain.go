package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// MaxRenewals 是同一采购合同允许签署的续约次数上限。
const MaxRenewals = 5

const (
	VersionCurrent    = "current"
	VersionSuperseded = "superseded"
	DraftOpen         = "open"
	DraftSigned       = "signed"
	DraftAbandoned    = "abandoned"
	dateLayout        = "2006-01-02"

	snapshotFormat   = "gsb/batch55-go-app-procure-06/procure-version-chain"
	snapshotSchemaV1 = 1
)

var (
	// ErrContractNotFound 表示合同不存在。
	ErrContractNotFound = errors.New("procure contract not found")
	// ErrDraftNotFound 表示续约草稿不存在。
	ErrDraftNotFound = errors.New("procure draft not found")
	// ErrInvalidArgument 表示标识、条款或日期等入参问题。
	ErrInvalidArgument = errors.New("procure invalid argument")
	// ErrContractExists 表示合同编号重复。
	ErrContractExists = errors.New("procure contract exists")
	// ErrOpenDraftExists 表示同一合同已有开放续约草稿。
	ErrOpenDraftExists = errors.New("procure open draft exists")
	// ErrRenewalLimit 表示合同续约次数已达上限。
	ErrRenewalLimit = errors.New("procure renewal limit reached")
	// ErrDiffNotDeclared 表示条款被改动却没有登记差异。
	ErrDiffNotDeclared = errors.New("procure diff not declared")
	// ErrEffectiveMismatch 表示新版本生效期与旧版本不衔接。
	ErrEffectiveMismatch = errors.New("procure effective term mismatch")
	// ErrStateConflict 表示当前草稿状态不允许该操作。
	ErrStateConflict = errors.New("procure state conflict")
	// ErrClauseNotFound 表示条款号不存在。
	ErrClauseNotFound = errors.New("procure clause not found")
	// ErrBadSnapshot 表示快照载荷无法解析或校验失败。
	ErrBadSnapshot = errors.New("procure bad snapshot")

	errSnapshotCorrupt = errors.New("procure snapshot payload corrupt")
)

// ContractVersion 是合同版本链上的一个只读版本。
type ContractVersion struct {
	ContractID    string
	Version       int
	Clauses       map[string]string
	EffectiveFrom string
	EffectiveTo   string
	Status        string
}

// ClauseDiff 是一条逐条登记的条款差异。
type ClauseDiff struct {
	ClauseNumber string
	OldValue     string
	NewValue     string
}

// RenewalDraft 是从当前版本派生的续约草稿。
type RenewalDraft struct {
	ID            string
	ContractID    string
	BaseVersion   int
	Clauses       map[string]string
	Diffs         []ClauseDiff
	EffectiveFrom string
	EffectiveTo   string
	Status        string
}

type contractRecord struct {
	ID          string
	Current     int
	Renewals    int
	Versions    []*ContractVersion
	OpenDraftID string
}

// ProcureContractVersionChain 维护采购合同版本链与续约草稿。
type ProcureContractVersionChain struct {
	mu sync.Mutex

	contracts map[string]*contractRecord
	drafts    map[string]*RenewalDraft

	// deletedClauses 记录每个草稿中被显式登记删除的条款号。
	deletedClauses map[string]map[string]bool
	// signedVersions 记录每个已签草稿生成的版本号，用于重复签署幂等返回。
	signedVersions map[string]int

	nextDraft int
}

// NewProcureContractVersionChain 创建采购合同版本链管理器。
func NewProcureContractVersionChain() *ProcureContractVersionChain {
	return &ProcureContractVersionChain{
		contracts:      make(map[string]*contractRecord),
		drafts:         make(map[string]*RenewalDraft),
		deletedClauses: make(map[string]map[string]bool),
		signedVersions: make(map[string]int),
	}
}

// parseDate 以严格的 YYYY-MM-DD 形式解析日期，拒绝格式错误或不存在的日期。
func parseDate(value string) (time.Time, bool) {
	if len(value) != len(dateLayout) || value[4] != '-' || value[7] != '-' {
		return time.Time{}, false
	}
	parsed, err := time.Parse(dateLayout, value)
	if err != nil || parsed.Format(dateLayout) != value {
		return time.Time{}, false
	}
	return parsed, true
}

// nextDay 返回 date 次日的 YYYY-MM-DD 字符串。
func nextDay(date string) (string, bool) {
	parsed, ok := parseDate(date)
	if !ok {
		return "", false
	}
	return parsed.AddDate(0, 0, 1).Format(dateLayout), true
}

// cloneClauses 返回条款映射的深拷贝。
func cloneClauses(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

// sortedDiffs 按条款号升序返回差异清单的拷贝。
func sortedDiffs(in []ClauseDiff) []ClauseDiff {
	out := make([]ClauseDiff, len(in))
	copy(out, in)
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].ClauseNumber < out[j].ClauseNumber
	})
	return out
}

// cloneVersion 返回版本的深拷贝，调用方无法改写链上的只读版本。
func cloneVersion(in *ContractVersion) ContractVersion {
	return ContractVersion{
		ContractID:    in.ContractID,
		Version:       in.Version,
		Clauses:       cloneClauses(in.Clauses),
		EffectiveFrom: in.EffectiveFrom,
		EffectiveTo:   in.EffectiveTo,
		Status:        in.Status,
	}
}

// cloneDraft 返回草稿的深拷贝。
func cloneDraft(in *RenewalDraft) *RenewalDraft {
	return &RenewalDraft{
		ID:            in.ID,
		ContractID:    in.ContractID,
		BaseVersion:   in.BaseVersion,
		Clauses:       cloneClauses(in.Clauses),
		Diffs:         sortedDiffs(in.Diffs),
		EffectiveFrom: in.EffectiveFrom,
		EffectiveTo:   in.EffectiveTo,
		Status:        in.Status,
	}
}

// upsertDiff 按条款号写入差异，同一条款重复登记以最后一次为准并保持升序。
func upsertDiff(draft *RenewalDraft, entry ClauseDiff) {
	for index := range draft.Diffs {
		if draft.Diffs[index].ClauseNumber == entry.ClauseNumber {
			draft.Diffs[index] = entry
			sort.SliceStable(draft.Diffs, func(i, j int) bool {
				return draft.Diffs[i].ClauseNumber < draft.Diffs[j].ClauseNumber
			})
			return
		}
	}
	draft.Diffs = append(draft.Diffs, entry)
	sort.SliceStable(draft.Diffs, func(i, j int) bool {
		return draft.Diffs[i].ClauseNumber < draft.Diffs[j].ClauseNumber
	})
}

// validateRegistrationInput 校验登记入参，返回解析后的生效日期。
func validateRegistrationInput(contractID string, clauses map[string]string, effectiveFrom, effectiveTo string) (time.Time, time.Time, error) {
	if strings.TrimSpace(contractID) == "" {
		return time.Time{}, time.Time{}, ErrInvalidArgument
	}
	if len(clauses) == 0 {
		return time.Time{}, time.Time{}, ErrInvalidArgument
	}
	for clauseNumber := range clauses {
		if strings.TrimSpace(clauseNumber) == "" {
			return time.Time{}, time.Time{}, ErrInvalidArgument
		}
	}
	from, okFrom := parseDate(effectiveFrom)
	to, okTo := parseDate(effectiveTo)
	if !okFrom || !okTo || from.After(to) {
		return time.Time{}, time.Time{}, ErrInvalidArgument
	}
	return from, to, nil
}

// validateDraftLocked 全量比对草稿与派生基准版本：
// 未列差异、差异新旧值与草稿不一致、删除已登记但条款仍保留，均判为 ErrDiffNotDeclared。
func (c *ProcureContractVersionChain) validateDraftLocked(draft *RenewalDraft) error {
	record := c.contracts[draft.ContractID]
	if record == nil {
		return ErrContractNotFound
	}
	if draft.BaseVersion < 1 || draft.BaseVersion > len(record.Versions) {
		return ErrDraftNotFound
	}
	base := record.Versions[draft.BaseVersion-1]
	deletedSet := c.deletedClauses[draft.ID]

	declared := make(map[string]ClauseDiff, len(draft.Diffs))
	for _, diff := range draft.Diffs {
		declared[diff.ClauseNumber] = diff
	}

	for clauseNumber, baseValue := range base.Clauses {
		draftValue, present := draft.Clauses[clauseNumber]
		diff, hasDiff := declared[clauseNumber]

		if !present {
			// 条款在草稿中缺失：必须持有显式删除登记，且旧值与基准一致。
			if !hasDiff || !deletedSet[clauseNumber] || diff.OldValue != baseValue {
				return ErrDiffNotDeclared
			}
			continue
		}

		if deletedSet[clauseNumber] {
			// 已登记删除，条款却仍保留在草稿中。
			return ErrDiffNotDeclared
		}

		if baseValue == draftValue {
			// 未改动的条款按原值继承；若登记了差异，新值必须与草稿值一致。
			if hasDiff && diff.NewValue != draftValue {
				return ErrDiffNotDeclared
			}
			continue
		}

		// 条款值相对基准发生变化：必须逐条登记，且旧值/新值与派生结果完全一致。
		if !hasDiff || diff.OldValue != baseValue || diff.NewValue != draftValue {
			return ErrDiffNotDeclared
		}
	}

	// 差异清单只能引用基准版本中真实存在的条款号。
	for clauseNumber := range declared {
		if _, ok := base.Clauses[clauseNumber]; !ok {
			return ErrDiffNotDeclared
		}
	}
	return nil
}

// RegisterContract 登记采购合同并生成第一版。
func (c *ProcureContractVersionChain) RegisterContract(contractID string, clauses map[string]string, effectiveFrom, effectiveTo string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if _, _, err := validateRegistrationInput(contractID, clauses, effectiveFrom, effectiveTo); err != nil {
		return 0, err
	}
	if _, exists := c.contracts[contractID]; exists {
		return 0, ErrContractExists
	}

	version := &ContractVersion{
		ContractID:    contractID,
		Version:       1,
		Clauses:       cloneClauses(clauses),
		EffectiveFrom: effectiveFrom,
		EffectiveTo:   effectiveTo,
		Status:        VersionCurrent,
	}
	c.contracts[contractID] = &contractRecord{
		ID:          contractID,
		Current:     1,
		Renewals:    0,
		Versions:    []*ContractVersion{version},
		OpenDraftID: "",
	}
	return 1, nil
}

// CreateRenewalDraft 从当前版本派生一个续约草稿。
func (c *ProcureContractVersionChain) CreateRenewalDraft(contractID string) (*RenewalDraft, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, exists := c.contracts[contractID]
	if !exists {
		return nil, ErrContractNotFound
	}
	if record.OpenDraftID != "" {
		return nil, ErrOpenDraftExists
	}
	if record.Renewals >= MaxRenewals {
		return nil, ErrRenewalLimit
	}

	base := record.Versions[record.Current-1]
	baseFrom, okFrom := parseDate(base.EffectiveFrom)
	baseTo, okTo := parseDate(base.EffectiveTo)
	if !okFrom || !okTo {
		return nil, ErrInvalidArgument
	}
	durationDays := int(baseTo.Sub(baseFrom) / (24 * time.Hour))
	draftFrom := baseTo.AddDate(0, 0, 1)
	draftTo := draftFrom.AddDate(0, 0, durationDays)

	c.nextDraft++
	draft := &RenewalDraft{
		ID:            fmt.Sprintf("draft-%d", c.nextDraft),
		ContractID:    contractID,
		BaseVersion:   base.Version,
		Clauses:       cloneClauses(base.Clauses),
		Diffs:         []ClauseDiff{},
		EffectiveFrom: draftFrom.Format(dateLayout),
		EffectiveTo:   draftTo.Format(dateLayout),
		Status:        DraftOpen,
	}
	c.drafts[draft.ID] = draft
	c.deletedClauses[draft.ID] = make(map[string]bool)
	record.OpenDraftID = draft.ID
	return cloneDraft(draft), nil
}

// SetDraftClause 直接改写草稿中的条款值；该改写本身不登记差异。
func (c *ProcureContractVersionChain) SetDraftClause(draftID, clauseNumber, value string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return ErrDraftNotFound
	}
	if draft.Status != DraftOpen {
		return ErrStateConflict
	}
	if _, exists := draft.Clauses[clauseNumber]; !exists {
		return ErrClauseNotFound
	}
	draft.Clauses[clauseNumber] = value
	return nil
}

// RecordClauseDiff 登记一条条款差异并同步草稿条款值。
func (c *ProcureContractVersionChain) RecordClauseDiff(draftID, clauseNumber, newValue string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return ErrDraftNotFound
	}
	if draft.Status != DraftOpen {
		return ErrStateConflict
	}
	record := c.contracts[draft.ContractID]
	if record == nil {
		return ErrContractNotFound
	}
	base := record.Versions[draft.BaseVersion-1]
	oldValue, exists := base.Clauses[clauseNumber]
	if !exists {
		return ErrClauseNotFound
	}
	if _, present := draft.Clauses[clauseNumber]; !present {
		return ErrClauseNotFound
	}

	upsertDiff(draft, ClauseDiff{
		ClauseNumber: clauseNumber,
		OldValue:     oldValue,
		NewValue:     newValue,
	})
	draft.Clauses[clauseNumber] = newValue
	return nil
}

// DeleteClause 在草稿中删除一条条款并登记删除差异。
func (c *ProcureContractVersionChain) DeleteClause(draftID, clauseNumber string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return ErrDraftNotFound
	}
	if draft.Status != DraftOpen {
		return ErrStateConflict
	}
	if _, exists := draft.Clauses[clauseNumber]; !exists {
		return ErrClauseNotFound
	}
	record := c.contracts[draft.ContractID]
	if record == nil {
		return ErrContractNotFound
	}
	base := record.Versions[draft.BaseVersion-1]
	oldValue, exists := base.Clauses[clauseNumber]
	if !exists {
		return ErrClauseNotFound
	}

	delete(draft.Clauses, clauseNumber)
	if c.deletedClauses[draft.ID] == nil {
		c.deletedClauses[draft.ID] = make(map[string]bool)
	}
	c.deletedClauses[draft.ID][clauseNumber] = true
	upsertDiff(draft, ClauseDiff{
		ClauseNumber: clauseNumber,
		OldValue:     oldValue,
		NewValue:     "",
	})
	return nil
}

// ValidateDraft 校验草稿的全部改动都已在差异清单中逐条列出。
func (c *ProcureContractVersionChain) ValidateDraft(draftID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return ErrDraftNotFound
	}
	return c.validateDraftLocked(draft)
}

// SetDraftTerm 设置续约草稿的生效区间。
func (c *ProcureContractVersionChain) SetDraftTerm(draftID, from, to string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return ErrDraftNotFound
	}
	if draft.Status != DraftOpen {
		return ErrStateConflict
	}
	fromTime, okFrom := parseDate(from)
	toTime, okTo := parseDate(to)
	if !okFrom || !okTo || fromTime.After(toTime) {
		return ErrInvalidArgument
	}
	draft.EffectiveFrom = from
	draft.EffectiveTo = to
	return nil
}

// SignRenewal 签署续约草稿并派生新版本；同一草稿重复签署返回同一版本号。
func (c *ProcureContractVersionChain) SignRenewal(draftID string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return 0, ErrDraftNotFound
	}
	if draft.Status == DraftSigned {
		if version, ok := c.signedVersions[draftID]; ok {
			return version, nil
		}
		return draft.BaseVersion + 1, nil
	}
	if draft.Status != DraftOpen {
		return 0, ErrStateConflict
	}

	if err := c.validateDraftLocked(draft); err != nil {
		return 0, err
	}

	record := c.contracts[draft.ContractID]
	if record == nil {
		return 0, ErrContractNotFound
	}
	current := record.Versions[record.Current-1]
	expectedFrom, ok := nextDay(current.EffectiveTo)
	if !ok || draft.EffectiveFrom != expectedFrom {
		return 0, ErrEffectiveMismatch
	}

	newVersionNumber := record.Current + 1
	newVersion := &ContractVersion{
		ContractID:    draft.ContractID,
		Version:       newVersionNumber,
		Clauses:       cloneClauses(draft.Clauses),
		EffectiveFrom: draft.EffectiveFrom,
		EffectiveTo:   draft.EffectiveTo,
		Status:        VersionCurrent,
	}
	current.Status = VersionSuperseded
	record.Versions = append(record.Versions, newVersion)
	record.Current = newVersionNumber
	record.Renewals++
	record.OpenDraftID = ""

	draft.Status = DraftSigned
	c.signedVersions[draftID] = newVersionNumber
	return newVersionNumber, nil
}

// AbandonDraft 废弃一个开放续约草稿并释放开放草稿名额。
func (c *ProcureContractVersionChain) AbandonDraft(draftID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return ErrDraftNotFound
	}
	if draft.Status != DraftOpen {
		return ErrStateConflict
	}
	draft.Status = DraftAbandoned
	if record := c.contracts[draft.ContractID]; record != nil && record.OpenDraftID == draft.ID {
		record.OpenDraftID = ""
	}
	return nil
}

// VersionChain 返回合同从旧到新的版本链副本。
func (c *ProcureContractVersionChain) VersionChain(contractID string) ([]ContractVersion, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, exists := c.contracts[contractID]
	if !exists {
		return nil, ErrContractNotFound
	}
	chain := make([]ContractVersion, 0, len(record.Versions))
	for _, version := range record.Versions {
		chain = append(chain, cloneVersion(version))
	}
	return chain, nil
}

// Clauses 返回指定版本的条款副本。
func (c *ProcureContractVersionChain) Clauses(contractID string, version int) (map[string]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, exists := c.contracts[contractID]
	if !exists {
		return nil, ErrContractNotFound
	}
	if version < 1 || version > len(record.Versions) {
		return nil, fmt.Errorf("%w: version %d", ErrInvalidArgument, version)
	}
	return cloneClauses(record.Versions[version-1].Clauses), nil
}

// CurrentVersion 返回合同当前版本号。
func (c *ProcureContractVersionChain) CurrentVersion(contractID string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	record, exists := c.contracts[contractID]
	if !exists {
		return 0, ErrContractNotFound
	}
	return record.Current, nil
}

// RenewalCount 返回合同已经签署的续约次数。
func (c *ProcureContractVersionChain) RenewalCount(contractID string) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	if record, exists := c.contracts[contractID]; exists {
		return record.Renewals
	}
	return 0
}

// Draft 返回续约草稿的副本。
func (c *ProcureContractVersionChain) Draft(draftID string) (*RenewalDraft, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	draft := c.drafts[draftID]
	if draft == nil {
		return nil, ErrDraftNotFound
	}
	return cloneDraft(draft), nil
}

// snapshotPayload 是快照的字节表示。
type snapshotPayload struct {
	Format    string         `json:"format"`
	Schema    int            `json:"schemaVersion"`
	NextDraft int            `json:"nextDraft"`
	Contracts []snapContract `json:"contracts"`
	Drafts    []snapDraft    `json:"drafts"`
}

type snapContract struct {
	ID          string        `json:"id"`
	Current     int           `json:"current"`
	Renewals    int           `json:"renewals"`
	OpenDraftID string        `json:"openDraftId"`
	Versions    []snapVersion `json:"versions"`
}

type snapVersion struct {
	ContractID    string            `json:"contractId"`
	Version       int               `json:"version"`
	Clauses       map[string]string `json:"clauses"`
	EffectiveFrom string            `json:"effectiveFrom"`
	EffectiveTo   string            `json:"effectiveTo"`
	Status        string            `json:"status"`
}

type snapDraft struct {
	ID            string            `json:"id"`
	ContractID    string            `json:"contractId"`
	BaseVersion   int               `json:"baseVersion"`
	Clauses       map[string]string `json:"clauses"`
	Diffs         []snapDiff        `json:"diffs"`
	EffectiveFrom string            `json:"effectiveFrom"`
	EffectiveTo   string            `json:"effectiveTo"`
	Status        string            `json:"status"`
	SignedVersion int               `json:"signedVersion"`
}

type snapDiff struct {
	ClauseNumber string `json:"clauseNumber"`
	OldValue     string `json:"oldValue"`
	NewValue     string `json:"newValue"`
	Deleted      bool   `json:"deleted"`
}

// ExportSnapshot 导出合同版本链、每版条款、差异清单、草稿状态与当前指针。
func (c *ProcureContractVersionChain) ExportSnapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := snapshotPayload{
		Format:    snapshotFormat,
		Schema:    snapshotSchemaV1,
		NextDraft: c.nextDraft,
	}
	for _, record := range c.contracts {
		contractSnap := snapContract{
			ID:          record.ID,
			Current:     record.Current,
			Renewals:    record.Renewals,
			OpenDraftID: record.OpenDraftID,
		}
		for _, version := range record.Versions {
			contractSnap.Versions = append(contractSnap.Versions, snapVersion{
				ContractID:    version.ContractID,
				Version:       version.Version,
				Clauses:       cloneClauses(version.Clauses),
				EffectiveFrom: version.EffectiveFrom,
				EffectiveTo:   version.EffectiveTo,
				Status:        version.Status,
			})
		}
		payload.Contracts = append(payload.Contracts, contractSnap)
	}
	for _, draft := range c.drafts {
		draftSnap := snapDraft{
			ID:            draft.ID,
			ContractID:    draft.ContractID,
			BaseVersion:   draft.BaseVersion,
			Clauses:       cloneClauses(draft.Clauses),
			EffectiveFrom: draft.EffectiveFrom,
			EffectiveTo:   draft.EffectiveTo,
			Status:        draft.Status,
			SignedVersion: c.signedVersions[draft.ID],
		}
		deletedSet := c.deletedClauses[draft.ID]
		for _, diff := range draft.Diffs {
			draftSnap.Diffs = append(draftSnap.Diffs, snapDiff{
				ClauseNumber: diff.ClauseNumber,
				OldValue:     diff.OldValue,
				NewValue:     diff.NewValue,
				Deleted:      deletedSet[diff.ClauseNumber],
			})
		}
		payload.Drafts = append(payload.Drafts, draftSnap)
	}
	return json.MarshalIndent(payload, "", "  ")
}

// validateSnapshotPayload 在提交恢复前完整校验载荷的结构与引用一致性。
func validateSnapshotPayload(payload *snapshotPayload) error {
	if payload.Format != snapshotFormat || payload.Schema != snapshotSchemaV1 {
		return errSnapshotCorrupt
	}
	if payload.NextDraft < 0 || len(payload.Drafts) > payload.NextDraft {
		return errSnapshotCorrupt
	}

	versionCount := make(map[string]int, len(payload.Contracts))
	contractSet := make(map[string]bool, len(payload.Contracts))
	for _, contract := range payload.Contracts {
		if strings.TrimSpace(contract.ID) == "" || contractSet[contract.ID] {
			return errSnapshotCorrupt
		}
		contractSet[contract.ID] = true
		if len(contract.Versions) == 0 || contract.Current < 1 || contract.Current > len(contract.Versions) || contract.Renewals < 0 {
			return errSnapshotCorrupt
		}
		for index, version := range contract.Versions {
			if version.Version != index+1 || version.ContractID != contract.ID {
				return errSnapshotCorrupt
			}
			if version.Clauses == nil {
				return errSnapshotCorrupt
			}
			from, okFrom := parseDate(version.EffectiveFrom)
			to, okTo := parseDate(version.EffectiveTo)
			if !okFrom || !okTo || from.After(to) {
				return errSnapshotCorrupt
			}
			if version.Status != VersionCurrent && version.Status != VersionSuperseded {
				return errSnapshotCorrupt
			}
		}
		if contract.Versions[contract.Current-1].Status != VersionCurrent {
			return errSnapshotCorrupt
		}
		for index, version := range contract.Versions {
			if index != contract.Current-1 && version.Status != VersionSuperseded {
				return errSnapshotCorrupt
			}
		}
		versionCount[contract.ID] = len(contract.Versions)
	}

	draftIndex := make(map[string]*snapDraft, len(payload.Drafts))
	openDraftByContract := make(map[string]string)
	for index := range payload.Drafts {
		draft := &payload.Drafts[index]
		if strings.TrimSpace(draft.ID) == "" || draftIndex[draft.ID] != nil {
			return errSnapshotCorrupt
		}
		draftIndex[draft.ID] = draft

		if !contractSet[draft.ContractID] {
			return errSnapshotCorrupt
		}
		if draft.BaseVersion < 1 || draft.BaseVersion > versionCount[draft.ContractID] {
			return errSnapshotCorrupt
		}
		if draft.Clauses == nil {
			return errSnapshotCorrupt
		}
		from, okFrom := parseDate(draft.EffectiveFrom)
		to, okTo := parseDate(draft.EffectiveTo)
		if !okFrom || !okTo || from.After(to) {
			return errSnapshotCorrupt
		}
		switch draft.Status {
		case DraftOpen, DraftSigned, DraftAbandoned:
		default:
			return errSnapshotCorrupt
		}

		diffNumbers := make(map[string]bool, len(draft.Diffs))
		for _, diff := range draft.Diffs {
			if strings.TrimSpace(diff.ClauseNumber) == "" || diffNumbers[diff.ClauseNumber] {
				return errSnapshotCorrupt
			}
			diffNumbers[diff.ClauseNumber] = true
		}

		if draft.Status == DraftOpen {
			if existing := openDraftByContract[draft.ContractID]; existing != "" {
				return errSnapshotCorrupt
			}
			openDraftByContract[draft.ContractID] = draft.ID
		}
		if draft.Status == DraftSigned && draft.SignedVersion != 0 {
			if draft.SignedVersion < 1 || draft.SignedVersion > versionCount[draft.ContractID] {
				return errSnapshotCorrupt
			}
		}
	}

	for _, contract := range payload.Contracts {
		if contract.OpenDraftID == "" {
			if openDraftByContract[contract.ID] != "" {
				return errSnapshotCorrupt
			}
			continue
		}
		openDraft := draftIndex[contract.OpenDraftID]
		if openDraft == nil || openDraft.Status != DraftOpen || openDraft.ContractID != contract.ID {
			return errSnapshotCorrupt
		}
		if openDraftByContract[contract.ID] != contract.OpenDraftID {
			return errSnapshotCorrupt
		}
	}
	return nil
}

// RestoreSnapshot 从快照恢复版本链与草稿；载荷损坏时返回 ErrBadSnapshot且不改动当前状态。
func (c *ProcureContractVersionChain) RestoreSnapshot(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshotPayload(&payload); err != nil {
		return ErrBadSnapshot
	}

	contracts := make(map[string]*contractRecord, len(payload.Contracts))
	for _, contractSnap := range payload.Contracts {
		record := &contractRecord{
			ID:          contractSnap.ID,
			Current:     contractSnap.Current,
			Renewals:    contractSnap.Renewals,
			OpenDraftID: contractSnap.OpenDraftID,
		}
		for _, versionSnap := range contractSnap.Versions {
			record.Versions = append(record.Versions, &ContractVersion{
				ContractID:    versionSnap.ContractID,
				Version:       versionSnap.Version,
				Clauses:       cloneClauses(versionSnap.Clauses),
				EffectiveFrom: versionSnap.EffectiveFrom,
				EffectiveTo:   versionSnap.EffectiveTo,
				Status:        versionSnap.Status,
			})
		}
		contracts[record.ID] = record
	}

	drafts := make(map[string]*RenewalDraft, len(payload.Drafts))
	deletedClauses := make(map[string]map[string]bool, len(payload.Drafts))
	signedVersions := make(map[string]int, len(payload.Drafts))
	for _, draftSnap := range payload.Drafts {
		draft := &RenewalDraft{
			ID:            draftSnap.ID,
			ContractID:    draftSnap.ContractID,
			BaseVersion:   draftSnap.BaseVersion,
			Clauses:       cloneClauses(draftSnap.Clauses),
			EffectiveFrom: draftSnap.EffectiveFrom,
			EffectiveTo:   draftSnap.EffectiveTo,
			Status:        draftSnap.Status,
		}
		deletedSet := make(map[string]bool)
		for _, diffSnap := range draftSnap.Diffs {
			draft.Diffs = append(draft.Diffs, ClauseDiff{
				ClauseNumber: diffSnap.ClauseNumber,
				OldValue:     diffSnap.OldValue,
				NewValue:     diffSnap.NewValue,
			})
			if diffSnap.Deleted {
				deletedSet[diffSnap.ClauseNumber] = true
			}
		}
		deletedClauses[draft.ID] = deletedSet
		if draftSnap.Status == DraftSigned {
			if draftSnap.SignedVersion > 0 {
				signedVersions[draft.ID] = draftSnap.SignedVersion
			} else {
				signedVersions[draft.ID] = draftSnap.BaseVersion + 1
			}
		}
		drafts[draft.ID] = draft
	}

	// 全部解析与校验成功后才整体替换，保证恢复要么全成要么全不成。
	c.contracts = contracts
	c.drafts = drafts
	c.deletedClauses = deletedClauses
	c.signedVersions = signedVersions
	c.nextDraft = payload.NextDraft
	return nil
}
