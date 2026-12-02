package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
	cfg LedgerConfig
	now time.Time
}

// NewProjectResourceDayLedger builds an empty module with the given limit.
func NewProjectResourceDayLedger(cfg LedgerConfig) *ProjectResourceDayLedger {
	return &ProjectResourceDayLedger{cfg: cfg}
}

// Config returns the limit the module was built with.
func (l *ProjectResourceDayLedger) Config() LedgerConfig {
	return l.cfg
}

// SetNow moves the module clock used when requests are created.
func (l *ProjectResourceDayLedger) SetNow(now time.Time) {
	l.now = now
}

// RegisterResource registers one resource with its timezone offset.
func (l *ProjectResourceDayLedger) RegisterResource(spec ResourceSpec) (ResourceInfo, error) {
	return ResourceInfo{}, errNotImplemented
}

// QueryResource returns one registered resource.
func (l *ProjectResourceDayLedger) QueryResource(resourceID string) (ResourceInfo, bool) {
	return ResourceInfo{}, false
}

// SetDayCapacity overrides the capacity of one resource day.
func (l *ProjectResourceDayLedger) SetDayCapacity(resourceID, day string, capacity int) (DayCapacity, error) {
	return DayCapacity{}, errNotImplemented
}

// QueryDayLoad reports confirmed units and current capacity of one day.
func (l *ProjectResourceDayLedger) QueryDayLoad(resourceID, day string) (DayLoad, error) {
	return DayLoad{}, errNotImplemented
}

// SubmitRequest splits a booking window into per-day shares.
func (l *ProjectResourceDayLedger) SubmitRequest(req OccupationRequest) (Occupation, error) {
	return Occupation{}, errNotImplemented
}

// Confirm checks every day share and confirms the request all or nothing.
func (l *ProjectResourceDayLedger) Confirm(requestID string) (Occupation, error) {
	return Occupation{}, errNotImplemented
}

// Release returns every recorded day share exactly once.
func (l *ProjectResourceDayLedger) Release(requestID string) (ReleaseResult, error) {
	return ReleaseResult{}, errNotImplemented
}

// RequestStatus returns one occupation request.
func (l *ProjectResourceDayLedger) RequestStatus(requestID string) (Occupation, bool) {
	return Occupation{}, false
}

// RejectionReason returns the stored refusal of one request.
func (l *ProjectResourceDayLedger) RejectionReason(requestID string) (Rejection, bool) {
	return Rejection{}, false
}

// Calendar returns day loads for an inclusive day range.
func (l *ProjectResourceDayLedger) Calendar(resourceID, fromDay, toDay string) ([]DayLoad, error) {
	return nil, errNotImplemented
}

// Snapshot serialises resources, capacities and occupations for recovery.
func (l *ProjectResourceDayLedger) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (l *ProjectResourceDayLedger) Restore(data []byte) error {
	return errNotImplemented
}
