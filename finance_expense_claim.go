package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidClaimID    = errors.New("invalid claim id")
	ErrInvalidEmployeeID = errors.New("invalid employee id")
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

// FinanceExpenseClaim owns expense claims, per line decisions and invoice occupancy.
type FinanceExpenseClaim struct {
	cfg ClaimConfig
	now time.Time
}

// NewFinanceExpenseClaim builds an empty expense claim module.
func NewFinanceExpenseClaim(cfg ClaimConfig) *FinanceExpenseClaim {
	return &FinanceExpenseClaim{cfg: cfg}
}

// Config returns the category limits.
func (f *FinanceExpenseClaim) Config() ClaimConfig {
	return f.cfg
}

// SetNow moves the clock used by the approval chain.
func (f *FinanceExpenseClaim) SetNow(now time.Time) {
}

// CreateClaim opens a draft claim for one employee and period.
func (f *FinanceExpenseClaim) CreateClaim(claimID, employeeID, period string) (ExpenseClaim, error) {
	return ExpenseClaim{}, errNotImplemented
}

// AddLine appends one expense line to a draft claim.
func (f *FinanceExpenseClaim) AddLine(claimID, lineID, category string, amountCents int64, invoiceNo, invoiceKind string) (ExpenseLine, error) {
	return ExpenseLine{}, errNotImplemented
}

// Submit validates the claim lines, occupies invoice numbers and splits policies.
func (f *FinanceExpenseClaim) Submit(claimID string) (ExpenseClaim, error) {
	return ExpenseClaim{}, errNotImplemented
}

// DepartmentApprove moves a submitted claim to department approval.
func (f *FinanceExpenseClaim) DepartmentApprove(claimID, approver string) (ExpenseClaim, error) {
	return ExpenseClaim{}, errNotImplemented
}

// FinanceReview settles compliant lines and opens exception approval for over limit lines.
func (f *FinanceExpenseClaim) FinanceReview(claimID, reviewer string) (ReviewResult, error) {
	return ReviewResult{}, errNotImplemented
}

// ExceptionApprove records the separate conclusion of one over limit line.
func (f *FinanceExpenseClaim) ExceptionApprove(claimID, lineID, approver string, approved bool) (ExpenseLine, error) {
	return ExpenseLine{}, errNotImplemented
}

// ApproveClaim approves the whole claim once every line has a conclusion.
func (f *FinanceExpenseClaim) ApproveClaim(claimID, approver string) (ExpenseClaim, error) {
	return ExpenseClaim{}, errNotImplemented
}

// Withdraw withdraws a claim and releases every invoice it holds.
func (f *FinanceExpenseClaim) Withdraw(claimID string) (ExpenseClaim, error) {
	return ExpenseClaim{}, errNotImplemented
}

// Reject rejects a claim and releases every invoice it holds.
func (f *FinanceExpenseClaim) Reject(claimID, reason string) (ExpenseClaim, error) {
	return ExpenseClaim{}, errNotImplemented
}

// MarkPaid closes an approved claim and verifies its invoices.
func (f *FinanceExpenseClaim) MarkPaid(claimID string) (ExpenseClaim, error) {
	return ExpenseClaim{}, errNotImplemented
}

// Claim returns one claim record.
func (f *FinanceExpenseClaim) Claim(claimID string) (ExpenseClaim, bool) {
	return ExpenseClaim{}, false
}

// Lines returns the lines of one claim in entry order.
func (f *FinanceExpenseClaim) Lines(claimID string) []ExpenseLine {
	return nil
}

// InvoiceOccupancy returns the active occupancy of one invoice number.
func (f *FinanceExpenseClaim) InvoiceOccupancy(invoiceNo string) (InvoiceOccupancy, bool) {
	return InvoiceOccupancy{}, false
}

// ExportDetail returns the claim, its lines and the line total.
func (f *FinanceExpenseClaim) ExportDetail(claimID string) (ClaimDetail, error) {
	return ClaimDetail{}, errNotImplemented
}

// Snapshot serialises the module state for recovery.
func (f *FinanceExpenseClaim) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module state with a snapshot payload.
func (f *FinanceExpenseClaim) Restore(data []byte) error {
	return errNotImplemented
}
