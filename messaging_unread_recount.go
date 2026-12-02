package task

import "errors"

// Sentinel errors used by the unread recount service.
var (
	ErrNotImplemented      = errors.New("not implemented")
	ErrCategoryNotFound    = errors.New("category not found")
	ErrCategoryExists      = errors.New("category already exists")
	ErrAllCategoryFixed    = errors.New("category all cannot be removed")
	ErrMessageNotFound     = errors.New("message not found")
	ErrMessageExists       = errors.New("message already exists")
	ErrInvalidMessageState = errors.New("invalid message state transition")
)

// AllCategory is the built-in category that receives migrated messages.
const AllCategory = "all"

// MessageState is the lifecycle state of one inbox message.
type MessageState string

const (
	MessageActive   MessageState = "active"
	MessageRecalled MessageState = "recalled"
	MessageArchived MessageState = "archived"
	MessageDeleted  MessageState = "deleted"
)

// Message is one inbox message in exactly one active category.
type Message struct {
	ID         string
	CategoryID string
	State      MessageState
}

// UnreadSnapshot is one versioned view of a category's unread messages.
type UnreadSnapshot struct {
	CategoryID string
	Version    int64
	Count      int
	MessageIDs []string
}

// MessagingUnreadRecount tracks active message sets and read state.
type MessagingUnreadRecount struct {
}

// NewMessagingUnreadRecount returns an empty inbox counter with the all category.
func NewMessagingUnreadRecount() *MessagingUnreadRecount {
	return &MessagingUnreadRecount{}
}

// AddCategory creates a message category.
func (m *MessagingUnreadRecount) AddCategory(categoryID, name string) error {
	return ErrNotImplemented
}

// DeleteCategory removes a category and migrates its messages into all.
func (m *MessagingUnreadRecount) DeleteCategory(categoryID string) error {
	return ErrNotImplemented
}

// Receive puts a new message into a category.
func (m *MessagingUnreadRecount) Receive(categoryID, messageID string) error {
	return ErrNotImplemented
}

// MarkRead marks one message as read in the read set.
func (m *MessagingUnreadRecount) MarkRead(messageID string) error {
	return ErrNotImplemented
}

// MarkReadBatch marks several messages as read atomically.
func (m *MessagingUnreadRecount) MarkReadBatch(messageIDs []string) error {
	return ErrNotImplemented
}

// UnmarkRead removes one message from the read set.
func (m *MessagingUnreadRecount) UnmarkRead(messageID string) error {
	return ErrNotImplemented
}

// Recall moves an active message into the recalled state.
func (m *MessagingUnreadRecount) Recall(messageID string) error {
	return ErrNotImplemented
}

// Archive moves an active message into the archived state.
func (m *MessagingUnreadRecount) Archive(messageID string) error {
	return ErrNotImplemented
}

// Delete moves an active message into the deleted state.
func (m *MessagingUnreadRecount) Delete(messageID string) error {
	return ErrNotImplemented
}

// UnreadCount returns the unread count of a category.
func (m *MessagingUnreadRecount) UnreadCount(categoryID string) (int, error) {
	return 0, ErrNotImplemented
}

// UnreadList returns the unread list and the active-set version it used.
func (m *MessagingUnreadRecount) UnreadList(categoryID string) (UnreadSnapshot, error) {
	return UnreadSnapshot{}, ErrNotImplemented
}

// ActiveMessages returns the active messages of a category in receive order.
func (m *MessagingUnreadRecount) ActiveMessages(categoryID string) []Message {
	return nil
}

// Snapshot serializes the counter state.
func (m *MessagingUnreadRecount) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore replaces the counter state from a snapshot.
func (m *MessagingUnreadRecount) Restore(data []byte) error {
	return ErrNotImplemented
}
