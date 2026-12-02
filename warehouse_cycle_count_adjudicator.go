package task

import (
	"errors"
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
}

// NewWarehouseCycleCountAdjudicator builds an empty module with the given limits.
func NewWarehouseCycleCountAdjudicator(cfg CycleCountConfig) *WarehouseCycleCountAdjudicator {
	return &WarehouseCycleCountAdjudicator{cfg: cfg}
}

// Config returns the limits the module was built with.
func (a *WarehouseCycleCountAdjudicator) Config() CycleCountConfig {
	return a.cfg
}

// SetNow moves the module clock used for timestamps.
func (a *WarehouseCycleCountAdjudicator) SetNow(now time.Time) {
	a.now = now
}

// SeedStock sets the book quantity of one location and batch.
func (a *WarehouseCycleCountAdjudicator) SeedStock(locationID, batchID string, qty int64) error {
	return errNotImplemented
}

// BookQty returns the current book quantity of one location and batch.
func (a *WarehouseCycleCountAdjudicator) BookQty(locationID, batchID string) (int64, bool) {
	return 0, false
}

// CreateCountTask schedules one count task and snapshots its book quantity.
func (a *WarehouseCycleCountAdjudicator) CreateCountTask(spec CountTaskSpec) (CycleCountTask, error) {
	return CycleCountTask{}, errNotImplemented
}

// StartCount moves a scheduled task into counting and freezes its location.
func (a *WarehouseCycleCountAdjudicator) StartCount(taskID string) (CycleCountTask, error) {
	return CycleCountTask{}, errNotImplemented
}

// RegisterCount records the first physical count with its source and operator.
func (a *WarehouseCycleCountAdjudicator) RegisterCount(taskID, operator, source string, countedQty int64) (CountRecord, error) {
	return CountRecord{}, errNotImplemented
}

// EndCount compares book and first count and creates the versioned variance item.
func (a *WarehouseCycleCountAdjudicator) EndCount(taskID string) (VarianceItem, error) {
	return VarianceItem{}, errNotImplemented
}

// StartBlindCount opens a blind review that hides the first count quantity.
func (a *WarehouseCycleCountAdjudicator) StartBlindCount(taskID string) (BlindCountView, error) {
	return BlindCountView{}, errNotImplemented
}

// SubmitBlindCount records the single blind review conclusion.
func (a *WarehouseCycleCountAdjudicator) SubmitBlindCount(taskID, operator string, countedQty int64) (BlindResult, error) {
	return BlindResult{}, errNotImplemented
}

// GenerateAdjustment appends the one adjustment entry of a matched variance.
func (a *WarehouseCycleCountAdjudicator) GenerateAdjustment(taskID string) (AdjustmentEntry, error) {
	return AdjustmentEntry{}, errNotImplemented
}

// CancelTask releases the freeze and keeps the registered counts.
func (a *WarehouseCycleCountAdjudicator) CancelTask(taskID, reason string) (CycleCountTask, error) {
	return CycleCountTask{}, errNotImplemented
}

// FreezeState returns the freeze record of one location.
func (a *WarehouseCycleCountAdjudicator) FreezeState(locationID string) (LocationFreeze, bool) {
	return LocationFreeze{}, false
}

// RequestMovement accepts or rejects one inbound or outbound request.
func (a *WarehouseCycleCountAdjudicator) RequestMovement(locationID, batchID, direction string, qty int64) (MovementResult, error) {
	return MovementResult{}, errNotImplemented
}

// ExportLedger returns the variance ledger in variance identifier order.
func (a *WarehouseCycleCountAdjudicator) ExportLedger() []VarianceLedgerRow {
	return nil
}

// Snapshot exports tasks, counts, variances, freezes and stock.
func (a *WarehouseCycleCountAdjudicator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore loads a snapshot atomically.
func (a *WarehouseCycleCountAdjudicator) Restore(data []byte) error {
	return errNotImplemented
}
