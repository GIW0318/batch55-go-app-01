package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-growth-03"
)

func mustOpen(t *testing.T, g *impl.GrowthSequentialBoundary, seriesID string, plannedSample, maxLooks, minSampleInterval int) impl.Series {
	t.Helper()
	series, err := g.OpenSeries(seriesID, plannedSample, maxLooks, minSampleInterval)
	if err != nil {
		t.Fatalf("OpenSeries(%q) returned error: %v", seriesID, err)
	}
	return series
}

func mustLook(t *testing.T, g *impl.GrowthSequentialBoundary, seriesID string, cumulativeSample, statisticBps int, cutoff int64) impl.LookResult {
	t.Helper()
	result, err := g.RegisterLook(seriesID, cumulativeSample, statisticBps, cutoff)
	if err != nil {
		t.Fatalf("RegisterLook(%q, %d) returned error: %v", seriesID, cumulativeSample, err)
	}
	return result
}

func mustCross(t *testing.T, g *impl.GrowthSequentialBoundary, seriesID string, cumulativeSample int, cutoff int64) impl.LookResult {
	t.Helper()
	boundary, err := g.EvaluateBoundary(seriesID, cumulativeSample)
	if err != nil {
		t.Fatalf("EvaluateBoundary(%q, %d) returned error: %v", seriesID, cumulativeSample, err)
	}
	if boundary <= 0 {
		t.Fatalf("boundary at sample %d = %d, want positive", cumulativeSample, boundary)
	}
	return mustLook(t, g, seriesID, cumulativeSample, boundary, cutoff)
}

func TestOpenSeriesRejectsInvalidConfig(t *testing.T) {
	g := impl.NewBoundary()
	if _, err := g.OpenSeries("series-1", 0, 5, 100); !errors.Is(err, impl.ErrInvalidSeriesConfig) {
		t.Fatalf("invalid planned sample error = %v, want %v", err, impl.ErrInvalidSeriesConfig)
	}
}

func TestFirstLookRequiresMinimumSample(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	if _, err := g.RegisterLook("series-1", 50, 0, 100); !errors.Is(err, impl.ErrMinSampleInterval) {
		t.Fatalf("first look error = %v, want %v", err, impl.ErrMinSampleInterval)
	}
}

func TestSecondLookMustRespectSampleInterval(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	mustLook(t, g, "series-1", 100, 0, 100)
	if _, err := g.RegisterLook("series-1", 150, 0, 200); !errors.Is(err, impl.ErrMinSampleInterval) {
		t.Fatalf("second look error = %v, want %v", err, impl.ErrMinSampleInterval)
	}
	result := mustLook(t, g, "series-1", 250, 0, 300)
	if result.LookIndex != 2 {
		t.Fatalf("look index = %d, want 2", result.LookIndex)
	}
}

func TestLookBelowBoundaryContinues(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	result := mustLook(t, g, "series-1", 100, 0, 100)
	if result.Crossed {
		t.Fatalf("statistic 0 crossed the boundary")
	}
	if result.State != impl.SeriesContinuing {
		t.Fatalf("state = %q, want %q", result.State, impl.SeriesContinuing)
	}
	if result.LookIndex != 1 || result.CumulativeSample != 100 {
		t.Fatalf("look = %+v, want index 1 at sample 100", result)
	}
	if result.BoundaryBps <= 0 {
		t.Fatalf("boundary = %d, want positive", result.BoundaryBps)
	}
	if result.Verdict != nil {
		t.Fatalf("verdict formed without crossing: %+v", result.Verdict)
	}
}

func TestBoundaryNonIncreasingWithInformation(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	early, err := g.EvaluateBoundary("series-1", 250)
	if err != nil {
		t.Fatalf("EvaluateBoundary early returned error: %v", err)
	}
	late, err := g.EvaluateBoundary("series-1", 750)
	if err != nil {
		t.Fatalf("EvaluateBoundary late returned error: %v", err)
	}
	if early <= 0 || late <= 0 {
		t.Fatalf("boundaries = %d/%d, want positive", early, late)
	}
	if late > early {
		t.Fatalf("boundary grew from %d to %d with information", early, late)
	}
}

func TestBoundaryIndependentOfLookHistory(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-a", 1000, 5, 100)
	mustOpen(t, g, "series-b", 1000, 5, 100)
	mustLook(t, g, "series-a", 200, 0, 100)
	withHistory, err := g.EvaluateBoundary("series-a", 600)
	if err != nil {
		t.Fatalf("EvaluateBoundary with history returned error: %v", err)
	}
	withoutHistory, err := g.EvaluateBoundary("series-b", 600)
	if err != nil {
		t.Fatalf("EvaluateBoundary without history returned error: %v", err)
	}
	if withHistory != withoutHistory {
		t.Fatalf("boundaries = %d/%d, want equal at same information fraction", withHistory, withoutHistory)
	}
}

func TestCrossingFormsVerdict(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	result := mustCross(t, g, "series-1", 200, 500)
	if !result.Crossed {
		t.Fatalf("statistic at boundary did not cross")
	}
	if result.Verdict == nil {
		t.Fatalf("verdict = nil after crossing")
	}
	if result.Verdict.Direction != impl.VerdictPositive {
		t.Fatalf("direction = %q, want %q", result.Verdict.Direction, impl.VerdictPositive)
	}
	if result.Verdict.State != impl.VerdictFormed {
		t.Fatalf("verdict state = %q, want %q", result.Verdict.State, impl.VerdictFormed)
	}
	if result.Verdict.LookIndex != 1 || result.Verdict.SnapshotCutoff != 500 {
		t.Fatalf("verdict = %+v, want look 1 at cutoff 500", result.Verdict)
	}
	if result.State != impl.SeriesConcluded {
		t.Fatalf("look state = %q, want %q", result.State, impl.SeriesConcluded)
	}
	state, err := g.SeriesState("series-1")
	if err != nil {
		t.Fatalf("SeriesState returned error: %v", err)
	}
	if state != impl.SeriesConcluded {
		t.Fatalf("series state = %q, want %q", state, impl.SeriesConcluded)
	}
}

func TestFreezeVerdictLocksSnapshot(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	mustCross(t, g, "series-1", 200, 500)
	frozen, err := g.FreezeVerdict("series-1")
	if err != nil {
		t.Fatalf("FreezeVerdict returned error: %v", err)
	}
	if frozen.State != impl.VerdictFrozen || frozen.SnapshotCutoff != 500 {
		t.Fatalf("frozen verdict = %+v, want frozen at cutoff 500", frozen)
	}
	if _, err := g.FreezeVerdict("series-1"); !errors.Is(err, impl.ErrVerdictAlreadyFrozen) {
		t.Fatalf("second FreezeVerdict error = %v, want %v", err, impl.ErrVerdictAlreadyFrozen)
	}
	verdict, err := g.Verdict("series-1")
	if err != nil {
		t.Fatalf("Verdict returned error: %v", err)
	}
	if verdict.State != impl.VerdictFrozen {
		t.Fatalf("queried verdict state = %q, want frozen", verdict.State)
	}
	cutoff, err := g.SnapshotCutoff("series-1")
	if err != nil {
		t.Fatalf("SnapshotCutoff returned error: %v", err)
	}
	if cutoff != 500 {
		t.Fatalf("snapshot cutoff = %d, want 500", cutoff)
	}
}

func TestFreezeVerdictRequiresCrossing(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	mustLook(t, g, "series-1", 100, 0, 100)
	mustLook(t, g, "series-1", 200, 0, 200)
	if _, err := g.FreezeVerdict("series-1"); !errors.Is(err, impl.ErrNoVerdict) {
		t.Fatalf("FreezeVerdict without crossing error = %v, want %v", err, impl.ErrNoVerdict)
	}
}

func TestAppendObservationUpdatesLedgerCount(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	mustLook(t, g, "series-1", 100, 0, 100)
	first, err := g.AppendObservation("series-1", 40, 150)
	if err != nil {
		t.Fatalf("AppendObservation returned error: %v", err)
	}
	if first != 40 {
		t.Fatalf("ledger total after first append = %d, want 40", first)
	}
	second, err := g.AppendObservation("series-1", 60, 200)
	if err != nil {
		t.Fatalf("second AppendObservation returned error: %v", err)
	}
	if second != 100 {
		t.Fatalf("ledger total after second append = %d, want 100", second)
	}
	ledger, err := g.LedgerCount("series-1")
	if err != nil {
		t.Fatalf("LedgerCount returned error: %v", err)
	}
	if ledger != second {
		t.Fatalf("ledger count = %d, want %d after two appends", ledger, second)
	}
}

func TestReplayRequiresVerdict(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	if _, err := g.ReplayWithSnapshot("series-1", 100, 0); !errors.Is(err, impl.ErrNoVerdict) {
		t.Fatalf("replay without verdict error = %v, want %v", err, impl.ErrNoVerdict)
	}
}

func TestReplayWithSameSnapshotReproducesVerdict(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	result := mustCross(t, g, "series-1", 200, 500)
	if _, err := g.FreezeVerdict("series-1"); err != nil {
		t.Fatalf("FreezeVerdict returned error: %v", err)
	}
	replay, err := g.ReplayWithSnapshot("series-1", 500, result.StatisticBps)
	if err != nil {
		t.Fatalf("ReplayWithSnapshot returned error: %v", err)
	}
	if !replay.Matches {
		t.Fatalf("replay did not match the frozen statistic")
	}
	if replay.Direction != result.Verdict.Direction {
		t.Fatalf("replay direction = %q, want %q", replay.Direction, result.Verdict.Direction)
	}
	if replay.SnapshotCutoff != 500 || replay.BoundaryBps != result.Verdict.BoundaryBps {
		t.Fatalf("replay = %+v, want same cutoff and boundary", replay)
	}
}

func TestReplayWithDifferentCutoffRejected(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	result := mustCross(t, g, "series-1", 200, 500)
	if _, err := g.FreezeVerdict("series-1"); err != nil {
		t.Fatalf("FreezeVerdict returned error: %v", err)
	}
	if _, err := g.ReplayWithSnapshot("series-1", 501, result.StatisticBps); !errors.Is(err, impl.ErrSnapshotMismatch) {
		t.Fatalf("replay with other cutoff error = %v, want %v", err, impl.ErrSnapshotMismatch)
	}
}

func TestFifthLookWithoutCrossingMovesToFixedSample(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	var last impl.LookResult
	for i := 1; i <= 5; i++ {
		last = mustLook(t, g, "series-1", i*100, 0, int64(i*100))
	}
	if last.State != impl.SeriesFixedSample || !last.Exhausted {
		t.Fatalf("fifth look state/exhausted = %q/%v, want fixed_sample/true", last.State, last.Exhausted)
	}
	state, err := g.SeriesState("series-1")
	if err != nil {
		t.Fatalf("SeriesState returned error: %v", err)
	}
	if state != impl.SeriesFixedSample {
		t.Fatalf("series state = %q, want %q", state, impl.SeriesFixedSample)
	}
	exhausted, err := g.ExhaustLooks("series-1")
	if err != nil {
		t.Fatalf("ExhaustLooks returned error: %v", err)
	}
	if !exhausted {
		t.Fatalf("ExhaustLooks = false after five looks")
	}
	if _, err := g.RegisterLook("series-1", 600, 0, 600); !errors.Is(err, impl.ErrMaxLooksReached) {
		t.Fatalf("sixth look error = %v, want %v", err, impl.ErrMaxLooksReached)
	}
}

func TestReportSeriesListsLooksAndBoundaries(t *testing.T) {
	g := impl.NewBoundary()
	mustOpen(t, g, "series-1", 1000, 5, 100)
	for i := 1; i <= 3; i++ {
		mustLook(t, g, "series-1", i*100, 0, int64(i*100))
	}
	report, err := g.ReportSeries("series-1")
	if err != nil {
		t.Fatalf("ReportSeries returned error: %v", err)
	}
	if len(report.Looks) != 3 {
		t.Fatalf("report looks = %d, want 3", len(report.Looks))
	}
	if report.HasVerdict {
		t.Fatalf("report has verdict without crossing")
	}
	if report.State != impl.SeriesContinuing {
		t.Fatalf("report state = %q, want %q", report.State, impl.SeriesContinuing)
	}
	previous := 0
	for i, look := range report.Looks {
		if look.LookIndex != i+1 {
			t.Fatalf("look %d index = %d, want %d", i, look.LookIndex, i+1)
		}
		boundary, err := g.EvaluateBoundary("series-1", look.CumulativeSample)
		if err != nil {
			t.Fatalf("EvaluateBoundary returned error: %v", err)
		}
		if look.BoundaryBps != boundary {
			t.Fatalf("look %d boundary = %d, want %d", i, look.BoundaryBps, boundary)
		}
		if i > 0 && look.BoundaryBps > previous {
			t.Fatalf("boundary grew from %d to %d", previous, look.BoundaryBps)
		}
		previous = look.BoundaryBps
	}
}
