package task

import (
	"errors"
	"sort"
	"strings"
	"sync"
)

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

type storedPass struct {
	pass     CheckInPass
	redeemed bool
}

type storedBatch struct {
	batch       StationBatch
	recordSet   map[string]struct{}
	syncStarted bool
	synced      bool
	syncResult  BatchSyncResult
	syncErr     error
	conflicts   int
}

type stationLedger struct {
	batches          map[int]*storedBatch
	lastProcessedSeq int
}

// MarketingEventCheckin owns passes, offline station batches and occupancy.
// Redemption is keyed only by pass ID: Holder is descriptive metadata and a
// holder change cannot create a second admission or occupancy record.
type MarketingEventCheckin struct {
	mu          sync.Mutex
	eventID     string
	capacity    int
	passes      map[string]*storedPass
	stations    map[string]*stationLedger
	occupied    int
	pending     int
	conflictLog []Conflict
}

// NewMarketingEventCheckin builds an empty check-in ledger for one event.
func NewMarketingEventCheckin(eventID string, capacity int) *MarketingEventCheckin {
	if capacity < 0 {
		capacity = 0
	}
	return &MarketingEventCheckin{
		eventID:  eventID,
		capacity: capacity,
		passes:   make(map[string]*storedPass),
		stations: make(map[string]*stationLedger),
	}
}

// EventID returns the event identifier.
func (m *MarketingEventCheckin) EventID() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.eventID
}

// Capacity returns the current venue occupancy snapshot.
func (m *MarketingEventCheckin) Capacity() CapacitySnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.capacityLocked()
}

// IssuePass issues one pass in the issued state.
func (m *MarketingEventCheckin) IssuePass(passID, holder string) (CheckInPass, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(m.eventID) == "" {
		return CheckInPass{}, ErrInvalidEvent
	}
	if strings.TrimSpace(passID) == "" || strings.TrimSpace(holder) == "" {
		return CheckInPass{}, ErrInvalidPass
	}
	if _, exists := m.passes[passID]; exists {
		return CheckInPass{}, ErrPassExists
	}
	if len(m.passes) >= MaxPassesPerEvent {
		return CheckInPass{}, ErrPassLimit
	}

	pass := CheckInPass{
		ID:      passID,
		EventID: m.eventID,
		Holder:  holder,
		State:   PassStateIssued,
	}
	m.passes[passID] = &storedPass{pass: pass}
	return pass, nil
}

// PassState returns a copy of one pass.
func (m *MarketingEventCheckin) PassState(passID string) (CheckInPass, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pass, ok := m.passes[passID]
	if !ok {
		return CheckInPass{}, false
	}
	return pass.pass, true
}

// VoidPass voids an issued or waiting pass.
func (m *MarketingEventCheckin) VoidPass(passID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	pass, ok := m.passes[passID]
	if !ok {
		return ErrPassNotFound
	}

	switch pass.pass.State {
	case PassStateVoided:
		return ErrPassVoided
	case PassStateIssued:
		pass.pass.State = PassStateVoided
		return nil
	case PassStatePendingAdmission:
		pass.pass.State = PassStateVoided
		m.pending--
		return nil
	case PassStateAdmitted:
		return ErrPassAlreadyAdmitted
	default:
		return ErrNotRedeemed
	}
}

// Scan redeems one pass at an entrance and admits it when a seat is free.
// A credential is redeemable only once; a previous redemption is reported
// even if the holder has since exited.
func (m *MarketingEventCheckin) Scan(stationID, passID string) (ScanResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pass, ok := m.passes[passID]
	if !ok {
		return ScanResult{}, ErrPassNotFound
	}
	if pass.pass.State == PassStateVoided {
		return ScanResult{}, ErrPassVoided
	}

	if pass.redeemed {
		return ScanResult{
			PassID:          passID,
			State:           pass.pass.State,
			VenueState:      m.capacityLocked().State,
			AlreadyRedeemed: true,
			Pending:         pass.pass.State == PassStatePendingAdmission,
		}, nil
	}

	pass.redeemed = true
	if m.occupied < m.capacity {
		pass.pass.State = PassStateAdmitted
		m.occupied++
	} else {
		pass.pass.State = PassStatePendingAdmission
		m.pending++
		m.addConflictLocked(Conflict{
			Kind:      ConflictCapacity,
			StationID: stationID,
			PassID:    passID,
			Detail:    "venue capacity reached during scan",
		})
	}

	return ScanResult{
		PassID:     passID,
		State:      pass.pass.State,
		VenueState: m.capacityLocked().State,
		Admitted:   pass.pass.State == PassStateAdmitted,
		Pending:    pass.pass.State == PassStatePendingAdmission,
	}, nil
}

// Admit admits a waiting pass when capacity allows. Exited credentials are
// terminal and cannot be re-admitted without issuing a new credential.
func (m *MarketingEventCheckin) Admit(passID string) (ScanResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	pass, ok := m.passes[passID]
	if !ok {
		return ScanResult{}, ErrPassNotFound
	}

	switch pass.pass.State {
	case PassStateVoided:
		return ScanResult{}, ErrPassVoided
	case PassStateAdmitted:
		return ScanResult{}, ErrPassAlreadyAdmitted
	case PassStateExited:
		return ScanResult{}, ErrPassAlreadyAdmitted
	case PassStateIssued:
		return ScanResult{}, ErrNotRedeemed
	case PassStatePendingAdmission:
		if m.occupied >= m.capacity {
			return ScanResult{}, ErrCapacity
		}
		pass.pass.State = PassStateAdmitted
		m.occupied++
		m.pending--
		return ScanResult{
			PassID:     passID,
			State:      pass.pass.State,
			VenueState: m.capacityLocked().State,
			Admitted:   true,
		}, nil
	default:
		return ScanResult{}, ErrNotRedeemed
	}
}

// Exit records that an admitted holder left the venue.
func (m *MarketingEventCheckin) Exit(passID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	pass, ok := m.passes[passID]
	if !ok {
		return ErrPassNotFound
	}
	if pass.pass.State != PassStateAdmitted {
		return ErrNotAdmitted
	}

	pass.pass.State = PassStateExited
	if m.occupied > 0 {
		m.occupied--
	}
	return nil
}

// BeginBatch opens one offline station batch.
func (m *MarketingEventCheckin) BeginBatch(stationID string, seq int) (StationBatch, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(stationID) == "" {
		return StationBatch{}, ErrInvalidStation
	}
	if seq <= 0 {
		return StationBatch{}, ErrInvalidSeq
	}

	ledger := m.stations[stationID]
	if ledger != nil {
		if _, exists := ledger.batches[seq]; exists {
			return StationBatch{}, ErrBatchExists
		}
		if len(ledger.batches) >= MaxBatchesPerStation {
			m.addConflictLocked(Conflict{
				Kind:      ConflictBatchLimit,
				StationID: stationID,
				Seq:       seq,
				Detail:    "station batch cache limit reached",
			})
			return StationBatch{}, ErrBatchLimit
		}
	} else {
		ledger = &stationLedger{batches: make(map[int]*storedBatch)}
		m.stations[stationID] = ledger
	}

	batch := StationBatch{
		EventID:   m.eventID,
		StationID: stationID,
		Seq:       seq,
		State:     BatchStateCollecting,
	}
	ledger.batches[seq] = &storedBatch{
		batch:     batch,
		recordSet: make(map[string]struct{}),
	}
	return copyBatch(batch), nil
}

// AppendRecord adds one pass to a collecting batch, deduplicating inside it.
func (m *MarketingEventCheckin) AppendRecord(stationID string, seq int, passID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(stationID) == "" {
		return ErrInvalidStation
	}
	if seq <= 0 {
		return ErrInvalidSeq
	}

	batch, ok := m.batchLocked(stationID, seq)
	if !ok {
		return ErrBatchNotFound
	}
	if batch.batch.State != BatchStateCollecting {
		return ErrBatchClosed
	}
	if _, exists := batch.recordSet[passID]; exists {
		return nil
	}

	batch.recordSet[passID] = struct{}{}
	batch.batch.Records = append(batch.batch.Records, passID)
	return nil
}

// SyncBatch uploads one station batch to the centre. Batch order is decided by
// station sequence at sync time, not by station clocks; the highest processed
// sequence per station makes older uploads stale.
func (m *MarketingEventCheckin) SyncBatch(stationID string, seq int) (BatchSyncResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(stationID) == "" {
		return BatchSyncResult{}, ErrInvalidStation
	}
	if seq <= 0 {
		return BatchSyncResult{}, ErrInvalidSeq
	}

	batch, ok := m.batchLocked(stationID, seq)
	if !ok {
		return BatchSyncResult{}, ErrBatchNotFound
	}
	if batch.synced {
		return batch.syncResult, nil
	}
	if batch.syncStarted {
		if batch.syncErr != nil {
			return BatchSyncResult{}, batch.syncErr
		}
		return batch.syncResult, nil
	}
	if batch.batch.State != BatchStateCollecting {
		return BatchSyncResult{}, ErrBatchClosed
	}

	ledger := m.stations[stationID]
	if seq <= ledger.lastProcessedSeq {
		batch.syncStarted = true
		batch.syncErr = ErrStaleBatch
		batch.batch.State = BatchStateConflict
		m.addConflictLocked(Conflict{
			Kind:      ConflictStaleSeq,
			StationID: stationID,
			Seq:       seq,
			Detail:    "batch sequence is older than an already processed batch",
		})
		return BatchSyncResult{}, ErrStaleBatch
	}

	batch.syncStarted = true
	batch.batch.State = BatchStateSyncing
	result := BatchSyncResult{
		StationID: stationID,
		Seq:       seq,
	}

	for _, passID := range batch.batch.Records {
		pass, exists := m.passes[passID]
		if !exists {
			result.Conflicts++
			batch.conflicts++
			m.addConflictLocked(Conflict{
				Kind:      ConflictUnknownPass,
				StationID: stationID,
				Seq:       seq,
				PassID:    passID,
				Detail:    "pass is not known to this event",
			})
			continue
		}
		if pass.redeemed {
			result.Duplicates++
			result.Conflicts++
			batch.conflicts++
			m.addConflictLocked(Conflict{
				Kind:      ConflictDuplicatePass,
				StationID: stationID,
				Seq:       seq,
				PassID:    passID,
				Detail:    "pass was already redeemed by another station or batch",
			})
			continue
		}
		if pass.pass.State == PassStateVoided {
			result.Conflicts++
			batch.conflicts++
			m.addConflictLocked(Conflict{
				Kind:      ConflictUnknownPass,
				StationID: stationID,
				Seq:       seq,
				PassID:    passID,
				Detail:    "pass was voided before batch upload",
			})
			continue
		}

		pass.redeemed = true
		if m.occupied < m.capacity {
			pass.pass.State = PassStateAdmitted
			m.occupied++
			result.Admitted++
		} else {
			pass.pass.State = PassStatePendingAdmission
			m.pending++
			result.Pending++
			result.Conflicts++
			batch.conflicts++
			m.addConflictLocked(Conflict{
				Kind:      ConflictCapacity,
				StationID: stationID,
				Seq:       seq,
				PassID:    passID,
				Detail:    "venue capacity reached during batch upload",
			})
		}
	}

	if result.Conflicts > 0 {
		result.State = BatchStateConflict
		batch.batch.State = BatchStateConflict
	} else {
		result.State = BatchStateReconciled
		batch.batch.State = BatchStateReconciled
	}
	batch.syncResult = result
	batch.synced = true
	if seq > ledger.lastProcessedSeq {
		ledger.lastProcessedSeq = seq
	}
	return result, nil
}

// Reconcile returns the stored outcome of one uploaded batch.
func (m *MarketingEventCheckin) Reconcile(stationID string, seq int) (ReconcileResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if strings.TrimSpace(stationID) == "" {
		return ReconcileResult{}, ErrInvalidStation
	}
	if seq <= 0 {
		return ReconcileResult{}, ErrInvalidSeq
	}

	batch, ok := m.batchLocked(stationID, seq)
	if !ok {
		return ReconcileResult{}, ErrBatchNotFound
	}
	if !batch.synced {
		return ReconcileResult{}, ErrBatchNotSynced
	}

	return ReconcileResult{
		StationID: stationID,
		Seq:       seq,
		State:     batch.batch.State,
		Processed: len(batch.batch.Records),
		Conflicts: batch.conflicts,
	}, nil
}

// Batch returns a copy of one station batch.
func (m *MarketingEventCheckin) Batch(stationID string, seq int) (StationBatch, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	batch, ok := m.batchLocked(stationID, seq)
	if !ok {
		return StationBatch{}, false
	}
	return copyBatch(batch.batch), true
}

// Conflicts lists all reconciliation findings in deterministic order.
func (m *MarketingEventCheckin) Conflicts() []Conflict {
	m.mu.Lock()
	defer m.mu.Unlock()

	conflicts := append([]Conflict(nil), m.conflictLog...)
	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].StationID != conflicts[j].StationID {
			return conflicts[i].StationID < conflicts[j].StationID
		}
		if conflicts[i].Seq != conflicts[j].Seq {
			return conflicts[i].Seq < conflicts[j].Seq
		}
		if conflicts[i].PassID != conflicts[j].PassID {
			return conflicts[i].PassID < conflicts[j].PassID
		}
		if conflicts[i].Kind != conflicts[j].Kind {
			return conflicts[i].Kind < conflicts[j].Kind
		}
		return conflicts[i].Detail < conflicts[j].Detail
	})
	return conflicts
}

func (m *MarketingEventCheckin) capacityLocked() CapacitySnapshot {
	available := m.capacity - m.occupied
	if available < 0 {
		available = 0
	}

	state := VenueStateOpen
	switch {
	case m.pending > 0:
		state = VenueStateOverflowPending
	case m.occupied >= m.capacity:
		state = VenueStateFull
	case m.capacity > 0 && m.occupied*100 >= m.capacity*NearLimitPercent:
		state = VenueStateNearLimit
	}

	return CapacitySnapshot{
		EventID:   m.eventID,
		Capacity:  m.capacity,
		Occupied:  m.occupied,
		Available: available,
		State:     state,
	}
}

func (m *MarketingEventCheckin) batchLocked(stationID string, seq int) (*storedBatch, bool) {
	ledger, ok := m.stations[stationID]
	if !ok {
		return nil, false
	}
	batch, ok := ledger.batches[seq]
	return batch, ok
}

func (m *MarketingEventCheckin) addConflictLocked(conflict Conflict) {
	m.conflictLog = append(m.conflictLog, conflict)
}

func copyBatch(batch StationBatch) StationBatch {
	batch.Records = append([]string(nil), batch.Records...)
	return batch
}
