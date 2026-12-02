package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-support-07"
)

var qaNow = time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)

func newQaModule(t *testing.T) *impl.SupportQaSample {
	t.Helper()
	m := impl.NewSupportQaSample()
	if err := m.Plan("cycle-1", []impl.StratumQuota{
		{Agent: "alice", Queue: "billing", Window: "morning", Limit: 2},
		{Agent: "bob", Queue: "billing", Window: "morning", Limit: 1},
	}, 3); err != nil {
		t.Fatalf("Plan(cycle-1) failed: %v", err)
	}
	return m
}

func sampleOne(t *testing.T, m *impl.SupportQaSample, cycle, ticketID, agent, queue, window string) string {
	t.Helper()
	id, err := m.Sample(cycle, impl.Ticket{
		ID:       ticketID,
		Agent:    agent,
		Queue:    queue,
		Window:   window,
		OpenedAt: qaNow,
	})
	if err != nil {
		t.Fatalf("Sample(%s/%s) failed: %v", cycle, ticketID, err)
	}
	if id == "" {
		t.Fatalf("Sample(%s/%s) returned an empty identifier", cycle, ticketID)
	}
	return id
}

func freezeOne(t *testing.T, m *impl.SupportQaSample, sampleID, ticketID string) {
	t.Helper()
	err := m.FreezeSnapshot(sampleID, impl.QaSnapshot{
		TicketID: ticketID,
		Agent:    "alice",
		Queue:    "billing",
		Body:     "original ticket body",
		FrozenAt: qaNow,
	})
	if err != nil {
		t.Fatalf("FreezeSnapshot(%s) failed: %v", sampleID, err)
	}
}

func scoreOne(t *testing.T, m *impl.SupportQaSample, sampleID, scorer string, points int) impl.QaScoreVersion {
	t.Helper()
	version, err := m.Score(sampleID, scorer, points, "routine quality check", qaNow)
	if err != nil {
		t.Fatalf("Score(%s) failed: %v", sampleID, err)
	}
	return version
}

func appealOne(t *testing.T, m *impl.SupportQaSample, sampleID string) string {
	t.Helper()
	appealID, err := m.Appeal(sampleID, "agent-alice", qaNow)
	if err != nil {
		t.Fatalf("Appeal(%s) failed: %v", sampleID, err)
	}
	if appealID == "" {
		t.Fatalf("Appeal(%s) returned an empty identifier", sampleID)
	}
	return appealID
}

func TestSampleCreatesUniqueRecords(t *testing.T) {
	m := newQaModule(t)
	first := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	second := sampleOne(t, m, "cycle-1", "T-2", "alice", "billing", "morning")
	if first == second {
		t.Fatalf("two samples share identifier %q", first)
	}

	state, err := m.SampleState(first)
	if err != nil {
		t.Fatalf("SampleState(%s) failed: %v", first, err)
	}
	if state != impl.SampleStateSampled {
		t.Fatalf("fresh sample state = %q, want %q", state, impl.SampleStateSampled)
	}

	ids := m.CycleSamples("cycle-1")
	if len(ids) != 2 || ids[0] != first || ids[1] != second {
		t.Fatalf("CycleSamples = %v, want [%s %s]", ids, first, second)
	}
}

func TestSameTicketSameCycleRejected(t *testing.T) {
	m := newQaModule(t)
	first := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")

	_, err := m.Sample("cycle-1", impl.Ticket{ID: "T-1", Agent: "alice", Queue: "billing", Window: "morning", OpenedAt: qaNow})
	if !errors.Is(err, impl.ErrTicketSampleDuplicate) {
		t.Fatalf("duplicate sample error = %v, want ErrTicketSampleDuplicate", err)
	}
	if ids := m.CycleSamples("cycle-1"); len(ids) != 1 || ids[0] != first {
		t.Fatalf("cycle samples after duplicate = %v, want only %s", ids, first)
	}
}

func TestSameTicketNextCycleAllowed(t *testing.T) {
	m := newQaModule(t)
	first := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")

	if err := m.Plan("cycle-2", []impl.StratumQuota{
		{Agent: "alice", Queue: "billing", Window: "morning", Limit: 2},
	}, 2); err != nil {
		t.Fatalf("Plan(cycle-2) failed: %v", err)
	}
	second := sampleOne(t, m, "cycle-2", "T-1", "alice", "billing", "morning")
	if second == first {
		t.Fatalf("next cycle reused sample identifier %q", first)
	}
	if ids := m.CycleSamples("cycle-2"); len(ids) != 1 || ids[0] != second {
		t.Fatalf("cycle-2 samples = %v, want [%s]", ids, second)
	}
}

func TestCycleQuotaExceeded(t *testing.T) {
	m := impl.NewSupportQaSample()
	if err := m.Plan("cycle-1", []impl.StratumQuota{
		{Agent: "alice", Queue: "billing", Window: "morning", Limit: 3},
	}, 2); err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	sampleOne(t, m, "cycle-1", "T-2", "alice", "billing", "morning")

	_, err := m.Sample("cycle-1", impl.Ticket{ID: "T-3", Agent: "alice", Queue: "billing", Window: "morning", OpenedAt: qaNow})
	if !errors.Is(err, impl.ErrCycleQuotaExceeded) {
		t.Fatalf("over-limit sample error = %v, want ErrCycleQuotaExceeded", err)
	}
	if ids := m.CycleSamples("cycle-1"); len(ids) != 2 {
		t.Fatalf("cycle samples after over-limit = %v, want 2 entries", ids)
	}
}

func TestStratumQuotaExceeded(t *testing.T) {
	m := impl.NewSupportQaSample()
	if err := m.Plan("cycle-1", []impl.StratumQuota{
		{Agent: "alice", Queue: "billing", Window: "morning", Limit: 1},
		{Agent: "bob", Queue: "billing", Window: "morning", Limit: 1},
	}, 4); err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")

	_, err := m.Sample("cycle-1", impl.Ticket{ID: "T-2", Agent: "alice", Queue: "billing", Window: "morning", OpenedAt: qaNow})
	if !errors.Is(err, impl.ErrStratumQuotaExceeded) {
		t.Fatalf("same stratum over quota error = %v, want ErrStratumQuotaExceeded", err)
	}
	sampleOne(t, m, "cycle-1", "T-3", "bob", "billing", "morning")
	if ids := m.CycleSamples("cycle-1"); len(ids) != 2 {
		t.Fatalf("cycle samples = %v, want 2 entries", ids)
	}
}

func TestScoreRequiresFrozenSnapshot(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")

	_, err := m.Score(sampleID, "qa-carol", 85, "missing greeting", qaNow)
	if !errors.Is(err, impl.ErrSnapshotMissing) {
		t.Fatalf("score without snapshot error = %v, want ErrSnapshotMissing", err)
	}
	if state, stateErr := m.SampleState(sampleID); stateErr != nil || state != impl.SampleStateSampled {
		t.Fatalf("state after rejected score = %q, %v; want sampled", state, stateErr)
	}
}

func TestSnapshotFreezeIsOneTime(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")

	err := m.FreezeSnapshot(sampleID, impl.QaSnapshot{TicketID: "T-1", Body: "rewritten body", FrozenAt: qaNow})
	if !errors.Is(err, impl.ErrSnapshotFrozen) {
		t.Fatalf("second freeze error = %v, want ErrSnapshotFrozen", err)
	}
	snap, snapErr := m.Snapshot(sampleID)
	if snapErr != nil {
		t.Fatalf("Snapshot failed: %v", snapErr)
	}
	if snap.Body != "original ticket body" {
		t.Fatalf("frozen body = %q, want the first frozen content", snap.Body)
	}
	if state, stateErr := m.SampleState(sampleID); stateErr != nil || state != impl.SampleStateScoring {
		t.Fatalf("state after freeze = %q, %v; want scoring", state, stateErr)
	}
}

func TestScoreRejectsOutOfRange(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")

	if _, err := m.Score(sampleID, "qa-carol", 101, "too high", qaNow); !errors.Is(err, impl.ErrScoreOutOfRange) {
		t.Fatalf("score 101 error = %v, want ErrScoreOutOfRange", err)
	}
	if _, err := m.Score(sampleID, "qa-carol", -1, "negative", qaNow); !errors.Is(err, impl.ErrScoreOutOfRange) {
		t.Fatalf("score -1 error = %v, want ErrScoreOutOfRange", err)
	}
	if versions := m.Versions(sampleID); len(versions) != 0 {
		t.Fatalf("versions after rejected scores = %v, want empty", versions)
	}
}

func TestFirstScoreCreatesVersionOne(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")

	version := scoreOne(t, m, sampleID, "qa-carol", 82)
	if version.Version != 1 {
		t.Fatalf("first score version = %d, want 1", version.Version)
	}
	if version.SampleID != sampleID || version.Scorer != "qa-carol" || version.Points != 82 {
		t.Fatalf("first score = %+v, want sample %s scored by qa-carol at 82", version, sampleID)
	}
	if state, err := m.SampleState(sampleID); err != nil || state != impl.SampleStateScored {
		t.Fatalf("state after score = %q, %v; want scored", state, err)
	}
	if versions := m.Versions(sampleID); len(versions) != 1 {
		t.Fatalf("version count = %d, want 1", len(versions))
	}
}

func TestRescoreAppendsImmutableVersion(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")
	scoreOne(t, m, sampleID, "qa-carol", 70)

	second := scoreOne(t, m, sampleID, "qa-carol", 90)
	if second.Version != 2 || second.Points != 90 {
		t.Fatalf("second score = %+v, want version 2 at 90 points", second)
	}
	versions := m.Versions(sampleID)
	if len(versions) != 2 {
		t.Fatalf("version count = %d, want 2", len(versions))
	}
	if versions[0].Version != 1 || versions[0].Points != 70 {
		t.Fatalf("first version = %+v, want version 1 at 70 points preserved", versions[0])
	}
	if versions[1].Version != 2 || versions[1].Points != 90 {
		t.Fatalf("second version = %+v, want version 2 at 90 points", versions[1])
	}
}

func TestAppealRequiresScoredSample(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")

	if _, err := m.Appeal(sampleID, "agent-alice", qaNow); !errors.Is(err, impl.ErrSampleNotScored) {
		t.Fatalf("appeal before score error = %v, want ErrSampleNotScored", err)
	}
	scoreOne(t, m, sampleID, "qa-carol", 75)
	appealID := appealOne(t, m, sampleID)
	if appealID == "" {
		t.Fatal("appeal identifier is empty")
	}
	if state, err := m.SampleState(sampleID); err != nil || state != impl.SampleStateAppealing {
		t.Fatalf("state after appeal = %q, %v; want appealing", state, err)
	}
}

func TestAppealOnlyOnce(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")
	scoreOne(t, m, sampleID, "qa-carol", 75)
	appealID := appealOne(t, m, sampleID)

	if _, err := m.Appeal(sampleID, "agent-alice", qaNow); !errors.Is(err, impl.ErrAppealAlreadyUsed) {
		t.Fatalf("second appeal error = %v, want ErrAppealAlreadyUsed", err)
	}
	appeal, err := m.AppealInfo(appealID)
	if err != nil {
		t.Fatalf("AppealInfo failed: %v", err)
	}
	if appeal.State != impl.AppealStatePending {
		t.Fatalf("appeal state = %q, want pending", appeal.State)
	}
}

func TestReviewRejectsOriginalScorerThenUpholds(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")
	scoreOne(t, m, sampleID, "qa-carol", 75)
	appealID := appealOne(t, m, sampleID)

	if _, err := m.Review(appealID, "qa-carol", true, 0, "", qaNow); !errors.Is(err, impl.ErrReviewerIsScorer) {
		t.Fatalf("self review error = %v, want ErrReviewerIsScorer", err)
	}
	if appeal, err := m.AppealInfo(appealID); err != nil || appeal.State != impl.AppealStatePending {
		t.Fatalf("appeal after rejected review = %+v, %v; want pending", appeal, err)
	}

	if _, err := m.Review(appealID, "qa-dave", true, 0, "score stands", qaNow); err != nil {
		t.Fatalf("uphold review failed: %v", err)
	}
	if state, err := m.Result(sampleID); err != nil || state != impl.SampleStateUpheld {
		t.Fatalf("result after uphold = %q, %v; want upheld", state, err)
	}
	if versions := m.Versions(sampleID); len(versions) != 1 {
		t.Fatalf("version count after uphold = %d, want 1", len(versions))
	}
	if appeal, err := m.AppealInfo(appealID); err != nil || appeal.State != impl.AppealStateUpheld || appeal.Reviewer != "qa-dave" {
		t.Fatalf("appeal after uphold = %+v, %v; want upheld by qa-dave", appeal, err)
	}
}

func TestOverturnAppendsNewVersionAndClosesAppeal(t *testing.T) {
	m := newQaModule(t)
	sampleID := sampleOne(t, m, "cycle-1", "T-1", "alice", "billing", "morning")
	freezeOne(t, m, sampleID, "T-1")
	scoreOne(t, m, sampleID, "qa-carol", 70)
	appealID := appealOne(t, m, sampleID)

	overturned, err := m.Review(appealID, "qa-dave", false, 92, "greeting was present", qaNow)
	if err != nil {
		t.Fatalf("overturn review failed: %v", err)
	}
	if overturned.Version != 2 || overturned.Points != 92 || overturned.Scorer != "qa-dave" {
		t.Fatalf("overturned version = %+v, want version 2 at 92 by qa-dave", overturned)
	}
	versions := m.Versions(sampleID)
	if len(versions) != 2 || versions[0].Points != 70 {
		t.Fatalf("versions after overturn = %+v, want original 70 preserved plus the new version", versions)
	}
	if state, err := m.Result(sampleID); err != nil || state != impl.SampleStateOverturned {
		t.Fatalf("result after overturn = %q, %v; want overturned", state, err)
	}
	if _, err := m.Review(appealID, "qa-erin", true, 0, "", qaNow); !errors.Is(err, impl.ErrAppealClosed) {
		t.Fatalf("second review error = %v, want ErrAppealClosed", err)
	}
}

func TestConcurrentSamplingSameTicket(t *testing.T) {
	m := impl.NewSupportQaSample()
	if err := m.Plan("cycle-1", []impl.StratumQuota{
		{Agent: "alice", Queue: "billing", Window: "morning", Limit: 20},
	}, 20); err != nil {
		t.Fatalf("Plan failed: %v", err)
	}

	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	duplicates := 0
	otherErrors := 0
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			_, err := m.Sample("cycle-1", impl.Ticket{ID: "T-1", Agent: "alice", Queue: "billing", Window: "morning", OpenedAt: qaNow})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				successes++
			case errors.Is(err, impl.ErrTicketSampleDuplicate):
				duplicates++
			default:
				otherErrors++
			}
		}()
	}
	wg.Wait()

	if successes != 1 || duplicates != workers-1 || otherErrors != 0 {
		t.Fatalf("concurrent sampling = successes %d, duplicates %d, other errors %d; want 1/%d/0", successes, duplicates, otherErrors, workers-1)
	}
	if ids := m.CycleSamples("cycle-1"); len(ids) != 1 {
		t.Fatalf("cycle samples = %v, want exactly one sample", ids)
	}
}
