// Package task contains the customer success task trigger contract.
package task

import (
	"errors"
	"time"
)

// TaskState describes the lifecycle of a success task.
type TaskState string

const (
	TaskPending    TaskState = "pending"
	TaskInProgress TaskState = "in_progress"
	TaskCompleted  TaskState = "completed"
	TaskClosed     TaskState = "closed"
	TaskCancelled  TaskState = "cancelled"
)

// TriggerState describes the lifecycle of a trigger record.
type TriggerState string

const (
	TriggerFired        TriggerState = "fired"
	TriggerConsumed     TriggerState = "consumed"
	TriggerPendingRearm TriggerState = "pending_rearm"
)

// SuccessTask is one customer success task created from a trigger.
type SuccessTask struct {
	ID           string
	AccountID    string
	RuleID       string
	Period       string
	State        TaskState
	SnoozedUntil time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Reason       string
}

// TriggerRecord is the per-account per-rule trigger state.
type TriggerRecord struct {
	AccountID        string
	RuleID           string
	State            TriggerState
	LastConditionMet bool
	LastObservedAt   time.Time
	TaskID           string
}

// Evaluation is the result of one trigger evaluation.
type Evaluation struct {
	Task      *SuccessTask
	Created   bool
	Cancelled *SuccessTask
	Trigger   TriggerRecord
}

// Snapshot is the restorable view of tasks and trigger records.
type Snapshot struct {
	Tasks    []SuccessTask
	Triggers []TriggerRecord
}

// Errors returned by the success task trigger module.
var (
	ErrNotImplemented     = errors.New("success task trigger: not implemented")
	ErrUnknownTask        = errors.New("success task trigger: unknown task")
	ErrUnknownTrigger     = errors.New("success task trigger: unknown trigger")
	ErrInvalidTransition  = errors.New("success task trigger: invalid task transition")
	ErrSnoozeTooLong      = errors.New("success task trigger: snooze exceeds thirty days")
	ErrSnoozeInPast       = errors.New("success task trigger: snooze deadline is not in the future")
	ErrConditionStillMet  = errors.New("success task trigger: condition has not become unsatisfied")
	ErrNoObservation      = errors.New("success task trigger: no unsatisfied observation recorded")
	ErrRuleDisabled       = errors.New("success task trigger: rule is disabled")
	ErrUnknownAccountPair = errors.New("success task trigger: unknown account merge pair")
)

// SuccessTaskTrigger owns trigger evaluation, task creation and re-arming.
type SuccessTaskTrigger struct{}

// NewSuccessTaskTrigger creates an empty success task trigger service.
func NewSuccessTaskTrigger() *SuccessTaskTrigger {
	return &SuccessTaskTrigger{}
}

// EvaluateTrigger evaluates one rule for one account at the given time.
func (s *SuccessTaskTrigger) EvaluateTrigger(accountID, ruleID string, conditionMet bool, at time.Time) (*Evaluation, error) {
	return nil, ErrNotImplemented
}

// CreateTask creates or returns the task for account, rule and period.
func (s *SuccessTaskTrigger) CreateTask(accountID, ruleID, period string, at time.Time) (*SuccessTask, error) {
	return nil, ErrNotImplemented
}

// Snooze delays the reachable time of a pending task without cancelling it.
func (s *SuccessTaskTrigger) Snooze(taskID string, until time.Time, at time.Time) error {
	return ErrNotImplemented
}

// Start moves a pending task into progress.
func (s *SuccessTaskTrigger) Start(taskID string) error {
	return ErrNotImplemented
}

// Complete completes an in-progress task.
func (s *SuccessTaskTrigger) Complete(taskID string, at time.Time) error {
	return ErrNotImplemented
}

// Close explicitly closes an in-progress task.
func (s *SuccessTaskTrigger) Close(taskID, reason string, at time.Time) error {
	return ErrNotImplemented
}

// Cancel cancels a task that has not started.
func (s *SuccessTaskTrigger) Cancel(taskID, reason string, at time.Time) error {
	return ErrNotImplemented
}

// Rearm re-arms a trigger after the condition has been observed unsatisfied.
func (s *SuccessTaskTrigger) Rearm(accountID, ruleID string, at time.Time) error {
	return ErrNotImplemented
}

// TaskState reports the lifecycle state of one task.
func (s *SuccessTaskTrigger) TaskState(taskID string) (TaskState, error) {
	return "", ErrNotImplemented
}

// TaskByKey returns the task for account, rule and period.
func (s *SuccessTaskTrigger) TaskByKey(accountID, ruleID, period string) (*SuccessTask, error) {
	return nil, ErrNotImplemented
}

// TriggerRecord returns the trigger record for account and rule.
func (s *SuccessTaskTrigger) TriggerRecord(accountID, ruleID string) (TriggerRecord, error) {
	return TriggerRecord{}, ErrNotImplemented
}

// Tasks returns all stored tasks in creation order.
func (s *SuccessTaskTrigger) Tasks() []SuccessTask {
	return nil
}

// PeriodFor maps an instant to the task period it belongs to.
func (s *SuccessTaskTrigger) PeriodFor(at time.Time) string {
	return ""
}

// SetRuleEnabled enables or disables one trigger rule.
func (s *SuccessTaskTrigger) SetRuleEnabled(ruleID string, enabled bool) error {
	return ErrNotImplemented
}

// MergeAccounts records an account merge without merging existing tasks.
func (s *SuccessTaskTrigger) MergeAccounts(fromAccountID, toAccountID string) error {
	return ErrNotImplemented
}

// SnapshotTriggers captures tasks and trigger records.
func (s *SuccessTaskTrigger) SnapshotTriggers() (Snapshot, error) {
	return Snapshot{}, ErrNotImplemented
}

// RestoreTriggers replaces the current state with a previously captured snapshot.
func (s *SuccessTaskTrigger) RestoreTriggers(snapshot Snapshot) error {
	return ErrNotImplemented
}
