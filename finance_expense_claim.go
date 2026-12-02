package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidClaimID    = errors.New("invalid claim id")
	ErrInvalidEmployeeID = errors.New("invalid employee id")
	ErrInvalidPeriod     = errors.New("invalid expense period")
	ErrInvalidLineID     = errors.New("invalid line id")
	ErrInvalidCategory   = errors.New("invalid expense category")
	ErrInvalidAmount     = errors.New("invalid expense amount")
	ErrDuplicateClaim    = errors.New("expense claim already exists")
	ErrClaimNotFound     = errors.New("expense claim not found")
	ErrClaimState        = errors.New("expense claim state conflict")
	ErrClaimPaid         = errors.New("expense claim is paid and read only")
	ErrDuplicateLine     = errors.New("expense line already exists")
	ErrLineNotFound      = errors.New("expense line not found")
	ErrLineState         = errors.New("expense line state conflict")
	ErrDuplicateInvoice  = errors.New("invoice already occupied by another claim")
	ErrNoLines           = errors.New("expense claim has no lines")
	ErrUnresolvedLines   = errors.New("expense claim still has unresolved lines")
	ErrBadSnapshot       = errors.New("malformed expense claim snapshot")
)

// Expense claim states.
const (
	ClaimStateDraft              = "draft"
	ClaimStateSubmitted          = "submitted"
	ClaimStateDepartmentApproved = "department_approved"
	ClaimStateFinanceReviewed    = "finance_reviewed"
	ClaimStateApproved           = "approved"
	ClaimStatePaid               = "paid"
	ClaimStateRejected           = "rejected"
	ClaimStateWithdrawn          = "withdrawn"
)

// Per line policy results.
const (
	LinePolicyPending   = "pending"
	LinePolicyCompliant = "compliant"
	LinePolicyOverLimit = "over_limit"
	LinePolicyDuplicate = "duplicate"
)

// Per line approval conclusions.
const (
	LineConclusionNone              = "none"
	LineConclusionAutoApproved      = "auto_approved"
	LineConclusionExceptionPending  = "exception_pending"
	LineConclusionExceptionApproved = "exception_approved"
	LineConclusionExceptionRejected = "exception_rejected"
)

// Invoice occupancy states.
const (
	InvoiceStateOccupied = "occupied"
	InvoiceStateVerified = "verified"
	InvoiceStateReleased = "released"
)

const snapshotVersion = 1

// ClaimConfig carries the category limits in cents.
type ClaimConfig struct {
	DefaultLimitCents int64
	CategoryLimits    map[string]int64
}

// ExpenseClaim is one reimbursement claim.
type ExpenseClaim struct {
	ClaimID              string
	EmployeeID           string
	Period               string
	State                string
	TotalCents           int64
	Approver             string
	Reviewer             string
	Reason               string
	CreatedAt            time.Time
	SubmittedAt          time.Time
	DepartmentApprovedAt time.Time
	FinanceReviewedAt    time.Time
	ApprovedAt           time.Time
	PaidAt               time.Time
	ClosedAt             time.Time
}

// ExpenseLine is one line of a reimbursement claim.
type ExpenseLine struct {
	ClaimID     string
	LineID      string
	Category    string
	AmountCents int64
	InvoiceNo   string
	InvoiceKind string
	Period      string
	Policy      string
	Conclusion  string
	SubmittedAt time.Time
	ReviewedAt  time.Time
}

// InvoiceOccupancy records the single active claim holding one invoice number.
type InvoiceOccupancy struct {
	InvoiceNo   string
	ClaimID     string
	LineID      string
	InvoiceKind string
	State       string
	OccupiedAt  time.Time
	ReleasedAt  time.Time
	VerifiedAt  time.Time
}

// ReviewResult reports the per line split produced by finance review.
type ReviewResult struct {
	Claim             ExpenseClaim
	Lines             []ExpenseLine
	PendingExceptions int
}

// ClaimDetail is the exported ledger view of one claim.
type ClaimDetail struct {
	Claim      ExpenseClaim
	Lines      []ExpenseLine
	TotalCents int64
}

type claimRecord struct {
	Claim ExpenseClaim  `json:"claim"`
	Lines []ExpenseLine `json:"lines"`
}

type snapshotEnvelope struct {
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

type snapshotPayload struct {
	Now      time.Time                     `json:"now"`
	Config   ClaimConfig                   `json:"config"`
	Claims   map[string]claimRecord        `json:"claims"`
	Invoices map[string][]InvoiceOccupancy `json:"invoices"`
}

// FinanceExpenseClaim owns expense claims, per line decisions and invoice occupancy.
type FinanceExpenseClaim struct {
	cfg      ClaimConfig
	now      time.Time
	mu       sync.RWMutex
	claims   map[string]*claimRecord
	invoices map[string][]InvoiceOccupancy
}

// NewFinanceExpenseClaim builds an empty expense claim module.
func NewFinanceExpenseClaim(cfg ClaimConfig) *FinanceExpenseClaim {
	return &FinanceExpenseClaim{
		cfg:      cloneConfig(cfg),
		now:      time.Now(),
		claims:   make(map[string]*claimRecord),
		invoices: make(map[string][]InvoiceOccupancy),
	}
}

// Config returns the category limits.
func (f *FinanceExpenseClaim) Config() ClaimConfig {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return cloneConfig(f.cfg)
}

// SetNow moves the clock used by the approval chain.
func (f *FinanceExpenseClaim) SetNow(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now
}

// CreateClaim opens a draft claim for one employee and period.
func (f *FinanceExpenseClaim) CreateClaim(claimID, employeeID, period string) (ExpenseClaim, error) {
	if claimID == "" {
		return ExpenseClaim{}, ErrInvalidClaimID
	}
	if employeeID == "" {
		return ExpenseClaim{}, ErrInvalidEmployeeID
	}
	if period == "" {
		return ExpenseClaim{}, ErrInvalidPeriod
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if _, exists := f.claims[claimID]; exists {
		return ExpenseClaim{}, ErrDuplicateClaim
	}

	claim := ExpenseClaim{
		ClaimID:    claimID,
		EmployeeID: employeeID,
		Period:     period,
		State:      ClaimStateDraft,
		TotalCents: 0,
		CreatedAt:  f.timeLocked(),
	}
	f.claims[claimID] = &claimRecord{Claim: claim, Lines: make([]ExpenseLine, 0)}
	return claim, nil
}

// AddLine appends one expense line to a draft claim.
func (f *FinanceExpenseClaim) AddLine(claimID, lineID, category string, amountCents int64, invoiceNo, invoiceKind string) (ExpenseLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseLine{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return ExpenseLine{}, ErrClaimPaid
	}
	if record.Claim.State != ClaimStateDraft {
		return ExpenseLine{}, ErrClaimState
	}
	if lineID == "" {
		return ExpenseLine{}, ErrInvalidLineID
	}
	if category == "" {
		return ExpenseLine{}, ErrInvalidCategory
	}
	if amountCents <= 0 {
		return ExpenseLine{}, ErrInvalidAmount
	}
	for _, line := range record.Lines {
		if line.LineID == lineID {
			return ExpenseLine{}, ErrDuplicateLine
		}
	}

	line := ExpenseLine{
		ClaimID:     claimID,
		LineID:      lineID,
		Category:    category,
		AmountCents: amountCents,
		InvoiceNo:   invoiceNo,
		InvoiceKind: invoiceKind,
		Policy:      LinePolicyPending,
		Conclusion:  LineConclusionNone,
	}
	record.Lines = append(record.Lines, line)
	record.Claim.TotalCents += amountCents
	return line, nil
}

// Submit validates the claim lines, occupies invoice numbers and splits policies.
func (f *FinanceExpenseClaim) Submit(claimID string) (ExpenseClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseClaim{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return record.Claim, ErrClaimPaid
	}
	if record.Claim.State != ClaimStateDraft {
		return record.Claim, ErrClaimState
	}
	if len(record.Lines) == 0 {
		return record.Claim, ErrNoLines
	}

	duplicateFound := false
	seenInvoices := make(map[string]bool, len(record.Lines))
	for i := range record.Lines {
		line := &record.Lines[i]
		line.Policy = LinePolicyCompliant
		if line.AmountCents > f.limitForLocked(line.Category) {
			line.Policy = LinePolicyOverLimit
		}
		line.Conclusion = LineConclusionNone
		line.SubmittedAt = time.Time{}
		line.ReviewedAt = time.Time{}
		if line.InvoiceNo == "" {
			continue
		}
		if seenInvoices[line.InvoiceNo] {
			line.Policy = LinePolicyDuplicate
			duplicateFound = true
			continue
		}
		seenInvoices[line.InvoiceNo] = true
		if _, occupied := f.activeInvoiceLocked(line.InvoiceNo); occupied {
			line.Policy = LinePolicyDuplicate
			duplicateFound = true
		}
	}
	if duplicateFound {
		return record.Claim, ErrDuplicateInvoice
	}

	now := f.timeLocked()
	var total int64
	for i := range record.Lines {
		line := &record.Lines[i]
		line.Policy = LinePolicyCompliant
		if line.AmountCents > f.limitForLocked(line.Category) {
			line.Policy = LinePolicyOverLimit
		}
		line.Conclusion = LineConclusionNone
		line.SubmittedAt = now
		line.ReviewedAt = time.Time{}
		total += line.AmountCents
		if line.InvoiceNo != "" {
			f.invoices[line.InvoiceNo] = append(f.invoices[line.InvoiceNo], InvoiceOccupancy{
				InvoiceNo:   line.InvoiceNo,
				ClaimID:     claimID,
				LineID:      line.LineID,
				InvoiceKind: line.InvoiceKind,
				State:       InvoiceStateOccupied,
				OccupiedAt:  now,
			})
		}
	}

	record.Claim.TotalCents = total
	record.Claim.State = ClaimStateSubmitted
	record.Claim.SubmittedAt = now
	record.Claim.Approver = ""
	record.Claim.Reviewer = ""
	record.Claim.Reason = ""
	record.Claim.DepartmentApprovedAt = time.Time{}
	record.Claim.FinanceReviewedAt = time.Time{}
	record.Claim.ApprovedAt = time.Time{}
	record.Claim.PaidAt = time.Time{}
	record.Claim.ClosedAt = time.Time{}
	return record.Claim, nil
}

// DepartmentApprove moves a submitted claim to department approval.
func (f *FinanceExpenseClaim) DepartmentApprove(claimID, approver string) (ExpenseClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseClaim{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return record.Claim, ErrClaimPaid
	}
	if record.Claim.State != ClaimStateSubmitted {
		return record.Claim, ErrClaimState
	}

	record.Claim.Approver = approver
	record.Claim.DepartmentApprovedAt = f.timeLocked()
	record.Claim.State = ClaimStateDepartmentApproved
	return record.Claim, nil
}

// FinanceReview settles compliant lines and opens exception approval for over limit lines.
func (f *FinanceExpenseClaim) FinanceReview(claimID, reviewer string) (ReviewResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ReviewResult{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return ReviewResult{}, ErrClaimPaid
	}
	if record.Claim.State != ClaimStateDepartmentApproved {
		return ReviewResult{}, ErrClaimState
	}

	now := f.timeLocked()
	pending := 0
	for i := range record.Lines {
		line := &record.Lines[i]
		line.ReviewedAt = now
		switch line.Policy {
		case LinePolicyCompliant:
			line.Conclusion = LineConclusionAutoApproved
		case LinePolicyOverLimit:
			line.Conclusion = LineConclusionExceptionPending
			pending++
		default:
			line.Conclusion = LineConclusionNone
		}
	}
	record.Claim.Reviewer = reviewer
	record.Claim.FinanceReviewedAt = now
	record.Claim.State = ClaimStateFinanceReviewed

	return ReviewResult{
		Claim:             record.Claim,
		Lines:             cloneLines(record.Lines),
		PendingExceptions: pending,
	}, nil
}

// ExceptionApprove records the separate conclusion of one over limit line.
func (f *FinanceExpenseClaim) ExceptionApprove(claimID, lineID, approver string, approved bool) (ExpenseLine, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseLine{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return ExpenseLine{}, ErrClaimPaid
	}
	if record.Claim.State != ClaimStateFinanceReviewed {
		return ExpenseLine{}, ErrClaimState
	}

	index := -1
	for i := range record.Lines {
		if record.Lines[i].LineID == lineID {
			index = i
			break
		}
	}
	if index < 0 {
		return ExpenseLine{}, ErrLineNotFound
	}
	line := &record.Lines[index]
	if line.Policy != LinePolicyOverLimit || line.Conclusion != LineConclusionExceptionPending {
		return ExpenseLine{}, ErrLineState
	}

	line.ReviewedAt = f.timeLocked()
	if approved {
		line.Conclusion = LineConclusionExceptionApproved
	} else {
		line.Conclusion = LineConclusionExceptionRejected
	}
	return *line, nil
}

// ApproveClaim approves the whole claim once every line has a conclusion.
func (f *FinanceExpenseClaim) ApproveClaim(claimID, approver string) (ExpenseClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseClaim{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return record.Claim, ErrClaimPaid
	}
	if record.Claim.State != ClaimStateFinanceReviewed {
		return record.Claim, ErrClaimState
	}
	for _, line := range record.Lines {
		if line.Conclusion != LineConclusionAutoApproved && line.Conclusion != LineConclusionExceptionApproved {
			return record.Claim, ErrUnresolvedLines
		}
	}

	record.Claim.Approver = approver
	record.Claim.ApprovedAt = f.timeLocked()
	record.Claim.State = ClaimStateApproved
	return record.Claim, nil
}

// Withdraw withdraws a claim and releases every invoice it holds.
func (f *FinanceExpenseClaim) Withdraw(claimID string) (ExpenseClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseClaim{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return record.Claim, ErrClaimPaid
	}
	if record.Claim.State == ClaimStateRejected || record.Claim.State == ClaimStateWithdrawn {
		return record.Claim, ErrClaimState
	}

	now := f.timeLocked()
	f.releaseClaimInvoicesLocked(claimID, now)
	record.Claim.State = ClaimStateWithdrawn
	record.Claim.ClosedAt = now
	return record.Claim, nil
}

// Reject rejects a claim and releases every invoice it holds.
func (f *FinanceExpenseClaim) Reject(claimID, reason string) (ExpenseClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseClaim{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return record.Claim, ErrClaimPaid
	}
	if record.Claim.State == ClaimStateRejected || record.Claim.State == ClaimStateWithdrawn {
		return record.Claim, ErrClaimState
	}

	now := f.timeLocked()
	f.releaseClaimInvoicesLocked(claimID, now)
	record.Claim.Reason = reason
	record.Claim.State = ClaimStateRejected
	record.Claim.ClosedAt = now
	return record.Claim, nil
}

// MarkPaid closes an approved claim and verifies its invoices.
func (f *FinanceExpenseClaim) MarkPaid(claimID string) (ExpenseClaim, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseClaim{}, ErrClaimNotFound
	}
	if record.Claim.State == ClaimStatePaid {
		return record.Claim, ErrClaimPaid
	}
	if record.Claim.State != ClaimStateApproved {
		return record.Claim, ErrClaimState
	}

	now := f.timeLocked()
	for invoiceNo, records := range f.invoices {
		for i := len(records) - 1; i >= 0; i-- {
			if records[i].ClaimID == claimID && records[i].State == InvoiceStateOccupied {
				f.invoices[invoiceNo][i].State = InvoiceStateVerified
				f.invoices[invoiceNo][i].VerifiedAt = now
			}
		}
	}
	record.Claim.State = ClaimStatePaid
	record.Claim.PaidAt = now
	record.Claim.ClosedAt = now
	return record.Claim, nil
}

// Claim returns one claim record.
func (f *FinanceExpenseClaim) Claim(claimID string) (ExpenseClaim, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	record, ok := f.claims[claimID]
	if !ok {
		return ExpenseClaim{}, false
	}
	return record.Claim, true
}

// Lines returns the lines of one claim in entry order.
func (f *FinanceExpenseClaim) Lines(claimID string) []ExpenseLine {
	f.mu.RLock()
	defer f.mu.RUnlock()
	record, ok := f.claims[claimID]
	if !ok {
		return nil
	}
	return cloneLines(record.Lines)
}

// InvoiceOccupancy returns the active occupancy of one invoice number.
func (f *FinanceExpenseClaim) InvoiceOccupancy(invoiceNo string) (InvoiceOccupancy, bool) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	occupancy, ok := f.activeInvoiceLocked(invoiceNo)
	if !ok {
		return InvoiceOccupancy{}, false
	}
	return occupancy, true
}

// ExportDetail returns the claim, its lines and the line total.
func (f *FinanceExpenseClaim) ExportDetail(claimID string) (ClaimDetail, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	record, ok := f.claims[claimID]
	if !ok {
		return ClaimDetail{}, ErrClaimNotFound
	}

	lines := cloneLines(record.Lines)
	var total int64
	for _, line := range lines {
		total += line.AmountCents
	}
	return ClaimDetail{Claim: record.Claim, Lines: lines, TotalCents: total}, nil
}

// Snapshot serialises the module state for recovery.
func (f *FinanceExpenseClaim) Snapshot() ([]byte, error) {
	f.mu.RLock()
	payload := snapshotPayload{
		Now:      f.now,
		Config:   cloneConfig(f.cfg),
		Claims:   make(map[string]claimRecord, len(f.claims)),
		Invoices: make(map[string][]InvoiceOccupancy, len(f.invoices)),
	}
	for claimID, record := range f.claims {
		payload.Claims[claimID] = claimRecord{
			Claim: record.Claim,
			Lines: cloneLines(record.Lines),
		}
	}
	for invoiceNo, records := range f.invoices {
		payload.Invoices[invoiceNo] = cloneOccupancies(records)
	}
	f.mu.RUnlock()

	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payloadJSON)
	envelope := snapshotEnvelope{
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(sum[:]),
		Payload:  payloadJSON,
	}
	return json.Marshal(envelope)
}

// Restore replaces the module state with a snapshot payload.
func (f *FinanceExpenseClaim) Restore(data []byte) error {
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Version != snapshotVersion || len(envelope.Payload) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), envelope.Checksum) {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return ErrBadSnapshot
	}
	claims, invoices, err := validateSnapshot(payload)
	if err != nil {
		return ErrBadSnapshot
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	f.cfg = cloneConfig(payload.Config)
	f.now = payload.Now
	f.claims = claims
	f.invoices = invoices
	return nil
}

func (f *FinanceExpenseClaim) timeLocked() time.Time {
	if f.now.IsZero() {
		return time.Now()
	}
	return f.now
}

func (f *FinanceExpenseClaim) limitForLocked(category string) int64 {
	if limit, ok := f.cfg.CategoryLimits[category]; ok {
		return limit
	}
	return f.cfg.DefaultLimitCents
}

func (f *FinanceExpenseClaim) activeInvoiceLocked(invoiceNo string) (InvoiceOccupancy, bool) {
	if invoiceNo == "" {
		return InvoiceOccupancy{}, false
	}
	records := f.invoices[invoiceNo]
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].State == InvoiceStateOccupied || records[i].State == InvoiceStateVerified {
			return records[i], true
		}
	}
	return InvoiceOccupancy{}, false
}

func (f *FinanceExpenseClaim) releaseClaimInvoicesLocked(claimID string, now time.Time) {
	for invoiceNo, records := range f.invoices {
		for i := len(records) - 1; i >= 0; i-- {
			if records[i].ClaimID != claimID {
				continue
			}
			if records[i].State == InvoiceStateOccupied || records[i].State == InvoiceStateVerified {
				f.invoices[invoiceNo][i].State = InvoiceStateReleased
				f.invoices[invoiceNo][i].ReleasedAt = now
			}
		}
	}
}

func cloneConfig(cfg ClaimConfig) ClaimConfig {
	cloned := ClaimConfig{DefaultLimitCents: cfg.DefaultLimitCents}
	if cfg.CategoryLimits != nil {
		cloned.CategoryLimits = make(map[string]int64, len(cfg.CategoryLimits))
		for category, limit := range cfg.CategoryLimits {
			cloned.CategoryLimits[category] = limit
		}
	}
	return cloned
}

func cloneLines(lines []ExpenseLine) []ExpenseLine {
	cloned := make([]ExpenseLine, len(lines))
	copy(cloned, lines)
	return cloned
}

func cloneOccupancies(records []InvoiceOccupancy) []InvoiceOccupancy {
	cloned := make([]InvoiceOccupancy, len(records))
	copy(cloned, records)
	return cloned
}

func validateSnapshot(payload snapshotPayload) (map[string]*claimRecord, map[string][]InvoiceOccupancy, error) {
	claims := make(map[string]*claimRecord, len(payload.Claims))
	for claimID, stored := range payload.Claims {
		claim := stored.Claim
		if claimID == "" || claim.ClaimID != claimID || claim.EmployeeID == "" || claim.Period == "" {
			return nil, nil, ErrBadSnapshot
		}
		if !validClaimState(claim.State) {
			return nil, nil, ErrBadSnapshot
		}
		lineIDs := make(map[string]bool, len(stored.Lines))
		var total int64
		for _, line := range stored.Lines {
			if line.ClaimID != claimID || line.LineID == "" || line.Category == "" ||
				line.AmountCents <= 0 || lineIDs[line.LineID] {
				return nil, nil, ErrBadSnapshot
			}
			if !validLinePolicy(line.Policy) || !validLineConclusion(line.Conclusion) {
				return nil, nil, ErrBadSnapshot
			}
			lineIDs[line.LineID] = true
			total += line.AmountCents
		}
		if total != claim.TotalCents {
			return nil, nil, ErrBadSnapshot
		}
		claims[claimID] = &claimRecord{Claim: claim, Lines: cloneLines(stored.Lines)}
	}

	invoices := make(map[string][]InvoiceOccupancy, len(payload.Invoices))
	for invoiceNo, stored := range payload.Invoices {
		if invoiceNo == "" || len(stored) == 0 {
			return nil, nil, ErrBadSnapshot
		}
		records := cloneOccupancies(stored)
		active := 0
		for _, occupancy := range records {
			if occupancy.InvoiceNo != invoiceNo || occupancy.ClaimID == "" ||
				occupancy.LineID == "" || !validInvoiceState(occupancy.State) {
				return nil, nil, ErrBadSnapshot
			}
			claim, ok := claims[occupancy.ClaimID]
			if !ok {
				return nil, nil, ErrBadSnapshot
			}
			line, ok := lineByID(claim.Lines, occupancy.LineID)
			if !ok || line.InvoiceNo != invoiceNo {
				return nil, nil, ErrBadSnapshot
			}
			switch occupancy.State {
			case InvoiceStateOccupied:
				active++
				if claim.Claim.State == ClaimStatePaid || claim.Claim.State == ClaimStateRejected || claim.Claim.State == ClaimStateWithdrawn {
					return nil, nil, ErrBadSnapshot
				}
			case InvoiceStateVerified:
				active++
				if claim.Claim.State != ClaimStatePaid {
					return nil, nil, ErrBadSnapshot
				}
			case InvoiceStateReleased:
				if claim.Claim.State != ClaimStateRejected && claim.Claim.State != ClaimStateWithdrawn {
					return nil, nil, ErrBadSnapshot
				}
			}
			if active > 1 {
				return nil, nil, ErrBadSnapshot
			}
		}
		invoices[invoiceNo] = records
	}

	for claimID, record := range claims {
		state := record.Claim.State
		expectsOccupancy := state == ClaimStateSubmitted || state == ClaimStateDepartmentApproved ||
			state == ClaimStateFinanceReviewed || state == ClaimStateApproved || state == ClaimStatePaid
		for _, line := range record.Lines {
			if line.InvoiceNo == "" {
				continue
			}
			occupancy, ok := activeOccupancy(invoices, line.InvoiceNo)
			if expectsOccupancy {
				if !ok || occupancy.ClaimID != claimID || occupancy.LineID != line.LineID {
					return nil, nil, ErrBadSnapshot
				}
				if state == ClaimStatePaid && occupancy.State != InvoiceStateVerified {
					return nil, nil, ErrBadSnapshot
				}
			} else if ok && occupancy.ClaimID == claimID {
				return nil, nil, ErrBadSnapshot
			}
		}
	}
	return claims, invoices, nil
}

func activeOccupancy(invoices map[string][]InvoiceOccupancy, invoiceNo string) (InvoiceOccupancy, bool) {
	records := invoices[invoiceNo]
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].State == InvoiceStateOccupied || records[i].State == InvoiceStateVerified {
			return records[i], true
		}
	}
	return InvoiceOccupancy{}, false
}

func lineByID(lines []ExpenseLine, lineID string) (ExpenseLine, bool) {
	for _, line := range lines {
		if line.LineID == lineID {
			return line, true
		}
	}
	return ExpenseLine{}, false
}

func validClaimState(state string) bool {
	switch state {
	case ClaimStateDraft, ClaimStateSubmitted, ClaimStateDepartmentApproved,
		ClaimStateFinanceReviewed, ClaimStateApproved, ClaimStatePaid,
		ClaimStateRejected, ClaimStateWithdrawn:
		return true
	default:
		return false
	}
}

func validLinePolicy(policy string) bool {
	switch policy {
	case LinePolicyPending, LinePolicyCompliant, LinePolicyOverLimit, LinePolicyDuplicate:
		return true
	default:
		return false
	}
}

func validLineConclusion(conclusion string) bool {
	switch conclusion {
	case LineConclusionNone, LineConclusionAutoApproved, LineConclusionExceptionPending,
		LineConclusionExceptionApproved, LineConclusionExceptionRejected:
		return true
	default:
		return false
	}
}

func validInvoiceState(state string) bool {
	switch state {
	case InvoiceStateOccupied, InvoiceStateVerified, InvoiceStateReleased:
		return true
	default:
		return false
	}
}
