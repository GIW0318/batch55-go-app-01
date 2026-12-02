// Package task contains the customer success task trigger contract.
package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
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

const maxSnoozeDuration = 30 * 24 * time.Hour

const (
	conditionGoneReason = "trigger condition no longer satisfied"
	ruleDisabledReason  = "rule disabled"
)

// taskKey is the unique key of a task: rule, account and period.
type taskKey struct {
	accountID string
	ruleID    string
	period    string
}

// triggerKey identifies the trigger record of one account and rule.
type triggerKey struct {
	accountID string
	ruleID    string
}

// SuccessTaskTrigger owns trigger evaluation, task creation and re-arming.
type SuccessTaskTrigger struct {
	mu        sync.Mutex
	tasksByID map[string]*SuccessTask
	taskByKey map[taskKey]*SuccessTask
	taskOrder []string
	triggers  map[triggerKey]*TriggerRecord
	rules     map[string]bool
	merges    map[string]string
	seq       int64
}

// NewSuccessTaskTrigger creates an empty success task trigger service.
func NewSuccessTaskTrigger() *SuccessTaskTrigger {
	return &SuccessTaskTrigger{
		tasksByID: map[string]*SuccessTask{},
		taskByKey: map[taskKey]*SuccessTask{},
		triggers:  map[triggerKey]*TriggerRecord{},
		rules:     map[string]bool{},
		merges:    map[string]string{},
	}
}

// PeriodFor maps an instant to the task period it belongs to (YYYY-MM).
func (s *SuccessTaskTrigger) PeriodFor(at time.Time) string {
	return at.Format("2006-01")
}

// EvaluateTrigger evaluates one rule for one account at the given time.
func (s *SuccessTaskTrigger) EvaluateTrigger(accountID, ruleID string, conditionMet bool, at time.Time) (*Evaluation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	accountID = s.canonicalAccountLocked(accountID)
	if !s.ruleEnabledLocked(ruleID) {
		return nil, ErrRuleDisabled
	}

	recordKey := triggerKey{accountID: accountID, ruleID: ruleID}
	record := s.triggers[recordKey]
	if record == nil {
		record = &TriggerRecord{AccountID: accountID, RuleID: ruleID, State: TriggerFired}
		s.triggers[recordKey] = record
	}

	if !conditionMet {
		record.LastConditionMet = false
		record.LastObservedAt = at

		var cancelled *SuccessTask
		// A consumed trigger owns the active task cycle. When the condition
		// disappears the cycle moves to pending re-arm and its still-unstarted
		// task is cancelled with a reason.
		if record.State == TriggerConsumed {
			record.State = TriggerPendingRearm
			if task := s.tasksByID[record.TaskID]; task != nil && task.State == TaskPending {
				s.cancelTaskLocked(task, conditionGoneReason, at)
				cancelled = cloneTask(task)
			}
		}
		return &Evaluation{Cancelled: cancelled, Trigger: cloneTriggerRecord(record)}, nil
	}

	record.LastConditionMet = true
	record.LastObservedAt = at

	period := s.PeriodFor(at)
	taskKey := taskKey{accountID: accountID, ruleID: ruleID, period: period}

	if record.State == TriggerFired {
		task := s.taskByKey[taskKey]
		created := false
		if task == nil {
			task = s.createTaskLocked(accountID, ruleID, period, at)
			created = true
		}
		record.State = TriggerConsumed
		record.TaskID = task.ID
		return &Evaluation{Task: cloneTask(task), Created: created, Trigger: cloneTriggerRecord(record)}, nil
	}

	// A consumed or pending-rearm trigger is not armed, so no new task may be
	// produced. A task already stored under the exact unique key is returned so
	// repeated evaluations stay idempotent.
	if task := s.taskByKey[taskKey]; task != nil {
		return &Evaluation{Task: cloneTask(task), Created: false, Trigger: cloneTriggerRecord(record)}, nil
	}
	return &Evaluation{Task: nil, Created: false, Trigger: cloneTriggerRecord(record)}, nil
}

// CreateTask creates or returns the task for account, rule and period.
func (s *SuccessTaskTrigger) CreateTask(accountID, ruleID, period string, at time.Time) (*SuccessTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.ruleEnabledLocked(ruleID) {
		return nil, ErrRuleDisabled
	}

	key := taskKey{accountID: accountID, ruleID: ruleID, period: period}
	if task := s.taskByKey[key]; task != nil {
		return cloneTask(task), nil
	}
	return cloneTask(s.createTaskLocked(accountID, ruleID, period, at)), nil
}

// Snooze delays the reachable time of a task without cancelling it.
func (s *SuccessTaskTrigger) Snooze(taskID string, until time.Time, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := s.tasksByID[taskID]
	if task == nil {
		return ErrUnknownTask
	}
	if !until.After(at) {
		return ErrSnoozeInPast
	}
	if until.Sub(at) > maxSnoozeDuration {
		return ErrSnoozeTooLong
	}
	task.SnoozedUntil = until
	task.UpdatedAt = at
	return nil
}

// Start moves a pending task into progress.
func (s *SuccessTaskTrigger) Start(taskID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := s.tasksByID[taskID]
	if task == nil {
		return ErrUnknownTask
	}
	if task.State != TaskPending {
		return ErrInvalidTransition
	}
	task.State = TaskInProgress
	task.UpdatedAt = time.Now().UTC()
	return nil
}

// Complete completes an in-progress task.
func (s *SuccessTaskTrigger) Complete(taskID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := s.tasksByID[taskID]
	if task == nil {
		return ErrUnknownTask
	}
	if task.State != TaskInProgress {
		return ErrInvalidTransition
	}
	task.State = TaskCompleted
	task.UpdatedAt = at
	return nil
}

// Close explicitly closes an in-progress task and keeps the reason.
func (s *SuccessTaskTrigger) Close(taskID, reason string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := s.tasksByID[taskID]
	if task == nil {
		return ErrUnknownTask
	}
	if task.State != TaskInProgress {
		return ErrInvalidTransition
	}
	task.State = TaskClosed
	task.Reason = reason
	task.UpdatedAt = at
	return nil
}

// Cancel cancels a task that has not started.
func (s *SuccessTaskTrigger) Cancel(taskID, reason string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := s.tasksByID[taskID]
	if task == nil {
		return ErrUnknownTask
	}
	if task.State != TaskPending {
		return ErrInvalidTransition
	}
	s.cancelTaskLocked(task, reason, at)
	return nil
}

// Rearm re-arms a trigger after the condition has been observed unsatisfied.
func (s *SuccessTaskTrigger) Rearm(accountID, ruleID string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	accountID = s.canonicalAccountLocked(accountID)
	record := s.triggers[triggerKey{accountID: accountID, ruleID: ruleID}]
	if record == nil {
		return ErrUnknownTrigger
	}
	if record.LastObservedAt.IsZero() {
		return ErrNoObservation
	}
	if record.LastConditionMet {
		return ErrConditionStillMet
	}
	record.State = TriggerFired
	record.LastObservedAt = at
	return nil
}

// TaskState reports the lifecycle state of one task.
func (s *SuccessTaskTrigger) TaskState(taskID string) (TaskState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := s.tasksByID[taskID]
	if task == nil {
		return "", ErrUnknownTask
	}
	return task.State, nil
}

// TaskByKey returns the task for account, rule and period.
func (s *SuccessTaskTrigger) TaskByKey(accountID, ruleID, period string) (*SuccessTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	task := s.taskByKey[taskKey{accountID: accountID, ruleID: ruleID, period: period}]
	if task == nil {
		return nil, ErrUnknownTask
	}
	return cloneTask(task), nil
}

// TriggerRecord returns the trigger record for account and rule.
func (s *SuccessTaskTrigger) TriggerRecord(accountID, ruleID string) (TriggerRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record := s.triggers[triggerKey{accountID: accountID, ruleID: ruleID}]
	if record == nil {
		return TriggerRecord{}, ErrUnknownTrigger
	}
	return cloneTriggerRecord(record), nil
}

// Tasks returns all stored tasks in creation order.
func (s *SuccessTaskTrigger) Tasks() []SuccessTask {
	s.mu.Lock()
	defer s.mu.Unlock()

	tasks := make([]SuccessTask, 0, len(s.taskOrder))
	for _, id := range s.taskOrder {
		if task := s.tasksByID[id]; task != nil {
			tasks = append(tasks, *task)
		}
	}
	return tasks
}

// SetRuleEnabled enables or disables one trigger rule. Disabling cancels
// pending tasks of the rule while in-progress tasks are left to finish.
func (s *SuccessTaskTrigger) SetRuleEnabled(ruleID string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.rules[ruleID] = enabled
	if !enabled {
		now := time.Now().UTC()
		for _, id := range s.taskOrder {
			task := s.tasksByID[id]
			if task != nil && task.RuleID == ruleID && task.State == TaskPending {
				s.cancelTaskLocked(task, ruleDisabledReason, now)
			}
		}
	}
	return nil
}

// MergeAccounts records an account merge without merging or migrating any
// existing task. Future evaluations for the absorbed account resolve to the
// surviving account so new periods are generated under the merged account.
func (s *SuccessTaskTrigger) MergeAccounts(fromAccountID, toAccountID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if fromAccountID == "" || toAccountID == "" || fromAccountID == toAccountID {
		return ErrUnknownAccountPair
	}
	s.merges[fromAccountID] = toAccountID
	return nil
}

// SnapshotTriggers captures tasks and trigger records.
func (s *SuccessTaskTrigger) SnapshotTriggers() (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tasks := make([]SuccessTask, 0, len(s.taskOrder))
	for _, id := range s.taskOrder {
		if task := s.tasksByID[id]; task != nil {
			tasks = append(tasks, *task)
		}
	}

	records := make([]TriggerRecord, 0, len(s.triggers))
	for _, record := range s.triggers {
		records = append(records, *record)
	}
	sort.Slice(records, func(i, j int) bool {
		if records[i].AccountID != records[j].AccountID {
			return records[i].AccountID < records[j].AccountID
		}
		return records[i].RuleID < records[j].RuleID
	})

	return Snapshot{Tasks: tasks, Triggers: records}, nil
}

// RestoreTriggers replaces the current state with a previously captured snapshot.
func (s *SuccessTaskTrigger) RestoreTriggers(snapshot Snapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	tasksByID := make(map[string]*SuccessTask, len(snapshot.Tasks))
	taskByKey := make(map[taskKey]*SuccessTask, len(snapshot.Tasks))
	taskOrder := make([]string, 0, len(snapshot.Tasks))
	for i := range snapshot.Tasks {
		task := snapshot.Tasks[i]
		taskPtr := &task
		tasksByID[taskPtr.ID] = taskPtr
		taskByKey[taskKey{
			accountID: taskPtr.AccountID,
			ruleID:    taskPtr.RuleID,
			period:    taskPtr.Period,
		}] = taskPtr
		taskOrder = append(taskOrder, taskPtr.ID)
	}

	triggers := make(map[triggerKey]*TriggerRecord, len(snapshot.Triggers))
	for i := range snapshot.Triggers {
		record := snapshot.Triggers[i]
		recordPtr := &record
		triggers[triggerKey{accountID: recordPtr.AccountID, ruleID: recordPtr.RuleID}] = recordPtr
	}

	s.tasksByID = tasksByID
	s.taskByKey = taskByKey
	s.taskOrder = taskOrder
	s.triggers = triggers
	return nil
}

// ruleEnabledLocked reports whether the rule is enabled; unknown rules default
// to enabled.
func (s *SuccessTaskTrigger) ruleEnabledLocked(ruleID string) bool {
	enabled, known := s.rules[ruleID]
	return !known || enabled
}

// canonicalAccountLocked resolves an account through recorded merge aliases,
// following chains and guarding against cycles.
func (s *SuccessTaskTrigger) canonicalAccountLocked(accountID string) string {
	seen := make(map[string]struct{})
	for {
		target, merged := s.merges[accountID]
		if !merged || target == "" {
			return accountID
		}
		if _, cyclic := seen[accountID]; cyclic {
			return accountID
		}
		seen[accountID] = struct{}{}
		accountID = target
	}
}

func (s *SuccessTaskTrigger) nextTaskIDLocked() string {
	for {
		s.seq++
		id := fmt.Sprintf("ST-%06d", s.seq)
		if _, exists := s.tasksByID[id]; !exists {
			return id
		}
	}
}

func (s *SuccessTaskTrigger) createTaskLocked(accountID, ruleID, period string, at time.Time) *SuccessTask {
	task := &SuccessTask{
		ID:        s.nextTaskIDLocked(),
		AccountID: accountID,
		RuleID:    ruleID,
		Period:    period,
		State:     TaskPending,
		CreatedAt: at,
		UpdatedAt: at,
	}
	s.tasksByID[task.ID] = task
	s.taskByKey[taskKey{accountID: accountID, ruleID: ruleID, period: period}] = task
	s.taskOrder = append(s.taskOrder, task.ID)
	return task
}

func (s *SuccessTaskTrigger) cancelTaskLocked(task *SuccessTask, reason string, at time.Time) {
	task.State = TaskCancelled
	task.Reason = reason
	task.UpdatedAt = at
}

func cloneTask(task *SuccessTask) *SuccessTask {
	copied := *task
	return &copied
}

func cloneTriggerRecord(record *TriggerRecord) TriggerRecord {
	return *record
}
