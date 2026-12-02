package task

import (
	"errors"
	"testing"
	"time"
)

func extraPolicy() SlaPolicy {
	windows := []WorkWindow{
		{Weekday: time.Monday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Tuesday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Wednesday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Thursday, StartMinute: 9 * 60, EndMinute: 17 * 60},
		{Weekday: time.Friday, StartMinute: 9 * 60, EndMinute: 17 * 60},
	}
	return SlaPolicy{
		Target:              8 * time.Hour,
		Windows:             windows,
		MaxPausePerInterval: time.Hour,
		PauseQuota:          4 * time.Hour,
		MaxPauseIntervals:   5,
	}
}

func utcTime(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
}

func cstTime(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2026, month, day, hour, minute, 0, 0, time.FixedZone("CST+8", 8*3600))
}

// TestEndpointsInDifferentZonesAreSameTimeline proves endpoints carrying
// different locations are normalized before window comparison: 09:00 UTC and
// 17:00 CST are the same instant and must yield identical Elapsed values.
func TestEndpointsInDifferentZonesAreSameTimeline(t *testing.T) {
	utcTimer := NewSupportSlaTimer("TZ-UTC", extraPolicy())
	if err := utcTimer.Start(utcTime(time.November, 30, 9, 0)); err != nil {
		t.Fatal(err)
	}
	utcElapsed, err := utcTimer.Elapsed(utcTime(time.November, 30, 10, 30))
	if err != nil {
		t.Fatal(err)
	}

	cstTimer := NewSupportSlaTimer("TZ-CST", extraPolicy())
	if err := cstTimer.Start(cstTime(time.November, 30, 17, 0)); err != nil { // 09:00 UTC
		t.Fatal(err)
	}
	cstElapsed, err := cstTimer.Elapsed(cstTime(time.November, 30, 18, 30)) // 10:30 UTC
	if err != nil {
		t.Fatal(err)
	}

	if utcElapsed != 90*time.Minute || cstElapsed != 90*time.Minute {
		t.Fatalf("elapsed utc=%v cst=%v, want 90m/90m", utcElapsed, cstElapsed)
	}

	utcDeadline, err := utcTimer.Deadline()
	if err != nil {
		t.Fatal(err)
	}
	cstDeadline, err := cstTimer.Deadline()
	if err != nil {
		t.Fatal(err)
	}
	if !utcDeadline.Equal(cstDeadline) {
		t.Fatalf("deadline utc=%s cst=%s not the same instant", utcDeadline, cstDeadline)
	}
}

// TestTransferPreservesTimingAndHistory verifies transfer changes only ownership.
func TestTransferPreservesTimingAndHistory(t *testing.T) {
	timer := NewSupportSlaTimer("T-TRANSFER", extraPolicy())
	if err := timer.Start(utcTime(time.November, 30, 9, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := timer.Pause(utcTime(time.November, 30, 10, 0), "waiting_customer"); err != nil {
		t.Fatal(err)
	}
	if _, err := timer.Resume(utcTime(time.November, 30, 11, 0), false); err != nil {
		t.Fatal(err)
	}

	if err := timer.TransferTo("team-alpha", utcTime(time.November, 30, 11, 30)); err != nil {
		t.Fatal(err)
	}
	if got := timer.AssignedTeam(); got != "team-alpha" {
		t.Errorf("AssignedTeam() = %q, want team-alpha", got)
	}
	if used := timer.PauseQuotaUsed(); used != time.Hour {
		t.Errorf("PauseQuotaUsed() after transfer = %v, want 1h", used)
	}
	if history := timer.PauseHistory(); len(history) != 1 {
		t.Fatalf("PauseHistory() len = %d, want 1", len(history))
	}
	elapsed, err := timer.Elapsed(utcTime(time.November, 30, 12, 0))
	if err != nil {
		t.Fatal(err)
	}
	if want := 2 * time.Hour; elapsed != want {
		t.Errorf("Elapsed() after transfer = %v, want %v", elapsed, want)
	}

	if err := timer.TransferTo("team-beta", utcTime(time.November, 30, 12, 0)); err != nil {
		t.Fatal(err)
	}
	if got := timer.AssignedTeam(); got != "team-beta" {
		t.Errorf("AssignedTeam() = %q, want team-beta", got)
	}
	if used := timer.PauseQuotaUsed(); used != time.Hour {
		t.Errorf("PauseQuotaUsed() after second transfer = %v, want 1h (no regrowth)", used)
	}
	if history := timer.PauseHistory(); len(history) != 1 {
		t.Fatalf("PauseHistory() after second transfer len = %d, want 1", len(history))
	}
}

// TestPauseQuotaGateAfterExhaustion checks that once the fixed quota is spent,
// new pauses are rejected with ErrPauseQuotaExhausted.
func TestPauseQuotaGateAfterExhaustion(t *testing.T) {
	policy := extraPolicy()
	policy.PauseQuota = 10 * time.Minute
	policy.MaxPausePerInterval = time.Hour
	timer := NewSupportSlaTimer("T-QUOTA-GATE", policy)
	if err := timer.Start(utcTime(time.November, 30, 9, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := timer.Pause(utcTime(time.November, 30, 9, 0), "wait"); err != nil {
		t.Fatal(err)
	}
	if _, err := timer.Resume(utcTime(time.November, 30, 9, 10), false); err != nil {
		t.Fatal(err)
	}
	if timer.PauseQuotaUsed() != 10*time.Minute {
		t.Fatalf("quota used = %v, want 10m", timer.PauseQuotaUsed())
	}
	_, err := timer.Pause(utcTime(time.November, 30, 9, 20), "again")
	if !errors.Is(err, ErrPauseQuotaExhausted) {
		t.Fatalf("second Pause after quota = %v, want ErrPauseQuotaExhausted", err)
	}
	if len(timer.PauseHistory()) != 1 {
		t.Fatalf("history len = %d, want 1 (rejected pause not recorded)", len(timer.PauseHistory()))
	}
}

// TestAcknowledgeEscalation is a small smoke test for the record helper.
func TestAcknowledgeEscalation(t *testing.T) {
	policy := extraPolicy()
	policy.Target = time.Hour
	timer := NewSupportSlaTimer("T-ACK", policy)
	if err := timer.Start(utcTime(time.November, 30, 9, 0)); err != nil {
		t.Fatal(err)
	}
	record, err := timer.TriggerEscalation(utcTime(time.November, 30, 10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if record.Acknowledged {
		t.Fatal("new escalation should not be acknowledged")
	}
	if err := timer.AcknowledgeEscalation(utcTime(time.November, 30, 10, 5)); err != nil {
		t.Fatal(err)
	}
	records := timer.Escalations()
	if len(records) != 1 || !records[0].Acknowledged {
		t.Fatalf("escalations after ack = %+v", records)
	}
}
