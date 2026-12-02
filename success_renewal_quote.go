package task

import (
	"errors"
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
	ErrContractBound  = errors.New("success contract already bound")
	errNotImplemented = errors.New("success not implemented")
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
	return errNotImplemented
}

// RenameCustomer 修改客户抬头，不改变已存在的报价版本。
func (s *SuccessRenewalQuote) RenameCustomer(customerID, newName string) error {
	return errNotImplemented
}

// TierForDiscount 按折扣百分比返回固定三档中的档位。
func (s *SuccessRenewalQuote) TierForDiscount(discountPct int) int {
	return 0
}

// DraftQuote 创建报价草稿；已有报价时追加一个新版本。
func (s *SuccessRenewalQuote) DraftQuote(quoteID, customerID string, amount int64, discountPct int, now int64) (*QuoteVersion, error) {
	return nil, errNotImplemented
}

// ReviseAmount 修改尚未发送的报价版本金额。
func (s *SuccessRenewalQuote) ReviseAmount(quoteID string, version int, newAmount int64) error {
	return errNotImplemented
}

// SubmitApproval 按折扣档提交审批；档位与角色不匹配返回错误。
func (s *SuccessRenewalQuote) SubmitApproval(quoteID string, version int, role string) (*DiscountApproval, error) {
	return nil, errNotImplemented
}

// ApprovalFor 返回指定报价版本的审批记录。
func (s *SuccessRenewalQuote) ApprovalFor(quoteID string, version int) (*DiscountApproval, error) {
	return nil, errNotImplemented
}

// Send 发送当前版本报价并写入三十天有效期。
func (s *SuccessRenewalQuote) Send(quoteID string, version int, now int64) error {
	return errNotImplemented
}

// Supersede 把当前版本指针移动到另一版本。
func (s *SuccessRenewalQuote) Supersede(quoteID string, version int) error {
	return errNotImplemented
}

// Accept 按报价版本接受并生成唯一合同草稿。
func (s *SuccessRenewalQuote) Accept(quoteID string, version int, now int64) (*ContractDraft, error) {
	return nil, errNotImplemented
}

// Reject 拒绝一个已经发送的报价版本。
func (s *SuccessRenewalQuote) Reject(quoteID string, version int) error {
	return errNotImplemented
}

// CurrentVersion 返回报价当前版本号。
func (s *SuccessRenewalQuote) CurrentVersion(quoteID string) (int, error) {
	return 0, errNotImplemented
}

// Version 返回指定报价版本的副本。
func (s *SuccessRenewalQuote) Version(quoteID string, version int) (*QuoteVersion, error) {
	return nil, errNotImplemented
}

// ContractFor 返回报价绑定的合同草稿。
func (s *SuccessRenewalQuote) ContractFor(quoteID string) (*ContractDraft, error) {
	return nil, errNotImplemented
}

// ContractCount 返回报价已生成的合同草稿数量。
func (s *SuccessRenewalQuote) ContractCount(quoteID string) int {
	return 0
}

// SnapshotTerms 输出版本链、折扣档、审批结论与合同绑定。
func (s *SuccessRenewalQuote) SnapshotTerms(quoteID string) (QuoteTerms, error) {
	return QuoteTerms{}, errNotImplemented
}
