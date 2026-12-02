// Package task contains the auto-reply loop guard contract.
package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

const (
	// LoopThreshold is the number of auto-reply hops that terminates a two-sided loop.
	LoopThreshold = 3

	// HeaderAutoSubmitted is the standard auto-reply marker header.
	HeaderAutoSubmitted = "Auto-Submitted"
	// HeaderXAutoreply is the legacy auto-reply marker header.
	HeaderXAutoreply = "X-Autoreply"
	// HeaderPrecedence is the auto_reply precedence header.
	HeaderPrecedence = "Precedence"

	reasonQuotaExhausted = "每线程一条额度已用完"
	reasonLoopThreshold  = "双方自动回复循环达到阈值三"
	actionSuppress       = "suppress"
	actionTerminate      = "terminate"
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

type guardThread struct {
	state     ThreadState
	autoCount int
	loopCount int
	senders   map[string]struct{}
}

// MessagingAutoreplyLoopGuard owns classification, suppression and loop termination.
type MessagingAutoreplyLoopGuard struct {
	mu        sync.Mutex
	threads   map[string]*guardThread
	decisions map[string]Decision
	audits    map[string][]AuditRecord
}

// NewMessagingAutoreplyLoopGuard creates an empty auto-reply guard.
func NewMessagingAutoreplyLoopGuard() *MessagingAutoreplyLoopGuard {
	return &MessagingAutoreplyLoopGuard{
		threads:   make(map[string]*guardThread),
		decisions: make(map[string]Decision),
		audits:    make(map[string][]AuditRecord),
	}
}

// Classify decides whether one message is an auto reply.
func (g *MessagingAutoreplyLoopGuard) Classify(msg Message) (InboundClass, error) {
	for name, value := range msg.Headers {
		switch strings.ToLower(strings.TrimSpace(name)) {
		case strings.ToLower(HeaderAutoSubmitted):
			switch strings.ToLower(strings.TrimSpace(value)) {
			case "auto-replied", "auto-generated":
				return ClassAutoReply, nil
			}
		case strings.ToLower(HeaderXAutoreply):
			if strings.EqualFold(strings.TrimSpace(value), "yes") {
				return ClassAutoReply, nil
			}
		case strings.ToLower(HeaderPrecedence):
			if strings.EqualFold(strings.TrimSpace(value), "auto_reply") {
				return ClassAutoReply, nil
			}
		}
	}
	return ClassHuman, nil
}

// Ingest classifies and handles one inbound message.
func (g *MessagingAutoreplyLoopGuard) Ingest(msg Message) (Decision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	if msg.ID != "" {
		if decision, ok := g.decisions[msg.ID]; ok {
			return decision, nil
		}
	}
	if strings.TrimSpace(msg.ThreadID) == "" {
		return Decision{}, ErrInvalidMessage
	}

	class, err := g.Classify(msg)
	if err != nil {
		return Decision{}, err
	}

	thread, exists := g.threads[msg.ThreadID]
	if exists && thread.state == ThreadTerminated {
		return Decision{}, ErrThreadTerminated
	}
	if !exists {
		thread = &guardThread{
			state:   ThreadOpen,
			senders: make(map[string]struct{}),
		}
		g.threads[msg.ThreadID] = thread
	}

	decision := Decision{
		MessageID: msg.ID,
		ThreadID:  msg.ThreadID,
		Class:     class,
	}
	if class == ClassAutoReply {
		thread.autoCount++
		thread.loopCount++
		thread.senders[normalizeSender(msg.From)] = struct{}{}

		if thread.autoCount == 1 {
			decision.Delivered = true
			thread.state = ThreadOpen
		} else {
			decision.Suppressed = true
			decision.Reason = reasonQuotaExhausted
			thread.state = ThreadSuppressed
			g.appendAudit(msg.ThreadID, AuditRecord{
				MessageID: msg.ID,
				ThreadID:  msg.ThreadID,
				Action:    actionSuppress,
				Reason:    reasonQuotaExhausted,
			})

			if thread.loopCount >= LoopThreshold && len(thread.senders) >= 2 {
				thread.state = ThreadTerminated
				decision.Terminated = true
				g.appendAudit(msg.ThreadID, AuditRecord{
					MessageID: msg.ID,
					ThreadID:  msg.ThreadID,
					Action:    actionTerminate,
					Reason:    reasonLoopThreshold,
				})
			}
		}
	} else {
		decision.Delivered = true
	}

	decision.AutoCount = thread.autoCount
	decision.LoopCount = thread.loopCount
	if msg.ID != "" {
		g.decisions[msg.ID] = decision
	}
	return decision, nil
}

// ThreadState reports the state of one thread.
func (g *MessagingAutoreplyLoopGuard) ThreadState(threadID string) (ThreadState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	thread, ok := g.threads[threadID]
	if !ok {
		return "", ErrUnknownThread
	}
	return thread.state, nil
}

// ThreadCounts reports the auto-reply and loop counters of one thread.
func (g *MessagingAutoreplyLoopGuard) ThreadCounts(threadID string) (autoCount, loopCount int, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	thread, ok := g.threads[threadID]
	if !ok {
		return 0, 0, ErrUnknownThread
	}
	return thread.autoCount, thread.loopCount, nil
}

// IsSuppressed reports whether the thread currently suppresses auto replies.
func (g *MessagingAutoreplyLoopGuard) IsSuppressed(threadID string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	thread, ok := g.threads[threadID]
	if !ok {
		return false, ErrUnknownThread
	}
	return thread.state == ThreadSuppressed, nil
}

// Terminate closes a thread to further inbound mail.
func (g *MessagingAutoreplyLoopGuard) Terminate(threadID, reason string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	thread, ok := g.threads[threadID]
	if !ok {
		return ErrUnknownThread
	}
	if thread.state == ThreadTerminated {
		return nil
	}
	thread.state = ThreadTerminated
	g.appendAudit(threadID, AuditRecord{
		ThreadID: threadID,
		Action:   actionTerminate,
		Reason:   reason,
	})
	return nil
}

// Audit returns the audit records of one thread in order.
func (g *MessagingAutoreplyLoopGuard) Audit(threadID string) ([]AuditRecord, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	if _, ok := g.threads[threadID]; !ok {
		return nil, ErrUnknownThread
	}
	records := g.audits[threadID]
	result := make([]AuditRecord, len(records))
	copy(result, records)
	return result, nil
}

// Snapshot captures threads, decisions and audit records.
func (g *MessagingAutoreplyLoopGuard) Snapshot() Snapshot {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ensureInitialized()

	snapshot := Snapshot{
		Threads:   make(map[string]ThreadSnapshot, len(g.threads)),
		Decisions: make(map[string]Decision, len(g.decisions)),
		Audits:    make(map[string][]AuditRecord, len(g.audits)),
	}
	for id, thread := range g.threads {
		senders := make([]string, 0, len(thread.senders))
		for sender := range thread.senders {
			senders = append(senders, sender)
		}
		sort.Strings(senders)
		snapshot.Threads[id] = ThreadSnapshot{
			ID:        id,
			State:     thread.state,
			AutoCount: thread.autoCount,
			LoopCount: thread.loopCount,
			Senders:   senders,
		}
	}
	for id, decision := range g.decisions {
		snapshot.Decisions[id] = decision
	}
	for id, records := range g.audits {
		copied := make([]AuditRecord, len(records))
		copy(copied, records)
		snapshot.Audits[id] = copied
	}
	return snapshot
}

// Restore replaces the current state with a previously captured snapshot.
func (g *MessagingAutoreplyLoopGuard) Restore(snapshot Snapshot) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	threads := make(map[string]*guardThread, len(snapshot.Threads))
	for id, saved := range snapshot.Threads {
		state := saved.State
		if state == "" {
			state = ThreadOpen
		}
		senders := make(map[string]struct{}, len(saved.Senders))
		for _, sender := range saved.Senders {
			senders[normalizeSender(sender)] = struct{}{}
		}
		threads[id] = &guardThread{
			state:     state,
			autoCount: saved.AutoCount,
			loopCount: saved.LoopCount,
			senders:   senders,
		}
	}

	decisions := make(map[string]Decision, len(snapshot.Decisions))
	for id, decision := range snapshot.Decisions {
		decisions[id] = decision
	}

	audits := make(map[string][]AuditRecord, len(snapshot.Audits))
	for id, records := range snapshot.Audits {
		copied := make([]AuditRecord, len(records))
		copy(copied, records)
		audits[id] = copied
	}

	g.threads = threads
	g.decisions = decisions
	g.audits = audits
	return nil
}

func (g *MessagingAutoreplyLoopGuard) ensureInitialized() {
	if g.threads == nil {
		g.threads = make(map[string]*guardThread)
	}
	if g.decisions == nil {
		g.decisions = make(map[string]Decision)
	}
	if g.audits == nil {
		g.audits = make(map[string][]AuditRecord)
	}
}

func (g *MessagingAutoreplyLoopGuard) appendAudit(threadID string, record AuditRecord) {
	g.audits[threadID] = append(g.audits[threadID], record)
}

func normalizeSender(sender string) string {
	return strings.ToLower(strings.TrimSpace(sender))
}
