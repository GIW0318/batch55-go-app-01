package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidResource     = errors.New("invalid resource")
	ErrResourceExists      = errors.New("resource already registered")
	ErrResourceNotFound    = errors.New("resource not found")
	ErrInvalidDay          = errors.New("invalid day key")
	ErrInvalidCapacity     = errors.New("invalid day capacity")
	ErrInvalidWindow       = errors.New("invalid occupation window")
	ErrInvalidUnits        = errors.New("invalid daily units")
	ErrInvalidRequest      = errors.New("invalid occupation request")
	ErrRequestExists       = errors.New("occupation request already exists")
	ErrRequestNotFound     = errors.New("occupation request not found")
	ErrRequestLimit        = errors.New("occupation request limit reached")
	ErrRequestRejected     = errors.New("occupation request was rejected")
	ErrRequestNotConfirmed = errors.New("occupation request is not confirmed")
	ErrDayCapacityExceeded = errors.New("day capacity exceeded")
	ErrBadSnapshot         = errors.New("malformed resource day snapshot")
)

// Occupation request states.
const (
	RequestPending   = "pending"
	RequestConfirmed = "confirmed"
	RequestRejected  = "rejected"
	RequestReleased  = "released"
)

// LedgerConfig carries the hard limit of the module.
type LedgerConfig struct {
	MaxRequests int
}

// ResourceSpec is the registration payload of one bookable resource.
type ResourceSpec struct {
	ResourceID           string
	UTCOffsetMinutes     int
	DefaultDailyCapacity int
}

// ResourceInfo is the registered resource and its day boundary.
type ResourceInfo struct {
	ResourceID           string
	UTCOffsetMinutes     int
	DefaultDailyCapacity int
}

// OccupationRequest is the caller view of one booking window.
type OccupationRequest struct {
	RequestID  string
	ResourceID string
	Start      time.Time
	End        time.Time
	DailyUnits int
}

// DayShare is one calendar day covered by an occupation.
type DayShare struct {
	Day   string
	Units int
}

// Occupation is the confirmed or pending split of one request.
type Occupation struct {
	RequestID  string
	ResourceID string
	Status     string
	Start      time.Time
	End        time.Time
	DailyUnits int
	Shares     []DayShare
	CreatedAt  time.Time
}

// DayLoad reports the confirmed units and capacity of one resource day.
type DayLoad struct {
	ResourceID     string
	Day            string
	ConfirmedUnits int
	Capacity       int
	OverCapacity   bool
}

// Rejection explains why one request was refused by a day capacity check.
type Rejection struct {
	RequestID  string
	ResourceID string
	Day        string
	Needed     int
	Available  int
	Reason     string
}

// ReleaseResult reports one release attempt and its effect on the day ledger.
type ReleaseResult struct {
	RequestID     string
	ResourceID    string
	Applied       bool
	ReleasedUnits int
	Status        string
}

// DayCapacity is one explicit capacity override for a resource day.
type DayCapacity struct {
	ResourceID string
	Day        string
	Capacity   int
}

// ProjectResourceDayLedger owns resources, per-day capacities and occupations.
type ProjectResourceDayLedger struct {
	mu sync.RWMutex

	cfg LedgerConfig
	now time.Time

	resources     map[string]ResourceInfo
	dayCapacities map[string]map[string]int
	dayLoads      map[string]map[string]int
	requests      map[string]*requestRecord
}

type requestRecord struct {
	occupation Occupation
	rejection  *Rejection
}

const (
	dayKeyLayout = "2006-01-02"

	minUTCOffsetMinutes = -12 * 60
	maxUTCOffsetMinutes = 14 * 60

	ledgerSnapshotVersion = 1
)

type ledgerSnapshot struct {
	Version       int                        `json:"version"`
	Resources     map[string]ResourceInfo    `json:"resources"`
	DayCapacities map[string]map[string]int  `json:"day_capacities"`
	DayLoads      map[string]map[string]int  `json:"day_loads"`
	Requests      map[string]requestSnapshot `json:"requests"`
}

type requestSnapshot struct {
	Occupation Occupation `json:"occupation"`
	Rejection  *Rejection `json:"rejection,omitempty"`
}

// NewProjectResourceDayLedger builds an empty module with the given limit.
func NewProjectResourceDayLedger(cfg LedgerConfig) *ProjectResourceDayLedger {
	return &ProjectResourceDayLedger{
		cfg:           cfg,
		now:           time.Now().UTC(),
		resources:     make(map[string]ResourceInfo),
		dayCapacities: make(map[string]map[string]int),
		dayLoads:      make(map[string]map[string]int),
		requests:      make(map[string]*requestRecord),
	}
}

// Config returns the limit the module was built with.
func (l *ProjectResourceDayLedger) Config() LedgerConfig {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.cfg
}

// SetNow moves the module clock used when requests are created.
func (l *ProjectResourceDayLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// RegisterResource registers one resource with its timezone offset.
func (l *ProjectResourceDayLedger) RegisterResource(spec ResourceSpec) (ResourceInfo, error) {
	if strings.TrimSpace(spec.ResourceID) == "" ||
		spec.UTCOffsetMinutes < minUTCOffsetMinutes ||
		spec.UTCOffsetMinutes > maxUTCOffsetMinutes {
		return ResourceInfo{}, ErrInvalidResource
	}
	if spec.DefaultDailyCapacity < 0 {
		return ResourceInfo{}, ErrInvalidCapacity
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.resources[spec.ResourceID]; exists {
		return ResourceInfo{}, ErrResourceExists
	}

	info := ResourceInfo{
		ResourceID:           spec.ResourceID,
		UTCOffsetMinutes:     spec.UTCOffsetMinutes,
		DefaultDailyCapacity: spec.DefaultDailyCapacity,
	}
	l.resources[spec.ResourceID] = info
	return info, nil
}

// QueryResource returns one registered resource.
func (l *ProjectResourceDayLedger) QueryResource(resourceID string) (ResourceInfo, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	info, ok := l.resources[resourceID]
	return info, ok
}

// SetDayCapacity overrides the capacity of one resource day.
func (l *ProjectResourceDayLedger) SetDayCapacity(resourceID, day string, capacity int) (DayCapacity, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.resources[resourceID]; !ok {
		return DayCapacity{}, ErrResourceNotFound
	}
	if !validDayKey(day) {
		return DayCapacity{}, ErrInvalidDay
	}
	if capacity < 0 {
		return DayCapacity{}, ErrInvalidCapacity
	}

	days := l.dayCapacities[resourceID]
	if days == nil {
		days = make(map[string]int)
		l.dayCapacities[resourceID] = days
	}
	days[day] = capacity
	return DayCapacity{ResourceID: resourceID, Day: day, Capacity: capacity}, nil
}

// QueryDayLoad reports confirmed units and current capacity of one day.
func (l *ProjectResourceDayLedger) QueryDayLoad(resourceID, day string) (DayLoad, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if _, ok := l.resources[resourceID]; !ok {
		return DayLoad{}, ErrResourceNotFound
	}
	if !validDayKey(day) {
		return DayLoad{}, ErrInvalidDay
	}
	return l.dayLoadLocked(resourceID, day), nil
}

// SubmitRequest splits a booking window into per-day shares.
func (l *ProjectResourceDayLedger) SubmitRequest(req OccupationRequest) (Occupation, error) {
	if strings.TrimSpace(req.RequestID) == "" {
		return Occupation{}, ErrInvalidRequest
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if existing, ok := l.requests[req.RequestID]; ok {
		if sameRequest(existing.occupation, req) {
			return cloneOccupation(existing.occupation), nil
		}
		return Occupation{}, ErrRequestExists
	}

	resource, ok := l.resources[req.ResourceID]
	if !ok {
		return Occupation{}, ErrResourceNotFound
	}
	if req.Start.IsZero() || req.End.IsZero() || !req.End.After(req.Start) {
		return Occupation{}, ErrInvalidWindow
	}
	if req.DailyUnits < 1 {
		return Occupation{}, ErrInvalidUnits
	}
	if l.cfg.MaxRequests > 0 && len(l.requests) >= l.cfg.MaxRequests {
		return Occupation{}, ErrRequestLimit
	}

	occupation := Occupation{
		RequestID:  req.RequestID,
		ResourceID: req.ResourceID,
		Status:     RequestPending,
		Start:      req.Start,
		End:        req.End,
		DailyUnits: req.DailyUnits,
		Shares:     splitRequestDays(req.Start, req.End, resource.UTCOffsetMinutes, req.DailyUnits),
		CreatedAt:  l.now,
	}
	l.requests[req.RequestID] = &requestRecord{occupation: occupation}
	return cloneOccupation(occupation), nil
}

// Confirm checks every day share and confirms the request all or nothing.
func (l *ProjectResourceDayLedger) Confirm(requestID string) (Occupation, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, ok := l.requests[requestID]
	if !ok {
		return Occupation{}, ErrRequestNotFound
	}

	switch record.occupation.Status {
	case RequestPending:
		for _, share := range record.occupation.Shares {
			load := l.dayLoadLocked(record.occupation.ResourceID, share.Day)
			if share.Units > load.Capacity-load.ConfirmedUnits {
				rejection := Rejection{
					RequestID:  record.occupation.RequestID,
					ResourceID: record.occupation.ResourceID,
					Day:        share.Day,
					Needed:     share.Units,
					Available:  load.Capacity - load.ConfirmedUnits,
					Reason: fmt.Sprintf("day %s requires %d units but only %d available",
						share.Day, share.Units, load.Capacity-load.ConfirmedUnits),
				}
				record.occupation.Status = RequestRejected
				record.rejection = &rejection
				return Occupation{}, ErrDayCapacityExceeded
			}
		}

		for _, share := range record.occupation.Shares {
			days := l.dayLoads[record.occupation.ResourceID]
			if days == nil {
				days = make(map[string]int)
				l.dayLoads[record.occupation.ResourceID] = days
			}
			days[share.Day] += share.Units
		}
		record.occupation.Status = RequestConfirmed
		record.rejection = nil
		return cloneOccupation(record.occupation), nil

	case RequestConfirmed:
		return cloneOccupation(record.occupation), nil
	case RequestRejected:
		return Occupation{}, ErrRequestRejected
	case RequestReleased:
		return Occupation{}, ErrRequestNotConfirmed
	default:
		return Occupation{}, ErrRequestNotFound
	}
}

// Release returns every recorded day share exactly once.
func (l *ProjectResourceDayLedger) Release(requestID string) (ReleaseResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, ok := l.requests[requestID]
	if !ok {
		return ReleaseResult{}, ErrRequestNotFound
	}

	switch record.occupation.Status {
	case RequestPending, RequestRejected:
		return ReleaseResult{}, ErrRequestNotConfirmed
	case RequestReleased:
		return ReleaseResult{
			RequestID:  record.occupation.RequestID,
			ResourceID: record.occupation.ResourceID,
			Applied:    false,
			Status:     RequestReleased,
		}, nil
	case RequestConfirmed:
		released := 0
		days := l.dayLoads[record.occupation.ResourceID]
		for _, share := range record.occupation.Shares {
			released += share.Units
			if days == nil {
				continue
			}
			if days[share.Day] <= share.Units {
				delete(days, share.Day)
			} else {
				days[share.Day] -= share.Units
			}
		}
		if len(days) == 0 {
			delete(l.dayLoads, record.occupation.ResourceID)
		}
		record.occupation.Status = RequestReleased
		return ReleaseResult{
			RequestID:     record.occupation.RequestID,
			ResourceID:    record.occupation.ResourceID,
			Applied:       true,
			ReleasedUnits: released,
			Status:        RequestReleased,
		}, nil
	default:
		return ReleaseResult{}, ErrRequestNotFound
	}
}

// RequestStatus returns one occupation request.
func (l *ProjectResourceDayLedger) RequestStatus(requestID string) (Occupation, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	record, ok := l.requests[requestID]
	if !ok {
		return Occupation{}, false
	}
	return cloneOccupation(record.occupation), true
}

// RejectionReason returns the stored refusal of one request.
func (l *ProjectResourceDayLedger) RejectionReason(requestID string) (Rejection, bool) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	record, ok := l.requests[requestID]
	if !ok || record.rejection == nil {
		return Rejection{}, false
	}
	return *record.rejection, true
}

// Calendar returns day loads for an inclusive day range.
func (l *ProjectResourceDayLedger) Calendar(resourceID, fromDay, toDay string) ([]DayLoad, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()
	if _, ok := l.resources[resourceID]; !ok {
		return nil, ErrResourceNotFound
	}
	from, ok := parseDayKey(fromDay)
	if !ok {
		return nil, ErrInvalidDay
	}
	to, ok := parseDayKey(toDay)
	if !ok {
		return nil, ErrInvalidDay
	}
	if to.Before(from) {
		return nil, ErrInvalidWindow
	}

	days := make([]DayLoad, 0, 32)
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		days = append(days, l.dayLoadLocked(resourceID, day.Format(dayKeyLayout)))
	}
	return days, nil
}

// Snapshot serialises resources, capacities and occupations for recovery.
func (l *ProjectResourceDayLedger) Snapshot() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	snapshot := ledgerSnapshot{
		Version:       ledgerSnapshotVersion,
		Resources:     make(map[string]ResourceInfo, len(l.resources)),
		DayCapacities: cloneDayMap(l.dayCapacities),
		DayLoads:      cloneDayMap(l.dayLoads),
		Requests:      make(map[string]requestSnapshot, len(l.requests)),
	}
	for resourceID, info := range l.resources {
		snapshot.Resources[resourceID] = info
	}
	for requestID, record := range l.requests {
		entry := requestSnapshot{Occupation: cloneOccupation(record.occupation)}
		if record.rejection != nil {
			rejection := *record.rejection
			entry.Rejection = &rejection
		}
		snapshot.Requests[requestID] = entry
	}
	return json.Marshal(snapshot)
}

// Restore replaces the module content with a snapshot payload.
func (l *ProjectResourceDayLedger) Restore(data []byte) error {
	var snapshot ledgerSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || snapshot.Version != ledgerSnapshotVersion {
		return ErrBadSnapshot
	}

	resources := make(map[string]ResourceInfo, len(snapshot.Resources))
	for resourceID, info := range snapshot.Resources {
		if resourceID != info.ResourceID || !validResourceInfo(info) {
			return ErrBadSnapshot
		}
		resources[resourceID] = info
	}

	capacities := make(map[string]map[string]int, len(snapshot.DayCapacities))
	for resourceID, days := range snapshot.DayCapacities {
		if _, ok := resources[resourceID]; !ok {
			return ErrBadSnapshot
		}
		clean := make(map[string]int, len(days))
		for day, capacity := range days {
			if !validDayKey(day) || capacity < 0 {
				return ErrBadSnapshot
			}
			clean[day] = capacity
		}
		if len(clean) > 0 {
			capacities[resourceID] = clean
		}
	}

	requests := make(map[string]*requestRecord, len(snapshot.Requests))
	for requestID, entry := range snapshot.Requests {
		occupation := entry.Occupation
		resource, ok := resources[occupation.ResourceID]
		if strings.TrimSpace(requestID) == "" || occupation.RequestID != requestID || !ok ||
			!validOccupation(occupation, resource) {
			return ErrBadSnapshot
		}
		if entry.Rejection != nil {
			if occupation.Status != RequestRejected || !validRejection(*entry.Rejection, requestID, occupation.ResourceID) {
				return ErrBadSnapshot
			}
		} else if occupation.Status == RequestRejected {
			return ErrBadSnapshot
		}
		record := &requestRecord{occupation: cloneOccupation(occupation)}
		if entry.Rejection != nil {
			rejection := *entry.Rejection
			record.rejection = &rejection
		}
		requests[requestID] = record
	}

	derivedLoads := make(map[string]map[string]int)
	for _, record := range requests {
		if record.occupation.Status != RequestConfirmed {
			continue
		}
		for _, share := range record.occupation.Shares {
			days := derivedLoads[record.occupation.ResourceID]
			if days == nil {
				days = make(map[string]int)
				derivedLoads[record.occupation.ResourceID] = days
			}
			days[share.Day] += share.Units
		}
	}

	loads := make(map[string]map[string]int, len(snapshot.DayLoads))
	for resourceID, days := range snapshot.DayLoads {
		if _, ok := resources[resourceID]; !ok {
			return ErrBadSnapshot
		}
		clean := make(map[string]int, len(days))
		for day, units := range days {
			if !validDayKey(day) || units < 0 {
				return ErrBadSnapshot
			}
			if units > 0 {
				clean[day] = units
			}
		}
		if len(clean) > 0 {
			loads[resourceID] = clean
		}
	}
	if !sameDayMap(loads, derivedLoads) {
		return ErrBadSnapshot
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.resources = resources
	l.dayCapacities = capacities
	l.dayLoads = derivedLoads
	l.requests = requests
	return nil
}

func validResourceInfo(info ResourceInfo) bool {
	return strings.TrimSpace(info.ResourceID) != "" &&
		info.UTCOffsetMinutes >= minUTCOffsetMinutes &&
		info.UTCOffsetMinutes <= maxUTCOffsetMinutes &&
		info.DefaultDailyCapacity >= 0
}

func validDayKey(day string) bool {
	parsed, ok := parseDayKey(day)
	return ok && parsed.Format(dayKeyLayout) == day
}

func parseDayKey(day string) (time.Time, bool) {
	parsed, err := time.ParseInLocation(dayKeyLayout, day, time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func splitRequestDays(start, end time.Time, utcOffsetMinutes, units int) []DayShare {
	location := time.FixedZone("", utcOffsetMinutes*60)
	localStart := start.In(location)
	day := time.Date(localStart.Year(), localStart.Month(), localStart.Day(), 0, 0, 0, 0, location)

	shares := make([]DayShare, 0, 1)
	for day.Before(end) {
		shares = append(shares, DayShare{Day: day.Format(dayKeyLayout), Units: units})
		day = day.AddDate(0, 0, 1)
	}
	return shares
}

func sameRequest(occupation Occupation, req OccupationRequest) bool {
	return occupation.ResourceID == req.ResourceID &&
		occupation.Start.Equal(req.Start) &&
		occupation.End.Equal(req.End) &&
		occupation.DailyUnits == req.DailyUnits
}

func cloneOccupation(occupation Occupation) Occupation {
	cloned := occupation
	if occupation.Shares != nil {
		cloned.Shares = append([]DayShare(nil), occupation.Shares...)
	}
	return cloned
}

func cloneDayMap(source map[string]map[string]int) map[string]map[string]int {
	cloned := make(map[string]map[string]int, len(source))
	for resourceID, days := range source {
		copied := make(map[string]int, len(days))
		for day, value := range days {
			copied[day] = value
		}
		cloned[resourceID] = copied
	}
	return cloned
}

func (l *ProjectResourceDayLedger) dayLoadLocked(resourceID, day string) DayLoad {
	capacity := l.resources[resourceID].DefaultDailyCapacity
	if override, ok := l.dayCapacities[resourceID][day]; ok {
		capacity = override
	}
	confirmed := l.dayLoads[resourceID][day]
	return DayLoad{
		ResourceID:     resourceID,
		Day:            day,
		ConfirmedUnits: confirmed,
		Capacity:       capacity,
		OverCapacity:   confirmed > capacity,
	}
}

func validOccupation(occupation Occupation, resource ResourceInfo) bool {
	if strings.TrimSpace(occupation.RequestID) == "" ||
		occupation.ResourceID != resource.ResourceID ||
		occupation.Start.IsZero() ||
		occupation.End.IsZero() ||
		!occupation.End.After(occupation.Start) ||
		occupation.DailyUnits < 1 {
		return false
	}
	switch occupation.Status {
	case RequestPending, RequestConfirmed, RequestRejected, RequestReleased:
	default:
		return false
	}

	expected := splitRequestDays(occupation.Start, occupation.End, resource.UTCOffsetMinutes, occupation.DailyUnits)
	if len(expected) != len(occupation.Shares) {
		return false
	}
	for index, share := range occupation.Shares {
		if share != expected[index] {
			return false
		}
	}
	return true
}

func validRejection(rejection Rejection, requestID, resourceID string) bool {
	return rejection.RequestID == requestID &&
		rejection.ResourceID == resourceID &&
		validDayKey(rejection.Day) &&
		rejection.Needed > 0 &&
		rejection.Reason != ""
}

func sameDayMap(left, right map[string]map[string]int) bool {
	if len(left) != len(right) {
		return false
	}
	for resourceID, leftDays := range left {
		rightDays, ok := right[resourceID]
		if !ok || len(leftDays) != len(rightDays) {
			return false
		}
		for day, value := range leftDays {
			if rightDays[day] != value {
				return false
			}
		}
	}
	return true
}
