package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-01"
)

func supportPolicy() impl.SlaPolicy {
	windows := []impl.WorkWindow{
		{Weekday: time.Monday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Tuesday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Wednesday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Thursday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Friday, StartMinute: 9 * 60, EndMinute: 17 * 60},
	}
	return impl.SlaPolicy{
		Target:              8 * time.Hour,
		Windows:             windows,
		MaxPausePerInterval: time.Hour,
		PauseQuota:          4 * time.Hour,
		MaxPauseIntervals:   5,
	}
}

func supportTime(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
}

func mustStart(t *testing.T, timer *impl.SupportSlaTimer, at time.Time) {
	t.Helper()
	if err := timer.Start(at); err != nil {
		t.Fatalf("Start(%v) error = %v", at, err)
	}
}

func TestElapsedWithinBusinessWindow(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-1", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))

	got, err := timer.Elapsed(supportTime(time.November, 30, 10, 30))
	if err != nil {
		t.Fatalf("Elapsed() error = %v", err)
	}
	if want := 90 * time.Minute; got != want {
		t.Errorf("Elapsed() = %v, want %v", got, want)
	}
	if timer.State() != impl.SlaRunning {
		t.Errorf("State() = %q, want %q", timer.State(), impl.SlaRunning)
	}
}

func TestElapsedSkipsTimeOutsideBusinessHours(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-2", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 27, 16, 0))

	got, err := timer.Elapsed(supportTime(time.November, 30, 10, 0))
	if err != nil {
		t.Fatalf("Elapsed() error = %v", err)
	}
	if want := 2 * time.Hour; got != want {
		t.Errorf("Elapsed() across weekend = %v, want %v", got, want)
	}
}

func TestPauseIntervalIsDeductedFromElapsed(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-3", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))

	interval, err := timer.Pause(supportTime(time.November, 30, 10, 0), "waiting_customer")
	if err != nil {
		t.Fatalf("Pause() error = %v", err)
	}
	if interval.Reason != "waiting_customer" {
		t.Errorf("Pause reason = %q, want waiting_customer", interval.Reason)
	}
	if _, err := timer.Resume(supportTime(time.November, 30, 11, 0), false); err != nil {
		t.Fatalf("Resume() error = %v", err)
	}

	got, err := timer.Elapsed(supportTime(time.November, 30, 12, 0))
	if err != nil {
		t.Fatalf("Elapsed() error = %v", err)
	}
	if want := 2 * time.Hour; got != want {
		t.Errorf("Elapsed() with one hour paused = %v, want %v", got, want)
	}
	if used := timer.PauseQuotaUsed(); used != time.Hour {
		t.Errorf("PauseQuotaUsed() = %v, want %v", used, time.Hour)
	}
}

func TestPauseResumeStateSequence(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-4", supportPolicy())
	if got := timer.State(); got != impl.SlaNotStarted {
		t.Fatalf("initial State() = %q, want %q", got, impl.SlaNotStarted)
	}
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if got := timer.State(); got != impl.SlaRunning {
		t.Fatalf("State() after Start = %q, want %q", got, impl.SlaRunning)
	}
	if _, err := timer.Pause(supportTime(time.November, 30, 10, 0), "waiting_customer"); err != nil {
		t.Fatalf("Pause() error = %v", err)
	}
	if got := timer.State(); got != impl.SlaPaused {
		t.Fatalf("State() after Pause = %q, want %q", got, impl.SlaPaused)
	}
	if _, err := timer.Resume(supportTime(time.November, 30, 11, 0), false); err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	if got := timer.State(); got != impl.SlaResumed {
		t.Fatalf("State() after Resume = %q, want %q", got, impl.SlaResumed)
	}
	if _, err := timer.Pause(supportTime(time.November, 30, 11, 30), "waiting_vendor"); err != nil {
		t.Fatalf("second Pause() error = %v", err)
	}
	if got := timer.State(); got != impl.SlaPaused {
		t.Fatalf("State() after second Pause = %q, want %q", got, impl.SlaPaused)
	}
}

func TestOverlappingPauseIsRejected(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-5", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if _, err := timer.Pause(supportTime(time.November, 30, 10, 0), "waiting_customer"); err != nil {
		t.Fatalf("first Pause() error = %v", err)
	}
	if _, err := timer.Pause(supportTime(time.November, 30, 10, 10), "waiting_vendor"); !errors.Is(err, impl.ErrPauseOverlap) {
		t.Fatalf("second Pause() error = %v, want ErrPauseOverlap", err)
	}
	if got := len(timer.PauseHistory()); got != 1 {
		t.Errorf("PauseHistory() length = %d, want 1", got)
	}
}

func TestPausePerIntervalCap(t *testing.T) {
	policy := supportPolicy()
	policy.MaxPausePerInterval = 15 * time.Minute
	policy.PauseQuota = 60 * time.Minute
	timer := impl.NewSupportSlaTimer("T-6", policy)
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if _, err := timer.Pause(supportTime(time.November, 30, 10, 0), "waiting_customer"); err != nil {
		t.Fatalf("Pause() error = %v", err)
	}
	interval, err := timer.Resume(supportTime(time.November, 30, 11, 0), false)
	if err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	if want := 15 * time.Minute; interval.Counted != want {
		t.Errorf("Counted = %v, want %v", interval.Counted, want)
	}
	got, err := timer.Elapsed(supportTime(time.November, 30, 12, 0))
	if err != nil {
		t.Fatalf("Elapsed() error = %v", err)
	}
	if want := 2 * time.Hour; got != want {
		t.Errorf("Elapsed() = %v, want %v", got, want)
	}
}

func TestPauseQuotaExhaustionResumesTimer(t *testing.T) {
	policy := supportPolicy()
	policy.MaxPausePerInterval = time.Hour
	policy.PauseQuota = 30 * time.Minute
	timer := impl.NewSupportSlaTimer("T-7", policy)
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))

	if _, err := timer.Pause(supportTime(time.November, 30, 9, 0), "waiting_customer"); err != nil {
		t.Fatalf("first Pause() error = %v", err)
	}
	first, err := timer.Resume(supportTime(time.November, 30, 9, 20), false)
	if err != nil {
		t.Fatalf("first Resume() error = %v", err)
	}
	if want := 20 * time.Minute; first.Counted != want {
		t.Fatalf("first Counted = %v, want %v", first.Counted, want)
	}

	if _, err := timer.Pause(supportTime(time.November, 30, 9, 20), "waiting_vendor"); err != nil {
		t.Fatalf("second Pause() error = %v", err)
	}
	got, err := timer.Elapsed(supportTime(time.November, 30, 10, 0))
	if err != nil {
		t.Fatalf("Elapsed() error = %v", err)
	}
	if want := 30 * time.Minute; got != want {
		t.Errorf("Elapsed() after quota exhaustion = %v, want %v", got, want)
	}
	if timer.State() != impl.SlaRunning {
		t.Errorf("State() after quota exhaustion = %q, want %q", timer.State(), impl.SlaRunning)
	}
	if used := timer.PauseQuotaUsed(); used != 30*time.Minute {
		t.Errorf("PauseQuotaUsed() = %v, want %v", used, 30*time.Minute)
	}
	history := timer.PauseHistory()
	if len(history) != 2 {
		t.Fatalf("PauseHistory() length = %d, want 2", len(history))
	}
	if want := 10 * time.Minute; history[1].Counted != want {
		t.Errorf("second Counted = %v, want %v", history[1].Counted, want)
	}
	if want := supportTime(time.November, 30, 9, 30); !history[1].EndedAt.Equal(want) {
		t.Errorf("second pause End = %v, want %v", history[1].EndedAt, want)
	}
}

func TestDeadlineExtendsByCountedPause(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-8", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if _, err := timer.Pause(supportTime(time.November, 30, 9, 0), "waiting_customer"); err != nil {
		t.Fatalf("Pause() error = %v", err)
	}
	if _, err := timer.Resume(supportTime(time.November, 30, 10, 0), false); err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	got, err := timer.Deadline()
	if err != nil {
		t.Fatalf("Deadline() error = %v", err)
	}
	want := supportTime(time.December, 1, 10, 0)
	if !got.Equal(want) {
		t.Errorf("Deadline() = %v, want %v", got, want)
	}
}

func TestDeadlineSkipsNonBusinessDays(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-9", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 27, 13, 0))
	got, err := timer.Deadline()
	if err != nil {
		t.Fatalf("Deadline() error = %v", err)
	}
	want := supportTime(time.November, 30, 13, 0)
	if !got.Equal(want) {
		t.Errorf("Deadline() = %v, want %v", got, want)
	}
}

func TestEscalationTriggersOnlyOnce(t *testing.T) {
	policy := supportPolicy()
	policy.Target = time.Hour
	timer := impl.NewSupportSlaTimer("T-10", policy)
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))

	record, err := timer.TriggerEscalation(supportTime(time.November, 30, 10, 0))
	if err != nil {
		t.Fatalf("TriggerEscalation() error = %v", err)
	}
	if record.TicketID != "T-10" {
		t.Errorf("escalation TicketID = %q, want T-10", record.TicketID)
	}
	if timer.State() != impl.SlaBreached {
		t.Errorf("State() after escalation = %q, want %q", timer.State(), impl.SlaBreached)
	}
	if _, err := timer.TriggerEscalation(supportTime(time.November, 30, 10, 30)); !errors.Is(err, impl.ErrEscalationAlreadyTriggered) {
		t.Fatalf("second TriggerEscalation() error = %v, want ErrEscalationAlreadyTriggered", err)
	}
	if got := len(timer.Escalations()); got != 1 {
		t.Errorf("Escalations() length = %d, want 1", got)
	}
}

func TestEscalationBeforeDueIsRejected(t *testing.T) {
	policy := supportPolicy()
	policy.Target = time.Hour
	timer := impl.NewSupportSlaTimer("T-11", policy)
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if _, err := timer.TriggerEscalation(supportTime(time.November, 30, 9, 30)); !errors.Is(err, impl.ErrEscalationNotDue) {
		t.Fatalf("TriggerEscalation() error = %v, want ErrEscalationNotDue", err)
	}
	if timer.State() != impl.SlaRunning {
		t.Errorf("State() = %q, want %q", timer.State(), impl.SlaRunning)
	}
}

func TestConcurrentEscalationProducesOneRecord(t *testing.T) {
	policy := supportPolicy()
	policy.Target = time.Hour
	timer := impl.NewSupportSlaTimer("T-12", policy)
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	at := supportTime(time.November, 30, 10, 0)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = timer.TriggerEscalation(at)
		}(i)
	}
	wg.Wait()

	success := 0
	already := 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrEscalationAlreadyTriggered):
			already++
		}
	}
	if success != 1 {
		t.Errorf("successful escalations = %d, want 1", success)
	}
	if already != workers-1 {
		t.Errorf("already-triggered errors = %d, want %d", already, workers-1)
	}
	if got := len(timer.Escalations()); got != 1 {
		t.Errorf("Escalations() length = %d, want 1", got)
	}
}

func TestSnapshotRestoreKeepsPauseAndElapsed(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-13", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if _, err := timer.Pause(supportTime(time.November, 30, 10, 0), "waiting_customer"); err != nil {
		t.Fatalf("Pause() error = %v", err)
	}
	data, err := timer.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}

	restored := impl.NewSupportSlaTimer("", impl.SlaPolicy{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}
	if got := restored.State(); got != impl.SlaPaused {
		t.Fatalf("restored State() = %q, want %q", got, impl.SlaPaused)
	}
	if _, err := restored.Resume(supportTime(time.November, 30, 11, 0), false); err != nil {
		t.Fatalf("Resume() after restore error = %v", err)
	}
	got, err := restored.Elapsed(supportTime(time.November, 30, 12, 0))
	if err != nil {
		t.Fatalf("Elapsed() after restore error = %v", err)
	}
	if want := 2 * time.Hour; got != want {
		t.Errorf("Elapsed() after restore = %v, want %v", got, want)
	}
}

func TestPauseIntervalLimitReached(t *testing.T) {
	policy := supportPolicy()
	policy.MaxPauseIntervals = 2
	timer := impl.NewSupportSlaTimer("T-14", policy)
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if _, err := timer.Pause(supportTime(time.November, 30, 9, 10), "waiting_customer"); err != nil {
		t.Fatalf("first Pause() error = %v", err)
	}
	if _, err := timer.Resume(supportTime(time.November, 30, 9, 20), false); err != nil {
		t.Fatalf("first Resume() error = %v", err)
	}
	if _, err := timer.Pause(supportTime(time.November, 30, 9, 30), "waiting_vendor"); err != nil {
		t.Fatalf("second Pause() error = %v", err)
	}
	if _, err := timer.Resume(supportTime(time.November, 30, 9, 40), false); err != nil {
		t.Fatalf("second Resume() error = %v", err)
	}
	if _, err := timer.Pause(supportTime(time.November, 30, 9, 50), "waiting_customer"); !errors.Is(err, impl.ErrPauseLimitReached) {
		t.Fatalf("third Pause() error = %v, want ErrPauseLimitReached", err)
	}
	if got := len(timer.PauseHistory()); got != 2 {
		t.Errorf("PauseHistory() length = %d, want 2", got)
	}
}

func TestForcedResumeKeepsPauseHistory(t *testing.T) {
	timer := impl.NewSupportSlaTimer("T-15", supportPolicy())
	mustStart(t, timer, supportTime(time.November, 30, 9, 0))
	if _, err := timer.Pause(supportTime(time.November, 30, 10, 0), "waiting_customer"); err != nil {
		t.Fatalf("Pause() error = %v", err)
	}
	interval, err := timer.Resume(supportTime(time.November, 30, 10, 20), true)
	if err != nil {
		t.Fatalf("forced Resume() error = %v", err)
	}
	if !interval.Forced {
		t.Error("forced resume interval.Forced = false, want true")
	}
	if want := supportTime(time.November, 30, 10, 20); !interval.EndedAt.Equal(want) {
		t.Errorf("ended at %v, want %v", interval.EndedAt, want)
	}
	if want := 20 * time.Minute; interval.Counted != want {
		t.Errorf("Counted = %v, want %v", interval.Counted, want)
	}
	history := timer.PauseHistory()
	if len(history) != 1 {
		t.Fatalf("PauseHistory() length = %d, want 1", len(history))
	}
	if !history[0].Forced {
		t.Error("history entry was not preserved as a forced resume")
	}
	if used := timer.PauseQuotaUsed(); used != 20*time.Minute {
		t.Errorf("PauseQuotaUsed() = %v, want %v", used, 20*time.Minute)
	}
}
