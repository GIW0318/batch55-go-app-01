package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidNumber     = errors.New("invalid number")
	ErrNumberExists      = errors.New("number already registered")
	ErrNumberNotFound    = errors.New("number not found")
	ErrNumberNotReusable = errors.New("number is not in a reusable state")
	ErrInvalidSession    = errors.New("invalid session")
	ErrInvalidSignature  = errors.New("invalid signature")
	ErrInvalidReply      = errors.New("invalid reply")
	ErrReplyExists       = errors.New("reply already received")
	ErrReplyNotFound     = errors.New("reply not found")
	ErrReplyNotOrphan    = errors.New("reply is not an orphan")
	ErrReplyClosed       = errors.New("reply already closed")
	ErrPoolExhausted     = errors.New("number pool exhausted")
	ErrNumberDisabled    = errors.New("bound number is disabled")
	ErrSessionClosed     = errors.New("session already ended")
	ErrSessionNotFound   = errors.New("session not found")
	ErrOrphanNoMatch     = errors.New("orphan reply matches no session")
	ErrOrphanNotExpired  = errors.New("orphan reply has not reached the seven-day close age")
	ErrBadSnapshot       = errors.New("malformed messaging snapshot")
)

// SMS number states.
const (
	NumberStatusAvailable = "available"
	NumberStatusBound     = "bound"
	NumberStatusDisabled  = "disabled"
	NumberStatusReleased  = "released"
)

// Binding states.
const (
	BindingStateActive = "active"
	BindingStateEnded  = "ended"
)

// Reply states.
const (
	ReplyStatusAggregated = "aggregated"
	ReplyStatusOrphan     = "orphan"
	ReplyStatusClaimed    = "claimed"
	ReplyStatusClosed     = "closed"
)

// ReplyWindow is how long after a session ends its replies still aggregate.
const ReplyWindow = 72 * time.Hour

// OrphanCloseWindow is the age after which an unclaimed orphan may be closed
// by the expiry workflow.
const OrphanCloseWindow = 7 * 24 * time.Hour

const snapshotVersion = 1

// SmsNumber is one sending number of the pool.
type SmsNumber struct {
	ID           string
	Status       string
	BoundSession string
}

// NumberPoolBinding is the sticky binding between one session and one number.
type NumberPoolBinding struct {
	SessionID string
	NumberID  string
	Signature string
	BoundAt   time.Time
	EndedAt   time.Time
	State     string
}

// OrphanReply is one inbound reply and its aggregation state.
type OrphanReply struct {
	ID         string
	ToNumber   string
	FromNumber string
	Signature  string
	ReceivedAt time.Time
	SessionID  string
	Status     string
	ClaimedBy  string
}

// ReplyOutcome reports where one reply was aggregated.
type ReplyOutcome struct {
	ReplyID   string
	SessionID string
	Status    string
	Matched   bool
}

type messagingSnapshot struct {
	Version     int                 `json:"version"`
	Numbers     []SmsNumber         `json:"numbers"`
	NumberOrder []string            `json:"number_order"`
	Bindings    []NumberPoolBinding `json:"bindings"`
	Replies     []OrphanReply       `json:"replies"`
	ReplyOrder  []string            `json:"reply_order"`
}

// MessagingNumberStickyOrphan owns the number pool, session bindings and
// orphan reply queue.
type MessagingNumberStickyOrphan struct {
	mu          sync.Mutex
	numbers     map[string]*SmsNumber
	numberOrder []string
	bindings    map[string]*NumberPoolBinding
	byNumber    map[string][]*NumberPoolBinding
	replies     map[string]*OrphanReply
	replyOrder  []string
}

// NewMessagingNumberStickyOrphan builds an empty messaging module.
func NewMessagingNumberStickyOrphan() *MessagingNumberStickyOrphan {
	return &MessagingNumberStickyOrphan{
		numbers:  make(map[string]*SmsNumber),
		bindings: make(map[string]*NumberPoolBinding),
		byNumber: make(map[string][]*NumberPoolBinding),
		replies:  make(map[string]*OrphanReply),
	}
}

// RegisterNumber adds one number to the pool in the available state.
func (m *MessagingNumberStickyOrphan) RegisterNumber(numberID string) error {
	numberID = strings.TrimSpace(numberID)
	if numberID == "" {
		return fmt.Errorf("%w: number id is empty", ErrInvalidNumber)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.numbers[numberID]; exists {
		return fmt.Errorf("%w: %s", ErrNumberExists, numberID)
	}

	m.numbers[numberID] = &SmsNumber{ID: numberID, Status: NumberStatusAvailable}
	m.numberOrder = append(m.numberOrder, numberID)
	return nil
}

// DisableNumber deactivates one number for future sends.
func (m *MessagingNumberStickyOrphan) DisableNumber(numberID string) error {
	numberID = strings.TrimSpace(numberID)
	if numberID == "" {
		return fmt.Errorf("%w: number id is empty", ErrInvalidNumber)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	number, ok := m.numbers[numberID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNumberNotFound, numberID)
	}
	if number.Status == NumberStatusDisabled {
		return nil
	}

	number.Status = NumberStatusDisabled
	return nil
}

// Send returns the sticky number of one session, binding an available number
// on the first send.
func (m *MessagingNumberStickyOrphan) Send(sessionID, signature string, at time.Time) (string, error) {
	sessionID = strings.TrimSpace(sessionID)
	signature = strings.TrimSpace(signature)
	if sessionID == "" {
		return "", fmt.Errorf("%w: session id is empty", ErrInvalidSession)
	}
	if signature == "" {
		return "", fmt.Errorf("%w: signature is empty", ErrInvalidSignature)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if binding, exists := m.bindings[sessionID]; exists {
		if binding.State == BindingStateEnded {
			return "", fmt.Errorf("%w: %s", ErrSessionClosed, sessionID)
		}

		number, ok := m.numbers[binding.NumberID]
		if !ok {
			return "", fmt.Errorf("%w: binding number %s", ErrNumberNotFound, binding.NumberID)
		}
		if number.Status == NumberStatusDisabled {
			return "", fmt.Errorf("%w: %s", ErrNumberDisabled, number.ID)
		}
		if number.Status != NumberStatusBound || number.BoundSession != sessionID {
			return "", fmt.Errorf("%w: binding %s is not active on %s", ErrInvalidSession, binding.NumberID, sessionID)
		}
		return binding.NumberID, nil
	}

	var selected *SmsNumber
	for _, numberID := range m.numberOrder {
		number := m.numbers[numberID]
		if number != nil && number.Status == NumberStatusAvailable {
			selected = number
			break
		}
	}
	if selected == nil {
		return "", fmt.Errorf("%w: no available number for session %s", ErrPoolExhausted, sessionID)
	}

	binding := &NumberPoolBinding{
		SessionID: sessionID,
		NumberID:  selected.ID,
		Signature: signature,
		BoundAt:   at,
		State:     BindingStateActive,
	}
	m.bindings[sessionID] = binding
	m.byNumber[selected.ID] = append(m.byNumber[selected.ID], binding)

	selected.Status = NumberStatusBound
	selected.BoundSession = sessionID
	return selected.ID, nil
}

// EndSession ends the binding of one session and releases its number.
func (m *MessagingNumberStickyOrphan) EndSession(sessionID string, at time.Time) error {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return fmt.Errorf("%w: session id is empty", ErrInvalidSession)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	binding, ok := m.bindings[sessionID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrSessionNotFound, sessionID)
	}
	if binding.State == BindingStateEnded {
		return fmt.Errorf("%w: %s", ErrSessionClosed, sessionID)
	}

	binding.State = BindingStateEnded
	binding.EndedAt = at

	number := m.numbers[binding.NumberID]
	if number != nil && number.Status != NumberStatusDisabled {
		number.Status = NumberStatusReleased
	}
	if number != nil {
		number.BoundSession = ""
	}
	return nil
}

// BindingOf returns the binding of one session.
func (m *MessagingNumberStickyOrphan) BindingOf(sessionID string) (NumberPoolBinding, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	binding, ok := m.bindings[sessionID]
	if !ok {
		return NumberPoolBinding{}, false
	}
	return *binding, true
}

// NumberState returns one number record.
func (m *MessagingNumberStickyOrphan) NumberState(numberID string) (SmsNumber, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	number, ok := m.numbers[numberID]
	if !ok {
		return SmsNumber{}, false
	}
	return *number, true
}

// ApproveReuse makes one released number available after manual approval.
func (m *MessagingNumberStickyOrphan) ApproveReuse(numberID string) error {
	numberID = strings.TrimSpace(numberID)
	if numberID == "" {
		return fmt.Errorf("%w: number id is empty", ErrInvalidNumber)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	number, ok := m.numbers[numberID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNumberNotFound, numberID)
	}
	if number.Status != NumberStatusReleased {
		return fmt.Errorf("%w: %s is %s", ErrNumberNotReusable, numberID, number.Status)
	}

	number.Status = NumberStatusAvailable
	number.BoundSession = ""
	return nil
}

// ReceiveReply aggregates one inbound reply or parks it as an orphan.
func (m *MessagingNumberStickyOrphan) ReceiveReply(replyID, toNumber, fromNumber, signature string, at time.Time) (ReplyOutcome, error) {
	replyID = strings.TrimSpace(replyID)
	toNumber = strings.TrimSpace(toNumber)
	signature = strings.TrimSpace(signature)
	if replyID == "" || toNumber == "" {
		return ReplyOutcome{}, fmt.Errorf("%w: reply id and receiving number are required", ErrInvalidReply)
	}
	if signature == "" {
		return ReplyOutcome{}, fmt.Errorf("%w: reply signature is required", ErrInvalidSignature)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, exists := m.replies[replyID]; exists {
		return ReplyOutcome{}, fmt.Errorf("%w: %s", ErrReplyExists, replyID)
	}

	reply := &OrphanReply{
		ID:         replyID,
		ToNumber:   toNumber,
		FromNumber: fromNumber,
		Signature:  signature,
		ReceivedAt: at,
		Status:     ReplyStatusOrphan,
	}
	m.replies[replyID] = reply
	m.replyOrder = append(m.replyOrder, replyID)

	if binding := m.matchBindingLocked(toNumber, signature, at); binding != nil {
		reply.SessionID = binding.SessionID
		reply.Status = ReplyStatusAggregated
		return ReplyOutcome{
			ReplyID:   replyID,
			SessionID: binding.SessionID,
			Status:    ReplyStatusAggregated,
			Matched:   true,
		}, nil
	}

	return ReplyOutcome{
		ReplyID: replyID,
		Status:  ReplyStatusOrphan,
		Matched: false,
	}, nil
}

// MatchOrphan retries matching one orphan reply against historical bindings.
func (m *MessagingNumberStickyOrphan) MatchOrphan(replyID string, at time.Time) (ReplyOutcome, error) {
	replyID = strings.TrimSpace(replyID)

	m.mu.Lock()
	defer m.mu.Unlock()

	reply, ok := m.replies[replyID]
	if !ok {
		return ReplyOutcome{}, fmt.Errorf("%w: %s", ErrReplyNotFound, replyID)
	}
	if reply.Status != ReplyStatusOrphan {
		return ReplyOutcome{}, fmt.Errorf("%w: %s has status %s", ErrReplyNotOrphan, replyID, reply.Status)
	}

	binding := m.matchBindingLocked(reply.ToNumber, reply.Signature, reply.ReceivedAt)
	if binding == nil {
		return ReplyOutcome{
			ReplyID: replyID,
			Status:  ReplyStatusOrphan,
			Matched: false,
		}, fmt.Errorf("%w: %s", ErrOrphanNoMatch, replyID)
	}

	reply.SessionID = binding.SessionID
	reply.Status = ReplyStatusAggregated
	return ReplyOutcome{
		ReplyID:   replyID,
		SessionID: binding.SessionID,
		Status:    ReplyStatusAggregated,
		Matched:   true,
	}, nil
}

// ClaimOrphan attaches one orphan reply to a session by manual claim.
func (m *MessagingNumberStickyOrphan) ClaimOrphan(replyID, sessionID, agent string, at time.Time) (OrphanReply, error) {
	replyID = strings.TrimSpace(replyID)
	sessionID = strings.TrimSpace(sessionID)
	agent = strings.TrimSpace(agent)
	if replyID == "" {
		return OrphanReply{}, fmt.Errorf("%w: reply id is empty", ErrInvalidReply)
	}
	if sessionID == "" {
		return OrphanReply{}, fmt.Errorf("%w: session id is empty", ErrInvalidSession)
	}
	if agent == "" {
		return OrphanReply{}, fmt.Errorf("%w: agent is empty", ErrInvalidReply)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	reply, ok := m.replies[replyID]
	if !ok {
		return OrphanReply{}, fmt.Errorf("%w: %s", ErrReplyNotFound, replyID)
	}
	if reply.Status != ReplyStatusOrphan {
		return OrphanReply{}, fmt.Errorf("%w: %s has status %s", ErrReplyNotOrphan, replyID, reply.Status)
	}
	if _, ok := m.bindings[sessionID]; !ok {
		return OrphanReply{}, fmt.Errorf("%w: %s", ErrSessionNotFound, sessionID)
	}

	reply.SessionID = sessionID
	reply.Status = ReplyStatusClaimed
	reply.ClaimedBy = agent
	return *reply, nil
}

// CloseOrphan closes one unclaimed or claimed orphan reply.
func (m *MessagingNumberStickyOrphan) CloseOrphan(replyID, reason string, at time.Time) error {
	replyID = strings.TrimSpace(replyID)
	reason = strings.TrimSpace(reason)
	if replyID == "" {
		return fmt.Errorf("%w: reply id is empty", ErrInvalidReply)
	}
	if reason == "" {
		return fmt.Errorf("%w: close reason is empty", ErrInvalidReply)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	reply, ok := m.replies[replyID]
	if !ok {
		return fmt.Errorf("%w: %s", ErrReplyNotFound, replyID)
	}
	if reply.Status == ReplyStatusClosed {
		return fmt.Errorf("%w: %s", ErrReplyClosed, replyID)
	}
	if reply.Status != ReplyStatusOrphan && reply.Status != ReplyStatusClaimed {
		return fmt.Errorf("%w: %s has status %s", ErrReplyNotOrphan, replyID, reply.Status)
	}
	if reply.Status == ReplyStatusOrphan && !at.IsZero() && at.Sub(reply.ReceivedAt) < OrphanCloseWindow {
		return fmt.Errorf("%w: %w: reply %s received at %s", ErrOrphanNotExpired, ErrInvalidReply, replyID, reply.ReceivedAt.Format(time.RFC3339))
	}

	reply.Status = ReplyStatusClosed
	return nil
}

// ReplyState returns one inbound reply.
func (m *MessagingNumberStickyOrphan) ReplyState(replyID string) (OrphanReply, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	reply, ok := m.replies[replyID]
	if !ok {
		return OrphanReply{}, false
	}
	return *reply, true
}

// Orphans returns the identifiers of replies still waiting for matching.
func (m *MessagingNumberStickyOrphan) Orphans() []string {
	m.mu.Lock()
	defer m.mu.Unlock()

	orphans := make([]string, 0)
	for _, replyID := range m.replyOrder {
		if reply, ok := m.replies[replyID]; ok && reply.Status == ReplyStatusOrphan {
			orphans = append(orphans, replyID)
		}
	}
	return orphans
}

// Snapshot serialises numbers, bindings and replies.
func (m *MessagingNumberStickyOrphan) Snapshot() ([]byte, error) {
	m.mu.Lock()
	snapshot := messagingSnapshot{Version: snapshotVersion}
	for _, numberID := range m.numberOrder {
		if number, ok := m.numbers[numberID]; ok {
			snapshot.Numbers = append(snapshot.Numbers, *number)
		}
		snapshot.NumberOrder = append(snapshot.NumberOrder, numberID)
	}
	for _, sessionID := range m.bindingsOrderLocked() {
		snapshot.Bindings = append(snapshot.Bindings, *m.bindings[sessionID])
	}
	for _, replyID := range m.replyOrder {
		if reply, ok := m.replies[replyID]; ok {
			snapshot.Replies = append(snapshot.Replies, *reply)
		}
		snapshot.ReplyOrder = append(snapshot.ReplyOrder, replyID)
	}
	m.mu.Unlock()

	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the module content with a snapshot payload.
func (m *MessagingNumberStickyOrphan) Restore(data []byte) error {
	var snapshot messagingSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return err
	}

	numbers := make(map[string]*SmsNumber, len(snapshot.Numbers))
	numberOrder := make([]string, 0, len(snapshot.NumberOrder))
	for _, item := range snapshot.Numbers {
		number := item
		numbers[number.ID] = &number
	}
	for _, numberID := range snapshot.NumberOrder {
		if _, ok := numbers[numberID]; ok {
			numberOrder = append(numberOrder, numberID)
		}
	}

	bindings := make(map[string]*NumberPoolBinding, len(snapshot.Bindings))
	byNumber := make(map[string][]*NumberPoolBinding)
	for _, item := range snapshot.Bindings {
		binding := item
		bindings[binding.SessionID] = &binding
		byNumber[binding.NumberID] = append(byNumber[binding.NumberID], bindings[binding.SessionID])
	}

	replies := make(map[string]*OrphanReply, len(snapshot.Replies))
	for _, item := range snapshot.Replies {
		reply := item
		replies[reply.ID] = &reply
	}
	replyOrder := append([]string(nil), snapshot.ReplyOrder...)

	m.mu.Lock()
	m.numbers = numbers
	m.numberOrder = numberOrder
	m.bindings = bindings
	m.byNumber = byNumber
	m.replies = replies
	m.replyOrder = replyOrder
	m.mu.Unlock()
	return nil
}

func (m *MessagingNumberStickyOrphan) bindingsOrderLocked() []string {
	sessionIDs := make([]string, 0, len(m.bindings))
	for sessionID := range m.bindings {
		sessionIDs = append(sessionIDs, sessionID)
	}
	for i := 1; i < len(sessionIDs); i++ {
		for j := i; j > 0 && sessionIDs[j-1] > sessionIDs[j]; j-- {
			sessionIDs[j-1], sessionIDs[j] = sessionIDs[j], sessionIDs[j-1]
		}
	}
	return sessionIDs
}

// matchBindingLocked finds a binding satisfying the receiving number,
// signature and reply-time window at the same time.
func (m *MessagingNumberStickyOrphan) matchBindingLocked(toNumber, signature string, receivedAt time.Time) *NumberPoolBinding {
	var best *NumberPoolBinding
	for _, candidate := range m.byNumber[toNumber] {
		if candidate.Signature != signature {
			continue
		}
		if !replyTimeInBindingWindow(candidate, receivedAt) {
			continue
		}
		if best == nil || bindingMatchPriority(candidate) > bindingMatchPriority(best) ||
			(bindingMatchPriority(candidate) == bindingMatchPriority(best) && candidate.BoundAt.After(best.BoundAt)) {
			best = candidate
		}
	}
	return best
}

func replyTimeInBindingWindow(binding *NumberPoolBinding, receivedAt time.Time) bool {
	if receivedAt.IsZero() {
		return true
	}
	if receivedAt.Before(binding.BoundAt) {
		return false
	}
	if binding.State == BindingStateActive {
		return true
	}
	if binding.EndedAt.IsZero() {
		return true
	}
	return !receivedAt.After(binding.EndedAt.Add(ReplyWindow))
}

func bindingMatchPriority(binding *NumberPoolBinding) int {
	if binding.State == BindingStateActive {
		return 2
	}
	return 1
}

func validateSnapshot(snapshot *messagingSnapshot) error {
	if snapshot == nil || snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version", ErrBadSnapshot)
	}

	numberIDs := make(map[string]struct{}, len(snapshot.Numbers))
	for _, number := range snapshot.Numbers {
		if strings.TrimSpace(number.ID) == "" {
			return fmt.Errorf("%w: empty number id", ErrBadSnapshot)
		}
		if _, exists := numberIDs[number.ID]; exists {
			return fmt.Errorf("%w: duplicate number %s", ErrBadSnapshot, number.ID)
		}
		numberIDs[number.ID] = struct{}{}
		switch number.Status {
		case NumberStatusAvailable, NumberStatusBound, NumberStatusDisabled, NumberStatusReleased:
		default:
			return fmt.Errorf("%w: invalid number status %q", ErrBadSnapshot, number.Status)
		}
	}

	if len(snapshot.NumberOrder) != len(snapshot.Numbers) {
		return fmt.Errorf("%w: number order does not match numbers", ErrBadSnapshot)
	}
	for _, numberID := range snapshot.NumberOrder {
		if _, ok := numberIDs[numberID]; !ok {
			return fmt.Errorf("%w: unknown ordered number %s", ErrBadSnapshot, numberID)
		}
	}

	sessionIDs := make(map[string]struct{}, len(snapshot.Bindings))
	for _, binding := range snapshot.Bindings {
		if strings.TrimSpace(binding.SessionID) == "" || strings.TrimSpace(binding.NumberID) == "" {
			return fmt.Errorf("%w: empty binding identifier", ErrBadSnapshot)
		}
		if _, exists := sessionIDs[binding.SessionID]; exists {
			return fmt.Errorf("%w: duplicate binding %s", ErrBadSnapshot, binding.SessionID)
		}
		sessionIDs[binding.SessionID] = struct{}{}
		if _, ok := numberIDs[binding.NumberID]; !ok {
			return fmt.Errorf("%w: binding references unknown number %s", ErrBadSnapshot, binding.NumberID)
		}
		switch binding.State {
		case BindingStateActive, BindingStateEnded:
		default:
			return fmt.Errorf("%w: invalid binding state %q", ErrBadSnapshot, binding.State)
		}
		if binding.State == BindingStateEnded && binding.EndedAt.IsZero() {
			return fmt.Errorf("%w: ended binding %s has no end time", ErrBadSnapshot, binding.SessionID)
		}
	}

	replyIDs := make(map[string]struct{}, len(snapshot.Replies))
	for _, reply := range snapshot.Replies {
		if strings.TrimSpace(reply.ID) == "" || strings.TrimSpace(reply.ToNumber) == "" || strings.TrimSpace(reply.Signature) == "" {
			return fmt.Errorf("%w: invalid reply identifiers", ErrBadSnapshot)
		}
		if _, exists := replyIDs[reply.ID]; exists {
			return fmt.Errorf("%w: duplicate reply %s", ErrBadSnapshot, reply.ID)
		}
		replyIDs[reply.ID] = struct{}{}
		switch reply.Status {
		case ReplyStatusAggregated, ReplyStatusOrphan, ReplyStatusClaimed, ReplyStatusClosed:
		default:
			return fmt.Errorf("%w: invalid reply status %q", ErrBadSnapshot, reply.Status)
		}
		if reply.Status == ReplyStatusAggregated || reply.Status == ReplyStatusClaimed {
			if _, ok := sessionIDs[reply.SessionID]; !ok {
				return fmt.Errorf("%w: reply %s references unknown session %s", ErrBadSnapshot, reply.ID, reply.SessionID)
			}
		}
	}

	if len(snapshot.ReplyOrder) != len(snapshot.Replies) {
		return fmt.Errorf("%w: reply order does not match replies", ErrBadSnapshot)
	}
	seenOrder := make(map[string]struct{}, len(snapshot.ReplyOrder))
	for _, replyID := range snapshot.ReplyOrder {
		if _, ok := replyIDs[replyID]; !ok {
			return fmt.Errorf("%w: unknown ordered reply %s", ErrBadSnapshot, replyID)
		}
		if _, exists := seenOrder[replyID]; exists {
			return fmt.Errorf("%w: duplicate ordered reply %s", ErrBadSnapshot, replyID)
		}
		seenOrder[replyID] = struct{}{}
	}
	return nil
}
