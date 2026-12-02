package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// WarehouseColdchainExcursion owns coldchain samples, cumulative excursion
// accounts and disposition assessments.
type WarehouseColdchainExcursion struct {
	limitMinutes int
}

// NewWarehouseColdchainExcursion creates an accumulator whose cumulative
// excursion limit is limitMinutes.
func NewWarehouseColdchainExcursion(limitMinutes int) *WarehouseColdchainExcursion {
	return &WarehouseColdchainExcursion{}
}

// RecordSample stores one temperature reading and advances accounting.
func (w *WarehouseColdchainExcursion) RecordSample(batchID string, at time.Time, celsius float64) error {
	return errNotImplemented
}

// Samples returns the stored samples of a batch ordered by time.
func (w *WarehouseColdchainExcursion) Samples(batchID string) []Sample {
	return nil
}

// SampleCount returns how many samples a batch has.
func (w *WarehouseColdchainExcursion) SampleCount(batchID string) int {
	return 0
}

// OpenExcursion starts a new excursion interval and returns its identifier.
func (w *WarehouseColdchainExcursion) OpenExcursion(batchID string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// CloseExcursion pauses the open interval and returns the cumulative minutes.
func (w *WarehouseColdchainExcursion) CloseExcursion(batchID string, at time.Time) (int, error) {
	return 0, errNotImplemented
}

// CumulativeOffset returns the cumulative excursion account of a batch.
func (w *WarehouseColdchainExcursion) CumulativeOffset(batchID string) (OffsetSnapshot, error) {
	return OffsetSnapshot{}, errNotImplemented
}

// BatchState returns the temperature-control state of a batch.
func (w *WarehouseColdchainExcursion) BatchState(batchID string) (BatchTempState, error) {
	return TempNormal, errNotImplemented
}

// CurrentInterval returns the latest excursion interval of a batch.
func (w *WarehouseColdchainExcursion) CurrentInterval(batchID string) (ExcursionInterval, error) {
	return ExcursionInterval{}, errNotImplemented
}

// CreateAssessment opens an assessment sheet bound to the current version.
func (w *WarehouseColdchainExcursion) CreateAssessment(batchID string, at time.Time) (Assessment, error) {
	return Assessment{}, errNotImplemented
}

// SubmitConclusion records the outcome of an open assessment sheet.
func (w *WarehouseColdchainExcursion) SubmitConclusion(assessmentID, outcome, note string) error {
	return errNotImplemented
}

// ExecuteDisposition applies a concluded assessment to its batch.
func (w *WarehouseColdchainExcursion) ExecuteDisposition(assessmentID string) error {
	return errNotImplemented
}

// AssessmentFor returns the latest assessment sheet of a batch.
func (w *WarehouseColdchainExcursion) AssessmentFor(batchID string) (Assessment, error) {
	return Assessment{}, errNotImplemented
}

// AssignZone records the storage zone of a batch.
func (w *WarehouseColdchainExcursion) AssignZone(batchID, zoneID string) error {
	return errNotImplemented
}

// ExportByZone lists the offset batches of one zone ordered by batch ID.
func (w *WarehouseColdchainExcursion) ExportByZone(zoneID string) []OffsetSnapshot {
	return nil
}
