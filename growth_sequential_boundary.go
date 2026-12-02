package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSeriesConfig  = errors.New("invalid series config")
	ErrSeriesExists         = errors.New("series already exists")
	ErrSeriesNotFound       = errors.New("series not found")
	ErrMinSampleInterval    = errors.New("minimum sample interval not met")
	ErrCutoffNotAdvanced    = errors.New("data cutoff not advanced")
	ErrMaxLooksReached      = errors.New("maximum number of looks reached")
	ErrNoVerdict            = errors.New("no verdict formed")
	ErrVerdictAlreadyFrozen = errors.New("verdict already frozen")
	ErrVerdictNotFrozen     = errors.New("verdict not frozen")
	ErrSeriesConcluded      = errors.New("series already concluded")
	ErrSnapshotMismatch     = errors.New("snapshot cutoff mismatch")
	ErrInvalidObservation   = errors.New("invalid observation")
	ErrRestoreFailed        = errors.New("restore failed")
)

// SeriesState describes where an analysis series stands.
type SeriesState string

const (
	SeriesCollecting  SeriesState = "collecting"
	SeriesAnalyzing   SeriesState = "analyzing"
	SeriesContinuing  SeriesState = "continuing"
	SeriesConcluded   SeriesState = "concluded"
	SeriesFixedSample SeriesState = "fixed_sample"
)

// VerdictDirection is the direction of a formed conclusion.
type VerdictDirection string

const (
	VerdictPositive VerdictDirection = "positive"
	VerdictNegative VerdictDirection = "negative"
)

// VerdictState describes whether a conclusion is frozen.
type VerdictState string

const (
	VerdictFormed VerdictState = "formed"
	VerdictFrozen VerdictState = "frozen"
)

// Verdict is a conclusion formed when the statistic crossed the boundary.
type Verdict struct {
	SeriesID       string
	Direction      VerdictDirection
	LookIndex      int
	BoundaryBps    int
	StatisticBps   int
	SnapshotCutoff int64
	State          VerdictState
}

// Series is the current state of one sequential analysis.
type Series struct {
	SeriesID          string
	PlannedSample     int
	MaxLooks          int
	MinSampleInterval int
	State             SeriesState
	LookCount         int
	Verdict           *Verdict
	SnapshotCutoff    int64
	LedgerCount       int
}

// LookResult reports one registered interim analysis.
type LookResult struct {
	SeriesID            string
	LookIndex           int
	CumulativeSample    int
	InformationPermille int
	BoundaryBps         int
	StatisticBps        int
	Crossed             bool
	State               SeriesState
	Verdict             *Verdict
	// Exhausted is true when the look consumed the last allowed analysis
	// without crossing the boundary.
	Exhausted bool
}

// SeriesReport lists every registered look of a series.
type SeriesReport struct {
	SeriesID          string
	PlannedSample     int
	MaxLooks          int
	MinSampleInterval int
	State             SeriesState
	Looks             []LookResult
	HasVerdict        bool
}

// ReplayResult reports a replay against a frozen snapshot.
type ReplayResult struct {
	SeriesID       string
	Direction      VerdictDirection
	SnapshotCutoff int64
	BoundaryBps    int
	StatisticBps   int
	// Matches is true when the replayed statistic equals the statistic that
	// formed the frozen verdict.
	Matches bool
}

// GrowthSequentialBoundary manages sequential analysis boundaries and verdicts.
type GrowthSequentialBoundary struct {
	series map[string]*Series
}

// NewBoundary creates an empty sequential analysis registry.
func NewBoundary() *GrowthSequentialBoundary {
	return &GrowthSequentialBoundary{series: map[string]*Series{}}
}

// OpenSeries creates a sequential analysis with a fixed plan, look limit and
// minimum sample interval.
func (g *GrowthSequentialBoundary) OpenSeries(seriesID string, plannedSample, maxLooks, minSampleInterval int) (Series, error) {
	return Series{}, errNotImplemented
}

// EvaluateBoundary returns the alpha boundary at one information fraction.
func (g *GrowthSequentialBoundary) EvaluateBoundary(seriesID string, cumulativeSample int) (int, error) {
	return 0, errNotImplemented
}

// RegisterLook registers one interim analysis and checks the boundary.
func (g *GrowthSequentialBoundary) RegisterLook(seriesID string, cumulativeSample, statisticBps int, cutoff int64) (LookResult, error) {
	return LookResult{}, errNotImplemented
}

// FreezeVerdict freezes a verdict that was formed by a boundary crossing.
func (g *GrowthSequentialBoundary) FreezeVerdict(seriesID string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Verdict returns the current verdict of a series.
func (g *GrowthSequentialBoundary) Verdict(seriesID string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// AppendObservation appends new observations to the series ledger without
// changing any frozen conclusion.
func (g *GrowthSequentialBoundary) AppendObservation(seriesID string, count int, cutoff int64) (int, error) {
	return 0, errNotImplemented
}

// ReplayWithSnapshot replays a statistic against the frozen data cutoff.
func (g *GrowthSequentialBoundary) ReplayWithSnapshot(seriesID string, cutoff int64, statisticBps int) (ReplayResult, error) {
	return ReplayResult{}, errNotImplemented
}

// ExhaustLooks reports whether the series moved to the fixed-sample ending.
func (g *GrowthSequentialBoundary) ExhaustLooks(seriesID string) (bool, error) {
	return false, errNotImplemented
}

// ReportSeries returns every registered look with its boundary and state.
func (g *GrowthSequentialBoundary) ReportSeries(seriesID string) (SeriesReport, error) {
	return SeriesReport{}, errNotImplemented
}

// SeriesState reports the current series state.
func (g *GrowthSequentialBoundary) SeriesState(seriesID string) (SeriesState, error) {
	return "", errNotImplemented
}

// LedgerCount returns how many observations were appended after the analysis
// series started.
func (g *GrowthSequentialBoundary) LedgerCount(seriesID string) (int, error) {
	return 0, errNotImplemented
}

// SnapshotCutoff returns the frozen data cutoff of the verdict.
func (g *GrowthSequentialBoundary) SnapshotCutoff(seriesID string) (int64, error) {
	return 0, errNotImplemented
}

// Export serializes the boundary state for recovery.
func (g *GrowthSequentialBoundary) Export() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the boundary state from a previously exported payload.
func (g *GrowthSequentialBoundary) Restore(data []byte) error {
	return errNotImplemented
}
