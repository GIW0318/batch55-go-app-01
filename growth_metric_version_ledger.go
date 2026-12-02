package task

import (
	"errors"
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

// GrowthMetricVersionLedger owns definitions, raw events and analysis generations.
type GrowthMetricVersionLedger struct {
}

// NewGrowthMetricVersionLedger creates an empty metric version ledger.
func NewGrowthMetricVersionLedger() *GrowthMetricVersionLedger {
	return &GrowthMetricVersionLedger{}
}

// DefineExperiment registers an experiment and its fixed analysis windows.
func (g *GrowthMetricVersionLedger) DefineExperiment(experimentID string, windowStart time.Time, windowSize time.Duration) error {
	return errNotImplemented
}

// PublishDefinition creates a new draft definition version.
func (g *GrowthMetricVersionLedger) PublishDefinition(experimentID, formula string) (MetricDefinition, error) {
	return MetricDefinition{}, errNotImplemented
}

// ScheduleSwitch publishes a draft version at the next complete analysis window boundary.
func (g *GrowthMetricVersionLedger) ScheduleSwitch(experimentID string, version int, at time.Time) (MetricDefinition, error) {
	return MetricDefinition{}, errNotImplemented
}

// DefinitionAt returns the definition effective at one instant.
func (g *GrowthMetricVersionLedger) DefinitionAt(experimentID string, at time.Time) (MetricDefinition, bool) {
	return MetricDefinition{}, false
}

// RecordEvent stores one raw experiment event.
func (g *GrowthMetricVersionLedger) RecordEvent(eventID, experimentID string, occurredAt, arrivedAt time.Time, value int64) error {
	return errNotImplemented
}

// BuildGeneration starts a generation bound to the definition effective at cutoff.
func (g *GrowthMetricVersionLedger) BuildGeneration(experimentID string, cutoff time.Time) (AnalysisGeneration, error) {
	return AnalysisGeneration{}, errNotImplemented
}

// VerifyCoverage records how many raw events a generation has covered.
func (g *GrowthMetricVersionLedger) VerifyCoverage(generationID string, covered int) (AnalysisGeneration, error) {
	return AnalysisGeneration{}, errNotImplemented
}

// ActivateGeneration promotes a covered generation to active.
func (g *GrowthMetricVersionLedger) ActivateGeneration(generationID string) (AnalysisGeneration, error) {
	return AnalysisGeneration{}, errNotImplemented
}

// RetireGeneration turns an active generation into a read-only one.
func (g *GrowthMetricVersionLedger) RetireGeneration(generationID string) (AnalysisGeneration, error) {
	return AnalysisGeneration{}, errNotImplemented
}

// Generation returns one generation by id.
func (g *GrowthMetricVersionLedger) Generation(generationID string) (AnalysisGeneration, bool) {
	return AnalysisGeneration{}, false
}

// Result returns the result of one active or retired generation.
func (g *GrowthMetricVersionLedger) Result(generationID string) (GenerationResult, error) {
	return GenerationResult{}, errNotImplemented
}

// CompareGenerations compares two ready generations.
func (g *GrowthMetricVersionLedger) CompareGenerations(leftID, rightID string) (GenerationDiff, error) {
	return GenerationDiff{}, errNotImplemented
}

// ExplainMetric explains the definition and window in effect at one instant.
func (g *GrowthMetricVersionLedger) ExplainMetric(experimentID string, at time.Time) (MetricExplanation, error) {
	return MetricExplanation{}, errNotImplemented
}
