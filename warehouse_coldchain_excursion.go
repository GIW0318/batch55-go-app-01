package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrBatchNotFound          = errors.New("coldchain batch not found")
	ErrInvalidTime            = errors.New("invalid sample time")
	ErrExcursionOpen          = errors.New("an excursion interval is already open")
	ErrNoOpenExcursion        = errors.New("no open excursion interval")
	ErrAssessmentNotAllowed   = errors.New("batch is not pending assessment")
	ErrAssessmentOpen         = errors.New("another assessment is still open")
	ErrAssessmentNotFound     = errors.New("assessment not found")
	ErrAssessmentState        = errors.New("assessment state conflict")
	ErrAssessmentNotConcluded = errors.New("assessment has no conclusion yet")
	ErrStaleConclusion        = errors.New("conclusion does not match current cumulative version")
	ErrScrapped               = errors.New("batch has been scrapped")
	ErrInvalidOutcome         = errors.New("invalid disposition outcome")
	ErrBadSnapshot            = errors.New("malformed coldchain snapshot")
)

// LimitCelsius is the temperature above which an excursion interval runs.
const LimitCelsius = 8.0

// Disposition outcomes.
const (
	OutcomeRelease   = "release"
	OutcomeDowngrade = "downgrade"
	OutcomeScrap     = "scrap"
)

// BatchTempState is the temperature-control state of one batch.
type BatchTempState int

const (
	TempNormal BatchTempState = iota
	TempExcursion
	TempPendingAssessment
	TempReleased
	TempDowngraded
	TempScrapped
)

// IntervalState is the lifecycle state of one excursion interval.
type IntervalState int

const (
	IntervalRunning IntervalState = iota
	IntervalPaused
	IntervalResumed
	IntervalClosed
)

// AssessmentState is the lifecycle state of one assessment sheet.
type AssessmentState int

const (
	AssessmentOpen AssessmentState = iota
	AssessmentConcluded
	AssessmentExecuted
)

// Sample is one temperature reading of a batch.
type Sample struct {
	At      time.Time
	Celsius float64
}

// OffsetSnapshot is the cumulative excursion account of one batch.
type OffsetSnapshot struct {
	BatchID string
	ZoneID  string
	Minutes int
	Version int
	State   BatchTempState
}

// ExcursionInterval is one continuous excursion interval.
type ExcursionInterval struct {
	ID       string
	BatchID  string
	State    IntervalState
	OpenedAt time.Time
	ClosedAt time.Time
	Minutes  int
}

// Assessment is one assessment sheet bound to a cumulative version.
type Assessment struct {
	ID           string
	BatchID      string
	BoundVersion int
	State        AssessmentState
	Outcome      string
	Note         string
}

// intervalRecord is the interval book: the exported projection plus the
// start of the currently timed segment.
type intervalRecord struct {
	info         ExcursionInterval
	segmentStart time.Time
}

// batchAccount keeps the sample ledger, the cumulative offset account and
// the interval history of one batch as separate books, together with the
// assessment chain bound to cumulative versions.
type batchAccount struct {
	id          string
	zoneID      string
	samples     []Sample
	minutes     int
	version     int
	state       BatchTempState
	intervals   []*intervalRecord
	assessments []*Assessment
}

// WarehouseColdchainExcursion owns coldchain samples, cumulative excursion
// accounts and disposition assessments.
type WarehouseColdchainExcursion struct {
	mu            sync.Mutex
	limitMinutes  int
	batches       map[string]*batchAccount
	assessments   map[string]*Assessment
	intervalSeq   int
	assessmentSeq int
}

// NewWarehouseColdchainExcursion creates an accumulator whose cumulative
// excursion limit is limitMinutes.
func NewWarehouseColdchainExcursion(limitMinutes int) *WarehouseColdchainExcursion {
	return &WarehouseColdchainExcursion{
		limitMinutes: limitMinutes,
		batches:      make(map[string]*batchAccount),
		assessments:  make(map[string]*Assessment),
	}
}

// initLocked lazily initializes the maps so a zero-value receiver stays usable.
func (w *WarehouseColdchainExcursion) initLocked() {
	if w.batches == nil {
		w.batches = make(map[string]*batchAccount)
	}
	if w.assessments == nil {
		w.assessments = make(map[string]*Assessment)
	}
}

func (w *WarehouseColdchainExcursion) accountLocked(batchID string) *batchAccount {
	return w.batches[batchID]
}

// RecordSample stores one temperature reading and keeps the sample ledger
// sorted by observation time, merging out-of-order arrivals by time. Samples
// never rewrite the cumulative account or an executed conclusion; excursion
// minutes are registered through OpenExcursion/CloseExcursion.
func (w *WarehouseColdchainExcursion) RecordSample(batchID string, at time.Time, celsius float64) error {
	if at.IsZero() {
		return ErrInvalidTime
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch := w.accountLocked(batchID)
	if batch == nil {
		batch = &batchAccount{id: batchID, state: TempNormal}
		w.batches[batchID] = batch
	}

	sample := Sample{At: at, Celsius: celsius}
	insertAt := sort.Search(len(batch.samples), func(i int) bool {
		return batch.samples[i].At.After(at)
	})
	batch.samples = append(batch.samples, Sample{})
	copy(batch.samples[insertAt+1:], batch.samples[insertAt:])
	batch.samples[insertAt] = sample
	return nil
}

// Samples returns the stored samples of a batch ordered by time.
func (w *WarehouseColdchainExcursion) Samples(batchID string) []Sample {
	w.mu.Lock()
	defer w.mu.Unlock()
	batch := w.accountLocked(batchID)
	if batch == nil {
		return nil
	}
	out := make([]Sample, len(batch.samples))
	copy(out, batch.samples)
	return out
}

// SampleCount returns how many samples a batch has.
func (w *WarehouseColdchainExcursion) SampleCount(batchID string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	batch := w.accountLocked(batchID)
	if batch == nil {
		return 0
	}
	return len(batch.samples)
}

// AssignZone records the storage zone of a batch. The cumulative account is
// keyed by batch identity, so moving zones never resets it; zone export lists
// the batch under its current zone.
func (w *WarehouseColdchainExcursion) AssignZone(batchID, zoneID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch := w.accountLocked(batchID)
	if batch == nil {
		batch = &batchAccount{id: batchID, state: TempNormal}
		w.batches[batchID] = batch
	}
	batch.zoneID = zoneID
	return nil
}

// OpenExcursion starts a new excursion interval and returns its identifier.
// An interval still running rejects a duplicate open: the call errors and
// changes neither the start time nor the accumulated minutes.
func (w *WarehouseColdchainExcursion) OpenExcursion(batchID string, at time.Time) (string, error) {
	if at.IsZero() {
		return "", ErrInvalidTime
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch := w.accountLocked(batchID)
	if batch == nil {
		batch = &batchAccount{id: batchID, state: TempNormal}
		w.batches[batchID] = batch
	}
	if batch.state == TempScrapped {
		return "", ErrScrapped
	}
	for _, interval := range batch.intervals {
		if interval.info.State == IntervalRunning {
			return "", ErrExcursionOpen
		}
	}

	w.intervalSeq++
	intervalID := fmt.Sprintf("exc-%d", w.intervalSeq)
	batch.intervals = append(batch.intervals, &intervalRecord{
		info: ExcursionInterval{
			ID:       intervalID,
			BatchID:  batchID,
			State:    IntervalRunning,
			OpenedAt: at,
		},
		segmentStart: at,
	})
	// A registered open means the batch is currently above the limit.
	batch.state = TempExcursion
	return intervalID, nil
}

// CloseExcursion pauses the running interval at at, books the elapsed whole
// minutes onto the interval and the cumulative account, and returns the
// cumulative minutes. Warm-back only pauses timing: retained minutes are
// never cleared and later excursions keep accumulating on top.
func (w *WarehouseColdchainExcursion) CloseExcursion(batchID string, at time.Time) (int, error) {
	if at.IsZero() {
		return 0, ErrInvalidTime
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch := w.accountLocked(batchID)
	if batch == nil {
		return 0, ErrBatchNotFound
	}
	if batch.state == TempScrapped {
		return 0, ErrScrapped
	}

	var active *intervalRecord
	for i := len(batch.intervals) - 1; i >= 0; i-- {
		if batch.intervals[i].info.State == IntervalRunning {
			active = batch.intervals[i]
			break
		}
	}
	if active == nil {
		return 0, ErrNoOpenExcursion
	}

	elapsed := at.Sub(active.segmentStart)
	if elapsed < 0 {
		return 0, ErrInvalidTime
	}
	minutes := int(elapsed / time.Minute)

	active.info.Minutes += minutes
	active.info.ClosedAt = at
	active.info.State = IntervalPaused
	active.segmentStart = time.Time{}

	// The cumulative book only grows; the version advances once per
	// closing that actually added minutes.
	if minutes > 0 {
		batch.minutes += minutes
		batch.version++
	}

	if batch.minutes >= w.limitMinutes {
		batch.state = TempPendingAssessment
	} else {
		batch.state = TempNormal
	}
	return batch.minutes, nil
}

// CumulativeOffset returns the cumulative excursion account of a batch.
func (w *WarehouseColdchainExcursion) CumulativeOffset(batchID string) (OffsetSnapshot, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	batch := w.accountLocked(batchID)
	if batch == nil {
		return OffsetSnapshot{}, ErrBatchNotFound
	}
	return OffsetSnapshot{
		BatchID: batch.id,
		ZoneID:  batch.zoneID,
		Minutes: batch.minutes,
		Version: batch.version,
		State:   batch.state,
	}, nil
}

// BatchState returns the temperature-control state of a batch.
func (w *WarehouseColdchainExcursion) BatchState(batchID string) (BatchTempState, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	batch := w.accountLocked(batchID)
	if batch == nil {
		return TempNormal, ErrBatchNotFound
	}
	return batch.state, nil
}

// CurrentInterval returns the latest excursion interval of a batch.
func (w *WarehouseColdchainExcursion) CurrentInterval(batchID string) (ExcursionInterval, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	batch := w.accountLocked(batchID)
	if batch == nil {
		return ExcursionInterval{}, ErrBatchNotFound
	}
	if len(batch.intervals) == 0 {
		return ExcursionInterval{}, ErrNoOpenExcursion
	}
	return batch.intervals[len(batch.intervals)-1].info, nil
}

// CreateAssessment opens an assessment sheet bound to the current cumulative
// version. Only a pending-assessment batch may create one. The mutex makes the
// check-and-create atomic, so concurrent creation yields exactly one sheet.
func (w *WarehouseColdchainExcursion) CreateAssessment(batchID string, at time.Time) (Assessment, error) {
	if at.IsZero() {
		return Assessment{}, ErrInvalidTime
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	batch := w.accountLocked(batchID)
	if batch == nil {
		return Assessment{}, ErrAssessmentNotAllowed
	}
	if batch.state == TempScrapped {
		return Assessment{}, ErrScrapped
	}
	if batch.state != TempPendingAssessment {
		return Assessment{}, ErrAssessmentNotAllowed
	}

	for _, sheet := range batch.assessments {
		if sheet.State == AssessmentOpen {
			return Assessment{}, ErrAssessmentOpen
		}
	}
	if len(batch.assessments) > 0 {
		latest := batch.assessments[len(batch.assessments)-1]
		// A concluded sheet still bound to the current version is a valid
		// conclusion awaiting execution and blocks a duplicate sheet. A
		// stale concluded sheet has been superseded and allows a new one.
		if latest.State == AssessmentConcluded && latest.BoundVersion == batch.version {
			return Assessment{}, ErrAssessmentOpen
		}
	}

	w.assessmentSeq++
	sheet := &Assessment{
		ID:           fmt.Sprintf("asm-%d", w.assessmentSeq),
		BatchID:      batchID,
		BoundVersion: batch.version,
		State:        AssessmentOpen,
	}
	batch.assessments = append(batch.assessments, sheet)
	w.assessments[sheet.ID] = sheet
	return *sheet, nil
}

// SubmitConclusion records the outcome of an open assessment sheet. The
// conclusion stays bound to the version captured at creation; freshness is
// enforced at the disposition commit point.
func (w *WarehouseColdchainExcursion) SubmitConclusion(assessmentID, outcome, note string) error {
	if outcome != OutcomeRelease && outcome != OutcomeDowngrade && outcome != OutcomeScrap {
		return ErrInvalidOutcome
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	sheet := w.assessments[assessmentID]
	if sheet == nil {
		return ErrAssessmentNotFound
	}
	if sheet.State != AssessmentOpen {
		return ErrAssessmentState
	}
	sheet.Outcome = outcome
	sheet.Note = note
	sheet.State = AssessmentConcluded
	return nil
}

// ExecuteDisposition applies a concluded assessment to its batch. The bound
// version is re-checked at the commit point: a conclusion issued against an
// older cumulative version is rejected with ErrStaleConclusion, leaving the
// batch pending and the sheet concluded. On success the sheet transitions to
// executed and the batch disposition state is committed in the same critical
// section.
func (w *WarehouseColdchainExcursion) ExecuteDisposition(assessmentID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.initLocked()

	sheet := w.assessments[assessmentID]
	if sheet == nil {
		return ErrAssessmentNotFound
	}
	batch := w.batches[sheet.BatchID]
	if batch == nil {
		return ErrBatchNotFound
	}

	switch sheet.State {
	case AssessmentExecuted:
		return ErrAssessmentState
	case AssessmentOpen:
		return ErrAssessmentNotConcluded
	case AssessmentConcluded:
		// Version binding and outcome are validated at the commit point.
	default:
		return ErrAssessmentState
	}

	if sheet.BoundVersion != batch.version {
		return ErrStaleConclusion
	}

	switch sheet.Outcome {
	case OutcomeRelease:
		sheet.State = AssessmentExecuted
		batch.state = TempReleased
	case OutcomeDowngrade:
		sheet.State = AssessmentExecuted
		batch.state = TempDowngraded
	case OutcomeScrap:
		sheet.State = AssessmentExecuted
		batch.state = TempScrapped
	default:
		return ErrInvalidOutcome
	}
	return nil
}

// AssessmentFor returns the latest assessment sheet of a batch.
func (w *WarehouseColdchainExcursion) AssessmentFor(batchID string) (Assessment, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	batch := w.accountLocked(batchID)
	if batch == nil || len(batch.assessments) == 0 {
		return Assessment{}, ErrAssessmentNotFound
	}
	return *batch.assessments[len(batch.assessments)-1], nil
}

// ExportByZone lists the positive cumulative-offset batches of one zone,
// ordered by batch ID with each batch appearing exactly once. Batches with no
// offset (minutes == 0) are excluded from the monthly zone report.
func (w *WarehouseColdchainExcursion) ExportByZone(zoneID string) []OffsetSnapshot {
	w.mu.Lock()
	defer w.mu.Unlock()

	rows := make([]OffsetSnapshot, 0)
	for _, batch := range w.batches {
		if batch.zoneID != zoneID || batch.minutes <= 0 {
			continue
		}
		rows = append(rows, OffsetSnapshot{
			BatchID: batch.id,
			ZoneID:  batch.zoneID,
			Minutes: batch.minutes,
			Version: batch.version,
			State:   batch.state,
		})
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].BatchID < rows[j].BatchID
	})
	return rows
}
