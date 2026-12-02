package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

var (
	ErrInvalidEventID  = errors.New("invalid event id")
	ErrInvalidWaiterID = errors.New("invalid waiter id")
	ErrInvalidOfferID  = errors.New("invalid offer id")
	ErrEventClosed     = errors.New("event is closed")
	ErrWaitlistFull    = errors.New("waitlist capacity reached")
	ErrNotQueued       = errors.New("no queued waiter")
	ErrNoSeatReleased  = errors.New("no released seat pending")
	ErrOfferActive     = errors.New("an active purchase offer already exists")
	ErrOfferNotFound   = errors.New("purchase offer not found")
	ErrOfferState      = errors.New("purchase offer state conflict")
	ErrOfferExpired    = errors.New("purchase offer expired")
	ErrOfferNotDue     = errors.New("purchase offer deadline not reached")
	ErrBadSnapshot     = errors.New("malformed waitlist snapshot")
)

// Entry states of one waitlist member.
const (
	EntryStateQueued    = "queued"
	EntryStateOffered   = "offered"
	EntryStatePurchased = "purchased"
	EntryStateAbandoned = "abandoned"
	EntryStateExpired   = "expired"
)

// Purchase offer states.
const (
	OfferStateIssued    = "issued"
	OfferStateRedeemed  = "redeemed"
	OfferStateAbandoned = "abandoned"
	OfferStateExpired   = "expired"
)

// WaitlistConfig carries the fixed waitlist budgets of one module.
type WaitlistConfig struct {
	MaxEntriesPerEvent int
	OfferTTL           time.Duration
}

// WaitlistEntry is one member of an event waitlist.
type WaitlistEntry struct {
	EventID  string
	WaiterID string
	JoinSeq  int
	State    string
	JoinedAt time.Time
	OfferID  string
}

// PurchaseOffer is a time limited right to buy one released seat.
type PurchaseOffer struct {
	OfferID   string
	EventID   string
	WaiterID  string
	JoinSeq   int
	State     string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// SeatRelease reports the outcome of releasing one seat.
type SeatRelease struct {
	EventID        string
	AvailableSeats int
	Offer          *PurchaseOffer
}

// OfferResolution reports how an offer ended and which offer follows it.
type OfferResolution struct {
	EventID string
	OfferID string
	State   string
	Next    *PurchaseOffer
}

// RedeemResult pairs the redeemed offer with the purchased entry.
type RedeemResult struct {
	Offer PurchaseOffer
	Entry WaitlistEntry
}

// PositionInfo is the current queue position of one waiter.
type PositionInfo struct {
	EventID  string
	WaiterID string
	Position int
	State    string
}

// CancelReport summarises the cleanup of one cancelled event.
type CancelReport struct {
	EventID        string
	ExpiredEntries int
	RevokedOffers  int
}

// MarketingEventWaitlist owns the waitlists and purchase offers of events.
type MarketingEventWaitlist struct {
	cfg WaitlistConfig
	now time.Time
}

// NewMarketingEventWaitlist builds an empty waitlist module.
func NewMarketingEventWaitlist(cfg WaitlistConfig) *MarketingEventWaitlist {
	return &MarketingEventWaitlist{cfg: cfg}
}

// Config returns the waitlist budgets.
func (w *MarketingEventWaitlist) Config() WaitlistConfig {
	return w.cfg
}

// SetNow moves the clock used for offer deadlines and expiry work.
func (w *MarketingEventWaitlist) SetNow(now time.Time) {
}

// Join appends a waiter to the event queue or returns the existing entry.
func (w *MarketingEventWaitlist) Join(eventID, waiterID string) (WaitlistEntry, error) {
	return WaitlistEntry{}, errNotImplemented
}

// ReleaseSeat releases one seat and offers it to the queue head when possible.
func (w *MarketingEventWaitlist) ReleaseSeat(eventID string) (SeatRelease, error) {
	return SeatRelease{}, errNotImplemented
}

// OfferNext issues the pending released seat to the queue head.
func (w *MarketingEventWaitlist) OfferNext(eventID string) (PurchaseOffer, error) {
	return PurchaseOffer{}, errNotImplemented
}

// RedeemOffer marks a valid purchase offer as used.
func (w *MarketingEventWaitlist) RedeemOffer(eventID, offerID string) (RedeemResult, error) {
	return RedeemResult{}, errNotImplemented
}

// AbandonOffer gives up an issued purchase offer and shifts the seat onward.
func (w *MarketingEventWaitlist) AbandonOffer(eventID, offerID string) (OfferResolution, error) {
	return OfferResolution{}, errNotImplemented
}

// ExpireOffer expires an offer whose deadline has passed.
func (w *MarketingEventWaitlist) ExpireOffer(eventID, offerID string) (OfferResolution, error) {
	return OfferResolution{}, errNotImplemented
}

// ExpireOffers expires every offer whose deadline has passed.
func (w *MarketingEventWaitlist) ExpireOffers(now time.Time) (int, error) {
	return 0, errNotImplemented
}

// Position returns the one based queue position of a waiter.
func (w *MarketingEventWaitlist) Position(eventID, waiterID string) (PositionInfo, bool) {
	return PositionInfo{}, false
}

// Waitlist returns the entries of an event in join order.
func (w *MarketingEventWaitlist) Waitlist(eventID string) []WaitlistEntry {
	return nil
}

// Offer returns one purchase offer by identifier.
func (w *MarketingEventWaitlist) Offer(eventID, offerID string) (PurchaseOffer, bool) {
	return PurchaseOffer{}, false
}

// Offers returns the purchase offers of an event in issue order.
func (w *MarketingEventWaitlist) Offers(eventID string) []PurchaseOffer {
	return nil
}

// ActiveOffer returns the single active offer of an event, if any.
func (w *MarketingEventWaitlist) ActiveOffer(eventID string) (PurchaseOffer, bool) {
	return PurchaseOffer{}, false
}

// AvailableSeats returns the released seats still waiting for an offer.
func (w *MarketingEventWaitlist) AvailableSeats(eventID string) (int, bool) {
	return 0, false
}

// CancelEvent clears the queue, offers and seats of a cancelled event.
func (w *MarketingEventWaitlist) CancelEvent(eventID string) (CancelReport, error) {
	return CancelReport{}, errNotImplemented
}

// Snapshot serialises the module state for recovery.
func (w *MarketingEventWaitlist) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module state with a snapshot payload.
func (w *MarketingEventWaitlist) Restore(data []byte) error {
	return errNotImplemented
}
