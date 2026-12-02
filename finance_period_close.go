package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotImplemented    = errors.New("not implemented")
	ErrNotFound          = errors.New("not found")
	ErrDuplicatePeriod   = errors.New("duplicate period")
	ErrDuplicateItem     = errors.New("duplicate checklist item")
	ErrInvalidRange      = errors.New("invalid period range")
	ErrInvalidState      = errors.New("invalid state")
	ErrChecklistUnmet    = errors.New("checklist items are not satisfied")
	ErrPeriodClosed      = errors.New("period is closed")
	ErrPostingOutOfRange = errors.New("posting date outside period")
	ErrDuplicatePosting  = errors.New("duplicate posting")
	ErrReopenExists      = errors.New("reopen request already exists")
	ErrNotClosed         = errors.New("period is not closed")
	ErrReasonRequired    = errors.New("reason required")
)

const (
	PeriodOpen      = "open"
	PeriodChecking  = "checking"
	PeriodClosed    = "closed"
	PeriodReopening = "reopening"

	ItemUnmet  = "unmet"
	ItemMet    = "met"
	ItemExempt = "exempt"

	PostingPending  = "pending"
	PostingPosted   = "posted"
	PostingRejected = "rejected"

	ReopenPending  = "pending"
	ReopenApproved = "approved"
)

// Period is an accounting period governed by a close checklist.
type Period struct {
	ID          string
	Start       time.Time
	End         time.Time
	State       string
	ClosedAt    time.Time
	ReopenCount int
}

// ChecklistItem is one gate that must be satisfied or explicitly exempted.
type ChecklistItem struct {
	ID           string
	PeriodID     string
	Label        string
	State        string
	ExemptReason string
	UpdatedAt    time.Time
}

// Posting is one accounting voucher submitted against a period.
type Posting struct {
	ID          string
	PeriodID    string
	AmountCents int64
	Date        time.Time
	State       string
}

// ReopenRequest is the single pending reopen application of a closed period.
type ReopenRequest struct {
	ID          string
	PeriodID    string
	Reason      string
	State       string
	RequestedAt time.Time
	ApprovedAt  time.Time
}

// CloseCheck reports whether a period can be closed and which items block it.
type CloseCheck struct {
	PeriodID string
	Ready    bool
	Blockers []string
}

const auditActor = "finance-period-close"

// AuditEvent is one append-only trace entry linking periods, checklist items,
// postings and reopen applications into a verifiable close chain.
type AuditEvent struct {
	Seq      int64     `json:"seq"`
	At       time.Time `json:"at"`
	Action   string    `json:"action"`
	Actor    string    `json:"actor"`
	PeriodID string    `json:"period_id,omitempty"`
	TargetID string    `json:"target_id,omitempty"`
	Detail   string    `json:"detail,omitempty"`
}

// snapshotPayload is the read-only point-in-time book frozen at close.
type snapshotPayload struct {
	Format           string          `json:"format"`
	Version          int             `json:"version"`
	Period           Period          `json:"period"`
	GeneratedAt      time.Time       `json:"generated_at"`
	CheckStartedAt   *time.Time      `json:"check_started_at,omitempty"`
	Items            []ChecklistItem `json:"items"`
	Postings         []Posting       `json:"postings"`
	TotalAmountCents int64           `json:"total_amount_cents"`
	Audit            []AuditEvent    `json:"audit"`
}

type periodRecord struct {
	Period         Period
	CreatedAt      time.Time
	CheckStartedAt time.Time
	HasCheckStart  bool
	CloseVersion   int
}

// FinancePeriodClose coordinates checklist gates, postings and reopen approval.
// All exported operations are serialized by mu so the close state transition
// and its snapshot complete as one atomic step even under concurrent callers.
type FinancePeriodClose struct {
	mu sync.Mutex

	periods        map[string]*periodRecord
	items          map[string][]*ChecklistItem
	itemIndex      map[string]map[string]*ChecklistItem
	postings       map[string]*Posting
	periodPostings map[string][]string
	requests       map[string]*ReopenRequest
	pendingRequest map[string]string
	requestOrder   []string
	snapshots      map[string][][]byte
	audit          []AuditEvent
	seq            int64
	reopenSeq      int64
}

// NewFinancePeriodClose returns an empty period close ledger.
func NewFinancePeriodClose() *FinancePeriodClose {
	return &FinancePeriodClose{
		periods:        make(map[string]*periodRecord),
		items:          make(map[string][]*ChecklistItem),
		itemIndex:      make(map[string]map[string]*ChecklistItem),
		postings:       make(map[string]*Posting),
		periodPostings: make(map[string][]string),
		requests:       make(map[string]*ReopenRequest),
		pendingRequest: make(map[string]string),
		snapshots:      make(map[string][][]byte),
	}
}

func (f *FinancePeriodClose) recordLocked(at time.Time, action, periodID, targetID, detail string) AuditEvent {
	f.seq++
	event := AuditEvent{
		Seq:      f.seq,
		At:       at,
		Action:   action,
		Actor:    auditActor,
		PeriodID: periodID,
		TargetID: targetID,
		Detail:   detail,
	}
	f.audit = append(f.audit, event)
	return event
}

func (f *FinancePeriodClose) periodLocked(periodID string) (*periodRecord, error) {
	record := f.periods[periodID]
	if record == nil {
		return nil, fmt.Errorf("%w: period %q", ErrNotFound, periodID)
	}
	return record, nil
}

// blockerLabelsLocked returns the labels of every item that is neither met
// nor explicitly exempt, in checklist insertion order. The caller holds mu.
func (f *FinancePeriodClose) blockerLabelsLocked(periodID string) []string {
	blockers := make([]string, 0)
	for _, item := range f.items[periodID] {
		if item.State != ItemMet && item.State != ItemExempt {
			blockers = append(blockers, item.Label)
		}
	}
	return blockers
}

func (f *FinancePeriodClose) assertChecklistMutableLocked(record *periodRecord) error {
	switch record.Period.State {
	case PeriodOpen, PeriodChecking:
		return nil
	case PeriodClosed:
		return fmt.Errorf("%w: checklist is frozen for closed period %q", ErrPeriodClosed, record.Period.ID)
	case PeriodReopening:
		return fmt.Errorf("%w: checklist is frozen while a reopen request is pending for period %q", ErrInvalidState, record.Period.ID)
	default:
		return fmt.Errorf("%w: period %q in state %s", ErrInvalidState, record.Period.ID, record.Period.State)
	}
}

// OpenPeriod opens an accounting period. The range must be strictly ordered
// and the period id unique; the header identity and range are never rewritten.
func (f *FinancePeriodClose) OpenPeriod(id string, start, end time.Time) (Period, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !start.Before(end) {
		return Period{}, fmt.Errorf("%w: period %q requires start earlier than end, got %s..%s",
			ErrInvalidRange, id, start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano))
	}
	if _, exists := f.periods[id]; exists {
		return Period{}, fmt.Errorf("%w: period %q", ErrDuplicatePeriod, id)
	}

	now := time.Now()
	record := &periodRecord{
		Period:    Period{ID: id, Start: start, End: end, State: PeriodOpen},
		CreatedAt: now,
	}
	f.periods[id] = record
	f.items[id] = make([]*ChecklistItem, 0)
	f.itemIndex[id] = make(map[string]*ChecklistItem)
	f.periodPostings[id] = make([]string, 0)
	f.recordLocked(now, "open_period", id, id,
		fmt.Sprintf("start=%s end=%s", start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano)))
	return record.Period, nil
}

// AddChecklistItem appends an unmet gate to an open or checking period. Item
// ids are unique within a period and may be reused across periods.
func (f *FinancePeriodClose) AddChecklistItem(periodID, itemID, label string) (ChecklistItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return ChecklistItem{}, err
	}
	if err := f.assertChecklistMutableLocked(record); err != nil {
		return ChecklistItem{}, err
	}
	if _, duplicated := f.itemIndex[periodID][itemID]; duplicated {
		return ChecklistItem{}, fmt.Errorf("%w: item %q already exists in period %q", ErrDuplicateItem, itemID, periodID)
	}

	item := &ChecklistItem{
		ID:        itemID,
		PeriodID:  periodID,
		Label:     label,
		State:     ItemUnmet,
		UpdatedAt: time.Now(),
	}
	f.items[periodID] = append(f.items[periodID], item)
	f.itemIndex[periodID][itemID] = item
	f.recordLocked(item.UpdatedAt, "add_checklist_item", periodID, itemID, "label="+label)
	return *item, nil
}

// SatisfyItem marks one checklist item satisfied and records the operation time.
func (f *FinancePeriodClose) SatisfyItem(periodID, itemID string, at time.Time) (ChecklistItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return ChecklistItem{}, err
	}
	item := f.itemIndex[periodID][itemID]
	if item == nil {
		return ChecklistItem{}, fmt.Errorf("%w: checklist item %q in period %q", ErrNotFound, itemID, periodID)
	}
	if err := f.assertChecklistMutableLocked(record); err != nil {
		return ChecklistItem{}, err
	}
	if item.State == ItemExempt {
		return ChecklistItem{}, fmt.Errorf("%w: item %q in period %q is exempt and cannot be marked satisfied",
			ErrInvalidState, itemID, periodID)
	}

	item.State = ItemMet
	item.UpdatedAt = at
	f.recordLocked(at, "satisfy_item", periodID, itemID, "state=met")
	return *item, nil
}

// ExemptItem explicitly exempts one checklist item with a non-empty reason.
// Empty reasons and repeated exemptions of the same item are rejected.
func (f *FinancePeriodClose) ExemptItem(periodID, itemID, reason string, at time.Time) (ChecklistItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if strings.TrimSpace(reason) == "" {
		return ChecklistItem{}, fmt.Errorf("%w: exemption of item %q in period %q requires a written reason",
			ErrReasonRequired, itemID, periodID)
	}
	record, err := f.periodLocked(periodID)
	if err != nil {
		return ChecklistItem{}, err
	}
	item := f.itemIndex[periodID][itemID]
	if item == nil {
		return ChecklistItem{}, fmt.Errorf("%w: checklist item %q in period %q", ErrNotFound, itemID, periodID)
	}
	if err := f.assertChecklistMutableLocked(record); err != nil {
		return ChecklistItem{}, err
	}
	if item.State == ItemExempt {
		return ChecklistItem{}, fmt.Errorf("%w: item %q in period %q is already exempted",
			ErrInvalidState, itemID, periodID)
	}

	item.State = ItemExempt
	item.ExemptReason = reason
	item.UpdatedAt = at
	f.recordLocked(at, "exempt_item", periodID, itemID, "reason="+reason)
	return *item, nil
}

// BeginClose moves a period into close checking and reports every blocker. It
// never changes checklist satisfaction state and never generates a snapshot.
func (f *FinancePeriodClose) BeginClose(periodID string) (CloseCheck, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return CloseCheck{}, err
	}
	switch record.Period.State {
	case PeriodOpen:
		boundary := time.Now()
		record.Period.State = PeriodChecking
		record.CheckStartedAt = boundary
		record.HasCheckStart = true
		f.recordLocked(boundary, "begin_close", periodID, periodID, "check boundary established")
	case PeriodChecking:
		// Re-running the check is idempotent and keeps the original boundary.
	case PeriodClosed:
		return CloseCheck{}, fmt.Errorf("%w: period %q is already closed", ErrPeriodClosed, periodID)
	case PeriodReopening:
		return CloseCheck{}, fmt.Errorf("%w: period %q has a pending reopen request", ErrInvalidState, periodID)
	default:
		return CloseCheck{}, fmt.Errorf("%w: period %q in state %s", ErrInvalidState, periodID, record.Period.State)
	}

	blockers := f.blockerLabelsLocked(periodID)
	return CloseCheck{PeriodID: periodID, Ready: len(blockers) == 0, Blockers: blockers}, nil
}

// ClosePeriod closes a period only when every checklist item is met or exempt.
// The state migration and the read-only snapshot complete in one locked step;
// a blocked close leaves the period state and the books untouched.
func (f *FinancePeriodClose) ClosePeriod(periodID string, at time.Time) (Period, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return Period{}, err
	}
	if record.Period.State == PeriodClosed {
		return Period{}, fmt.Errorf("%w: period %q was closed at %s",
			ErrPeriodClosed, periodID, record.Period.ClosedAt.Format(time.RFC3339Nano))
	}
	if record.Period.State == PeriodReopening {
		return Period{}, fmt.Errorf("%w: period %q has a pending reopen request", ErrInvalidState, periodID)
	}

	blockers := f.blockerLabelsLocked(periodID)
	if len(blockers) > 0 {
		f.recordLocked(at, "close_rejected", periodID, periodID,
			fmt.Sprintf("blockers=%s", strings.Join(blockers, "|")))
		return Period{}, fmt.Errorf("%w: period %q has %d blocking checklist item(s): %s",
			ErrChecklistUnmet, periodID, len(blockers), strings.Join(blockers, "; "))
	}

	record.Period.State = PeriodClosed
	record.Period.ClosedAt = at
	record.CloseVersion++
	f.recordLocked(at, "close_period", periodID, periodID,
		fmt.Sprintf("snapshot_version=%d", record.CloseVersion))

	snapshot, err := f.buildSnapshotLocked(record)
	if err != nil {
		return Period{}, err
	}
	f.snapshots[periodID] = append(f.snapshots[periodID], snapshot)
	return record.Period, nil
}

// Blockers returns the labels of the unmet and non-exempt checklist items.
func (f *FinancePeriodClose) Blockers(periodID string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, err := f.periodLocked(periodID); err != nil {
		return nil, err
	}
	return f.blockerLabelsLocked(periodID), nil
}

// SubmitPosting submits one voucher to an open period. The voucher date must
// fall inside the period range and the voucher id is unique across periods.
// Every rejection names the voucher detail and its target period.
func (f *FinancePeriodClose) SubmitPosting(periodID, postingID string, amountCents int64, date time.Time) (Posting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return Posting{}, err
	}

	if first, duplicated := f.postings[postingID]; duplicated {
		return Posting{}, fmt.Errorf("%w: voucher %q was first submitted to period %q with amount=%d date=%s; "+
			"it cannot be submitted again to period %q and the first amount/date are preserved",
			ErrDuplicatePosting, postingID, first.PeriodID, first.AmountCents,
			first.Date.Format(time.RFC3339Nano), periodID)
	}

	switch record.Period.State {
	case PeriodClosed:
		return Posting{}, fmt.Errorf("%w: voucher %q cannot be posted to closed period %q",
			ErrPeriodClosed, postingID, periodID)
	case PeriodOpen:
		// Date range validation follows.
	case PeriodChecking:
		return Posting{}, fmt.Errorf("%w: voucher %q targets period %q which is in checking; "+
			"vouchers arriving after the check boundary belong to the next open period and stay out of this snapshot",
			ErrInvalidState, postingID, periodID)
	case PeriodReopening:
		return Posting{}, fmt.Errorf("%w: voucher %q targets period %q which is pending reopen",
			ErrInvalidState, postingID, periodID)
	default:
		return Posting{}, fmt.Errorf("%w: voucher %q targets period %q in state %s",
			ErrInvalidState, postingID, periodID, record.Period.State)
	}

	if date.Before(record.Period.Start) || date.After(record.Period.End) {
		return Posting{}, fmt.Errorf("%w: voucher %q date %s is outside target period %q range %s..%s",
			ErrPostingOutOfRange, postingID, date.Format(time.RFC3339Nano), periodID,
			record.Period.Start.Format(time.RFC3339Nano), record.Period.End.Format(time.RFC3339Nano))
	}

	posting := &Posting{
		ID:          postingID,
		PeriodID:    periodID,
		AmountCents: amountCents,
		Date:        date,
		State:       PostingPosted,
	}
	f.postings[postingID] = posting
	f.periodPostings[periodID] = append(f.periodPostings[periodID], postingID)
	f.recordLocked(date, "submit_posting", periodID, postingID,
		fmt.Sprintf("amount_cents=%d date=%s", amountCents, date.Format(time.RFC3339Nano)))
	return *posting, nil
}

// Posting returns one posting by id.
func (f *FinancePeriodClose) Posting(id string) (Posting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	posting := f.postings[id]
	if posting == nil {
		return Posting{}, fmt.Errorf("%w: posting %q", ErrNotFound, id)
	}
	return *posting, nil
}

// PeriodPostings returns the postings of one period in submission order.
func (f *FinancePeriodClose) PeriodPostings(periodID string) ([]Posting, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, err := f.periodLocked(periodID); err != nil {
		return nil, err
	}
	postings := make([]Posting, 0, len(f.periodPostings[periodID]))
	for _, postingID := range f.periodPostings[periodID] {
		if posting := f.postings[postingID]; posting != nil {
			postings = append(postings, *posting)
		}
	}
	return postings, nil
}

// RequestReopen files the single pending reopen application of a closed period.
// The first request occupies the reopen slot; duplicate requests are rejected
// while the original application is retained.
func (f *FinancePeriodClose) RequestReopen(periodID, reason string, at time.Time) (ReopenRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return ReopenRequest{}, err
	}
	if currentID := f.pendingRequest[periodID]; currentID != "" {
		if current := f.requests[currentID]; current != nil && current.State == ReopenPending {
			return ReopenRequest{}, fmt.Errorf("%w: period %q already has pending reopen request %q",
				ErrReopenExists, periodID, currentID)
		}
	}
	if record.Period.State != PeriodClosed {
		return ReopenRequest{}, fmt.Errorf("%w: reopen is only allowed for a closed period %q (state=%s)",
			ErrNotClosed, periodID, record.Period.State)
	}
	if strings.TrimSpace(reason) == "" {
		return ReopenRequest{}, fmt.Errorf("%w: reopen request for period %q requires a reason",
			ErrReasonRequired, periodID)
	}

	f.reopenSeq++
	requestID := fmt.Sprintf("REOPEN-%06d", f.reopenSeq)
	request := &ReopenRequest{
		ID:          requestID,
		PeriodID:    periodID,
		Reason:      reason,
		State:       ReopenPending,
		RequestedAt: at,
	}
	f.requests[requestID] = request
	f.pendingRequest[periodID] = requestID
	f.requestOrder = append(f.requestOrder, requestID)
	record.Period.State = PeriodReopening
	f.recordLocked(at, "request_reopen", periodID, requestID, "reason="+reason)
	return *request, nil
}

// ApproveReopen approves a pending request: the period returns to open and the
// reopen count increments exactly once. The prior close snapshot is retained
// and no next-period opening balance is rolled back.
func (f *FinancePeriodClose) ApproveReopen(requestID string, at time.Time) (Period, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	request := f.requests[requestID]
	if request == nil {
		return Period{}, fmt.Errorf("%w: reopen request %q", ErrNotFound, requestID)
	}
	if request.State != ReopenPending {
		return Period{}, fmt.Errorf("%w: reopen request %q is already resolved with state %s",
			ErrInvalidState, requestID, request.State)
	}
	record := f.periods[request.PeriodID]
	if record == nil {
		return Period{}, fmt.Errorf("%w: period %q for reopen request %q", ErrNotFound, request.PeriodID, requestID)
	}
	if record.Period.State != PeriodClosed && record.Period.State != PeriodReopening {
		return Period{}, fmt.Errorf("%w: period %q cannot be reopened from state %s",
			ErrInvalidState, request.PeriodID, record.Period.State)
	}

	request.State = ReopenApproved
	request.ApprovedAt = at
	record.Period.State = PeriodOpen
	record.Period.ReopenCount++
	f.recordLocked(at, "approve_reopen", request.PeriodID, requestID,
		fmt.Sprintf("reopen_count=%d approved_at=%s", record.Period.ReopenCount, at.Format(time.RFC3339Nano)))
	return record.Period, nil
}

// PeriodState returns one period header.
func (f *FinancePeriodClose) PeriodState(periodID string) (Period, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return Period{}, err
	}
	return record.Period, nil
}

// ExportSnapshot returns the latest read-only close snapshot of one period.
// The returned bytes are a copy; stored snapshots are append-only and are never
// modified after generation.
func (f *FinancePeriodClose) ExportSnapshot(periodID string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	snapshots := f.snapshots[periodID]
	if len(snapshots) == 0 {
		return nil, fmt.Errorf("%w: close snapshot for period %q", ErrNotFound, periodID)
	}
	return append([]byte(nil), snapshots[len(snapshots)-1]...), nil
}

// SnapshotHistory returns every close snapshot of a period in close order,
// including snapshots produced before a later reopen.
func (f *FinancePeriodClose) SnapshotHistory(periodID string) ([][]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	snapshots := f.snapshots[periodID]
	if len(snapshots) == 0 {
		return nil, fmt.Errorf("%w: close snapshot for period %q", ErrNotFound, periodID)
	}
	history := make([][]byte, len(snapshots))
	for index, snapshot := range snapshots {
		history[index] = append([]byte(nil), snapshot...)
	}
	return history, nil
}

// ReopenCount reports how many times a period has been reopened.
func (f *FinancePeriodClose) ReopenCount(periodID string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, err := f.periodLocked(periodID)
	if err != nil {
		return 0, err
	}
	return record.Period.ReopenCount, nil
}

// AuditTrail returns a copy of the append-only chain of ledger events.
func (f *FinancePeriodClose) AuditTrail() []AuditEvent {
	f.mu.Lock()
	defer f.mu.Unlock()

	trail := make([]AuditEvent, len(f.audit))
	copy(trail, f.audit)
	return trail
}

// buildSnapshotLocked serializes the immutable point-in-time book frozen at a
// successful close. The caller holds mu.
func (f *FinancePeriodClose) buildSnapshotLocked(record *periodRecord) ([]byte, error) {
	periodID := record.Period.ID

	items := make([]ChecklistItem, 0, len(f.items[periodID]))
	for _, item := range f.items[periodID] {
		items = append(items, *item)
	}

	postingIDs := f.periodPostings[periodID]
	postings := make([]Posting, 0, len(postingIDs))
	var totalAmountCents int64
	for _, postingID := range postingIDs {
		posting := f.postings[postingID]
		if posting == nil {
			continue
		}
		postings = append(postings, *posting)
		totalAmountCents += posting.AmountCents
	}

	var checkStartedAt *time.Time
	if record.HasCheckStart {
		boundary := record.CheckStartedAt
		checkStartedAt = &boundary
	}

	audit := make([]AuditEvent, 0)
	for _, event := range f.audit {
		if event.PeriodID == periodID {
			audit = append(audit, event)
		}
	}

	payload := snapshotPayload{
		Format:           "gsb/batch55-go-app-finance-07/snapshot-v1",
		Version:          record.CloseVersion,
		Period:           record.Period,
		GeneratedAt:      record.Period.ClosedAt,
		CheckStartedAt:   checkStartedAt,
		Items:            items,
		Postings:         postings,
		TotalAmountCents: totalAmountCents,
		Audit:            audit,
	}
	snapshot, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal close snapshot for period %q: %w", periodID, err)
	}
	return snapshot, nil
}
