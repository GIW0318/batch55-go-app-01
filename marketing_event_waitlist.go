package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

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

type waitlistEvent struct {
	id            string
	entries       []*WaitlistEntry
	byWaiter      map[string]*WaitlistEntry
	nextJoinSeq   int
	pendingSeats  int
	offers        []*PurchaseOffer
	byOffer       map[string]*PurchaseOffer
	activeOfferID string
	closed        bool
}

// MarketingEventWaitlist owns the waitlists and purchase offers of events.
type MarketingEventWaitlist struct {
	cfg          WaitlistConfig
	mu           sync.Mutex
	now          time.Time
	events       map[string]*waitlistEvent
	nextOfferSeq int
}

// NewMarketingEventWaitlist builds an empty waitlist module.
func NewMarketingEventWaitlist(cfg WaitlistConfig) *MarketingEventWaitlist {
	return &MarketingEventWaitlist{
		cfg:          cfg,
		events:       make(map[string]*waitlistEvent),
		nextOfferSeq: 1,
	}
}

// Config returns the waitlist budgets.
func (w *MarketingEventWaitlist) Config() WaitlistConfig {
	return w.cfg
}

// SetNow moves the clock used for offer deadlines and expiry work.
func (w *MarketingEventWaitlist) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

// Join appends a waiter to the event queue or returns the existing entry.
func (w *MarketingEventWaitlist) Join(eventID, waiterID string) (WaitlistEntry, error) {
	if !validID(eventID) {
		return WaitlistEntry{}, ErrInvalidEventID
	}
	if !validID(waiterID) {
		return WaitlistEntry{}, ErrInvalidWaiterID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.eventLocked(eventID)
	if ev.closed {
		return WaitlistEntry{}, ErrEventClosed
	}
	if entry := ev.byWaiter[waiterID]; entry != nil {
		return copyEntry(entry), nil
	}
	if len(ev.entries) >= w.cfg.MaxEntriesPerEvent {
		return WaitlistEntry{}, ErrWaitlistFull
	}

	seq := ev.nextJoinSeq
	if seq < 1 {
		seq = 1
	}
	entry := &WaitlistEntry{
		EventID:  eventID,
		WaiterID: waiterID,
		JoinSeq:  seq,
		State:    EntryStateQueued,
		JoinedAt: w.now,
	}
	ev.nextJoinSeq = seq + 1
	ev.entries = append(ev.entries, entry)
	ev.byWaiter[waiterID] = entry
	return copyEntry(entry), nil
}

// ReleaseSeat releases one seat and offers it to the queue head when possible.
func (w *MarketingEventWaitlist) ReleaseSeat(eventID string) (SeatRelease, error) {
	if !validID(eventID) {
		return SeatRelease{}, ErrInvalidEventID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.eventLocked(eventID)
	if ev.closed {
		return SeatRelease{}, ErrEventClosed
	}
	ev.pendingSeats++

	offer := w.issueNextLocked(ev, w.now)
	offerCopy := copyOfferValue(offer)
	return SeatRelease{
		EventID:        eventID,
		AvailableSeats: ev.pendingSeats,
		Offer:          offerCopy,
	}, nil
}

// OfferNext issues the pending released seat to the queue head.
func (w *MarketingEventWaitlist) OfferNext(eventID string) (PurchaseOffer, error) {
	if !validID(eventID) {
		return PurchaseOffer{}, ErrInvalidEventID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return PurchaseOffer{}, ErrNoSeatReleased
	}
	if ev.closed {
		return PurchaseOffer{}, ErrEventClosed
	}
	if w.activeOfferLocked(ev) != nil {
		return PurchaseOffer{}, ErrOfferActive
	}
	if ev.pendingSeats <= 0 {
		return PurchaseOffer{}, ErrNoSeatReleased
	}
	if w.queueHeadLocked(ev) == nil {
		return PurchaseOffer{}, ErrNotQueued
	}

	offer := w.issueNextLocked(ev, w.now)
	if offer == nil {
		return PurchaseOffer{}, ErrNotQueued
	}
	return *offer, nil
}

// RedeemOffer marks a valid purchase offer as used.
func (w *MarketingEventWaitlist) RedeemOffer(eventID, offerID string) (RedeemResult, error) {
	if !validID(eventID) {
		return RedeemResult{}, ErrInvalidEventID
	}
	if !validID(offerID) {
		return RedeemResult{}, ErrInvalidOfferID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return RedeemResult{}, ErrOfferNotFound
	}
	offer := ev.byOffer[offerID]
	if offer == nil {
		return RedeemResult{}, ErrOfferNotFound
	}
	if offer.State != OfferStateIssued {
		return RedeemResult{}, ErrOfferState
	}
	if !w.now.Before(offer.ExpiresAt) {
		return RedeemResult{}, ErrOfferExpired
	}
	entry := ev.byWaiter[offer.WaiterID]
	if entry == nil || entry.State != EntryStateOffered {
		return RedeemResult{}, ErrOfferState
	}

	offer.State = OfferStateRedeemed
	entry.State = EntryStatePurchased
	ev.activeOfferID = ""

	if ev.pendingSeats > 0 {
		w.issueNextLocked(ev, w.now)
	}

	return RedeemResult{
		Offer: copyOffer(offer),
		Entry: copyEntry(entry),
	}, nil
}

// AbandonOffer gives up an issued purchase offer and shifts the seat onward.
func (w *MarketingEventWaitlist) AbandonOffer(eventID, offerID string) (OfferResolution, error) {
	if !validID(eventID) {
		return OfferResolution{}, ErrInvalidEventID
	}
	if !validID(offerID) {
		return OfferResolution{}, ErrInvalidOfferID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return OfferResolution{}, ErrOfferNotFound
	}
	offer := ev.byOffer[offerID]
	if offer == nil {
		return OfferResolution{}, ErrOfferNotFound
	}
	if offer.State != OfferStateIssued {
		return OfferResolution{}, ErrOfferState
	}
	entry := ev.byWaiter[offer.WaiterID]
	if entry == nil {
		return OfferResolution{}, ErrOfferState
	}

	offer.State = OfferStateAbandoned
	entry.State = EntryStateAbandoned
	ev.activeOfferID = ""
	ev.pendingSeats++
	next := w.issueNextLocked(ev, w.now)

	return OfferResolution{
		EventID: eventID,
		OfferID: offerID,
		State:   OfferStateAbandoned,
		Next:    copyOfferValue(next),
	}, nil
}

// ExpireOffer expires an offer whose deadline has passed.
func (w *MarketingEventWaitlist) ExpireOffer(eventID, offerID string) (OfferResolution, error) {
	if !validID(eventID) {
		return OfferResolution{}, ErrInvalidEventID
	}
	if !validID(offerID) {
		return OfferResolution{}, ErrInvalidOfferID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return OfferResolution{}, ErrOfferNotFound
	}
	offer := ev.byOffer[offerID]
	if offer == nil {
		return OfferResolution{}, ErrOfferNotFound
	}
	if offer.State != OfferStateIssued {
		return OfferResolution{}, ErrOfferState
	}
	if w.now.Before(offer.ExpiresAt) {
		return OfferResolution{}, ErrOfferNotDue
	}
	entry := ev.byWaiter[offer.WaiterID]
	if entry == nil {
		return OfferResolution{}, ErrOfferState
	}

	offer.State = OfferStateExpired
	entry.State = EntryStateExpired
	ev.activeOfferID = ""
	ev.pendingSeats++
	next := w.issueNextLocked(ev, w.now)

	return OfferResolution{
		EventID: eventID,
		OfferID: offerID,
		State:   OfferStateExpired,
		Next:    copyOfferValue(next),
	}, nil
}

// ExpireOffers expires every offer whose deadline has passed.
func (w *MarketingEventWaitlist) ExpireOffers(now time.Time) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	eventIDs := make([]string, 0, len(w.events))
	for eventID := range w.events {
		eventIDs = append(eventIDs, eventID)
	}
	sort.Strings(eventIDs)

	expired := 0
	for _, eventID := range eventIDs {
		ev := w.events[eventID]
		if ev == nil || ev.closed {
			continue
		}
		for {
			offer := w.activeOfferLocked(ev)
			if offer == nil || now.Before(offer.ExpiresAt) {
				break
			}
			entry := ev.byWaiter[offer.WaiterID]
			if entry == nil {
				break
			}

			offer.State = OfferStateExpired
			entry.State = EntryStateExpired
			ev.activeOfferID = ""
			ev.pendingSeats++
			expired++
			w.issueNextLocked(ev, now)
		}
	}
	return expired, nil
}

// Position returns the one based queue position of a waiter.
func (w *MarketingEventWaitlist) Position(eventID, waiterID string) (PositionInfo, bool) {
	if !validID(eventID) || !validID(waiterID) {
		return PositionInfo{}, false
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil || ev.closed {
		return PositionInfo{}, false
	}
	entry := ev.byWaiter[waiterID]
	if entry == nil || !isQueuedState(entry.State) {
		return PositionInfo{}, false
	}

	position := 1
	for _, other := range ev.entries {
		if isQueuedState(other.State) && other.JoinSeq < entry.JoinSeq {
			position++
		}
	}
	return PositionInfo{
		EventID:  eventID,
		WaiterID: waiterID,
		Position: position,
		State:    entry.State,
	}, true
}

// Waitlist returns the entries of an event in join order.
func (w *MarketingEventWaitlist) Waitlist(eventID string) []WaitlistEntry {
	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return nil
	}
	entries := make([]WaitlistEntry, 0, len(ev.entries))
	for _, entry := range ev.entries {
		entries = append(entries, copyEntry(entry))
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].JoinSeq < entries[j].JoinSeq
	})
	return entries
}

// Offer returns one purchase offer by identifier.
func (w *MarketingEventWaitlist) Offer(eventID, offerID string) (PurchaseOffer, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return PurchaseOffer{}, false
	}
	offer := ev.byOffer[offerID]
	if offer == nil {
		return PurchaseOffer{}, false
	}
	return copyOffer(offer), true
}

// Offers returns the purchase offers of an event in issue order.
func (w *MarketingEventWaitlist) Offers(eventID string) []PurchaseOffer {
	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return nil
	}
	offers := make([]PurchaseOffer, 0, len(ev.offers))
	for _, offer := range ev.offers {
		offers = append(offers, copyOffer(offer))
	}
	return offers
}

// ActiveOffer returns the single active offer of an event, if any.
func (w *MarketingEventWaitlist) ActiveOffer(eventID string) (PurchaseOffer, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return PurchaseOffer{}, false
	}
	offer := w.activeOfferLocked(ev)
	if offer == nil {
		return PurchaseOffer{}, false
	}
	return copyOffer(offer), true
}

// AvailableSeats returns the released seats still waiting for an offer.
func (w *MarketingEventWaitlist) AvailableSeats(eventID string) (int, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.events[eventID]
	if ev == nil {
		return 0, false
	}
	return ev.pendingSeats, true
}

// CancelEvent clears the queue, offers and seats of a cancelled event.
func (w *MarketingEventWaitlist) CancelEvent(eventID string) (CancelReport, error) {
	if !validID(eventID) {
		return CancelReport{}, ErrInvalidEventID
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	ev := w.eventLocked(eventID)
	if ev.closed {
		return CancelReport{EventID: eventID}, nil
	}

	report := CancelReport{EventID: eventID}
	for _, entry := range ev.entries {
		if isQueuedState(entry.State) {
			entry.State = EntryStateExpired
			report.ExpiredEntries++
		}
	}
	for _, offer := range ev.offers {
		if offer.State == OfferStateIssued {
			offer.State = OfferStateExpired
			report.RevokedOffers++
		}
	}
	ev.activeOfferID = ""
	ev.pendingSeats = 0
	ev.closed = true
	return report, nil
}

// Snapshot serialises the module state for recovery.
func (w *MarketingEventWaitlist) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	payload := waitlistSnapshot{
		Version:      waitlistSnapshotVersion,
		Now:          w.now,
		NextOfferSeq: w.nextOfferSeq,
		Events:       make([]waitlistEventSnapshot, 0, len(w.events)),
	}
	eventIDs := make([]string, 0, len(w.events))
	for eventID := range w.events {
		eventIDs = append(eventIDs, eventID)
	}
	sort.Strings(eventIDs)
	for _, eventID := range eventIDs {
		ev := w.events[eventID]
		eventData := waitlistEventSnapshot{
			EventID:       ev.id,
			NextJoinSeq:   ev.nextJoinSeq,
			PendingSeats:  ev.pendingSeats,
			Closed:        ev.closed,
			ActiveOfferID: ev.activeOfferID,
			Entries:       make([]WaitlistEntry, 0, len(ev.entries)),
			Offers:        make([]PurchaseOffer, 0, len(ev.offers)),
		}
		for _, entry := range ev.entries {
			eventData.Entries = append(eventData.Entries, copyEntry(entry))
		}
		sort.Slice(eventData.Entries, func(i, j int) bool {
			return eventData.Entries[i].JoinSeq < eventData.Entries[j].JoinSeq
		})
		for _, offer := range ev.offers {
			eventData.Offers = append(eventData.Offers, copyOffer(offer))
		}
		payload.Events = append(payload.Events, eventData)
	}
	return json.Marshal(payload)
}

const waitlistSnapshotVersion = 1

type waitlistSnapshot struct {
	Version      int                     `json:"version"`
	Now          time.Time               `json:"now"`
	NextOfferSeq int                     `json:"next_offer_seq"`
	Events       []waitlistEventSnapshot `json:"events"`
}

type waitlistEventSnapshot struct {
	EventID       string          `json:"event_id"`
	NextJoinSeq   int             `json:"next_join_seq"`
	PendingSeats  int             `json:"pending_seats"`
	Closed        bool            `json:"closed"`
	ActiveOfferID string          `json:"active_offer_id,omitempty"`
	Entries       []WaitlistEntry `json:"entries"`
	Offers        []PurchaseOffer `json:"offers"`
}

// Restore replaces the module state with a snapshot payload.
func (w *MarketingEventWaitlist) Restore(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	var payload waitlistSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != waitlistSnapshotVersion || payload.NextOfferSeq < 1 {
		return ErrBadSnapshot
	}

	events := make(map[string]*waitlistEvent, len(payload.Events))
	offerIDs := make(map[string]struct{})
	offerSeqs := make(map[int]struct{})
	maxOfferSeq := 0
	for _, eventData := range payload.Events {
		if !validID(eventData.EventID) || eventData.NextJoinSeq < 1 || eventData.PendingSeats < 0 {
			return ErrBadSnapshot
		}
		if _, exists := events[eventData.EventID]; exists {
			return ErrBadSnapshot
		}
		ev := &waitlistEvent{
			id:            eventData.EventID,
			byWaiter:      make(map[string]*WaitlistEntry, len(eventData.Entries)),
			nextJoinSeq:   eventData.NextJoinSeq,
			pendingSeats:  eventData.PendingSeats,
			byOffer:       make(map[string]*PurchaseOffer, len(eventData.Offers)),
			activeOfferID: eventData.ActiveOfferID,
			closed:        eventData.Closed,
		}

		lastSeq := 0
		for _, entryValue := range eventData.Entries {
			entry := entryValue
			if !validID(entry.EventID) || entry.EventID != eventData.EventID || !validID(entry.WaiterID) ||
				entry.JoinSeq != lastSeq+1 || !validEntryState(entry.State) {
				return ErrBadSnapshot
			}
			if _, exists := ev.byWaiter[entry.WaiterID]; exists {
				return ErrBadSnapshot
			}
			lastSeq = entry.JoinSeq
			ev.entries = append(ev.entries, &entry)
			ev.byWaiter[entry.WaiterID] = &entry
		}
		if eventData.NextJoinSeq != lastSeq+1 {
			return ErrBadSnapshot
		}

		lastOfferSeq := 0
		for _, offerValue := range eventData.Offers {
			offer := offerValue
			if !validID(offer.OfferID) || offer.EventID != eventData.EventID || !validID(offer.WaiterID) ||
				offer.JoinSeq <= 0 || !validOfferState(offer.State) {
				return ErrBadSnapshot
			}
			if _, exists := offerIDs[offer.OfferID]; exists {
				return ErrBadSnapshot
			}
			if _, exists := ev.byOffer[offer.OfferID]; exists {
				return ErrBadSnapshot
			}
			entry := ev.byWaiter[offer.WaiterID]
			if entry == nil || entry.JoinSeq != offer.JoinSeq {
				return ErrBadSnapshot
			}
			if offer.State == OfferStateIssued && entry.State != EntryStateOffered {
				return ErrBadSnapshot
			}
			seq, ok := offerSequence(offer.OfferID)
			if !ok {
				return ErrBadSnapshot
			}
			if _, exists := offerSeqs[seq]; exists {
				return ErrBadSnapshot
			}
			if seq <= lastOfferSeq {
				return ErrBadSnapshot
			}
			lastOfferSeq = seq
			if seq > maxOfferSeq {
				maxOfferSeq = seq
			}
			offerSeqs[seq] = struct{}{}
			offerIDs[offer.OfferID] = struct{}{}
			ev.offers = append(ev.offers, &offer)
			ev.byOffer[offer.OfferID] = &offer
		}
		if payload.NextOfferSeq <= maxOfferSeq {
			return ErrBadSnapshot
		}

		active := 0
		for _, offer := range ev.offers {
			if offer.State != OfferStateIssued {
				continue
			}
			active++
			if active > 1 {
				return ErrBadSnapshot
			}
			if ev.activeOfferID != offer.OfferID {
				return ErrBadSnapshot
			}
		}
		if active == 0 && ev.activeOfferID != "" {
			return ErrBadSnapshot
		}
		if ev.closed && (ev.pendingSeats != 0 || active != 0) {
			return ErrBadSnapshot
		}
		for _, entry := range ev.entries {
			if ev.closed && isQueuedState(entry.State) {
				return ErrBadSnapshot
			}
			if entry.OfferID == "" {
				if entry.State == EntryStateOffered || entry.State == EntryStatePurchased ||
					entry.State == EntryStateAbandoned {
					return ErrBadSnapshot
				}
				continue
			}
			offer := ev.byOffer[entry.OfferID]
			if offer == nil || offer.WaiterID != entry.WaiterID {
				return ErrBadSnapshot
			}
			switch entry.State {
			case EntryStateQueued:
				return ErrBadSnapshot
			case EntryStateOffered:
				if offer.State != OfferStateIssued {
					return ErrBadSnapshot
				}
			case EntryStatePurchased:
				if offer.State != OfferStateRedeemed {
					return ErrBadSnapshot
				}
			case EntryStateAbandoned:
				if offer.State != OfferStateAbandoned {
					return ErrBadSnapshot
				}
			case EntryStateExpired:
				if offer.State != OfferStateExpired {
					return ErrBadSnapshot
				}
			}
		}
		events[eventData.EventID] = ev
	}
	for seq := 1; seq <= maxOfferSeq; seq++ {
		if _, exists := offerSeqs[seq]; !exists {
			return ErrBadSnapshot
		}
	}
	if payload.NextOfferSeq != maxOfferSeq+1 {
		return ErrBadSnapshot
	}

	w.now = payload.Now
	w.events = events
	w.nextOfferSeq = payload.NextOfferSeq
	return nil
}

func (w *MarketingEventWaitlist) eventLocked(eventID string) *waitlistEvent {
	ev := w.events[eventID]
	if ev == nil {
		ev = &waitlistEvent{
			id:          eventID,
			byWaiter:    make(map[string]*WaitlistEntry),
			nextJoinSeq: 1,
			byOffer:     make(map[string]*PurchaseOffer),
		}
		w.events[eventID] = ev
	}
	return ev
}

func (w *MarketingEventWaitlist) activeOfferLocked(ev *waitlistEvent) *PurchaseOffer {
	if ev.activeOfferID == "" {
		return nil
	}
	offer := ev.byOffer[ev.activeOfferID]
	if offer == nil || offer.State != OfferStateIssued {
		return nil
	}
	return offer
}

func (w *MarketingEventWaitlist) queueHeadLocked(ev *waitlistEvent) *WaitlistEntry {
	var head *WaitlistEntry
	for _, entry := range ev.entries {
		if entry.State != EntryStateQueued {
			continue
		}
		if head == nil || entry.JoinSeq < head.JoinSeq {
			head = entry
		}
	}
	return head
}

func (w *MarketingEventWaitlist) issueNextLocked(ev *waitlistEvent, at time.Time) *PurchaseOffer {
	if ev.closed || ev.pendingSeats <= 0 || w.activeOfferLocked(ev) != nil {
		return nil
	}
	head := w.queueHeadLocked(ev)
	if head == nil {
		return nil
	}

	offerID := fmt.Sprintf("offer-%d", w.nextOfferSeq)
	w.nextOfferSeq++
	offer := &PurchaseOffer{
		OfferID:   offerID,
		EventID:   ev.id,
		WaiterID:  head.WaiterID,
		JoinSeq:   head.JoinSeq,
		State:     OfferStateIssued,
		IssuedAt:  at,
		ExpiresAt: at.Add(w.cfg.OfferTTL),
	}
	ev.pendingSeats--
	ev.offers = append(ev.offers, offer)
	ev.byOffer[offerID] = offer
	ev.activeOfferID = offerID
	head.State = EntryStateOffered
	head.OfferID = offerID
	return offer
}

func validID(id string) bool {
	return strings.TrimSpace(id) != ""
}

func isQueuedState(state string) bool {
	return state == EntryStateQueued || state == EntryStateOffered
}

func validEntryState(state string) bool {
	switch state {
	case EntryStateQueued, EntryStateOffered, EntryStatePurchased, EntryStateAbandoned, EntryStateExpired:
		return true
	default:
		return false
	}
}

func validOfferState(state string) bool {
	switch state {
	case OfferStateIssued, OfferStateRedeemed, OfferStateAbandoned, OfferStateExpired:
		return true
	default:
		return false
	}
}

func copyEntry(entry *WaitlistEntry) WaitlistEntry {
	return *entry
}

func copyOffer(offer *PurchaseOffer) PurchaseOffer {
	return *offer
}

func copyOfferValue(offer *PurchaseOffer) *PurchaseOffer {
	if offer == nil {
		return nil
	}
	copied := *offer
	return &copied
}

func offerSequence(offerID string) (int, bool) {
	if !strings.HasPrefix(offerID, "offer-") {
		return 0, false
	}
	seq, err := strconv.Atoi(strings.TrimPrefix(offerID, "offer-"))
	if err != nil || seq <= 0 {
		return 0, false
	}
	return seq, true
}
