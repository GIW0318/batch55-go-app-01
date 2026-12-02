package task

import (
	"errors"
	"sync"
)

// PlaceholderRetentionSeconds is how long a recall placeholder stays active.
const PlaceholderRetentionSeconds int64 = 30 * 24 * 60 * 60

// MaxBatchRecall caps one batch recall request.
const MaxBatchRecall = 100

const (
	statusSent      = "sent"
	statusRecalled  = "recalled"
	placeholderText = "该消息已撤回"
)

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
	mu            sync.RWMutex
	windowSeconds int64
	messages      map[string]*RecallMessage
	placeholders  map[string]*RecallPlaceholder
	conversations map[string][]string
}

// NewMessagingMessageRecall creates a recall service with the given window.
func NewMessagingMessageRecall(windowSeconds int64) *MessagingMessageRecall {
	return &MessagingMessageRecall{
		windowSeconds: windowSeconds,
		messages:      make(map[string]*RecallMessage),
		placeholders:  make(map[string]*RecallPlaceholder),
		conversations: make(map[string][]string),
	}
}

// SendMessage stores a message with its server receive time.
func (s *MessagingMessageRecall) SendMessage(id, conversationID, senderID, body string, receivedAt int64, attachmentIDs []string) (*RecallMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.messages[id]; exists {
		return nil, ErrMessageDuplicate
	}
	message := &RecallMessage{
		ID:             id,
		ConversationID: conversationID,
		SenderID:       senderID,
		Body:           body,
		ReceivedAt:     receivedAt,
		Status:         statusSent,
		AttachmentIDs:  append([]string(nil), attachmentIDs...),
	}
	s.messages[id] = message
	s.conversations[conversationID] = append(s.conversations[conversationID], id)
	stored := *message
	return &stored, nil
}

// MarkRead records the first read time of a message.
func (s *MessagingMessageRecall) MarkRead(messageID string, readAt int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	message, ok := s.messages[messageID]
	if !ok {
		return ErrMessageNotFound
	}
	if message.ReadAt == 0 {
		message.ReadAt = readAt
	}
	return nil
}

// PrecheckRecall reports whether a message may still be recalled at now.
func (s *MessagingMessageRecall) PrecheckRecall(messageID string, now int64) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	message, ok := s.messages[messageID]
	if !ok {
		return ErrMessageNotFound
	}
	return s.recallCheckLocked(message, now)
}

// RecallMessage replaces the visible message with a placeholder.
func (s *MessagingMessageRecall) RecallMessage(messageID string, now int64) (*RecallPlaceholder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	message, ok := s.messages[messageID]
	if !ok {
		return nil, ErrMessageNotFound
	}
	if err := s.recallCheckLocked(message, now); err != nil {
		return nil, err
	}
	message.Status = statusRecalled
	placeholder := &RecallPlaceholder{
		MessageID:  messageID,
		Text:       placeholderText,
		Active:     true,
		RecalledAt: now,
		ExpiresAt:  now + PlaceholderRetentionSeconds,
	}
	s.placeholders[messageID] = placeholder
	stored := *placeholder
	return &stored, nil
}

// Placeholder returns the placeholder state at now.
func (s *MessagingMessageRecall) Placeholder(messageID string, now int64) (*RecallPlaceholder, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.messages[messageID]; !ok {
		return nil, ErrMessageNotFound
	}
	placeholder, ok := s.placeholders[messageID]
	if !ok {
		return nil, ErrNotRecalled
	}
	stored := *placeholder
	stored.Active = now < placeholder.ExpiresAt
	return &stored, nil
}

// RecallHistory returns the recall results of one conversation.
func (s *MessagingMessageRecall) RecallHistory(conversationID string) ([]RecallResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	messageIDs := s.conversations[conversationID]
	results := make([]RecallResult, 0, len(messageIDs))
	for _, messageID := range messageIDs {
		message := s.messages[messageID]
		results = append(results, RecallResult{
			MessageID: messageID,
			Recalled:  message.Status == statusRecalled,
		})
	}
	return results, nil
}

// SendCorrection sends a correction for a message whose recall window closed.
func (s *MessagingMessageRecall) SendCorrection(originalID, correctionID, body string, receivedAt int64) (*RecallMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	original, ok := s.messages[originalID]
	if !ok {
		return nil, ErrMessageNotFound
	}
	if receivedAt <= original.ReceivedAt+s.windowSeconds {
		return nil, ErrCorrectionTooEarly
	}
	if _, exists := s.messages[correctionID]; exists {
		return nil, ErrMessageDuplicate
	}
	correction := &RecallMessage{
		ID:             correctionID,
		ConversationID: original.ConversationID,
		SenderID:       original.SenderID,
		Body:           body,
		ReceivedAt:     receivedAt,
		Status:         statusSent,
		CorrectionOf:   originalID,
	}
	s.messages[correctionID] = correction
	s.conversations[original.ConversationID] = append(s.conversations[original.ConversationID], correctionID)
	stored := *correction
	return &stored, nil
}

// AttachmentAccess checks whether an attachment of a message may be fetched.
func (s *MessagingMessageRecall) AttachmentAccess(messageID, attachmentID string, now int64) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	message, ok := s.messages[messageID]
	if !ok {
		return ErrMessageNotFound
	}
	known := false
	for _, id := range message.AttachmentIDs {
		if id == attachmentID {
			known = true
			break
		}
	}
	if !known {
		return ErrAttachmentNotFound
	}
	if message.Status == statusRecalled {
		return ErrAttachmentRevoked
	}
	return nil
}

// BatchRecall recalls each message independently and reports per-id outcomes.
func (s *MessagingMessageRecall) BatchRecall(messageIDs []string, now int64) (*BatchRecallResult, error) {
	if len(messageIDs) > MaxBatchRecall {
		return nil, ErrBatchLimit
	}
	result := &BatchRecallResult{
		Recalled: make([]string, 0, len(messageIDs)),
		Expired:  make([]string, 0),
		Missing:  make([]string, 0),
	}
	for _, messageID := range messageIDs {
		_, err := s.RecallMessage(messageID, now)
		switch {
		case err == nil:
			result.Recalled = append(result.Recalled, messageID)
		case errors.Is(err, ErrMessageNotFound):
			result.Missing = append(result.Missing, messageID)
		default:
			result.Expired = append(result.Expired, messageID)
		}
	}
	return result, nil
}

// Message returns the stored message record.
func (s *MessagingMessageRecall) Message(messageID string) (*RecallMessage, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	message, ok := s.messages[messageID]
	if !ok {
		return nil, ErrMessageNotFound
	}
	stored := *message
	stored.AttachmentIDs = append([]string(nil), message.AttachmentIDs...)
	return &stored, nil
}

// RecallDeadline returns the last server time at which recall is allowed.
func (s *MessagingMessageRecall) RecallDeadline(messageID string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	message, ok := s.messages[messageID]
	if !ok {
		return 0, ErrMessageNotFound
	}
	return message.ReceivedAt + s.windowSeconds, nil
}

// recallCheckLocked decides whether a stored message can be recalled at now.
// Corrections never enter a recall window. The boundary now == deadline is
// allowed; one millisecond past it closes the window.
func (s *MessagingMessageRecall) recallCheckLocked(message *RecallMessage, now int64) error {
	if message.Status == statusRecalled {
		return ErrAlreadyRecalled
	}
	if message.CorrectionOf != "" {
		return ErrRecallWindowClosed
	}
	if now > message.ReceivedAt+s.windowSeconds {
		return ErrRecallWindowClosed
	}
	return nil
}
