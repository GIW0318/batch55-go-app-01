package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidSerial     = errors.New("invalid serial number")
	ErrSerialExists      = errors.New("serial number already registered")
	ErrSerialNotFound    = errors.New("serial number not found")
	ErrInvalidLocation   = errors.New("invalid location")
	ErrLocationFull      = errors.New("location capacity exceeded")
	ErrSerialOccupied    = errors.New("serial number already has a location")
	ErrSerialInTransit   = errors.New("serial number is in transit")
	ErrSerialNotInStock  = errors.New("serial number not in stock")
	ErrLocationMismatch  = errors.New("serial number not at the stated source location")
	ErrMoveNotFound      = errors.New("move pair not found")
	ErrMoveInProgress    = errors.New("serial number already has an open move")
	ErrMoveNotOpen       = errors.New("move pair not open")
	ErrReceiptNotFound   = errors.New("outbound receipt not found")
	ErrReceiptState      = errors.New("outbound receipt state conflict")
	ErrReceiptMismatch   = errors.New("serial number does not match outbound receipt")
	ErrReceiptNotSettled = errors.New("outbound receipt not settled")
	ErrReceiptReturned   = errors.New("outbound receipt already returned")
	ErrReturnInProgress  = errors.New("serial number is in return inspection")
	ErrBadSnapshot       = errors.New("malformed warehouse snapshot")
)

// Serial number states.
const (
	SerialRegistered       = "registered"
	SerialInStock          = "in_stock"
	SerialInTransit        = "in_transit"
	SerialShipped          = "shipped"
	SerialReturnInspecting = "return_inspecting"
	SerialRepairing        = "repairing"
	SerialReturned         = "returned"
	SerialScrapped         = "scrapped"
)

// Move pair states.
const (
	MoveOpen      = "open"
	MoveArrived   = "arrived"
	MoveCancelled = "cancelled"
)

// Outbound receipt states.
const (
	ReceiptIssued   = "issued"
	ReceiptSettled  = "settled"
	ReceiptReturned = "returned"
)

// Append-only trace action names.
const (
	traceRegistered      = "registered"
	traceBound           = "location_bound"
	traceMoveStarted     = "move_started"
	traceMoveArrived     = "move_arrived"
	traceMoveCancelled   = "move_cancelled"
	traceReceiptIssued   = "receipt_issued"
	traceReceiptSettled  = "receipt_settled"
	traceReturnAccepted  = "return_accepted"
	traceReturnCompleted = "return_completed"
	traceSerialScrapped  = "serial_scrapped"
)

const snapshotVersion = 1

// WarehouseConfig carries the per-location serial capacity.
type WarehouseConfig struct {
	LocationCapacity int
}

// SerialRecord is the current identity and location of one serial number.
type SerialRecord struct {
	SerialNo   string
	SKU        string
	State      string
	LocationID string
	ReceiptID  string
	UpdatedAt  time.Time
}

// MovePair records the departure and arrival of one serial move.
type MovePair struct {
	MoveID       string
	SerialNo     string
	FromLocation string
	ToLocation   string
	State        string
	LeftAt       time.Time
	ArrivedAt    time.Time
}

// OutboundReceipt snapshots the fields of one outbound shipment.
type OutboundReceipt struct {
	ReceiptID  string
	SerialNo   string
	SKU        string
	LocationID string
	CustomerID string
	IssuedAt   time.Time
	State      string
}

// TraceEntry is one append-only step in the life of a serial number.
type TraceEntry struct {
	Seq          int
	Action       string
	FromLocation string
	ToLocation   string
	Reference    string
	At           time.Time
}

// WarehouseSerialLifecycle owns serial identities, location occupancy, moves and receipts.
// Every mutation (and every read that returns ledger data) is serialized by mu so that
// occupancy, move pairs and receipt transitions change in one critical section.
type WarehouseSerialLifecycle struct {
	mu         sync.Mutex
	cfg        WarehouseConfig
	now        time.Time
	moveSeq    int
	receiptSeq int

	serials   map[string]*SerialRecord
	traces    map[string][]TraceEntry
	moves     map[string]*MovePair
	moveOrder map[string][]string
	receipts  map[string]*OutboundReceipt
	occupancy map[string]map[string]struct{}
	openMove  map[string]string
}

// NewWarehouseSerialLifecycle builds an empty warehouse ledger.
func NewWarehouseSerialLifecycle(cfg WarehouseConfig) *WarehouseSerialLifecycle {
	return &WarehouseSerialLifecycle{
		cfg:       cfg,
		now:       time.Now().UTC(),
		serials:   make(map[string]*SerialRecord),
		traces:    make(map[string][]TraceEntry),
		moves:     make(map[string]*MovePair),
		moveOrder: make(map[string][]string),
		receipts:  make(map[string]*OutboundReceipt),
		occupancy: make(map[string]map[string]struct{}),
		openMove:  make(map[string]string),
	}
}

// Config returns the effective location capacity.
func (w *WarehouseSerialLifecycle) Config() WarehouseConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// SetNow moves the ledger clock used for moves, receipts and trace entries.
func (w *WarehouseSerialLifecycle) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

// appendTrace appends one immutable trace step. The caller must hold w.mu.
func (w *WarehouseSerialLifecycle) appendTrace(serialNo, action, fromLocation, toLocation, reference string) {
	entries := w.traces[serialNo]
	w.traces[serialNo] = append(entries, TraceEntry{
		Seq:          len(entries) + 1,
		Action:       action,
		FromLocation: fromLocation,
		ToLocation:   toLocation,
		Reference:    reference,
		At:           w.now,
	})
}

// addOccupancy registers a serial as currently stored at a location.
// The caller must hold w.mu.
func (w *WarehouseSerialLifecycle) addOccupancy(locationID, serialNo string) {
	set := w.occupancy[locationID]
	if set == nil {
		set = make(map[string]struct{})
		w.occupancy[locationID] = set
	}
	set[serialNo] = struct{}{}
}

// removeOccupancy releases a serial from a location. The caller must hold w.mu.
func (w *WarehouseSerialLifecycle) removeOccupancy(locationID, serialNo string) {
	set := w.occupancy[locationID]
	if set == nil {
		return
	}
	delete(set, serialNo)
	if len(set) == 0 {
		delete(w.occupancy, locationID)
	}
}

// locationOccupancyCount returns how many in-stock serials occupy a location.
// The caller must hold w.mu.
func (w *WarehouseSerialLifecycle) locationOccupancyCount(locationID string) int {
	return len(w.occupancy[locationID])
}

func (w *WarehouseSerialLifecycle) nextMoveID() string {
	w.moveSeq++
	return fmt.Sprintf("MV-%06d", w.moveSeq)
}

func (w *WarehouseSerialLifecycle) nextReceiptID() string {
	w.receiptSeq++
	return fmt.Sprintf("RC-%06d", w.receiptSeq)
}

// RegisterSerial registers one new serial identity without a location.
func (w *WarehouseSerialLifecycle) RegisterSerial(serialNo, sku string) (SerialRecord, error) {
	serialNo = strings.TrimSpace(serialNo)
	sku = strings.TrimSpace(sku)
	if serialNo == "" || sku == "" {
		return SerialRecord{}, ErrInvalidSerial
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.serials[serialNo]; exists {
		return SerialRecord{}, ErrSerialExists
	}

	record := &SerialRecord{
		SerialNo:  serialNo,
		SKU:       sku,
		State:     SerialRegistered,
		UpdatedAt: w.now,
	}
	w.serials[serialNo] = record
	w.traces[serialNo] = []TraceEntry{{
		Seq:    1,
		Action: traceRegistered,
		At:     w.now,
	}}
	return *record, nil
}

// BindLocation assigns a registered serial number to one location.
func (w *WarehouseSerialLifecycle) BindLocation(serialNo, locationID string) (SerialRecord, error) {
	serialNo = strings.TrimSpace(serialNo)
	locationID = strings.TrimSpace(locationID)
	if locationID == "" {
		return SerialRecord{}, ErrInvalidLocation
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	record, ok := w.serials[serialNo]
	if !ok {
		return SerialRecord{}, ErrSerialNotFound
	}

	switch record.State {
	case SerialInTransit:
		return SerialRecord{}, ErrSerialInTransit
	case SerialInStock:
		return SerialRecord{}, ErrSerialOccupied
	case SerialRegistered:
		// Only a freshly registered, unoccupied serial may be bound.
	default:
		return SerialRecord{}, ErrSerialOccupied
	}

	if w.locationOccupancyCount(locationID) >= w.cfg.LocationCapacity {
		return SerialRecord{}, ErrLocationFull
	}

	w.addOccupancy(locationID, serialNo)
	record.State = SerialInStock
	record.LocationID = locationID
	record.UpdatedAt = w.now
	w.appendTrace(serialNo, traceBound, "", locationID, "")
	return *record, nil
}

// StartMove opens a departure and arrival pair for one serial number.
func (w *WarehouseSerialLifecycle) StartMove(serialNo, fromLocation, toLocation string) (MovePair, error) {
	serialNo = strings.TrimSpace(serialNo)
	fromLocation = strings.TrimSpace(fromLocation)
	toLocation = strings.TrimSpace(toLocation)
	if serialNo == "" || fromLocation == "" || toLocation == "" {
		return MovePair{}, ErrInvalidLocation
	}
	if fromLocation == toLocation {
		return MovePair{}, ErrInvalidLocation
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	record, ok := w.serials[serialNo]
	if !ok {
		return MovePair{}, ErrSerialNotFound
	}
	if _, open := w.openMove[serialNo]; open {
		return MovePair{}, ErrMoveInProgress
	}
	if record.State != SerialInStock {
		return MovePair{}, ErrSerialNotInStock
	}
	if record.LocationID != fromLocation {
		return MovePair{}, ErrLocationMismatch
	}
	if w.locationOccupancyCount(toLocation) >= w.cfg.LocationCapacity {
		return MovePair{}, ErrLocationFull
	}

	moveID := w.nextMoveID()
	pair := &MovePair{
		MoveID:       moveID,
		SerialNo:     serialNo,
		FromLocation: fromLocation,
		ToLocation:   toLocation,
		State:        MoveOpen,
		LeftAt:       w.now,
	}
	w.moves[moveID] = pair
	w.moveOrder[serialNo] = append(w.moveOrder[serialNo], moveID)
	w.openMove[serialNo] = moveID

	// The serial leaves the source: its source occupancy is released and its
	// location cleared. While the pair is open the serial belongs to neither
	// end, so neither end can allocate it again.
	w.removeOccupancy(fromLocation, serialNo)
	record.State = SerialInTransit
	record.LocationID = ""
	record.UpdatedAt = w.now

	w.appendTrace(serialNo, traceMoveStarted, fromLocation, toLocation, moveID)
	return *pair, nil
}

// ConfirmArrival closes an open move pair at its destination.
func (w *WarehouseSerialLifecycle) ConfirmArrival(moveID string) (SerialRecord, error) {
	moveID = strings.TrimSpace(moveID)

	w.mu.Lock()
	defer w.mu.Unlock()

	pair, ok := w.moves[moveID]
	if !ok {
		return SerialRecord{}, ErrMoveNotFound
	}
	if pair.State != MoveOpen {
		return SerialRecord{}, ErrMoveNotOpen
	}
	record, ok := w.serials[pair.SerialNo]
	if !ok {
		return SerialRecord{}, ErrSerialNotFound
	}

	pair.State = MoveArrived
	pair.ArrivedAt = w.now
	delete(w.openMove, pair.SerialNo)

	// Release the departure end defensively and occupy the arrival end.
	w.removeOccupancy(pair.FromLocation, pair.SerialNo)
	w.addOccupancy(pair.ToLocation, pair.SerialNo)
	record.State = SerialInStock
	record.LocationID = pair.ToLocation
	record.UpdatedAt = w.now

	w.appendTrace(pair.SerialNo, traceMoveArrived, pair.FromLocation, pair.ToLocation, moveID)
	return *record, nil
}

// CancelMove cancels an open move pair and returns the serial to its source.
func (w *WarehouseSerialLifecycle) CancelMove(moveID string) (SerialRecord, error) {
	moveID = strings.TrimSpace(moveID)

	w.mu.Lock()
	defer w.mu.Unlock()

	pair, ok := w.moves[moveID]
	if !ok {
		return SerialRecord{}, ErrMoveNotFound
	}
	if pair.State != MoveOpen {
		return SerialRecord{}, ErrMoveNotOpen
	}
	record, ok := w.serials[pair.SerialNo]
	if !ok {
		return SerialRecord{}, ErrSerialNotFound
	}

	pair.State = MoveCancelled
	delete(w.openMove, pair.SerialNo)

	w.removeOccupancy(pair.ToLocation, pair.SerialNo)
	w.addOccupancy(pair.FromLocation, pair.SerialNo)
	record.State = SerialInStock
	record.LocationID = pair.FromLocation
	record.UpdatedAt = w.now

	w.appendTrace(pair.SerialNo, traceMoveCancelled, pair.FromLocation, pair.ToLocation, moveID)
	return *record, nil
}

// IssueReceipt issues an outbound receipt for one in-stock serial number.
// The receipt keeps point-in-time snapshots of SKU, location and customer.
func (w *WarehouseSerialLifecycle) IssueReceipt(serialNo, customerID string) (OutboundReceipt, error) {
	serialNo = strings.TrimSpace(serialNo)

	w.mu.Lock()
	defer w.mu.Unlock()

	record, ok := w.serials[serialNo]
	if !ok {
		return OutboundReceipt{}, ErrSerialNotFound
	}
	if _, open := w.openMove[serialNo]; open || record.State != SerialInStock {
		return OutboundReceipt{}, ErrSerialNotInStock
	}

	receiptID := w.nextReceiptID()
	receipt := &OutboundReceipt{
		ReceiptID:  receiptID,
		SerialNo:   serialNo,
		SKU:        record.SKU,
		LocationID: record.LocationID,
		CustomerID: customerID,
		IssuedAt:   w.now,
		State:      ReceiptIssued,
	}
	w.receipts[receiptID] = receipt

	w.removeOccupancy(record.LocationID, serialNo)
	record.State = SerialShipped
	record.LocationID = ""
	record.ReceiptID = receiptID
	record.UpdatedAt = w.now

	w.appendTrace(serialNo, traceReceiptIssued, receipt.LocationID, "", receiptID)
	return *receipt, nil
}

// SettleReceipt marks an issued outbound receipt as settled.
func (w *WarehouseSerialLifecycle) SettleReceipt(receiptID string) (OutboundReceipt, error) {
	receiptID = strings.TrimSpace(receiptID)

	w.mu.Lock()
	defer w.mu.Unlock()

	receipt, ok := w.receipts[receiptID]
	if !ok {
		return OutboundReceipt{}, ErrReceiptNotFound
	}
	if receipt.State != ReceiptIssued {
		return OutboundReceipt{}, ErrReceiptState
	}

	receipt.State = ReceiptSettled
	w.appendTrace(receipt.SerialNo, traceReceiptSettled, receipt.LocationID, "", receiptID)
	return *receipt, nil
}

// AcceptReturn receives a returned serial number against its original receipt.
// The returned serial must be exactly the one recorded on the receipt.
func (w *WarehouseSerialLifecycle) AcceptReturn(receiptID, serialNo string) (SerialRecord, error) {
	receiptID = strings.TrimSpace(receiptID)
	serialNo = strings.TrimSpace(serialNo)

	w.mu.Lock()
	defer w.mu.Unlock()

	receipt, ok := w.receipts[receiptID]
	if !ok {
		return SerialRecord{}, ErrReceiptNotFound
	}
	if receipt.SerialNo != serialNo {
		return SerialRecord{}, ErrReceiptMismatch
	}
	if receipt.State == ReceiptIssued {
		return SerialRecord{}, ErrReceiptNotSettled
	}
	if receipt.State == ReceiptReturned {
		return SerialRecord{}, ErrReceiptReturned
	}

	record, ok := w.serials[serialNo]
	if !ok {
		return SerialRecord{}, ErrReceiptNotFound
	}

	receipt.State = ReceiptReturned
	record.State = SerialReturnInspecting
	record.LocationID = ""
	record.ReceiptID = receiptID
	record.UpdatedAt = w.now

	// The trace keeps the original outbound location snapshot and the original
	// receipt number so the handover can trace the return back to its credential.
	w.appendTrace(serialNo, traceReturnAccepted, receipt.LocationID, "", receiptID)
	return *record, nil
}

// CompleteReturn moves a returned serial number back to stock or marks it scrapped.
// Restocking reuses the original serial number; no new identity is minted.
func (w *WarehouseSerialLifecycle) CompleteReturn(serialNo, locationID string, scrap bool) (SerialRecord, error) {
	serialNo = strings.TrimSpace(serialNo)
	locationID = strings.TrimSpace(locationID)

	w.mu.Lock()
	defer w.mu.Unlock()

	record, ok := w.serials[serialNo]
	if !ok {
		return SerialRecord{}, ErrSerialNotFound
	}
	if record.State != SerialReturnInspecting {
		return SerialRecord{}, ErrReturnInProgress
	}

	if scrap {
		record.State = SerialScrapped
		record.LocationID = ""
		record.UpdatedAt = w.now
		w.appendTrace(serialNo, traceSerialScrapped, "", "", record.ReceiptID)
		return *record, nil
	}

	if locationID == "" {
		return SerialRecord{}, ErrInvalidLocation
	}
	if w.locationOccupancyCount(locationID) >= w.cfg.LocationCapacity {
		return SerialRecord{}, ErrLocationFull
	}

	w.addOccupancy(locationID, serialNo)
	record.State = SerialInStock
	record.LocationID = locationID
	record.UpdatedAt = w.now
	w.appendTrace(serialNo, traceReturnCompleted, "", locationID, record.ReceiptID)
	return *record, nil
}

// SerialState returns the current record of one serial number.
func (w *WarehouseSerialLifecycle) SerialState(serialNo string) (SerialRecord, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, ok := w.serials[strings.TrimSpace(serialNo)]
	if !ok {
		return SerialRecord{}, false
	}
	return *record, true
}

// Moves lists the move pairs of one serial number in creation order.
func (w *WarehouseSerialLifecycle) Moves(serialNo string) []MovePair {
	w.mu.Lock()
	defer w.mu.Unlock()

	ids := w.moveOrder[strings.TrimSpace(serialNo)]
	if len(ids) == 0 {
		return nil
	}
	out := make([]MovePair, 0, len(ids))
	for _, id := range ids {
		if pair, ok := w.moves[id]; ok {
			out = append(out, *pair)
		}
	}
	return out
}

// Trace lists an independent copy of the append-only trace of one serial number.
func (w *WarehouseSerialLifecycle) Trace(serialNo string) []TraceEntry {
	w.mu.Lock()
	defer w.mu.Unlock()

	entries := w.traces[strings.TrimSpace(serialNo)]
	if len(entries) == 0 {
		return nil
	}
	return append([]TraceEntry(nil), entries...)
}

// Receipt returns one outbound receipt.
func (w *WarehouseSerialLifecycle) Receipt(receiptID string) (OutboundReceipt, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	receipt, ok := w.receipts[strings.TrimSpace(receiptID)]
	if !ok {
		return OutboundReceipt{}, false
	}
	return *receipt, true
}

// LocationOccupancy lists the serial numbers currently occupying one location.
// Only in-stock serials count; in-transit pairs belong to neither end.
func (w *WarehouseSerialLifecycle) LocationOccupancy(locationID string) []string {
	w.mu.Lock()
	defer w.mu.Unlock()

	set := w.occupancy[strings.TrimSpace(locationID)]
	out := make([]string, 0, len(set))
	for serialNo := range set {
		out = append(out, serialNo)
	}
	sort.Strings(out)
	return out
}

// snapshotDocument is the versioned, serialisable ledger payload.
type snapshotDocument struct {
	Version    int                        `json:"version"`
	Now        time.Time                  `json:"now"`
	Config     WarehouseConfig            `json:"config"`
	MoveSeq    int                        `json:"move_seq"`
	ReceiptSeq int                        `json:"receipt_seq"`
	Serials    map[string]SerialRecord    `json:"serials"`
	Traces     map[string][]TraceEntry    `json:"traces"`
	Moves      map[string]MovePair        `json:"moves"`
	MoveOrder  map[string][]string        `json:"move_order"`
	Receipts   map[string]OutboundReceipt `json:"receipts"`
	Occupancy  map[string][]string        `json:"occupancy"`
}

// Snapshot serialises serial records, location occupancy, move pairs, receipts and traces.
func (w *WarehouseSerialLifecycle) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	doc := snapshotDocument{
		Version:    snapshotVersion,
		Now:        w.now,
		Config:     w.cfg,
		MoveSeq:    w.moveSeq,
		ReceiptSeq: w.receiptSeq,
		Serials:    make(map[string]SerialRecord, len(w.serials)),
		Traces:     make(map[string][]TraceEntry, len(w.traces)),
		Moves:      make(map[string]MovePair, len(w.moves)),
		MoveOrder:  make(map[string][]string, len(w.moveOrder)),
		Receipts:   make(map[string]OutboundReceipt, len(w.receipts)),
		Occupancy:  make(map[string][]string, len(w.occupancy)),
	}

	for serialNo, record := range w.serials {
		doc.Serials[serialNo] = *record
	}
	for serialNo, entries := range w.traces {
		doc.Traces[serialNo] = append([]TraceEntry(nil), entries...)
	}
	for moveID, pair := range w.moves {
		doc.Moves[moveID] = *pair
	}
	for serialNo, ids := range w.moveOrder {
		doc.MoveOrder[serialNo] = append([]string(nil), ids...)
	}
	for receiptID, receipt := range w.receipts {
		doc.Receipts[receiptID] = *receipt
	}
	for locationID, set := range w.occupancy {
		locSerials := make([]string, 0, len(set))
		for serialNo := range set {
			locSerials = append(locSerials, serialNo)
		}
		sort.Strings(locSerials)
		doc.Occupancy[locationID] = locSerials
	}

	return json.Marshal(doc)
}

// restoredState is a fully decoded and validated replacement ledger.
type restoredState struct {
	serials   map[string]*SerialRecord
	traces    map[string][]TraceEntry
	moves     map[string]*MovePair
	moveOrder map[string][]string
	receipts  map[string]*OutboundReceipt
	occupancy map[string]map[string]struct{}
	openMove  map[string]string
}

// buildRestoredState decodes and cross-checks a snapshot without touching the live ledger.
func buildRestoredState(doc *snapshotDocument) (*restoredState, error) {
	if doc.Version != snapshotVersion {
		return nil, errors.New("unsupported snapshot version")
	}

	state := &restoredState{
		serials:   make(map[string]*SerialRecord, len(doc.Serials)),
		traces:    make(map[string][]TraceEntry, len(doc.Traces)),
		moves:     make(map[string]*MovePair, len(doc.Moves)),
		moveOrder: make(map[string][]string, len(doc.MoveOrder)),
		receipts:  make(map[string]*OutboundReceipt, len(doc.Receipts)),
		occupancy: make(map[string]map[string]struct{}, len(doc.Occupancy)),
		openMove:  make(map[string]string),
	}

	for serialNo, record := range doc.Serials {
		recordCopy := record
		state.serials[serialNo] = &recordCopy
	}

	for serialNo, entries := range doc.Traces {
		copied := append([]TraceEntry(nil), entries...)
		for index, entry := range copied {
			if entry.Seq != index+1 {
				return nil, fmt.Errorf("trace sequence gap for %s", serialNo)
			}
		}
		state.traces[serialNo] = copied
	}

	for moveID, pair := range doc.Moves {
		pairCopy := pair
		if pairCopy.MoveID != moveID {
			return nil, errors.New("move id mismatch")
		}
		if _, ok := state.serials[pairCopy.SerialNo]; !ok {
			return nil, errors.New("move references unknown serial")
		}
		if pairCopy.State == MoveOpen {
			if _, exists := state.openMove[pairCopy.SerialNo]; exists {
				return nil, errors.New("multiple open moves for one serial")
			}
			state.openMove[pairCopy.SerialNo] = moveID
		}
		state.moves[moveID] = &pairCopy
	}

	for serialNo, ids := range doc.MoveOrder {
		copiedIDs := append([]string(nil), ids...)
		for _, moveID := range copiedIDs {
			pair, ok := state.moves[moveID]
			if !ok {
				return nil, errors.New("move order references unknown move")
			}
			if pair.SerialNo != serialNo {
				return nil, errors.New("move order serial mismatch")
			}
		}
		state.moveOrder[serialNo] = copiedIDs
	}

	for receiptID, receipt := range doc.Receipts {
		receiptCopy := receipt
		if receiptCopy.ReceiptID != receiptID {
			return nil, errors.New("receipt id mismatch")
		}
		if _, ok := state.serials[receiptCopy.SerialNo]; !ok {
			return nil, errors.New("receipt references unknown serial")
		}
		state.receipts[receiptID] = &receiptCopy
	}

	occupiedAt := make(map[string]string)
	for locationID, serials := range doc.Occupancy {
		set := make(map[string]struct{}, len(serials))
		for _, serialNo := range serials {
			if _, duplicate := set[serialNo]; duplicate {
				return nil, errors.New("duplicate occupancy entry")
			}
			set[serialNo] = struct{}{}
			record, ok := state.serials[serialNo]
			if !ok {
				return nil, errors.New("occupancy references unknown serial")
			}
			if record.State != SerialInStock || record.LocationID != locationID {
				return nil, errors.New("occupancy inconsistent with serial record")
			}
			if previous, exists := occupiedAt[serialNo]; exists {
				return nil, fmt.Errorf("serial %s occupied at %s and %s", serialNo, previous, locationID)
			}
			occupiedAt[serialNo] = locationID
		}
		state.occupancy[locationID] = set
	}

	for serialNo, record := range state.serials {
		switch record.State {
		case SerialInStock:
			locationID, ok := occupiedAt[serialNo]
			if !ok || record.LocationID != locationID {
				return nil, errors.New("in-stock serial missing occupancy")
			}
		case SerialInTransit:
			if record.LocationID != "" {
				return nil, errors.New("in-transit serial still carries a location")
			}
			if _, ok := state.openMove[serialNo]; !ok {
				return nil, errors.New("in-transit serial without an open move")
			}
		}
	}

	return state, nil
}

// Restore replaces the ledger content with a validated snapshot payload.
// A corrupt or inconsistent payload returns ErrBadSnapshot and leaves the
// existing ledger untouched.
func (w *WarehouseSerialLifecycle) Restore(data []byte) error {
	var doc snapshotDocument
	if err := json.Unmarshal(data, &doc); err != nil {
		return ErrBadSnapshot
	}
	restored, err := buildRestoredState(&doc)
	if err != nil {
		return ErrBadSnapshot
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.cfg = doc.Config
	if !doc.Now.IsZero() {
		w.now = doc.Now
	}
	w.moveSeq = doc.MoveSeq
	w.receiptSeq = doc.ReceiptSeq
	w.serials = restored.serials
	w.traces = restored.traces
	w.moves = restored.moves
	w.moveOrder = restored.moveOrder
	w.receipts = restored.receipts
	w.occupancy = restored.occupancy
	w.openMove = restored.openMove
	return nil
}
