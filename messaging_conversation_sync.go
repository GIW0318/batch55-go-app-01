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

var (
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

const snapshotFormatVersion = 1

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

type cursorKey struct {
	conversationID string
	deviceID       string
}

type messageState struct {
	firstSeq  int64
	text      string
	deleted   bool
	lastSeq   int64
	editCount int
	deleteOp  MessageOperation
	hasDelete bool
}

type conversationState struct {
	latestSeq      int64
	retentionStart int64
	operations     []MessageOperation
	messages       map[string]*messageState
}

// MessagingConversationSync owns conversation operation logs and device cursors.
type MessagingConversationSync struct {
	mu            sync.Mutex
	cfg           SyncConfig
	now           time.Time
	nextSeq       int64
	operations    map[int64]MessageOperation
	conversations map[string]*conversationState
	cursors       map[cursorKey]DeviceCursor
}

// NewMessagingConversationSync builds an empty synchronization service.
func NewMessagingConversationSync(cfg SyncConfig) *MessagingConversationSync {
	return &MessagingConversationSync{
		cfg:           cfg,
		now:           time.Now(),
		nextSeq:       1,
		operations:    make(map[int64]MessageOperation),
		conversations: make(map[string]*conversationState),
		cursors:       make(map[cursorKey]DeviceCursor),
	}
}

// Config returns the retention and pull limits the service was built with.
func (s *MessagingConversationSync) Config() SyncConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// SetNow sets the business clock stamped on appended operations.
func (s *MessagingConversationSync) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// Append records a new message in a conversation.
func (s *MessagingConversationSync) Append(conversationID, messageID, deviceID, text string) (MessageOperation, error) {
	if !validIDs(conversationID, messageID, deviceID) || strings.TrimSpace(text) == "" {
		return MessageOperation{}, ErrInvalidOperation
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	conversation := s.conversationLocked(conversationID)
	if _, exists := conversation.messages[messageID]; exists {
		return MessageOperation{}, ErrMessageExists
	}

	op := s.appendOperationLocked(conversationID, conversation, messageID, deviceID, OpKindSend, text)
	conversation.messages[messageID] = &messageState{
		firstSeq: op.Seq,
		text:     text,
		lastSeq:  op.Seq,
	}
	return op, nil
}

// Edit appends an edit operation for an existing message.
func (s *MessagingConversationSync) Edit(conversationID, messageID, deviceID, text string) (MessageOperation, error) {
	if !validIDs(conversationID, messageID, deviceID) || strings.TrimSpace(text) == "" {
		return MessageOperation{}, ErrInvalidOperation
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	conversation, ok := s.conversations[conversationID]
	if !ok {
		return MessageOperation{}, ErrMessageNotFound
	}
	message, ok := conversation.messages[messageID]
	if !ok {
		return MessageOperation{}, ErrMessageNotFound
	}
	if message.deleted {
		return MessageOperation{}, ErrMessageDeleted
	}

	op := s.appendOperationLocked(conversationID, conversation, messageID, deviceID, OpKindEdit, text)
	if op.Seq > message.lastSeq {
		message.text = text
		message.lastSeq = op.Seq
		message.editCount++
	}
	return op, nil
}

// Delete appends a delete operation for an existing message.
func (s *MessagingConversationSync) Delete(conversationID, messageID, deviceID string) (MessageOperation, error) {
	if !validIDs(conversationID, messageID, deviceID) {
		return MessageOperation{}, ErrInvalidOperation
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	conversation, ok := s.conversations[conversationID]
	if !ok {
		return MessageOperation{}, ErrMessageNotFound
	}
	message, ok := conversation.messages[messageID]
	if !ok {
		return MessageOperation{}, ErrMessageNotFound
	}
	if message.deleted {
		return message.deleteOp, nil
	}

	op := s.appendOperationLocked(conversationID, conversation, messageID, deviceID, OpKindDelete, "")
	message.deleted = true
	message.text = ""
	message.lastSeq = op.Seq
	message.deleteOp = op
	message.hasDelete = true
	return op, nil
}

// Pull returns operations after the requested cursor without advancing it.
func (s *MessagingConversationSync) Pull(conversationID, deviceID string, cursor int64, limit int) (PullResult, error) {
	if !validConversationDevice(conversationID, deviceID) || cursor < 0 || limit <= 0 {
		return PullResult{}, ErrInvalidPull
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	result := PullResult{
		ConversationID: conversationID,
		DeviceID:       deviceID,
		Operations:     make([]MessageOperation, 0),
	}
	conversation := s.conversations[conversationID]
	latestSeq := int64(0)
	startCursor := int64(0)
	if conversation != nil {
		latestSeq = conversation.latestSeq
		startCursor = conversationStartCursor(conversation)
	}
	result.MinCursor = startCursor

	if cursor > latestSeq {
		return result, ErrCursorJump
	}

	effectiveCursor := cursor
	if cursor < startCursor {
		effectiveCursor = startCursor
		result.Reset = true
	}

	pullLimit := limit
	if s.cfg.MaxPull > 0 && pullLimit > s.cfg.MaxPull {
		pullLimit = s.cfg.MaxPull
	}

	if conversation != nil {
		for _, op := range conversation.operations {
			if op.Seq <= effectiveCursor {
				continue
			}
			if len(result.Operations) >= pullLimit {
				break
			}
			result.Operations = append(result.Operations, op)
		}
	}

	result.NextCursor = effectiveCursor
	if len(result.Operations) > 0 {
		result.NextCursor = result.Operations[len(result.Operations)-1].Seq
	}

	key := cursorKey{conversationID: conversationID, deviceID: deviceID}
	if _, ok := s.cursors[key]; !ok {
		s.cursors[key] = DeviceCursor{
			DeviceID:       deviceID,
			ConversationID: conversationID,
			LastSeq:        0,
			State:          cursorState(0, latestSeq),
		}
	}

	return result, nil
}

// Confirm advances the device cursor after applying a batch.
func (s *MessagingConversationSync) Confirm(conversationID, deviceID string, cursor int64) (DeviceCursor, error) {
	if !validConversationDevice(conversationID, deviceID) || cursor < 0 {
		return DeviceCursor{}, ErrInvalidOperation
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	key := cursorKey{conversationID: conversationID, deviceID: deviceID}
	current, exists := s.cursors[key]
	currentSeq := int64(0)
	if exists {
		currentSeq = current.LastSeq
	}
	if cursor <= currentSeq {
		return DeviceCursor{}, ErrCursorRegression
	}

	latestSeq := int64(0)
	if conversation := s.conversations[conversationID]; conversation != nil {
		latestSeq = conversation.latestSeq
	}
	if cursor > latestSeq {
		return DeviceCursor{}, ErrCursorAhead
	}

	updated := DeviceCursor{
		DeviceID:       deviceID,
		ConversationID: conversationID,
		LastSeq:        cursor,
		State:          cursorState(cursor, latestSeq),
	}
	s.cursors[key] = updated
	return updated, nil
}

// ResetCursor moves one device cursor back to the retention start.
func (s *MessagingConversationSync) ResetCursor(conversationID, deviceID string) (DeviceCursor, error) {
	if !validConversationDevice(conversationID, deviceID) {
		return DeviceCursor{}, ErrInvalidOperation
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	conversation := s.conversations[conversationID]
	if conversation == nil || conversation.latestSeq == 0 {
		return DeviceCursor{}, ErrConversationEmpty
	}

	startCursor := conversationStartCursor(conversation)
	reset := DeviceCursor{
		DeviceID:       deviceID,
		ConversationID: conversationID,
		LastSeq:        startCursor,
		State:          cursorState(startCursor, conversation.latestSeq),
	}
	s.cursors[cursorKey{conversationID: conversationID, deviceID: deviceID}] = reset
	return reset, nil
}

// View returns the folded message views of one conversation.
func (s *MessagingConversationSync) View(conversationID string) []MessageView {
	s.mu.Lock()
	defer s.mu.Unlock()

	conversation := s.conversations[conversationID]
	if conversation == nil {
		return []MessageView{}
	}

	views := make([]MessageView, 0, len(conversation.messages))
	for messageID, message := range conversation.messages {
		views = append(views, MessageView{
			MessageID:      messageID,
			ConversationID: conversationID,
			Text:           message.text,
			Deleted:        message.deleted,
			LastSeq:        message.lastSeq,
			EditCount:      message.editCount,
		})
	}
	sort.Slice(views, func(i, j int) bool {
		left := conversation.messages[views[i].MessageID]
		right := conversation.messages[views[j].MessageID]
		if left.firstSeq != right.firstSeq {
			return left.firstSeq < right.firstSeq
		}
		return views[i].MessageID < views[j].MessageID
	})
	return views
}

// Operation returns one operation by sequence number.
func (s *MessagingConversationSync) Operation(seq int64) (MessageOperation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.operations[seq]
	return op, ok
}

// Cursor returns the confirmed cursor of one device.
func (s *MessagingConversationSync) Cursor(conversationID, deviceID string) (DeviceCursor, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cursor, ok := s.cursors[cursorKey{conversationID: conversationID, deviceID: deviceID}]
	if !ok {
		return DeviceCursor{}, false
	}
	latestSeq := int64(0)
	if conversation := s.conversations[conversationID]; conversation != nil {
		latestSeq = conversation.latestSeq
	}
	cursor.State = cursorState(cursor.LastSeq, latestSeq)
	return cursor, true
}

type snapshotView struct {
	MessageID      string            `json:"message_id"`
	ConversationID string            `json:"conversation_id"`
	Text           string            `json:"text"`
	Deleted        bool              `json:"deleted"`
	LastSeq        int64             `json:"last_seq"`
	EditCount      int               `json:"edit_count"`
	FirstSeq       int64             `json:"first_seq"`
	DeleteOp       *MessageOperation `json:"delete_op,omitempty"`
}

type snapshotPayload struct {
	Version    int                `json:"version"`
	NextSeq    int64              `json:"next_seq"`
	Operations []MessageOperation `json:"operations"`
	Views      []snapshotView     `json:"views"`
	Cursors    []DeviceCursor     `json:"cursors"`
}

// Snapshot serialises operations, views, cursors and the next sequence number.
func (s *MessagingConversationSync) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload := snapshotPayload{
		Version:    snapshotFormatVersion,
		NextSeq:    s.nextSeq,
		Operations: make([]MessageOperation, 0, len(s.operations)),
		Views:      make([]snapshotView, 0),
		Cursors:    make([]DeviceCursor, 0, len(s.cursors)),
	}
	for _, op := range s.operations {
		payload.Operations = append(payload.Operations, op)
	}
	sort.Slice(payload.Operations, func(i, j int) bool {
		return payload.Operations[i].Seq < payload.Operations[j].Seq
	})

	conversationIDs := make([]string, 0, len(s.conversations))
	for conversationID := range s.conversations {
		conversationIDs = append(conversationIDs, conversationID)
	}
	sort.Strings(conversationIDs)
	for _, conversationID := range conversationIDs {
		conversation := s.conversations[conversationID]
		messageIDs := make([]string, 0, len(conversation.messages))
		for messageID := range conversation.messages {
			messageIDs = append(messageIDs, messageID)
		}
		sort.Slice(messageIDs, func(i, j int) bool {
			left := conversation.messages[messageIDs[i]]
			right := conversation.messages[messageIDs[j]]
			if left.firstSeq != right.firstSeq {
				return left.firstSeq < right.firstSeq
			}
			return messageIDs[i] < messageIDs[j]
		})
		for _, messageID := range messageIDs {
			message := conversation.messages[messageID]
			view := snapshotView{
				MessageID:      messageID,
				ConversationID: conversationID,
				Text:           message.text,
				Deleted:        message.deleted,
				LastSeq:        message.lastSeq,
				EditCount:      message.editCount,
				FirstSeq:       message.firstSeq,
			}
			if message.hasDelete {
				deleteOp := message.deleteOp
				view.DeleteOp = &deleteOp
			}
			payload.Views = append(payload.Views, view)
		}
	}

	for key, cursor := range s.cursors {
		latestSeq := int64(0)
		if conversation := s.conversations[key.conversationID]; conversation != nil {
			latestSeq = conversation.latestSeq
		}
		cursor.State = cursorState(cursor.LastSeq, latestSeq)
		payload.Cursors = append(payload.Cursors, cursor)
	}
	sort.Slice(payload.Cursors, func(i, j int) bool {
		if payload.Cursors[i].ConversationID != payload.Cursors[j].ConversationID {
			return payload.Cursors[i].ConversationID < payload.Cursors[j].ConversationID
		}
		return payload.Cursors[i].DeviceID < payload.Cursors[j].DeviceID
	})

	return json.Marshal(payload)
}

// Restore replaces the service content with a snapshot payload.
func (s *MessagingConversationSync) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotFormatVersion || payload.NextSeq <= 0 {
		return ErrBadSnapshot
	}

	operations := make(map[int64]MessageOperation, len(payload.Operations))
	operationLists := make(map[string][]MessageOperation)
	maxOperationSeq := int64(0)
	for _, op := range payload.Operations {
		if !validSnapshotOperation(op) {
			return ErrBadSnapshot
		}
		if _, exists := operations[op.Seq]; exists {
			return ErrBadSnapshot
		}
		operations[op.Seq] = op
		operationLists[op.ConversationID] = append(operationLists[op.ConversationID], op)
		if op.Seq > maxOperationSeq {
			maxOperationSeq = op.Seq
		}
	}

	conversations := make(map[string]*conversationState)
	for conversationID, ops := range operationLists {
		sort.Slice(ops, func(i, j int) bool { return ops[i].Seq < ops[j].Seq })
		operationLists[conversationID] = ops
		conversations[conversationID] = &conversationState{
			operations: ops,
			messages:   make(map[string]*messageState),
		}
	}

	seenViews := make(map[cursorKey]struct{}, len(payload.Views))
	maxViewSeq := int64(0)
	for _, view := range payload.Views {
		if strings.TrimSpace(view.ConversationID) == "" || strings.TrimSpace(view.MessageID) == "" ||
			view.FirstSeq <= 0 || view.LastSeq < view.FirstSeq || view.EditCount < 0 {
			return ErrBadSnapshot
		}
		key := cursorKey{conversationID: view.ConversationID, deviceID: view.MessageID}
		if _, exists := seenViews[key]; exists {
			return ErrBadSnapshot
		}
		seenViews[key] = struct{}{}

		message := &messageState{
			firstSeq:  view.FirstSeq,
			text:      view.Text,
			deleted:   view.Deleted,
			lastSeq:   view.LastSeq,
			editCount: view.EditCount,
		}
		if view.Deleted {
			if view.Text != "" || view.DeleteOp == nil {
				return ErrBadSnapshot
			}
			deleteOp := *view.DeleteOp
			if !validSnapshotOperation(deleteOp) || deleteOp.Kind != OpKindDelete ||
				deleteOp.ConversationID != view.ConversationID ||
				deleteOp.MessageID != view.MessageID || deleteOp.Seq != view.LastSeq {
				return ErrBadSnapshot
			}
			message.deleteOp = deleteOp
			message.hasDelete = true
		} else if view.DeleteOp != nil || strings.TrimSpace(view.Text) == "" {
			return ErrBadSnapshot
		}

		conversation := conversations[view.ConversationID]
		if conversation == nil {
			conversation = &conversationState{messages: make(map[string]*messageState)}
			conversations[view.ConversationID] = conversation
		}
		if _, exists := conversation.messages[view.MessageID]; exists {
			return ErrBadSnapshot
		}
		conversation.messages[view.MessageID] = message
		if view.LastSeq > conversation.latestSeq {
			conversation.latestSeq = view.LastSeq
		}
		if view.LastSeq > maxViewSeq {
			maxViewSeq = view.LastSeq
		}
	}

	for conversationID, ops := range operationLists {
		conversation := conversations[conversationID]
		for _, op := range ops {
			if op.Seq > conversation.latestSeq {
				return ErrBadSnapshot
			}
			message, exists := conversation.messages[op.MessageID]
			if !exists || op.Seq < message.firstSeq || op.Seq > message.lastSeq {
				return ErrBadSnapshot
			}
			if op.Kind == OpKindSend && op.Seq != message.firstSeq {
				return ErrBadSnapshot
			}
			if op.Kind == OpKindDelete &&
				(!message.deleted || !message.hasDelete || message.deleteOp.Seq != op.Seq) {
				return ErrBadSnapshot
			}
		}
	}

	for conversationID, conversation := range conversations {
		if conversation.latestSeq > 0 && len(conversation.operations) == 0 {
			return ErrBadSnapshot
		}
		if len(conversation.operations) == 0 {
			continue
		}
		firstRetainedSeq := conversation.operations[0].Seq
		firstMessageSeq := int64(0)
		for messageID, message := range conversation.messages {
			if firstMessageSeq == 0 || message.firstSeq < firstMessageSeq {
				firstMessageSeq = message.firstSeq
			}
			if message.firstSeq >= firstRetainedSeq {
				op, exists := operations[message.firstSeq]
				if !exists || op.ConversationID != conversationID || op.MessageID != messageID || op.Kind != OpKindSend {
					return ErrBadSnapshot
				}
			}
			if message.lastSeq >= firstRetainedSeq {
				op, exists := operations[message.lastSeq]
				if !exists || op.ConversationID != conversationID || op.MessageID != messageID {
					return ErrBadSnapshot
				}
				if message.deleted {
					if op.Kind != OpKindDelete {
						return ErrBadSnapshot
					}
				} else if (op.Kind != OpKindSend && op.Kind != OpKindEdit) || op.Text != message.text {
					return ErrBadSnapshot
				}
			}
		}
		if firstMessageSeq > 0 && firstRetainedSeq > firstMessageSeq {
			conversation.retentionStart = firstRetainedSeq - 1
		}
	}

	cursors := make(map[cursorKey]DeviceCursor, len(payload.Cursors))
	for _, cursor := range payload.Cursors {
		if strings.TrimSpace(cursor.ConversationID) == "" || strings.TrimSpace(cursor.DeviceID) == "" || cursor.LastSeq < 0 {
			return ErrBadSnapshot
		}
		key := cursorKey{conversationID: cursor.ConversationID, deviceID: cursor.DeviceID}
		if _, exists := cursors[key]; exists {
			return ErrBadSnapshot
		}
		latestSeq := int64(0)
		if conversation := conversations[cursor.ConversationID]; conversation != nil {
			latestSeq = conversation.latestSeq
		}
		if cursor.LastSeq > latestSeq {
			return ErrBadSnapshot
		}
		cursor.State = cursorState(cursor.LastSeq, latestSeq)
		cursors[key] = cursor
	}

	highestSeq := maxOperationSeq
	if maxViewSeq > highestSeq {
		highestSeq = maxViewSeq
	}
	if payload.NextSeq <= highestSeq {
		return ErrBadSnapshot
	}

	for _, conversation := range conversations {
		trimOperations(conversation, s.cfg.Retention, operations)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextSeq = payload.NextSeq
	s.operations = operations
	s.conversations = conversations
	s.cursors = cursors
	return nil
}

func (s *MessagingConversationSync) conversationLocked(conversationID string) *conversationState {
	conversation := s.conversations[conversationID]
	if conversation == nil {
		conversation = &conversationState{messages: make(map[string]*messageState)}
		s.conversations[conversationID] = conversation
	}
	return conversation
}

func (s *MessagingConversationSync) appendOperationLocked(conversationID string, conversation *conversationState, messageID, deviceID, kind, text string) MessageOperation {
	seq := s.nextSeq
	s.nextSeq++
	conversation.latestSeq = seq

	op := MessageOperation{
		Seq:            seq,
		OpID:           fmt.Sprintf("op-%d", seq),
		ConversationID: conversationID,
		MessageID:      messageID,
		DeviceID:       deviceID,
		Kind:           kind,
		Text:           text,
		At:             s.now,
		State:          OpStateAppended,
	}
	conversation.operations = append(conversation.operations, op)
	s.operations[seq] = op
	trimOperations(conversation, s.cfg.Retention, s.operations)
	return op
}

func trimOperations(conversation *conversationState, retention int, operations map[int64]MessageOperation) {
	if retention <= 0 || len(conversation.operations) <= retention {
		return
	}
	removeCount := len(conversation.operations) - retention
	for _, op := range conversation.operations[:removeCount] {
		delete(operations, op.Seq)
	}
	firstRetainedSeq := conversation.operations[removeCount].Seq
	remaining := make([]MessageOperation, len(conversation.operations)-removeCount)
	copy(remaining, conversation.operations[removeCount:])
	conversation.operations = remaining
	conversation.retentionStart = firstRetainedSeq - 1
}

func conversationStartCursor(conversation *conversationState) int64 {
	if len(conversation.operations) > 0 {
		return conversation.retentionStart
	}
	return conversation.latestSeq
}

func cursorState(lastSeq, latestSeq int64) string {
	if lastSeq >= latestSeq {
		return CursorStateCaughtUp
	}
	return CursorStateBehind
}

func validIDs(conversationID, messageID, deviceID string) bool {
	return validConversationDevice(conversationID, deviceID) && strings.TrimSpace(messageID) != ""
}

func validConversationDevice(conversationID, deviceID string) bool {
	return strings.TrimSpace(conversationID) != "" && strings.TrimSpace(deviceID) != ""
}

func validSnapshotOperation(op MessageOperation) bool {
	if op.Seq <= 0 || strings.TrimSpace(op.ConversationID) == "" ||
		strings.TrimSpace(op.MessageID) == "" || strings.TrimSpace(op.DeviceID) == "" ||
		strings.TrimSpace(op.OpID) == "" {
		return false
	}
	if op.State != OpStateAppended && op.State != OpStateConfirmed {
		return false
	}
	switch op.Kind {
	case OpKindSend, OpKindEdit:
		return strings.TrimSpace(op.Text) != ""
	case OpKindDelete:
		return op.Text == ""
	default:
		return false
	}
}
