// Package reconcile runs the end-to-end SLA accounting scenario used to produce
// the before-restart and after-restart reconciliation records. It is a
// deterministic, clock-fixed proof that the cumulative pause quota and the
// single escalation record survive snapshot/restore without rolling back.
package reconcile

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	impl "gsb/batch55-go-app-support-01"
)

const ticketID = "T-RECON-01"

// WindowHit attributes a slice of a pause interval to one work window.
type WindowHit struct {
	Weekday          string  `json:"weekday"`
	WindowStartUTC   string  `json:"window_start_utc"`
	WindowEndUTC     string  `json:"window_end_utc"`
	OverlapStartUTC  string  `json:"overlap_start_utc"`
	OverlapEndUTC    string  `json:"overlap_end_utc"`
	DeductionMinutes float64 `json:"deduction_minutes"`
}

// IntervalAudit is one pause interval with its per-window deduction trace.
type IntervalAudit struct {
	Index                  int         `json:"index"`
	Reason                 string      `json:"reason"`
	StartedAtUTC           time.Time   `json:"started_at_utc"`
	EndedAtUTC             time.Time   `json:"ended_at_utc"`
	Forced                 bool        `json:"forced"`
	CountedMinutes         float64     `json:"counted_minutes"`
	BusinessCoveredMinutes float64     `json:"business_covered_minutes"`
	OutsideCalendarMinutes float64     `json:"outside_calendar_minutes"`
	CloseNote              string      `json:"close_note,omitempty"`
	WindowAttribution      []WindowHit `json:"window_attribution"`
}

// EscalationAudit is the serialized escalation record.
type EscalationAudit struct {
	TicketID     string    `json:"ticket_id"`
	TriggeredAt  time.Time `json:"triggered_at_utc"`
	Acknowledged bool      `json:"acknowledged"`
}

// Record is one reconciliation snapshot (before or after restart).
type Record struct {
	Phase                      string            `json:"phase"`
	GeneratedAtUTC             time.Time         `json:"generated_at_utc"`
	TicketID                   string            `json:"ticket_id"`
	Team                       string            `json:"team"`
	State                      string            `json:"state"`
	ObservedAtUTC              time.Time         `json:"observed_at_utc"`
	ElapsedBusinessMinutes     float64           `json:"elapsed_business_minutes"`
	TargetBusinessMinutes      float64           `json:"target_business_minutes"`
	DeadlineUTC                time.Time         `json:"deadline_utc"`
	PauseQuotaLimitMinutes     float64           `json:"pause_quota_limit_minutes"`
	PauseQuotaUsedMinutes      float64           `json:"pause_quota_used_minutes"`
	PauseQuotaRemainingMinutes float64           `json:"pause_quota_remaining_minutes"`
	MaxPausePerIntervalMinutes float64           `json:"max_pause_per_interval_minutes"`
	MaxPauseIntervals          int               `json:"max_pause_intervals"`
	IntervalCount              int               `json:"pause_interval_count"`
	PauseIntervals             []IntervalAudit   `json:"pause_intervals"`
	EscalationCount            int               `json:"escalation_count"`
	Escalations                []EscalationAudit `json:"escalations"`
	ConcurrentTriggerCalls     int               `json:"concurrent_trigger_calls,omitempty"`
	TriggerSuccesses           int               `json:"trigger_successes,omitempty"`
	TriggerAlreadyTriggered    int               `json:"trigger_already_triggered,omitempty"`
	SnapshotSHA256             string            `json:"snapshot_sha256,omitempty"`
	SnapshotBytes              int               `json:"snapshot_bytes,omitempty"`
	RestartMatchesBefore       bool              `json:"restart_matches_before,omitempty"`
	MatchDetails               []string          `json:"match_details,omitempty"`
}

// Report bundles the two reconciliation records and the equality verdict.
type Report struct {
	Before  *Record `json:"before_restart"`
	After   *Record `json:"after_restart"`
	Match   bool    `json:"restart_consistent"`
	Summary string  `json:"summary"`
}

func utcDate(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
}

// DemoPolicy is a five-day calendar with a one-hour lunch break:
// 09:00-12:00 and 13:00-17:00 UTC, Monday through Friday.
func DemoPolicy() impl.SlaPolicy {
	windows := make([]impl.WorkWindow, 0, 10)
	for _, weekday := range []time.Weekday{
		time.Monday, time.Tuesday, time.Wednesday,
		time.Thursday, time.Friday,
	} {
		windows = append(windows,
			impl.WorkWindow{Weekday: weekday, StartMinute: 9 * 60, EndMinute: 12 * 60},
			impl.WorkWindow{Weekday: weekday, StartMinute: 13 * 60, EndMinute: 17 * 60},
		)
	}
	return impl.SlaPolicy{
		Target:              14 * time.Hour,
		Windows:             windows,
		MaxPausePerInterval: 2 * time.Hour,
		PauseQuota:          3 * time.Hour,
		MaxPauseIntervals:   6,
	}
}

// Run executes the scenario and returns the before/after restart records.
func Run() (*Report, error) {
	policy := DemoPolicy()
	timer := impl.NewSupportSlaTimer(ticketID, policy)

	start := utcDate(time.November, 30, 9, 0) // Monday 2026-11-30 09:00 UTC
	if err := timer.Start(start); err != nil {
		return nil, fmt.Errorf("start: %w", err)
	}

	mustPause := func(at time.Time, reason string) {
		if _, err := timer.Pause(at, reason); err != nil {
			panic(fmt.Sprintf("Pause(%s, %s): %v", at, reason, err))
		}
	}
	mustResume := func(at time.Time, forced bool) {
		if _, err := timer.Resume(at, forced); err != nil {
			panic(fmt.Sprintf("Resume(%s, forced=%v): %v", at, forced, err))
		}
	}

	// Pause #1: entirely inside the Monday morning window (90 min).
	mustPause(utcDate(time.November, 30, 10, 0), "waiting_customer_morning")
	mustResume(utcDate(time.November, 30, 11, 30), false)

	// Pause #2: spans the lunch break; only 13:00-14:00 is work time (60 min).
	mustPause(utcDate(time.November, 30, 12, 0), "waiting_customer_lunch")
	mustResume(utcDate(time.November, 30, 14, 0), false)

	// Pause #3: crosses the Monday evening boundary into Tuesday morning.
	// Remaining quota is 30 min, exactly the Monday 16:30-17:00 coverage, so
	// the interval is auto-closed at Monday 17:00 and the clock resumes.
	mustPause(utcDate(time.November, 30, 16, 30), "waiting_vendor_overnight")
	autoObserve := utcDate(time.December, 1, 9, 30) // Tuesday 09:30
	elapsedAtAuto, err := timer.Elapsed(autoObserve)
	if err != nil {
		return nil, fmt.Errorf("elapsed after quota exhaustion: %w", err)
	}
	if want := 4*time.Hour + 30*time.Minute; elapsedAtAuto != want {
		return nil, fmt.Errorf("elapsed after auto-resume = %v, want %v", elapsedAtAuto, want)
	}

	// Transfer does not touch timing, quota or history.
	transferAt := utcDate(time.December, 1, 9, 35)
	if err := timer.TransferTo("team-tier2-incident", transferAt); err != nil {
		return nil, fmt.Errorf("transfer: %w", err)
	}

	deadline, err := timer.Deadline()
	if err != nil {
		return nil, fmt.Errorf("deadline: %w", err)
	}
	wantDeadline := utcDate(time.December, 2, 12, 0) // Wednesday 2026-12-02 12:00 UTC
	if !deadline.Equal(wantDeadline) {
		return nil, fmt.Errorf("deadline = %s, want %s", deadline, wantDeadline)
	}

	// Eight concurrent callers hit the due instant together.
	const workers = 8
	var wg sync.WaitGroup
	callErrs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, callErrs[index] = timer.TriggerEscalation(deadline)
		}(i)
	}
	wg.Wait()

	successes, already := 0, 0
	for _, callErr := range callErrs {
		switch {
		case callErr == nil:
			successes++
		case errors.Is(callErr, impl.ErrEscalationAlreadyTriggered):
			already++
		default:
			return nil, fmt.Errorf("unexpected trigger error: %w", callErr)
		}
	}
	if successes != 1 || already != workers-1 {
		return nil, fmt.Errorf("concurrent trigger: success=%d already=%d, want 1/%d", successes, already, workers-1)
	}
	if records := timer.Escalations(); len(records) != 1 {
		return nil, fmt.Errorf("escalation records = %d, want 1", len(records))
	}

	elapsedAtDue, err := timer.Elapsed(deadline)
	if err != nil {
		return nil, fmt.Errorf("elapsed at due: %w", err)
	}
	if elapsedAtDue != policy.Target {
		return nil, fmt.Errorf("elapsed at deadline = %v, want target %v", elapsedAtDue, policy.Target)
	}

	snapshot, err := timer.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	sum := sha256.Sum256(snapshot)
	snapshotHash := hex.EncodeToString(sum[:])

	closeNotes := map[int]string{
		2: "quota exhausted at 2026-11-30T17:00:00Z; interval auto-closed at the exhaustion instant and the timer resumed",
	}

	before := buildRecord("before_restart", timer, policy, deadline, elapsedAtDue,
		workers, successes, already, len(snapshot), snapshotHash, closeNotes)

	// Simulate a process restart: a brand-new timer restores the bytes.
	restored := impl.NewSupportSlaTimer("", impl.SlaPolicy{})
	if err := restored.Restore(snapshot); err != nil {
		return nil, fmt.Errorf("restore: %w", err)
	}
	afterElapsed, err := restored.Elapsed(deadline)
	if err != nil {
		return nil, fmt.Errorf("restored elapsed: %w", err)
	}
	afterDeadline, err := restored.Deadline()
	if err != nil {
		return nil, fmt.Errorf("restored deadline: %w", err)
	}

	after := buildRecord("after_restart", restored, policy, afterDeadline, afterElapsed,
		0, 0, 0, 0, "", map[int]string{})
	after.RestartMatchesBefore = true

	matchDetails := compareRecords(before, after)
	after.MatchDetails = matchDetails
	match := len(matchDetails) == 0
	if !match {
		after.RestartMatchesBefore = false
	}

	report := &Report{
		Before: before,
		After:  after,
		Match:  match,
		Summary: fmt.Sprintf(
			"quota used %.0f minutes before/after restart; escalation records %d/%d; concurrent trigger winner=%d losers=%d; restart consistent=%v",
			before.PauseQuotaUsedMinutes, before.EscalationCount, after.EscalationCount,
			successes, already, match),
	}
	return report, nil
}

func buildRecord(phase string, timer *impl.SupportSlaTimer, policy impl.SlaPolicy,
	observedAt time.Time, elapsed time.Duration,
	calls, successes, already, snapshotBytes int, snapshotHash string,
	closeNotes map[int]string) *Record {
	history := timer.PauseHistory()
	intervals := make([]IntervalAudit, 0, len(history))
	for i, interval := range history {
		note := closeNotes[i]
		intervals = append(intervals, attributeInterval(i, interval, policy, note))
	}

	escalations := timer.Escalations()
	escAudits := make([]EscalationAudit, 0, len(escalations))
	for _, record := range escalations {
		escAudits = append(escAudits, EscalationAudit{
			TicketID:     record.TicketID,
			TriggeredAt:  record.TriggeredAt.UTC(),
			Acknowledged: record.Acknowledged,
		})
	}

	quotaUsed := timer.PauseQuotaUsed()
	return &Record{
		Phase:                      phase,
		GeneratedAtUTC:             time.Now().UTC(),
		TicketID:                   timerTicketID(timer),
		Team:                       timer.AssignedTeam(),
		State:                      string(timer.State()),
		ObservedAtUTC:              observedAt.UTC(),
		ElapsedBusinessMinutes:     minutes(elapsed),
		TargetBusinessMinutes:      minutes(policy.Target),
		DeadlineUTC:                observedAt,
		PauseQuotaLimitMinutes:     minutes(policy.PauseQuota),
		PauseQuotaUsedMinutes:      minutes(quotaUsed),
		PauseQuotaRemainingMinutes: minutes(policy.PauseQuota - quotaUsed),
		MaxPausePerIntervalMinutes: minutes(policy.MaxPausePerInterval),
		MaxPauseIntervals:          policy.MaxPauseIntervals,
		IntervalCount:              len(history),
		PauseIntervals:             intervals,
		EscalationCount:            len(escalations),
		Escalations:                escAudits,
		ConcurrentTriggerCalls:     calls,
		TriggerSuccesses:           successes,
		TriggerAlreadyTriggered:    already,
		SnapshotSHA256:             snapshotHash,
		SnapshotBytes:              snapshotBytes,
	}
}

func timerTicketID(timer *impl.SupportSlaTimer) string {
	// TicketID is part of every escalation record; fall back to the known id.
	if records := timer.Escalations(); len(records) > 0 {
		return records[0].TicketID
	}
	return ticketID
}

func compareRecords(before, after *Record) []string {
	var details []string
	if before.TicketID != after.TicketID {
		details = append(details, fmt.Sprintf("ticket_id %q != %q", before.TicketID, after.TicketID))
	}
	if before.Team != after.Team {
		details = append(details, fmt.Sprintf("team %q != %q", before.Team, after.Team))
	}
	if before.State != after.State {
		details = append(details, fmt.Sprintf("state %q != %q", before.State, after.State))
	}
	if before.ElapsedBusinessMinutes != after.ElapsedBusinessMinutes {
		details = append(details, "elapsed minutes differ")
	}
	if !before.DeadlineUTC.Equal(after.DeadlineUTC) {
		details = append(details, "deadline differs")
	}
	if before.PauseQuotaUsedMinutes != after.PauseQuotaUsedMinutes {
		details = append(details, fmt.Sprintf("quota used %.1f != %.1f", before.PauseQuotaUsedMinutes, after.PauseQuotaUsedMinutes))
	}
	if before.IntervalCount != after.IntervalCount {
		details = append(details, "pause interval count differs")
	}
	for i := 0; i < len(before.PauseIntervals) && i < len(after.PauseIntervals); i++ {
		b, a := before.PauseIntervals[i], after.PauseIntervals[i]
		if !b.StartedAtUTC.Equal(a.StartedAtUTC) || !b.EndedAtUTC.Equal(a.EndedAtUTC) ||
			b.CountedMinutes != a.CountedMinutes || b.Reason != a.Reason || b.Forced != a.Forced {
			details = append(details, fmt.Sprintf("interval #%d differs after restore", i))
		}
	}
	if before.EscalationCount != after.EscalationCount {
		details = append(details, fmt.Sprintf("escalation count %d != %d", before.EscalationCount, after.EscalationCount))
	}
	for i := 0; i < len(before.Escalations) && i < len(after.Escalations); i++ {
		b, a := before.Escalations[i], after.Escalations[i]
		if b.TicketID != a.TicketID || !b.TriggeredAt.Equal(a.TriggeredAt) || b.Acknowledged != a.Acknowledged {
			details = append(details, fmt.Sprintf("escalation #%d differs after restore", i))
		}
	}
	return details
}

func attributeInterval(index int, interval impl.PauseInterval, policy impl.SlaPolicy, note string) IntervalAudit {
	start := interval.StartedAt.UTC()
	end := interval.EndedAt.UTC()
	hits := make([]WindowHit, 0)
	var covered time.Duration

	day := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	lastDay := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	for !day.After(lastDay) {
		for _, window := range policy.Windows {
			if window.Weekday != day.Weekday() || window.EndMinute <= window.StartMinute {
				continue
			}
			ws := day.Add(time.Duration(window.StartMinute) * time.Minute)
			we := day.Add(time.Duration(window.EndMinute) * time.Minute)
			lo := start
			if ws.After(lo) {
				lo = ws
			}
			hi := end
			if we.Before(hi) {
				hi = we
			}
			if hi.After(lo) {
				overlap := hi.Sub(lo)
				covered += overlap
				hits = append(hits, WindowHit{
					Weekday:          day.Weekday().String(),
					WindowStartUTC:   clockLabel(window.StartMinute),
					WindowEndUTC:     clockLabel(window.EndMinute),
					OverlapStartUTC:  lo.Format("2006-01-02T15:04:05Z07:00"),
					OverlapEndUTC:    hi.Format("2006-01-02T15:04:05Z07:00"),
					DeductionMinutes: minutes(overlap),
				})
			}
		}
		day = day.AddDate(0, 0, 1)
	}

	wall := end.Sub(start)
	outside := wall - covered
	if outside < 0 {
		outside = 0
	}
	return IntervalAudit{
		Index:                  index,
		Reason:                 interval.Reason,
		StartedAtUTC:           start,
		EndedAtUTC:             end,
		Forced:                 interval.Forced,
		CountedMinutes:         minutes(interval.Counted),
		BusinessCoveredMinutes: minutes(covered),
		OutsideCalendarMinutes: minutes(outside),
		CloseNote:              note,
		WindowAttribution:      hits,
	}
}

func minutes(d time.Duration) float64 {
	return d.Minutes()
}

func clockLabel(minuteOfDay int) string {
	return fmt.Sprintf("%02d:%02d", minuteOfDay/60, minuteOfDay%60)
}
