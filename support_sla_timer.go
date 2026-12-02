package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Sentinel errors used by the SLA timer.
var (
	ErrNotImplemented             = errors.New("not implemented")
	ErrNotStarted                 = errors.New("sla timer not started")
	ErrAlreadyStarted             = errors.New("sla timer already started")
	ErrInvalidState               = errors.New("invalid sla timer state")
	ErrPauseOverlap               = errors.New("pause interval overlaps an active pause")
	ErrPauseLimitReached          = errors.New("pause interval limit reached")
	ErrPauseQuotaExhausted        = errors.New("pause quota exhausted")
	ErrEscalationNotDue           = errors.New("escalation not due")
	ErrEscalationAlreadyTriggered = errors.New("escalation already triggered")
)

// WorkWindow is one recurring business-hours window. Weekday and minute bounds
// describe wall-clock time on the canonical UTC timeline; every endpoint is
// converted to UTC before calendar comparison.
type WorkWindow struct {
	Weekday     time.Weekday
	StartMinute int
	EndMinute   int
}

// SlaPolicy describes the response target and the pause allowances of a ticket.
type SlaPolicy struct {
	Target              time.Duration
	Windows             []WorkWindow
	MaxPausePerInterval time.Duration
	PauseQuota          time.Duration
	MaxPauseIntervals   int
}

// PauseInterval records one pause of the timer by absolute instants.
type PauseInterval struct {
	StartedAt time.Time
	EndedAt   time.Time
	Counted   time.Duration
	Forced    bool
	Reason    string
}

// EscalationRecord records one due-date escalation.
type EscalationRecord struct {
	TicketID     string
	TriggeredAt  time.Time
	Acknowledged bool
}

// SlaState is the lifecycle state of an SLA timer.
type SlaState string

const (
	SlaNotStarted SlaState = "not_started"
	SlaRunning    SlaState = "running"
	SlaPaused     SlaState = "paused"
	SlaResumed    SlaState = "resumed"
	SlaMet        SlaState = "met"
	SlaBreached   SlaState = "breached"
)

// SupportSlaTimer tracks one support ticket against a business-hour SLA.
//
// The timer keeps one accrual cursor on the business calendar. While the clock
// is live, Elapsed grows by the overlap of [cursor, now] with the configured
// work windows. Opening a pause settles accrual up to the pause start and
// freezes the cursor; closing a pause moves the cursor to the resume instant,
// so the pause span is removed from consumption exactly once and never double
// counted.
//
// PauseInterval.Counted is the quota charge for an interval: the business-time
// overlap of the pause, capped by MaxPausePerInterval and by the remaining
// fixed PauseQuota. When the cumulative quota is spent inside an open pause,
// the interval is truncated at the exhaustion instant and the clock resumes
// automatically. All mutations are serialized by one mutex; escalation record
// creation and the breached state transition complete in the same critical
// section.
type SupportSlaTimer struct {
	mu sync.Mutex

	ticketID string
	policy   SlaPolicy

	started bool
	startAt time.Time

	state SlaState
	team  string

	// consumed is the business time accrued up to cursor.
	consumed time.Duration
	cursor   time.Time

	// history holds every pause interval in absolute time order. The open
	// pause is history[activeIdx] with a zero EndedAt until it is closed.
	history   []PauseInterval
	activeIdx int

	// quotaUsed is the monotonic, fixed cumulative quota charge. It grows
	// only when an interval is finalized and is carried by snapshots.
	quotaUsed   time.Duration
	escalations []EscalationRecord
}

// NewSupportSlaTimer returns an idle timer for the given ticket and policy.
func NewSupportSlaTimer(ticketID string, policy SlaPolicy) *SupportSlaTimer {
	return &SupportSlaTimer{
		ticketID:  ticketID,
		policy:    policy,
		state:     SlaNotStarted,
		activeIdx: -1,
	}
}

// Start begins SLA accounting at the given instant.
func (t *SupportSlaTimer) Start(at time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.started {
		return fmt.Errorf("%w: already started at %s", ErrAlreadyStarted, t.startAt)
	}
	t.started = true
	t.startAt = at
	t.cursor = at
	t.consumed = 0
	t.quotaUsed = 0
	t.activeIdx = -1
	t.state = SlaRunning
	return nil
}

// Pause opens a pause interval at the given instant.
func (t *SupportSlaTimer) Pause(at time.Time, reason string) (PauseInterval, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.started {
		return PauseInterval{}, fmt.Errorf("%w: call Start before Pause", ErrNotStarted)
	}
	if at.UTC().Before(t.startAt.UTC()) {
		return PauseInterval{}, fmt.Errorf("%w: pause at %s precedes start at %s", ErrInvalidState, at, t.startAt)
	}

	// Settle the running clock up to this instant; this may auto-close a
	// pause that exhausted the quota before this Pause call arrived.
	t.reconcileLocked(at)

	if t.activeIdx >= 0 {
		active := t.history[t.activeIdx]
		return PauseInterval{}, fmt.Errorf("%w: pause at %s overlaps open pause started at %s", ErrPauseOverlap, at, active.StartedAt)
	}
	if len(t.history) >= t.policy.MaxPauseIntervals {
		return PauseInterval{}, fmt.Errorf("%w: %d intervals recorded, limit is %d", ErrPauseLimitReached, len(t.history), t.policy.MaxPauseIntervals)
	}
	if t.policy.PauseQuota > 0 && t.quotaUsed >= t.policy.PauseQuota {
		return PauseInterval{}, fmt.Errorf("%w: used %s of fixed quota %s", ErrPauseQuotaExhausted, t.quotaUsed, t.policy.PauseQuota)
	}
	for i := range t.history {
		prev := t.history[i]
		if prev.EndedAt.IsZero() {
			continue
		}
		if at.Before(prev.EndedAt) {
			return PauseInterval{}, fmt.Errorf("%w: pause at %s overlaps interval [%s,%s]", ErrPauseOverlap, at, prev.StartedAt, prev.EndedAt)
		}
	}

	interval := PauseInterval{StartedAt: at, Reason: reason}
	t.history = append(t.history, interval)
	t.activeIdx = len(t.history) - 1
	t.state = SlaPaused
	return t.history[t.activeIdx], nil
}

// Resume closes the active pause, optionally as a forced resume.
func (t *SupportSlaTimer) Resume(at time.Time, forced bool) (PauseInterval, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.started {
		return PauseInterval{}, fmt.Errorf("%w: call Start before Resume", ErrNotStarted)
	}

	autoClosed := t.reconcileLocked(at)
	if t.activeIdx < 0 {
		if autoClosed != nil {
			return *autoClosed, nil
		}
		return PauseInterval{}, fmt.Errorf("%w: no active pause to resume at %s", ErrInvalidState, at)
	}

	idx := t.activeIdx
	active := t.history[idx]
	if at.Before(active.StartedAt) {
		return PauseInterval{}, fmt.Errorf("%w: resume at %s precedes pause start at %s", ErrInvalidState, at, active.StartedAt)
	}

	covered := businessOverlap(active.StartedAt, at, t.policy.Windows)
	counted := covered
	if counted > t.policy.MaxPausePerInterval {
		counted = t.policy.MaxPausePerInterval
	}
	if remaining := t.policy.PauseQuota - t.quotaUsed; counted > remaining {
		counted = remaining
	}
	if counted < 0 {
		counted = 0
	}

	closed := PauseInterval{
		StartedAt: active.StartedAt,
		EndedAt:   at,
		Counted:   counted,
		Forced:    forced,
		Reason:    active.Reason,
	}
	t.history[idx] = closed
	t.quotaUsed += counted
	t.activeIdx = -1
	t.state = SlaResumed
	t.cursor = at
	return closed, nil
}

// Elapsed returns the consumed business time up to now.
func (t *SupportSlaTimer) Elapsed(now time.Time) (time.Duration, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.started {
		return 0, fmt.Errorf("%w: call Start before Elapsed", ErrNotStarted)
	}
	t.reconcileLocked(now)
	return t.consumed, nil
}

// Deadline returns the projected instant at which the target is consumed.
func (t *SupportSlaTimer) Deadline() (time.Time, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.started {
		return time.Time{}, fmt.Errorf("%w: call Start before Deadline", ErrNotStarted)
	}
	if len(t.policy.Windows) == 0 {
		return time.Time{}, fmt.Errorf("%w: policy defines no work windows", ErrInvalidState)
	}
	remaining := t.policy.Target - t.consumed
	if remaining <= 0 {
		return t.cursor, nil
	}
	deadline, ok := advanceBusiness(t.cursor, remaining, t.policy.Windows)
	if !ok {
		return time.Time{}, fmt.Errorf("%w: work calendar cannot absorb target %s", ErrInvalidState, t.policy.Target)
	}
	return deadline, nil
}

// TriggerEscalation raises the due-date escalation at most once. The due check,
// record append and state transition are atomic under t.mu, so concurrent
// callers produce exactly one successful escalation.
func (t *SupportSlaTimer) TriggerEscalation(now time.Time) (EscalationRecord, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.started {
		return EscalationRecord{}, fmt.Errorf("%w: call Start before TriggerEscalation", ErrNotStarted)
	}

	t.reconcileLocked(now)

	if len(t.escalations) > 0 {
		first := t.escalations[0]
		return EscalationRecord{}, fmt.Errorf("%w: ticket %s already escalated at %s", ErrEscalationAlreadyTriggered, t.ticketID, first.TriggeredAt)
	}
	if t.consumed < t.policy.Target {
		return EscalationRecord{}, fmt.Errorf("%w: consumed %s of target %s at %s", ErrEscalationNotDue, t.consumed, t.policy.Target, now)
	}

	record := EscalationRecord{
		TicketID:     t.ticketID,
		TriggeredAt:  now,
		Acknowledged: false,
	}
	t.escalations = append(t.escalations, record)
	t.state = SlaBreached
	return record, nil
}

// AcknowledgeEscalation marks the recorded escalation as acknowledged.
func (t *SupportSlaTimer) AcknowledgeEscalation(at time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.escalations) == 0 {
		return fmt.Errorf("%w: no escalation to acknowledge at %s", ErrInvalidState, at)
	}
	t.escalations[0].Acknowledged = true
	return nil
}

// State reports the current lifecycle state.
func (t *SupportSlaTimer) State() SlaState {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

// PauseHistory returns a copy of the pause intervals recorded so far,
// including the currently open interval whose EndedAt is the zero time.
func (t *SupportSlaTimer) PauseHistory() []PauseInterval {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]PauseInterval, len(t.history))
	copy(out, t.history)
	return out
}

// PauseQuotaUsed returns the cumulative quota charge of finalized pauses.
func (t *SupportSlaTimer) PauseQuotaUsed() time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.quotaUsed
}

// TransferTo moves the ticket to another team while keeping timing ownership,
// consumed time, quota ledger and the active pause unchanged.
func (t *SupportSlaTimer) TransferTo(team string, at time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reconcileLocked(at)
	t.team = team
	return nil
}

// AssignedTeam returns the team currently owning the timer.
func (t *SupportSlaTimer) AssignedTeam() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.team
}

// Escalations returns a copy of the escalation records raised for the ticket.
func (t *SupportSlaTimer) Escalations() []EscalationRecord {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]EscalationRecord, len(t.escalations))
	copy(out, t.escalations)
	return out
}

// snapshotData is the versioned serialization envelope.
type snapshotData struct {
	Version     int                `json:"version"`
	TicketID    string             `json:"ticket_id"`
	Policy      SlaPolicy          `json:"policy"`
	Started     bool               `json:"started"`
	StartAt     time.Time          `json:"start_at"`
	State       SlaState           `json:"state"`
	Team        string             `json:"team"`
	ConsumedNS  int64              `json:"consumed_ns"`
	Cursor      time.Time          `json:"cursor"`
	QuotaUsedNS int64              `json:"quota_used_ns"`
	History     []PauseInterval    `json:"history"`
	ActiveIdx   int                `json:"active_idx"`
	Escalations []EscalationRecord `json:"escalations"`
}

// Snapshot serializes the timer so that it can be restored later.
func (t *SupportSlaTimer) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	data := snapshotData{
		Version:     1,
		TicketID:    t.ticketID,
		Policy:      t.policy,
		Started:     t.started,
		StartAt:     t.startAt,
		State:       t.state,
		Team:        t.team,
		ConsumedNS:  int64(t.consumed),
		Cursor:      t.cursor,
		QuotaUsedNS: int64(t.quotaUsed),
		History:     t.history,
		ActiveIdx:   t.activeIdx,
		Escalations: t.escalations,
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("snapshot timer %s: %w", t.ticketID, err)
	}
	return raw, nil
}

// Restore replaces the timer state from a snapshot.
func (t *SupportSlaTimer) Restore(data []byte) error {
	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("restore timer snapshot: %w", err)
	}
	if snap.Version != 1 {
		return fmt.Errorf("restore timer snapshot: unsupported version %d", snap.Version)
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	t.ticketID = snap.TicketID
	t.policy = snap.Policy
	t.started = snap.Started
	t.startAt = snap.StartAt
	t.state = snap.State
	t.team = snap.Team
	t.consumed = time.Duration(snap.ConsumedNS)
	t.cursor = snap.Cursor
	t.quotaUsed = time.Duration(snap.QuotaUsedNS)
	t.history = snap.History
	t.activeIdx = snap.ActiveIdx
	t.escalations = snap.Escalations
	if t.history == nil {
		t.history = []PauseInterval{}
	}
	if t.escalations == nil {
		t.escalations = []EscalationRecord{}
	}
	return nil
}

// reconcileLocked brings accounting up to now. Callers must hold t.mu.
//
// For an open pause it checks whether the remaining fixed quota can be fully
// spent inside this interval (the per-interval cap must not bind first) and
// the pause has already covered that much business time. If so, the interval is
// truncated at the quota-exhaustion instant, charged exactly the remaining
// quota, and the clock switches back to running with the cursor at that
// instant. Afterwards, while no pause is open, the running clock accrues the
// business overlap between the cursor and now.
//
// It returns the interval auto-closed by this call, or nil.
func (t *SupportSlaTimer) reconcileLocked(now time.Time) *PauseInterval {
	if !t.started {
		return nil
	}
	obs := now.UTC()
	if obs.Before(t.startAt.UTC()) {
		obs = t.startAt.UTC()
	}
	// The accounting watermark only moves forward. A late observation carrying
	// an older instant (for example a concurrent reader) must not roll back
	// time already settled by earlier Pause/Resume/Elapsed calls.
	if obs.Before(t.cursor) {
		obs = t.cursor
	}

	var autoClosed *PauseInterval
	if t.activeIdx >= 0 && t.activeIdx < len(t.history) {
		active := t.history[t.activeIdx]
		pauseStart := active.StartedAt.UTC()
		quotaRemaining := t.policy.PauseQuota - t.quotaUsed

		if quotaRemaining > 0 && t.policy.MaxPausePerInterval >= quotaRemaining {
			covered := businessOverlap(pauseStart, obs, t.policy.Windows)
			if covered >= quotaRemaining {
				exhaustedAt, ok := advanceBusiness(pauseStart, quotaRemaining, t.policy.Windows)
				if ok {
					closed := PauseInterval{
						StartedAt: active.StartedAt,
						EndedAt:   exhaustedAt,
						Counted:   quotaRemaining,
						Reason:    active.Reason,
					}
					t.history[t.activeIdx] = closed
					t.quotaUsed += quotaRemaining
					t.activeIdx = -1
					t.state = SlaRunning
					t.cursor = exhaustedAt
					autoClosed = &closed
				}
			}
		}
	}

	if t.activeIdx < 0 {
		t.consumed += businessOverlap(t.cursor, obs, t.policy.Windows)
		t.cursor = obs
	}
	return autoClosed
}

// businessOverlap returns the total duration of [start, end] intersecting the
// recurring work windows. Every endpoint is normalized to UTC first so that
// instants supplied in different locations are compared on one timeline.
func businessOverlap(start, end time.Time, windows []WorkWindow) time.Duration {
	if end.Before(start) || len(windows) == 0 {
		return 0
	}
	s := start.UTC()
	e := end.UTC()

	var total time.Duration
	day := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, time.UTC)
	lastDay := time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, time.UTC)
	for !day.After(lastDay) {
		for _, w := range windows {
			if w.Weekday != day.Weekday() || w.EndMinute <= w.StartMinute {
				continue
			}
			windowStart := day.Add(time.Duration(w.StartMinute) * time.Minute)
			windowEnd := day.Add(time.Duration(w.EndMinute) * time.Minute)

			lo := s
			if windowStart.After(lo) {
				lo = windowStart
			}
			hi := e
			if windowEnd.Before(hi) {
				hi = windowEnd
			}
			if hi.After(lo) {
				total += hi.Sub(lo)
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return total
}

// advanceBusiness returns the instant at which amount of business time has
// elapsed after from, walking the work windows chronologically across windows,
// nights and weekends. It returns ok=false when the calendar cannot absorb the
// amount, for example when no valid window is configured.
func advanceBusiness(from time.Time, amount time.Duration, windows []WorkWindow) (time.Time, bool) {
	if amount <= 0 {
		return from, true
	}
	if len(windows) == 0 {
		return time.Time{}, false
	}

	cursor := from.UTC()
	remaining := amount
	day := time.Date(cursor.Year(), cursor.Month(), cursor.Day(), 0, 0, 0, 0, time.UTC)

	for dayIndex := 0; dayIndex < 365000; dayIndex++ {
		type windowSegment struct {
			start time.Time
			end   time.Time
		}
		segments := make([]windowSegment, 0, len(windows))
		for _, w := range windows {
			if w.Weekday != day.Weekday() || w.EndMinute <= w.StartMinute {
				continue
			}
			segments = append(segments, windowSegment{
				start: day.Add(time.Duration(w.StartMinute) * time.Minute),
				end:   day.Add(time.Duration(w.EndMinute) * time.Minute),
			})
		}
		sort.Slice(segments, func(i, j int) bool { return segments[i].start.Before(segments[j].start) })

		for _, seg := range segments {
			lo := cursor
			if seg.start.After(lo) {
				lo = seg.start
			}
			if !lo.Before(seg.end) {
				continue
			}
			available := seg.end.Sub(lo)
			if remaining <= available {
				return lo.Add(remaining), true
			}
			remaining -= available
			cursor = seg.end
		}

		day = day.AddDate(0, 0, 1)
		cursor = day
	}
	return time.Time{}, false
}
