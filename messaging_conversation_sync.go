package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidOperation  = errors.New("invalid conversation operation")
	ErrMessageExists     = errors.New("message already exists")
	ErrMessageNotFound   = errors.New("message not found")
	ErrMessageDeleted    = errors.New("message already deleted")
	ErrCursorJump        = errors.New("cursor ahead of conversation")
	ErrCursorRegression  = errors.New("cursor cannot move backwards")
	ErrCursorAhead       = errors.New("cursor exceeds confirmed sequence")
	ErrInvalidPull       = errors.New("invalid pull request")
	ErrBadSnapshot       = errors.New("malformed conversation snapshot")
	ErrConversationEmpty = errors.New("conversation has no operations")
)

// Operation kinds.
const (
	OpKindSend   = "send"
	OpKindEdit   = "edit"
	OpKindDelete = "delete"
)

// Operation states.
const (
	OpStateAppended  = "appended"
	OpStateConfirmed = "confirmed"
)

// Cursor states.
const (
	CursorStateBehind   = "behind"
	CursorStateCaughtUp = "caught_up"
)

// SyncConfig carries the retention window and pull limit.
type SyncConfig struct {
	Retention int
	MaxPull   int
}

// MessageOperation is one immutable entry of the conversation operation log.
type MessageOperation struct {
	Seq            int64
	OpID           string
	ConversationID string
	MessageID      string
	DeviceID       string
	Kind           string
	Text           string
	At             time.Time
	State          string
}

// MessageView is the folded view of one message for all devices.
type MessageView struct {
	MessageID      string
	ConversationID string
	Text           string
	Deleted        bool
	LastSeq        int64
	EditCount      int
}

// DeviceCursor is the confirmed position of one device in one conversation.
type DeviceCursor struct {
	DeviceID       string
	ConversationID string
	LastSeq        int64
	State          string
}

// PullResult is one batch of operations returned to a device.
type PullResult struct {
	ConversationID string
	DeviceID       string
	Operations     []MessageOperation
	NextCursor     int64
	MinCursor      int64
	Reset          bool
}

// MessagingConversationSync owns conversation operation logs and device cursors.
type MessagingConversationSync struct {
	cfg SyncConfig
	now time.Time
}

// NewMessagingConversationSync builds an empty synchronization service.
func NewMessagingConversationSync(cfg SyncConfig) *MessagingConversationSync {
	return &MessagingConversationSync{cfg: cfg}
}

// Config returns the retention and pull limits the service was built with.
func (s *MessagingConversationSync) Config() SyncConfig {
	return s.cfg
}

// SetNow sets the business clock stamped on appended operations.
func (s *MessagingConversationSync) SetNow(now time.Time) {
	s.now = now
}

// Append records a new message in a conversation.
func (s *MessagingConversationSync) Append(conversationID, messageID, deviceID, text string) (MessageOperation, error) {
	return MessageOperation{}, errNotImplemented
}

// Edit appends an edit operation for an existing message.
func (s *MessagingConversationSync) Edit(conversationID, messageID, deviceID, text string) (MessageOperation, error) {
	return MessageOperation{}, errNotImplemented
}

// Delete appends a delete operation for an existing message.
func (s *MessagingConversationSync) Delete(conversationID, messageID, deviceID string) (MessageOperation, error) {
	return MessageOperation{}, errNotImplemented
}

// Pull returns operations after the requested cursor without advancing it.
func (s *MessagingConversationSync) Pull(conversationID, deviceID string, cursor int64, limit int) (PullResult, error) {
	return PullResult{}, errNotImplemented
}

// Confirm advances the device cursor after applying a batch.
func (s *MessagingConversationSync) Confirm(conversationID, deviceID string, cursor int64) (DeviceCursor, error) {
	return DeviceCursor{}, errNotImplemented
}

// ResetCursor moves one device cursor back to the retention start.
func (s *MessagingConversationSync) ResetCursor(conversationID, deviceID string) (DeviceCursor, error) {
	return DeviceCursor{}, errNotImplemented
}

// View returns the folded message views of one conversation.
func (s *MessagingConversationSync) View(conversationID string) []MessageView {
	return nil
}

// Operation returns one operation by sequence number.
func (s *MessagingConversationSync) Operation(seq int64) (MessageOperation, bool) {
	return MessageOperation{}, false
}

// Cursor returns the confirmed cursor of one device.
func (s *MessagingConversationSync) Cursor(conversationID, deviceID string) (DeviceCursor, bool) {
	return DeviceCursor{}, false
}

// Snapshot serialises operations, views, cursors and the next sequence number.
func (s *MessagingConversationSync) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (s *MessagingConversationSync) Restore(data []byte) error {
	return errNotImplemented
}
