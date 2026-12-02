package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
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
	ErrSnapshotCorrupt      = errors.New("messaging_reminder_occurrence: snapshot is corrupt or incompatible")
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

// Reminder is the definition ledger: the reminder identity and its current
// strictly-increasing plan. Rescheduling rewrites this record only.
type Reminder struct {
	ID        string
	Status    ReminderStatus
	Plan      []time.Time
	CreatedAt time.Time
}

// Occurrence is the instance ledger: one concrete scheduled moment belonging
// to a reminder. ParentID links a snooze-derived instance to its origin;
// SnoozedTo points from a snoozed original at the derived child.
type Occurrence struct {
	ID          string
	ReminderID  string
	ScheduledAt time.Time
	Status      OccurrenceStatus
	ParentID    string
	SnoozedTo   string
	TriggeredAt time.Time
}

// lineageBook is the dedicated derived-lineage ledger. It stores parent/child
// edges independently from reminder definitions and occurrence instances so
// that a snooze never overwrites the original occurrence record.
type lineageBook struct {
	parent   map[string]string
	children map[string][]string
}

func newLineageBook() *lineageBook {
	return &lineageBook{
		parent:   make(map[string]string),
		children: make(map[string][]string),
	}
}

func (l *lineageBook) addChild(parentID, childID string) {
	l.parent[childID] = parentID
	l.children[parentID] = append(l.children[parentID], childID)
}

// chainFromRoot returns the root-to-id chain. The visited guard keeps a
// corrupt snapshot from producing an infinite walk.
func (l *lineageBook) chainFromRoot(id string) []string {
	chain := []string{id}
	seen := map[string]bool{id: true}
	current := id
	for {
		parentID, ok := l.parent[current]
		if !ok || parentID == "" {
			return chain
		}
		if seen[parentID] {
			return chain
		}
		seen[parentID] = true
		chain = append([]string{parentID}, chain...)
		current = parentID
	}
}

// MessagingReminderOccurrence keeps three books plus a trigger-count ledger:
// reminders (definitions), occurrences (instances), lineage (derivation
// edges) and triggered counts (one per occurrence). mu serializes every
// read-modify-write so concurrent triggers/snoozes advance state at most once.
type MessagingReminderOccurrence struct {
	mu          sync.Mutex
	reminders   map[string]*Reminder
	occurrences map[string]*Occurrence
	byReminder  map[string][]string
	lineage     *lineageBook
	triggered   map[string]int
	sequence    int
}

func NewMessagingReminderOccurrence() *MessagingReminderOccurrence {
	return &MessagingReminderOccurrence{
		reminders:   make(map[string]*Reminder),
		occurrences: make(map[string]*Occurrence),
		byReminder:  make(map[string][]string),
		lineage:     newLineageBook(),
		triggered:   make(map[string]int),
	}
}

const snapshotVersion = 1

type lineageEdge struct {
	ParentID string `json:"parentId"`
	ChildID  string `json:"childId"`
}

type snapshotData struct {
	Version       int                    `json:"version"`
	Sequence      int                    `json:"sequence"`
	Reminders     map[string]*Reminder   `json:"reminders"`
	Occurrences   map[string]*Occurrence `json:"occurrences"`
	ByReminder    map[string][]string    `json:"byReminder"`
	TriggerCounts map[string]int         `json:"triggerCounts"`
	LineageEdges  []lineageEdge          `json:"lineageEdges"`
}

func validatePlan(plan []time.Time) error {
	if len(plan) == 0 {
		return fmt.Errorf("%w: plan must contain at least one time", ErrInvalidSchedule)
	}
	for i := 1; i < len(plan); i++ {
		if !plan[i].After(plan[i-1]) {
			return fmt.Errorf("%w: plan times must be strictly increasing at index %d", ErrInvalidSchedule, i)
		}
	}
	return nil
}

func cloneTimes(plan []time.Time) []time.Time {
	copied := make([]time.Time, len(plan))
	copy(copied, plan)
	return copied
}

func (s *MessagingReminderOccurrence) nextOccurrenceIDLocked() string {
	s.sequence++
	return fmt.Sprintf("occ-%d", s.sequence)
}

// CreateReminder registers a reminder definition and its initial plan. The
// reminder starts in the enabled state.
func (s *MessagingReminderOccurrence) CreateReminder(reminderID string, plan []time.Time, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if reminderID == "" {
		return fmt.Errorf("%w: reminder id is empty", ErrInvalidArgument)
	}
	if err := validatePlan(plan); err != nil {
		return err
	}
	if _, exists := s.reminders[reminderID]; exists {
		return fmt.Errorf("%w: %q", ErrReminderExists, reminderID)
	}

	s.reminders[reminderID] = &Reminder{
		ID:        reminderID,
		Status:    ReminderEnabled,
		Plan:      cloneTimes(plan),
		CreatedAt: now,
	}
	s.byReminder[reminderID] = make([]string, 0)
	return nil
}

// Reschedule replaces the definition plan. New plan times must not be earlier
// than now. Already generated instances — especially triggered and
// acknowledged ones — keep their own scheduled time and state.
func (s *MessagingReminderOccurrence) Reschedule(reminderID string, plan []time.Time, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	reminder, ok := s.reminders[reminderID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrReminderNotFound, reminderID)
	}
	if err := validatePlan(plan); err != nil {
		return err
	}
	for _, planned := range plan {
		if planned.Before(now) {
			return fmt.Errorf("%w: plan time %s is before current time %s", ErrInvalidArgument,
				planned.UTC().Format(time.RFC3339Nano), now.UTC().Format(time.RFC3339Nano))
		}
	}

	reminder.Plan = cloneTimes(plan)
	return nil
}

// GenerateOccurrences materializes only plan slots at or before until that
// do not yet have a plan-origin instance. Repeated calls return the same
// batch; snooze-derived instances are never treated as plan slots.
func (s *MessagingReminderOccurrence) GenerateOccurrences(reminderID string, until time.Time) ([]Occurrence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	reminder, ok := s.reminders[reminderID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrReminderNotFound, reminderID)
	}

	planInstanceAt := make(map[int64]*Occurrence)
	for _, occurrenceID := range s.byReminder[reminderID] {
		occurrence := s.occurrences[occurrenceID]
		if occurrence == nil || occurrence.ParentID != "" {
			continue
		}
		planInstanceAt[occurrence.ScheduledAt.UTC().UnixNano()] = occurrence
	}

	generated := make([]Occurrence, 0, len(reminder.Plan))
	for _, planned := range reminder.Plan {
		if planned.After(until) {
			break // the plan is strictly increasing; later slots are out of horizon
		}
		key := planned.UTC().UnixNano()
		occurrence, exists := planInstanceAt[key]
		if !exists {
			occurrenceID := s.nextOccurrenceIDLocked()
			occurrence = &Occurrence{
				ID:          occurrenceID,
				ReminderID:  reminderID,
				ScheduledAt: planned,
				Status:      OccurrencePending,
			}
			s.occurrences[occurrenceID] = occurrence
			s.byReminder[reminderID] = append(s.byReminder[reminderID], occurrenceID)
			planInstanceAt[key] = occurrence
		}
		generated = append(generated, *occurrence)
	}
	return generated, nil
}

// Trigger advances a pending occurrence to triggered exactly once. A repeated
// trigger (including a scanner replay after restore) is idempotent: the first
// TriggeredAt is retained and the count ledger stays at one.
func (s *MessagingReminderOccurrence) Trigger(occurrenceID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	occurrence, ok := s.occurrences[occurrenceID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrOccurrenceNotFound, occurrenceID)
	}

	if s.triggered[occurrenceID] > 0 {
		return nil
	}

	switch occurrence.Status {
	case OccurrencePending:
		occurrence.Status = OccurrenceTriggered
		occurrence.TriggeredAt = at
		s.triggered[occurrenceID] = 1
		return nil
	case OccurrenceTriggered, OccurrenceAcknowledged, OccurrenceSnoozed:
		// Reconcile a post-trigger state that lacks its count entry; never fire twice.
		s.triggered[occurrenceID] = 1
		return nil
	case OccurrenceMissed, OccurrenceCancelled:
		return fmt.Errorf("%w: occurrence %q is %s", ErrOccurrenceNotPending, occurrenceID, occurrence.Status)
	default:
		return fmt.Errorf("%w: occurrence %q in status %s", ErrOccurrenceNotPending, occurrenceID, occurrence.Status)
	}
}

// Acknowledge accepts only triggered occurrences and moves them to
// acknowledged; an acknowledged occurrence never returns to pending.
func (s *MessagingReminderOccurrence) Acknowledge(occurrenceID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	occurrence, ok := s.occurrences[occurrenceID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrOccurrenceNotFound, occurrenceID)
	}

	if occurrence.Status != OccurrenceTriggered {
		if s.triggered[occurrenceID] == 0 {
			return fmt.Errorf("%w: occurrence %q in status %s", ErrNotTriggered, occurrenceID, occurrence.Status)
		}
		return fmt.Errorf("%w: occurrence %q in status %s", ErrInvalidTransition, occurrenceID, occurrence.Status)
	}

	occurrence.Status = OccurrenceAcknowledged
	return nil
}

// Snooze derives a fresh pending occurrence at the snooze moment, records the
// parent edge in the lineage ledger, and moves the original to snoozed with a
// pointer to the child. State is validated before any write so a repeated
// snooze leaves no extra chain behind.
func (s *MessagingReminderOccurrence) Snooze(occurrenceID string, at time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	original, ok := s.occurrences[occurrenceID]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrOccurrenceNotFound, occurrenceID)
	}
	if original.Status != OccurrenceTriggered {
		return "", fmt.Errorf("%w: occurrence %q in status %s cannot be snoozed", ErrInvalidTransition, occurrenceID, original.Status)
	}

	derivedID := s.nextOccurrenceIDLocked()
	derived := &Occurrence{
		ID:          derivedID,
		ReminderID:  original.ReminderID,
		ScheduledAt: at,
		Status:      OccurrencePending,
		ParentID:    original.ID,
	}

	// Atomic write-back across instance and lineage ledgers.
	s.occurrences[derivedID] = derived
	s.byReminder[original.ReminderID] = append(s.byReminder[original.ReminderID], derivedID)
	s.lineage.addChild(original.ID, derivedID)
	original.Status = OccurrenceSnoozed
	original.SnoozedTo = derivedID

	return derivedID, nil
}

// Complete cancels only future pending occurrences. Every already-resolved
// instance (triggered, acknowledged, snoozed, missed) is retained, and the
// reminder definition moves to completed. A second completion is rejected.
func (s *MessagingReminderOccurrence) Complete(reminderID string, now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	reminder, ok := s.reminders[reminderID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrReminderNotFound, reminderID)
	}
	if reminder.Status == ReminderCompleted {
		return nil, fmt.Errorf("%w: reminder %q", ErrReminderCompleted, reminderID)
	}

	cancelled := make([]string, 0)
	for _, occurrenceID := range s.byReminder[reminderID] {
		occurrence := s.occurrences[occurrenceID]
		if occurrence == nil {
			continue
		}
		if occurrence.Status == OccurrencePending && occurrence.ScheduledAt.After(now) {
			occurrence.Status = OccurrenceCancelled
			cancelled = append(cancelled, occurrenceID)
		}
	}

	reminder.Status = ReminderCompleted
	return cancelled, nil
}

// MarkMissed is the downtime-recovery sweep: every pending occurrence due at or
// before now is marked missed, chronologically and one by one. It never
// triggers or backfills. The reminder advances to expired once its plan
// window is past and no pending instance remains.
func (s *MessagingReminderOccurrence) MarkMissed(reminderID string, now time.Time) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	reminder, ok := s.reminders[reminderID]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrReminderNotFound, reminderID)
	}

	missed := make([]string, 0)
	for _, occurrenceID := range s.byReminder[reminderID] {
		occurrence := s.occurrences[occurrenceID]
		if occurrence == nil {
			continue
		}
		if occurrence.Status == OccurrencePending && !occurrence.ScheduledAt.After(now) {
			occurrence.Status = OccurrenceMissed
			missed = append(missed, occurrenceID)
		}
	}

	sort.SliceStable(missed, func(i, j int) bool {
		return s.occurrences[missed[i]].ScheduledAt.Before(s.occurrences[missed[j]].ScheduledAt)
	})

	if reminder.Status == ReminderEnabled || reminder.Status == ReminderPaused {
		planWindowOpen := false
		for _, planned := range reminder.Plan {
			if planned.After(now) {
				planWindowOpen = true
				break
			}
		}
		if !planWindowOpen && !s.reminderHasPendingLocked(reminderID) {
			reminder.Status = ReminderExpired
		}
	}

	return missed, nil
}

func (s *MessagingReminderOccurrence) reminderHasPendingLocked(reminderID string) bool {
	for _, occurrenceID := range s.byReminder[reminderID] {
		if occurrence := s.occurrences[occurrenceID]; occurrence != nil && occurrence.Status == OccurrencePending {
			return true
		}
	}
	return false
}

// Pause moves an enabled reminder to paused; any other current status is a
// state error, so repeated pauses are rejected.
func (s *MessagingReminderOccurrence) Pause(reminderID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	reminder, ok := s.reminders[reminderID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrReminderNotFound, reminderID)
	}
	if reminder.Status != ReminderEnabled {
		return fmt.Errorf("%w: %q is %s", ErrInvalidTransition, reminderID, reminder.Status)
	}
	reminder.Status = ReminderPaused
	return nil
}

// OccurrenceInfo returns a value copy of one occurrence ledger record.
func (s *MessagingReminderOccurrence) OccurrenceInfo(occurrenceID string) (Occurrence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	occurrence, ok := s.occurrences[occurrenceID]
	if !ok {
		return Occurrence{}, fmt.Errorf("%w: %q", ErrOccurrenceNotFound, occurrenceID)
	}
	return *occurrence, nil
}

// OccurrenceList returns all instances of a reminder in creation order
// (plan instances followed by snooze-derived instances).
func (s *MessagingReminderOccurrence) OccurrenceList(reminderID string) []Occurrence {
	s.mu.Lock()
	defer s.mu.Unlock()

	ids := s.byReminder[reminderID]
	result := make([]Occurrence, 0, len(ids))
	for _, occurrenceID := range ids {
		if occurrence := s.occurrences[occurrenceID]; occurrence != nil {
			result = append(result, *occurrence)
		}
	}
	return result
}

// ReminderState returns the definition-ledger status of a reminder.
func (s *MessagingReminderOccurrence) ReminderState(reminderID string) (ReminderStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	reminder, ok := s.reminders[reminderID]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrReminderNotFound, reminderID)
	}
	return reminder.Status, nil
}

// Lineage returns the complete root-to-occurrence derivation chain.
func (s *MessagingReminderOccurrence) Lineage(occurrenceID string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.occurrences[occurrenceID]; !ok {
		return nil, fmt.Errorf("%w: %q", ErrOccurrenceNotFound, occurrenceID)
	}
	return s.lineage.chainFromRoot(occurrenceID), nil
}

// TriggerCount returns the persisted trigger count for one occurrence; the
// contract is 0 until first trigger and exactly 1 afterwards.
func (s *MessagingReminderOccurrence) TriggerCount(occurrenceID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.occurrences[occurrenceID]; !ok {
		return 0, fmt.Errorf("%w: %q", ErrOccurrenceNotFound, occurrenceID)
	}
	return s.triggered[occurrenceID], nil
}

// Snapshot serializes all books together so a restart restores reminder
// status, occurrence status, trigger counts and lineage edges as one unit.
func (s *MessagingReminderOccurrence) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	edges := make([]lineageEdge, 0, len(s.lineage.parent))
	for childID, parentID := range s.lineage.parent {
		edges = append(edges, lineageEdge{ParentID: parentID, ChildID: childID})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].ParentID != edges[j].ParentID {
			return edges[i].ParentID < edges[j].ParentID
		}
		return edges[i].ChildID < edges[j].ChildID
	})

	data := snapshotData{
		Version:       snapshotVersion,
		Sequence:      s.sequence,
		Reminders:     s.reminders,
		Occurrences:   s.occurrences,
		ByReminder:    s.byReminder,
		TriggerCounts: s.triggered,
		LineageEdges:  edges,
	}
	return json.MarshalIndent(data, "", "  ")
}

// Restore replaces every book with a previously produced snapshot and
// rebuilds the lineage query index. The restored store must not re-trigger
// already triggered occurrences.
func (s *MessagingReminderOccurrence) Restore(data []byte) error {
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrSnapshotCorrupt, err)
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrSnapshotCorrupt, snapshot.Version)
	}
	if snapshot.Reminders == nil || snapshot.Occurrences == nil ||
		snapshot.ByReminder == nil || snapshot.TriggerCounts == nil {
		return fmt.Errorf("%w: missing ledgers", ErrSnapshotCorrupt)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for occurrenceID, occurrence := range snapshot.Occurrences {
		if occurrence == nil {
			return fmt.Errorf("%w: nil occurrence %q", ErrSnapshotCorrupt, occurrenceID)
		}
		if _, ok := snapshot.Reminders[occurrence.ReminderID]; !ok {
			return fmt.Errorf("%w: occurrence %q references unknown reminder %q", ErrSnapshotCorrupt, occurrenceID, occurrence.ReminderID)
		}
	}
	for _, edge := range snapshot.LineageEdges {
		if _, ok := snapshot.Occurrences[edge.ParentID]; !ok {
			return fmt.Errorf("%w: lineage edge references unknown parent %q", ErrSnapshotCorrupt, edge.ParentID)
		}
		if _, ok := snapshot.Occurrences[edge.ChildID]; !ok {
			return fmt.Errorf("%w: lineage edge references unknown child %q", ErrSnapshotCorrupt, edge.ChildID)
		}
	}

	s.reminders = snapshot.Reminders
	s.occurrences = snapshot.Occurrences
	s.byReminder = snapshot.ByReminder
	s.triggered = snapshot.TriggerCounts
	s.sequence = snapshot.Sequence
	s.lineage = newLineageBook()
	for _, edge := range snapshot.LineageEdges {
		s.lineage.addChild(edge.ParentID, edge.ChildID)
	}
	// Reconcile parent pointers carried by occurrence records so the lineage
	// index can never diverge from the instance ledger.
	for occurrenceID, occurrence := range s.occurrences {
		if occurrence.ParentID != "" {
			if _, tracked := s.lineage.parent[occurrenceID]; !tracked {
				s.lineage.addChild(occurrence.ParentID, occurrenceID)
			}
		}
	}
	return nil
}
