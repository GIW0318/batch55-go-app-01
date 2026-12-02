package task

import "errors"

// errNotImplemented marks behaviour that this delivery does not provide yet.
var errNotImplemented = errors.New("finance ar writeoff: not implemented")

var (
	ErrInvalidRules       = errors.New("finance ar writeoff: invalid aging rules")
	ErrReceivableExists   = errors.New("finance ar writeoff: receivable already exists")
	ErrReceivableNotFound = errors.New("finance ar writeoff: receivable not found")
	ErrBelowThreshold     = errors.New("finance ar writeoff: aging threshold not reached")
	ErrTicketNotFound     = errors.New("finance ar writeoff: writeoff ticket not found")
	ErrNotApproved        = errors.New("finance ar writeoff: writeoff ticket is not approved")
	ErrAlreadyWrittenOff  = errors.New("finance ar writeoff: receivable already written off")
	ErrInvalidTransition  = errors.New("finance ar writeoff: invalid state transition")
	ErrInvalidInput       = errors.New("finance ar writeoff: invalid input")
)

// AgingNotDueLabel is the bucket label used for receivables that are not yet due.
const AgingNotDueLabel = "未到期"

// ArStatus is the lifecycle state of one receivable.
type ArStatus string

const (
	ArOpen            ArStatus = "open"
	ArOverdue         ArStatus = "overdue"
	ArProvided        ArStatus = "provided"
	ArPendingWriteoff ArStatus = "pending_writeoff"
	ArWrittenOff      ArStatus = "written_off"
)

// TicketStatus is the lifecycle state of a writeoff ticket.
type TicketStatus string

const (
	TicketPending  TicketStatus = "pending_approval"
	TicketApproved TicketStatus = "approved"
	TicketExecuted TicketStatus = "executed"
	TicketRejected TicketStatus = "rejected"
)

// RecoveryStatus is the posting state of one recovery entry.
type RecoveryStatus string

const (
	RecoveryPending RecoveryStatus = "pending"
	RecoveryPosted  RecoveryStatus = "posted"
)

// AgingRule defines one aging bucket and its provision rate.
type AgingRule struct {
	Label           string
	MinDays         int
	MaxDays         int
	RateBasisPoints int
}

// Receivable is one outstanding customer invoice.
type Receivable struct {
	ID             string
	CustomerID     string
	InvoiceNo      string
	AmountCents    int64
	RemainingCents int64
	DueDay         int64
	Status         ArStatus
	ProvisionCents int64
	WriteoffID     string
	RecoveryCents  int64
}

// AgingBucket is one aging band with its amount and provision.
type AgingBucket struct {
	Label          string
	MinDays        int
	MaxDays        int
	AmountCents    int64
	ProvisionCents int64
	Count          int
}

// AgingReport is an exported aging view for one customer.
type AgingReport struct {
	CustomerID          string
	AsOfDay             int64
	Buckets             []AgingBucket
	TotalAmountCents    int64
	TotalProvisionCents int64
}

// ProvisionRun is one accounting-period provision snapshot.
type ProvisionRun struct {
	ID                  string
	Period              string
	AsOfDay             int64
	TotalAmountCents    int64
	TotalProvisionCents int64
	ItemCount           int
}

// WriteoffTicket is one writeoff approval request.
type WriteoffTicket struct {
	ID             string
	ReceivableID   string
	AmountCents    int64
	Status         TicketStatus
	RequestedBy    string
	ApprovedBy     string
	Reason         string
	RequestedAtDay int64
	ApprovedAtDay  int64
	ExecutedAtDay  int64
}

// WriteoffArchive is the traceable record left by an executed writeoff.
type WriteoffArchive struct {
	TicketID      string
	ReceivableID  string
	CustomerID    string
	InvoiceNo     string
	AmountCents   int64
	AgingDays     int
	Bucket        string
	ApprovedBy    string
	ExecutedAtDay int64
}

// RecoveryEntry is a post-writeoff cash recovery.
type RecoveryEntry struct {
	ID           string
	ReceivableID string
	AmountCents  int64
	Status       RecoveryStatus
	AtDay        int64
}

// FinanceArWriteoff owns receivables, aging rules, provisions and writeoffs.
type FinanceArWriteoff struct {
}

// NewFinanceArWriteoff creates an empty receivable ledger.
func NewFinanceArWriteoff() *FinanceArWriteoff {
	return &FinanceArWriteoff{}
}

// Configure sets the writeoff threshold and the aging rules.
func (f *FinanceArWriteoff) Configure(thresholdDays int, rules []AgingRule) error {
	return errNotImplemented
}

// RegisterReceivable registers one open receivable.
func (f *FinanceArWriteoff) RegisterReceivable(r Receivable) (*Receivable, error) {
	return nil, errNotImplemented
}

// Receivable returns one receivable by id.
func (f *FinanceArWriteoff) Receivable(id string) (*Receivable, error) {
	return nil, errNotImplemented
}

// ComputeAging computes aging buckets for one customer on a given day.
func (f *FinanceArWriteoff) ComputeAging(customerID string, asOfDay int64) ([]AgingBucket, error) {
	return nil, errNotImplemented
}

// ExportAging exports the aging report for one customer.
func (f *FinanceArWriteoff) ExportAging(customerID string, asOfDay int64) (*AgingReport, error) {
	return nil, errNotImplemented
}

// AccrueProvision takes an idempotent provision snapshot for one period.
func (f *FinanceArWriteoff) AccrueProvision(period string, asOfDay int64) (*ProvisionRun, error) {
	return nil, errNotImplemented
}

// SubmitWriteoff opens a writeoff request for one receivable.
func (f *FinanceArWriteoff) SubmitWriteoff(receivableID, requestedBy, reason string, amountCents int64, atDay int64) (*WriteoffTicket, error) {
	return nil, errNotImplemented
}

// ApproveWriteoff approves a pending writeoff ticket.
func (f *FinanceArWriteoff) ApproveWriteoff(ticketID, approver string, atDay int64) (*WriteoffTicket, error) {
	return nil, errNotImplemented
}

// ExecuteWriteoff executes an approved writeoff ticket.
func (f *FinanceArWriteoff) ExecuteWriteoff(ticketID string, atDay int64) (*WriteoffArchive, error) {
	return nil, errNotImplemented
}

// RegisterPayment records a payment against one receivable.
func (f *FinanceArWriteoff) RegisterPayment(receivableID string, amountCents int64, atDay int64) (*RecoveryEntry, error) {
	return nil, errNotImplemented
}

// PostRecovery posts a pending recovery entry.
func (f *FinanceArWriteoff) PostRecovery(recoveryID string, atDay int64) (*RecoveryEntry, error) {
	return nil, errNotImplemented
}

// Archive returns the latest writeoff archive for one receivable.
func (f *FinanceArWriteoff) Archive(receivableID string) (*WriteoffArchive, error) {
	return nil, errNotImplemented
}

// Snapshot exports the complete receivable ledger.
func (f *FinanceArWriteoff) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the receivable ledger from a snapshot.
func (f *FinanceArWriteoff) Restore(data []byte) error {
	return errNotImplemented
}
