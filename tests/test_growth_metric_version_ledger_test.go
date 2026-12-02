package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-growth-04"
)

var growthWindowStart = time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)

func newGrowthLedger(t *testing.T) *impl.GrowthMetricVersionLedger {
	t.Helper()
	g := impl.NewGrowthMetricVersionLedger()
	if err := g.DefineExperiment("exp-1", growthWindowStart, time.Hour); err != nil {
		t.Fatalf("define experiment: %v", err)
	}
	return g
}

func publishAndSchedule(t *testing.T, g *impl.GrowthMetricVersionLedger, formula string, at time.Time) impl.MetricDefinition {
	t.Helper()
	def, err := g.PublishDefinition("exp-1", formula)
	if err != nil {
		t.Fatalf("publish definition: %v", err)
	}
	scheduled, err := g.ScheduleSwitch("exp-1", def.Version, at)
	if err != nil {
		t.Fatalf("schedule switch: %v", err)
	}
	return scheduled
}

func recordGrowthEvent(t *testing.T, g *impl.GrowthMetricVersionLedger, id string, occurred time.Time, value int64) {
	t.Helper()
	if err := g.RecordEvent(id, "exp-1", occurred, occurred, value); err != nil {
		t.Fatalf("record event %s: %v", id, err)
	}
}

func TestDefineExperimentValidatesWindowSize(t *testing.T) {
	g := impl.NewGrowthMetricVersionLedger()
	if err := g.DefineExperiment("", growthWindowStart, time.Hour); !errors.Is(err, impl.ErrInvalidExperiment) {
		t.Fatalf("empty id: got %v, want ErrInvalidExperiment", err)
	}
	if err := g.DefineExperiment("exp-1", growthWindowStart, 0); !errors.Is(err, impl.ErrInvalidExperiment) {
		t.Fatalf("zero window: got %v, want ErrInvalidExperiment", err)
	}
	if err := g.DefineExperiment("exp-1", growthWindowStart, time.Hour); err != nil {
		t.Fatalf("valid experiment: %v", err)
	}
	if err := g.DefineExperiment("exp-1", growthWindowStart, time.Hour); !errors.Is(err, impl.ErrExperimentExists) {
		t.Fatalf("duplicate experiment: got %v, want ErrExperimentExists", err)
	}
}

func TestPublishDefinitionCreatesDraftVersion(t *testing.T) {
	g := newGrowthLedger(t)
	first, err := g.PublishDefinition("exp-1", "clicks/views")
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	if first.Version != 1 {
		t.Fatalf("version = %d, want 1", first.Version)
	}
	if first.State != impl.DefinitionDraft {
		t.Fatalf("state = %q, want %q", first.State, impl.DefinitionDraft)
	}
	if !first.EffectiveFrom.IsZero() {
		t.Fatalf("draft must not be effective, got %v", first.EffectiveFrom)
	}
	if _, ok := g.DefinitionAt("exp-1", growthWindowStart); ok {
		t.Fatalf("draft definition must not be effective")
	}
	second, err := g.PublishDefinition("exp-1", "clicks/sessions")
	if err != nil {
		t.Fatalf("second publish: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("second version = %d, want 2", second.Version)
	}
	if _, err := g.PublishDefinition("exp-1", "   "); !errors.Is(err, impl.ErrInvalidDefinition) {
		t.Fatalf("empty formula: got %v, want ErrInvalidDefinition", err)
	}
}

func TestScheduleSwitchAtBoundaryPublishesDefinition(t *testing.T) {
	g := newGrowthLedger(t)
	scheduled := publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	if scheduled.State != impl.DefinitionPublished {
		t.Fatalf("state = %q, want %q", scheduled.State, impl.DefinitionPublished)
	}
	if !scheduled.EffectiveFrom.Equal(growthWindowStart) {
		t.Fatalf("effective from = %v, want %v", scheduled.EffectiveFrom, growthWindowStart)
	}
	effective, ok := g.DefinitionAt("exp-1", growthWindowStart)
	if !ok || effective.Version != 1 {
		t.Fatalf("definition at boundary = %+v ok=%v", effective, ok)
	}
	if _, ok := g.DefinitionAt("exp-1", growthWindowStart.Add(-time.Second)); ok {
		t.Fatalf("definition must not be effective before its boundary")
	}
}

func TestScheduleLaterVersionSupersedesPrevious(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	later := growthWindowStart.Add(2 * time.Hour)
	second := publishAndSchedule(t, g, "clicks/sessions", later)
	if second.Version != 2 || second.State != impl.DefinitionPublished {
		t.Fatalf("unexpected second version: %+v", second)
	}
	atOne := growthWindowStart.Add(time.Hour)
	old, ok := g.DefinitionAt("exp-1", atOne)
	if !ok || old.Version != 1 {
		t.Fatalf("definition at one hour = %+v ok=%v", old, ok)
	}
	if old.State != impl.DefinitionSuperseded {
		t.Fatalf("old definition state = %q, want %q", old.State, impl.DefinitionSuperseded)
	}
	if !old.EffectiveTo.Equal(later) {
		t.Fatalf("old effective to = %v, want %v", old.EffectiveTo, later)
	}
	atTwo := growthWindowStart.Add(2 * time.Hour)
	current, ok := g.DefinitionAt("exp-1", atTwo)
	if !ok || current.Version != 2 {
		t.Fatalf("definition at two hours = %+v ok=%v", current, ok)
	}
}

func TestActiveGenerationKeepsDefinitionVersion(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	recordGrowthEvent(t, g, "ev-2", growthWindowStart.Add(20*time.Minute), 20)
	gen, err := g.BuildGeneration("exp-1", growthWindowStart.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if _, err := g.VerifyCoverage(gen.ID, 2); err != nil {
		t.Fatalf("verify coverage: %v", err)
	}
	if _, err := g.ActivateGeneration(gen.ID); err != nil {
		t.Fatalf("activate: %v", err)
	}
	publishAndSchedule(t, g, "clicks/sessions", growthWindowStart.Add(4*time.Hour))
	stored, ok := g.Generation(gen.ID)
	if !ok {
		t.Fatalf("generation must exist")
	}
	if stored.DefinitionVersion != 1 {
		t.Fatalf("generation definition version = %d, want 1", stored.DefinitionVersion)
	}
	result, err := g.Result(gen.ID)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	if result.DefinitionVersion != 1 || result.TotalValue != 30 {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestBuildGenerationBindsVersionAndCountsEvents(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 1)
	recordGrowthEvent(t, g, "ev-2", growthWindowStart.Add(20*time.Minute), 2)
	recordGrowthEvent(t, g, "ev-3", growthWindowStart.Add(30*time.Minute), 3)
	recordGrowthEvent(t, g, "ev-4", growthWindowStart.Add(4*time.Hour), 4)
	cutoff := growthWindowStart.Add(3 * time.Hour)
	gen, err := g.BuildGeneration("exp-1", cutoff)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if gen.ID == "" {
		t.Fatalf("generation id must not be empty")
	}
	if gen.State != impl.GenerationBuilding {
		t.Fatalf("state = %q, want %q", gen.State, impl.GenerationBuilding)
	}
	if gen.DefinitionVersion != 1 {
		t.Fatalf("definition version = %d, want 1", gen.DefinitionVersion)
	}
	if !gen.DataCutoff.Equal(cutoff) {
		t.Fatalf("cutoff = %v, want %v", gen.DataCutoff, cutoff)
	}
	if gen.ExpectedEvents != 3 {
		t.Fatalf("expected events = %d, want 3", gen.ExpectedEvents)
	}
	if gen.ReadOnly {
		t.Fatalf("building generation must not be read-only")
	}
}

func TestActivateSecondGenerationRetiresFirst(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	first, err := g.BuildGeneration("exp-1", growthWindowStart.Add(time.Hour))
	if err != nil {
		t.Fatalf("build first: %v", err)
	}
	if _, err := g.VerifyCoverage(first.ID, 1); err != nil {
		t.Fatalf("verify first: %v", err)
	}
	if _, err := g.ActivateGeneration(first.ID); err != nil {
		t.Fatalf("activate first: %v", err)
	}
	second, err := g.BuildGeneration("exp-1", growthWindowStart.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("build second: %v", err)
	}
	if _, err := g.VerifyCoverage(second.ID, 1); err != nil {
		t.Fatalf("verify second: %v", err)
	}
	activated, err := g.ActivateGeneration(second.ID)
	if err != nil {
		t.Fatalf("activate second: %v", err)
	}
	if activated.State != impl.GenerationActive || activated.ReadOnly {
		t.Fatalf("unexpected second generation: %+v", activated)
	}
	old, _ := g.Generation(first.ID)
	if old.State != impl.GenerationRetired {
		t.Fatalf("old generation state = %q, want %q", old.State, impl.GenerationRetired)
	}
	if !old.ReadOnly {
		t.Fatalf("retired generation must be read-only")
	}
}

func TestVerifyCoverageIncompleteKeepsBuilding(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	for index := 0; index < 3; index++ {
		recordGrowthEvent(t, g, "ev-"+string(rune('1'+index)), growthWindowStart.Add(time.Duration(10+index*10)*time.Minute), int64(index+1))
	}
	gen, err := g.BuildGeneration("exp-1", growthWindowStart.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	updated, err := g.VerifyCoverage(gen.ID, 2)
	if !errors.Is(err, impl.ErrCoverageIncomplete) {
		t.Fatalf("partial coverage: got %v, want ErrCoverageIncomplete", err)
	}
	if updated.State != impl.GenerationBuilding {
		t.Fatalf("state = %q, want %q", updated.State, impl.GenerationBuilding)
	}
	if updated.CoverageVerified {
		t.Fatalf("partial coverage must not be marked verified")
	}
	if updated.CoveredEvents != 2 {
		t.Fatalf("covered events = %d, want 2", updated.CoveredEvents)
	}
}

func TestActivateRequiresVerifiedCoverage(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	gen, err := g.BuildGeneration("exp-1", growthWindowStart.Add(time.Hour))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if _, err := g.ActivateGeneration(gen.ID); !errors.Is(err, impl.ErrCoverageIncomplete) {
		t.Fatalf("activate without coverage: got %v, want ErrCoverageIncomplete", err)
	}
	stored, _ := g.Generation(gen.ID)
	if stored.State != impl.GenerationBuilding {
		t.Fatalf("state = %q, want %q", stored.State, impl.GenerationBuilding)
	}
}

func TestActivateGenerationSetsActive(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	recordGrowthEvent(t, g, "ev-2", growthWindowStart.Add(20*time.Minute), 20)
	gen, err := g.BuildGeneration("exp-1", growthWindowStart.Add(time.Hour))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	verified, err := g.VerifyCoverage(gen.ID, 2)
	if err != nil {
		t.Fatalf("full coverage: %v", err)
	}
	if !verified.CoverageVerified {
		t.Fatalf("full coverage must be marked verified")
	}
	activated, err := g.ActivateGeneration(gen.ID)
	if err != nil {
		t.Fatalf("activate: %v", err)
	}
	if activated.State != impl.GenerationActive {
		t.Fatalf("state = %q, want %q", activated.State, impl.GenerationActive)
	}
	if activated.ReadOnly {
		t.Fatalf("active generation must not be read-only")
	}
}

func TestResultRequiresReadyGeneration(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	gen, err := g.BuildGeneration("exp-1", growthWindowStart.Add(time.Hour))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if _, err := g.Result(gen.ID); !errors.Is(err, impl.ErrGenerationNotReady) {
		t.Fatalf("result on building generation: got %v, want ErrGenerationNotReady", err)
	}
}

func TestResultSumsEventsBeforeCutoff(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	recordGrowthEvent(t, g, "ev-2", growthWindowStart.Add(70*time.Minute), 20)
	recordGrowthEvent(t, g, "ev-3", growthWindowStart.Add(130*time.Minute), 30)
	recordGrowthEvent(t, g, "ev-4", growthWindowStart.Add(190*time.Minute), 100)
	gen, err := g.BuildGeneration("exp-1", growthWindowStart.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if _, err := g.VerifyCoverage(gen.ID, 3); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := g.ActivateGeneration(gen.ID); err != nil {
		t.Fatalf("activate: %v", err)
	}
	result, err := g.Result(gen.ID)
	if err != nil {
		t.Fatalf("result: %v", err)
	}
	if result.GenerationID != gen.ID || result.DefinitionVersion != 1 {
		t.Fatalf("unexpected result identity: %+v", result)
	}
	if result.EventCount != 3 || result.TotalValue != 60 {
		t.Fatalf("unexpected result totals: %+v", result)
	}
	if result.ReadOnly {
		t.Fatalf("active result must not be read-only")
	}
}

func TestRetireGenerationKeepsReadOnlyResult(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	recordGrowthEvent(t, g, "ev-2", growthWindowStart.Add(20*time.Minute), 20)
	gen, err := g.BuildGeneration("exp-1", growthWindowStart.Add(time.Hour))
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if _, err := g.VerifyCoverage(gen.ID, 2); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if _, err := g.ActivateGeneration(gen.ID); err != nil {
		t.Fatalf("activate: %v", err)
	}
	retired, err := g.RetireGeneration(gen.ID)
	if err != nil {
		t.Fatalf("retire: %v", err)
	}
	if retired.State != impl.GenerationRetired || !retired.ReadOnly {
		t.Fatalf("unexpected retired generation: %+v", retired)
	}
	result, err := g.Result(gen.ID)
	if err != nil {
		t.Fatalf("result after retire: %v", err)
	}
	if result.TotalValue != 30 || !result.ReadOnly {
		t.Fatalf("unexpected retired result: %+v", result)
	}
}

func TestCompareGenerationsReportsDelta(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	recordGrowthEvent(t, g, "ev-1", growthWindowStart.Add(10*time.Minute), 10)
	recordGrowthEvent(t, g, "ev-2", growthWindowStart.Add(70*time.Minute), 20)
	first, err := g.BuildGeneration("exp-1", growthWindowStart.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("build first: %v", err)
	}
	if _, err := g.VerifyCoverage(first.ID, 2); err != nil {
		t.Fatalf("verify first: %v", err)
	}
	if _, err := g.ActivateGeneration(first.ID); err != nil {
		t.Fatalf("activate first: %v", err)
	}
	publishAndSchedule(t, g, "clicks/sessions", growthWindowStart.Add(2*time.Hour))
	recordGrowthEvent(t, g, "ev-3", growthWindowStart.Add(130*time.Minute), 50)
	second, err := g.BuildGeneration("exp-1", growthWindowStart.Add(3*time.Hour))
	if err != nil {
		t.Fatalf("build second: %v", err)
	}
	if _, err := g.VerifyCoverage(second.ID, 3); err != nil {
		t.Fatalf("verify second: %v", err)
	}
	if _, err := g.ActivateGeneration(second.ID); err != nil {
		t.Fatalf("activate second: %v", err)
	}
	diff, err := g.CompareGenerations(first.ID, second.ID)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if diff.LeftValue != 30 || diff.RightValue != 80 || diff.DeltaValue != 50 {
		t.Fatalf("unexpected diff values: %+v", diff)
	}
	if !diff.DefinitionChanged {
		t.Fatalf("definition change must be reported")
	}
}

func TestExplainMetricReportsVersionAndWindow(t *testing.T) {
	g := newGrowthLedger(t)
	publishAndSchedule(t, g, "clicks/views", growthWindowStart)
	explanation, err := g.ExplainMetric("exp-1", growthWindowStart.Add(90*time.Minute))
	if err != nil {
		t.Fatalf("explain: %v", err)
	}
	if explanation.Version != 1 || explanation.Formula != "clicks/views" {
		t.Fatalf("unexpected explanation: %+v", explanation)
	}
	if explanation.WindowIndex != 1 {
		t.Fatalf("window index = %d, want 1", explanation.WindowIndex)
	}
	if !explanation.WindowStart.Equal(growthWindowStart.Add(time.Hour)) || !explanation.WindowEnd.Equal(growthWindowStart.Add(2*time.Hour)) {
		t.Fatalf("unexpected window bounds: %+v", explanation)
	}
	publishAndSchedule(t, g, "clicks/sessions", growthWindowStart.Add(2*time.Hour))
	afterSwitch, err := g.ExplainMetric("exp-1", growthWindowStart.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("explain after switch: %v", err)
	}
	if afterSwitch.Version != 2 || afterSwitch.Formula != "clicks/sessions" {
		t.Fatalf("unexpected explanation after switch: %+v", afterSwitch)
	}
}
