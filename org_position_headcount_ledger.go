package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrInvalidPlan          = errors.New("invalid headcount plan")
	ErrPlanNotFound         = errors.New("headcount plan not found")
	ErrInvalidPosition      = errors.New("invalid position")
	ErrPositionExists       = errors.New("position already exists")
	ErrPositionNotFound     = errors.New("position not found")
	ErrPositionState        = errors.New("position state conflict")
	ErrPositionOccupied     = errors.New("position still occupied")
	ErrPositionLocked       = errors.New("position has an active headcount lock")
	ErrHeadcountUnavailable = errors.New("headcount lock already held")
	ErrHeadcountExhausted   = errors.New("department headcount exhausted")
	ErrInvalidLock          = errors.New("invalid headcount lock")
	ErrLockNotFound         = errors.New("headcount lock not found")
	ErrLockExpired          = errors.New("headcount lock expired")
	ErrLockState            = errors.New("headcount lock state conflict")
	ErrInvalidTransfer      = errors.New("invalid headcount transfer")
	ErrTransferNotFound     = errors.New("headcount transfer not found")
	ErrTransferState        = errors.New("headcount transfer state conflict")
	ErrBadSnapshot          = errors.New("malformed headcount snapshot")
)

// Position states.
const (
	PositionPlanned  = "planned"
	PositionOpen     = "open"
	PositionOccupied = "occupied"
	PositionFrozen   = "frozen"
	PositionClosed   = "closed"
)

// Headcount lock states.
const (
	LockLocked   = "locked"
	LockHired    = "hired"
	LockReleased = "released"
	LockExpired  = "expired"
)

// Transfer states.
const (
	TransferPending   = "pending"
	TransferCommitted = "committed"
	TransferCancelled = "cancelled"
)

// snapshotVersion is the supported snapshot payload format.
const snapshotVersion = 1

// transferLockTTL is the absolute validity window of the target reservation
// created when a cross-department transfer is started. The transfer has no
// caller-supplied TTL, so the reservation keeps a bounded absolute expiry.
const transferLockTTL = 24 * time.Hour

// HeadcountPlan is one published version of a department headcount plan.
type HeadcountPlan struct {
	PlanID       string
	DepartmentID string
	Approved     int
	Version      int
	PublishedAt  time.Time
}

// Position is one approved role carrying a plan version.
type Position struct {
	PositionID   string
	DepartmentID string
	Title        string
	State        string
	OccupantID   string
	PlanVersion  int
}

// HeadcountLock reserves one position slot until an absolute expiry.
type HeadcountLock struct {
	LockID      string
	PositionID  string
	CandidateID string
	State       string
	ExpiresAt   time.Time
}

// Transfer moves one employee from a source position to an open target position.
type Transfer struct {
	TransferID       string
	SourcePositionID string
	TargetPositionID string
	FromDepartmentID string
	ToDepartmentID   string
	EmployeeID       string
	LockID           string
	State            string
	EffectiveAt      time.Time
}

// DepartmentBalance is the headcount reconciliation of one department.
type DepartmentBalance struct {
	DepartmentID string
	PlanVersion  int
	Approved     int
	Occupied     int
	Locked       int
	Remaining    int
}

// snapshotEnvelope is the versioned serialisation of the whole ledger.
type snapshotEnvelope struct {
	Version     int                      `json:"version"`
	Plans       map[string]HeadcountPlan `json:"plans"`
	Positions   map[string]Position      `json:"positions"`
	Locks       map[string]HeadcountLock `json:"locks"`
	Transfers   map[string]Transfer      `json:"transfers"`
	LockSeq     int                      `json:"lock_seq"`
	TransferSeq int                      `json:"transfer_seq"`
}

// OrgPositionHeadcountLedger owns plans, positions, locks and transfers.
type OrgPositionHeadcountLedger struct {
	mu  sync.Mutex
	now time.Time

	plans       map[string]HeadcountPlan
	positions   map[string]Position
	locks       map[string]HeadcountLock
	transfers   map[string]Transfer
	lockSeq     int
	transferSeq int
}

// NewOrgPositionHeadcountLedger builds an empty ledger.
func NewOrgPositionHeadcountLedger() *OrgPositionHeadcountLedger {
	return &OrgPositionHeadcountLedger{
		plans:       make(map[string]HeadcountPlan),
		positions:   make(map[string]Position),
		locks:       make(map[string]HeadcountLock),
		transfers:   make(map[string]Transfer),
		lockSeq:     0,
		transferSeq: 0,
	}
}

// SetNow moves the ledger clock used for plan, lock and transfer timestamps.
func (o *OrgPositionHeadcountLedger) SetNow(now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.now = now
}

// ensureLocked lazily initialises the maps so a zero-value ledger is usable.
// The caller must hold o.mu.
func (o *OrgPositionHeadcountLedger) ensureLocked() {
	if o.plans == nil {
		o.plans = make(map[string]HeadcountPlan)
	}
	if o.positions == nil {
		o.positions = make(map[string]Position)
	}
	if o.locks == nil {
		o.locks = make(map[string]HeadcountLock)
	}
	if o.transfers == nil {
		o.transfers = make(map[string]Transfer)
	}
}

// clockLocked returns the injected clock, falling back to wall-clock time.
// The caller must hold o.mu.
func (o *OrgPositionHeadcountLedger) clockLocked() time.Time {
	if o.now.IsZero() {
		return time.Now()
	}
	return o.now
}

// sweepExpiredLocked transitions every due locked reservation to expired so
// balances and state checks only see currently valid locks. The caller must
// hold o.mu.
func (o *OrgPositionHeadcountLedger) sweepExpiredLocked(now time.Time) {
	for lockID, lock := range o.locks {
		if lock.State != LockLocked {
			continue
		}
		if !now.Before(lock.ExpiresAt) {
			lock.State = LockExpired
			o.locks[lockID] = lock
		}
	}
}

// activeLockOnPositionLocked returns the valid lock held on a position.
// The caller must hold o.mu.
func (o *OrgPositionHeadcountLedger) activeLockOnPositionLocked(positionID string) (HeadcountLock, string, bool) {
	for lockID, lock := range o.locks {
		if lock.PositionID != positionID || lock.State != LockLocked {
			continue
		}
		return lock, lockID, true
	}
	return HeadcountLock{}, "", false
}

// currentPlanLocked returns the highest-version plan published for a dept.
// The caller must hold o.mu.
func (o *OrgPositionHeadcountLedger) currentPlanLocked(departmentID string) (HeadcountPlan, bool) {
	var current HeadcountPlan
	found := false
	for _, plan := range o.plans {
		if plan.DepartmentID != departmentID {
			continue
		}
		if !found || plan.Version > current.Version {
			current = plan
			found = true
		}
	}
	return current, found
}

// nextPlanVersionLocked assigns the next per-department version starting at 1.
// The caller must hold o.mu.
func (o *OrgPositionHeadcountLedger) nextPlanVersionLocked(departmentID string) int {
	version := 0
	for _, plan := range o.plans {
		if plan.DepartmentID == departmentID && plan.Version > version {
			version = plan.Version
		}
	}
	return version + 1
}

// departmentUsageLocked counts occupied positions and active locks of a dept.
// The caller must hold o.mu.
func (o *OrgPositionHeadcountLedger) departmentUsageLocked(departmentID string, now time.Time) (occupied int, locked int) {
	for _, position := range o.positions {
		if position.DepartmentID != departmentID {
			continue
		}
		if position.State == PositionOccupied {
			occupied++
		}
	}
	for _, lock := range o.locks {
		if lock.State != LockLocked {
			continue
		}
		position, ok := o.positions[lock.PositionID]
		if !ok || position.DepartmentID != departmentID {
			continue
		}
		if !now.Before(lock.ExpiresAt) {
			continue
		}
		locked++
	}
	return occupied, locked
}

// PublishPlan publishes the next plan version of one department.
func (o *OrgPositionHeadcountLedger) PublishPlan(planID, departmentID string, approved int) (HeadcountPlan, error) {
	if planID == "" || departmentID == "" || approved < 0 {
		return HeadcountPlan{}, ErrInvalidPlan
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	plan := HeadcountPlan{
		PlanID:       planID,
		DepartmentID: departmentID,
		Approved:     approved,
		Version:      o.nextPlanVersionLocked(departmentID),
		PublishedAt:  o.clockLocked(),
	}
	o.plans[planID] = plan
	return plan, nil
}

// CurrentPlan returns the current (latest version) plan of one department.
func (o *OrgPositionHeadcountLedger) CurrentPlan(departmentID string) (HeadcountPlan, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if departmentID == "" {
		return HeadcountPlan{}, false
	}
	return o.currentPlanLocked(departmentID)
}

// PlanByID returns one published plan.
func (o *OrgPositionHeadcountLedger) PlanByID(planID string) (HeadcountPlan, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	plan, ok := o.plans[planID]
	return plan, ok
}

// CreatePosition registers one planned position under the current department plan.
func (o *OrgPositionHeadcountLedger) CreatePosition(positionID, departmentID, title string) (Position, error) {
	if positionID == "" || departmentID == "" {
		return Position{}, ErrInvalidPosition
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	plan, ok := o.currentPlanLocked(departmentID)
	if !ok {
		return Position{}, ErrPlanNotFound
	}
	if _, exists := o.positions[positionID]; exists {
		return Position{}, ErrPositionExists
	}

	position := Position{
		PositionID:   positionID,
		DepartmentID: departmentID,
		Title:        title,
		State:        PositionPlanned,
		PlanVersion:  plan.Version,
	}
	o.positions[positionID] = position
	return position, nil
}

// OpenPosition moves a planned position to open.
func (o *OrgPositionHeadcountLedger) OpenPosition(positionID string) (Position, error) {
	if positionID == "" {
		return Position{}, ErrPositionNotFound
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	position, ok := o.positions[positionID]
	if !ok {
		return Position{}, ErrPositionNotFound
	}
	if position.State != PositionPlanned {
		return Position{}, ErrPositionState
	}

	position.State = PositionOpen
	o.positions[positionID] = position
	return position, nil
}

// ClosePosition closes a position that has no occupant and no active lock.
func (o *OrgPositionHeadcountLedger) ClosePosition(positionID string) (Position, error) {
	if positionID == "" {
		return Position{}, ErrPositionNotFound
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	position, ok := o.positions[positionID]
	if !ok {
		return Position{}, ErrPositionNotFound
	}
	if position.State == PositionClosed {
		return Position{}, ErrPositionState
	}
	if position.State == PositionOccupied || position.OccupantID != "" {
		return Position{}, ErrPositionOccupied
	}
	if _, _, locked := o.activeLockOnPositionLocked(positionID); locked {
		return Position{}, ErrPositionLocked
	}

	position.State = PositionClosed
	o.positions[positionID] = position
	return position, nil
}

// LockHeadcount reserves one open position for a candidate with an absolute expiry.
func (o *OrgPositionHeadcountLedger) LockHeadcount(positionID, candidateID string, ttl time.Duration) (HeadcountLock, error) {
	if positionID == "" {
		return HeadcountLock{}, ErrPositionNotFound
	}
	if ttl <= 0 {
		return HeadcountLock{}, ErrInvalidLock
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	position, ok := o.positions[positionID]
	if !ok {
		return HeadcountLock{}, ErrPositionNotFound
	}
	if position.State != PositionOpen || position.OccupantID != "" {
		return HeadcountLock{}, ErrPositionState
	}
	if _, _, exists := o.activeLockOnPositionLocked(positionID); exists {
		return HeadcountLock{}, ErrHeadcountUnavailable
	}

	approved := 0
	if plan, ok := o.currentPlanLocked(position.DepartmentID); ok {
		approved = plan.Approved
	}
	occupied, locked := o.departmentUsageLocked(position.DepartmentID, now)
	if occupied+locked >= approved {
		return HeadcountLock{}, ErrHeadcountExhausted
	}

	o.lockSeq++
	lock := HeadcountLock{
		LockID:      fmt.Sprintf("lock-%d", o.lockSeq),
		PositionID:  positionID,
		CandidateID: candidateID,
		State:       LockLocked,
		ExpiresAt:   now.Add(ttl),
	}
	o.locks[lock.LockID] = lock
	return lock, nil
}

// ReleaseLock releases a still-locked headcount reservation.
func (o *OrgPositionHeadcountLedger) ReleaseLock(lockID string) (HeadcountLock, error) {
	if lockID == "" {
		return HeadcountLock{}, ErrLockNotFound
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	lock, ok := o.locks[lockID]
	if !ok {
		return HeadcountLock{}, ErrLockNotFound
	}
	switch lock.State {
	case LockLocked:
		lock.State = LockReleased
		o.locks[lockID] = lock
		return lock, nil
	case LockExpired:
		return lock, ErrLockExpired
	default:
		return lock, ErrLockState
	}
}

// Hire converts one active lock into an occupied position.
func (o *OrgPositionHeadcountLedger) Hire(positionID, lockID, employeeID string) (Position, error) {
	if employeeID == "" {
		return Position{}, ErrInvalidPosition
	}
	if positionID == "" || lockID == "" {
		return Position{}, ErrInvalidLock
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	lock, ok := o.locks[lockID]
	if !ok {
		return Position{}, ErrLockNotFound
	}
	if lock.PositionID != positionID {
		return Position{}, ErrInvalidLock
	}
	switch lock.State {
	case LockHired, LockReleased:
		return Position{}, ErrLockState
	case LockExpired:
		return Position{}, ErrLockExpired
	case LockLocked:
		if !now.Before(lock.ExpiresAt) {
			lock.State = LockExpired
			o.locks[lockID] = lock
			return Position{}, ErrLockExpired
		}
	default:
		return Position{}, ErrLockState
	}

	position, ok := o.positions[positionID]
	if !ok {
		return Position{}, ErrPositionNotFound
	}
	if position.State != PositionOpen || position.OccupantID != "" {
		return Position{}, ErrPositionState
	}

	// Consume the reservation and occupy the role inside the same critical
	// section: locked decreases by one, occupied increases by one.
	lock.State = LockHired
	o.locks[lockID] = lock

	position.State = PositionOccupied
	position.OccupantID = employeeID
	o.positions[positionID] = position
	return position, nil
}

// ReleasePosition frees an occupied position and returns its headcount.
func (o *OrgPositionHeadcountLedger) ReleasePosition(positionID string) (Position, error) {
	if positionID == "" {
		return Position{}, ErrPositionNotFound
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	position, ok := o.positions[positionID]
	if !ok {
		return Position{}, ErrPositionNotFound
	}
	if position.State != PositionOccupied {
		return Position{}, ErrPositionState
	}

	position.State = PositionOpen
	position.OccupantID = ""
	o.positions[positionID] = position
	return position, nil
}

// StartTransfer locks the target position and leaves the source occupied until commit.
func (o *OrgPositionHeadcountLedger) StartTransfer(sourcePositionID, targetPositionID, employeeID string) (Transfer, error) {
	if sourcePositionID == "" || targetPositionID == "" || employeeID == "" {
		return Transfer{}, ErrInvalidTransfer
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	source, ok := o.positions[sourcePositionID]
	if !ok {
		return Transfer{}, ErrPositionNotFound
	}
	if source.State != PositionOccupied || source.OccupantID != employeeID {
		return Transfer{}, ErrInvalidTransfer
	}

	target, ok := o.positions[targetPositionID]
	if !ok {
		return Transfer{}, ErrPositionNotFound
	}
	if target.State != PositionOpen || target.OccupantID != "" {
		return Transfer{}, ErrPositionState
	}
	if target.DepartmentID == source.DepartmentID {
		return Transfer{}, ErrInvalidTransfer
	}
	if _, _, exists := o.activeLockOnPositionLocked(targetPositionID); exists {
		return Transfer{}, ErrHeadcountUnavailable
	}

	approved := 0
	if plan, ok := o.currentPlanLocked(target.DepartmentID); ok {
		approved = plan.Approved
	}
	occupied, locked := o.departmentUsageLocked(target.DepartmentID, now)
	if occupied+locked >= approved {
		return Transfer{}, ErrHeadcountExhausted
	}

	o.transferSeq++
	transferID := fmt.Sprintf("transfer-%d", o.transferSeq)
	o.lockSeq++
	lockID := fmt.Sprintf("lock-%d", o.lockSeq)

	// The target slot is reserved first; the source keeps counting until commit.
	lock := HeadcountLock{
		LockID:      lockID,
		PositionID:  targetPositionID,
		CandidateID: employeeID,
		State:       LockLocked,
		ExpiresAt:   now.Add(transferLockTTL),
	}
	o.locks[lockID] = lock

	transfer := Transfer{
		TransferID:       transferID,
		SourcePositionID: sourcePositionID,
		TargetPositionID: targetPositionID,
		FromDepartmentID: source.DepartmentID,
		ToDepartmentID:   target.DepartmentID,
		EmployeeID:       employeeID,
		LockID:           lockID,
		State:            TransferPending,
		EffectiveAt:      now,
	}
	o.transfers[transferID] = transfer
	return transfer, nil
}

// CommitTransfer occupies the target position and releases the source position.
func (o *OrgPositionHeadcountLedger) CommitTransfer(transferID string) (Transfer, error) {
	if transferID == "" {
		return Transfer{}, ErrTransferNotFound
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	transfer, ok := o.transfers[transferID]
	if !ok {
		return Transfer{}, ErrTransferNotFound
	}
	if transfer.State != TransferPending {
		return Transfer{}, ErrTransferState
	}

	lock, ok := o.locks[transfer.LockID]
	if !ok {
		return Transfer{}, ErrLockNotFound
	}
	if lock.State == LockExpired || !now.Before(lock.ExpiresAt) {
		lock.State = LockExpired
		o.locks[transfer.LockID] = lock
		return Transfer{}, ErrLockExpired
	}
	if lock.State != LockLocked {
		return Transfer{}, ErrTransferState
	}

	source, sourceOK := o.positions[transfer.SourcePositionID]
	target, targetOK := o.positions[transfer.TargetPositionID]
	if !sourceOK || !targetOK {
		return Transfer{}, ErrPositionNotFound
	}

	// Target reservation converts to occupancy (locked-1, target occupied+1)
	// and the source role is released (source occupied-1); all atomic.
	lock.State = LockHired
	o.locks[transfer.LockID] = lock

	target.State = PositionOccupied
	target.OccupantID = transfer.EmployeeID
	o.positions[transfer.TargetPositionID] = target

	source.State = PositionOpen
	source.OccupantID = ""
	o.positions[transfer.SourcePositionID] = source

	transfer.State = TransferCommitted
	transfer.EffectiveAt = now
	o.transfers[transferID] = transfer
	return transfer, nil
}

// CancelTransfer releases the target lock of a pending transfer.
func (o *OrgPositionHeadcountLedger) CancelTransfer(transferID string) (Transfer, error) {
	if transferID == "" {
		return Transfer{}, ErrTransferNotFound
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	transfer, ok := o.transfers[transferID]
	if !ok {
		return Transfer{}, ErrTransferNotFound
	}
	if transfer.State != TransferPending {
		return Transfer{}, ErrTransferState
	}

	// Only the target reservation is released; the source stays occupied.
	if lock, ok := o.locks[transfer.LockID]; ok && lock.State == LockLocked {
		lock.State = LockReleased
		o.locks[transfer.LockID] = lock
	}

	transfer.State = TransferCancelled
	o.transfers[transferID] = transfer
	return transfer, nil
}

// Balance reports approved, occupied, locked and remaining headcount.
// Remaining is Approved - Occupied - Locked and may be negative after a plan
// downgrade; the ledger never smooths over or evicts existing occupants.
func (o *OrgPositionHeadcountLedger) Balance(departmentID string) DepartmentBalance {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()
	now := o.clockLocked()
	o.sweepExpiredLocked(now)

	balance := DepartmentBalance{DepartmentID: departmentID}
	if plan, ok := o.currentPlanLocked(departmentID); ok {
		balance.PlanVersion = plan.Version
		balance.Approved = plan.Approved
	}
	balance.Occupied, balance.Locked = o.departmentUsageLocked(departmentID, now)
	balance.Remaining = balance.Approved - balance.Occupied - balance.Locked
	return balance
}

// Occupants lists the occupied positions of one department, sorted by ID.
func (o *OrgPositionHeadcountLedger) Occupants(departmentID string) []Position {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	occupants := make([]Position, 0)
	for _, position := range o.positions {
		if position.DepartmentID == departmentID && position.State == PositionOccupied {
			occupants = append(occupants, position)
		}
	}
	sort.Slice(occupants, func(i, j int) bool {
		return occupants[i].PositionID < occupants[j].PositionID
	})
	return occupants
}

// PositionState returns one position record.
func (o *OrgPositionHeadcountLedger) PositionState(positionID string) (Position, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	position, ok := o.positions[positionID]
	return position, ok
}

// TransferState returns one transfer record.
func (o *OrgPositionHeadcountLedger) TransferState(transferID string) (Transfer, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	transfer, ok := o.transfers[transferID]
	return transfer, ok
}

// Snapshot serialises plans, positions, locks and transfers.
func (o *OrgPositionHeadcountLedger) Snapshot() ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	payload := snapshotEnvelope{
		Version:     snapshotVersion,
		Plans:       o.plans,
		Positions:   o.positions,
		Locks:       o.locks,
		Transfers:   o.transfers,
		LockSeq:     o.lockSeq,
		TransferSeq: o.transferSeq,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the ledger content with a snapshot payload. A corrupt
// payload is rejected with ErrBadSnapshot and leaves the current ledger intact.
func (o *OrgPositionHeadcountLedger) Restore(data []byte) error {
	var payload snapshotEnvelope
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion ||
		payload.Plans == nil || payload.Positions == nil ||
		payload.Locks == nil || payload.Transfers == nil {
		return ErrBadSnapshot
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	o.ensureLocked()

	o.plans = payload.Plans
	o.positions = payload.Positions
	o.locks = payload.Locks
	o.transfers = payload.Transfers
	o.lockSeq = payload.LockSeq
	o.transferSeq = payload.TransferSeq
	return nil
}
