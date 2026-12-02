package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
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
	ErrBadSnapshot = errors.New("messaging bad snapshot")
)

const snapshotSchemaVersion = 1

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

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func (m *MessagingContactGateReplan) ensureInitializedLocked() {
	if m.contacts == nil {
		m.contacts = make(map[string]*Contact)
	}
	if m.items == nil {
		m.items = make(map[string]*PlanItem)
	}
}

func contactCopy(contact *Contact) *Contact {
	copy := *contact
	return &copy
}

func planItemCopy(item *PlanItem) *PlanItem {
	copy := *item
	return &copy
}

// RegisterContact 登记一个待验证的联系方式。
func (m *MessagingContactGateReplan) RegisterContact(contactID, recipientID, address string) (*Contact, error) {
	if isBlank(contactID) || isBlank(recipientID) || isBlank(address) {
		return nil, ErrInvalidArgument
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()
	if _, exists := m.contacts[contactID]; exists {
		return nil, ErrDuplicateContact
	}

	contact := &Contact{
		ID:          contactID,
		RecipientID: recipientID,
		Address:     address,
		Status:      ContactPending,
		Version:     1,
	}
	m.contacts[contactID] = contact
	return contactCopy(contact), nil
}

// ContactState 返回联系方式的当前状态。
func (m *MessagingContactGateReplan) ContactState(contactID string) (*Contact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	contact, exists := m.contacts[contactID]
	if !exists {
		return nil, ErrContactNotFound
	}
	return contactCopy(contact), nil
}

// VerifyContact 把联系方式标记为已验证。
func (m *MessagingContactGateReplan) VerifyContact(contactID string) (*Contact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	contact, exists := m.contacts[contactID]
	if !exists {
		return nil, ErrContactNotFound
	}
	contact.Status = ContactVerified
	contact.Version++
	return contactCopy(contact), nil
}

// InvalidateContact 把联系方式标记为已失效。
func (m *MessagingContactGateReplan) InvalidateContact(contactID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	contact, exists := m.contacts[contactID]
	if !exists {
		return ErrContactNotFound
	}
	contact.Status = ContactInvalid
	contact.Version++
	return nil
}

// RevalidateContact 重新验证一个失效的联系方式。
func (m *MessagingContactGateReplan) RevalidateContact(contactID string) (*Contact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	contact, exists := m.contacts[contactID]
	if !exists {
		return nil, ErrContactNotFound
	}
	contact.Status = ContactVerified
	contact.Version++
	return contactCopy(contact), nil
}

// CreatePlanItem 创建一条引用联系方式的通知计划项。
func (m *MessagingContactGateReplan) CreatePlanItem(itemID, recipientID, contactID string) (*PlanItem, error) {
	if isBlank(itemID) || isBlank(recipientID) || isBlank(contactID) {
		return nil, ErrInvalidArgument
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()
	if _, exists := m.items[itemID]; exists {
		return nil, ErrDuplicateItem
	}
	if _, exists := m.contacts[contactID]; !exists {
		return nil, ErrContactNotFound
	}

	item := &PlanItem{
		ID:          itemID,
		RecipientID: recipientID,
		ContactID:   contactID,
		Status:      ItemPending,
	}
	m.items[itemID] = item
	m.itemOrder = append(m.itemOrder, itemID)
	return planItemCopy(item), nil
}

// ReviewBeforeSend 在发送前逐条复核联系方式归属与验证状态。
func (m *MessagingContactGateReplan) ReviewBeforeSend(itemID string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	item, exists := m.items[itemID]
	if !exists {
		return "", ErrItemNotFound
	}
	if item.Status != ItemPending {
		return "", ErrInvalidState
	}

	contact, exists := m.contacts[item.ContactID]
	if !exists || contact.Status != ContactVerified || contact.RecipientID != item.RecipientID {
		if item.ReplannedFrom == "" {
			item.Status = ItemPendingReplan
			return ItemPendingReplan, nil
		}
		item.Status = ItemCancelled
		return ItemCancelled, nil
	}

	item.Status = ItemSent
	return ItemSent, nil
}

// Replan 从待重规划计划项派生一条新计划项。
func (m *MessagingContactGateReplan) Replan(itemID, newItemID, newContactID string) (*PlanItem, error) {
	if isBlank(itemID) {
		return nil, ErrInvalidArgument
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	item, exists := m.items[itemID]
	if !exists {
		return nil, ErrItemNotFound
	}
	if item.ReplanCount > 0 {
		return nil, ErrReplanLimit
	}
	if item.Status != ItemPendingReplan {
		return nil, ErrInvalidState
	}
	if isBlank(newItemID) || isBlank(newContactID) {
		return nil, ErrInvalidArgument
	}
	if _, exists := m.items[newItemID]; exists {
		return nil, ErrDuplicateItem
	}
	contact, exists := m.contacts[newContactID]
	if !exists {
		return nil, ErrContactNotFound
	}
	if contact.RecipientID != item.RecipientID {
		return nil, ErrInvalidArgument
	}

	item.Status = ItemCancelled
	item.ReplanCount = 1
	replanned := &PlanItem{
		ID:            newItemID,
		RecipientID:   item.RecipientID,
		ContactID:     newContactID,
		Status:        ItemPending,
		ReplannedFrom: item.ID,
		ReplanCount:   1,
	}
	m.items[newItemID] = replanned
	m.itemOrder = append(m.itemOrder, newItemID)
	return planItemCopy(replanned), nil
}

// CancelItem 取消一条尚未发送的计划项。
func (m *MessagingContactGateReplan) CancelItem(itemID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	item, exists := m.items[itemID]
	if !exists {
		return ErrItemNotFound
	}
	if item.Status != ItemPending && item.Status != ItemPendingReplan {
		return ErrInvalidState
	}
	item.Status = ItemCancelled
	return nil
}

// RecordBounce 在原始计划项上登记退信原因。
func (m *MessagingContactGateReplan) RecordBounce(itemID, reason string) error {
	if isBlank(reason) {
		return ErrInvalidArgument
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	item, exists := m.items[itemID]
	if !exists {
		return ErrItemNotFound
	}
	if item.ReplannedFrom != "" {
		return ErrNotOriginal
	}
	if item.Status == ItemBounced {
		return ErrInvalidState
	}
	if item.Status != ItemSent && !(item.Status == ItemCancelled && item.ReplanCount > 0) {
		return ErrInvalidState
	}

	item.Status = ItemBounced
	item.BounceReason = reason
	return nil
}

// PlanItems 返回某收件人的计划项副本，按创建顺序排列。
func (m *MessagingContactGateReplan) PlanItems(recipientID string) ([]PlanItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	items := make([]PlanItem, 0)
	for _, itemID := range m.itemOrder {
		item, exists := m.items[itemID]
		if !exists || item.RecipientID != recipientID {
			continue
		}
		items = append(items, *item)
	}
	return items, nil
}

// Item 返回单条计划项的副本。
func (m *MessagingContactGateReplan) Item(itemID string) (*PlanItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	item, exists := m.items[itemID]
	if !exists {
		return nil, ErrItemNotFound
	}
	return planItemCopy(item), nil
}

type persistedState struct {
	SchemaVersion int        `json:"schema_version"`
	Contacts      []Contact  `json:"contacts"`
	Items         []PlanItem `json:"items"`
}

// Snapshot 导出联系方式与计划项的完整快照。
func (m *MessagingContactGateReplan) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureInitializedLocked()

	contactIDs := make([]string, 0, len(m.contacts))
	for contactID := range m.contacts {
		contactIDs = append(contactIDs, contactID)
	}
	sort.Strings(contactIDs)
	contacts := make([]Contact, 0, len(contactIDs))
	for _, contactID := range contactIDs {
		contacts = append(contacts, *m.contacts[contactID])
	}

	items := make([]PlanItem, 0, len(m.itemOrder))
	for _, itemID := range m.itemOrder {
		item, exists := m.items[itemID]
		if exists {
			items = append(items, *item)
		}
	}

	data, err := json.Marshal(persistedState{
		SchemaVersion: snapshotSchemaVersion,
		Contacts:      contacts,
		Items:         items,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore 从快照恢复联系方式与计划项。
func (m *MessagingContactGateReplan) Restore(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var snapshot persistedState
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.SchemaVersion != snapshotSchemaVersion {
		return ErrBadSnapshot
	}

	contacts := make(map[string]*Contact, len(snapshot.Contacts))
	for index := range snapshot.Contacts {
		contact := snapshot.Contacts[index]
		if isBlank(contact.ID) || isBlank(contact.RecipientID) || isBlank(contact.Address) || contact.Version < 1 {
			return ErrBadSnapshot
		}
		if contact.Status != ContactPending && contact.Status != ContactVerified && contact.Status != ContactInvalid {
			return ErrBadSnapshot
		}
		if _, exists := contacts[contact.ID]; exists {
			return ErrBadSnapshot
		}
		contactCopy := contact
		contacts[contact.ID] = &contactCopy
	}

	items := make(map[string]*PlanItem, len(snapshot.Items))
	itemOrder := make([]string, 0, len(snapshot.Items))
	for index := range snapshot.Items {
		item := snapshot.Items[index]
		if isBlank(item.ID) || isBlank(item.RecipientID) || isBlank(item.ContactID) {
			return ErrBadSnapshot
		}
		if item.Status != ItemPending && item.Status != ItemSent && item.Status != ItemPendingReplan &&
			item.Status != ItemCancelled && item.Status != ItemBounced {
			return ErrBadSnapshot
		}
		if item.ReplanCount < 0 || item.ReplanCount > 1 {
			return ErrBadSnapshot
		}
		if item.Status == ItemBounced && isBlank(item.BounceReason) {
			return ErrBadSnapshot
		}
		if item.Status != ItemBounced && item.BounceReason != "" {
			return ErrBadSnapshot
		}
		if _, exists := items[item.ID]; exists {
			return ErrBadSnapshot
		}
		if _, exists := contacts[item.ContactID]; !exists {
			return ErrBadSnapshot
		}
		if item.ReplannedFrom != "" {
			if item.ReplanCount == 0 {
				return ErrBadSnapshot
			}
			if item.ReplannedFrom == item.ID {
				return ErrBadSnapshot
			}
		}
		itemCopy := item
		items[item.ID] = &itemCopy
		itemOrder = append(itemOrder, item.ID)
	}

	for _, item := range items {
		if item.ReplannedFrom == "" {
			continue
		}
		if _, exists := items[item.ReplannedFrom]; !exists {
			return ErrBadSnapshot
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.contacts = contacts
	m.items = items
	m.itemOrder = itemOrder
	return nil
}
