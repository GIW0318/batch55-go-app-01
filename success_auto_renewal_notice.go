package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidContract   = errors.New("invalid renewal contract")
	ErrContractExists    = errors.New("renewal contract already registered")
	ErrContractNotFound  = errors.New("renewal contract not found")
	ErrInvalidTimeZone   = errors.New("invalid contract time zone")
	ErrInvalidCycle      = errors.New("invalid renewal cycle")
	ErrNoticeExists      = errors.New("renewal notice already scheduled for this contract and cycle")
	ErrNoticeNotFound    = errors.New("renewal notice not found")
	ErrNoticeNotSent     = errors.New("renewal notice has not been sent")
	ErrNoticeAlreadySent = errors.New("renewal notice already sent")
	ErrNoticeState       = errors.New("renewal notice is in an unexpected state")
	ErrOptOutNotFound    = errors.New("opt-out request not found")
	ErrOptOutNotDeferred = errors.New("opt-out request is not deferred to the next cycle")
	ErrWindowOpen        = errors.New("opt-out window is still open")
	ErrResultNotFound    = errors.New("renewal result not found")
	ErrNotRenewed        = errors.New("renewal has not been executed")
	ErrBadSnapshot       = errors.New("malformed renewal snapshot")
)

// Renewal notice states.
const (
	NoticeStatePending  = "pending"
	NoticeStateSent     = "sent"
	NoticeStateRenewed  = "renewed"
	NoticeStateOptedOut = "opted_out"
)

// Opt-out request states.
const (
	OptOutStateEffective = "effective"
	OptOutStateDeferred  = "deferred"
)

// Renewal outcomes.
const (
	OutcomeRenewed  = "renewed"
	OutcomeOptedOut = "opted_out"
)

// ReasonPriceUndisclosed marks a renewal billed at the old price because the
// new price was never disclosed in the notice.
const ReasonPriceUndisclosed = "price_undisclosed"

// RenewalContract is one auto-renewing contract.
type RenewalContract struct {
	ID                string
	CustomerID        string
	TimeZone          string
	CurrentPriceCents int64
	RenewalAt         time.Time
}

// RenewalNotice is the single renewal notice of one contract and cycle.
type RenewalNotice struct {
	ID               string
	ContractID       string
	Cycle            string
	OldPriceCents    int64
	NewPriceCents    int64
	ListedPriceCents int64
	PriceDisclosed   bool
	IssuedAt         time.Time
	OptOutDeadline   time.Time
	State            string
}

// OptOutRequest is one opt-out submission of a contract and cycle.
type OptOutRequest struct {
	ID          string
	ContractID  string
	Cycle       string
	SubmittedAt time.Time
	State       string
	TargetCycle string
}

// RenewalResult is the renewal or opt-out outcome of one contract and cycle.
type RenewalResult struct {
	ContractID       string
	Cycle            string
	Outcome          string
	BilledPriceCents int64
	NextCycleRenewal bool
}

// PriceExplanation explains the billed price of one renewal result.
type PriceExplanation struct {
	ContractID       string
	Cycle            string
	BilledPriceCents int64
	ListedPriceCents int64
	Disclosed        bool
	Reason           string
}

// SuccessAutoRenewalNotice owns renewal notices, opt-out requests and renewal
// outcomes.
type SuccessAutoRenewalNotice struct {
	mu        sync.Mutex
	contracts map[string]*RenewalContract
	notices   map[string]*RenewalNotice
	optouts   map[string]*OptOutRequest
	results   map[string]*RenewalResult
	seq       int
}

// NewSuccessAutoRenewalNotice builds an empty auto-renewal module.
func NewSuccessAutoRenewalNotice() *SuccessAutoRenewalNotice {
	return &SuccessAutoRenewalNotice{
		contracts: make(map[string]*RenewalContract),
		notices:   make(map[string]*RenewalNotice),
		optouts:   make(map[string]*OptOutRequest),
		results:   make(map[string]*RenewalResult),
	}
}

// AddContract registers one auto-renewing contract.
func (m *SuccessAutoRenewalNotice) AddContract(c RenewalContract) error {
	return errNotImplemented
}

// Contract returns one registered contract.
func (m *SuccessAutoRenewalNotice) Contract(contractID string) (RenewalContract, bool) {
	return RenewalContract{}, false
}

// ReviseContract changes the price that the next unscheduled cycle will use.
func (m *SuccessAutoRenewalNotice) ReviseContract(contractID string, newPriceCents int64, at time.Time) error {
	return errNotImplemented
}

// TransferContract moves one contract to another customer without moving its
// renewal notices.
func (m *SuccessAutoRenewalNotice) TransferContract(contractID, newCustomerID string) error {
	return errNotImplemented
}

// ScheduleNotice creates the single renewal notice of one contract and cycle.
func (m *SuccessAutoRenewalNotice) ScheduleNotice(contractID, cycle string, newPriceCents int64, disclose bool, at time.Time) (RenewalNotice, error) {
	return RenewalNotice{}, errNotImplemented
}

// SendNotice sends the notice and opens the opt-out window.
func (m *SuccessAutoRenewalNotice) SendNotice(contractID, cycle string, at time.Time) error {
	return errNotImplemented
}

// SubmitOptOut records the opt-out request of one contract and cycle.
func (m *SuccessAutoRenewalNotice) SubmitOptOut(contractID, cycle string, at time.Time) (OptOutRequest, error) {
	return OptOutRequest{}, errNotImplemented
}

// DeferOptOut returns the next-cycle deferral of one late opt-out request.
func (m *SuccessAutoRenewalNotice) DeferOptOut(contractID, cycle string) (OptOutRequest, error) {
	return OptOutRequest{}, errNotImplemented
}

// Renew executes the renewal of one contract and cycle.
func (m *SuccessAutoRenewalNotice) Renew(contractID, cycle string, at time.Time) (RenewalResult, error) {
	return RenewalResult{}, errNotImplemented
}

// ExplainPrice returns the billed and listed prices of one renewal result.
func (m *SuccessAutoRenewalNotice) ExplainPrice(contractID, cycle string) (PriceExplanation, error) {
	return PriceExplanation{}, errNotImplemented
}

// Result returns the current outcome or notice state of one contract and cycle.
func (m *SuccessAutoRenewalNotice) Result(contractID, cycle string) (string, error) {
	return "", errNotImplemented
}

// Notice returns the renewal notice of one contract and cycle.
func (m *SuccessAutoRenewalNotice) Notice(contractID, cycle string) (RenewalNotice, bool) {
	return RenewalNotice{}, false
}

// OptOut returns the opt-out request of one contract and cycle.
func (m *SuccessAutoRenewalNotice) OptOut(contractID, cycle string) (OptOutRequest, bool) {
	return OptOutRequest{}, false
}

// OptOuts returns all opt-out requests in registration order.
func (m *SuccessAutoRenewalNotice) OptOuts() []OptOutRequest {
	return nil
}

// Snapshot serialises contracts, notices, opt-outs and renewal results.
func (m *SuccessAutoRenewalNotice) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (m *SuccessAutoRenewalNotice) Restore(data []byte) error {
	return errNotImplemented
}
