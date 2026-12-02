package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("marketing ticket transfer: not implemented")

var (
	ErrTicketNotFound        = errors.New("ticket not found")
	ErrTicketExists          = errors.New("ticket already exists")
	ErrEventNotFound         = errors.New("event not found")
	ErrNotCurrentHolder      = errors.New("holder is not the current holder")
	ErrTransferWindowClosed  = errors.New("transfer window closed")
	ErrTransferNotFound      = errors.New("transfer request not found")
	ErrTransferPending       = errors.New("transfer already in progress")
	ErrVerificationRequired  = errors.New("transferee verification required")
	ErrVerificationRejected  = errors.New("transferee verification rejected")
	ErrTransferLimitExceeded = errors.New("transfer limit exceeded")
	ErrTicketQuotaExceeded   = errors.New("event ticket quota exceeded")
	ErrTicketAdmitted        = errors.New("ticket already admitted")
	ErrTicketRefunded        = errors.New("ticket already refunded")
	ErrTicketVoided          = errors.New("ticket is void")
	ErrInvalidInput          = errors.New("invalid input")
)

// TicketStatus is the lifecycle state of an activity ticket.
type TicketStatus string

const (
	TicketSold         TicketStatus = "sold"
	TicketVerifying    TicketStatus = "verifying"
	TicketTransferred  TicketStatus = "transferred"
	TicketAdmitted     TicketStatus = "admitted"
	TicketRefunding    TicketStatus = "refunding"
	TicketRefunded     TicketStatus = "refunded"
	TicketVoidedStatus TicketStatus = "void"
)

// TransferStatus is the lifecycle state of a transfer request.
type TransferStatus string

const (
	TransferPending   TransferStatus = "pending"
	TransferVerified  TransferStatus = "verified"
	TransferRejected  TransferStatus = "rejected"
	TransferCommitted TransferStatus = "committed"
	TransferRevoked   TransferStatus = "revoked"
)

// HolderLink is one append-only link in a ticket holder chain.
type HolderLink struct {
	HolderID   string
	TransferID string
	AcquiredAt time.Time
	Verified   bool
	Active     bool
}

// TransferRequest records a holder change that still needs verification.
type TransferRequest struct {
	ID           string
	TicketID     string
	FromHolderID string
	ToHolderID   string
	Status       TransferStatus
	RequestedAt  time.Time
	VerifiedAt   time.Time
}

// RefundResult reports which holder received the refund and how many open
// transfer requests were revoked before the money moved.
type RefundResult struct {
	TicketID         string
	HolderID         string
	RevokedTransfers int
	RefundedAt       time.Time
}

// MarketingTicketTransfer owns tickets, holder chains, transfer requests and
// admission state for one event organizer account.
type MarketingTicketTransfer struct {
	mu                    sync.Mutex
	eventTicketLimit      int
	maxTransfersPerTicket int
	tickets               map[string]*ticketRecord
	events                map[string]*eventRecord
	requests              map[string]*TransferRequest
}

type ticketRecord struct {
	id            string
	eventID       string
	status        TicketStatus
	holderID      string
	transferCount int
	chain         []HolderLink
	admittedAt    time.Time
	refundedAt    time.Time
}

type eventRecord struct {
	id        string
	tickets   int
	windowSet bool
	start     time.Time
	end       time.Time
}

// NewMarketingTicketTransfer builds an empty ticket book. eventTicketLimit is
// the maximum number of tickets issued for one event and
// maxTransfersPerTicket caps how many completed transfers a single ticket may
// accumulate.
func NewMarketingTicketTransfer(eventTicketLimit, maxTransfersPerTicket int) *MarketingTicketTransfer {
	return &MarketingTicketTransfer{
		eventTicketLimit:      eventTicketLimit,
		maxTransfersPerTicket: maxTransfersPerTicket,
		tickets:               make(map[string]*ticketRecord),
		events:                make(map[string]*eventRecord),
		requests:              make(map[string]*TransferRequest),
	}
}

// IssueTicket puts a named ticket on sale for eventID and registers holderID as
// the first and only current holder.
func (m *MarketingTicketTransfer) IssueTicket(ticketID, eventID, holderID string, at time.Time) error {
	return errNotImplemented
}

// SetTransferWindow limits holder changes for an event to the given interval.
func (m *MarketingTicketTransfer) SetTransferWindow(eventID string, start, end time.Time) error {
	return errNotImplemented
}

// StartTransfer opens a transfer request from the current holder to
// toHolderID and returns the request identifier.
func (m *MarketingTicketTransfer) StartTransfer(ticketID, fromHolderID, toHolderID string, at time.Time) (string, error) {
	return "", errNotImplemented
}

// VerifyTransferee records the real-name verification outcome for a transfer
// request.
func (m *MarketingTicketTransfer) VerifyTransferee(ticketID, requestID string, passed bool, at time.Time) error {
	return errNotImplemented
}

// CommitTransfer switches the current holder after a successful verification.
func (m *MarketingTicketTransfer) CommitTransfer(ticketID, requestID string, at time.Time) error {
	return errNotImplemented
}

// Admit validates the holder at the gate and marks the ticket as used.
func (m *MarketingTicketTransfer) Admit(ticketID, holderID string, at time.Time) error {
	return errNotImplemented
}

// Refund returns the ticket price to the current holder after revoking every
// unfinished transfer request.
func (m *MarketingTicketTransfer) Refund(ticketID, holderID string, at time.Time) (RefundResult, error) {
	return RefundResult{}, errNotImplemented
}

// HolderChain returns the append-only chain, oldest first.
func (m *MarketingTicketTransfer) HolderChain(ticketID string) ([]HolderLink, error) {
	return nil, errNotImplemented
}

// Status returns the ticket lifecycle state.
func (m *MarketingTicketTransfer) Status(ticketID string) (TicketStatus, error) {
	return "", errNotImplemented
}

// PendingTransfers lists transfer requests that are not finished yet.
func (m *MarketingTicketTransfer) PendingTransfers(ticketID string) ([]TransferRequest, error) {
	return nil, errNotImplemented
}

// Transfer returns one transfer request by identifier.
func (m *MarketingTicketTransfer) Transfer(ticketID, requestID string) (TransferRequest, error) {
	return TransferRequest{}, errNotImplemented
}

// CancelEvent voids all remaining tickets of an event after revoking open
// transfer requests.
func (m *MarketingTicketTransfer) CancelEvent(eventID string, at time.Time) (int, error) {
	return 0, errNotImplemented
}

// TicketCount returns how many tickets have been issued for an event.
func (m *MarketingTicketTransfer) TicketCount(eventID string) (int, error) {
	return 0, errNotImplemented
}
