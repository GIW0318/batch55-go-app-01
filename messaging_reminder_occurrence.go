package task

import (
	"errors"
	"time"
)

var (
	ErrNotImplemented       = errors.New("messaging_reminder_occurrence: not implemented")
	ErrInvalidArgument      = errors.New("messaging_reminder_occurrence: invalid argument")
	ErrReminderExists       = errors.New("messaging_reminder_occurrence: reminder already exists")
	ErrReminderNotFound     = errors.New("messaging_reminder_occurrence: reminder not found")
	ErrOccurrenceNotFound   = errors.New("messaging_reminder_occurrence: occurrence not found")
	ErrInvalidSchedule      = errors.New("messaging_reminder_occurrence: schedule must be non-empty, strictly increasing and without duplicates")
	ErrInvalidTransition    = errors.New("messaging_reminder_occurrence: invalid status transition")
	ErrOccurrenceNotPending = errors.New("messaging_reminder_occurrence: occurrence is not pending")
	ErrNotTriggered         = errors.New("messaging_reminder_occurrence: occurrence has not been triggered")
	ErrReminderCompleted    = errors.New("messaging_reminder_occurrence: reminder is completed")
)

type ReminderStatus string

const (
	ReminderEnabled   ReminderStatus = "enabled"
	ReminderPaused    ReminderStatus = "paused"
	ReminderCompleted ReminderStatus = "completed"
	ReminderExpired   ReminderStatus = "expired"
)

type OccurrenceStatus string

const (
	OccurrencePending      OccurrenceStatus = "pending"
	OccurrenceTriggered    OccurrenceStatus = "triggered"
	OccurrenceAcknowledged OccurrenceStatus = "acknowledged"
	OccurrenceSnoozed      OccurrenceStatus = "snoozed"
	OccurrenceMissed       OccurrenceStatus = "missed"
	OccurrenceCancelled    OccurrenceStatus = "cancelled"
)

type Reminder struct {
	ID        string
	Status    ReminderStatus
	Plan      []time.Time
	CreatedAt time.Time
}

type Occurrence struct {
	ID          string
	ReminderID  string
	ScheduledAt time.Time
	Status      OccurrenceStatus
	ParentID    string
	SnoozedTo   string
	TriggeredAt time.Time
}

type MessagingReminderOccurrence struct {
	reminders   map[string]*Reminder
	occurrences map[string]*Occurrence
	byReminder  map[string][]string
	triggered   map[string]int
	sequence    int
}

func NewMessagingReminderOccurrence() *MessagingReminderOccurrence {
	return &MessagingReminderOccurrence{
		reminders:   make(map[string]*Reminder),
		occurrences: make(map[string]*Occurrence),
		byReminder:  make(map[string][]string),
		triggered:   make(map[string]int),
	}
}

func (s *MessagingReminderOccurrence) CreateReminder(reminderID string, plan []time.Time, now time.Time) error {
	return ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Reschedule(reminderID string, plan []time.Time, now time.Time) error {
	return ErrNotImplemented
}

func (s *MessagingReminderOccurrence) GenerateOccurrences(reminderID string, until time.Time) ([]Occurrence, error) {
	return nil, ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Trigger(occurrenceID string, at time.Time) error {
	return ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Acknowledge(occurrenceID string, at time.Time) error {
	return ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Snooze(occurrenceID string, at time.Time) (string, error) {
	return "", ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Complete(reminderID string, now time.Time) ([]string, error) {
	return nil, ErrNotImplemented
}

func (s *MessagingReminderOccurrence) MarkMissed(reminderID string, now time.Time) ([]string, error) {
	return nil, ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Pause(reminderID string) error {
	return ErrNotImplemented
}

func (s *MessagingReminderOccurrence) OccurrenceInfo(occurrenceID string) (Occurrence, error) {
	return Occurrence{}, ErrNotImplemented
}

func (s *MessagingReminderOccurrence) OccurrenceList(reminderID string) []Occurrence {
	return nil
}

func (s *MessagingReminderOccurrence) Lineage(occurrenceID string) ([]string, error) {
	return nil, ErrNotImplemented
}

func (s *MessagingReminderOccurrence) ReminderState(reminderID string) (ReminderStatus, error) {
	return "", ErrNotImplemented
}

func (s *MessagingReminderOccurrence) TriggerCount(occurrenceID string) (int, error) {
	return 0, ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Snapshot() ([]byte, error) {
	return nil, ErrNotImplemented
}

func (s *MessagingReminderOccurrence) Restore(data []byte) error {
	return ErrNotImplemented
}
