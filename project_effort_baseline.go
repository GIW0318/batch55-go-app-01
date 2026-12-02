package task

import (
	"errors"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInput         = errors.New("invalid input")
	ErrTaskExists           = errors.New("task already exists")
	ErrTaskNotFound         = errors.New("task not found")
	ErrTaskClosed           = errors.New("task is closed")
	ErrBaselineState        = errors.New("baseline revision state conflict")
	ErrRevisionLimit        = errors.New("baseline revision limit reached")
	ErrRebaseBelowConsumed  = errors.New("new baseline is below consumed effort")
	ErrEntryKeyExists       = errors.New("consumption entry key already exists")
	ErrReversalExceedsEntry = errors.New("reversal exceeds the original entry")
	ErrRemainingNotZero     = errors.New("remaining effort is not zero")
	ErrCloseReasonRequired  = errors.New("cancel close requires a reason")
	ErrMemberArchived       = errors.New("member is archived")
	ErrBadSnapshot          = errors.New("malformed effort snapshot")
)

// Baseline revision states.
const (
	BaselineDraft      = "draft"
	BaselineApproved   = "approved"
	BaselineSuperseded = "superseded"
)

// Task states.
const (
	TaskOpen        = "open"
	TaskConsuming   = "consuming"
	TaskRebaselined = "rebaselined"
	TaskClosed      = "closed"
)

// Close modes.
const (
	CloseModeComplete = "complete"
	CloseModeCancel   = "cancel"
)

// EffortConfig carries the hard revision budget of one task.
type EffortConfig struct {
	MaxRevisions int
}

// EffortTask is the project task that owns a baseline chain and consumption
// ledger.
type EffortTask struct {
	ID              string
	Title           string
	State           string
	CloseMode       string
	CloseReason     string
	CurrentRevision int
}

// BaselineRevision is one append-only revision of the effort baseline.
type BaselineRevision struct {
	ID           string
	TaskID       string
	Number       int
	Hours        int
	State        string
	SupersededBy int
}

// ConsumptionEntry is one append-only consumption or reversal line.
type ConsumptionEntry struct {
	ID         string
	TaskID     string
	EntryKey   string
	MemberID   string
	Hours      int
	ReversalOf string
}

// ProjectEffortBaseline owns effort baselines and their consumption ledgers.
type ProjectEffortBaseline struct {
	cfg EffortConfig
}

// NewProjectEffortBaseline builds an empty effort ledger.
func NewProjectEffortBaseline(cfg EffortConfig) *ProjectEffortBaseline {
	return &ProjectEffortBaseline{cfg: cfg}
}

// CreateTask registers an open task with no baseline yet.
func (p *ProjectEffortBaseline) CreateTask(taskID, title string) (EffortTask, error) {
	return EffortTask{}, errNotImplemented
}

// SubmitBaseline appends a draft revision to the task baseline chain.
func (p *ProjectEffortBaseline) SubmitBaseline(taskID string, hours int) (BaselineRevision, error) {
	return BaselineRevision{}, errNotImplemented
}

// ApproveBaseline makes one draft revision the current baseline.
func (p *ProjectEffortBaseline) ApproveBaseline(taskID, revisionID string) (BaselineRevision, error) {
	return BaselineRevision{}, errNotImplemented
}

// RecordConsumption appends a consumption entry keyed by entryKey.
func (p *ProjectEffortBaseline) RecordConsumption(taskID, entryKey, memberID string, hours int) (ConsumptionEntry, error) {
	return ConsumptionEntry{}, errNotImplemented
}

// ReverseConsumption appends an independent negative entry for consumed work.
func (p *ProjectEffortBaseline) ReverseConsumption(taskID, entryKey string, hours int) (ConsumptionEntry, error) {
	return ConsumptionEntry{}, errNotImplemented
}

// Rebase appends and approves a new baseline revision.
func (p *ProjectEffortBaseline) Rebase(taskID string, hours int) (BaselineRevision, error) {
	return BaselineRevision{}, errNotImplemented
}

// CloseTask closes a task as complete or as canceled with a reason.
func (p *ProjectEffortBaseline) CloseTask(taskID, mode, reason string) (EffortTask, error) {
	return EffortTask{}, errNotImplemented
}

// ReopenTask reopens a closed task while keeping its revision chain.
func (p *ProjectEffortBaseline) ReopenTask(taskID string) (EffortTask, error) {
	return EffortTask{}, errNotImplemented
}

// Remaining returns the derived remaining effort of a task.
func (p *ProjectEffortBaseline) Remaining(taskID string) (int, error) {
	return 0, errNotImplemented
}

// BaselineHistory lists the baseline revisions of a task in revision order.
func (p *ProjectEffortBaseline) BaselineHistory(taskID string) []BaselineRevision {
	return nil
}

// Consumptions lists the consumption ledger of a task in append order.
func (p *ProjectEffortBaseline) Consumptions(taskID string) []ConsumptionEntry {
	return nil
}

// TaskOf returns a copy of one task.
func (p *ProjectEffortBaseline) TaskOf(taskID string) (EffortTask, bool) {
	return EffortTask{}, false
}

// SetMemberArchived marks a team member as archived for consumption checks.
func (p *ProjectEffortBaseline) SetMemberArchived(memberID string, archived bool) error {
	return errNotImplemented
}

// Snapshot serialises the effort ledger for recovery.
func (p *ProjectEffortBaseline) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the effort ledger with a snapshot payload.
func (p *ProjectEffortBaseline) Restore(data []byte) error {
	return errNotImplemented
}
