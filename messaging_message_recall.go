package task

import "errors"

// PlaceholderRetentionSeconds is how long a recall placeholder stays active.
const PlaceholderRetentionSeconds int64 = 30 * 24 * 60 * 60

// MaxBatchRecall caps one batch recall request.
const MaxBatchRecall = 100

var (
	ErrMessageNotFound    = errors.New("messaging: message not found")
	ErrMessageDuplicate   = errors.New("messaging: message already exists")
	ErrRecallWindowClosed = errors.New("messaging: recall window has closed")
	ErrAlreadyRecalled    = errors.New("messaging: message was already recalled")
	ErrAttachmentRevoked  = errors.New("messaging: attachment is no longer accessible")
	ErrAttachmentNotFound = errors.New("messaging: attachment not found")
	ErrNotRecalled        = errors.New("messaging: message was not recalled")
	ErrBatchLimit         = errors.New("messaging: batch recall limit exceeded")
	ErrCorrectionTooEarly = errors.New("messaging: correction is only allowed after the recall window")
)

var errNotImplemented = errors.New("messaging: not implemented")

// RecallMessage is the stored message record. Recall keeps the record and the
// original body; only the visible state changes.
type RecallMessage struct {
	ID             string
	ConversationID string
	SenderID       string
	Body           string
	ReceivedAt     int64
	ReadAt         int64
	Status         string
	AttachmentIDs  []string
	CorrectionOf   string
}

// RecallPlaceholder is the visible replacement of a recalled message.
type RecallPlaceholder struct {
	MessageID  string
	Text       string
	Active     bool
	RecalledAt int64
	ExpiresAt  int64
}

// RecallResult is one entry of the recall history.
type RecallResult struct {
	MessageID string
	Recalled  bool
	Reason    string
}

// BatchRecallResult separates recalled, expired and unknown message ids.
type BatchRecallResult struct {
	Recalled []string
	Expired  []string
	Missing  []string
}

// MessagingMessageRecall owns messages, recall placeholders and history.
type MessagingMessageRecall struct {
}

// NewMessagingMessageRecall creates a recall service with the given window.
func NewMessagingMessageRecall(windowSeconds int64) *MessagingMessageRecall {
	return &MessagingMessageRecall{}
}

// SendMessage stores a message with its server receive time.
func (s *MessagingMessageRecall) SendMessage(id, conversationID, senderID, body string, receivedAt int64, attachmentIDs []string) (*RecallMessage, error) {
	return nil, errNotImplemented
}

// MarkRead records the first read time of a message.
func (s *MessagingMessageRecall) MarkRead(messageID string, readAt int64) error {
	return errNotImplemented
}

// PrecheckRecall reports whether a message may still be recalled at now.
func (s *MessagingMessageRecall) PrecheckRecall(messageID string, now int64) error {
	return errNotImplemented
}

// RecallMessage replaces the visible message with a placeholder.
func (s *MessagingMessageRecall) RecallMessage(messageID string, now int64) (*RecallPlaceholder, error) {
	return nil, errNotImplemented
}

// Placeholder returns the placeholder state at now.
func (s *MessagingMessageRecall) Placeholder(messageID string, now int64) (*RecallPlaceholder, error) {
	return nil, errNotImplemented
}

// RecallHistory returns the recall results of one conversation.
func (s *MessagingMessageRecall) RecallHistory(conversationID string) ([]RecallResult, error) {
	return nil, errNotImplemented
}

// SendCorrection sends a correction for a message whose recall window closed.
func (s *MessagingMessageRecall) SendCorrection(originalID, correctionID, body string, receivedAt int64) (*RecallMessage, error) {
	return nil, errNotImplemented
}

// AttachmentAccess checks whether an attachment of a message may be fetched.
func (s *MessagingMessageRecall) AttachmentAccess(messageID, attachmentID string, now int64) error {
	return errNotImplemented
}

// BatchRecall recalls each message independently and reports per-id outcomes.
func (s *MessagingMessageRecall) BatchRecall(messageIDs []string, now int64) (*BatchRecallResult, error) {
	return nil, errNotImplemented
}

// Message returns the stored message record.
func (s *MessagingMessageRecall) Message(messageID string) (*RecallMessage, error) {
	return nil, errNotImplemented
}

// RecallDeadline returns the last server time at which recall is allowed.
func (s *MessagingMessageRecall) RecallDeadline(messageID string) (int64, error) {
	return 0, errNotImplemented
}
