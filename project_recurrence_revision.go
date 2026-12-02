package task

import (
	"errors"
	"time"
)

const (
	FreqDaily  = "daily"
	FreqWeekly = "weekly"

	SeriesStatusActive = "active"
	SeriesStatusPaused = "paused"
	SeriesStatusEnded  = "ended"

	InstanceStatusMaterialized = "materialized"

	SkipReasonConflict  = "conflict"
	SkipReasonPaused    = "paused"
	SkipReasonException = "exception"
)

var (
	ErrSeriesNotFound   = errors.New("recurrence series not found")
	ErrSeriesExists     = errors.New("recurrence series already exists")
	ErrInvalidRule      = errors.New("invalid recurrence rule")
	ErrSeriesPaused     = errors.New("recurrence series is paused")
	ErrNotPaused        = errors.New("recurrence series is not paused")
	ErrInstanceLimit    = errors.New("materialized instance limit reached")
	ErrInvalidException = errors.New("invalid exception window")
	ErrInvalidAdvance   = errors.New("invalid advance request")
	errNotImplemented   = errors.New("not implemented")
)

// RecurrenceRule describes how a series expands planned points. Hour and
// Minute are wall-clock values in UTC; IntervalDays is the day stride for
// daily rules and the week stride for weekly rules.
type RecurrenceRule struct {
	Freq         string
	Hour         int
	Minute       int
	IntervalDays int
	Weekdays     []time.Weekday
}

// RecurrenceSeries holds the current rule version and the materialization
// cursor of one recurrence series.
type RecurrenceSeries struct {
	ID            string
	StartAt       time.Time
	Rule          RecurrenceRule
	RuleVersion   int
	NextIndex     int
	Cursor        time.Time
	Paused        bool
	PausedAt      time.Time
	Status        string
	InstanceCount int
}

// PlanInstance is one materialized planned point. Its key is permanent.
type PlanInstance struct {
	Key         string
	SeriesID    string
	At          time.Time
	Index       int
	RuleVersion int
	Status      string
}

// SkipRecord explains why a planned point did not become an instance.
type SkipRecord struct {
	SeriesID    string
	At          time.Time
	Index       int
	RuleVersion int
	Reason      string
}

// ExceptionWindow suppresses planned points whose time falls inside it.
type ExceptionWindow struct {
	ID       string
	SeriesID string
	From     time.Time
	To       time.Time
	Reason   string
}

// AdvanceReport is the result of one advance attempt.
type AdvanceReport struct {
	Materialized int
	Skipped      int
	Conflicts    int
	NextIndex    int
	Cursor       time.Time
	More         bool
}

// SeriesExport is a read-only export of one series and its records.
type SeriesExport struct {
	Series    RecurrenceSeries
	Instances []PlanInstance
	Skips     []SkipRecord
}

// ProjectRecurrenceRevision manages rule revisions and materialized instances.
type ProjectRecurrenceRevision struct {
	maxInstances int
}

func NewProjectRecurrenceRevision(maxInstances int) *ProjectRecurrenceRevision {
	return &ProjectRecurrenceRevision{maxInstances: maxInstances}
}

func (r *ProjectRecurrenceRevision) CreateSeries(id string, start time.Time, rule RecurrenceRule) (RecurrenceSeries, error) {
	return RecurrenceSeries{}, errNotImplemented
}

func (r *ProjectRecurrenceRevision) PublishRule(seriesID string, rule RecurrenceRule) (RecurrenceSeries, error) {
	return RecurrenceSeries{}, errNotImplemented
}

func (r *ProjectRecurrenceRevision) Pause(seriesID string, at time.Time) error {
	return errNotImplemented
}

func (r *ProjectRecurrenceRevision) Resume(seriesID string, at time.Time) (AdvanceReport, error) {
	return AdvanceReport{}, errNotImplemented
}

func (r *ProjectRecurrenceRevision) AddException(seriesID string, from, to time.Time, reason string) (ExceptionWindow, error) {
	return ExceptionWindow{}, errNotImplemented
}

func (r *ProjectRecurrenceRevision) Advance(seriesID string, until time.Time, limit int) (AdvanceReport, error) {
	return AdvanceReport{}, errNotImplemented
}

func (r *ProjectRecurrenceRevision) Instances(seriesID string) []PlanInstance {
	return nil
}

func (r *ProjectRecurrenceRevision) Skips(seriesID string) []SkipRecord {
	return nil
}

func (r *ProjectRecurrenceRevision) GetSeries(seriesID string) (RecurrenceSeries, bool) {
	return RecurrenceSeries{}, false
}

func (r *ProjectRecurrenceRevision) Export(seriesID string) (SeriesExport, error) {
	return SeriesExport{}, errNotImplemented
}

func (r *ProjectRecurrenceRevision) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

func (r *ProjectRecurrenceRevision) Restore(data []byte) error {
	return errNotImplemented
}
