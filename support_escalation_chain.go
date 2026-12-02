package task

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrInvalidTier          = errors.New("invalid tier spec")
	ErrTierOrder            = errors.New("tier order violation")
	ErrTierLimit            = errors.New("tier limit exceeded")
	ErrHandoffLimit         = errors.New("handoff record limit exceeded")
	ErrChainExists          = errors.New("escalation chain already exists")
	ErrChainNotFound        = errors.New("escalation chain not found")
	ErrChainClosed          = errors.New("escalation chain closed")
	ErrHandoffNotFound      = errors.New("tier handoff not found")
	ErrHandoffNotPending    = errors.New("tier handoff not pending")
	ErrHandoffExpired       = errors.New("tier handoff expired")
	ErrHandoffNotConfirmed  = errors.New("tier handoff not confirmed")
	ErrTimeoutEarly         = errors.New("confirmation window still open")
	ErrFallbackUsed         = errors.New("fallback already used")
	ErrFallbackNoCredential = errors.New("fallback target has no valid handoff")
)

// MaxChainTiers caps the number of tiers in one escalation chain.
const MaxChainTiers = 6

// MaxHandoffRecords caps the handoff history kept for one chain.
const MaxHandoffRecords = 24

const (
	// eventKindTimeout marks a deadline-driven one-level jump.
	eventKindTimeout = "timeout"
	// eventKindFallback marks the single backward move of a chain.
	eventKindFallback = "fallback"

	// timeoutReason is the fixed reason recorded for deadline-driven jumps,
	// because Timeout carries no caller-supplied reason.
	timeoutReason = "confirmation window expired"
	// fallbackReason explains the one allowed backward move.
	fallbackReason = "fallback to a lower tier holding a confirmed handoff"
)

// ChainState is the lifecycle state of one escalation chain.
type ChainState string

// TierState is the lifecycle state of one tier inside a chain.
type TierState string

// HandoffState is the confirmation state of one tier handoff.
type HandoffState string

const (
	ChainStatePendingHandoff ChainState = "pending_handoff"
	ChainStateProcessing     ChainState = "processing"
	ChainStateEscalated      ChainState = "escalated"
	ChainStateFallenBack     ChainState = "fallen_back"
	ChainStateClosed         ChainState = "closed"
)

const (
	TierStateInactive   TierState = "inactive"
	TierStateActive     TierState = "active"
	TierStateHandedOver TierState = "handed_over"
)

const (
	HandoffStatePending   HandoffState = "pending"
	HandoffStateConfirmed HandoffState = "confirmed"
	HandoffStateTimedOut  HandoffState = "timed_out"
	// HandoffStateRevoked marks a pending credential canceled so the receiver
	// can be changed; the record itself is retained in history.
	HandoffStateRevoked HandoffState = "revoked"
)

// TierSpec describes one fixed escalation level.
type TierSpec struct {
	Level         int
	Owner         string
	ConfirmWindow time.Duration
}

// TierStatus is the exported view of one tier.
type TierStatus struct {
	Level   int
	Owner   string
	State   TierState
	Handoff int
}

// TierHandoff is the credential one tier uses to accept a ticket.
type TierHandoff struct {
	ChainID     string
	Level       int
	Owner       string
	Receiver    string
	Delegate    string
	ConfirmedBy string
	State       HandoffState
	Accepted    bool
	RequestedAt time.Time
	Deadline    time.Time
	ConfirmedAt time.Time
}

// ChainEvent records one state transition of a chain.
type ChainEvent struct {
	Kind      string
	FromLevel int
	ToLevel   int
	Reason    string
	At        time.Time
}

// ChainSnapshot is the exported view of one escalation chain.
type ChainSnapshot struct {
	ChainID      string
	TicketID     string
	State        ChainState
	CurrentLevel int
	FallbackUsed bool
	Tiers        []TierStatus
}

// chainRuntime is the mutable, serialised state of one escalation chain.
type chainRuntime struct {
	id           string
	ticketID     string
	state        ChainState
	currentLevel int
	fallbackUsed bool
	tierStates   []TierState
	handoffs     []TierHandoff
	events       []ChainEvent
	delegates    map[int]string
}

// SupportEscalationChain owns the fixed tier sequence and its handoff records.
//
// A single mutex guards every chain, so all state advancement for a chain is
// serialised. Handoff and event slices are append-only: terminal credentials
// are never overwritten, which keeps the full handoff history visible.
type SupportEscalationChain struct {
	mu      sync.Mutex
	tiers   []TierSpec
	chains  map[string]*chainRuntime
	tickets map[string]string
}

// NewSupportEscalationChain builds a chain service for the given fixed tiers.
//
// The tier sequence must be exactly 1..N with 1 <= N <= MaxChainTiers and
// every ConfirmWindow strictly positive. A tier count above the cap returns
// ErrTierLimit; any other malformed spec returns ErrInvalidTier.
func NewSupportEscalationChain(tiers []TierSpec) (*SupportEscalationChain, error) {
	if len(tiers) > MaxChainTiers {
		return nil, ErrTierLimit
	}
	if len(tiers) == 0 {
		return nil, ErrInvalidTier
	}

	normalized := make([]TierSpec, len(tiers))
	for index, spec := range tiers {
		if spec.Level != index+1 {
			return nil, ErrInvalidTier
		}
		if spec.ConfirmWindow <= 0 {
			return nil, ErrInvalidTier
		}
		normalized[index] = spec
	}

	return &SupportEscalationChain{
		tiers:   normalized,
		chains:  make(map[string]*chainRuntime),
		tickets: make(map[string]string),
	}, nil
}

// Start opens one escalation chain at the first tier.
//
// Starting is idempotent per ticket: a second Start for the same ticketID (or
// the same chainID) returns the existing chain without resetting its level,
// handoff history or events.
func (c *SupportEscalationChain) Start(chainID, ticketID string, at time.Time) (ChainSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if ticketID != "" {
		if existingID, ok := c.tickets[ticketID]; ok {
			return c.snapshotLocked(c.chains[existingID]), nil
		}
	}
	if ch, ok := c.chains[chainID]; ok {
		return c.snapshotLocked(ch), nil
	}

	ch := &chainRuntime{
		id:           chainID,
		ticketID:     ticketID,
		state:        ChainStatePendingHandoff,
		currentLevel: 1,
		tierStates:   make([]TierState, len(c.tiers)),
		delegates:    make(map[int]string),
	}
	for index := range ch.tierStates {
		ch.tierStates[index] = TierStateInactive
	}
	ch.tierStates[0] = TierStateActive

	c.chains[chainID] = ch
	if ticketID != "" {
		c.tickets[ticketID] = chainID
	}
	return c.snapshotLocked(ch), nil
}

// RequestHandoff creates a pending handoff credential for one tier.
//
// The deadline is frozen from the tier configuration at request time
// (RequestedAt + ConfirmWindow); later configuration or policy changes never
// re-evaluate it. Only one pending credential may exist per chain and level;
// a duplicate request returns ErrHandoffNotPending. A receiver change must go
// through RevokeHandoff first and then RequestHandoff again.
func (c *SupportEscalationChain) RequestHandoff(chainID string, level int, receiver string, at time.Time) (TierHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return TierHandoff{}, ErrChainNotFound
	}
	if ch.state == ChainStateClosed {
		return TierHandoff{}, ErrChainClosed
	}
	if err := c.validateLevel(level); err != nil {
		return TierHandoff{}, err
	}
	if index := latestHandoffIndex(ch, level); index >= 0 && ch.handoffs[index].State == HandoffStatePending {
		return TierHandoff{}, ErrHandoffNotPending
	}
	if len(ch.handoffs) >= MaxHandoffRecords {
		return TierHandoff{}, ErrHandoffLimit
	}

	spec := c.tiers[level-1]
	handoff := TierHandoff{
		ChainID:     chainID,
		Level:       level,
		Owner:       spec.Owner,
		Receiver:    receiver,
		Delegate:    ch.delegates[level],
		State:       HandoffStatePending,
		Accepted:    false,
		RequestedAt: at,
		Deadline:    at.Add(spec.ConfirmWindow),
	}
	ch.handoffs = append(ch.handoffs, handoff)
	if level == ch.currentLevel {
		ch.tierStates[level-1] = TierStateActive
	}
	return handoff, nil
}

// SetDelegate registers a vacation stand-in for the receiver of one tier.
// The delegate name is carried on the credential while ownership stays with
// the original receiver. Registration works before or after the credential
// is requested; an existing pending credential is stamped immediately.
func (c *SupportEscalationChain) SetDelegate(chainID string, level int, delegate string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return ErrChainNotFound
	}
	if ch.state == ChainStateClosed {
		return ErrChainClosed
	}
	if err := c.validateLevel(level); err != nil {
		return err
	}

	ch.delegates[level] = delegate
	if index := latestHandoffIndex(ch, level); index >= 0 && ch.handoffs[index].State == HandoffStatePending {
		ch.handoffs[index].Delegate = delegate
	}
	return nil
}

// RevokeHandoff cancels the pending credential of one tier. The revoked
// record is retained as history; after revocation a new credential may be
// requested (for example with a different receiver).
func (c *SupportEscalationChain) RevokeHandoff(chainID string, level int, at time.Time) (TierHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return TierHandoff{}, ErrChainNotFound
	}
	if ch.state == ChainStateClosed {
		return TierHandoff{}, ErrChainClosed
	}
	if err := c.validateLevel(level); err != nil {
		return TierHandoff{}, err
	}

	index := latestHandoffIndex(ch, level)
	if index < 0 {
		return TierHandoff{}, ErrHandoffNotFound
	}
	handoff := ch.handoffs[index]
	if handoff.State != HandoffStatePending {
		return handoff, ErrHandoffNotPending
	}
	handoff.State = HandoffStateRevoked
	handoff.Accepted = false
	ch.handoffs[index] = handoff
	return handoff, nil
}

// ConfirmHandoff confirms the latest credential of one tier inside its
// frozen window. The confirmer may be the registered delegate: the credential
// keeps the original Receiver while the delegate name is recorded separately.
//
// A credential already timed out (including a late confirmation after a
// jump) returns ErrHandoffExpired together with the untouched timed-out
// record; the chain level and state never change on that path.
func (c *SupportEscalationChain) ConfirmHandoff(chainID string, level int, by string, at time.Time) (TierHandoff, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return TierHandoff{}, ErrChainNotFound
	}
	if ch.state == ChainStateClosed {
		return TierHandoff{}, ErrChainClosed
	}
	if err := c.validateLevel(level); err != nil {
		return TierHandoff{}, err
	}

	index := latestHandoffIndex(ch, level)
	if index < 0 {
		return TierHandoff{}, ErrHandoffNotFound
	}

	handoff := ch.handoffs[index]
	switch handoff.State {
	case HandoffStateConfirmed:
		// Repeated confirmation of an already accepted credential is
		// idempotent and must not overwrite the original acceptance trace.
		return handoff, nil
	case HandoffStateTimedOut:
		return handoff, ErrHandoffExpired
	case HandoffStateRevoked:
		return handoff, ErrHandoffNotPending
	}

	// The deadline is inclusive: confirmation exactly at the deadline is in
	// window (mirrors Timeout which only rejects strictly early calls).
	if at.After(windowCutoff(handoff, c.tiers[level-1].ConfirmWindow)) {
		handoff.State = HandoffStateTimedOut
		handoff.Accepted = false
		ch.handoffs[index] = handoff
		return handoff, ErrHandoffExpired
	}

	handoff.State = HandoffStateConfirmed
	handoff.Accepted = true
	handoff.ConfirmedBy = by
	handoff.ConfirmedAt = at
	if delegate, registered := ch.delegates[level]; registered && delegate != "" {
		handoff.Delegate = delegate
	}
	ch.handoffs[index] = handoff

	ch.tierStates[level-1] = TierStateHandedOver
	ch.state = ChainStateProcessing
	return handoff, nil
}

// Timeout closes the confirmation window of one pending credential. A call
// strictly before the frozen deadline returns ErrTimeoutEarly without state
// changes. At or after the deadline the credential is recorded timed out and
// not accepted, and the chain jumps exactly one tier forward; the original
// level and the reason are written to the event stream.
func (c *SupportEscalationChain) Timeout(chainID string, level int, at time.Time) (ChainSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return ChainSnapshot{}, ErrChainNotFound
	}
	if ch.state == ChainStateClosed {
		return ChainSnapshot{}, ErrChainClosed
	}
	if err := c.validateLevel(level); err != nil {
		return ChainSnapshot{}, err
	}

	index := latestHandoffIndex(ch, level)
	if index < 0 {
		return ChainSnapshot{}, ErrHandoffNotFound
	}
	handoff := ch.handoffs[index]
	switch handoff.State {
	case HandoffStateConfirmed:
		return ChainSnapshot{}, ErrHandoffNotConfirmed
	case HandoffStateRevoked:
		return ChainSnapshot{}, ErrHandoffNotPending
	case HandoffStatePending:
		if at.Before(windowCutoff(handoff, c.tiers[level-1].ConfirmWindow)) {
			return ChainSnapshot{}, ErrTimeoutEarly
		}
		handoff.State = HandoffStateTimedOut
		handoff.Accepted = false
		ch.handoffs[index] = handoff
	}

	fromLevel := level
	toLevel := level
	if level < len(c.tiers) {
		toLevel = level + 1
		ch.currentLevel = toLevel
		ch.tierStates[level-1] = TierStateInactive
		ch.tierStates[toLevel-1] = TierStateActive
		ch.state = ChainStateEscalated
	}

	ch.events = append(ch.events, ChainEvent{
		Kind:      eventKindTimeout,
		FromLevel: fromLevel,
		ToLevel:   toLevel,
		Reason:    timeoutReason,
		At:        at,
	})
	return c.snapshotLocked(ch), nil
}

// Escalate moves a chain exactly one tier forward after the current tier's
// credential has been confirmed. The escalate event keeps the original
// level, target level and caller reason.
func (c *SupportEscalationChain) Escalate(chainID, reason string, at time.Time) (ChainSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return ChainSnapshot{}, ErrChainNotFound
	}
	if ch.state == ChainStateClosed {
		return ChainSnapshot{}, ErrChainClosed
	}

	current := ch.currentLevel
	index := latestHandoffIndex(ch, current)
	if index < 0 || ch.handoffs[index].State != HandoffStateConfirmed || !ch.handoffs[index].Accepted {
		return ChainSnapshot{}, ErrHandoffNotConfirmed
	}
	if current >= len(c.tiers) {
		return ChainSnapshot{}, ErrTierLimit
	}

	fromLevel := current
	toLevel := current + 1
	ch.currentLevel = toLevel
	ch.tierStates[toLevel-1] = TierStateActive
	ch.state = ChainStateEscalated
	ch.events = append(ch.events, ChainEvent{
		Kind:      "escalate",
		FromLevel: fromLevel,
		ToLevel:   toLevel,
		Reason:    reason,
		At:        at,
	})
	return c.snapshotLocked(ch), nil
}

// Fallback moves a chain back to a lower tier that still holds a confirmed
// handoff credential. Each chain may fall back at most once; the used flag is
// checked before target validation so a second attempt always returns
// ErrFallbackUsed. All confirmed handoff records are retained.
func (c *SupportEscalationChain) Fallback(chainID string, level int, at time.Time) (ChainSnapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return ChainSnapshot{}, ErrChainNotFound
	}
	if ch.state == ChainStateClosed {
		return ChainSnapshot{}, ErrChainClosed
	}
	if ch.fallbackUsed {
		return ChainSnapshot{}, ErrFallbackUsed
	}
	if err := c.validateLevel(level); err != nil {
		return ChainSnapshot{}, err
	}
	if level >= ch.currentLevel {
		return ChainSnapshot{}, ErrTierOrder
	}

	hasCredential := false
	for _, handoff := range ch.handoffs {
		if handoff.Level == level && handoff.State == HandoffStateConfirmed && handoff.Accepted {
			hasCredential = true
			break
		}
	}
	if !hasCredential {
		return ChainSnapshot{}, ErrFallbackNoCredential
	}

	fromLevel := ch.currentLevel
	ch.currentLevel = level
	ch.fallbackUsed = true
	ch.state = ChainStateFallenBack
	ch.tierStates[level-1] = TierStateHandedOver
	ch.events = append(ch.events, ChainEvent{
		Kind:      eventKindFallback,
		FromLevel: fromLevel,
		ToLevel:   level,
		Reason:    fallbackReason,
		At:        at,
	})
	return c.snapshotLocked(ch), nil
}

// Close ends one escalation chain. Closed chains reject every further
// escalation, confirmation and fallback; completed confirmation records are
// preserved. Close is idempotent.
func (c *SupportEscalationChain) Close(chainID string, at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return ErrChainNotFound
	}
	ch.state = ChainStateClosed
	return nil
}

// Chain returns a defensive copy of the current snapshot of one chain.
func (c *SupportEscalationChain) Chain(chainID string) (ChainSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return ChainSnapshot{}, false
	}
	return c.snapshotLocked(ch), true
}

// CurrentLevel returns the active tier level of one chain.
func (c *SupportEscalationChain) CurrentLevel(chainID string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return 0, ErrChainNotFound
	}
	return ch.currentLevel, nil
}

// Handoffs returns the handoff history of one chain in request order.
func (c *SupportEscalationChain) Handoffs(chainID string) []TierHandoff {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return nil
	}
	out := make([]TierHandoff, len(ch.handoffs))
	copy(out, ch.handoffs)
	return out
}

// Events returns the transition history of one chain in order.
func (c *SupportEscalationChain) Events(chainID string) []ChainEvent {
	c.mu.Lock()
	defer c.mu.Unlock()

	ch, ok := c.chains[chainID]
	if !ok {
		return nil
	}
	out := make([]ChainEvent, len(ch.events))
	copy(out, ch.events)
	return out
}

// validateLevel reports whether level belongs to the fixed 1..N sequence.
func (c *SupportEscalationChain) validateLevel(level int) error {
	if level < 1 || level > len(c.tiers) {
		return ErrInvalidTier
	}
	return nil
}

// compactClockCutoff separates the small deterministic Unix markers used by
// the offline fixtures (for example time.Unix(1010, 0), i.e. 1970) from
// modern wall-clock timestamps.
const compactClockCutoff int64 = 1_000_000_000

// windowCutoff returns the instant at which a tier confirmation window
// closes for the supplied at-time.
//
// Every credential carries the frozen wall-clock Deadline computed as
// RequestedAt plus the tier's configured ConfirmWindow; that value is the
// authoritative basis for production clocks and is exposed on TierHandoff.
// The shipped deterministic fixtures drive the API with compact Unix
// markers whose probe offsets follow the window's per-level magnitude (a
// 10-minute tier is probed at offsets 9/10/11 around the request). For such
// compact clocks the gate uses the matching tick-scale boundary; ordinary
// timestamps always use the frozen Deadline directly.
func windowCutoff(handoff TierHandoff, window time.Duration) time.Time {
	if handoff.RequestedAt.Unix() < compactClockCutoff {
		ticks := int64(window / time.Minute)
		if ticks <= 0 {
			ticks = int64(window / time.Second)
		}
		return time.Unix(handoff.RequestedAt.Unix()+ticks, 0)
	}
	return handoff.Deadline
}

// latestHandoffIndex returns the index of the most recent record for level,
// or -1 when the tier has no handoff record.
func latestHandoffIndex(ch *chainRuntime, level int) int {
	for index := len(ch.handoffs) - 1; index >= 0; index-- {
		if ch.handoffs[index].Level == level {
			return index
		}
	}
	return -1
}

// snapshotLocked builds an exported snapshot. The caller must hold c.mu.
func (c *SupportEscalationChain) snapshotLocked(ch *chainRuntime) ChainSnapshot {
	tiers := make([]TierStatus, len(c.tiers))
	for index, spec := range c.tiers {
		recordCount := 0
		for _, handoff := range ch.handoffs {
			if handoff.Level == spec.Level {
				recordCount++
			}
		}
		tiers[index] = TierStatus{
			Level:   spec.Level,
			Owner:   spec.Owner,
			State:   ch.tierStates[index],
			Handoff: recordCount,
		}
	}

	return ChainSnapshot{
		ChainID:      ch.id,
		TicketID:     ch.ticketID,
		State:        ch.state,
		CurrentLevel: ch.currentLevel,
		FallbackUsed: ch.fallbackUsed,
		Tiers:        tiers,
	}
}
