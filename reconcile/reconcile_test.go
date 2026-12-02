package reconcile

import "testing"

// TestReconciliationSurvivesRestart is the automated form of the two audit
// records: the quota ledger and the single escalation must be identical after
// snapshot/restore, and the eight-way concurrent trigger must yield one winner.
func TestReconciliationSurvivesRestart(t *testing.T) {
	report, err := Run()
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	before := report.Before
	after := report.After

	if before.TriggerSuccesses != 1 || before.TriggerAlreadyTriggered != 7 {
		t.Fatalf("concurrent trigger = %d success / %d already, want 1/7",
			before.TriggerSuccesses, before.TriggerAlreadyTriggered)
	}
	if before.EscalationCount != 1 || after.EscalationCount != 1 {
		t.Fatalf("escalation counts before=%d after=%d, want 1/1",
			before.EscalationCount, after.EscalationCount)
	}
	if before.PauseQuotaUsedMinutes != 180 {
		t.Errorf("quota used before = %.0f minutes, want 180", before.PauseQuotaUsedMinutes)
	}
	if after.PauseQuotaUsedMinutes != before.PauseQuotaUsedMinutes {
		t.Errorf("quota used after restart = %.0f, before = %.0f: quota rolled back",
			after.PauseQuotaUsedMinutes, before.PauseQuotaUsedMinutes)
	}
	if before.IntervalCount != 3 || after.IntervalCount != 3 {
		t.Errorf("interval counts before=%d after=%d, want 3/3", before.IntervalCount, after.IntervalCount)
	}
	if !report.Match || !after.RestartMatchesBefore {
		t.Fatalf("restart records do not match: %v", after.MatchDetails)
	}
	if before.State != "breached" || after.State != "breached" {
		t.Errorf("states before=%q after=%q, want breached/breached", before.State, after.State)
	}

	// The third interval was truncated at the quota-exhaustion boundary.
	third := before.PauseIntervals[2]
	if third.CountedMinutes != 30 {
		t.Errorf("interval #3 counted = %.0f minutes, want 30", third.CountedMinutes)
	}
	if len(third.WindowAttribution) != 1 || third.WindowAttribution[0].DeductionMinutes != 30 {
		t.Errorf("interval #3 attribution = %+v, want one 30-minute Monday afternoon hit", third.WindowAttribution)
	}
}
