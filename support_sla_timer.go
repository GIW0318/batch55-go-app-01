package task

import (
	"errors"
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

// WorkWindow is one recurring business-hours window in local wall time.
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
type SupportSlaTimer struct {
	ticketID string
	policy   SlaPolicy
}

// NewSupportSlaTimer returns an idle timer for the given ticket and policy.
func NewSupportSlaTimer(ticketID string, policy SlaPolicy) *SupportSlaTimer {
	return &SupportSlaTimer{ticketID: ticketID, policy: policy}
}

// Start begins SLA accounting at the given instant.
func (t *SupportSlaTimer) Start(at time.Time) error {
	return ErrNotImplemented
}

// Pause opens a pause interval at the given instant.
func (t *SupportSlaTimer) Pause(at time.Time, reason string) (PauseInterval, error) {
	return PauseInterval{}, ErrNotImplemented
}

// Resume closes the active pause, optionally as a forced resume.
func (t *SupportSlaTimer) Resume(at time.Time, forced bool) (PauseInterval, error) {
	return PauseInterval{}, ErrNotImplemented
}

// Elapsed returns the consumed business time up to now.
func (t *SupportSlaTimer) Elapsed(now time.Time) (time.Duration, error) {
	return 0, ErrNotImplemented
}

// Deadline returns the projected instant at which the target is consumed.
func (t *SupportSlaTimer) Deadline() (time.Time, error) {
	return time.Time{}, ErrNotImplemented
}

// TriggerEscalation raises the due-date escalation at most once.
func (t *SupportSlaTimer) TriggerEscalation(now time.Time) (EscalationRecord, error) {
	return EscalationRecord{}, ErrNotImplemented
}

// AcknowledgeEscalation marks the recorded escalation as acknowledged.
func (t *SupportSlaTimer) AcknowledgeEscalation(at time.Time) error {
	return ErrNotImplemented
}

// State reports the current lifecycle state.
func (t *SupportSlaTimer) State() SlaState {
	return SlaNotStarted
}

// PauseHistory returns the pause intervals recorded so far.
func (t *SupportSlaTimer) PauseHistory() []PauseInterval {
	return nil
}

// PauseQuotaUsed returns the business time already deducted by pauses.
func (t *SupportSlaTimer) PauseQuotaUsed() time.Duration {
	return 0
}

// TransferTo moves the ticket to another team while keeping its timer history.
func (t *SupportSlaTimer) TransferTo(team string, at time.Time) error {
	return ErrNotImplemented
}

// AssignedTeam returns the team currently owning the timer.
func (t *SupportSlaTimer) AssignedTeam() string {
	return ""
}

// Escalations returns the escalation records raised for the ticket.
func (t *SupportSlaTimer) Escalations() []EscalationRecord {
	return nil
}

// Snapshot serializes the timer so that it can be restored later.
func (t *SupportSlaTimer) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

// Restore replaces the timer state from a snapshot.
func (t *SupportSlaTimer) Restore(data []byte) error {
	return ErrNotImplemented
}
