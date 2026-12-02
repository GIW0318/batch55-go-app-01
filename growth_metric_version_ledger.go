package task

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidExperiment     = errors.New("invalid experiment definition")
	ErrExperimentExists      = errors.New("experiment already exists")
	ErrExperimentNotFound    = errors.New("experiment not found")
	ErrInvalidDefinition     = errors.New("invalid metric definition")
	ErrDefinitionNotFound    = errors.New("metric definition not found")
	ErrNoEffectiveDefinition = errors.New("no effective metric definition")
	ErrGenerationNotFound    = errors.New("generation not found")
	ErrGenerationNotReady    = errors.New("generation not ready")
	ErrCoverageIncomplete    = errors.New("generation coverage incomplete")
	ErrEventExists           = errors.New("event id already exists")
)

// DefinitionState enumerates the lifecycle of a metric definition version.
type DefinitionState string

const (
	DefinitionDraft      DefinitionState = "draft"
	DefinitionPublished  DefinitionState = "published"
	DefinitionSuperseded DefinitionState = "superseded"
)

// GenerationState enumerates the lifecycle of an analysis generation.
type GenerationState string

const (
	GenerationBuilding GenerationState = "building"
	GenerationActive   GenerationState = "active"
	GenerationRetired  GenerationState = "retired"
)

// MetricDefinition is one versioned metric formula and its effective window.
type MetricDefinition struct {
	ID            string
	ExperimentID  string
	Version       int
	Formula       string
	State         DefinitionState
	EffectiveFrom time.Time
	EffectiveTo   time.Time
}

// AnalysisGeneration binds one experiment analysis to exactly one metric version.
type AnalysisGeneration struct {
	ID                string
	ExperimentID      string
	DefinitionVersion int
	DataCutoff        time.Time
	State             GenerationState
	ReadOnly          bool
	CoverageVerified  bool
	ExpectedEvents    int
	CoveredEvents     int
}

// RawEvent is one immutable experiment event.
type RawEvent struct {
	ID           string
	ExperimentID string
	OccurredAt   time.Time
	ArrivedAt    time.Time
	Value        int64
}

// GenerationResult is one read-only generation result.
type GenerationResult struct {
	GenerationID      string
	DefinitionVersion int
	EventCount        int
	TotalValue        int64
	ReadOnly          bool
}

// GenerationDiff compares two ready generations.
type GenerationDiff struct {
	LeftID            string
	RightID           string
	LeftValue         int64
	RightValue        int64
	DeltaValue        int64
	DefinitionChanged bool
}

// MetricExplanation explains which definition applies at one instant.
type MetricExplanation struct {
	ExperimentID string
	Version      int
	Formula      string
	WindowIndex  int
	WindowStart  time.Time
	WindowEnd    time.Time
}

type experimentRecord struct {
	windowStart           time.Time
	windowSize            time.Duration
	nextDefinitionVersion int
	nextGenerationNumber  int
}

type definitionKey struct {
	experimentID string
	version      int
}

// GrowthMetricVersionLedger owns definitions, raw events and analysis generations.
type GrowthMetricVersionLedger struct {
	mu          sync.RWMutex
	experiments map[string]*experimentRecord
	definitions map[definitionKey]*MetricDefinition
	events      map[string]RawEvent
	generations map[string]*AnalysisGeneration
}

// NewGrowthMetricVersionLedger creates an empty metric version ledger.
func NewGrowthMetricVersionLedger() *GrowthMetricVersionLedger {
	return &GrowthMetricVersionLedger{
		experiments: map[string]*experimentRecord{},
		definitions: map[definitionKey]*MetricDefinition{},
		events:      map[string]RawEvent{},
		generations: map[string]*AnalysisGeneration{},
	}
}

func (g *GrowthMetricVersionLedger) initializeLocked() {
	if g.experiments == nil {
		g.experiments = map[string]*experimentRecord{}
	}
	if g.definitions == nil {
		g.definitions = map[definitionKey]*MetricDefinition{}
	}
	if g.events == nil {
		g.events = map[string]RawEvent{}
	}
	if g.generations == nil {
		g.generations = map[string]*AnalysisGeneration{}
	}
}

func nextWindowBoundary(windowStart time.Time, windowSize time.Duration, submittedAt time.Time) time.Time {
	if !submittedAt.After(windowStart) {
		return windowStart
	}

	elapsed := submittedAt.Sub(windowStart)
	boundaryIndex := elapsed / windowSize
	if elapsed%windowSize != 0 {
		boundaryIndex++
	}
	return windowStart.Add(boundaryIndex * windowSize)
}

func windowIndexAt(windowStart time.Time, windowSize time.Duration, at time.Time) int {
	elapsed := at.Sub(windowStart)
	index := int(elapsed / windowSize)
	if elapsed < 0 && elapsed%windowSize != 0 {
		index--
	}
	return index
}

func (g *GrowthMetricVersionLedger) definitionAtLocked(experimentID string, at time.Time) (MetricDefinition, bool) {
	var matched *MetricDefinition
	for _, definition := range g.definitions {
		if definition.ExperimentID != experimentID || definition.EffectiveFrom.IsZero() {
			continue
		}
		if at.Before(definition.EffectiveFrom) {
			continue
		}
		if !definition.EffectiveTo.IsZero() && !at.Before(definition.EffectiveTo) {
			continue
		}
		if matched == nil || definition.EffectiveFrom.After(matched.EffectiveFrom) ||
			(definition.EffectiveFrom.Equal(matched.EffectiveFrom) && definition.Version > matched.Version) {
			matched = definition
		}
	}
	if matched == nil {
		return MetricDefinition{}, false
	}
	return *matched, true
}

func (g *GrowthMetricVersionLedger) reconcileDefinitionsLocked(experimentID string) {
	var scheduled []*MetricDefinition
	for _, definition := range g.definitions {
		if definition.ExperimentID == experimentID && !definition.EffectiveFrom.IsZero() {
			scheduled = append(scheduled, definition)
		}
	}

	sort.Slice(scheduled, func(left, right int) bool {
		if scheduled[left].EffectiveFrom.Equal(scheduled[right].EffectiveFrom) {
			return scheduled[left].Version < scheduled[right].Version
		}
		return scheduled[left].EffectiveFrom.Before(scheduled[right].EffectiveFrom)
	})

	for index, definition := range scheduled {
		if index+1 < len(scheduled) {
			definition.EffectiveTo = scheduled[index+1].EffectiveFrom
			definition.State = DefinitionSuperseded
			continue
		}
		definition.EffectiveTo = time.Time{}
		definition.State = DefinitionPublished
	}
}

func (g *GrowthMetricVersionLedger) generationResultLocked(generation *AnalysisGeneration) GenerationResult {
	eventCount := 0
	var totalValue int64
	for _, event := range g.events {
		if event.ExperimentID != generation.ExperimentID {
			continue
		}
		if event.OccurredAt.Before(generation.DataCutoff) {
			eventCount++
			totalValue += event.Value
		}
	}

	return GenerationResult{
		GenerationID:      generation.ID,
		DefinitionVersion: generation.DefinitionVersion,
		EventCount:        eventCount,
		TotalValue:        totalValue,
		ReadOnly:          generation.ReadOnly || generation.State == GenerationRetired,
	}
}

// DefineExperiment registers an experiment and its fixed analysis windows.
func (g *GrowthMetricVersionLedger) DefineExperiment(experimentID string, windowStart time.Time, windowSize time.Duration) error {
	if experimentID == "" || windowStart.IsZero() || windowSize <= 0 {
		return fmt.Errorf("%w: experiment id, non-zero window start and positive window size are required", ErrInvalidExperiment)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initializeLocked()

	windowStart = windowStart.UTC()
	if _, exists := g.experiments[experimentID]; exists {
		return fmt.Errorf("%w: %s", ErrExperimentExists, experimentID)
	}

	g.experiments[experimentID] = &experimentRecord{
		windowStart: windowStart,
		windowSize:  windowSize,
	}
	return nil
}

// PublishDefinition creates a new draft definition version.
func (g *GrowthMetricVersionLedger) PublishDefinition(experimentID, formula string) (MetricDefinition, error) {
	if strings.TrimSpace(formula) == "" {
		return MetricDefinition{}, fmt.Errorf("%w: formula must not be empty", ErrInvalidDefinition)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initializeLocked()

	experiment, exists := g.experiments[experimentID]
	if !exists {
		return MetricDefinition{}, fmt.Errorf("%w: %s", ErrExperimentNotFound, experimentID)
	}

	experiment.nextDefinitionVersion++
	version := experiment.nextDefinitionVersion
	definition := &MetricDefinition{
		ID:            fmt.Sprintf("definition-%s-%d", experimentID, version),
		ExperimentID:  experimentID,
		Version:       version,
		Formula:       formula,
		State:         DefinitionDraft,
		EffectiveFrom: time.Time{},
		EffectiveTo:   time.Time{},
	}
	g.definitions[definitionKey{experimentID: experimentID, version: version}] = definition
	return *definition, nil
}

// ScheduleSwitch publishes a draft version at the next complete analysis window boundary.
func (g *GrowthMetricVersionLedger) ScheduleSwitch(experimentID string, version int, at time.Time) (MetricDefinition, error) {
	at = at.UTC()

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initializeLocked()

	experiment, exists := g.experiments[experimentID]
	if !exists {
		return MetricDefinition{}, fmt.Errorf("%w: %s", ErrExperimentNotFound, experimentID)
	}

	key := definitionKey{experimentID: experimentID, version: version}
	definition, exists := g.definitions[key]
	if !exists {
		return MetricDefinition{}, fmt.Errorf("%w: experiment %s version %d", ErrDefinitionNotFound, experimentID, version)
	}
	if definition.State != DefinitionDraft {
		return MetricDefinition{}, fmt.Errorf("%w: version %d has already been scheduled or used", ErrInvalidDefinition, version)
	}

	effectiveFrom := nextWindowBoundary(experiment.windowStart, experiment.windowSize, at)

	definition.EffectiveFrom = effectiveFrom
	definition.State = DefinitionPublished
	g.reconcileDefinitionsLocked(experimentID)
	return *definition, nil
}

// DefinitionAt returns the definition effective at one instant.
func (g *GrowthMetricVersionLedger) DefinitionAt(experimentID string, at time.Time) (MetricDefinition, bool) {
	at = at.UTC()
	g.mu.RLock()
	defer g.mu.RUnlock()

	return g.definitionAtLocked(experimentID, at)
}

// RecordEvent stores one raw experiment event.
func (g *GrowthMetricVersionLedger) RecordEvent(eventID, experimentID string, occurredAt, arrivedAt time.Time, value int64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initializeLocked()

	if _, exists := g.experiments[experimentID]; !exists {
		return fmt.Errorf("%w: %s", ErrExperimentNotFound, experimentID)
	}
	if _, exists := g.events[eventID]; exists {
		return fmt.Errorf("%w: %s", ErrEventExists, eventID)
	}

	g.events[eventID] = RawEvent{
		ID:           eventID,
		ExperimentID: experimentID,
		OccurredAt:   occurredAt.UTC(),
		ArrivedAt:    arrivedAt.UTC(),
		Value:        value,
	}
	return nil
}

// BuildGeneration starts a generation bound to the definition effective at cutoff.
func (g *GrowthMetricVersionLedger) BuildGeneration(experimentID string, cutoff time.Time) (AnalysisGeneration, error) {
	cutoff = cutoff.UTC()

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initializeLocked()

	experiment, exists := g.experiments[experimentID]
	if !exists {
		return AnalysisGeneration{}, fmt.Errorf("%w: %s", ErrExperimentNotFound, experimentID)
	}

	definition, effective := g.definitionAtLocked(experimentID, cutoff)
	if !effective {
		return AnalysisGeneration{}, fmt.Errorf("%w: experiment %s at %s", ErrNoEffectiveDefinition, experimentID, cutoff)
	}

	expectedEvents := 0
	for _, event := range g.events {
		if event.ExperimentID == experimentID && event.OccurredAt.Before(cutoff) {
			expectedEvents++
		}
	}

	experiment.nextGenerationNumber++
	generationID := fmt.Sprintf("generation-%s-%d", experimentID, experiment.nextGenerationNumber)
	generation := &AnalysisGeneration{
		ID:                generationID,
		ExperimentID:      experimentID,
		DefinitionVersion: definition.Version,
		DataCutoff:        cutoff,
		State:             GenerationBuilding,
		ReadOnly:          false,
		CoverageVerified:  false,
		ExpectedEvents:    expectedEvents,
		CoveredEvents:     0,
	}
	g.generations[generationID] = generation
	return *generation, nil
}

// VerifyCoverage records how many raw events a generation has covered.
func (g *GrowthMetricVersionLedger) VerifyCoverage(generationID string, covered int) (AnalysisGeneration, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	generation, exists := g.generations[generationID]
	if !exists {
		return AnalysisGeneration{}, fmt.Errorf("%w: %s", ErrGenerationNotFound, generationID)
	}
	if generation.State != GenerationBuilding {
		return *generation, fmt.Errorf("%w: generation %s is %s", ErrGenerationNotReady, generationID, generation.State)
	}

	generation.CoveredEvents = covered
	if covered != generation.ExpectedEvents {
		generation.CoverageVerified = false
		return *generation, fmt.Errorf("%w: covered %d of expected %d", ErrCoverageIncomplete, covered, generation.ExpectedEvents)
	}

	generation.CoverageVerified = true
	return *generation, nil
}

// ActivateGeneration promotes a covered generation to active.
func (g *GrowthMetricVersionLedger) ActivateGeneration(generationID string) (AnalysisGeneration, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	generation, exists := g.generations[generationID]
	if !exists {
		return AnalysisGeneration{}, fmt.Errorf("%w: %s", ErrGenerationNotFound, generationID)
	}
	if generation.State == GenerationActive {
		return *generation, nil
	}
	if generation.State == GenerationRetired {
		return *generation, fmt.Errorf("%w: retired generation %s is read-only", ErrGenerationNotReady, generationID)
	}
	if !generation.CoverageVerified || generation.CoveredEvents != generation.ExpectedEvents {
		return *generation, fmt.Errorf("%w: generation %s coverage is %d/%d", ErrCoverageIncomplete, generationID, generation.CoveredEvents, generation.ExpectedEvents)
	}

	generation.State = GenerationActive
	generation.ReadOnly = false
	for _, other := range g.generations {
		if other.ExperimentID == generation.ExperimentID && other.ID != generation.ID &&
			other.State == GenerationActive {
			other.State = GenerationRetired
			other.ReadOnly = true
		}
	}
	return *generation, nil
}

// RetireGeneration turns an active generation into a read-only one.
func (g *GrowthMetricVersionLedger) RetireGeneration(generationID string) (AnalysisGeneration, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	generation, exists := g.generations[generationID]
	if !exists {
		return AnalysisGeneration{}, fmt.Errorf("%w: %s", ErrGenerationNotFound, generationID)
	}
	if generation.State == GenerationRetired {
		return *generation, nil
	}
	if generation.State != GenerationActive {
		return *generation, fmt.Errorf("%w: only an active generation can be retired", ErrGenerationNotReady)
	}

	generation.State = GenerationRetired
	generation.ReadOnly = true
	return *generation, nil
}

// Generation returns one generation by id.
func (g *GrowthMetricVersionLedger) Generation(generationID string) (AnalysisGeneration, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	generation, exists := g.generations[generationID]
	if !exists {
		return AnalysisGeneration{}, false
	}
	return *generation, true
}

// Result returns the result of one active or retired generation.
func (g *GrowthMetricVersionLedger) Result(generationID string) (GenerationResult, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	generation, exists := g.generations[generationID]
	if !exists {
		return GenerationResult{}, fmt.Errorf("%w: %s", ErrGenerationNotFound, generationID)
	}
	if generation.State == GenerationBuilding {
		return GenerationResult{}, fmt.Errorf("%w: %s", ErrGenerationNotReady, generationID)
	}
	return g.generationResultLocked(generation), nil
}

// CompareGenerations compares two ready generations.
func (g *GrowthMetricVersionLedger) CompareGenerations(leftID, rightID string) (GenerationDiff, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	left, leftExists := g.generations[leftID]
	if !leftExists {
		return GenerationDiff{}, fmt.Errorf("%w: left %s", ErrGenerationNotFound, leftID)
	}
	right, rightExists := g.generations[rightID]
	if !rightExists {
		return GenerationDiff{}, fmt.Errorf("%w: right %s", ErrGenerationNotFound, rightID)
	}
	if left.State == GenerationBuilding || right.State == GenerationBuilding {
		return GenerationDiff{}, fmt.Errorf("%w: both generations must be active or retired", ErrGenerationNotReady)
	}

	leftResult := g.generationResultLocked(left)
	rightResult := g.generationResultLocked(right)
	return GenerationDiff{
		LeftID:            leftID,
		RightID:           rightID,
		LeftValue:         leftResult.TotalValue,
		RightValue:        rightResult.TotalValue,
		DeltaValue:        rightResult.TotalValue - leftResult.TotalValue,
		DefinitionChanged: left.DefinitionVersion != right.DefinitionVersion,
	}, nil
}

// ExplainMetric explains the definition and window in effect at one instant.
func (g *GrowthMetricVersionLedger) ExplainMetric(experimentID string, at time.Time) (MetricExplanation, error) {
	at = at.UTC()

	g.mu.RLock()
	experiment, experimentExists := g.experiments[experimentID]
	definition, effective := MetricDefinition{}, false
	if experimentExists {
		definition, effective = g.definitionAtLocked(experimentID, at)
	}
	g.mu.RUnlock()

	if !experimentExists {
		return MetricExplanation{}, fmt.Errorf("%w: %s", ErrExperimentNotFound, experimentID)
	}
	if !effective {
		return MetricExplanation{}, fmt.Errorf("%w: experiment %s at %s", ErrNoEffectiveDefinition, experimentID, at)
	}

	windowIndex := windowIndexAt(experiment.windowStart, experiment.windowSize, at)
	windowStart := experiment.windowStart.Add(time.Duration(windowIndex) * experiment.windowSize)
	windowEnd := windowStart.Add(experiment.windowSize)
	return MetricExplanation{
		ExperimentID: experimentID,
		Version:      definition.Version,
		Formula:      definition.Formula,
		WindowIndex:  windowIndex,
		WindowStart:  windowStart.UTC(),
		WindowEnd:    windowEnd.UTC(),
	}, nil
}
