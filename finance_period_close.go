package task

import (
	"errors"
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

// FinancePeriodClose coordinates checklist gates, postings and reopen approval.
type FinancePeriodClose struct {
	periods   map[string]Period
	items     map[string][]ChecklistItem
	postings  map[string]Posting
	reopens   map[string]ReopenRequest
	reopenSeq int
}

// NewFinancePeriodClose returns an empty period close ledger.
func NewFinancePeriodClose() *FinancePeriodClose {
	return &FinancePeriodClose{
		periods:  make(map[string]Period),
		items:    make(map[string][]ChecklistItem),
		postings: make(map[string]Posting),
		reopens:  make(map[string]ReopenRequest),
	}
}

// OpenPeriod opens an accounting period.
func (f *FinancePeriodClose) OpenPeriod(id string, start, end time.Time) (Period, error) {
	return Period{}, ErrNotImplemented
}

// AddChecklistItem appends an unmet gate to an open period.
func (f *FinancePeriodClose) AddChecklistItem(periodID, itemID, label string) (ChecklistItem, error) {
	return ChecklistItem{}, ErrNotImplemented
}

// SatisfyItem marks one checklist item satisfied.
func (f *FinancePeriodClose) SatisfyItem(periodID, itemID string, at time.Time) (ChecklistItem, error) {
	return ChecklistItem{}, ErrNotImplemented
}

// ExemptItem explicitly exempts one checklist item with a reason.
func (f *FinancePeriodClose) ExemptItem(periodID, itemID, reason string, at time.Time) (ChecklistItem, error) {
	return ChecklistItem{}, ErrNotImplemented
}

// BeginClose moves a period into close checking and reports blockers.
func (f *FinancePeriodClose) BeginClose(periodID string) (CloseCheck, error) {
	return CloseCheck{}, ErrNotImplemented
}

// ClosePeriod closes a period only when every checklist item is met or exempt.
func (f *FinancePeriodClose) ClosePeriod(periodID string, at time.Time) (Period, error) {
	return Period{}, ErrNotImplemented
}

// Blockers returns the unmet checklist items of a period.
func (f *FinancePeriodClose) Blockers(periodID string) ([]string, error) {
	return nil, ErrNotImplemented
}

// SubmitPosting submits a voucher against an open period.
func (f *FinancePeriodClose) SubmitPosting(periodID, postingID string, amountCents int64, date time.Time) (Posting, error) {
	return Posting{}, ErrNotImplemented
}

// Posting returns one posting by id.
func (f *FinancePeriodClose) Posting(id string) (Posting, error) {
	return Posting{}, ErrNotImplemented
}

// RequestReopen files the single reopen request of a closed period.
func (f *FinancePeriodClose) RequestReopen(periodID, reason string, at time.Time) (ReopenRequest, error) {
	return ReopenRequest{}, ErrNotImplemented
}

// ApproveReopen approves a pending reopen request and reopens the period.
func (f *FinancePeriodClose) ApproveReopen(requestID string, at time.Time) (Period, error) {
	return Period{}, ErrNotImplemented
}

// PeriodState returns one period header.
func (f *FinancePeriodClose) PeriodState(periodID string) (Period, error) {
	return Period{}, ErrNotImplemented
}

// ExportSnapshot returns a read-only close snapshot of one period.
func (f *FinancePeriodClose) ExportSnapshot(periodID string) ([]byte, error) {
	return nil, ErrNotImplemented
}

// ReopenCount reports how many times a period has been reopened.
func (f *FinancePeriodClose) ReopenCount(periodID string) (int, error) {
	return 0, ErrNotImplemented
}
