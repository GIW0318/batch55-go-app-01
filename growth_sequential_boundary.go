package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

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

const (
	boundaryFullInfoBps = 200
	boundaryFloorBps    = 1
	boundaryExportV1    = 1
)

// boundarySnapshot is the immutable data bound to a crossing verdict.
type boundarySnapshot struct {
	cutoff              int64
	cumulativeSample    int
	informationPermille int
	boundaryBps         int
	statisticBps        int
}

// ledgerEntry is one append-only observation row.
type ledgerEntry struct {
	Seq    int   `json:"seq"`
	Count  int   `json:"count"`
	Cutoff int64 `json:"cutoff"`
}

// seriesState is the internal mutable state of one series. All access is
// guarded by GrowthSequentialBoundary.mu.
type seriesState struct {
	id                string
	plannedSample     int
	maxLooks          int
	minSampleInterval int
	state             SeriesState
	looks             []LookResult
	lookCount         int
	lastSample        int
	lastCutoff        int64
	verdict           *Verdict
	snapshot          *boundarySnapshot
	ledger            []ledgerEntry
	ledgerTotal       int
}

// GrowthSequentialBoundary manages sequential analysis boundaries and verdicts.
type GrowthSequentialBoundary struct {
	mu     sync.RWMutex
	series map[string]*seriesState
}

// NewBoundary creates an empty sequential analysis registry.
func NewBoundary() *GrowthSequentialBoundary {
	return &GrowthSequentialBoundary{series: make(map[string]*seriesState)}
}

// OpenSeries creates a sequential analysis with a fixed plan, look limit and
// minimum sample interval.
func (g *GrowthSequentialBoundary) OpenSeries(seriesID string, plannedSample, maxLooks, minSampleInterval int) (Series, error) {
	if seriesID == "" || plannedSample <= 0 || maxLooks <= 0 || minSampleInterval <= 0 {
		return Series{}, ErrInvalidSeriesConfig
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.series[seriesID]; exists {
		return Series{}, ErrSeriesExists
	}

	state := &seriesState{
		id:                seriesID,
		plannedSample:     plannedSample,
		maxLooks:          maxLooks,
		minSampleInterval: minSampleInterval,
		state:             SeriesCollecting,
	}
	g.series[seriesID] = state
	return state.seriesDTO(), nil
}

// EvaluateBoundary returns the alpha boundary at one information fraction.
// The boundary is a pure function of cumulativeSample/plannedSample and is
// independent of how many looks have already been registered.
func (g *GrowthSequentialBoundary) EvaluateBoundary(seriesID string, cumulativeSample int) (int, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return 0, ErrSeriesNotFound
	}
	if cumulativeSample < 0 {
		return 0, ErrInvalidSeriesConfig
	}
	return boundaryBps(state.plannedSample, cumulativeSample), nil
}

// RegisterLook registers one interim analysis and checks the boundary.
// Rejected looks consume no sequence number and advance no boundary.
func (g *GrowthSequentialBoundary) RegisterLook(seriesID string, cumulativeSample, statisticBps int, cutoff int64) (LookResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state, ok := g.series[seriesID]
	if !ok {
		return LookResult{}, ErrSeriesNotFound
	}

	switch state.state {
	case SeriesConcluded:
		return LookResult{}, ErrSeriesConcluded
	case SeriesFixedSample:
		return LookResult{}, ErrMaxLooksReached
	}

	if cumulativeSample < 0 {
		return LookResult{}, ErrInvalidSeriesConfig
	}
	if state.lookCount >= state.maxLooks {
		return LookResult{}, ErrMaxLooksReached
	}

	if state.lookCount == 0 {
		if cumulativeSample < state.minSampleInterval {
			return LookResult{}, ErrMinSampleInterval
		}
	} else if cumulativeSample-state.lastSample < state.minSampleInterval {
		return LookResult{}, ErrMinSampleInterval
	}

	if cutoff <= state.lastCutoff {
		return LookResult{}, ErrCutoffNotAdvanced
	}

	boundary := boundaryBps(state.plannedSample, cumulativeSample)
	lookIndex := state.lookCount + 1
	crossed := absInt(statisticBps) >= boundary

	look := LookResult{
		SeriesID:            seriesID,
		LookIndex:           lookIndex,
		CumulativeSample:    cumulativeSample,
		InformationPermille: informationPermille(state.plannedSample, cumulativeSample),
		BoundaryBps:         boundary,
		StatisticBps:        statisticBps,
		Crossed:             crossed,
	}

	state.lookCount = lookIndex
	state.lastSample = cumulativeSample
	state.lastCutoff = cutoff

	if crossed {
		direction := VerdictPositive
		if statisticBps < 0 {
			direction = VerdictNegative
		}

		verdict := &Verdict{
			SeriesID:       seriesID,
			Direction:      direction,
			LookIndex:      lookIndex,
			BoundaryBps:    boundary,
			StatisticBps:   statisticBps,
			SnapshotCutoff: cutoff,
			State:          VerdictFormed,
		}
		state.verdict = verdict
		state.snapshot = &boundarySnapshot{
			cutoff:              cutoff,
			cumulativeSample:    cumulativeSample,
			informationPermille: look.InformationPermille,
			boundaryBps:         boundary,
			statisticBps:        statisticBps,
		}
		state.state = SeriesConcluded

		look.State = SeriesConcluded
		verdictCopy := *verdict
		look.Verdict = &verdictCopy
		state.looks = append(state.looks, look)
		return look, nil
	}

	if lookIndex >= state.maxLooks {
		state.state = SeriesFixedSample
		look.State = SeriesFixedSample
		look.Exhausted = true
	} else {
		state.state = SeriesContinuing
		look.State = SeriesContinuing
	}

	state.looks = append(state.looks, look)
	return look, nil
}

// FreezeVerdict freezes a verdict that was formed by a boundary crossing.
// Freezing is a one-way transition; the verdict and its snapshot stay read-only.
func (g *GrowthSequentialBoundary) FreezeVerdict(seriesID string) (Verdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state, ok := g.series[seriesID]
	if !ok {
		return Verdict{}, ErrSeriesNotFound
	}
	if state.verdict == nil {
		return Verdict{}, ErrNoVerdict
	}
	if state.verdict.State == VerdictFrozen {
		return Verdict{}, ErrVerdictAlreadyFrozen
	}

	state.verdict.State = VerdictFrozen
	return *state.verdict, nil
}

// Verdict returns the current verdict of a series (formed or frozen).
func (g *GrowthSequentialBoundary) Verdict(seriesID string) (Verdict, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return Verdict{}, ErrSeriesNotFound
	}
	if state.verdict == nil {
		return Verdict{}, ErrNoVerdict
	}
	return *state.verdict, nil
}

// AppendObservation appends new observations to the series ledger without
// changing any formed or frozen conclusion, snapshot cutoff or look sequence.
// Late backfill events are accepted here regardless of their cutoff.
func (g *GrowthSequentialBoundary) AppendObservation(seriesID string, count int, cutoff int64) (int, error) {
	if count <= 0 {
		return 0, ErrInvalidObservation
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	state, ok := g.series[seriesID]
	if !ok {
		return 0, ErrSeriesNotFound
	}

	state.ledger = append(state.ledger, ledgerEntry{
		Seq:    len(state.ledger) + 1,
		Count:  count,
		Cutoff: cutoff,
	})
	state.ledgerTotal += count
	return state.ledgerTotal, nil
}

// ReplayWithSnapshot replays a statistic against the pinned verdict snapshot.
// Only the cutoff recorded at crossing is accepted; the same snapshot always
// reproduces the recorded direction and boundary.
func (g *GrowthSequentialBoundary) ReplayWithSnapshot(seriesID string, cutoff int64, statisticBps int) (ReplayResult, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return ReplayResult{}, ErrSeriesNotFound
	}
	if state.verdict == nil {
		return ReplayResult{}, ErrNoVerdict
	}
	if cutoff != state.verdict.SnapshotCutoff {
		return ReplayResult{}, ErrSnapshotMismatch
	}

	return ReplayResult{
		SeriesID:       seriesID,
		Direction:      state.verdict.Direction,
		SnapshotCutoff: state.verdict.SnapshotCutoff,
		BoundaryBps:    state.verdict.BoundaryBps,
		StatisticBps:   statisticBps,
		Matches:        statisticBps == state.verdict.StatisticBps,
	}, nil
}

// ExhaustLooks reports whether the series reached its fixed-sample ending
// after the last allowed look failed to cross.
func (g *GrowthSequentialBoundary) ExhaustLooks(seriesID string) (bool, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return false, ErrSeriesNotFound
	}
	return state.state == SeriesFixedSample, nil
}

// StopEarly finalizes a series that the experiment stopped before its look
// budget was consumed. Without a verdict, the last registered look remains the
// final basis and the series moves to the fixed-sample ending.
func (g *GrowthSequentialBoundary) StopEarly(seriesID string) (SeriesState, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	state, ok := g.series[seriesID]
	if !ok {
		return "", ErrSeriesNotFound
	}
	if state.verdict == nil && state.state != SeriesFixedSample {
		state.state = SeriesFixedSample
	}
	return state.state, nil
}

// ReportSeries returns every registered look with its boundary and state.
// Look sequence numbers are contiguous from 1 because rejected looks never
// register.
func (g *GrowthSequentialBoundary) ReportSeries(seriesID string) (SeriesReport, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return SeriesReport{}, ErrSeriesNotFound
	}

	report := SeriesReport{
		SeriesID:          seriesID,
		PlannedSample:     state.plannedSample,
		MaxLooks:          state.maxLooks,
		MinSampleInterval: state.minSampleInterval,
		State:             state.state,
		HasVerdict:        state.verdict != nil,
		Looks:             make([]LookResult, 0, len(state.looks)),
	}

	for _, look := range state.looks {
		clone := look
		if clone.Verdict != nil && state.verdict != nil {
			verdictCopy := *state.verdict
			clone.Verdict = &verdictCopy
		}
		report.Looks = append(report.Looks, clone)
	}
	return report, nil
}

// SeriesState reports the current series state.
func (g *GrowthSequentialBoundary) SeriesState(seriesID string) (SeriesState, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return "", ErrSeriesNotFound
	}
	return state.state, nil
}

// LedgerCount returns how many observations were appended to the series ledger.
func (g *GrowthSequentialBoundary) LedgerCount(seriesID string) (int, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return 0, ErrSeriesNotFound
	}
	return state.ledgerTotal, nil
}

// SnapshotCutoff returns the data cutoff pinned by the formed verdict snapshot.
func (g *GrowthSequentialBoundary) SnapshotCutoff(seriesID string) (int64, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	state, ok := g.series[seriesID]
	if !ok {
		return 0, ErrSeriesNotFound
	}
	if state.verdict == nil {
		return 0, ErrNoVerdict
	}
	return state.verdict.SnapshotCutoff, nil
}

type boundaryExport struct {
	Version int            `json:"version"`
	Series  []seriesExport `json:"series"`
}

type seriesExport struct {
	ID                string          `json:"id"`
	PlannedSample     int             `json:"planned_sample"`
	MaxLooks          int             `json:"max_looks"`
	MinSampleInterval int             `json:"min_sample_interval"`
	State             SeriesState     `json:"state"`
	LookCount         int             `json:"look_count"`
	LastSample        int             `json:"last_sample"`
	LastCutoff        int64           `json:"last_cutoff"`
	Looks             []LookResult    `json:"looks"`
	Verdict           *Verdict        `json:"verdict"`
	Snapshot          *snapshotExport `json:"snapshot"`
	Ledger            []ledgerEntry   `json:"ledger"`
	LedgerTotal       int             `json:"ledger_total"`
}

type snapshotExport struct {
	Cutoff              int64 `json:"cutoff"`
	CumulativeSample    int   `json:"cumulative_sample"`
	InformationPermille int   `json:"information_permille"`
	BoundaryBps         int   `json:"boundary_bps"`
	StatisticBps        int   `json:"statistic_bps"`
}

// Export serializes the boundary state for recovery.
func (g *GrowthSequentialBoundary) Export() ([]byte, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	payload := boundaryExport{Version: boundaryExportV1}
	for _, state := range g.series {
		item := seriesExport{
			ID:                state.id,
			PlannedSample:     state.plannedSample,
			MaxLooks:          state.maxLooks,
			MinSampleInterval: state.minSampleInterval,
			State:             state.state,
			LookCount:         state.lookCount,
			LastSample:        state.lastSample,
			LastCutoff:        state.lastCutoff,
			Looks:             append([]LookResult(nil), state.looks...),
			Ledger:            append([]ledgerEntry(nil), state.ledger...),
			LedgerTotal:       state.ledgerTotal,
		}
		if state.verdict != nil {
			verdictCopy := *state.verdict
			item.Verdict = &verdictCopy
		}
		if state.snapshot != nil {
			item.Snapshot = &snapshotExport{
				Cutoff:              state.snapshot.cutoff,
				CumulativeSample:    state.snapshot.cumulativeSample,
				InformationPermille: state.snapshot.informationPermille,
				BoundaryBps:         state.snapshot.boundaryBps,
				StatisticBps:        state.snapshot.statisticBps,
			}
		}
		payload.Series = append(payload.Series, item)
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("export boundary: %w", err)
	}
	return data, nil
}

// Restore replaces the boundary state from a previously exported payload.
func (g *GrowthSequentialBoundary) Restore(data []byte) error {
	var payload boundaryExport
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %v", ErrRestoreFailed, err)
	}
	if payload.Version != boundaryExportV1 {
		return fmt.Errorf("%w: unsupported payload version %d", ErrRestoreFailed, payload.Version)
	}

	restored := make(map[string]*seriesState, len(payload.Series))
	for _, item := range payload.Series {
		if item.ID == "" || item.PlannedSample <= 0 || item.MaxLooks <= 0 || item.MinSampleInterval <= 0 {
			return fmt.Errorf("%w: invalid series configuration", ErrRestoreFailed)
		}
		switch item.State {
		case SeriesCollecting, SeriesAnalyzing, SeriesContinuing, SeriesConcluded, SeriesFixedSample:
		default:
			return fmt.Errorf("%w: unknown series state %q", ErrRestoreFailed, item.State)
		}
		if _, exists := restored[item.ID]; exists {
			return fmt.Errorf("%w: duplicate series %q", ErrRestoreFailed, item.ID)
		}

		state := &seriesState{
			id:                item.ID,
			plannedSample:     item.PlannedSample,
			maxLooks:          item.MaxLooks,
			minSampleInterval: item.MinSampleInterval,
			state:             item.State,
			looks:             item.Looks,
			lookCount:         item.LookCount,
			lastSample:        item.LastSample,
			lastCutoff:        item.LastCutoff,
			ledger:            item.Ledger,
			ledgerTotal:       item.LedgerTotal,
		}
		if item.Verdict != nil {
			verdictCopy := *item.Verdict
			state.verdict = &verdictCopy
		}
		if item.Snapshot != nil {
			state.snapshot = &boundarySnapshot{
				cutoff:              item.Snapshot.Cutoff,
				cumulativeSample:    item.Snapshot.CumulativeSample,
				informationPermille: item.Snapshot.InformationPermille,
				boundaryBps:         item.Snapshot.BoundaryBps,
				statisticBps:        item.Snapshot.StatisticBps,
			}
		}
		restored[item.ID] = state
	}

	g.mu.Lock()
	g.series = restored
	g.mu.Unlock()
	return nil
}

func (s *seriesState) seriesDTO() Series {
	dto := Series{
		SeriesID:          s.id,
		PlannedSample:     s.plannedSample,
		MaxLooks:          s.maxLooks,
		MinSampleInterval: s.minSampleInterval,
		State:             s.state,
		LookCount:         s.lookCount,
		LedgerCount:       s.ledgerTotal,
	}
	if s.verdict != nil {
		verdictCopy := *s.verdict
		dto.Verdict = &verdictCopy
		dto.SnapshotCutoff = s.verdict.SnapshotCutoff
	}
	return dto
}

// boundaryBps is the sequential boundary in basis points at one information
// fraction. It is a non-increasing function of the cumulative sample share of
// the fixed planned sample, so later looks never face a higher boundary.
func boundaryBps(plannedSample, cumulativeSample int) int {
	if plannedSample <= 0 {
		return boundaryFloorBps
	}
	if cumulativeSample <= 0 {
		boundary := boundaryFullInfoBps * int(integerSqrt(int64(plannedSample)))
		if boundary < boundaryFloorBps {
			return boundaryFloorBps
		}
		return boundary
	}

	numerator := int64(boundaryFullInfoBps) * integerSqrt(int64(plannedSample))
	denominator := integerSqrt(int64(cumulativeSample))
	boundary := int(numerator / denominator)
	if boundary < boundaryFloorBps {
		return boundaryFloorBps
	}
	return boundary
}

func informationPermille(plannedSample, cumulativeSample int) int {
	if plannedSample <= 0 || cumulativeSample <= 0 {
		return 0
	}
	return int(int64(cumulativeSample) * 1000 / int64(plannedSample))
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

// integerSqrt returns floor(sqrt(value)) for non-negative values.
func integerSqrt(value int64) int64 {
	if value <= 0 {
		return 0
	}
	var low, high int64 = 0, 1 << 32
	for low+1 < high {
		mid := low + (high-low)/2
		if mid <= value/mid {
			low = mid
		} else {
			high = mid
		}
	}
	return low
}
