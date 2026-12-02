package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

var (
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

// defaultMaxRevisions is the hard per-task revision budget when the config
// does not specify a positive limit.
const defaultMaxRevisions = 50

const (
	snapshotFormat  = "gsb/batch55-go-app-project-06/effort-snapshot"
	snapshotVersion = 1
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

// taskState is the mutable aggregate root of one task. All fields are guarded
// by ProjectEffortBaseline.mu.
type taskState struct {
	task      EffortTask
	revisions []BaselineRevision
	entries   []ConsumptionEntry
	keyIndex  map[string]int // original consumption EntryKey -> index in entries
}

// ProjectEffortBaseline owns effort baselines and their consumption ledgers.
type ProjectEffortBaseline struct {
	cfg EffortConfig

	mu      sync.Mutex
	tasks   map[string]*taskState
	members map[string]bool // archived member IDs
}

// NewProjectEffortBaseline builds an empty effort ledger.
func NewProjectEffortBaseline(cfg EffortConfig) *ProjectEffortBaseline {
	return &ProjectEffortBaseline{
		cfg:     cfg,
		tasks:   make(map[string]*taskState),
		members: make(map[string]bool),
	}
}

func (p *ProjectEffortBaseline) revisionBudget() int {
	if p.cfg.MaxRevisions > 0 {
		return p.cfg.MaxRevisions
	}
	return defaultMaxRevisions
}

func revisionID(taskID string, number int) string {
	return fmt.Sprintf("%s#revision-%d", taskID, number)
}

func entryID(taskID string, sequence int) string {
	return fmt.Sprintf("%s#entry-%d", taskID, sequence)
}

// effectiveConsumedLocked sums every ledger line. Original consumption lines
// carry positive hours; reversal lines are independent negative entries, so
// the sum is the total effective consumed effort. Caller holds p.mu.
func effectiveConsumedLocked(rec *taskState) int {
	total := 0
	for i := range rec.entries {
		total += rec.entries[i].Hours
	}
	return total
}

// currentRevisionLocked returns the single approved revision of the chain, or
// nil when no baseline has ever been approved. Caller holds p.mu.
func currentRevisionLocked(rec *taskState) *BaselineRevision {
	for i := len(rec.revisions) - 1; i >= 0; i-- {
		if rec.revisions[i].State == BaselineApproved {
			return &rec.revisions[i]
		}
	}
	return nil
}

// remainingLocked derives the remaining effort from the latest approved
// baseline minus all effective consumption. It is computed on every read and
// never stored, so approval, reversal and rebase all take effect immediately
// through the same formula. Caller holds p.mu.
func remainingLocked(rec *taskState) int {
	current := currentRevisionLocked(rec)
	if current == nil {
		return 0
	}
	return current.Hours - effectiveConsumedLocked(rec)
}

// applyApprovalLocked makes revision idx the current baseline and marks the
// previously approved revision as superseded by the new revision number.
// Caller holds p.mu.
func applyApprovalLocked(rec *taskState, idx int) {
	number := rec.revisions[idx].Number
	for i := range rec.revisions {
		switch {
		case i == idx:
			rec.revisions[i].State = BaselineApproved
			rec.revisions[i].SupersededBy = 0
		case rec.revisions[i].State == BaselineApproved:
			rec.revisions[i].State = BaselineSuperseded
			rec.revisions[i].SupersededBy = number
		}
	}
	rec.task.CurrentRevision = number
}

// CreateTask registers an open task with no baseline yet.
func (p *ProjectEffortBaseline) CreateTask(taskID, title string) (EffortTask, error) {
	if taskID == "" || title == "" {
		return EffortTask{}, ErrInvalidInput
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.tasks[taskID]; exists {
		return EffortTask{}, ErrTaskExists
	}
	rec := &taskState{
		task: EffortTask{
			ID:    taskID,
			Title: title,
			State: TaskOpen,
		},
		keyIndex: make(map[string]int),
	}
	p.tasks[taskID] = rec
	return rec.task, nil
}

// SubmitBaseline appends a draft revision to the task baseline chain.
func (p *ProjectEffortBaseline) SubmitBaseline(taskID string, hours int) (BaselineRevision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return BaselineRevision{}, ErrTaskNotFound
	}
	if rec.task.State == TaskClosed {
		return BaselineRevision{}, ErrTaskClosed
	}
	if len(rec.revisions) >= p.revisionBudget() {
		return BaselineRevision{}, ErrRevisionLimit
	}
	number := len(rec.revisions) + 1
	rev := BaselineRevision{
		ID:     revisionID(taskID, number),
		TaskID: taskID,
		Number: number,
		Hours:  hours,
		State:  BaselineDraft,
	}
	rec.revisions = append(rec.revisions, rev)
	return rev, nil
}

// ApproveBaseline makes one draft revision the current baseline.
func (p *ProjectEffortBaseline) ApproveBaseline(taskID, revisionID string) (BaselineRevision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return BaselineRevision{}, ErrTaskNotFound
	}
	if rec.task.State == TaskClosed {
		return BaselineRevision{}, ErrTaskClosed
	}
	idx := -1
	for i := range rec.revisions {
		if rec.revisions[i].ID == revisionID {
			idx = i
			break
		}
	}
	if idx < 0 || rec.revisions[idx].State != BaselineDraft {
		return BaselineRevision{}, ErrBaselineState
	}
	applyApprovalLocked(rec, idx)
	if rec.task.State == TaskOpen {
		rec.task.State = TaskConsuming
	}
	return rec.revisions[idx], nil
}

// RecordConsumption appends a consumption entry keyed by entryKey. The key is
// idempotent per task: a repeated key returns the original entry and never
// deducts twice.
func (p *ProjectEffortBaseline) RecordConsumption(taskID, entryKey, memberID string, hours int) (ConsumptionEntry, error) {
	if entryKey == "" || memberID == "" || hours <= 0 {
		return ConsumptionEntry{}, ErrInvalidInput
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return ConsumptionEntry{}, ErrTaskNotFound
	}
	if rec.task.State == TaskClosed {
		return ConsumptionEntry{}, ErrTaskClosed
	}
	if p.members[memberID] {
		return ConsumptionEntry{}, ErrMemberArchived
	}
	if idx, exists := rec.keyIndex[entryKey]; exists {
		return rec.entries[idx], nil
	}
	entry := ConsumptionEntry{
		ID:       entryID(taskID, len(rec.entries)+1),
		TaskID:   taskID,
		EntryKey: entryKey,
		MemberID: memberID,
		Hours:    hours,
	}
	rec.entries = append(rec.entries, entry)
	rec.keyIndex[entryKey] = len(rec.entries) - 1
	return entry, nil
}

// ReverseConsumption appends an independent negative entry that offsets the
// original consumption line. The original line is never modified, and the
// cumulative reversals against one entry cannot exceed its hours.
func (p *ProjectEffortBaseline) ReverseConsumption(taskID, entryKey string, hours int) (ConsumptionEntry, error) {
	if entryKey == "" || hours <= 0 {
		return ConsumptionEntry{}, ErrInvalidInput
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return ConsumptionEntry{}, ErrTaskNotFound
	}
	if rec.task.State == TaskClosed {
		return ConsumptionEntry{}, ErrTaskClosed
	}
	originalIdx, exists := rec.keyIndex[entryKey]
	if !exists {
		return ConsumptionEntry{}, ErrInvalidInput
	}
	original := rec.entries[originalIdx]
	reversedHours := 0
	for i := range rec.entries {
		if rec.entries[i].ReversalOf == original.ID {
			reversedHours += -rec.entries[i].Hours
		}
	}
	if reversedHours+hours > original.Hours {
		return ConsumptionEntry{}, ErrReversalExceedsEntry
	}
	reversal := ConsumptionEntry{
		ID:         entryID(taskID, len(rec.entries)+1),
		TaskID:     taskID,
		EntryKey:   entryKey,
		Hours:      -hours,
		ReversalOf: original.ID,
	}
	rec.entries = append(rec.entries, reversal)
	return reversal, nil
}

// Rebase appends a new revision and approves it immediately. The new baseline
// must not be lower than the total effective consumption, so over-consumption
// can never be hidden by raising the remaining figure.
func (p *ProjectEffortBaseline) Rebase(taskID string, hours int) (BaselineRevision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return BaselineRevision{}, ErrTaskNotFound
	}
	if rec.task.State == TaskClosed {
		return BaselineRevision{}, ErrTaskClosed
	}
	consumed := effectiveConsumedLocked(rec)
	if hours < consumed {
		return BaselineRevision{}, ErrRebaseBelowConsumed
	}
	if len(rec.revisions) >= p.revisionBudget() {
		return BaselineRevision{}, ErrRevisionLimit
	}
	number := len(rec.revisions) + 1
	rev := BaselineRevision{
		ID:     revisionID(taskID, number),
		TaskID: taskID,
		Number: number,
		Hours:  hours,
		State:  BaselineApproved,
	}
	rec.revisions = append(rec.revisions, rev)
	applyApprovalLocked(rec, len(rec.revisions)-1)
	rec.task.State = TaskRebaselined
	return rec.revisions[len(rec.revisions)-1], nil
}

// CloseTask closes a task as complete (remaining must be zero) or as canceled
// (a non-empty reason is required). A failed check leaves the task untouched.
func (p *ProjectEffortBaseline) CloseTask(taskID, mode, reason string) (EffortTask, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return EffortTask{}, ErrTaskNotFound
	}
	if rec.task.State == TaskClosed {
		return EffortTask{}, ErrTaskClosed
	}
	switch mode {
	case CloseModeComplete:
		if remainingLocked(rec) != 0 {
			return EffortTask{}, ErrRemainingNotZero
		}
	case CloseModeCancel:
		if reason == "" {
			return EffortTask{}, ErrCloseReasonRequired
		}
	default:
		return EffortTask{}, ErrInvalidInput
	}
	rec.task.State = TaskClosed
	rec.task.CloseMode = mode
	rec.task.CloseReason = reason
	return rec.task, nil
}

// ReopenTask reopens a closed task while keeping its revision chain and
// consumption ledger. No empty revision is added and the remaining figure is
// derived again from the latest approved baseline.
func (p *ProjectEffortBaseline) ReopenTask(taskID string) (EffortTask, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return EffortTask{}, ErrTaskNotFound
	}
	if rec.task.State != TaskClosed {
		return EffortTask{}, ErrBaselineState
	}
	if currentRevisionLocked(rec) != nil {
		rec.task.State = TaskConsuming
	} else {
		rec.task.State = TaskOpen
	}
	return rec.task, nil
}

// Remaining returns the derived remaining effort of a task.
func (p *ProjectEffortBaseline) Remaining(taskID string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return 0, ErrTaskNotFound
	}
	return remainingLocked(rec), nil
}

// BaselineHistory lists the baseline revisions of a task in revision order.
func (p *ProjectEffortBaseline) BaselineHistory(taskID string) []BaselineRevision {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return nil
	}
	history := make([]BaselineRevision, len(rec.revisions))
	copy(history, rec.revisions)
	return history
}

// Consumptions lists the consumption ledger of a task in append order.
func (p *ProjectEffortBaseline) Consumptions(taskID string) []ConsumptionEntry {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return nil
	}
	entries := make([]ConsumptionEntry, len(rec.entries))
	copy(entries, rec.entries)
	return entries
}

// TaskOf returns a copy of one task.
func (p *ProjectEffortBaseline) TaskOf(taskID string) (EffortTask, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec, ok := p.tasks[taskID]
	if !ok {
		return EffortTask{}, false
	}
	return rec.task, true
}

// SetMemberArchived marks a team member as archived for consumption checks.
// Existing entries are never affected.
func (p *ProjectEffortBaseline) SetMemberArchived(memberID string, archived bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if archived {
		p.members[memberID] = true
	} else {
		delete(p.members, memberID)
	}
	return nil
}

// snapshotDocument is the on-disk/on-wire payload of the whole ledger.
type snapshotDocument struct {
	Format          string         `json:"format"`
	Version         int            `json:"version"`
	ArchivedMembers []string       `json:"archived_members"`
	Tasks           []snapshotTask `json:"tasks"`
}

type snapshotTask struct {
	Task      EffortTask         `json:"task"`
	Revisions []BaselineRevision `json:"revisions"`
	Entries   []ConsumptionEntry `json:"entries"`
	KeyIndex  map[string]int     `json:"key_index,omitempty"`
}

// Snapshot serialises the effort ledger for recovery.
func (p *ProjectEffortBaseline) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	members := make([]string, 0, len(p.members))
	for memberID := range p.members {
		members = append(members, memberID)
	}
	sort.Strings(members)

	taskIDs := make([]string, 0, len(p.tasks))
	for taskID := range p.tasks {
		taskIDs = append(taskIDs, taskID)
	}
	sort.Strings(taskIDs)

	doc := snapshotDocument{
		Format:          snapshotFormat,
		Version:         snapshotVersion,
		ArchivedMembers: members,
		Tasks:           make([]snapshotTask, 0, len(taskIDs)),
	}
	for _, taskID := range taskIDs {
		rec := p.tasks[taskID]
		stored := snapshotTask{
			Task:      rec.task,
			Revisions: append([]BaselineRevision(nil), rec.revisions...),
			Entries:   append([]ConsumptionEntry(nil), rec.entries...),
			KeyIndex:  make(map[string]int, len(rec.keyIndex)),
		}
		for key, idx := range rec.keyIndex {
			stored.KeyIndex[key] = idx
		}
		doc.Tasks = append(doc.Tasks, stored)
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal effort snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the effort ledger with a snapshot payload. A malformed
// payload returns ErrBadSnapshot and leaves the current ledger untouched.
func (p *ProjectEffortBaseline) Restore(data []byte) error {
	doc, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	tasks := make(map[string]*taskState, len(doc.Tasks))
	for _, stored := range doc.Tasks {
		rec := &taskState{
			task:      stored.Task,
			revisions: stored.Revisions,
			entries:   stored.Entries,
			keyIndex:  make(map[string]int),
		}
		for key, idx := range stored.KeyIndex {
			if idx >= 0 && idx < len(rec.entries) {
				rec.keyIndex[key] = idx
			}
		}
		// Rebuild the key index from original consumption lines so the
		// idempotency map is always consistent with the ledger itself.
		for i := range rec.entries {
			entry := rec.entries[i]
			if entry.ReversalOf == "" && entry.EntryKey != "" {
				rec.keyIndex[entry.EntryKey] = i
			}
		}
		tasks[rec.task.ID] = rec
	}

	members := make(map[string]bool, len(doc.ArchivedMembers))
	for _, memberID := range doc.ArchivedMembers {
		members[memberID] = true
	}

	p.tasks = tasks
	p.members = members
	return nil
}

func decodeSnapshot(data []byte) (*snapshotDocument, error) {
	var doc snapshotDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, ErrBadSnapshot
	}
	if doc.Format != snapshotFormat || doc.Version != snapshotVersion {
		return nil, ErrBadSnapshot
	}

	taskIDs := make(map[string]bool, len(doc.Tasks))
	for _, stored := range doc.Tasks {
		task := stored.Task
		if task.ID == "" || task.Title == "" || taskIDs[task.ID] {
			return nil, ErrBadSnapshot
		}
		taskIDs[task.ID] = true
		if !validTaskState(task.State) {
			return nil, ErrBadSnapshot
		}
		if task.CloseMode != "" && task.CloseMode != CloseModeComplete && task.CloseMode != CloseModeCancel {
			return nil, ErrBadSnapshot
		}

		approvedCount := 0
		for i, rev := range stored.Revisions {
			if rev.ID == "" || rev.TaskID != task.ID || rev.Number != i+1 {
				return nil, ErrBadSnapshot
			}
			switch rev.State {
			case BaselineDraft, BaselineApproved, BaselineSuperseded:
			default:
				return nil, ErrBadSnapshot
			}
			if rev.State == BaselineApproved {
				approvedCount++
			}
		}
		if approvedCount > 1 {
			return nil, ErrBadSnapshot
		}

		entryIDs := make(map[string]bool, len(stored.Entries))
		for _, entry := range stored.Entries {
			if entry.ID == "" || entry.TaskID != task.ID || entry.Hours == 0 {
				return nil, ErrBadSnapshot
			}
			if entryIDs[entry.ID] {
				return nil, ErrBadSnapshot
			}
			entryIDs[entry.ID] = true
		}
		for _, entry := range stored.Entries {
			if entry.ReversalOf != "" && !entryIDs[entry.ReversalOf] {
				return nil, ErrBadSnapshot
			}
		}
	}
	return &doc, nil
}

func validTaskState(state string) bool {
	switch state {
	case TaskOpen, TaskConsuming, TaskRebaselined, TaskClosed:
		return true
	default:
		return false
	}
}
