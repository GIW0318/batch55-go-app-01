package task

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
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
	mu           sync.RWMutex
	maxInstances int
	series       map[string]*seriesState

	keysMu sync.Mutex
	keys   map[string]string
}

func NewProjectRecurrenceRevision(maxInstances int) *ProjectRecurrenceRevision {
	if maxInstances <= 0 {
		maxInstances = 10000
	}
	return &ProjectRecurrenceRevision{
		maxInstances: maxInstances,
		series:       make(map[string]*seriesState),
		keys:         make(map[string]string),
	}
}

func (r *ProjectRecurrenceRevision) CreateSeries(id string, start time.Time, rule RecurrenceRule) (RecurrenceSeries, error) {
	rule, err := validateRule(rule)
	if err != nil {
		return RecurrenceSeries{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()
	if _, exists := r.series[id]; exists {
		return RecurrenceSeries{}, ErrSeriesExists
	}

	series := RecurrenceSeries{
		ID:          id,
		StartAt:     utc(start),
		Rule:        cloneRule(rule),
		RuleVersion: 1,
		NextIndex:   0,
		Status:      SeriesStatusActive,
	}
	r.series[id] = &seriesState{series: series}
	return cloneSeries(series), nil
}

func (r *ProjectRecurrenceRevision) PublishRule(seriesID string, rule RecurrenceRule) (RecurrenceSeries, error) {
	rule, err := validateRule(rule)
	if err != nil {
		return RecurrenceSeries{}, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return RecurrenceSeries{}, ErrSeriesNotFound
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	state.series.Rule = cloneRule(rule)
	state.series.RuleVersion++
	return cloneSeries(state.series), nil
}

func (r *ProjectRecurrenceRevision) Pause(seriesID string, at time.Time) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return ErrSeriesNotFound
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	if state.series.Paused {
		return nil
	}
	state.series.Paused = true
	state.series.PausedAt = utc(at)
	state.series.Status = SeriesStatusPaused
	return nil
}

func (r *ProjectRecurrenceRevision) Resume(seriesID string, at time.Time) (AdvanceReport, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return AdvanceReport{}, ErrSeriesNotFound
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	if !state.series.Paused {
		return AdvanceReport{}, ErrNotPaused
	}
	if at.Before(state.series.PausedAt) {
		return AdvanceReport{}, ErrInvalidAdvance
	}

	report := reportFor(state)
	resumeAt := utc(at)
	for {
		pointAt := planTime(state.series.StartAt, state.series.Rule, state.series.NextIndex)
		if pointAt.After(resumeAt) {
			break
		}
		state.addSkip(SkipRecord{
			SeriesID:    seriesID,
			At:          pointAt,
			Index:       state.series.NextIndex,
			RuleVersion: state.series.RuleVersion,
			Reason:      SkipReasonPaused,
		})
		state.advanceCursor(pointAt)
		report.Skipped++
	}

	state.series.Paused = false
	state.series.PausedAt = time.Time{}
	state.series.Status = SeriesStatusActive
	report.NextIndex = state.series.NextIndex
	report.Cursor = state.series.Cursor
	return report, nil
}

func (r *ProjectRecurrenceRevision) AddException(seriesID string, from, to time.Time, reason string) (ExceptionWindow, error) {
	if from.After(to) {
		return ExceptionWindow{}, ErrInvalidException
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return ExceptionWindow{}, ErrSeriesNotFound
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	window := ExceptionWindow{
		ID:       fmt.Sprintf("%s:exception:%d", seriesID, len(state.exceptions)+1),
		SeriesID: seriesID,
		From:     utc(from),
		To:       utc(to),
		Reason:   reason,
	}
	state.exceptions = append(state.exceptions, window)
	return window, nil
}

func (r *ProjectRecurrenceRevision) Advance(seriesID string, until time.Time, limit int) (AdvanceReport, error) {
	if limit <= 0 {
		return AdvanceReport{}, ErrInvalidAdvance
	}

	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return AdvanceReport{}, ErrSeriesNotFound
	}

	state.mu.Lock()
	defer state.mu.Unlock()
	if state.series.Paused {
		return AdvanceReport{}, ErrSeriesPaused
	}

	report := reportFor(state)
	if len(state.instances) >= r.maxInstances {
		report.More = !planTime(state.series.StartAt, state.series.Rule, state.series.NextIndex).After(until)
		return report, ErrInstanceLimit
	}

	processed := 0
	for processed < limit {
		pointAt := planTime(state.series.StartAt, state.series.Rule, state.series.NextIndex)
		if pointAt.After(until) {
			break
		}
		if len(state.instances) >= r.maxInstances {
			report.NextIndex = state.series.NextIndex
			report.Cursor = state.series.Cursor
			report.More = true
			return report, ErrInstanceLimit
		}

		if reason, hit := state.exceptionReason(pointAt); hit {
			state.addSkip(SkipRecord{
				SeriesID:    seriesID,
				At:          pointAt,
				Index:       state.series.NextIndex,
				RuleVersion: state.series.RuleVersion,
				Reason:      reason,
			})
			report.Skipped++
		} else {
			key := instanceKey(seriesID, pointAt)
			if r.claimKey(key, seriesID) {
				state.addSkip(SkipRecord{
					SeriesID:    seriesID,
					At:          pointAt,
					Index:       state.series.NextIndex,
					RuleVersion: state.series.RuleVersion,
					Reason:      SkipReasonConflict,
				})
				report.Skipped++
				report.Conflicts++
			} else {
				instance := PlanInstance{
					Key:         key,
					SeriesID:    seriesID,
					At:          pointAt,
					Index:       state.series.NextIndex,
					RuleVersion: state.series.RuleVersion,
					Status:      InstanceStatusMaterialized,
				}
				state.instances = append(state.instances, instance)
				state.series.InstanceCount = len(state.instances)
				report.Materialized++
			}
		}

		state.advanceCursor(pointAt)
		processed++
	}

	report.NextIndex = state.series.NextIndex
	report.Cursor = state.series.Cursor
	if processed == limit {
		next := planTime(state.series.StartAt, state.series.Rule, state.series.NextIndex)
		report.More = !next.After(until)
	}
	return report, nil
}

func (r *ProjectRecurrenceRevision) Instances(seriesID string) []PlanInstance {
	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return nil
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return cloneInstances(state.instances)
}

func (r *ProjectRecurrenceRevision) Skips(seriesID string) []SkipRecord {
	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return nil
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return cloneSkips(state.skips)
}

func (r *ProjectRecurrenceRevision) GetSeries(seriesID string) (RecurrenceSeries, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return RecurrenceSeries{}, false
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return cloneSeries(state.series), true
}

func (r *ProjectRecurrenceRevision) Export(seriesID string) (SeriesExport, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	state, ok := r.lookupLocked(seriesID)
	if !ok {
		return SeriesExport{}, ErrSeriesNotFound
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return SeriesExport{
		Series:    cloneSeries(state.series),
		Instances: cloneInstances(state.instances),
		Skips:     cloneSkips(state.skips),
	}, nil
}

func (r *ProjectRecurrenceRevision) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.initLocked()

	ids := make([]string, 0, len(r.series))
	for id := range r.series {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	payload := snapshotPayload{MaxInstances: r.maxInstances}
	for _, id := range ids {
		state := r.series[id]
		payload.Series = append(payload.Series, snapshotSeries{
			Series:     cloneSeries(state.series),
			Instances:  cloneInstances(state.instances),
			Skips:      cloneSkips(state.skips),
			Exceptions: cloneExceptions(state.exceptions),
		})
	}

	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return json.Marshal(snapshotEnvelope{
		Format:   snapshotFormat,
		Checksum: hex.EncodeToString(sum[:]),
		Payload:  json.RawMessage(raw),
	})
}

func (r *ProjectRecurrenceRevision) Restore(data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("restore recurrence revision: empty snapshot")
	}
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("restore recurrence revision: %w", err)
	}
	if envelope.Format != snapshotFormat {
		return fmt.Errorf("restore recurrence revision: unknown snapshot format %q", envelope.Format)
	}
	sum := sha256.Sum256(envelope.Payload)
	expected, err := hex.DecodeString(envelope.Checksum)
	if err != nil || len(expected) != len(sum) || subtle.ConstantTimeCompare(expected, sum[:]) != 1 {
		return fmt.Errorf("restore recurrence revision: checksum mismatch")
	}

	var payload snapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return fmt.Errorf("restore recurrence revision: %w", err)
	}
	maxInstances := payload.MaxInstances
	if maxInstances <= 0 {
		return fmt.Errorf("restore recurrence revision: invalid instance limit %d", maxInstances)
	}

	restored := make(map[string]*seriesState, len(payload.Series))
	keys := make(map[string]string)
	for _, record := range payload.Series {
		state, err := restoreSeriesState(record, maxInstances, keys)
		if err != nil {
			return fmt.Errorf("restore recurrence revision: %w", err)
		}
		if _, exists := restored[state.series.ID]; exists {
			return fmt.Errorf("restore recurrence revision: duplicate series %q", state.series.ID)
		}
		restored[state.series.ID] = state
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.maxInstances = maxInstances
	r.series = restored
	r.keysMu.Lock()
	r.keys = keys
	r.keysMu.Unlock()
	return nil
}

const snapshotFormat = "gsb/project-recurrence-revision/v1"

type seriesState struct {
	mu sync.Mutex

	series     RecurrenceSeries
	instances  []PlanInstance
	skips      []SkipRecord
	exceptions []ExceptionWindow
}

type snapshotPayload struct {
	MaxInstances int              `json:"max_instances"`
	Series       []snapshotSeries `json:"series"`
}

type snapshotSeries struct {
	Series     RecurrenceSeries  `json:"series"`
	Instances  []PlanInstance    `json:"instances"`
	Skips      []SkipRecord      `json:"skips"`
	Exceptions []ExceptionWindow `json:"exceptions"`
}

type snapshotEnvelope struct {
	Format   string          `json:"format"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

func (r *ProjectRecurrenceRevision) initLocked() {
	if r.series == nil {
		r.series = make(map[string]*seriesState)
	}
	if r.keys == nil {
		r.keys = make(map[string]string)
	}
}

func (r *ProjectRecurrenceRevision) lookupLocked(seriesID string) (*seriesState, bool) {
	if r.series == nil {
		return nil, false
	}
	state, ok := r.series[seriesID]
	return state, ok
}

func (r *ProjectRecurrenceRevision) claimKey(key, seriesID string) bool {
	r.keysMu.Lock()
	defer r.keysMu.Unlock()
	if _, exists := r.keys[key]; exists {
		return true
	}
	r.keys[key] = seriesID
	return false
}

func (s *seriesState) addSkip(record SkipRecord) {
	s.skips = append(s.skips, record)
}

func (s *seriesState) advanceCursor(at time.Time) {
	s.series.NextIndex++
	s.series.Cursor = at
}

func (s *seriesState) exceptionReason(at time.Time) (string, bool) {
	for _, window := range s.exceptions {
		if !at.Before(window.From) && !at.After(window.To) {
			if window.Reason == "" {
				return SkipReasonException + ":", true
			}
			return SkipReasonException + ": " + window.Reason, true
		}
	}
	return "", false
}

func reportFor(state *seriesState) AdvanceReport {
	return AdvanceReport{
		NextIndex: state.series.NextIndex,
		Cursor:    state.series.Cursor,
	}
}

func validateRule(rule RecurrenceRule) (RecurrenceRule, error) {
	if rule.IntervalDays <= 0 || rule.Hour < 0 || rule.Hour > 23 || rule.Minute < 0 || rule.Minute > 59 {
		return RecurrenceRule{}, ErrInvalidRule
	}
	switch rule.Freq {
	case FreqDaily:
		return cloneRule(rule), nil
	case FreqWeekly:
		if len(rule.Weekdays) == 0 {
			return RecurrenceRule{}, ErrInvalidRule
		}
		seen := make(map[time.Weekday]bool, len(rule.Weekdays))
		for _, weekday := range rule.Weekdays {
			if weekday < time.Sunday || weekday > time.Saturday || seen[weekday] {
				return RecurrenceRule{}, ErrInvalidRule
			}
			seen[weekday] = true
		}
		return cloneRule(rule), nil
	default:
		return RecurrenceRule{}, ErrInvalidRule
	}
}

func planTime(start time.Time, rule RecurrenceRule, index int) time.Time {
	start = utc(start)
	year, month, day := start.Date()
	base := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	clock := time.Duration(rule.Hour)*time.Hour + time.Duration(rule.Minute)*time.Minute

	if rule.Freq == FreqDaily {
		return base.AddDate(0, 0, index*rule.IntervalDays).Add(clock)
	}

	offsets := make([]int, 0, len(rule.Weekdays))
	for _, weekday := range rule.Weekdays {
		offset := (int(weekday) - int(base.Weekday()) + 7) % 7
		offsets = append(offsets, offset)
	}
	sort.Ints(offsets)
	cycle := index / len(offsets)
	position := index % len(offsets)
	offsetDays := cycle*7*rule.IntervalDays + offsets[position]
	return base.AddDate(0, 0, offsetDays).Add(clock)
}

func instanceKey(seriesID string, at time.Time) string {
	return seriesID + "@" + utc(at).Format(time.RFC3339)
}

func restoreSeriesState(record snapshotSeries, maxInstances int, keys map[string]string) (*seriesState, error) {
	rule, err := validateRule(record.Series.Rule)
	if err != nil {
		return nil, fmt.Errorf("series %q: %w", record.Series.ID, err)
	}
	if record.Series.RuleVersion < 1 {
		return nil, fmt.Errorf("series %q: invalid rule version %d", record.Series.ID, record.Series.RuleVersion)
	}
	if record.Series.NextIndex < 0 {
		return nil, fmt.Errorf("series %q: invalid cursor %d", record.Series.ID, record.Series.NextIndex)
	}
	if record.Series.InstanceCount != len(record.Instances) {
		return nil, fmt.Errorf("series %q: instance count %d does not match %d records", record.Series.ID, record.Series.InstanceCount, len(record.Instances))
	}
	if len(record.Instances) > maxInstances {
		return nil, fmt.Errorf("series %q: %d instances exceed limit %d", record.Series.ID, len(record.Instances), maxInstances)
	}
	switch record.Series.Status {
	case SeriesStatusActive, SeriesStatusPaused, SeriesStatusEnded:
	default:
		return nil, fmt.Errorf("series %q: invalid status %q", record.Series.ID, record.Series.Status)
	}

	series := cloneSeries(record.Series)
	series.StartAt = utc(series.StartAt)
	series.Rule = cloneRule(rule)
	series.Cursor = utc(series.Cursor)
	series.PausedAt = utc(series.PausedAt)
	state := &seriesState{series: series}

	for _, instance := range record.Instances {
		if instance.SeriesID != series.ID {
			return nil, fmt.Errorf("series %q: instance belongs to %q", series.ID, instance.SeriesID)
		}
		if instance.RuleVersion < 1 || instance.Status != InstanceStatusMaterialized {
			return nil, fmt.Errorf("series %q: invalid instance at %s", series.ID, instance.At)
		}
		instance.At = utc(instance.At)
		if instance.Key != instanceKey(series.ID, instance.At) {
			return nil, fmt.Errorf("series %q: invalid instance key %q", series.ID, instance.Key)
		}
		if _, exists := keys[instance.Key]; exists {
			return nil, fmt.Errorf("series %q: duplicate instance key %q", series.ID, instance.Key)
		}
		keys[instance.Key] = series.ID
		state.instances = append(state.instances, instance)
	}
	for _, skip := range record.Skips {
		if skip.SeriesID != series.ID || skip.Reason == "" || skip.RuleVersion < 1 {
			return nil, fmt.Errorf("series %q: invalid skip record", series.ID)
		}
		skip.At = utc(skip.At)
		state.skips = append(state.skips, skip)
	}
	for _, window := range record.Exceptions {
		if window.SeriesID != series.ID || window.ID == "" || window.From.After(window.To) {
			return nil, fmt.Errorf("series %q: invalid exception window", series.ID)
		}
		window.From = utc(window.From)
		window.To = utc(window.To)
		state.exceptions = append(state.exceptions, window)
	}
	return state, nil
}

func cloneSeries(series RecurrenceSeries) RecurrenceSeries {
	series.Rule = cloneRule(series.Rule)
	return series
}

func cloneRule(rule RecurrenceRule) RecurrenceRule {
	if rule.Weekdays != nil {
		rule.Weekdays = append([]time.Weekday(nil), rule.Weekdays...)
	}
	return rule
}

func cloneInstances(instances []PlanInstance) []PlanInstance {
	if instances == nil {
		return nil
	}
	return append([]PlanInstance(nil), instances...)
}

func cloneSkips(skips []SkipRecord) []SkipRecord {
	if skips == nil {
		return nil
	}
	return append([]SkipRecord(nil), skips...)
}

func cloneExceptions(exceptions []ExceptionWindow) []ExceptionWindow {
	if exceptions == nil {
		return nil
	}
	return append([]ExceptionWindow(nil), exceptions...)
}

func utc(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return t.UTC()
}
