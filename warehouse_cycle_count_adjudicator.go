package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidTask       = errors.New("invalid count task")
	ErrTaskExists        = errors.New("count task already exists")
	ErrTaskNotFound      = errors.New("count task not found")
	ErrTaskState         = errors.New("count task state conflict")
	ErrTaskLimit         = errors.New("open count task limit reached")
	ErrInvalidLocation   = errors.New("invalid location")
	ErrLocationBusy      = errors.New("location already under count")
	ErrLocationFrozen    = errors.New("location frozen for cycle count")
	ErrInvalidBatch      = errors.New("invalid batch")
	ErrInvalidCount      = errors.New("invalid count quantity")
	ErrInvalidSource     = errors.New("invalid count source")
	ErrInvalidOperator   = errors.New("invalid operator")
	ErrCountExists       = errors.New("first count already registered")
	ErrCountMissing      = errors.New("first count not registered")
	ErrVarianceExists    = errors.New("open variance already exists")
	ErrVarianceState     = errors.New("variance state conflict")
	ErrBlindDecided      = errors.New("blind count already decided")
	ErrAdjustmentState   = errors.New("adjustment not allowed")
	ErrInvalidMovement   = errors.New("invalid stock movement")
	ErrStockNegative     = errors.New("stock would become negative")
	ErrInvalidAdjustment = errors.New("invalid adjustment quantity")
	ErrBadSnapshot       = errors.New("malformed count snapshot")
)

// Count task states.
const (
	TaskScheduled           = "scheduled"
	TaskCounting            = "counting"
	TaskVarianceReview      = "variance_review"
	TaskBlindCounting       = "blind_counting"
	TaskPendingAdjudication = "pending_adjudication"
	TaskAdjustable          = "adjustable"
	TaskClosed              = "closed"
	TaskCanceled            = "canceled"
)

// Count sources.
const (
	SourceManual  = "manual"
	SourceScanner = "scanner"
	SourceSystem  = "system"
)

// Variance directions.
const (
	VarianceShortage = "shortage"
	VarianceSurplus  = "surplus"
)

// Variance item states.
const (
	VarianceFirstMismatch       = "first_mismatch"
	VarianceBlindPending        = "blind_pending"
	VarianceBlindMatched        = "blind_matched"
	VariancePendingAdjudication = "pending_adjudication"
	VarianceAdjusted            = "adjusted"
	VarianceCanceled            = "canceled"
	VarianceMatched             = "matched"
)

// Adjustment directions are opposite to the variance direction.
const (
	AdjustmentDecrease = "decrease"
	AdjustmentIncrease = "increase"
)

// Stock movement directions.
const (
	MovementIn  = "in"
	MovementOut = "out"
)

// CycleCountConfig carries the hard limits of the module.
type CycleCountConfig struct {
	MaxOpenTasks int
}

// CountTaskSpec is the creation payload of one cycle count task.
type CountTaskSpec struct {
	LocationID string
	BatchID    string
}

// CycleCountTask is one count task over a location and batch.
type CycleCountTask struct {
	ID         string
	LocationID string
	BatchID    string
	State      string
	BookQty    int64
	CountedQty int64
	Variance   int64
	VarianceID string
	Frozen     bool
	CreatedAt  time.Time
	StartedAt  time.Time
	ClosedAt   time.Time
}

// CountRecord is one registered physical count.
type CountRecord struct {
	TaskID     string
	Operator   string
	Source     string
	CountedQty int64
	RecordedAt time.Time
}

// VarianceItem is one versioned count difference.
type VarianceItem struct {
	ID              string
	TaskID          string
	LocationID      string
	BatchID         string
	Version         int
	BookQty         int64
	FirstCountedQty int64
	Source          string
	Variance        int64
	Direction       string
	State           string
	FirstCountAt    time.Time
	BlindCountedQty int64
	BlindOperatedBy string
}

// BlindCountView is what the blind counter is allowed to see.
type BlindCountView struct {
	VarianceID      string
	TaskID          string
	LocationID      string
	BatchID         string
	Version         int
	FirstCountedQty int64
	Variance        int64
}

// BlindResult reports one blind count conclusion.
type BlindResult struct {
	TaskID              string
	VarianceID          string
	Agreed              bool
	State               string
	AdjustmentDirection string
}

// AdjustmentEntry is one append-only stock adjustment.
type AdjustmentEntry struct {
	ID         string
	VarianceID string
	LocationID string
	BatchID    string
	Version    int
	Direction  string
	Quantity   int64
	BeforeQty  int64
	AfterQty   int64
	CreatedAt  time.Time
}

// LocationFreeze is the freeze record of one location.
type LocationFreeze struct {
	LocationID string
	Frozen     bool
	TaskID     string
	Reason     string
	Since      time.Time
}

// MovementResult reports one inbound or outbound request.
type MovementResult struct {
	LocationID string
	BatchID    string
	Direction  string
	Quantity   int64
	Accepted   bool
	Reason     string
}

// VarianceLedgerRow is one exported variance ledger row.
type VarianceLedgerRow struct {
	VarianceID   string
	TaskID       string
	LocationID   string
	BatchID      string
	Version      int
	BookQty      int64
	CountedQty   int64
	Variance     int64
	Direction    string
	State        string
	AdjustmentID string
}

// WarehouseCycleCountAdjudicator owns count tasks, variance items, blind
// reviews, location freezes and stock adjustments.
type WarehouseCycleCountAdjudicator struct {
	cfg CycleCountConfig
	now time.Time
	mu  sync.Mutex

	seq                  int64
	stocks               map[string]int64
	tasks                map[string]CycleCountTask
	counts               map[string]CountRecord
	variances            map[string]VarianceItem
	adjustments          []AdjustmentEntry
	adjustmentByVariance map[string]AdjustmentEntry
	freezes              map[string]LocationFreeze
}

// NewWarehouseCycleCountAdjudicator builds an empty module with the given limits.
func NewWarehouseCycleCountAdjudicator(cfg CycleCountConfig) *WarehouseCycleCountAdjudicator {
	return &WarehouseCycleCountAdjudicator{
		cfg:                  cfg,
		stocks:               make(map[string]int64),
		tasks:                make(map[string]CycleCountTask),
		counts:               make(map[string]CountRecord),
		variances:            make(map[string]VarianceItem),
		adjustmentByVariance: make(map[string]AdjustmentEntry),
		freezes:              make(map[string]LocationFreeze),
	}
}

// Config returns the limits the module was built with.
func (a *WarehouseCycleCountAdjudicator) Config() CycleCountConfig {
	return a.cfg
}

// SetNow moves the module clock used for timestamps.
func (a *WarehouseCycleCountAdjudicator) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// SeedStock sets the book quantity of one location and batch.
func (a *WarehouseCycleCountAdjudicator) SeedStock(locationID, batchID string, qty int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if strings.TrimSpace(locationID) == "" {
		return ErrInvalidLocation
	}
	if strings.TrimSpace(batchID) == "" {
		return ErrInvalidBatch
	}
	if qty < 0 {
		return ErrStockNegative
	}

	a.stocks[stockKey(locationID, batchID)] = qty
	return nil
}

// BookQty returns the current book quantity of one location and batch.
func (a *WarehouseCycleCountAdjudicator) BookQty(locationID, batchID string) (int64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	qty, ok := a.stocks[stockKey(locationID, batchID)]
	return qty, ok
}

const stockKeySeparator = "\x00"

func stockKey(locationID, batchID string) string {
	return locationID + stockKeySeparator + batchID
}

func parseStockKey(key string) (string, string, bool) {
	parts := strings.SplitN(key, stockKeySeparator, 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func (a *WarehouseCycleCountAdjudicator) currentTimeLocked() time.Time {
	if a.now.IsZero() {
		return time.Now()
	}
	return a.now
}

func (a *WarehouseCycleCountAdjudicator) nextIDLocked(prefix string) string {
	a.seq++
	return fmt.Sprintf("%s-%d", prefix, a.seq)
}

func validCountSource(source string) bool {
	return source == SourceManual || source == SourceScanner || source == SourceSystem
}

func isOpenTaskState(state string) bool {
	switch state {
	case TaskScheduled,
		TaskCounting,
		TaskVarianceReview,
		TaskBlindCounting,
		TaskPendingAdjudication,
		TaskAdjustable:
		return true
	default:
		return false
	}
}

func validTaskState(state string) bool {
	return isOpenTaskState(state) || state == TaskClosed || state == TaskCanceled
}

func validVarianceState(state string) bool {
	switch state {
	case VarianceFirstMismatch,
		VarianceBlindPending,
		VarianceBlindMatched,
		VariancePendingAdjudication,
		VarianceAdjusted,
		VarianceCanceled,
		VarianceMatched:
		return true
	default:
		return false
	}
}

func oppositeAdjustmentDirection(direction string) (string, error) {
	switch direction {
	case VarianceShortage:
		return AdjustmentDecrease, nil
	case VarianceSurplus:
		return AdjustmentIncrease, nil
	default:
		return "", ErrInvalidAdjustment
	}
}

func adjustmentQuantity(variance int64) int64 {
	return -variance
}

// CreateCountTask schedules one count task and snapshots its book quantity.
func (a *WarehouseCycleCountAdjudicator) CreateCountTask(spec CountTaskSpec) (CycleCountTask, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if strings.TrimSpace(spec.LocationID) == "" {
		return CycleCountTask{}, ErrInvalidLocation
	}
	if strings.TrimSpace(spec.BatchID) == "" {
		return CycleCountTask{}, ErrInvalidBatch
	}

	openTasks := 0
	for _, task := range a.tasks {
		if !isOpenTaskState(task.State) {
			continue
		}
		openTasks++
		if task.LocationID == spec.LocationID {
			return CycleCountTask{}, ErrLocationBusy
		}
	}

	if a.cfg.MaxOpenTasks > 0 && openTasks >= a.cfg.MaxOpenTasks {
		return CycleCountTask{}, ErrTaskLimit
	}

	now := a.currentTimeLocked()
	task := CycleCountTask{
		ID:         a.nextIDLocked("task"),
		LocationID: spec.LocationID,
		BatchID:    spec.BatchID,
		State:      TaskScheduled,
		BookQty:    a.stocks[stockKey(spec.LocationID, spec.BatchID)],
		CreatedAt:  now,
	}
	a.tasks[task.ID] = task
	return task, nil
}

// StartCount moves a scheduled task into counting and freezes its location.
func (a *WarehouseCycleCountAdjudicator) StartCount(taskID string) (CycleCountTask, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	task, ok := a.tasks[taskID]
	if !ok {
		return CycleCountTask{}, ErrTaskNotFound
	}
	if task.State != TaskScheduled {
		return CycleCountTask{}, ErrTaskState
	}

	now := a.currentTimeLocked()
	task.State = TaskCounting
	task.Frozen = true
	task.StartedAt = now
	a.tasks[task.ID] = task

	a.freezes[task.LocationID] = LocationFreeze{
		LocationID: task.LocationID,
		Frozen:     true,
		TaskID:     task.ID,
		Reason: fmt.Sprintf(
			"location %s is frozen for cycle count task %s (%s/%s)",
			task.LocationID, task.ID, task.LocationID, task.BatchID,
		),
		Since: now,
	}
	return task, nil
}

// RegisterCount records the first physical count with its source and operator.
func (a *WarehouseCycleCountAdjudicator) RegisterCount(taskID, operator, source string, countedQty int64) (CountRecord, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	task, ok := a.tasks[taskID]
	if !ok {
		return CountRecord{}, ErrTaskNotFound
	}
	if strings.TrimSpace(operator) == "" {
		return CountRecord{}, ErrInvalidOperator
	}
	if !validCountSource(source) {
		return CountRecord{}, ErrInvalidSource
	}
	if countedQty < 0 {
		return CountRecord{}, ErrInvalidCount
	}
	if _, exists := a.counts[taskID]; exists {
		return CountRecord{}, ErrCountExists
	}
	if task.State != TaskCounting {
		return CountRecord{}, ErrTaskState
	}

	record := CountRecord{
		TaskID:     taskID,
		Operator:   operator,
		Source:     source,
		CountedQty: countedQty,
		RecordedAt: a.currentTimeLocked(),
	}
	a.counts[taskID] = record

	task.CountedQty = countedQty
	a.tasks[taskID] = task
	return record, nil
}

// EndCount compares book and first count and creates the versioned variance item.
func (a *WarehouseCycleCountAdjudicator) EndCount(taskID string) (VarianceItem, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	task, ok := a.tasks[taskID]
	if !ok {
		return VarianceItem{}, ErrTaskNotFound
	}
	if task.State != TaskCounting {
		return VarianceItem{}, ErrTaskState
	}

	record, ok := a.counts[taskID]
	if !ok {
		return VarianceItem{}, ErrCountMissing
	}

	variance := task.BookQty - record.CountedQty
	now := a.currentTimeLocked()
	task.CountedQty = record.CountedQty
	task.Variance = variance

	if variance == 0 {
		task.State = TaskClosed
		task.Frozen = false
		task.ClosedAt = now
		a.tasks[taskID] = task
		delete(a.freezes, task.LocationID)

		return VarianceItem{
			TaskID:          task.ID,
			LocationID:      task.LocationID,
			BatchID:         task.BatchID,
			BookQty:         task.BookQty,
			FirstCountedQty: record.CountedQty,
			Source:          record.Source,
			Variance:        0,
			State:           VarianceMatched,
			FirstCountAt:    record.RecordedAt,
		}, nil
	}

	direction := VarianceShortage
	if variance < 0 {
		direction = VarianceSurplus
	}

	item := VarianceItem{
		ID:              a.nextIDLocked("variance"),
		TaskID:          task.ID,
		LocationID:      task.LocationID,
		BatchID:         task.BatchID,
		Version:         1,
		BookQty:         task.BookQty,
		FirstCountedQty: record.CountedQty,
		Source:          record.Source,
		Variance:        variance,
		Direction:       direction,
		State:           VarianceFirstMismatch,
		FirstCountAt:    record.RecordedAt,
	}
	a.variances[item.ID] = item

	task.State = TaskVarianceReview
	task.Frozen = true
	task.VarianceID = item.ID
	a.tasks[taskID] = task
	return item, nil
}

// StartBlindCount opens a blind review that hides the first count quantity.
func (a *WarehouseCycleCountAdjudicator) StartBlindCount(taskID string) (BlindCountView, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	task, ok := a.tasks[taskID]
	if !ok {
		return BlindCountView{}, ErrTaskNotFound
	}
	if task.State != TaskVarianceReview {
		return BlindCountView{}, ErrTaskState
	}

	item, ok := a.variances[task.VarianceID]
	if !ok {
		return BlindCountView{}, ErrVarianceState
	}
	if item.State != VarianceFirstMismatch {
		return BlindCountView{}, ErrTaskState
	}

	item.State = VarianceBlindPending
	a.variances[item.ID] = item

	task.State = TaskBlindCounting
	a.tasks[task.ID] = task

	return BlindCountView{
		VarianceID: item.ID,
		TaskID:     task.ID,
		LocationID: task.LocationID,
		BatchID:    task.BatchID,
		Version:    item.Version,
	}, nil
}

// SubmitBlindCount records the single blind review conclusion.
func (a *WarehouseCycleCountAdjudicator) SubmitBlindCount(taskID, operator string, countedQty int64) (BlindResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	task, ok := a.tasks[taskID]
	if !ok {
		return BlindResult{}, ErrTaskNotFound
	}
	if strings.TrimSpace(operator) == "" {
		return BlindResult{}, ErrInvalidOperator
	}
	if countedQty < 0 {
		return BlindResult{}, ErrInvalidCount
	}

	item, ok := a.variances[task.VarianceID]
	if !ok {
		return BlindResult{}, ErrVarianceState
	}

	switch item.State {
	case VarianceBlindMatched, VariancePendingAdjudication, VarianceAdjusted:
		return BlindResult{}, ErrBlindDecided
	}
	if task.State != TaskBlindCounting || item.State != VarianceBlindPending {
		return BlindResult{}, ErrTaskState
	}

	item.BlindCountedQty = countedQty
	item.BlindOperatedBy = operator

	result := BlindResult{
		TaskID:     task.ID,
		VarianceID: item.ID,
	}

	if countedQty == item.FirstCountedQty {
		direction, err := oppositeAdjustmentDirection(item.Direction)
		if err != nil {
			return BlindResult{}, err
		}

		item.State = VarianceBlindMatched
		task.State = TaskAdjustable
		result.Agreed = true
		result.State = VarianceBlindMatched
		result.AdjustmentDirection = direction
	} else {
		item.State = VariancePendingAdjudication
		task.State = TaskPendingAdjudication
		result.Agreed = false
		result.State = VariancePendingAdjudication
	}

	a.variances[item.ID] = item
	a.tasks[task.ID] = task
	return result, nil
}

// GenerateAdjustment appends the one adjustment entry of a matched variance.
func (a *WarehouseCycleCountAdjudicator) GenerateAdjustment(taskID string) (AdjustmentEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	task, ok := a.tasks[taskID]
	if !ok {
		return AdjustmentEntry{}, ErrTaskNotFound
	}
	if task.VarianceID == "" {
		return AdjustmentEntry{}, ErrAdjustmentState
	}

	item, ok := a.variances[task.VarianceID]
	if !ok {
		return AdjustmentEntry{}, ErrVarianceState
	}
	if entry, exists := a.adjustmentByVariance[item.ID]; exists {
		return entry, nil
	}
	if item.State != VarianceBlindMatched || task.State != TaskAdjustable {
		return AdjustmentEntry{}, ErrAdjustmentState
	}

	direction, err := oppositeAdjustmentDirection(item.Direction)
	if err != nil {
		return AdjustmentEntry{}, err
	}
	quantity := adjustmentQuantity(item.Variance)
	key := stockKey(item.LocationID, item.BatchID)
	beforeQty := a.stocks[key]
	afterQty := beforeQty + quantity
	if afterQty < 0 {
		return AdjustmentEntry{}, ErrStockNegative
	}
	if quantity > 0 && beforeQty > afterQty {
		return AdjustmentEntry{}, ErrInvalidAdjustment
	}

	now := a.currentTimeLocked()
	entry := AdjustmentEntry{
		ID:         a.nextIDLocked("adjustment"),
		VarianceID: item.ID,
		LocationID: item.LocationID,
		BatchID:    item.BatchID,
		Version:    item.Version,
		Direction:  direction,
		Quantity:   quantity,
		BeforeQty:  beforeQty,
		AfterQty:   afterQty,
		CreatedAt:  now,
	}

	a.stocks[key] = afterQty
	a.adjustments = append(a.adjustments, entry)
	a.adjustmentByVariance[item.ID] = entry

	item.State = VarianceAdjusted
	a.variances[item.ID] = item

	task.State = TaskClosed
	task.Frozen = false
	task.ClosedAt = now
	a.tasks[task.ID] = task
	delete(a.freezes, task.LocationID)

	return entry, nil
}

// CancelTask releases the freeze and keeps the registered counts.
func (a *WarehouseCycleCountAdjudicator) CancelTask(taskID, reason string) (CycleCountTask, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	task, ok := a.tasks[taskID]
	if !ok {
		return CycleCountTask{}, ErrTaskNotFound
	}
	if task.State == TaskClosed || task.State == TaskCanceled {
		return CycleCountTask{}, ErrTaskState
	}

	if freeze, exists := a.freezes[task.LocationID]; exists && freeze.TaskID == task.ID {
		delete(a.freezes, task.LocationID)
	}

	now := a.currentTimeLocked()
	task.State = TaskCanceled
	task.Frozen = false
	task.ClosedAt = now
	a.tasks[task.ID] = task

	if task.VarianceID != "" {
		if item, exists := a.variances[task.VarianceID]; exists && item.State != VarianceAdjusted {
			item.State = VarianceCanceled
			a.variances[item.ID] = item
		}
	}

	return task, nil
}

// FreezeState returns the freeze record of one location.
func (a *WarehouseCycleCountAdjudicator) FreezeState(locationID string) (LocationFreeze, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	freeze, ok := a.freezes[locationID]
	return freeze, ok
}

// RequestMovement accepts or rejects one inbound or outbound request.
func (a *WarehouseCycleCountAdjudicator) RequestMovement(locationID, batchID, direction string, qty int64) (MovementResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	result := MovementResult{
		LocationID: locationID,
		BatchID:    batchID,
		Direction:  direction,
		Quantity:   qty,
	}
	if strings.TrimSpace(locationID) == "" {
		result.Reason = "invalid location"
		return result, ErrInvalidLocation
	}
	if strings.TrimSpace(batchID) == "" {
		result.Reason = "invalid batch"
		return result, ErrInvalidBatch
	}

	if freeze, ok := a.freezes[locationID]; ok && freeze.Frozen {
		result.Accepted = false
		result.Reason = freeze.Reason
		return result, ErrLocationFrozen
	}

	if direction != MovementIn && direction != MovementOut {
		result.Reason = "invalid movement direction"
		return result, ErrInvalidMovement
	}
	if qty <= 0 {
		result.Reason = "movement quantity must be positive"
		return result, ErrInvalidMovement
	}

	key := stockKey(locationID, batchID)
	currentQty := a.stocks[key]
	if direction == MovementOut && qty > currentQty {
		result.Reason = fmt.Sprintf("insufficient stock: available %d, requested %d", currentQty, qty)
		return result, ErrStockNegative
	}

	nextQty := currentQty
	if direction == MovementIn {
		if qty > math.MaxInt64-currentQty {
			result.Reason = "movement quantity would overflow stock"
			return result, ErrInvalidMovement
		}
		nextQty += qty
	} else {
		nextQty -= qty
	}

	a.stocks[key] = nextQty
	result.Accepted = true
	result.Reason = "movement accepted"
	return result, nil
}

// ExportLedger returns the variance ledger in variance identifier order.
func (a *WarehouseCycleCountAdjudicator) ExportLedger() []VarianceLedgerRow {
	a.mu.Lock()
	defer a.mu.Unlock()

	rows := make([]VarianceLedgerRow, 0, len(a.variances))
	for _, item := range a.variances {
		row := VarianceLedgerRow{
			VarianceID:   item.ID,
			TaskID:       item.TaskID,
			LocationID:   item.LocationID,
			BatchID:      item.BatchID,
			Version:      item.Version,
			BookQty:      item.BookQty,
			CountedQty:   item.FirstCountedQty,
			Variance:     item.Variance,
			Direction:    item.Direction,
			State:        item.State,
			AdjustmentID: "",
		}
		if entry, exists := a.adjustmentByVariance[item.ID]; exists {
			row.AdjustmentID = entry.ID
		}
		rows = append(rows, row)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return rows[i].VarianceID < rows[j].VarianceID
	})
	return rows
}

const cycleSnapshotFormat = "warehouse-cycle-count-adjudicator"
const cycleSnapshotVersion = 1

type cycleSnapshotStock struct {
	LocationID string `json:"location_id"`
	BatchID    string `json:"batch_id"`
	Quantity   int64  `json:"quantity"`
}

type cycleSnapshot struct {
	Format      string               `json:"format"`
	Version     int                  `json:"version"`
	Seq         int64                `json:"seq"`
	Stocks      []cycleSnapshotStock `json:"stocks"`
	Tasks       []CycleCountTask     `json:"tasks"`
	Counts      []CountRecord        `json:"counts"`
	Variances   []VarianceItem       `json:"variances"`
	Adjustments []AdjustmentEntry    `json:"adjustments"`
	Freezes     []LocationFreeze     `json:"freezes"`
}

// Snapshot exports tasks, counts, variances, freezes and stock.
func (a *WarehouseCycleCountAdjudicator) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snapshot := cycleSnapshot{
		Format:      cycleSnapshotFormat,
		Version:     cycleSnapshotVersion,
		Seq:         a.seq,
		Stocks:      make([]cycleSnapshotStock, 0, len(a.stocks)),
		Tasks:       make([]CycleCountTask, 0, len(a.tasks)),
		Counts:      make([]CountRecord, 0, len(a.counts)),
		Variances:   make([]VarianceItem, 0, len(a.variances)),
		Adjustments: append([]AdjustmentEntry(nil), a.adjustments...),
		Freezes:     make([]LocationFreeze, 0, len(a.freezes)),
	}

	for key, quantity := range a.stocks {
		locationID, batchID, ok := parseStockKey(key)
		if !ok {
			return nil, fmt.Errorf("%w: invalid stock key", ErrBadSnapshot)
		}
		snapshot.Stocks = append(snapshot.Stocks, cycleSnapshotStock{
			LocationID: locationID,
			BatchID:    batchID,
			Quantity:   quantity,
		})
	}
	sort.Slice(snapshot.Stocks, func(i, j int) bool {
		if snapshot.Stocks[i].LocationID != snapshot.Stocks[j].LocationID {
			return snapshot.Stocks[i].LocationID < snapshot.Stocks[j].LocationID
		}
		return snapshot.Stocks[i].BatchID < snapshot.Stocks[j].BatchID
	})

	for _, task := range a.tasks {
		snapshot.Tasks = append(snapshot.Tasks, task)
	}
	sort.Slice(snapshot.Tasks, func(i, j int) bool {
		return snapshot.Tasks[i].ID < snapshot.Tasks[j].ID
	})

	for _, record := range a.counts {
		snapshot.Counts = append(snapshot.Counts, record)
	}
	sort.Slice(snapshot.Counts, func(i, j int) bool {
		return snapshot.Counts[i].TaskID < snapshot.Counts[j].TaskID
	})

	for _, item := range a.variances {
		snapshot.Variances = append(snapshot.Variances, item)
	}
	sort.Slice(snapshot.Variances, func(i, j int) bool {
		return snapshot.Variances[i].ID < snapshot.Variances[j].ID
	})

	for _, freeze := range a.freezes {
		snapshot.Freezes = append(snapshot.Freezes, freeze)
	}
	sort.Slice(snapshot.Freezes, func(i, j int) bool {
		return snapshot.Freezes[i].LocationID < snapshot.Freezes[j].LocationID
	})

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("marshal cycle count snapshot: %w", err)
	}
	return data, nil
}

// Restore loads a snapshot atomically.
func (a *WarehouseCycleCountAdjudicator) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	var snapshot cycleSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: decode snapshot: %v", ErrBadSnapshot, err)
	}
	if snapshot.Format != cycleSnapshotFormat || snapshot.Version != cycleSnapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot format or version", ErrBadSnapshot)
	}

	stocks := make(map[string]int64, len(snapshot.Stocks))
	for _, stock := range snapshot.Stocks {
		if strings.TrimSpace(stock.LocationID) == "" ||
			strings.TrimSpace(stock.BatchID) == "" ||
			stock.Quantity < 0 {
			return fmt.Errorf("%w: invalid stock row", ErrBadSnapshot)
		}
		key := stockKey(stock.LocationID, stock.BatchID)
		if _, exists := stocks[key]; exists {
			return fmt.Errorf("%w: duplicate stock row", ErrBadSnapshot)
		}
		stocks[key] = stock.Quantity
	}

	tasks := make(map[string]CycleCountTask, len(snapshot.Tasks))
	for _, task := range snapshot.Tasks {
		if task.ID == "" ||
			strings.TrimSpace(task.LocationID) == "" ||
			strings.TrimSpace(task.BatchID) == "" ||
			!validTaskState(task.State) {
			return fmt.Errorf("%w: invalid task row", ErrBadSnapshot)
		}
		if _, exists := tasks[task.ID]; exists {
			return fmt.Errorf("%w: duplicate task row", ErrBadSnapshot)
		}
		tasks[task.ID] = task
	}

	counts := make(map[string]CountRecord, len(snapshot.Counts))
	for _, record := range snapshot.Counts {
		if record.TaskID == "" ||
			strings.TrimSpace(record.Operator) == "" ||
			!validCountSource(record.Source) ||
			record.CountedQty < 0 {
			return fmt.Errorf("%w: invalid count record", ErrBadSnapshot)
		}
		if _, exists := tasks[record.TaskID]; !exists {
			return fmt.Errorf("%w: count record references missing task", ErrBadSnapshot)
		}
		if _, exists := counts[record.TaskID]; exists {
			return fmt.Errorf("%w: duplicate count record", ErrBadSnapshot)
		}
		counts[record.TaskID] = record
	}

	variances := make(map[string]VarianceItem, len(snapshot.Variances))
	for _, item := range snapshot.Variances {
		if item.ID == "" ||
			item.TaskID == "" ||
			strings.TrimSpace(item.LocationID) == "" ||
			strings.TrimSpace(item.BatchID) == "" ||
			item.Version <= 0 ||
			!validVarianceState(item.State) {
			return fmt.Errorf("%w: invalid variance row", ErrBadSnapshot)
		}
		task, exists := tasks[item.TaskID]
		if !exists || task.LocationID != item.LocationID || task.BatchID != item.BatchID {
			return fmt.Errorf("%w: variance references missing or mismatched task", ErrBadSnapshot)
		}
		if item.Variance != item.BookQty-item.FirstCountedQty {
			return fmt.Errorf("%w: variance arithmetic mismatch", ErrBadSnapshot)
		}
		switch item.Direction {
		case VarianceShortage:
			if item.Variance <= 0 {
				return fmt.Errorf("%w: shortage direction does not match variance", ErrBadSnapshot)
			}
		case VarianceSurplus:
			if item.Variance >= 0 {
				return fmt.Errorf("%w: surplus direction does not match variance", ErrBadSnapshot)
			}
		case "":
			if item.Variance != 0 {
				return fmt.Errorf("%w: missing variance direction", ErrBadSnapshot)
			}
		default:
			return fmt.Errorf("%w: invalid variance direction", ErrBadSnapshot)
		}
		if _, exists := variances[item.ID]; exists {
			return fmt.Errorf("%w: duplicate variance row", ErrBadSnapshot)
		}
		variances[item.ID] = item
	}

	adjustments := make(map[string]AdjustmentEntry, len(snapshot.Adjustments))
	adjustmentIDs := make(map[string]struct{}, len(snapshot.Adjustments))
	for _, entry := range snapshot.Adjustments {
		if entry.ID == "" || entry.VarianceID == "" || entry.Version <= 0 || entry.AfterQty < 0 {
			return fmt.Errorf("%w: invalid adjustment row", ErrBadSnapshot)
		}
		if _, exists := adjustmentIDs[entry.ID]; exists {
			return fmt.Errorf("%w: duplicate adjustment id", ErrBadSnapshot)
		}
		item, exists := variances[entry.VarianceID]
		if !exists {
			return fmt.Errorf("%w: adjustment references missing variance", ErrBadSnapshot)
		}
		expectedDirection, err := oppositeAdjustmentDirection(item.Direction)
		if err != nil {
			return fmt.Errorf("%w: adjustment has invalid variance direction", ErrBadSnapshot)
		}
		if entry.Version != item.Version ||
			entry.LocationID != item.LocationID ||
			entry.BatchID != item.BatchID ||
			entry.Direction != expectedDirection ||
			entry.Quantity != -item.Variance ||
			entry.AfterQty != entry.BeforeQty+entry.Quantity {
			return fmt.Errorf("%w: adjustment does not match variance", ErrBadSnapshot)
		}
		if _, exists := adjustments[entry.VarianceID]; exists {
			return fmt.Errorf("%w: duplicate adjustment for variance", ErrBadSnapshot)
		}
		adjustments[entry.VarianceID] = entry
		adjustmentIDs[entry.ID] = struct{}{}
	}

	freezes := make(map[string]LocationFreeze, len(snapshot.Freezes))
	for _, freeze := range snapshot.Freezes {
		if strings.TrimSpace(freeze.LocationID) == "" {
			return fmt.Errorf("%w: invalid freeze row", ErrBadSnapshot)
		}
		if _, exists := freezes[freeze.LocationID]; exists {
			return fmt.Errorf("%w: duplicate freeze row", ErrBadSnapshot)
		}
		if freeze.Frozen {
			task, exists := tasks[freeze.TaskID]
			if !exists || task.LocationID != freeze.LocationID {
				return fmt.Errorf("%w: freeze references missing task", ErrBadSnapshot)
			}
		}
		freezes[freeze.LocationID] = freeze
	}

	for _, task := range tasks {
		if task.VarianceID != "" {
			item, exists := variances[task.VarianceID]
			if !exists || item.TaskID != task.ID {
				return fmt.Errorf("%w: task references missing variance", ErrBadSnapshot)
			}
		}

		switch task.State {
		case TaskVarianceReview:
			if variances[task.VarianceID].State != VarianceFirstMismatch {
				return fmt.Errorf("%w: task and variance state mismatch", ErrBadSnapshot)
			}
		case TaskBlindCounting:
			if variances[task.VarianceID].State != VarianceBlindPending {
				return fmt.Errorf("%w: task and variance state mismatch", ErrBadSnapshot)
			}
		case TaskAdjustable:
			if variances[task.VarianceID].State != VarianceBlindMatched {
				return fmt.Errorf("%w: task and variance state mismatch", ErrBadSnapshot)
			}
		case TaskPendingAdjudication:
			if variances[task.VarianceID].State != VariancePendingAdjudication {
				return fmt.Errorf("%w: task and variance state mismatch", ErrBadSnapshot)
			}
		case TaskClosed:
			if task.VarianceID != "" {
				item := variances[task.VarianceID]
				if item.State != VarianceAdjusted {
					return fmt.Errorf("%w: closed variance task is not adjusted", ErrBadSnapshot)
				}
				if _, exists := adjustments[item.ID]; !exists {
					return fmt.Errorf("%w: adjusted variance lacks adjustment", ErrBadSnapshot)
				}
			}
		case TaskCanceled:
			if task.VarianceID != "" && variances[task.VarianceID].State != VarianceCanceled {
				return fmt.Errorf("%w: canceled task and variance state mismatch", ErrBadSnapshot)
			}
		}

		switch task.State {
		case TaskCounting, TaskVarianceReview, TaskBlindCounting, TaskPendingAdjudication, TaskAdjustable:
			freeze, exists := freezes[task.LocationID]
			if !exists || !freeze.Frozen || freeze.TaskID != task.ID {
				return fmt.Errorf("%w: active task lacks matching freeze", ErrBadSnapshot)
			}
		case TaskScheduled, TaskClosed, TaskCanceled:
			if freeze, exists := freezes[task.LocationID]; exists && freeze.Frozen && freeze.TaskID == task.ID {
				return fmt.Errorf("%w: terminal task still has active freeze", ErrBadSnapshot)
			}
		}
	}

	for varianceID, item := range variances {
		_, hasAdjustment := adjustments[varianceID]
		if item.State == VarianceAdjusted && !hasAdjustment {
			return fmt.Errorf("%w: adjusted variance lacks adjustment", ErrBadSnapshot)
		}
		if hasAdjustment && item.State != VarianceAdjusted {
			return fmt.Errorf("%w: adjustment exists for unadjusted variance", ErrBadSnapshot)
		}
	}

	a.stocks = stocks
	a.tasks = tasks
	a.counts = counts
	a.variances = variances
	a.adjustments = append(make([]AdjustmentEntry, 0, len(snapshot.Adjustments)), snapshot.Adjustments...)
	a.adjustmentByVariance = adjustments
	a.freezes = freezes
	a.seq = snapshot.Seq
	return nil
}
