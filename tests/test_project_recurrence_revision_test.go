package task

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-project-02"
)

func dailyRule(hour, minute, intervalDays int) impl.RecurrenceRule {
	return impl.RecurrenceRule{
		Freq:         impl.FreqDaily,
		Hour:         hour,
		Minute:       minute,
		IntervalDays: intervalDays,
	}
}

func weeklyRule(weekday time.Weekday, hour, minute int) impl.RecurrenceRule {
	return impl.RecurrenceRule{
		Freq:         impl.FreqWeekly,
		Hour:         hour,
		Minute:       minute,
		IntervalDays: 1,
		Weekdays:     []time.Weekday{weekday},
	}
}

func newSeries(t *testing.T, r *impl.ProjectRecurrenceRevision, id string, start time.Time, rule impl.RecurrenceRule) impl.RecurrenceSeries {
	t.Helper()
	series, err := r.CreateSeries(id, start, rule)
	if err != nil {
		t.Fatalf("create series: %v", err)
	}
	if series.ID != id {
		t.Fatalf("series id = %q, want %q", series.ID, id)
	}
	return series
}

func planKey(seriesID string, at time.Time) string {
	return seriesID + "@" + at.UTC().Format(time.RFC3339)
}

func TestAdvanceMaterializesFirstDailyPoints(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	series := newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if series.RuleVersion != 1 || series.NextIndex != 0 || series.Status != impl.SeriesStatusActive {
		t.Fatalf("new series = %+v, want version 1, cursor 0 and active", series)
	}

	report, err := r.Advance("s1", time.Date(2026, 1, 3, 23, 59, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if report.Materialized != 3 || report.Skipped != 0 || report.NextIndex != 3 || report.More {
		t.Fatalf("report = %+v, want 3 materialized and cursor 3", report)
	}
	instances := r.Instances("s1")
	if len(instances) != 3 {
		t.Fatalf("instances = %d, want 3", len(instances))
	}
	for i, instance := range instances {
		wantAt := time.Date(2026, 1, i+1, 9, 0, 0, 0, time.UTC)
		if !instance.At.Equal(wantAt) {
			t.Fatalf("instance[%d].At = %v, want %v", i, instance.At, wantAt)
		}
		if instance.Key != planKey("s1", wantAt) {
			t.Fatalf("instance[%d].Key = %q, want %q", i, instance.Key, planKey("s1", wantAt))
		}
		if instance.RuleVersion != 1 || instance.Status != impl.InstanceStatusMaterialized {
			t.Fatalf("instance[%d] = %+v, want version 1 materialized", i, instance)
		}
	}
	stored, ok := r.GetSeries("s1")
	if !ok || stored.InstanceCount != 3 || stored.NextIndex != 3 {
		t.Fatalf("stored series = %+v, ok=%v, want 3 instances and cursor 3", stored, ok)
	}
}

func TestAdvanceHonorsLimitAndReportsMore(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	until := time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC)

	first, err := r.Advance("s1", until, 1)
	if err != nil {
		t.Fatalf("first advance: %v", err)
	}
	if first.Materialized != 1 || !first.More || first.NextIndex != 1 {
		t.Fatalf("first report = %+v, want one point and more work", first)
	}
	second, err := r.Advance("s1", until, 10)
	if err != nil {
		t.Fatalf("second advance: %v", err)
	}
	if second.Materialized != 1 || second.More || second.NextIndex != 2 {
		t.Fatalf("second report = %+v, want the last point", second)
	}
	if got := len(r.Instances("s1")); got != 2 {
		t.Fatalf("instances = %d, want 2", got)
	}
}

func TestPublishRuleOnlyAffectsLaterPoints(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.Advance("s1", time.Date(2026, 1, 3, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("initial advance: %v", err)
	}

	series, err := r.PublishRule("s1", dailyRule(10, 0, 1))
	if err != nil {
		t.Fatalf("publish rule: %v", err)
	}
	if series.RuleVersion != 2 || series.Rule.Hour != 10 || series.NextIndex != 3 {
		t.Fatalf("published series = %+v, want version 2 at 10:00 with cursor 3", series)
	}
	if _, err := r.Advance("s1", time.Date(2026, 1, 5, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("advance after publish: %v", err)
	}

	instances := r.Instances("s1")
	if len(instances) != 5 {
		t.Fatalf("instances = %d, want 5", len(instances))
	}
	for i := 0; i < 3; i++ {
		if instances[i].RuleVersion != 1 || instances[i].At.Hour() != 9 {
			t.Fatalf("old instance[%d] = %+v, want version 1 at 09:00", i, instances[i])
		}
	}
	for i := 3; i < 5; i++ {
		if instances[i].RuleVersion != 2 || instances[i].At.Hour() != 10 {
			t.Fatalf("new instance[%d] = %+v, want version 2 at 10:00", i, instances[i])
		}
	}
}

func TestConflictSkipsExistingInstanceKey(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	if start.Weekday() != time.Monday {
		t.Fatalf("test anchor must be Monday, got %v", start.Weekday())
	}
	newSeries(t, r, "s1", start, weeklyRule(time.Monday, 9, 0))
	if _, err := r.Advance("s1", time.Date(2026, 1, 19, 9, 0, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("weekly advance: %v", err)
	}
	if got := len(r.Instances("s1")); got != 3 {
		t.Fatalf("weekly instances = %d, want 3", got)
	}
	if _, err := r.PublishRule("s1", dailyRule(9, 0, 1)); err != nil {
		t.Fatalf("publish daily rule: %v", err)
	}

	report, err := r.Advance("s1", time.Date(2026, 1, 21, 23, 59, 0, 0, time.UTC), 100)
	if err != nil {
		t.Fatalf("advance after rule change: %v", err)
	}
	if report.Materialized != 12 || report.Conflicts != 2 || report.Skipped != 2 || report.NextIndex != 17 {
		t.Fatalf("report = %+v, want 12 materialized and 2 conflicts", report)
	}
	skips := r.Skips("s1")
	if len(skips) != 2 {
		t.Fatalf("skips = %d, want 2", len(skips))
	}
	conflictTimes := []time.Time{
		time.Date(2026, 1, 12, 9, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 19, 9, 0, 0, 0, time.UTC),
	}
	for i, skip := range skips {
		if skip.Reason != impl.SkipReasonConflict || !skip.At.Equal(conflictTimes[i]) {
			t.Fatalf("skip[%d] = %+v, want conflict at %v", i, skip, conflictTimes[i])
		}
	}
	instances := r.Instances("s1")
	if len(instances) != 15 {
		t.Fatalf("total instances = %d, want 15", len(instances))
	}
	seen := map[string]bool{}
	for _, instance := range instances {
		if seen[instance.Key] {
			t.Fatalf("duplicate instance key %q", instance.Key)
		}
		seen[instance.Key] = true
	}
}

func TestExceptionSkipsPointWithReason(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.AddException("s1",
		time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC),
		"holiday"); err != nil {
		t.Fatalf("add exception: %v", err)
	}

	report, err := r.Advance("s1", time.Date(2026, 1, 3, 23, 59, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatalf("advance: %v", err)
	}
	if report.Materialized != 2 || report.Skipped != 1 || report.NextIndex != 3 {
		t.Fatalf("report = %+v, want two instances and one skipped point", report)
	}
	skips := r.Skips("s1")
	if len(skips) != 1 {
		t.Fatalf("skips = %d, want 1", len(skips))
	}
	skip := skips[0]
	if !strings.HasPrefix(skip.Reason, impl.SkipReasonException) || !strings.Contains(skip.Reason, "holiday") {
		t.Fatalf("skip reason = %q, want exception reason containing holiday", skip.Reason)
	}
	if !skip.At.Equal(time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("skipped point = %v, want 2026-01-02 09:00", skip.At)
	}
	instances := r.Instances("s1")
	if len(instances) != 2 || instances[1].At.Day() != 3 {
		t.Fatalf("instances = %+v, want Jan 1 and Jan 3", instances)
	}
}

func TestExceptionDoesNotRemoveMaterializedInstance(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.Advance("s1", time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("first advance: %v", err)
	}
	if _, err := r.AddException("s1",
		time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC),
		"stocktake"); err != nil {
		t.Fatalf("add exception: %v", err)
	}

	report, err := r.Advance("s1", time.Date(2026, 1, 3, 23, 59, 0, 0, time.UTC), 10)
	if err != nil {
		t.Fatalf("second advance: %v", err)
	}
	if report.Materialized != 1 || report.Skipped != 1 || report.NextIndex != 3 {
		t.Fatalf("report = %+v, want one new instance and one skip", report)
	}
	instances := r.Instances("s1")
	if len(instances) != 2 {
		t.Fatalf("instances = %d, want the original plus Jan 3", len(instances))
	}
	if instances[0].At.Day() != 1 {
		t.Fatalf("original instance was removed: %+v", instances[0])
	}
}

func TestPauseFreezesCursorAndResumeSkipsInterval(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.Advance("s1", time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("initial advance: %v", err)
	}
	if err := r.Pause("s1", time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("pause: %v", err)
	}

	_, err := r.Advance("s1", time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC), 10)
	if !errors.Is(err, impl.ErrSeriesPaused) {
		t.Fatalf("advance while paused error = %v, want ErrSeriesPaused", err)
	}
	series, _ := r.GetSeries("s1")
	if series.NextIndex != 1 {
		t.Fatalf("cursor while paused = %d, want 1", series.NextIndex)
	}

	resumeReport, err := r.Resume("s1", time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if resumeReport.Skipped != 5 || resumeReport.NextIndex != 6 {
		t.Fatalf("resume report = %+v, want five paused points skipped", resumeReport)
	}
	if _, err := r.Advance("s1", time.Date(2026, 1, 8, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("advance after resume: %v", err)
	}
	instances := r.Instances("s1")
	if len(instances) != 3 {
		t.Fatalf("instances after resume = %d, want Jan 1, 7 and 8", len(instances))
	}
	if instances[1].At.Day() != 7 || instances[2].At.Day() != 8 {
		t.Fatalf("post-resume instances = %v,%v, want Jan 7 and Jan 8", instances[1].At, instances[2].At)
	}
	pausedSkips := 0
	for _, skip := range r.Skips("s1") {
		if skip.Reason == impl.SkipReasonPaused {
			pausedSkips++
		}
	}
	if pausedSkips != 5 {
		t.Fatalf("paused skips = %d, want 5", pausedSkips)
	}
}

func TestInstanceLimitRejectsInsteadOfSilentSkip(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(2)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.Advance("s1", time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("advance to limit: %v", err)
	}

	_, err := r.Advance("s1", time.Date(2026, 1, 3, 23, 59, 0, 0, time.UTC), 10)
	if !errors.Is(err, impl.ErrInstanceLimit) {
		t.Fatalf("advance at limit error = %v, want ErrInstanceLimit", err)
	}
	if got := len(r.Instances("s1")); got != 2 {
		t.Fatalf("instances at limit = %d, want 2", got)
	}
	if got := len(r.Skips("s1")); got != 0 {
		t.Fatalf("skips at limit = %d, want none", got)
	}
}

func TestInvalidRuleRejectedWithoutReplacingCurrentVersion(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := r.CreateSeries("bad", start, dailyRule(24, 0, 1)); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("create invalid series error = %v, want ErrInvalidRule", err)
	}
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))

	if _, err := r.PublishRule("s1", impl.RecurrenceRule{Freq: impl.FreqDaily, Hour: 10, Minute: 0, IntervalDays: 0}); !errors.Is(err, impl.ErrInvalidRule) {
		t.Fatalf("publish invalid rule error = %v, want ErrInvalidRule", err)
	}
	series, ok := r.GetSeries("s1")
	if !ok || series.RuleVersion != 1 || series.Rule.Hour != 9 {
		t.Fatalf("series after rejected publish = %+v, ok=%v, want original version 1", series, ok)
	}
}

func TestSnapshotRestoreContinuesWithoutDuplicates(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.Advance("s1", time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("initial advance: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("snapshot is empty")
	}

	restored := impl.NewProjectRecurrenceRevision(100)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if _, err := restored.Advance("s1", time.Date(2026, 1, 4, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("advance after restore: %v", err)
	}
	instances := restored.Instances("s1")
	if len(instances) != 4 {
		t.Fatalf("instances after restore = %d, want 4", len(instances))
	}
	seen := map[string]bool{}
	for _, instance := range instances {
		if seen[instance.Key] {
			t.Fatalf("duplicate instance key after restore: %q", instance.Key)
		}
		seen[instance.Key] = true
	}
	series, ok := restored.GetSeries("s1")
	if !ok || series.NextIndex != 4 {
		t.Fatalf("restored series = %+v, ok=%v, want cursor 4", series, ok)
	}
}

func TestSnapshotRestoreKeepsSkipsWithoutReskipping(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.Advance("s1", time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("first advance: %v", err)
	}
	if _, err := r.AddException("s1",
		time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC),
		"audit"); err != nil {
		t.Fatalf("add exception: %v", err)
	}
	if _, err := r.Advance("s1", time.Date(2026, 1, 3, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("second advance: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	restored := impl.NewProjectRecurrenceRevision(100)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if got := len(restored.Skips("s1")); got != 1 {
		t.Fatalf("restored skips = %d, want 1", got)
	}
	if _, err := restored.Advance("s1", time.Date(2026, 1, 4, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("advance after restore: %v", err)
	}
	if got := len(restored.Skips("s1")); got != 1 {
		t.Fatalf("skips after advance = %d, want no reskip", got)
	}
	if got := len(restored.Instances("s1")); got != 3 {
		t.Fatalf("instances after restore = %d, want 3", got)
	}
}

func TestResumeActiveSeriesRejected(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))

	_, err := r.Resume("s1", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, impl.ErrNotPaused) {
		t.Fatalf("resume active series error = %v, want ErrNotPaused", err)
	}
}

func TestUnknownSeriesRejected(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(10)
	_, err := r.Advance("missing", time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), 10)
	if !errors.Is(err, impl.ErrSeriesNotFound) {
		t.Fatalf("advance unknown series error = %v, want ErrSeriesNotFound", err)
	}
	if _, ok := r.GetSeries("missing"); ok {
		t.Fatal("unknown series reported as found")
	}
}

func TestConcurrentAdvanceMaterializesEachPointOnce(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(1000)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	until := time.Date(2026, 1, 20, 23, 59, 0, 0, time.UTC)

	const workers = 8
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, errs[index] = r.Advance("s1", until, 100)
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d advance error: %v", i, err)
		}
	}
	instances := r.Instances("s1")
	if len(instances) != 20 {
		t.Fatalf("instances after concurrent advance = %d, want 20", len(instances))
	}
	seen := map[string]bool{}
	for _, instance := range instances {
		if seen[instance.Key] {
			t.Fatalf("duplicate instance key %q", instance.Key)
		}
		seen[instance.Key] = true
	}
	series, _ := r.GetSeries("s1")
	if series.NextIndex != 20 || series.InstanceCount != 20 {
		t.Fatalf("series after concurrent advance = %+v, want 20 points", series)
	}
}

func TestExportReportsSeriesInstancesAndSkips(t *testing.T) {
	r := impl.NewProjectRecurrenceRevision(100)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	newSeries(t, r, "s1", start, dailyRule(9, 0, 1))
	if _, err := r.Advance("s1", time.Date(2026, 1, 1, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("first advance: %v", err)
	}
	if _, err := r.AddException("s1",
		time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 1, 2, 23, 59, 0, 0, time.UTC),
		"maintenance"); err != nil {
		t.Fatalf("add exception: %v", err)
	}
	if _, err := r.Advance("s1", time.Date(2026, 1, 3, 23, 59, 0, 0, time.UTC), 10); err != nil {
		t.Fatalf("second advance: %v", err)
	}

	export, err := r.Export("s1")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if export.Series.ID != "s1" || export.Series.NextIndex != 3 || export.Series.InstanceCount != 2 {
		t.Fatalf("exported series = %+v, want cursor 3 and two instances", export.Series)
	}
	if len(export.Instances) != 2 || len(export.Skips) != 1 {
		t.Fatalf("export counts = %d instances, %d skips, want 2 and 1", len(export.Instances), len(export.Skips))
	}
	if export.Skips[0].Reason == "" || !strings.Contains(export.Skips[0].Reason, "maintenance") {
		t.Fatalf("exported skip = %+v, want maintenance reason", export.Skips[0])
	}
}
