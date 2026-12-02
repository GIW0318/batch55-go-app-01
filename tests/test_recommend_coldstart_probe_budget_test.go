package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-recommend-03"
)

var probeBaseTime = time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)

func defaultProbeConfig() impl.ProbeConfig {
	return impl.ProbeConfig{
		DailyProbeBudget:  6,
		PerTagDailyLimit:  2,
		SessionGap:        time.Hour,
		ExcludeCooldown:   30 * 24 * time.Hour,
		AnnualSelectLimit: 1,
		ProbeTTL:          24 * time.Hour,
	}
}

func newProbeTest(t *testing.T, cfg impl.ProbeConfig) *impl.RecommendColdstartProbeBudget {
	t.Helper()
	store := impl.NewRecommendColdstartProbeBudget(cfg)
	store.SetNow(probeBaseTime)
	return store
}

func issueProbe(t *testing.T, store *impl.RecommendColdstartProbeBudget, userID, tag, objectID, sessionID string) impl.Probe {
	t.Helper()
	probe, err := store.IssueProbe(userID, tag, objectID, sessionID)
	if err != nil {
		t.Fatalf("IssueProbe(%q,%q) failed: %v", userID, tag, err)
	}
	return probe
}

func exposeProbe(t *testing.T, store *impl.RecommendColdstartProbeBudget, probeID string) impl.Probe {
	t.Helper()
	probe, err := store.RecordExposure(probeID)
	if err != nil {
		t.Fatalf("RecordExposure(%q) failed: %v", probeID, err)
	}
	return probe
}

func recordFeedback(t *testing.T, store *impl.RecommendColdstartProbeBudget, probeID, sessionID string, positive bool) impl.TagEvidence {
	t.Helper()
	evidence, err := store.RecordFeedback(probeID, sessionID, positive)
	if err != nil {
		t.Fatalf("RecordFeedback(%q) failed: %v", probeID, err)
	}
	return evidence
}

func evidenceState(t *testing.T, store *impl.RecommendColdstartProbeBudget, userID, tag string) impl.TagEvidence {
	t.Helper()
	evidence, ok := store.EvidenceState(userID, tag)
	if !ok {
		t.Fatalf("EvidenceState(%q,%q) not found", userID, tag)
	}
	return evidence
}

func TestIssueProbeConsumesDailyBudget(t *testing.T) {
	cfg := defaultProbeConfig()
	cfg.DailyProbeBudget = 3
	cfg.PerTagDailyLimit = 3
	store := newProbeTest(t, cfg)
	issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	issueProbe(t, store, "user-1", "tag-b", "object-2", "session-1")
	issueProbe(t, store, "user-1", "tag-c", "object-3", "session-1")
	snapshot, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if snapshot.DailyUsed != 3 {
		t.Fatalf("daily used = %d, want 3", snapshot.DailyUsed)
	}
	if _, err := store.IssueProbe("user-1", "tag-d", "object-4", "session-1"); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("fourth probe error = %v, want ErrBudgetExhausted", err)
	}
	store.SetNow(probeBaseTime.Add(24 * time.Hour))
	issueProbe(t, store, "user-1", "tag-d", "object-4", "session-1")
}

func TestIssueProbePerTagDailyLimit(t *testing.T) {
	cfg := defaultProbeConfig()
	store := newProbeTest(t, cfg)
	issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	issueProbe(t, store, "user-1", "tag-a", "object-2", "session-2")
	if _, err := store.IssueProbe("user-1", "tag-a", "object-3", "session-3"); !errors.Is(err, impl.ErrTagBudgetExhausted) {
		t.Fatalf("third probe for tag error = %v, want ErrTagBudgetExhausted", err)
	}
	issueProbe(t, store, "user-1", "tag-b", "object-4", "session-1")
	snapshot, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if snapshot.DailyUsed != 3 || len(snapshot.Probes) != 3 {
		t.Fatalf("snapshot = %+v, want 3 used and 3 probes", snapshot)
	}
}

func TestIssueProbeValidatesArguments(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	cases := []struct {
		user, tag, object, session string
	}{
		{"", "tag-a", "object-1", "session-1"},
		{"user-1", "", "object-1", "session-1"},
		{"user-1", "tag-a", "", "session-1"},
		{"user-1", "tag-a", "object-1", ""},
	}
	for _, tc := range cases {
		if _, err := store.IssueProbe(tc.user, tc.tag, tc.object, tc.session); !errors.Is(err, impl.ErrInvalidProbe) {
			t.Fatalf("IssueProbe(%q,%q,%q,%q) error = %v, want ErrInvalidProbe", tc.user, tc.tag, tc.object, tc.session, err)
		}
	}
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	if probe.State != impl.ProbeDispatched {
		t.Fatalf("probe state = %q, want dispatched", probe.State)
	}
	if !probe.ExpiresAt.Equal(probeBaseTime.Add(24 * time.Hour)) {
		t.Fatalf("expires at = %v, want %v", probe.ExpiresAt, probeBaseTime.Add(24*time.Hour))
	}
}

func TestRecordExposureTransitions(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposed := exposeProbe(t, store, probe.ProbeID)
	if exposed.State != impl.ProbeExposed {
		t.Fatalf("exposed state = %q, want exposed", exposed.State)
	}
	if _, err := store.RecordExposure(probe.ProbeID); !errors.Is(err, impl.ErrProbeState) {
		t.Fatalf("second exposure error = %v, want ErrProbeState", err)
	}
	other := issueProbe(t, store, "user-1", "tag-b", "object-2", "session-1")
	if _, err := store.RecordFeedback(other.ProbeID, "session-1", true); !errors.Is(err, impl.ErrProbeState) {
		t.Fatalf("feedback before exposure error = %v, want ErrProbeState", err)
	}
}

func TestWeakPositiveFeedbackStaysProbing(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, probe.ProbeID)
	evidence := recordFeedback(t, store, probe.ProbeID, "session-1", true)
	if evidence.State != impl.TagProbing || evidence.Weak != 1 || evidence.Positive != 1 {
		t.Fatalf("evidence = %+v, want probing with weak 1 positive 1", evidence)
	}
	if evidence.UserID != "user-1" || evidence.Tag != "tag-a" || evidence.Negative != 0 {
		t.Fatalf("evidence = %+v, want user-1/tag-a without negative evidence", evidence)
	}
	if !evidence.ConfirmedAt.IsZero() {
		t.Fatalf("confirmed at = %v, want zero", evidence.ConfirmedAt)
	}
	snapshot, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if snapshot.DailyUsed != 1 || len(snapshot.Probes) != 1 {
		t.Fatalf("snapshot = %+v, want one probe and daily used 1", snapshot)
	}
}

func TestNegativeFeedbackOnlyAddsNegative(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, probe.ProbeID)
	evidence := recordFeedback(t, store, probe.ProbeID, "session-1", false)
	if evidence.State == impl.TagConfirmed || !evidence.ConfirmedAt.IsZero() {
		t.Fatalf("evidence = %+v, want an unconfirmed tag after negative feedback", evidence)
	}
	if evidence.Weak != 0 || evidence.Positive != 0 || evidence.Negative != 1 {
		t.Fatalf("evidence = %+v, want weak 0 positive 0 negative 1", evidence)
	}
	if _, err := store.PromoteTag("user-1", "tag-a"); !errors.Is(err, impl.ErrEvidenceInsufficient) {
		t.Fatalf("promote after negative feedback error = %v, want ErrEvidenceInsufficient", err)
	}
	snapshot, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if snapshot.DailyUsed != 1 || len(snapshot.Probes) != 1 {
		t.Fatalf("snapshot = %+v, want one probe and daily used 1", snapshot)
	}
}

func TestExpiredProbeReleaseReturnsBudgetWithoutNegativeEvidence(t *testing.T) {
	cfg := defaultProbeConfig()
	cfg.DailyProbeBudget = 2
	cfg.PerTagDailyLimit = 1
	cfg.ProbeTTL = time.Hour
	store := newProbeTest(t, cfg)
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, probe.ProbeID)
	before, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if before.DailyUsed != 1 || len(before.Probes) != 1 {
		t.Fatalf("snapshot before release = %+v, want one probe and daily used 1", before)
	}
	store.SetNow(probeBaseTime.Add(2 * time.Hour))
	released, err := store.ReleaseBudget(probe.ProbeID)
	if err != nil {
		t.Fatalf("ReleaseBudget failed: %v", err)
	}
	if released.State != impl.ProbeExpired {
		t.Fatalf("released state = %q, want expired", released.State)
	}
	after, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if after.DailyUsed != 0 {
		t.Fatalf("daily used = %d, want 0 after release", after.DailyUsed)
	}
	if evidence, ok := store.EvidenceState("user-1", "tag-a"); ok {
		if evidence.Negative != 0 || evidence.State == impl.TagConfirmed {
			t.Fatalf("evidence = %+v, want no negative evidence after expiry", evidence)
		}
	}
	fresh := issueProbe(t, store, "user-1", "tag-a", "object-2", "session-1")
	if fresh.State != impl.ProbeDispatched || !fresh.ExpiresAt.Equal(probeBaseTime.Add(3*time.Hour)) {
		t.Fatalf("fresh probe = %+v, want dispatched and expiring at %v", fresh, probeBaseTime.Add(3*time.Hour))
	}
}

func TestPromoteTagRequiresTwoSessions(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	first := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, first.ProbeID)
	recordFeedback(t, store, first.ProbeID, "session-1", true)
	if _, err := store.PromoteTag("user-1", "tag-a"); !errors.Is(err, impl.ErrEvidenceInsufficient) {
		t.Fatalf("single session promote error = %v, want ErrEvidenceInsufficient", err)
	}
	second := issueProbe(t, store, "user-1", "tag-a", "object-2", "session-2")
	exposeProbe(t, store, second.ProbeID)
	store.SetNow(probeBaseTime.Add(time.Hour))
	recordFeedback(t, store, second.ProbeID, "session-2", true)
	evidence, err := store.PromoteTag("user-1", "tag-a")
	if err != nil {
		t.Fatalf("PromoteTag after two sessions failed: %v", err)
	}
	if evidence.State != impl.TagConfirmed {
		t.Fatalf("state = %q, want confirmed", evidence.State)
	}
}

func TestExcludeAndReopenTagAfterCooldown(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, probe.ProbeID)
	recordFeedback(t, store, probe.ProbeID, "session-1", true)
	excluded, err := store.ExcludeTag("user-1", "tag-a", "manual review")
	if err != nil {
		t.Fatalf("ExcludeTag failed: %v", err)
	}
	if excluded.State != impl.TagExcluded || excluded.Reason != "manual review" || !excluded.ExcludedAt.Equal(probeBaseTime) {
		t.Fatalf("excluded = %+v, want excluded at base time", excluded)
	}
	store.SetNow(probeBaseTime.Add(29 * 24 * time.Hour))
	if _, err := store.ReopenTag("user-1", "tag-a"); !errors.Is(err, impl.ErrCooldownActive) {
		t.Fatalf("early reopen error = %v, want ErrCooldownActive", err)
	}
	store.SetNow(probeBaseTime.Add(30 * 24 * time.Hour))
	reopened, err := store.ReopenTag("user-1", "tag-a")
	if err != nil {
		t.Fatalf("ReopenTag failed: %v", err)
	}
	if reopened.State != impl.TagProbing || reopened.Weak != 0 || reopened.Positive != 0 || len(reopened.Sessions) != 0 {
		t.Fatalf("reopened = %+v, want probing with cleared evidence", reopened)
	}
	if _, err := store.ReopenTag("user-1", "tag-a"); !errors.Is(err, impl.ErrTagNotExcluded) {
		t.Fatalf("second reopen error = %v, want ErrTagNotExcluded", err)
	}
}

func TestSelectTagConfirmsClearsNegativeAndEnforcesQuota(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, probe.ProbeID)
	recordFeedback(t, store, probe.ProbeID, "session-1", false)
	evidence := evidenceState(t, store, "user-1", "tag-a")
	if evidence.Negative != 1 {
		t.Fatalf("negative = %d, want 1", evidence.Negative)
	}
	selected, err := store.SelectTag("user-1", "tag-a")
	if err != nil {
		t.Fatalf("SelectTag failed: %v", err)
	}
	if selected.State != impl.TagConfirmed || selected.Negative != 0 || !selected.SelectedAt.Equal(probeBaseTime) {
		t.Fatalf("selected = %+v, want confirmed with cleared negative", selected)
	}
	if _, err := store.SelectTag("user-1", "tag-b"); !errors.Is(err, impl.ErrSelectQuotaExhausted) {
		t.Fatalf("second selection error = %v, want ErrSelectQuotaExhausted", err)
	}
	store.SetNow(probeBaseTime.Add(365 * 24 * time.Hour))
	if _, err := store.SelectTag("user-1", "tag-b"); err != nil {
		t.Fatalf("selection in next year failed: %v", err)
	}
}

func TestSelectConfirmedTagDoesNotConsumeQuota(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	first := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	second := issueProbe(t, store, "user-1", "tag-a", "object-2", "session-2")
	exposeProbe(t, store, first.ProbeID)
	exposeProbe(t, store, second.ProbeID)
	recordFeedback(t, store, first.ProbeID, "session-1", true)
	store.SetNow(probeBaseTime.Add(time.Hour))
	recordFeedback(t, store, second.ProbeID, "session-2", true)
	if _, err := store.SelectTag("user-1", "tag-a"); !errors.Is(err, impl.ErrTagConfirmed) {
		t.Fatalf("select confirmed error = %v, want ErrTagConfirmed", err)
	}
	if _, err := store.SelectTag("user-1", "tag-b"); err != nil {
		t.Fatalf("select after rejected confirmed tag failed: %v", err)
	}
}

func TestReleaseExpiredProbeReturnsBudget(t *testing.T) {
	cfg := defaultProbeConfig()
	cfg.DailyProbeBudget = 2
	cfg.ProbeTTL = time.Hour
	store := newProbeTest(t, cfg)
	expired := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, expired.ProbeID)
	store.SetNow(probeBaseTime.Add(2 * time.Hour))
	released, err := store.ReleaseBudget(expired.ProbeID)
	if err != nil {
		t.Fatalf("ReleaseBudget failed: %v", err)
	}
	if released.State != impl.ProbeExpired {
		t.Fatalf("released state = %q, want expired", released.State)
	}
	snapshot, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if snapshot.DailyUsed != 0 {
		t.Fatalf("daily used = %d, want 0 after release", snapshot.DailyUsed)
	}
	active := issueProbe(t, store, "user-1", "tag-b", "object-2", "session-1")
	if _, err := store.ReleaseBudget(active.ProbeID); !errors.Is(err, impl.ErrProbeActive) {
		t.Fatalf("release active error = %v, want ErrProbeActive", err)
	}
	if _, err := store.ReleaseBudget(expired.ProbeID); !errors.Is(err, impl.ErrProbeState) {
		t.Fatalf("second release error = %v, want ErrProbeState", err)
	}
}

func TestConcurrentIssueProbeSingleWinner(t *testing.T) {
	cfg := defaultProbeConfig()
	cfg.DailyProbeBudget = 1
	store := newProbeTest(t, cfg)

	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	wg.Add(8)
	for i := 0; i < 8; i++ {
		tag := "tag-" + string(rune('a'+i))
		go func() {
			defer wg.Done()
			if _, err := store.IssueProbe("user-1", tag, "object-1", "session-1"); err == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if successes != 1 {
		t.Fatalf("concurrent issue successes = %d, want 1", successes)
	}
	snapshot, err := store.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if snapshot.DailyUsed != 1 || len(snapshot.Probes) != 1 {
		t.Fatalf("snapshot = %+v, want one probe and daily used 1", snapshot)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	weak := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")
	exposeProbe(t, store, weak.ProbeID)
	recordFeedback(t, store, weak.ProbeID, "session-1", true)
	excludedProbe := issueProbe(t, store, "user-1", "tag-b", "object-2", "session-1")
	exposeProbe(t, store, excludedProbe.ProbeID)
	if _, err := store.ExcludeTag("user-1", "tag-b", "off topic"); err != nil {
		t.Fatalf("ExcludeTag failed: %v", err)
	}
	if _, err := store.SelectTag("user-1", "tag-c"); err != nil {
		t.Fatalf("SelectTag failed: %v", err)
	}

	payload, err := store.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newProbeTest(t, defaultProbeConfig())
	if err := restored.Restore(payload); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	snapshot, err := restored.SnapshotInterest("user-1")
	if err != nil {
		t.Fatalf("SnapshotInterest failed: %v", err)
	}
	if snapshot.DailyUsed != 2 || len(snapshot.Probes) != 2 {
		t.Fatalf("restored snapshot = %+v, want 2 used and 2 probes", snapshot)
	}
	weakEvidence, ok := restored.EvidenceState("user-1", "tag-a")
	if !ok || weakEvidence.State != impl.TagProbing || weakEvidence.Weak != 1 {
		t.Fatalf("restored weak evidence = %+v,%v", weakEvidence, ok)
	}
	excluded, ok := restored.EvidenceState("user-1", "tag-b")
	if !ok || excluded.State != impl.TagExcluded || !excluded.ExcludedAt.Equal(probeBaseTime) {
		t.Fatalf("restored excluded evidence = %+v,%v", excluded, ok)
	}
	confirmed, ok := restored.EvidenceState("user-1", "tag-c")
	if !ok || confirmed.State != impl.TagConfirmed || confirmed.SelectedAt.IsZero() {
		t.Fatalf("restored confirmed evidence = %+v,%v", confirmed, ok)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	store := newProbeTest(t, defaultProbeConfig())
	probe := issueProbe(t, store, "user-1", "tag-a", "object-1", "session-1")

	if err := store.Restore([]byte("not-a-probe-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore malformed error = %v, want ErrBadSnapshot", err)
	}
	stored, ok := store.ProbeState(probe.ProbeID)
	if !ok || stored.State != impl.ProbeDispatched {
		t.Fatalf("ledger damaged by failed restore: %+v,%v", stored, ok)
	}
}
