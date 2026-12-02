package task

import "errors"

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidEvent        = errors.New("invalid event")
	ErrInvalidPass         = errors.New("invalid pass")
	ErrPassExists          = errors.New("pass already issued")
	ErrPassNotFound        = errors.New("pass not found")
	ErrPassVoided          = errors.New("pass voided")
	ErrPassAlreadyAdmitted = errors.New("pass already admitted")
	ErrNotRedeemed         = errors.New("pass not redeemed")
	ErrNotAdmitted         = errors.New("pass not admitted")
	ErrInvalidStation      = errors.New("invalid station")
	ErrInvalidSeq          = errors.New("invalid station sequence")
	ErrBatchExists         = errors.New("station batch already exists")
	ErrBatchNotFound       = errors.New("station batch not found")
	ErrBatchClosed         = errors.New("station batch closed")
	ErrBatchNotSynced      = errors.New("station batch not synced")
	ErrStaleBatch          = errors.New("stale station batch")
	ErrCapacity            = errors.New("venue capacity reached")
	ErrPassLimit           = errors.New("event pass limit reached")
	ErrBatchLimit          = errors.New("station batch cache limit reached")
)

// Pass states. A pass is issued once, redeemed once and may wait for a seat
// when the venue is full.
const (
	PassStateIssued           = "issued"
	PassStateRedeemed         = "redeemed"
	PassStateAdmitted         = "admitted"
	PassStatePendingAdmission = "pending_admission"
	PassStateExited           = "exited"
	PassStateVoided           = "voided"
)

// Station batch states.
const (
	BatchStateCollecting = "collecting"
	BatchStateSyncing    = "syncing"
	BatchStateReconciled = "reconciled"
	BatchStateConflict   = "conflict"
)

// Venue capacity states.
const (
	VenueStateOpen            = "open"
	VenueStateNearLimit       = "near_limit"
	VenueStateFull            = "full"
	VenueStateOverflowPending = "overflow_pending"
)

// Conflict kinds reported by offline batch reconciliation.
const (
	ConflictDuplicatePass = "duplicate_pass"
	ConflictUnknownPass   = "unknown_pass"
	ConflictStaleSeq      = "stale_sequence"
	ConflictCapacity      = "capacity_overflow"
	ConflictBatchLimit    = "batch_limit"
)

const (
	// MaxPassesPerEvent caps the number of issued passes for one event.
	MaxPassesPerEvent = 2000
	// MaxBatchesPerStation caps cached offline batches for one station.
	MaxBatchesPerStation = 16
	// NearLimitPercent is the occupancy percentage that reports near limit.
	NearLimitPercent = 80
)

// CheckInPass is one activity check-in credential.
type CheckInPass struct {
	ID      string
	EventID string
	Holder  string
	State   string
}

// StationBatch is the local ledger of one offline station and sequence.
type StationBatch struct {
	EventID   string
	StationID string
	Seq       int
	Records   []string
	State     string
}

// ScanResult reports the outcome of one gate scan.
type ScanResult struct {
	PassID          string
	State           string
	VenueState      string
	Admitted        bool
	AlreadyRedeemed bool
	Pending         bool
}

// BatchSyncResult reports the outcome of one offline batch upload.
type BatchSyncResult struct {
	StationID  string
	Seq        int
	State      string
	Admitted   int
	Duplicates int
	Pending    int
	Conflicts  int
}

// ReconcileResult reports the stored outcome of a batch.
type ReconcileResult struct {
	StationID string
	Seq       int
	State     string
	Processed int
	Conflicts int
}

// CapacitySnapshot reports venue occupancy at one point in time.
type CapacitySnapshot struct {
	EventID   string
	Capacity  int
	Occupied  int
	Available int
	State     string
}

// Conflict is one reconciliation finding waiting for an operator.
type Conflict struct {
	Kind      string
	StationID string
	Seq       int
	PassID    string
	Detail    string
}

// MarketingEventCheckin owns passes, offline station batches and occupancy.
type MarketingEventCheckin struct {
	eventID  string
	capacity int
}

// NewMarketingEventCheckin builds an empty check-in ledger for one event.
func NewMarketingEventCheckin(eventID string, capacity int) *MarketingEventCheckin {
	return &MarketingEventCheckin{}
}

// EventID returns the event identifier.
func (m *MarketingEventCheckin) EventID() string {
	return ""
}

// Capacity returns the current venue occupancy snapshot.
func (m *MarketingEventCheckin) Capacity() CapacitySnapshot {
	return CapacitySnapshot{}
}

// IssuePass issues one pass in the issued state.
func (m *MarketingEventCheckin) IssuePass(passID, holder string) (CheckInPass, error) {
	return CheckInPass{}, errNotImplemented
}

// PassState returns a copy of one pass.
func (m *MarketingEventCheckin) PassState(passID string) (CheckInPass, bool) {
	return CheckInPass{}, false
}

// VoidPass voids an issued or waiting pass.
func (m *MarketingEventCheckin) VoidPass(passID string) error {
	return errNotImplemented
}

// Scan redeems one pass at an entrance and admits it when a seat is free.
func (m *MarketingEventCheckin) Scan(stationID, passID string) (ScanResult, error) {
	return ScanResult{}, errNotImplemented
}

// Admit admits a redeemed or waiting pass when capacity allows.
func (m *MarketingEventCheckin) Admit(passID string) (ScanResult, error) {
	return ScanResult{}, errNotImplemented
}

// Exit records that an admitted holder left the venue.
func (m *MarketingEventCheckin) Exit(passID string) error {
	return errNotImplemented
}

// BeginBatch opens one offline station batch.
func (m *MarketingEventCheckin) BeginBatch(stationID string, seq int) (StationBatch, error) {
	return StationBatch{}, errNotImplemented
}

// AppendRecord adds one pass to a collecting batch, deduplicating inside it.
func (m *MarketingEventCheckin) AppendRecord(stationID string, seq int, passID string) error {
	return errNotImplemented
}

// SyncBatch uploads one station batch to the centre.
func (m *MarketingEventCheckin) SyncBatch(stationID string, seq int) (BatchSyncResult, error) {
	return BatchSyncResult{}, errNotImplemented
}

// Reconcile returns the stored outcome of one uploaded batch.
func (m *MarketingEventCheckin) Reconcile(stationID string, seq int) (ReconcileResult, error) {
	return ReconcileResult{}, errNotImplemented
}

// Batch returns a copy of one station batch.
func (m *MarketingEventCheckin) Batch(stationID string, seq int) (StationBatch, bool) {
	return StationBatch{}, false
}

// Conflicts lists all reconciliation findings in deterministic order.
func (m *MarketingEventCheckin) Conflicts() []Conflict {
	return nil
}
