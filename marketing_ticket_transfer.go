package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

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
	ErrTransferCooldown      = errors.New("transfer re-apply cooldown active")
)

// TransferReapplyCooldown is the minimum gap after a rejected real-name
// verification before the same ticket may open another transfer request.
const TransferReapplyCooldown = 10 * time.Minute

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
	requestSeq            int
	tickets               map[string]*ticketRecord
	events                map[string]*eventRecord
	requests              map[string]*TransferRequest
}

type ticketRecord struct {
	id             string
	eventID        string
	status         TicketStatus
	holderID       string
	transferCount  int
	chain          []HolderLink
	admittedAt     time.Time
	refundedAt     time.Time
	lastRejectedAt time.Time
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
// the first and only current holder. The genesis chain link is born active and
// verified; the chain is append-only and never trimmed.
func (m *MarketingTicketTransfer) IssueTicket(ticketID, eventID, holderID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ticketID == "" || eventID == "" || holderID == "" {
		return ErrInvalidInput
	}
	if m.tickets[ticketID] != nil {
		return ErrTicketExists
	}
	event := m.events[eventID]
	if event == nil {
		event = &eventRecord{id: eventID}
		m.events[eventID] = event
	}
	if event.tickets >= m.eventTicketLimit {
		return ErrTicketQuotaExceeded
	}

	m.tickets[ticketID] = &ticketRecord{
		id:       ticketID,
		eventID:  eventID,
		status:   TicketSold,
		holderID: holderID,
		chain: []HolderLink{{
			HolderID:   holderID,
			TransferID: "",
			AcquiredAt: at,
			Verified:   true,
			Active:     true,
		}},
	}
	event.tickets++
	return nil
}

// SetTransferWindow limits holder changes for an event to the given interval.
// A half-open interval [start, end) is used; once configured, registrations
// outside it are rejected.
func (m *MarketingTicketTransfer) SetTransferWindow(eventID string, start, end time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if eventID == "" || start.IsZero() || end.IsZero() || !end.After(start) {
		return ErrInvalidInput
	}
	event := m.events[eventID]
	if event == nil {
		event = &eventRecord{id: eventID}
		m.events[eventID] = event
	}
	event.windowSet = true
	event.start = start
	event.end = end
	return nil
}

// StartTransfer opens a transfer request from the current holder to
// toHolderID and returns the request identifier. Only the current holder may
// register a transfer, the event window must be open, and a ticket may have
// at most one unfinished request at a time.
func (m *MarketingTicketTransfer) StartTransfer(ticketID, fromHolderID, toHolderID string, at time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ticketID == "" || fromHolderID == "" || toHolderID == "" {
		return "", ErrInvalidInput
	}
	ticket, err := m.ticketLocked(ticketID)
	if err != nil {
		return "", err
	}
	switch ticket.status {
	case TicketRefunded:
		return "", ErrTicketRefunded
	case TicketVoidedStatus:
		return "", ErrTicketVoided
	case TicketAdmitted:
		return "", ErrTicketAdmitted
	}

	if fromHolderID != currentHolderLocked(ticket) {
		return "", ErrNotCurrentHolder
	}
	if event := m.events[ticket.eventID]; event != nil && event.windowSet {
		if at.Before(event.start) || !at.Before(event.end) {
			return "", ErrTransferWindowClosed
		}
	}
	if open := m.openRequestsLocked(ticketID); len(open) > 0 {
		return "", ErrTransferPending
	}
	if !ticket.lastRejectedAt.IsZero() && at.Before(ticket.lastRejectedAt.Add(TransferReapplyCooldown)) {
		return "", ErrTransferCooldown
	}
	if ticket.transferCount >= m.maxTransfersPerTicket {
		return "", ErrTransferLimitExceeded
	}

	m.requestSeq++
	requestID := fmt.Sprintf("TRF-%06d", m.requestSeq)
	m.requests[requestID] = &TransferRequest{
		ID:           requestID,
		TicketID:     ticketID,
		FromHolderID: fromHolderID,
		ToHolderID:   toHolderID,
		Status:       TransferPending,
		RequestedAt:  at,
	}
	ticket.status = TicketVerifying
	return requestID, nil
}

// VerifyTransferee records the real-name verification outcome for a transfer
// request. A rejection finishes the request, returns the ticket to the
// transferable sold state, starts the re-apply cooldown and adds no chain link;
// the sentinel ErrVerificationRejected is returned so callers can branch on it.
func (m *MarketingTicketTransfer) VerifyTransferee(ticketID, requestID string, passed bool, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ticketID == "" || requestID == "" {
		return ErrInvalidInput
	}
	request := m.requests[requestID]
	if request == nil || request.TicketID != ticketID {
		return ErrTransferNotFound
	}
	ticket, err := m.ticketLocked(ticketID)
	if err != nil {
		return err
	}
	switch ticket.status {
	case TicketRefunded:
		return ErrTicketRefunded
	case TicketVoidedStatus:
		return ErrTicketVoided
	case TicketAdmitted:
		return ErrTicketAdmitted
	}

	switch request.Status {
	case TransferPending, TransferVerified:
		request.VerifiedAt = at
		if passed {
			request.Status = TransferVerified
			return nil
		}
		request.Status = TransferRejected
		ticket.status = TicketSold
		ticket.lastRejectedAt = at
		return ErrVerificationRejected
	case TransferRejected:
		if !passed {
			return ErrVerificationRejected
		}
		return ErrTransferPending
	case TransferCommitted, TransferRevoked:
		if request.Status == TransferRevoked {
			return ErrTransferNotFound
		}
		return ErrTransferPending
	default:
		return ErrTransferPending
	}
}

// CommitTransfer switches the current holder after a successful verification.
// The previous active link is marked inactive and one new verified active
// link is appended; the holder, chain, transfer count and request status move
// in the same critical section.
func (m *MarketingTicketTransfer) CommitTransfer(ticketID, requestID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	request := m.requests[requestID]
	if request == nil || request.TicketID != ticketID {
		return ErrTransferNotFound
	}
	ticket, err := m.ticketLocked(ticketID)
	if err != nil {
		return err
	}
	switch ticket.status {
	case TicketRefunded:
		return ErrTicketRefunded
	case TicketVoidedStatus:
		return ErrTicketVoided
	case TicketAdmitted:
		return ErrTicketAdmitted
	}

	switch request.Status {
	case TransferCommitted:
		return nil
	case TransferPending:
		return ErrVerificationRequired
	case TransferRejected:
		return ErrVerificationRejected
	case TransferRevoked:
		return ErrTransferNotFound
	case TransferVerified:
	default:
		return ErrTransferPending
	}

	if ticket.transferCount >= m.maxTransfersPerTicket {
		return ErrTransferLimitExceeded
	}
	if request.FromHolderID != currentHolderLocked(ticket) {
		return ErrNotCurrentHolder
	}

	for index := range ticket.chain {
		ticket.chain[index].Active = false
	}
	ticket.chain = append(ticket.chain, HolderLink{
		HolderID:   request.ToHolderID,
		TransferID: request.ID,
		AcquiredAt: at,
		Verified:   true,
		Active:     true,
	})
	ticket.holderID = request.ToHolderID
	ticket.transferCount++
	ticket.status = TicketTransferred
	request.Status = TransferCommitted
	return nil
}

// Admit validates the holder at the gate and marks the ticket as used. Only the
// current chain holder may enter; while a transfer is still being verified the
// original holder remains the current holder and may still be admitted.
func (m *MarketingTicketTransfer) Admit(ticketID, holderID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	ticket, err := m.ticketLocked(ticketID)
	if err != nil {
		return err
	}
	switch ticket.status {
	case TicketRefunded:
		return ErrTicketRefunded
	case TicketVoidedStatus:
		return ErrTicketVoided
	case TicketAdmitted:
		return ErrTicketAdmitted
	}
	if holderID != currentHolderLocked(ticket) {
		return ErrNotCurrentHolder
	}

	ticket.status = TicketAdmitted
	ticket.admittedAt = at
	return nil
}

// Refund returns the ticket price to the current chain holder after revoking
// every unfinished transfer request. The revoked request count is reported in
// the result; no chain link is removed and the refund destination stays the
// active chain holder.
func (m *MarketingTicketTransfer) Refund(ticketID, holderID string, at time.Time) (RefundResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ticket, err := m.ticketLocked(ticketID)
	if err != nil {
		return RefundResult{}, err
	}
	switch ticket.status {
	case TicketRefunded:
		return RefundResult{}, ErrTicketRefunded
	case TicketVoidedStatus:
		return RefundResult{}, ErrTicketVoided
	case TicketAdmitted:
		return RefundResult{}, ErrTicketAdmitted
	}
	currentHolder := currentHolderLocked(ticket)
	if holderID != currentHolder {
		return RefundResult{}, ErrNotCurrentHolder
	}

	open := m.openRequestsLocked(ticketID)
	for _, request := range open {
		request.Status = TransferRevoked
	}

	ticket.status = TicketRefunded
	ticket.refundedAt = at
	return RefundResult{
		TicketID:         ticketID,
		HolderID:         currentHolder,
		RevokedTransfers: len(open),
		RefundedAt:       at,
	}, nil
}

// HolderChain returns the append-only chain, oldest first, as an independent
// snapshot. Historical links keep their holder, source transfer id, acquisition
// time and verification outcome; only the Active marker moves as links are
// superseded.
func (m *MarketingTicketTransfer) HolderChain(ticketID string) ([]HolderLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ticket, err := m.ticketLocked(ticketID)
	if err != nil {
		return nil, err
	}
	chain := make([]HolderLink, len(ticket.chain))
	copy(chain, ticket.chain)
	return chain, nil
}

// Status returns the ticket lifecycle state.
func (m *MarketingTicketTransfer) Status(ticketID string) (TicketStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ticket, err := m.ticketLocked(ticketID)
	if err != nil {
		return "", err
	}
	return ticket.status, nil
}

// PendingTransfers lists transfer requests that are not finished yet
// (pending verification or verified awaiting commit), ordered by request time
// and then request id.
func (m *MarketingTicketTransfer) PendingTransfers(ticketID string) ([]TransferRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := m.ticketLocked(ticketID); err != nil {
		return nil, err
	}
	open := m.openRequestsLocked(ticketID)
	pending := make([]TransferRequest, 0, len(open))
	for _, request := range open {
		pending = append(pending, *request)
	}
	return pending, nil
}

// Transfer returns one transfer request by identifier.
func (m *MarketingTicketTransfer) Transfer(ticketID, requestID string) (TransferRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	request := m.requests[requestID]
	if request == nil || request.TicketID != ticketID {
		return TransferRequest{}, ErrTransferNotFound
	}
	return *request, nil
}

// CancelEvent voids every still-active ticket of an event and revokes the
// unfinished transfer requests attached to them. Admitted and refunded tickets
// are left untouched. It returns the number of tickets voided. The issued
// ticket count is never released, so the event quota stays consumed.
func (m *MarketingTicketTransfer) CancelEvent(eventID string, at time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	event := m.events[eventID]
	if event == nil {
		return 0, ErrEventNotFound
	}

	voided := 0
	for _, ticket := range m.tickets {
		if ticket.eventID != eventID {
			continue
		}
		switch ticket.status {
		case TicketAdmitted, TicketRefunded, TicketVoidedStatus:
			continue
		}
		for _, request := range m.openRequestsLocked(ticket.id) {
			request.Status = TransferRevoked
		}
		ticket.status = TicketVoidedStatus
		voided++
	}
	return voided, nil
}

// TicketCount returns how many tickets have been issued for an event. Voiding
// or refunding tickets does not release the quota.
func (m *MarketingTicketTransfer) TicketCount(eventID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	event := m.events[eventID]
	if event == nil {
		return 0, ErrEventNotFound
	}
	return event.tickets, nil
}

// ticketLocked returns the ticket record for ticketID. The caller must hold m.mu.
func (m *MarketingTicketTransfer) ticketLocked(ticketID string) (*ticketRecord, error) {
	ticket := m.tickets[ticketID]
	if ticket == nil {
		return nil, ErrTicketNotFound
	}
	return ticket, nil
}

// currentHolderLocked returns the holder of the single active chain link.
// Admission and refund authorization read only the chain, never a cached copy.
// The caller must hold m.mu.
func currentHolderLocked(ticket *ticketRecord) string {
	for index := len(ticket.chain) - 1; index >= 0; index-- {
		if ticket.chain[index].Active {
			return ticket.chain[index].HolderID
		}
	}
	return ticket.holderID
}

// openRequestsLocked returns the unfinished requests of a ticket in stable
// order. The caller must hold m.mu.
func (m *MarketingTicketTransfer) openRequestsLocked(ticketID string) []*TransferRequest {
	open := make([]*TransferRequest, 0)
	for _, request := range m.requests {
		if request.TicketID != ticketID {
			continue
		}
		if request.Status == TransferPending || request.Status == TransferVerified {
			open = append(open, request)
		}
	}
	sort.Slice(open, func(i, j int) bool {
		if open[i].RequestedAt.Equal(open[j].RequestedAt) {
			return open[i].ID < open[j].ID
		}
		return open[i].RequestedAt.Before(open[j].RequestedAt)
	})
	return open
}
