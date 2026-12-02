// Package task contains the auto-reply loop guard contract.
package task

import "errors"

const (
	// LoopThreshold is the number of auto-reply hops that terminates a two-sided loop.
	LoopThreshold = 3

	// HeaderAutoSubmitted is the standard auto-reply marker header.
	HeaderAutoSubmitted = "Auto-Submitted"
	// HeaderXAutoreply is the legacy auto-reply marker header.
	HeaderXAutoreply = "X-Autoreply"
	// HeaderPrecedence is the auto_reply precedence header.
	HeaderPrecedence = "Precedence"
)

// InboundClass is the classification of one inbound message.
type InboundClass string

const (
	ClassHuman     InboundClass = "human"
	ClassAutoReply InboundClass = "auto_reply"
	ClassUnknown   InboundClass = "unknown"
)

// ThreadState describes the auto-reply handling state of one mail thread.
type ThreadState string

const (
	ThreadOpen       ThreadState = "open"
	ThreadSuppressed ThreadState = "suppressed"
	ThreadTerminated ThreadState = "terminated"
)

// Message is one inbound mail message.
type Message struct {
	ID       string
	ThreadID string
	From     string
	To       string
	Subject  string
	Body     string
	Headers  map[string]string
}

// Decision is the handling result of one inbound message.
type Decision struct {
	MessageID  string
	ThreadID   string
	Class      InboundClass
	Delivered  bool
	Suppressed bool
	Terminated bool
	Reason     string
	AutoCount  int
	LoopCount  int
}

// AuditRecord is one observable suppression or termination event.
type AuditRecord struct {
	MessageID string
	ThreadID  string
	Action    string
	Reason    string
}

// ThreadSnapshot is the restorable state of one thread.
type ThreadSnapshot struct {
	ID        string
	State     ThreadState
	AutoCount int
	LoopCount int
	Senders   []string
}

// Snapshot is the restorable view of threads, decisions and audits.
type Snapshot struct {
	Threads   map[string]ThreadSnapshot
	Decisions map[string]Decision
	Audits    map[string][]AuditRecord
}

// Errors returned by the auto-reply guard.
var (
	ErrNotImplemented   = errors.New("messaging autoreply loop guard: not implemented")
	ErrUnknownThread    = errors.New("messaging autoreply loop guard: unknown thread")
	ErrThreadTerminated = errors.New("messaging autoreply loop guard: thread is terminated")
	ErrInvalidMessage   = errors.New("messaging autoreply loop guard: invalid message")
)

// MessagingAutoreplyLoopGuard owns classification, suppression and loop termination.
type MessagingAutoreplyLoopGuard struct{}

// NewMessagingAutoreplyLoopGuard creates an empty auto-reply guard.
func NewMessagingAutoreplyLoopGuard() *MessagingAutoreplyLoopGuard {
	return &MessagingAutoreplyLoopGuard{}
}

// Classify decides whether one message is an auto reply.
func (g *MessagingAutoreplyLoopGuard) Classify(msg Message) (InboundClass, error) {
	return "", ErrNotImplemented
}

// Ingest classifies and handles one inbound message.
func (g *MessagingAutoreplyLoopGuard) Ingest(msg Message) (Decision, error) {
	return Decision{}, ErrNotImplemented
}

// ThreadState reports the state of one thread.
func (g *MessagingAutoreplyLoopGuard) ThreadState(threadID string) (ThreadState, error) {
	return "", ErrNotImplemented
}

// ThreadCounts reports the auto-reply and loop counters of one thread.
func (g *MessagingAutoreplyLoopGuard) ThreadCounts(threadID string) (autoCount, loopCount int, err error) {
	return 0, 0, ErrNotImplemented
}

// IsSuppressed reports whether the thread currently suppresses auto replies.
func (g *MessagingAutoreplyLoopGuard) IsSuppressed(threadID string) (bool, error) {
	return false, ErrNotImplemented
}

// Terminate closes a thread to further inbound mail.
func (g *MessagingAutoreplyLoopGuard) Terminate(threadID, reason string) error {
	return ErrNotImplemented
}

// Audit returns the audit records of one thread in order.
func (g *MessagingAutoreplyLoopGuard) Audit(threadID string) ([]AuditRecord, error) {
	return nil, ErrNotImplemented
}

// Snapshot captures threads, decisions and audit records.
func (g *MessagingAutoreplyLoopGuard) Snapshot() Snapshot {
	return Snapshot{}
}

// Restore replaces the current state with a previously captured snapshot.
func (g *MessagingAutoreplyLoopGuard) Restore(snapshot Snapshot) error {
	return ErrNotImplemented
}
