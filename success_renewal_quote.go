package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// MaxValidDays 是报价自发送时刻起的有效期天数。
const MaxValidDays = 30

const (
	QuoteDraft      = "draft"
	QuoteApproved   = "approved"
	QuoteSent       = "sent"
	QuoteAccepted   = "accepted"
	QuoteRejected   = "rejected"
	QuoteExpired    = "expired"
	QuoteSuperseded = "superseded"
)

var (
	// ErrCustomerNotFound 表示客户不存在。
	ErrCustomerNotFound = errors.New("success customer not found")
	// ErrQuoteNotFound 表示续约报价不存在。
	ErrQuoteNotFound = errors.New("success quote not found")
	// ErrVersionNotFound 表示报价版本不存在。
	ErrVersionNotFound = errors.New("success quote version not found")
	// ErrInvalidArgument 表示标识、金额或折扣等入参问题。
	ErrInvalidArgument = errors.New("success invalid argument")
	// ErrDuplicateCustomer 表示客户编号重复。
	ErrDuplicateCustomer = errors.New("success customer exists")
	// ErrRoleNotAllowed 表示审批角色与折扣档不匹配。
	ErrRoleNotAllowed = errors.New("success approval role not allowed")
	// ErrApprovalRequired 表示跨档报价缺少对应角色的批准。
	ErrApprovalRequired = errors.New("success approval required")
	// ErrNotCurrent 表示操作对象不是当前版本。
	ErrNotCurrent = errors.New("success quote version not current")
	// ErrNotSent 表示报价尚未发送。
	ErrNotSent = errors.New("success quote not sent")
	// ErrImmutable 表示报价发送后金额不可直接修改。
	ErrImmutable = errors.New("success quote immutable")
	// ErrExpired 表示报价已经超过有效期。
	ErrExpired = errors.New("success quote expired")
	// ErrInvalidState 表示当前状态不允许该操作。
	ErrInvalidState = errors.New("success invalid state")
	// ErrContractBound 表示合同已与另一报价版本绑定。
	ErrContractBound = errors.New("success contract already bound")
)

// SupersededError 表示客户接受的报价版本已被替代，并带回当前版本号。
type SupersededError struct {
	CurrentVersion int
}

func (e *SupersededError) Error() string {
	return "success quote version superseded"
}

// ExpiredError 表示报价已过有效期，并带回当前仍有效的版本号。
type ExpiredError struct {
	CurrentVersion int
}

func (e *ExpiredError) Error() string {
	return "success quote expired"
}

// Unwrap 让调用方既可以用 errors.As 获取版本号，也可以用 errors.Is 判断过期。
func (e *ExpiredError) Unwrap() error {
	return ErrExpired
}

// Customer 是续约报价对应的客户。
type Customer struct {
	ID   string
	Name string
}

// QuoteVersion 是续约报价的一个版本。
type QuoteVersion struct {
	QuoteID      string
	Version      int
	Amount       int64
	DiscountPct  int
	Tier         int
	Status       string
	CustomerName string
	CreatedAt    int64
	ValidUntil   int64
}

// DiscountApproval 是引用报价版本与折扣档的审批记录。
type DiscountApproval struct {
	QuoteID  string
	Version  int
	Tier     int
	Role     string
	Approved bool
}

// ContractDraft 是由报价版本唯一生成的合同草稿。
type ContractDraft struct {
	ID           string
	QuoteID      string
	QuoteVersion int
	CustomerID   string
	CustomerName string
	Amount       int64
	NameNote     string
}

// QuoteTerms 是报价版本链、审批结论与合同绑定的汇总视图。
type QuoteTerms struct {
	QuoteID        string
	CurrentVersion int
	Versions       []QuoteVersion
	Approvals      []DiscountApproval
	Contract       *ContractDraft
}

type quoteRecord struct {
	ID         string
	CustomerID string
	Current    int
	Versions   []*QuoteVersion
	Approvals  map[int]*DiscountApproval
	Contract   *ContractDraft
}

// SuccessRenewalQuote 维护续约报价的折扣分档、审批与合同绑定。
type SuccessRenewalQuote struct {
	mu        sync.Mutex
	customers map[string]*Customer
	quotes    map[string]*quoteRecord
}

// NewSuccessRenewalQuote 创建续约报价管理器。
func NewSuccessRenewalQuote() *SuccessRenewalQuote {
	return &SuccessRenewalQuote{
		customers: make(map[string]*Customer),
		quotes:    make(map[string]*quoteRecord),
	}
}

// RegisterCustomer 登记一个客户及其抬头。
func (s *SuccessRenewalQuote) RegisterCustomer(customerID, name string) error {
	if strings.TrimSpace(customerID) == "" || strings.TrimSpace(name) == "" {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.customers[customerID]; ok {
		return ErrDuplicateCustomer
	}
	s.customers[customerID] = &Customer{ID: customerID, Name: name}
	return nil
}

// RenameCustomer 修改客户抬头，不改变已存在的报价版本。
func (s *SuccessRenewalQuote) RenameCustomer(customerID, newName string) error {
	if strings.TrimSpace(customerID) == "" || strings.TrimSpace(newName) == "" {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	customer, ok := s.customers[customerID]
	if !ok {
		return ErrCustomerNotFound
	}
	customer.Name = newName
	return nil
}

// TierForDiscount 按折扣百分比返回固定三档中的档位。
func (s *SuccessRenewalQuote) TierForDiscount(discountPct int) int {
	switch {
	case discountPct < 0:
		return 0
	case discountPct <= 10:
		return 1
	case discountPct <= 20:
		return 2
	default:
		return 3
	}
}

// DraftQuote 创建报价草稿；已有报价时追加一个新版本。
func (s *SuccessRenewalQuote) DraftQuote(quoteID, customerID string, amount int64, discountPct int, now int64) (*QuoteVersion, error) {
	if strings.TrimSpace(quoteID) == "" || strings.TrimSpace(customerID) == "" {
		return nil, ErrInvalidArgument
	}
	if amount <= 0 || discountPct < 0 || discountPct > 50 {
		return nil, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	customer, ok := s.customers[customerID]
	if !ok {
		return nil, ErrCustomerNotFound
	}

	record, ok := s.quotes[quoteID]
	if !ok {
		record = &quoteRecord{
			ID:         quoteID,
			CustomerID: customerID,
			Current:    1,
			Approvals:  make(map[int]*DiscountApproval),
		}
		s.quotes[quoteID] = record
	} else if record.CustomerID != customerID {
		return nil, ErrInvalidArgument
	}

	version := &QuoteVersion{
		QuoteID:      quoteID,
		Version:      len(record.Versions) + 1,
		Amount:       amount,
		DiscountPct:  discountPct,
		Tier:         s.TierForDiscount(discountPct),
		Status:       QuoteDraft,
		CustomerName: customer.Name,
		CreatedAt:    now,
	}
	record.Versions = append(record.Versions, version)
	return cloneVersion(version), nil
}

// ReviseAmount 修改尚未发送的报价版本金额。
func (s *SuccessRenewalQuote) ReviseAmount(quoteID string, version int, newAmount int64) error {
	if strings.TrimSpace(quoteID) == "" {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return err
	}
	quoteVersion, err := versionLocked(record, version)
	if err != nil {
		return err
	}
	if quoteVersion.Status != QuoteDraft {
		return ErrImmutable
	}
	if newAmount <= 0 {
		return ErrInvalidArgument
	}
	quoteVersion.Amount = newAmount
	return nil
}

// SubmitApproval 按折扣档提交审批；档位与角色不匹配返回错误。
func (s *SuccessRenewalQuote) SubmitApproval(quoteID string, version int, role string) (*DiscountApproval, error) {
	if strings.TrimSpace(quoteID) == "" {
		return nil, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return nil, err
	}
	quoteVersion, err := versionLocked(record, version)
	if err != nil {
		return nil, err
	}

	requiredRole := approvalRoleForTier(quoteVersion.Tier)
	if requiredRole == "" || role != requiredRole {
		return nil, ErrRoleNotAllowed
	}

	if approval, ok := record.Approvals[version]; ok {
		return cloneApproval(approval), nil
	}
	if quoteVersion.Status != QuoteDraft {
		return nil, ErrInvalidState
	}

	approval := &DiscountApproval{
		QuoteID:  quoteID,
		Version:  version,
		Tier:     quoteVersion.Tier,
		Role:     role,
		Approved: true,
	}
	record.Approvals[version] = approval
	quoteVersion.Status = QuoteApproved
	return cloneApproval(approval), nil
}

// ApprovalFor 返回指定报价版本的审批记录。
func (s *SuccessRenewalQuote) ApprovalFor(quoteID string, version int) (*DiscountApproval, error) {
	if strings.TrimSpace(quoteID) == "" {
		return nil, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return nil, err
	}
	if _, err := versionLocked(record, version); err != nil {
		return nil, err
	}
	approval, ok := record.Approvals[version]
	if !ok {
		return nil, ErrApprovalRequired
	}
	return cloneApproval(approval), nil
}

// Send 发送当前版本报价并写入三十天有效期。
func (s *SuccessRenewalQuote) Send(quoteID string, version int, now int64) error {
	if strings.TrimSpace(quoteID) == "" {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return err
	}
	quoteVersion, err := versionLocked(record, version)
	if err != nil {
		return err
	}
	if record.Current != version {
		return ErrNotCurrent
	}
	if quoteVersion.Status != QuoteDraft && quoteVersion.Status != QuoteApproved {
		return ErrInvalidState
	}

	if requiredRole := approvalRoleForTier(quoteVersion.Tier); requiredRole != "" {
		approval, ok := record.Approvals[version]
		if !ok || !approval.Approved || approval.Role != requiredRole || approval.Tier != quoteVersion.Tier {
			return ErrApprovalRequired
		}
	}

	quoteVersion.Status = QuoteSent
	quoteVersion.ValidUntil = now + int64(MaxValidDays)*24*60*60
	return nil
}

// Supersede 把当前版本指针移动到另一版本。
func (s *SuccessRenewalQuote) Supersede(quoteID string, version int) error {
	if strings.TrimSpace(quoteID) == "" {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return err
	}
	if _, err := versionLocked(record, version); err != nil {
		return err
	}
	if version == record.Current {
		return nil
	}

	current, err := versionLocked(record, record.Current)
	if err != nil {
		return err
	}
	current.Status = QuoteSuperseded
	record.Current = version
	return nil
}

// Accept 按报价版本接受并生成唯一合同草稿。
func (s *SuccessRenewalQuote) Accept(quoteID string, version int, now int64) (*ContractDraft, error) {
	if strings.TrimSpace(quoteID) == "" {
		return nil, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return nil, err
	}
	quoteVersion, err := versionLocked(record, version)
	if err != nil {
		return nil, err
	}

	if record.Contract != nil {
		if record.Contract.QuoteVersion == version {
			return cloneContract(record.Contract), nil
		}
		return nil, ErrContractBound
	}

	if record.Current != version {
		if quoteVersion.Status == QuoteSuperseded {
			return nil, &SupersededError{CurrentVersion: record.Current}
		}
		return nil, ErrNotCurrent
	}

	switch quoteVersion.Status {
	case QuoteExpired:
		return nil, &ExpiredError{CurrentVersion: latestValidVersionLocked(record, now)}
	case QuoteSent:
		if now > quoteVersion.ValidUntil {
			currentValid := latestValidVersionLocked(record, now)
			quoteVersion.Status = QuoteExpired
			return nil, &ExpiredError{CurrentVersion: currentValid}
		}
	case QuoteDraft, QuoteApproved:
		return nil, ErrNotSent
	case QuoteSuperseded:
		return nil, &SupersededError{CurrentVersion: record.Current}
	default:
		return nil, ErrInvalidState
	}

	customer, ok := s.customers[record.CustomerID]
	if !ok {
		return nil, ErrCustomerNotFound
	}

	contract := &ContractDraft{
		ID:           fmt.Sprintf("CT-%s-v%d", record.ID, version),
		QuoteID:      record.ID,
		QuoteVersion: version,
		CustomerID:   record.CustomerID,
		CustomerName: customer.Name,
		Amount:       quoteVersion.Amount,
	}
	if customer.Name != quoteVersion.CustomerName {
		contract.NameNote = fmt.Sprintf("客户抬头由 %s 变更为 %s", quoteVersion.CustomerName, customer.Name)
	}

	quoteVersion.Status = QuoteAccepted
	record.Current = version
	record.Contract = contract
	return cloneContract(contract), nil
}

// Reject 拒绝一个已经发送的报价版本。
func (s *SuccessRenewalQuote) Reject(quoteID string, version int) error {
	if strings.TrimSpace(quoteID) == "" {
		return ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return err
	}
	quoteVersion, err := versionLocked(record, version)
	if err != nil {
		return err
	}

	switch quoteVersion.Status {
	case QuoteSent:
		quoteVersion.Status = QuoteRejected
		return nil
	case QuoteDraft, QuoteApproved:
		return ErrNotSent
	default:
		return ErrInvalidState
	}
}

// CurrentVersion 返回报价当前版本号。
func (s *SuccessRenewalQuote) CurrentVersion(quoteID string) (int, error) {
	if strings.TrimSpace(quoteID) == "" {
		return 0, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return 0, err
	}
	return record.Current, nil
}

// Version 返回指定报价版本的副本。
func (s *SuccessRenewalQuote) Version(quoteID string, version int) (*QuoteVersion, error) {
	if strings.TrimSpace(quoteID) == "" {
		return nil, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return nil, err
	}
	quoteVersion, err := versionLocked(record, version)
	if err != nil {
		return nil, err
	}
	return cloneVersion(quoteVersion), nil
}

// ContractFor 返回报价绑定的合同草稿。
func (s *SuccessRenewalQuote) ContractFor(quoteID string) (*ContractDraft, error) {
	if strings.TrimSpace(quoteID) == "" {
		return nil, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return nil, err
	}
	if record.Contract == nil {
		return nil, nil
	}
	return cloneContract(record.Contract), nil
}

// ContractCount 返回报价已生成的合同草稿数量。
func (s *SuccessRenewalQuote) ContractCount(quoteID string) int {
	if strings.TrimSpace(quoteID) == "" {
		return 0
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.quotes[quoteID]
	if !ok || record.Contract == nil {
		return 0
	}
	return 1
}

// SnapshotTerms 输出版本链、折扣档、审批结论与合同绑定。
func (s *SuccessRenewalQuote) SnapshotTerms(quoteID string) (QuoteTerms, error) {
	if strings.TrimSpace(quoteID) == "" {
		return QuoteTerms{}, ErrInvalidArgument
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, err := s.quoteLocked(quoteID)
	if err != nil {
		return QuoteTerms{}, err
	}

	terms := QuoteTerms{
		QuoteID:        record.ID,
		CurrentVersion: record.Current,
		Versions:       make([]QuoteVersion, 0, len(record.Versions)),
		Approvals:      make([]DiscountApproval, 0, len(record.Approvals)),
	}
	for _, quoteVersion := range record.Versions {
		terms.Versions = append(terms.Versions, *cloneVersion(quoteVersion))
	}
	sort.Slice(terms.Versions, func(i, j int) bool {
		return terms.Versions[i].Version < terms.Versions[j].Version
	})

	for _, approval := range record.Approvals {
		terms.Approvals = append(terms.Approvals, *cloneApproval(approval))
	}
	sort.Slice(terms.Approvals, func(i, j int) bool {
		if terms.Approvals[i].Version == terms.Approvals[j].Version {
			return terms.Approvals[i].Role < terms.Approvals[j].Role
		}
		return terms.Approvals[i].Version < terms.Approvals[j].Version
	})
	terms.Contract = cloneContract(record.Contract)
	return terms, nil
}

func (s *SuccessRenewalQuote) quoteLocked(quoteID string) (*quoteRecord, error) {
	record, ok := s.quotes[quoteID]
	if !ok {
		return nil, ErrQuoteNotFound
	}
	return record, nil
}

func versionLocked(record *quoteRecord, version int) (*QuoteVersion, error) {
	if version <= 0 || version > len(record.Versions) {
		return nil, ErrVersionNotFound
	}
	quoteVersion := record.Versions[version-1]
	if quoteVersion.Version != version {
		for _, candidate := range record.Versions {
			if candidate.Version == version {
				return candidate, nil
			}
		}
		return nil, ErrVersionNotFound
	}
	return quoteVersion, nil
}

func approvalRoleForTier(tier int) string {
	switch tier {
	case 2:
		return "sales_manager"
	case 3:
		return "finance_director"
	default:
		return ""
	}
}

func latestValidVersionLocked(record *quoteRecord, now int64) int {
	current := 0
	for _, quoteVersion := range record.Versions {
		if quoteVersion.Status == QuoteSent && now <= quoteVersion.ValidUntil && quoteVersion.Version > current {
			current = quoteVersion.Version
		}
	}
	return current
}

func cloneVersion(version *QuoteVersion) *QuoteVersion {
	if version == nil {
		return nil
	}
	clone := *version
	return &clone
}

func cloneApproval(approval *DiscountApproval) *DiscountApproval {
	if approval == nil {
		return nil
	}
	clone := *approval
	return &clone
}

func cloneContract(contract *ContractDraft) *ContractDraft {
	if contract == nil {
		return nil
	}
	clone := *contract
	return &clone
}
