package task

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-success-01"
)

func healthTime(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2026, month, day, hour, minute, 0, 0, time.UTC)
}

const healthWeightVersion = "test-weights-v1"

func healthWeights() map[impl.ComponentName]float64 {
	return map[impl.ComponentName]float64{
		impl.ComponentUsage:      0.30,
		impl.ComponentSupport:    0.25,
		impl.ComponentBilling:    0.20,
		impl.ComponentEngagement: 0.15,
		impl.ComponentNPS:        0.10,
	}
}

func mustUseHealthWeights(t *testing.T, s *impl.SuccessHealthSnapshot) impl.WeightSet {
	t.Helper()
	if err := s.SetWeights(healthWeightVersion, healthWeights()); err != nil {
		t.Fatalf("SetWeights(%q) error = %v", healthWeightVersion, err)
	}
	set, err := s.ResolveWeights(healthWeightVersion)
	if err != nil {
		t.Fatalf("ResolveWeights(%q) error = %v", healthWeightVersion, err)
	}
	if set.Version != healthWeightVersion {
		t.Fatalf("ResolveWeights() version = %q, want %q", set.Version, healthWeightVersion)
	}
	sum := 0.0
	for component, want := range healthWeights() {
		got, ok := set.Weights[component]
		if !ok {
			t.Fatalf("resolved weights missing component %q", component)
		}
		if math.Abs(got-want) > 1e-9 {
			t.Fatalf("resolved weight for %q = %v, want %v", component, got, want)
		}
		sum += got
	}
	if math.Abs(sum-1) > 1e-9 {
		t.Fatalf("resolved weights sum = %v, want 1", sum)
	}
	return set
}

func expectedHealthScore(weights map[impl.ComponentName]float64, values map[impl.ComponentName]float64) float64 {
	weighted := 0.0
	used := 0.0
	for component, value := range values {
		weight, ok := weights[component]
		if !ok {
			continue
		}
		weighted += weight * value
		used += weight
	}
	if used == 0 {
		return 0
	}
	return weighted / used
}

func collectHealth(t *testing.T, s *impl.SuccessHealthSnapshot, account string, component impl.ComponentName, value float64, collectedAt time.Time) {
	t.Helper()
	evidence := impl.ComponentEvidence{
		Component:   component,
		Value:       value,
		Source:      "warehouse",
		CollectedAt: collectedAt,
		ExpiresAt:   healthTime(time.December, 31, 0, 0),
	}
	if err := s.CollectComponent(account, evidence); err != nil {
		t.Fatalf("CollectComponent(%q) error = %v", component, err)
	}
}

func collectAllHealth(t *testing.T, s *impl.SuccessHealthSnapshot, account string) {
	t.Helper()
	at := healthTime(time.December, 1, 8, 0)
	collectHealth(t, s, account, impl.ComponentUsage, 80, at)
	collectHealth(t, s, account, impl.ComponentSupport, 60, at)
	collectHealth(t, s, account, impl.ComponentBilling, 90, at)
	collectHealth(t, s, account, impl.ComponentEngagement, 50, at)
	collectHealth(t, s, account, impl.ComponentNPS, 70, at)
}

func mustPublish(t *testing.T, s *impl.SuccessHealthSnapshot, account, date string, now time.Time) *impl.HealthSnapshot {
	t.Helper()
	snapshot, err := s.PublishSnapshot(account, date, now)
	if err != nil {
		t.Fatalf("PublishSnapshot(%q, %q) error = %v", account, date, err)
	}
	return snapshot
}

func TestScoreUsesAllFiveComponents(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	set := mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-1")
	score, err := s.Score("acct-1", "2026-12-01", healthTime(time.December, 1, 9, 0))
	if err != nil {
		t.Fatalf("Score() error = %v", err)
	}
	want := expectedHealthScore(set.Weights, map[impl.ComponentName]float64{
		impl.ComponentUsage:      80,
		impl.ComponentSupport:    60,
		impl.ComponentBilling:    90,
		impl.ComponentEngagement: 50,
		impl.ComponentNPS:        70,
	})
	if math.Abs(score-want) > 0.005 {
		t.Errorf("Score() = %v, want %v", score, want)
	}
}

func TestMissingComponentsRenormalize(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	set := mustUseHealthWeights(t, s)
	at := healthTime(time.December, 1, 8, 0)
	collectHealth(t, s, "acct-2", impl.ComponentUsage, 80, at)
	collectHealth(t, s, "acct-2", impl.ComponentSupport, 60, at)
	collectHealth(t, s, "acct-2", impl.ComponentNPS, 70, at)

	score, err := s.Score("acct-2", "2026-12-01", healthTime(time.December, 1, 9, 0))
	if err != nil {
		t.Fatalf("Score() error = %v", err)
	}
	want := expectedHealthScore(set.Weights, map[impl.ComponentName]float64{
		impl.ComponentUsage:   80,
		impl.ComponentSupport: 60,
		impl.ComponentNPS:     70,
	})
	if math.Abs(score-want) > 0.005 {
		t.Errorf("Score() = %v, want %v (remaining weights renormalized)", score, want)
	}
}

func TestFewerThanThreeComponentsRejected(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	mustUseHealthWeights(t, s)
	at := healthTime(time.December, 1, 8, 0)
	collectHealth(t, s, "acct-3", impl.ComponentUsage, 80, at)
	collectHealth(t, s, "acct-3", impl.ComponentSupport, 60, at)

	if _, err := s.PublishSnapshot("acct-3", "2026-12-01", healthTime(time.December, 1, 9, 0)); !errors.Is(err, impl.ErrInsufficientComponents) {
		t.Fatalf("PublishSnapshot() error = %v, want ErrInsufficientComponents", err)
	}
	if _, err := s.Score("acct-3", "2026-12-01", healthTime(time.December, 1, 9, 0)); !errors.Is(err, impl.ErrInsufficientComponents) {
		t.Fatalf("Score() error = %v, want ErrInsufficientComponents", err)
	}
}

func TestWeightSetMustSumToOne(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	weights := map[impl.ComponentName]float64{
		impl.ComponentUsage:      0.1,
		impl.ComponentSupport:    0.1,
		impl.ComponentBilling:    0.1,
		impl.ComponentEngagement: 0.1,
		impl.ComponentNPS:        0.1,
	}
	if err := s.SetWeights("bad-sum", weights); !errors.Is(err, impl.ErrInvalidWeights) {
		t.Fatalf("SetWeights() error = %v, want ErrInvalidWeights", err)
	}
}

func TestSingleComponentWeightCap(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	weights := map[impl.ComponentName]float64{
		impl.ComponentUsage:      0.5,
		impl.ComponentSupport:    0.2,
		impl.ComponentBilling:    0.1,
		impl.ComponentEngagement: 0.1,
		impl.ComponentNPS:        0.1,
	}
	if err := s.SetWeights("too-hot", weights); !errors.Is(err, impl.ErrWeightTooHigh) {
		t.Fatalf("SetWeights() error = %v, want ErrWeightTooHigh", err)
	}
}

func TestPublishSnapshotFreezesScore(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	set := mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-6")
	now := healthTime(time.December, 1, 9, 0)
	snapshot := mustPublish(t, s, "acct-6", "2026-12-01", now)

	if snapshot.ID == "" {
		t.Error("snapshot ID is empty, want a stable identifier")
	}
	if snapshot.AccountID != "acct-6" || snapshot.Date != "2026-12-01" {
		t.Errorf("snapshot account/date = %q/%q, want acct-6/2026-12-01", snapshot.AccountID, snapshot.Date)
	}
	if snapshot.State != impl.SnapshotPublished {
		t.Errorf("snapshot state = %q, want %q", snapshot.State, impl.SnapshotPublished)
	}
	if snapshot.WeightVersion != set.Version {
		t.Errorf("weight version = %q, want %q", snapshot.WeightVersion, set.Version)
	}
	want := expectedHealthScore(set.Weights, map[impl.ComponentName]float64{
		impl.ComponentUsage:      80,
		impl.ComponentSupport:    60,
		impl.ComponentBilling:    90,
		impl.ComponentEngagement: 50,
		impl.ComponentNPS:        70,
	})
	if math.Abs(snapshot.Score-want) > 0.005 {
		t.Errorf("snapshot score = %v, want %v", snapshot.Score, want)
	}
	if len(snapshot.Components) != 5 {
		t.Errorf("snapshot components = %d, want 5", len(snapshot.Components))
	}
	if len(snapshot.Excluded) != 0 {
		t.Errorf("snapshot excluded = %v, want none", snapshot.Excluded)
	}
	if !snapshot.PublishedAt.Equal(now) {
		t.Errorf("published at %v, want %v", snapshot.PublishedAt, now)
	}
	state, err := s.AccountState("acct-6")
	if err != nil {
		t.Fatalf("AccountState() error = %v", err)
	}
	if state != impl.AccountWatch {
		t.Errorf("account state = %q, want %q", state, impl.AccountWatch)
	}
}

func TestSecondPublishSameDayRejected(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-7")
	now := healthTime(time.December, 1, 9, 0)
	first := mustPublish(t, s, "acct-7", "2026-12-01", now)
	if _, err := s.PublishSnapshot("acct-7", "2026-12-01", now.Add(time.Hour)); !errors.Is(err, impl.ErrSnapshotExists) {
		t.Fatalf("second PublishSnapshot() error = %v, want ErrSnapshotExists", err)
	}
	stored, err := s.Snapshot("acct-7", "2026-12-01")
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	if stored.ID != first.ID {
		t.Errorf("stored snapshot ID = %q, want %q", stored.ID, first.ID)
	}
}

func TestLateDataOnlyEntersNextSnapshot(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	set := mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-8")
	mustPublish(t, s, "acct-8", "2026-12-01", healthTime(time.December, 1, 9, 0))

	collectHealth(t, s, "acct-8", impl.ComponentUsage, 100, healthTime(time.December, 2, 8, 0))
	day2 := mustPublish(t, s, "acct-8", "2026-12-02", healthTime(time.December, 2, 9, 0))
	wantDay2 := expectedHealthScore(set.Weights, map[impl.ComponentName]float64{
		impl.ComponentUsage:      100,
		impl.ComponentSupport:    60,
		impl.ComponentBilling:    90,
		impl.ComponentEngagement: 50,
		impl.ComponentNPS:        70,
	})
	if math.Abs(day2.Score-wantDay2) > 0.005 {
		t.Errorf("second snapshot score = %v, want %v", day2.Score, wantDay2)
	}
	day1, err := s.Snapshot("acct-8", "2026-12-01")
	if err != nil {
		t.Fatalf("Snapshot(day1) error = %v", err)
	}
	wantDay1 := expectedHealthScore(set.Weights, map[impl.ComponentName]float64{
		impl.ComponentUsage:      80,
		impl.ComponentSupport:    60,
		impl.ComponentBilling:    90,
		impl.ComponentEngagement: 50,
		impl.ComponentNPS:        70,
	})
	if math.Abs(day1.Score-wantDay1) > 0.005 {
		t.Errorf("day1 score changed to %v, want %v", day1.Score, wantDay1)
	}
	if len(day1.Components) != 5 || day1.Components[0].Component != impl.ComponentUsage || day1.Components[0].Value != 80 {
		t.Errorf("day1 usage component = %+v, want value 80", day1.Components)
	}
}

func TestSupersedeRequiresImmediateNextDay(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-9")
	mustPublish(t, s, "acct-9", "2026-12-01", healthTime(time.December, 1, 9, 0))

	if err := s.SupersedeSnapshot("acct-9", "2026-12-01", "2026-12-02"); !errors.Is(err, impl.ErrSnapshotNotFound) {
		t.Fatalf("SupersedeSnapshot() with missing next day error = %v, want ErrSnapshotNotFound", err)
	}
	mustPublish(t, s, "acct-9", "2026-12-02", healthTime(time.December, 2, 9, 0))
	if err := s.SupersedeSnapshot("acct-9", "2026-12-01", "2026-12-03"); !errors.Is(err, impl.ErrSupersedeRequiresNextDay) {
		t.Fatalf("SupersedeSnapshot() with skipped day error = %v, want ErrSupersedeRequiresNextDay", err)
	}
}

func TestSupersedeMarksOldSnapshot(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-10")
	mustPublish(t, s, "acct-10", "2026-12-01", healthTime(time.December, 1, 9, 0))
	mustPublish(t, s, "acct-10", "2026-12-02", healthTime(time.December, 2, 9, 0))

	if err := s.SupersedeSnapshot("acct-10", "2026-12-01", "2026-12-02"); err != nil {
		t.Fatalf("SupersedeSnapshot() error = %v", err)
	}
	old, err := s.Snapshot("acct-10", "2026-12-01")
	if err != nil {
		t.Fatalf("Snapshot(day1) error = %v", err)
	}
	if old.State != impl.SnapshotSuperseded {
		t.Errorf("old snapshot state = %q, want %q", old.State, impl.SnapshotSuperseded)
	}
	current, err := s.Snapshot("acct-10", "2026-12-02")
	if err != nil {
		t.Fatalf("Snapshot(day2) error = %v", err)
	}
	if current.ID == "" {
		t.Error("new snapshot ID is empty, want a stable identifier")
	}
	if old.SupersededBy != current.ID {
		t.Errorf("superseded by %q, want the day2 snapshot ID %q", old.SupersededBy, current.ID)
	}
	if current.State != impl.SnapshotPublished {
		t.Errorf("new snapshot state = %q, want %q", current.State, impl.SnapshotPublished)
	}
}

func TestSupersedeIsOneWay(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-11")
	mustPublish(t, s, "acct-11", "2026-12-01", healthTime(time.December, 1, 9, 0))
	mustPublish(t, s, "acct-11", "2026-12-02", healthTime(time.December, 2, 9, 0))
	if err := s.SupersedeSnapshot("acct-11", "2026-12-01", "2026-12-02"); err != nil {
		t.Fatalf("SupersedeSnapshot() error = %v", err)
	}
	if err := s.SupersedeSnapshot("acct-11", "2026-12-01", "2026-12-02"); !errors.Is(err, impl.ErrSnapshotAlreadySuperseded) {
		t.Fatalf("second SupersedeSnapshot() error = %v, want ErrSnapshotAlreadySuperseded", err)
	}
	if _, err := s.PublishSnapshot("acct-11", "2026-12-01", healthTime(time.December, 3, 9, 0)); !errors.Is(err, impl.ErrSnapshotExists) {
		t.Fatalf("republish of superseded day error = %v, want ErrSnapshotExists", err)
	}
}

func TestTrendReturnsSnapshotsInDateOrder(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-12")
	mustPublish(t, s, "acct-12", "2026-12-01", healthTime(time.December, 1, 9, 0))
	mustPublish(t, s, "acct-12", "2026-12-02", healthTime(time.December, 2, 9, 0))
	mustPublish(t, s, "acct-12", "2026-12-03", healthTime(time.December, 3, 9, 0))

	trend, err := s.Trend("acct-12", []string{"2026-12-03", "2026-12-01", "2026-12-02"})
	if err != nil {
		t.Fatalf("Trend() error = %v", err)
	}
	if len(trend) != 3 {
		t.Fatalf("Trend() length = %d, want 3", len(trend))
	}
	for i, want := range []string{"2026-12-01", "2026-12-02", "2026-12-03"} {
		if trend[i].Date != want {
			t.Errorf("trend[%d] date = %q, want %q", i, trend[i].Date, want)
		}
		if trend[i].State != impl.SnapshotPublished {
			t.Errorf("trend[%d] state = %q, want published", i, trend[i].State)
		}
	}
}

func TestExplainScoreListsIncludedAndExcluded(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	set := mustUseHealthWeights(t, s)
	at := healthTime(time.December, 1, 8, 0)
	collectHealth(t, s, "acct-13", impl.ComponentUsage, 80, at)
	collectHealth(t, s, "acct-13", impl.ComponentSupport, 60, at)
	collectHealth(t, s, "acct-13", impl.ComponentBilling, 90, at)

	explanation, err := s.ExplainScore("acct-13", "2026-12-01", healthTime(time.December, 1, 9, 0))
	if err != nil {
		t.Fatalf("ExplainScore() error = %v", err)
	}
	want := expectedHealthScore(set.Weights, map[impl.ComponentName]float64{
		impl.ComponentUsage:   80,
		impl.ComponentSupport: 60,
		impl.ComponentBilling: 90,
	})
	if math.Abs(explanation.Score-want) > 0.005 {
		t.Errorf("explained score = %v, want %v", explanation.Score, want)
	}
	if len(explanation.Included) != 3 {
		t.Fatalf("included components = %d, want 3", len(explanation.Included))
	}
	for i, want := range []impl.ComponentName{impl.ComponentUsage, impl.ComponentSupport, impl.ComponentBilling} {
		if explanation.Included[i].Component != want {
			t.Errorf("included[%d] = %q, want %q", i, explanation.Included[i].Component, want)
		}
	}
	if len(explanation.Excluded) != 2 || explanation.Excluded[0] != impl.ComponentEngagement || explanation.Excluded[1] != impl.ComponentNPS {
		t.Errorf("excluded components = %v, want [engagement nps]", explanation.Excluded)
	}
	if explanation.WeightVersion != set.Version {
		t.Errorf("weight version = %q, want %q", explanation.WeightVersion, set.Version)
	}
}

func TestConcurrentPublishProducesOneSnapshot(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	set := mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-14")
	now := healthTime(time.December, 1, 9, 0)

	const workers = 8
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = s.PublishSnapshot("acct-14", "2026-12-01", now)
		}(i)
	}
	wg.Wait()

	success := 0
	exists := 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrSnapshotExists):
			exists++
		}
	}
	if success != 1 {
		t.Errorf("successful publishes = %d, want 1", success)
	}
	if exists != workers-1 {
		t.Errorf("already-exists errors = %d, want %d", exists, workers-1)
	}
	stored, err := s.Snapshot("acct-14", "2026-12-01")
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}
	want := expectedHealthScore(set.Weights, map[impl.ComponentName]float64{
		impl.ComponentUsage:      80,
		impl.ComponentSupport:    60,
		impl.ComponentBilling:    90,
		impl.ComponentEngagement: 50,
		impl.ComponentNPS:        70,
	})
	if stored.State != impl.SnapshotPublished || math.Abs(stored.Score-want) > 0.005 {
		t.Errorf("stored snapshot = %+v, want one published score %v", stored, want)
	}
}

func TestDumpLoadPreservesPublishedSnapshots(t *testing.T) {
	s := impl.NewSuccessHealthSnapshot()
	mustUseHealthWeights(t, s)
	collectAllHealth(t, s, "acct-15")
	published := mustPublish(t, s, "acct-15", "2026-12-01", healthTime(time.December, 1, 9, 0))
	data, err := s.Dump()
	if err != nil {
		t.Fatalf("Dump() error = %v", err)
	}

	restored := impl.NewSuccessHealthSnapshot()
	if err := restored.Load(data); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	stored, err := restored.Snapshot("acct-15", "2026-12-01")
	if err != nil {
		t.Fatalf("Snapshot() after load error = %v", err)
	}
	if stored.ID != published.ID || stored.State != impl.SnapshotPublished || math.Abs(stored.Score-published.Score) > 0.0001 {
		t.Errorf("restored snapshot = %+v, want %+v", stored, published)
	}
	if _, err := restored.PublishSnapshot("acct-15", "2026-12-01", healthTime(time.December, 2, 9, 0)); !errors.Is(err, impl.ErrSnapshotExists) {
		t.Fatalf("PublishSnapshot() after load error = %v, want ErrSnapshotExists", err)
	}
}
