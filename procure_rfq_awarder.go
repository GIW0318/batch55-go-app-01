package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrRfqNotFound        = errors.New("rfq not found")
	ErrRfqExists          = errors.New("rfq already exists")
	ErrRfqNotOpen         = errors.New("rfq is not open")
	ErrRfqNotClosed       = errors.New("rfq is not closed")
	ErrRfqCancelled       = errors.New("rfq cancelled")
	ErrSupplierLimit      = errors.New("supplier limit exceeded")
	ErrSupplierNotInvited = errors.New("supplier not invited")
	ErrLineNotFound       = errors.New("rfq line not found")
	ErrLineAlreadyAwarded = errors.New("rfq line already awarded")
	ErrBidNotFound        = errors.New("bid not found")
	ErrBidExists          = errors.New("bid already exists")
	ErrBidLate            = errors.New("bid arrived after the deadline")
	ErrInvalidAmount      = errors.New("invalid bid amount")
	ErrInvalidLine        = errors.New("invalid rfq line")
	ErrAwardNotAllowed    = errors.New("award not allowed")
	ErrBadSnapshot        = errors.New("malformed rfq snapshot")
)

// MaxSuppliers caps the invited suppliers of one rfq.
const MaxSuppliers = 50

// RfqState is the lifecycle state of one request for quotation.
type RfqState string

// BidState is the lifecycle state of one supplier bid version.
type BidState string

const (
	RfqStateDraft     RfqState = "draft"
	RfqStateOpen      RfqState = "open"
	RfqStateClosed    RfqState = "closed"
	RfqStateAwarded   RfqState = "awarded"
	RfqStateCancelled RfqState = "cancelled"
)

const (
	BidStateSubmitted  BidState = "submitted"
	BidStateSuperseded BidState = "superseded"
	BidStateLate       BidState = "late"
)

// RfqLine is one independently awarded line of an rfq.
type RfqLine struct {
	LineID      string
	Description string
	Quantity    int
}

// RfqView is the exported view of one request for quotation.
type RfqView struct {
	RfqID     string
	Title     string
	State     RfqState
	Deadline  time.Time
	Lines     []RfqLine
	Suppliers []string
}

// BidView is one immutable version of a supplier bid.
type BidView struct {
	RfqID       string
	Supplier    string
	LineID      string
	Amount      int64
	Version     int
	State       BidState
	SubmittedAt time.Time
}

// LineComparison is the opened comparison of one rfq line.
type LineComparison struct {
	RfqID     string
	LineID    string
	Bids      []BidView
	AwardedTo string
}

// AwardRecord is one line award decision.
type AwardRecord struct {
	RfqID     string
	LineID    string
	Supplier  string
	Amount    int64
	Version   int
	AwardedAt time.Time
}

// ProcureRfqAwarder owns rfqs, sealed bids and line awards.
type ProcureRfqAwarder struct {
}

// NewProcureRfqAwarder builds an empty rfq service.
func NewProcureRfqAwarder() *ProcureRfqAwarder {
	return &ProcureRfqAwarder{}
}

// CreateRfq creates one draft rfq with its independently awarded lines.
func (a *ProcureRfqAwarder) CreateRfq(rfqID, title string, lines []RfqLine, deadline time.Time) (RfqView, error) {
	return RfqView{}, errNotImplemented
}

// OpenRfq moves one draft rfq into the open state.
func (a *ProcureRfqAwarder) OpenRfq(rfqID string) (RfqView, error) {
	return RfqView{}, errNotImplemented
}

// InviteSuppliers adds suppliers to one draft or open rfq.
func (a *ProcureRfqAwarder) InviteSuppliers(rfqID string, suppliers []string) error {
	return errNotImplemented
}

// SubmitBid records the first bid of one supplier on one line.
func (a *ProcureRfqAwarder) SubmitBid(rfqID, supplier, lineID string, amount int64, at time.Time) (BidView, error) {
	return BidView{}, errNotImplemented
}

// ModifyBid records a new version of one supplier bid.
func (a *ProcureRfqAwarder) ModifyBid(rfqID, supplier, lineID string, amount int64, at time.Time) (BidView, error) {
	return BidView{}, errNotImplemented
}

// CloseRfq closes bidding and opens the comparison.
func (a *ProcureRfqAwarder) CloseRfq(rfqID string, at time.Time) (RfqView, error) {
	return RfqView{}, errNotImplemented
}

// OpenComparison returns per-line bids after the rfq is closed.
func (a *ProcureRfqAwarder) OpenComparison(rfqID string) ([]LineComparison, error) {
	return nil, errNotImplemented
}

// AwardLine awards one line to one supplier with an active bid.
func (a *ProcureRfqAwarder) AwardLine(rfqID, lineID, supplier string, at time.Time) (AwardRecord, error) {
	return AwardRecord{}, errNotImplemented
}

// CancelRfq cancels an rfq that has not been awarded.
func (a *ProcureRfqAwarder) CancelRfq(rfqID string) error {
	return errNotImplemented
}

// SupplierBids returns the latest bids of one supplier on one rfq.
func (a *ProcureRfqAwarder) SupplierBids(rfqID, supplier string) ([]BidView, error) {
	return nil, errNotImplemented
}

// BidHistory returns every version of one supplier bid on one line.
func (a *ProcureRfqAwarder) BidHistory(rfqID, supplier, lineID string) ([]BidView, error) {
	return nil, errNotImplemented
}

// LateBids returns bids received after the rfq deadline.
func (a *ProcureRfqAwarder) LateBids(rfqID string) []BidView {
	return nil
}

// Awards returns the line awards of one rfq in award order.
func (a *ProcureRfqAwarder) Awards(rfqID string) []AwardRecord {
	return nil
}

// Rfq returns a copy of one rfq.
func (a *ProcureRfqAwarder) Rfq(rfqID string) (RfqView, bool) {
	return RfqView{}, false
}

// Snapshot serialises rfqs, bid versions and awards.
func (a *ProcureRfqAwarder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (a *ProcureRfqAwarder) Restore(data []byte) error {
	return errNotImplemented
}
