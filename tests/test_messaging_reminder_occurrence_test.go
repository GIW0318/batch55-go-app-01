package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-messaging-04"
)

var reminderBase = time.Date(2026, 5, 12, 9, 0, 0, 0, time.UTC)

func newReminderStore(t *testing.T) *impl.MessagingReminderOccurrence {
	t.Helper()
	return impl.NewMessagingReminderOccurrence()
}

func mustCreateReminder(t *testing.T, s *impl.MessagingReminderOccurrence, id string, plan []time.Time) {
	t.Helper()
	if err := s.CreateReminder(id, plan, reminderBase.Add(-24*time.Hour)); err != nil {
		t.Fatalf("CreateReminder(%q): %v", id, err)
	}
}

func mustGenerate(t *testing.T, s *impl.MessagingReminderOccurrence, id string, until time.Time) []impl.Occurrence {
	t.Helper()
	occurrences, err := s.GenerateOccurrences(id, until)
	if err != nil {
		t.Fatalf("GenerateOccurrences(%q): %v", id, err)
	}
	return occurrences
}

func TestCreateReminderValidatesPlan(t *testing.T) {
	s := newReminderStore(t)
	now := reminderBase.Add(-24 * time.Hour)
	t0 := reminderBase
	t1 := reminderBase.Add(time.Hour)
	t2 := reminderBase.Add(2 * time.Hour)
	if err := s.CreateReminder("", []time.Time{t0}, now); !errors.Is(err, impl.ErrInvalidArgument) {
		t.Fatalf("empty id err = %v, want ErrInvalidArgument", err)
	}
	if err := s.CreateReminder("R-empty", nil, now); !errors.Is(err, impl.ErrInvalidSchedule) {
		t.Fatalf("empty plan err = %v, want ErrInvalidSchedule", err)
	}
	if err := s.CreateReminder("R-unsorted", []time.Time{t2, t1, t0}, now); !errors.Is(err, impl.ErrInvalidSchedule) {
		t.Fatalf("unsorted plan err = %v, want ErrInvalidSchedule", err)
	}
	if err := s.CreateReminder("R-duplicate", []time.Time{t0, t0}, now); !errors.Is(err, impl.ErrInvalidSchedule) {
		t.Fatalf("duplicate times err = %v, want ErrInvalidSchedule", err)
	}
	if err := s.CreateReminder("R-1", []time.Time{t0, t1, t2}, now); err != nil {
		t.Fatalf("valid CreateReminder: %v", err)
	}
	state, err := s.ReminderState("R-1")
	if err != nil {
		t.Fatalf("ReminderState: %v", err)
	}
	if state != impl.ReminderEnabled {
		t.Fatalf("state = %q, want %q", state, impl.ReminderEnabled)
	}
	if err := s.CreateReminder("R-1", []time.Time{t0}, now); !errors.Is(err, impl.ErrReminderExists) {
		t.Fatalf("duplicate reminder err = %v, want ErrReminderExists", err)
	}
	if err := s.Reschedule("R-1", []time.Time{t1, t2}, now); err != nil {
		t.Fatalf("Reschedule to a later plan: %v", err)
	}
	state, err = s.ReminderState("R-1")
	if err != nil {
		t.Fatalf("ReminderState after Reschedule: %v", err)
	}
	if state != impl.ReminderEnabled {
		t.Fatalf("state after Reschedule = %q, want %q", state, impl.ReminderEnabled)
	}
	if err := s.Reschedule("R-1", []time.Time{t2.Add(time.Hour), t2.Add(2 * time.Hour)}, now); err != nil {
		t.Fatalf("Reschedule to a second later plan: %v", err)
	}
}

func TestGenerateOccurrencesIndependent(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	plan := []time.Time{t0, t0.Add(time.Hour), t0.Add(2 * time.Hour)}
	mustCreateReminder(t, s, "R-1", plan)
	occurrences := mustGenerate(t, s, "R-1", t0.Add(3*time.Hour))
	if len(occurrences) != 3 {
		t.Fatalf("len(occurrences) = %d, want 3", len(occurrences))
	}
	seen := map[string]bool{}
	for i, occurrence := range occurrences {
		if seen[occurrence.ID] {
			t.Fatalf("duplicate occurrence id %q", occurrence.ID)
		}
		seen[occurrence.ID] = true
		if occurrence.Status != impl.OccurrencePending {
			t.Fatalf("occurrence %d status = %q, want pending", i, occurrence.Status)
		}
		if !occurrence.ScheduledAt.Equal(plan[i]) {
			t.Fatalf("occurrence %d scheduled = %v, want %v", i, occurrence.ScheduledAt, plan[i])
		}
	}
	again := mustGenerate(t, s, "R-1", t0.Add(3*time.Hour))
	if len(again) != 3 {
		t.Fatalf("second generation len = %d, want 3", len(again))
	}
	if got := len(s.OccurrenceList("R-1")); got != 3 {
		t.Fatalf("occurrence list len = %d, want 3", got)
	}
}

func TestGenerateOccurrencesUntilBound(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0, t0.Add(time.Hour), t0.Add(2 * time.Hour)})
	first := mustGenerate(t, s, "R-1", t0.Add(30*time.Minute))
	if len(first) != 1 {
		t.Fatalf("len(first) = %d, want 1", len(first))
	}
	second := mustGenerate(t, s, "R-1", t0.Add(90*time.Minute))
	if len(second) != 2 {
		t.Fatalf("len(second) = %d, want 2", len(second))
	}
	third := mustGenerate(t, s, "R-1", t0.Add(3*time.Hour))
	if len(third) != 3 {
		t.Fatalf("len(third) = %d, want 3", len(third))
	}
}

func TestTriggerMarksOccurrence(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	occurrences := mustGenerate(t, s, "R-1", t0.Add(time.Hour))
	occurrence := occurrences[0]
	if err := s.Trigger(occurrence.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	info, err := s.OccurrenceInfo(occurrence.ID)
	if err != nil {
		t.Fatalf("OccurrenceInfo: %v", err)
	}
	if info.Status != impl.OccurrenceTriggered {
		t.Fatalf("status = %q, want %q", info.Status, impl.OccurrenceTriggered)
	}
	if !info.TriggeredAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("triggered at = %v, want %v", info.TriggeredAt, t0.Add(time.Minute))
	}
	count, err := s.TriggerCount(occurrence.ID)
	if err != nil {
		t.Fatalf("TriggerCount: %v", err)
	}
	if count != 1 {
		t.Fatalf("trigger count = %d, want 1", count)
	}
}

func TestTriggerTwiceIdempotent(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	occurrence := mustGenerate(t, s, "R-1", t0.Add(time.Hour))[0]
	firstTrigger := t0.Add(time.Minute)
	if err := s.Trigger(occurrence.ID, firstTrigger); err != nil {
		t.Fatalf("first Trigger: %v", err)
	}
	if err := s.Trigger(occurrence.ID, t0.Add(10*time.Minute)); err != nil {
		t.Fatalf("second Trigger: %v", err)
	}
	info, err := s.OccurrenceInfo(occurrence.ID)
	if err != nil {
		t.Fatalf("OccurrenceInfo: %v", err)
	}
	if !info.TriggeredAt.Equal(firstTrigger) {
		t.Fatalf("triggered at = %v, want first trigger %v", info.TriggeredAt, firstTrigger)
	}
	count, err := s.TriggerCount(occurrence.ID)
	if err != nil {
		t.Fatalf("TriggerCount: %v", err)
	}
	if count != 1 {
		t.Fatalf("trigger count = %d, want 1", count)
	}
	if err := s.Reschedule("R-1", []time.Time{t0.Add(2 * time.Hour)}, t0.Add(30*time.Minute)); err != nil {
		t.Fatalf("Reschedule: %v", err)
	}
	info, err = s.OccurrenceInfo(occurrence.ID)
	if err != nil {
		t.Fatalf("OccurrenceInfo after Reschedule: %v", err)
	}
	if info.Status != impl.OccurrenceTriggered || !info.TriggeredAt.Equal(firstTrigger) {
		t.Fatalf("triggered occurrence changed by Reschedule: %+v", info)
	}
	if !info.ScheduledAt.Equal(t0) {
		t.Fatalf("triggered occurrence scheduled = %v, want unchanged %v", info.ScheduledAt, t0)
	}
	count, err = s.TriggerCount(occurrence.ID)
	if err != nil {
		t.Fatalf("TriggerCount after Reschedule: %v", err)
	}
	if count != 1 {
		t.Fatalf("trigger count after Reschedule = %d, want 1", count)
	}
}

func TestTriggerUnknownOrMissed(t *testing.T) {
	s := newReminderStore(t)
	if err := s.Trigger("O-missing", reminderBase); !errors.Is(err, impl.ErrOccurrenceNotFound) {
		t.Fatalf("Trigger missing err = %v, want ErrOccurrenceNotFound", err)
	}
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	occurrence := mustGenerate(t, s, "R-1", t0.Add(time.Hour))[0]
	missed, err := s.MarkMissed("R-1", t0.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("MarkMissed: %v", err)
	}
	if len(missed) != 1 || missed[0] != occurrence.ID {
		t.Fatalf("missed = %v, want [%s]", missed, occurrence.ID)
	}
	if err := s.Trigger(occurrence.ID, t0.Add(40*time.Minute)); !errors.Is(err, impl.ErrOccurrenceNotPending) {
		t.Fatalf("Trigger missed err = %v, want ErrOccurrenceNotPending", err)
	}
}

func TestAcknowledgeRequiresTrigger(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	occurrence := mustGenerate(t, s, "R-1", t0.Add(time.Hour))[0]
	if err := s.Acknowledge(occurrence.ID, t0.Add(time.Minute)); !errors.Is(err, impl.ErrNotTriggered) {
		t.Fatalf("Acknowledge pending err = %v, want ErrNotTriggered", err)
	}
	if err := s.Trigger(occurrence.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	if err := s.Acknowledge(occurrence.ID, t0.Add(2*time.Minute)); err != nil {
		t.Fatalf("Acknowledge: %v", err)
	}
	info, err := s.OccurrenceInfo(occurrence.ID)
	if err != nil {
		t.Fatalf("OccurrenceInfo: %v", err)
	}
	if info.Status != impl.OccurrenceAcknowledged {
		t.Fatalf("status = %q, want %q", info.Status, impl.OccurrenceAcknowledged)
	}
	if err := s.Reschedule("R-1", []time.Time{t0.Add(2 * time.Hour)}, t0.Add(30*time.Minute)); err != nil {
		t.Fatalf("Reschedule: %v", err)
	}
	info, err = s.OccurrenceInfo(occurrence.ID)
	if err != nil {
		t.Fatalf("OccurrenceInfo after Reschedule: %v", err)
	}
	if info.Status != impl.OccurrenceAcknowledged || !info.TriggeredAt.Equal(t0.Add(time.Minute)) {
		t.Fatalf("acknowledged occurrence changed by Reschedule: %+v", info)
	}
	if !info.ScheduledAt.Equal(t0) {
		t.Fatalf("acknowledged occurrence scheduled = %v, want unchanged %v", info.ScheduledAt, t0)
	}
}

func TestSnoozeDerivesNewOccurrence(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	original := mustGenerate(t, s, "R-1", t0.Add(time.Hour))[0]
	if err := s.Trigger(original.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	snoozeAt := t0.Add(15 * time.Minute)
	derivedID, err := s.Snooze(original.ID, snoozeAt)
	if err != nil {
		t.Fatalf("Snooze: %v", err)
	}
	if derivedID == original.ID {
		t.Fatalf("derived id equals original id %q", original.ID)
	}
	originalInfo, err := s.OccurrenceInfo(original.ID)
	if err != nil {
		t.Fatalf("original OccurrenceInfo: %v", err)
	}
	if originalInfo.Status != impl.OccurrenceSnoozed {
		t.Fatalf("original status = %q, want %q", originalInfo.Status, impl.OccurrenceSnoozed)
	}
	if originalInfo.SnoozedTo != derivedID {
		t.Fatalf("original SnoozedTo = %q, want %q", originalInfo.SnoozedTo, derivedID)
	}
	derived, err := s.OccurrenceInfo(derivedID)
	if err != nil {
		t.Fatalf("derived OccurrenceInfo: %v", err)
	}
	if derived.Status != impl.OccurrencePending || derived.ParentID != original.ID {
		t.Fatalf("derived = %+v, want pending occurrence with parent %q", derived, original.ID)
	}
	if !derived.ScheduledAt.Equal(snoozeAt) {
		t.Fatalf("derived scheduled = %v, want %v", derived.ScheduledAt, snoozeAt)
	}
}

func TestLineageTracksSnoozeChain(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	first := mustGenerate(t, s, "R-1", t0.Add(time.Hour))[0]
	if err := s.Trigger(first.ID, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Trigger first: %v", err)
	}
	secondID, err := s.Snooze(first.ID, t0.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("Snooze first: %v", err)
	}
	if err := s.Trigger(secondID, t0.Add(11*time.Minute)); err != nil {
		t.Fatalf("Trigger second: %v", err)
	}
	thirdID, err := s.Snooze(secondID, t0.Add(20*time.Minute))
	if err != nil {
		t.Fatalf("Snooze second: %v", err)
	}
	lineage, err := s.Lineage(thirdID)
	if err != nil {
		t.Fatalf("Lineage: %v", err)
	}
	want := []string{first.ID, secondID, thirdID}
	if len(lineage) != len(want) {
		t.Fatalf("lineage = %v, want %v", lineage, want)
	}
	for i := range want {
		if lineage[i] != want[i] {
			t.Fatalf("lineage = %v, want %v", lineage, want)
		}
	}
	if got := len(s.OccurrenceList("R-1")); got != 3 {
		t.Fatalf("occurrence list len = %d, want 3", got)
	}
}

func TestCompleteCancelsFutureOccurrences(t *testing.T) {
	s := newReminderStore(t)
	now := reminderBase
	past := now.Add(-2 * time.Hour)
	future := now.Add(2 * time.Hour)
	mustCreateReminder(t, s, "R-1", []time.Time{past, future})
	occurrences := mustGenerate(t, s, "R-1", now.Add(3*time.Hour))
	if err := s.Trigger(occurrences[0].ID, now.Add(-90*time.Minute)); err != nil {
		t.Fatalf("Trigger past: %v", err)
	}
	cancelled, err := s.Complete("R-1", now)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(cancelled) != 1 || cancelled[0] != occurrences[1].ID {
		t.Fatalf("cancelled = %v, want [%s]", cancelled, occurrences[1].ID)
	}
	futureInfo, err := s.OccurrenceInfo(occurrences[1].ID)
	if err != nil {
		t.Fatalf("future OccurrenceInfo: %v", err)
	}
	if futureInfo.Status != impl.OccurrenceCancelled {
		t.Fatalf("future status = %q, want cancelled", futureInfo.Status)
	}
	pastInfo, err := s.OccurrenceInfo(occurrences[0].ID)
	if err != nil {
		t.Fatalf("past OccurrenceInfo: %v", err)
	}
	if pastInfo.Status != impl.OccurrenceTriggered {
		t.Fatalf("triggered status = %q, want retained triggered", pastInfo.Status)
	}
	state, err := s.ReminderState("R-1")
	if err != nil {
		t.Fatalf("ReminderState: %v", err)
	}
	if state != impl.ReminderCompleted {
		t.Fatalf("reminder state = %q, want completed", state)
	}
}

func TestCompleteRetainsTriggeredAndAcknowledged(t *testing.T) {
	s := newReminderStore(t)
	now := reminderBase
	plan := []time.Time{now.Add(-2 * time.Hour), now.Add(-1 * time.Hour), now.Add(2 * time.Hour)}
	mustCreateReminder(t, s, "R-1", plan)
	occurrences := mustGenerate(t, s, "R-1", now.Add(3*time.Hour))
	if err := s.Trigger(occurrences[0].ID, now.Add(-90*time.Minute)); err != nil {
		t.Fatalf("Trigger first: %v", err)
	}
	if err := s.Acknowledge(occurrences[0].ID, now.Add(-80*time.Minute)); err != nil {
		t.Fatalf("Acknowledge first: %v", err)
	}
	if err := s.Trigger(occurrences[1].ID, now.Add(-30*time.Minute)); err != nil {
		t.Fatalf("Trigger second: %v", err)
	}
	cancelled, err := s.Complete("R-1", now)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if len(cancelled) != 1 || cancelled[0] != occurrences[2].ID {
		t.Fatalf("cancelled = %v, want only future occurrence", cancelled)
	}
	first, err := s.OccurrenceInfo(occurrences[0].ID)
	if err != nil {
		t.Fatalf("first info: %v", err)
	}
	if first.Status != impl.OccurrenceAcknowledged {
		t.Fatalf("first status = %q, want acknowledged", first.Status)
	}
	second, err := s.OccurrenceInfo(occurrences[1].ID)
	if err != nil {
		t.Fatalf("second info: %v", err)
	}
	if second.Status != impl.OccurrenceTriggered {
		t.Fatalf("second status = %q, want triggered", second.Status)
	}
}

func TestPauseOnlyFromEnabled(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	if err := s.Pause("R-1"); err != nil {
		t.Fatalf("Pause: %v", err)
	}
	state, err := s.ReminderState("R-1")
	if err != nil {
		t.Fatalf("ReminderState: %v", err)
	}
	if state != impl.ReminderPaused {
		t.Fatalf("state = %q, want paused", state)
	}
	if err := s.Pause("R-1"); !errors.Is(err, impl.ErrInvalidTransition) {
		t.Fatalf("second Pause err = %v, want ErrInvalidTransition", err)
	}
	if err := s.Pause("R-missing"); !errors.Is(err, impl.ErrReminderNotFound) {
		t.Fatalf("Pause missing err = %v, want ErrReminderNotFound", err)
	}
}

func TestMarkMissedNoBackfill(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	plan := []time.Time{t0, t0.Add(time.Hour), t0.Add(2 * time.Hour)}
	mustCreateReminder(t, s, "R-1", plan)
	all := mustGenerate(t, s, "R-1", t0.Add(3*time.Hour))
	if len(all) != 3 {
		t.Fatalf("len(all) = %d, want 3", len(all))
	}
	missed, err := s.MarkMissed("R-1", t0.Add(30*time.Minute))
	if err != nil {
		t.Fatalf("MarkMissed: %v", err)
	}
	if len(missed) != 1 || missed[0] != all[0].ID {
		t.Fatalf("missed = %v, want [%s]", missed, all[0].ID)
	}
	firstInfo, err := s.OccurrenceInfo(all[0].ID)
	if err != nil {
		t.Fatalf("first info: %v", err)
	}
	if firstInfo.Status != impl.OccurrenceMissed {
		t.Fatalf("first status = %q, want missed", firstInfo.Status)
	}
	for _, occurrence := range all[1:] {
		info, err := s.OccurrenceInfo(occurrence.ID)
		if err != nil {
			t.Fatalf("later info: %v", err)
		}
		if info.Status != impl.OccurrencePending {
			t.Fatalf("later occurrence %q status = %q, want pending", occurrence.ID, info.Status)
		}
	}
	if err := s.Trigger(all[0].ID, t0.Add(40*time.Minute)); !errors.Is(err, impl.ErrOccurrenceNotPending) {
		t.Fatalf("Trigger missed err = %v, want ErrOccurrenceNotPending", err)
	}
	if err := s.Trigger(all[1].ID, t0.Add(90*time.Minute)); err != nil {
		t.Fatalf("Trigger pending: %v", err)
	}
}

func TestSnapshotRestoreKeepsTriggerCount(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0, t0.Add(time.Hour)})
	occurrences := mustGenerate(t, s, "R-1", t0.Add(2*time.Hour))
	firstTrigger := t0.Add(time.Minute)
	if err := s.Trigger(occurrences[0].ID, firstTrigger); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	restored := newReminderStore(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	count, err := restored.TriggerCount(occurrences[0].ID)
	if err != nil {
		t.Fatalf("restored TriggerCount: %v", err)
	}
	if count != 1 {
		t.Fatalf("restored trigger count = %d, want 1", count)
	}
	if err := restored.Trigger(occurrences[0].ID, t0.Add(20*time.Minute)); err != nil {
		t.Fatalf("restored Trigger: %v", err)
	}
	info, err := restored.OccurrenceInfo(occurrences[0].ID)
	if err != nil {
		t.Fatalf("restored OccurrenceInfo: %v", err)
	}
	if info.Status != impl.OccurrenceTriggered || !info.TriggeredAt.Equal(firstTrigger) {
		t.Fatalf("restored occurrence = %+v, want original trigger preserved", info)
	}
	count, err = restored.TriggerCount(occurrences[0].ID)
	if err != nil {
		t.Fatalf("restored TriggerCount after retrigger: %v", err)
	}
	if count != 1 {
		t.Fatalf("restored trigger count after retrigger = %d, want 1", count)
	}
}

func TestConcurrentTriggerOnlyAdvancesOnce(t *testing.T) {
	s := newReminderStore(t)
	t0 := reminderBase
	mustCreateReminder(t, s, "R-1", []time.Time{t0})
	occurrence := mustGenerate(t, s, "R-1", t0.Add(time.Hour))[0]
	const workers = 16
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errCh <- s.Trigger(occurrence.ID, t0.Add(time.Minute))
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent Trigger: %v", err)
		}
	}
	count, err := s.TriggerCount(occurrence.ID)
	if err != nil {
		t.Fatalf("TriggerCount: %v", err)
	}
	if count != 1 {
		t.Fatalf("trigger count = %d, want 1", count)
	}
	info, err := s.OccurrenceInfo(occurrence.ID)
	if err != nil {
		t.Fatalf("OccurrenceInfo: %v", err)
	}
	if info.Status != impl.OccurrenceTriggered {
		t.Fatalf("status = %q, want triggered", info.Status)
	}
}
