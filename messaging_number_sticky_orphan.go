package task

import (
	"errors"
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

// MessagingNumberStickyOrphan owns the number pool, session bindings and
// orphan reply queue.
type MessagingNumberStickyOrphan struct {
	mu         sync.Mutex
	numbers    map[string]*SmsNumber
	bindings   map[string]*NumberPoolBinding
	byNumber   map[string][]*NumberPoolBinding
	replies    map[string]*OrphanReply
	replyOrder []string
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
	return errNotImplemented
}

// DisableNumber deactivates one number for future sends.
func (m *MessagingNumberStickyOrphan) DisableNumber(numberID string) error {
	return errNotImplemented
}

// Send returns the sticky number of one session, binding an available number
// on the first send.
func (m *MessagingNumberStickyOrphan) Send(sessionID, signature string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// EndSession ends the binding of one session and releases its number.
func (m *MessagingNumberStickyOrphan) EndSession(sessionID string, at time.Time) error {
	return errNotImplemented
}

// BindingOf returns the binding of one session.
func (m *MessagingNumberStickyOrphan) BindingOf(sessionID string) (NumberPoolBinding, bool) {
	return NumberPoolBinding{}, false
}

// NumberState returns one number record.
func (m *MessagingNumberStickyOrphan) NumberState(numberID string) (SmsNumber, bool) {
	return SmsNumber{}, false
}

// ApproveReuse makes one released number available after manual approval.
func (m *MessagingNumberStickyOrphan) ApproveReuse(numberID string) error {
	return errNotImplemented
}

// ReceiveReply aggregates one inbound reply or parks it as an orphan.
func (m *MessagingNumberStickyOrphan) ReceiveReply(replyID, toNumber, fromNumber, signature string, at time.Time) (ReplyOutcome, error) {
	return ReplyOutcome{}, errNotImplemented
}

// MatchOrphan retries matching one orphan reply against historical bindings.
func (m *MessagingNumberStickyOrphan) MatchOrphan(replyID string, at time.Time) (ReplyOutcome, error) {
	return ReplyOutcome{}, errNotImplemented
}

// ClaimOrphan attaches one orphan reply to a session by manual claim.
func (m *MessagingNumberStickyOrphan) ClaimOrphan(replyID, sessionID, agent string, at time.Time) (OrphanReply, error) {
	return OrphanReply{}, errNotImplemented
}

// CloseOrphan closes one unclaimed or claimed orphan reply.
func (m *MessagingNumberStickyOrphan) CloseOrphan(replyID, reason string, at time.Time) error {
	return errNotImplemented
}

// ReplyState returns one inbound reply.
func (m *MessagingNumberStickyOrphan) ReplyState(replyID string) (OrphanReply, bool) {
	return OrphanReply{}, false
}

// Orphans returns the identifiers of replies still waiting for matching.
func (m *MessagingNumberStickyOrphan) Orphans() []string {
	return nil
}

// Snapshot serialises numbers, bindings and replies.
func (m *MessagingNumberStickyOrphan) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (m *MessagingNumberStickyOrphan) Restore(data []byte) error {
	return errNotImplemented
}
