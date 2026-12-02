package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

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

// category holds the versioned active message set of one category.
type category struct {
	id      string
	name    string
	version int64
	active  []string // active message IDs in receive order
}

// MessagingUnreadRecount tracks active message sets and read state.
//
// Invariants:
//   - a message ID exists at most once and belongs to exactly one category;
//   - the unread count of a category is always computed as
//     (current active set of that version) minus (read set);
//   - read-set changes never advance the active-set version;
//   - recall/archive/delete remove the message from the active set and
//     advance that category's version before any recount.
type MessagingUnreadRecount struct {
	mu         sync.RWMutex
	categories map[string]*category
	catOrder   []string
	messages   map[string]*Message
	read       map[string]struct{}
}

// NewMessagingUnreadRecount returns an empty inbox counter with the all category.
func NewMessagingUnreadRecount() *MessagingUnreadRecount {
	m := &MessagingUnreadRecount{
		categories: make(map[string]*category),
		messages:   make(map[string]*Message),
		read:       make(map[string]struct{}),
	}
	m.categories[AllCategory] = &category{id: AllCategory, name: "All"}
	m.catOrder = append(m.catOrder, AllCategory)
	return m
}

// AddCategory creates a message category.
func (m *MessagingUnreadRecount) AddCategory(categoryID, name string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.categories[categoryID]; ok {
		return ErrCategoryExists
	}
	m.categories[categoryID] = &category{id: categoryID, name: name}
	m.catOrder = append(m.catOrder, categoryID)
	return nil
}

// DeleteCategory removes a category and migrates its messages into all.
func (m *MessagingUnreadRecount) DeleteCategory(categoryID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if categoryID == AllCategory {
		return ErrAllCategoryFixed
	}
	cat, ok := m.categories[categoryID]
	if !ok {
		return ErrCategoryNotFound
	}
	all := m.categories[AllCategory]
	// Migrate active messages in receive order, appended after the
	// existing messages of all. Read state lives in the read set keyed
	// by message ID, so migration never changes read/unread status.
	if len(cat.active) > 0 {
		all.active = append(all.active, cat.active...)
		all.version++
	}
	for _, msg := range m.messages {
		if msg.CategoryID == categoryID {
			msg.CategoryID = AllCategory
		}
	}
	delete(m.categories, categoryID)
	for i, id := range m.catOrder {
		if id == categoryID {
			m.catOrder = append(m.catOrder[:i], m.catOrder[i+1:]...)
			break
		}
	}
	return nil
}

// Receive puts a new message into a category.
func (m *MessagingUnreadRecount) Receive(categoryID, messageID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cat, ok := m.categories[categoryID]
	if !ok {
		return ErrCategoryNotFound
	}
	if _, ok := m.messages[messageID]; ok {
		return ErrMessageExists
	}
	m.messages[messageID] = &Message{ID: messageID, CategoryID: categoryID, State: MessageActive}
	cat.active = append(cat.active, messageID)
	cat.version++
	return nil
}

// MarkRead marks one message as read in the read set.
func (m *MessagingUnreadRecount) MarkRead(messageID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.messages[messageID]; !ok {
		return ErrMessageNotFound
	}
	// Idempotent: adding to a set twice changes nothing and never
	// touches the active-set version.
	m.read[messageID] = struct{}{}
	return nil
}

// MarkReadBatch marks several messages as read atomically.
func (m *MessagingUnreadRecount) MarkReadBatch(messageIDs []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := make(map[string]struct{}, len(messageIDs))
	for _, id := range messageIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if _, ok := m.messages[id]; !ok {
			return fmt.Errorf("%w: %s", ErrMessageNotFound, id)
		}
	}
	for id := range seen {
		m.read[id] = struct{}{}
	}
	return nil
}

// UnmarkRead removes one message from the read set.
func (m *MessagingUnreadRecount) UnmarkRead(messageID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.messages[messageID]; !ok {
		return ErrMessageNotFound
	}
	delete(m.read, messageID)
	return nil
}

// Recall moves an active message into the recalled state.
func (m *MessagingUnreadRecount) Recall(messageID string) error {
	return m.transition(messageID, MessageRecalled)
}

// Archive moves an active message into the archived state.
func (m *MessagingUnreadRecount) Archive(messageID string) error {
	return m.transition(messageID, MessageArchived)
}

// Delete moves an active message into the deleted state.
func (m *MessagingUnreadRecount) Delete(messageID string) error {
	return m.transition(messageID, MessageDeleted)
}

// transition moves one active message out of its category's active set
// and advances that category's version before any recount happens.
func (m *MessagingUnreadRecount) transition(messageID string, state MessageState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.messages[messageID]
	if !ok {
		return ErrMessageNotFound
	}
	if msg.State != MessageActive {
		return ErrInvalidMessageState
	}
	cat := m.categories[msg.CategoryID]
	for i, id := range cat.active {
		if id == messageID {
			cat.active = append(cat.active[:i], cat.active[i+1:]...)
			break
		}
	}
	cat.version++
	msg.State = state
	return nil
}

// UnreadCount returns the unread count of a category.
func (m *MessagingUnreadRecount) UnreadCount(categoryID string) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cat, ok := m.categories[categoryID]
	if !ok {
		return 0, ErrCategoryNotFound
	}
	return m.unreadLocked(cat), nil
}

// UnreadList returns the unread list and the active-set version it used.
func (m *MessagingUnreadRecount) UnreadList(categoryID string) (UnreadSnapshot, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cat, ok := m.categories[categoryID]
	if !ok {
		return UnreadSnapshot{}, ErrCategoryNotFound
	}
	ids := make([]string, 0, len(cat.active))
	for _, id := range cat.active {
		if _, isRead := m.read[id]; !isRead {
			ids = append(ids, id)
		}
	}
	return UnreadSnapshot{
		CategoryID: categoryID,
		Version:    cat.version,
		Count:      len(ids),
		MessageIDs: ids,
	}, nil
}

// unreadLocked computes the unread count from the same active set and
// read set that UnreadList uses, so count and list can never diverge.
func (m *MessagingUnreadRecount) unreadLocked(cat *category) int {
	count := 0
	for _, id := range cat.active {
		if _, isRead := m.read[id]; !isRead {
			count++
		}
	}
	return count
}

// ActiveMessages returns the active messages of a category in receive order.
func (m *MessagingUnreadRecount) ActiveMessages(categoryID string) []Message {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cat, ok := m.categories[categoryID]
	if !ok {
		return nil
	}
	out := make([]Message, 0, len(cat.active))
	for _, id := range cat.active {
		out = append(out, *m.messages[id])
	}
	return out
}

// snapshotState is the serialized form of the counter.
type snapshotState struct {
	Categories []snapshotCategory `json:"categories"`
	Messages   []Message          `json:"messages"`
	Read       []string           `json:"read"`
}

type snapshotCategory struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Version int64    `json:"version"`
	Active  []string `json:"active"`
}

// Snapshot serializes the counter state.
func (m *MessagingUnreadRecount) Snapshot() ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	state := snapshotState{
		Categories: make([]snapshotCategory, 0, len(m.categories)),
		Messages:   make([]Message, 0, len(m.messages)),
		Read:       make([]string, 0, len(m.read)),
	}
	for _, id := range m.catOrder {
		cat := m.categories[id]
		state.Categories = append(state.Categories, snapshotCategory{
			ID:      cat.id,
			Name:    cat.name,
			Version: cat.version,
			Active:  append([]string(nil), cat.active...),
		})
	}
	for _, msg := range m.messages {
		state.Messages = append(state.Messages, *msg)
	}
	for id := range m.read {
		state.Read = append(state.Read, id)
	}
	return json.Marshal(state)
}

// Restore replaces the counter state from a snapshot.
func (m *MessagingUnreadRecount) Restore(data []byte) error {
	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}
	fresh := NewMessagingUnreadRecount()
	delete(fresh.categories, AllCategory)
	fresh.catOrder = fresh.catOrder[:0]
	for _, sc := range state.Categories {
		if _, ok := fresh.categories[sc.ID]; ok {
			return fmt.Errorf("%w: %s", ErrCategoryExists, sc.ID)
		}
		fresh.categories[sc.ID] = &category{
			id:      sc.ID,
			name:    sc.Name,
			version: sc.Version,
			active:  append([]string(nil), sc.Active...),
		}
		fresh.catOrder = append(fresh.catOrder, sc.ID)
	}
	if _, ok := fresh.categories[AllCategory]; !ok {
		return fmt.Errorf("%w: %s", ErrCategoryNotFound, AllCategory)
	}
	for _, msg := range state.Messages {
		if _, ok := fresh.messages[msg.ID]; ok {
			return fmt.Errorf("%w: %s", ErrMessageExists, msg.ID)
		}
		if _, ok := fresh.categories[msg.CategoryID]; !ok {
			return fmt.Errorf("%w: %s", ErrCategoryNotFound, msg.CategoryID)
		}
		copied := msg
		fresh.messages[msg.ID] = &copied
	}
	for _, id := range state.Read {
		if _, ok := fresh.messages[id]; !ok {
			return fmt.Errorf("%w: %s", ErrMessageNotFound, id)
		}
		fresh.read[id] = struct{}{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.categories = fresh.categories
	m.catOrder = fresh.catOrder
	m.messages = fresh.messages
	m.read = fresh.read
	return nil
}
