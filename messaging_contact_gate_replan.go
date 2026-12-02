package task

import (
	"errors"
	"sync"
)

const (
	ContactPending  = "pending"
	ContactVerified = "verified"
	ContactInvalid  = "invalid"

	ItemPending       = "pending"
	ItemSent          = "sent"
	ItemPendingReplan = "pending_replan"
	ItemCancelled     = "cancelled"
	ItemBounced       = "bounced"
)

var (
	// ErrContactNotFound 表示联系方式不存在。
	ErrContactNotFound = errors.New("messaging contact not found")
	// ErrItemNotFound 表示通知计划项不存在。
	ErrItemNotFound = errors.New("messaging plan item not found")
	// ErrInvalidArgument 表示标识、收件人或地址等入参问题。
	ErrInvalidArgument = errors.New("messaging invalid argument")
	// ErrDuplicateContact 表示联系方式编号重复。
	ErrDuplicateContact = errors.New("messaging contact exists")
	// ErrDuplicateItem 表示计划项编号重复。
	ErrDuplicateItem = errors.New("messaging plan item exists")
	// ErrInvalidState 表示当前状态不允许该操作。
	ErrInvalidState = errors.New("messaging invalid state")
	// ErrReplanLimit 表示同一计划项已经重规划过，不能再次派生。
	ErrReplanLimit = errors.New("messaging replan limit reached")
	// ErrNotOriginal 表示退信只能登记在原始计划项上。
	ErrNotOriginal = errors.New("messaging not original plan item")
	// ErrBadSnapshot 表示快照载荷无法解析。
	ErrBadSnapshot    = errors.New("messaging bad snapshot")
	errNotImplemented = errors.New("messaging not implemented")
)

// Contact 是收件人的一种联系方式。
type Contact struct {
	ID          string
	RecipientID string
	Address     string
	Status      string
	Version     int
}

// PlanItem 是一条通知计划项。
type PlanItem struct {
	ID            string
	RecipientID   string
	ContactID     string
	Status        string
	ReplannedFrom string
	ReplanCount   int
	BounceReason  string
}

// NotificationPlanItem 是通知计划项的对外名称。
type NotificationPlanItem = PlanItem

// ContactVerification 是联系方式验证记录的对外名称。
type ContactVerification = Contact

// MessagingContactGateReplan 维护联系方式验证与通知计划项重规划。
type MessagingContactGateReplan struct {
	mu        sync.Mutex
	contacts  map[string]*Contact
	items     map[string]*PlanItem
	itemOrder []string
}

// NewMessagingContactGateReplan 创建通知发送前复核管理器。
func NewMessagingContactGateReplan() *MessagingContactGateReplan {
	return &MessagingContactGateReplan{
		contacts: make(map[string]*Contact),
		items:    make(map[string]*PlanItem),
	}
}

// RegisterContact 登记一个待验证的联系方式。
func (m *MessagingContactGateReplan) RegisterContact(contactID, recipientID, address string) (*Contact, error) {
	return nil, errNotImplemented
}

// ContactState 返回联系方式的当前状态。
func (m *MessagingContactGateReplan) ContactState(contactID string) (*Contact, error) {
	return nil, errNotImplemented
}

// VerifyContact 把联系方式标记为已验证。
func (m *MessagingContactGateReplan) VerifyContact(contactID string) (*Contact, error) {
	return nil, errNotImplemented
}

// InvalidateContact 把联系方式标记为已失效。
func (m *MessagingContactGateReplan) InvalidateContact(contactID string) error {
	return errNotImplemented
}

// RevalidateContact 重新验证一个失效的联系方式。
func (m *MessagingContactGateReplan) RevalidateContact(contactID string) (*Contact, error) {
	return nil, errNotImplemented
}

// CreatePlanItem 创建一条引用联系方式的通知计划项。
func (m *MessagingContactGateReplan) CreatePlanItem(itemID, recipientID, contactID string) (*PlanItem, error) {
	return nil, errNotImplemented
}

// ReviewBeforeSend 在发送前逐条复核联系方式归属与验证状态。
func (m *MessagingContactGateReplan) ReviewBeforeSend(itemID string) (string, error) {
	return "", errNotImplemented
}

// Replan 从待重规划计划项派生一条新计划项。
func (m *MessagingContactGateReplan) Replan(itemID, newItemID, newContactID string) (*PlanItem, error) {
	return nil, errNotImplemented
}

// CancelItem 取消一条尚未发送的计划项。
func (m *MessagingContactGateReplan) CancelItem(itemID string) error {
	return errNotImplemented
}

// RecordBounce 在原始计划项上登记退信原因。
func (m *MessagingContactGateReplan) RecordBounce(itemID, reason string) error {
	return errNotImplemented
}

// PlanItems 返回某收件人的计划项副本，按创建顺序排列。
func (m *MessagingContactGateReplan) PlanItems(recipientID string) ([]PlanItem, error) {
	return nil, errNotImplemented
}

// Item 返回单条计划项的副本。
func (m *MessagingContactGateReplan) Item(itemID string) (*PlanItem, error) {
	return nil, errNotImplemented
}

// Snapshot 导出联系方式与计划项的完整快照。
func (m *MessagingContactGateReplan) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore 从快照恢复联系方式与计划项。
func (m *MessagingContactGateReplan) Restore(data []byte) error {
	return errNotImplemented
}
