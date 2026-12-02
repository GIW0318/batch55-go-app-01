package task

import (
	"errors"
	"sync"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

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
type WarehouseSerialLifecycle struct {
	mu  sync.Mutex
	now time.Time
}

// NewWarehouseSerialLifecycle builds an empty warehouse ledger.
func NewWarehouseSerialLifecycle(cfg WarehouseConfig) *WarehouseSerialLifecycle {
	return &WarehouseSerialLifecycle{}
}

// Config returns the effective location capacity.
func (w *WarehouseSerialLifecycle) Config() WarehouseConfig {
	return WarehouseConfig{}
}

// SetNow moves the ledger clock used for moves, receipts and trace entries.
func (w *WarehouseSerialLifecycle) SetNow(now time.Time) {
	w.now = now
}

// RegisterSerial registers one new serial identity without a location.
func (w *WarehouseSerialLifecycle) RegisterSerial(serialNo, sku string) (SerialRecord, error) {
	return SerialRecord{}, errNotImplemented
}

// BindLocation assigns a registered serial number to one location.
func (w *WarehouseSerialLifecycle) BindLocation(serialNo, locationID string) (SerialRecord, error) {
	return SerialRecord{}, errNotImplemented
}

// StartMove opens a departure and arrival pair for one serial number.
func (w *WarehouseSerialLifecycle) StartMove(serialNo, fromLocation, toLocation string) (MovePair, error) {
	return MovePair{}, errNotImplemented
}

// ConfirmArrival closes an open move pair at its destination.
func (w *WarehouseSerialLifecycle) ConfirmArrival(moveID string) (SerialRecord, error) {
	return SerialRecord{}, errNotImplemented
}

// CancelMove cancels an open move pair and returns the serial to its source.
func (w *WarehouseSerialLifecycle) CancelMove(moveID string) (SerialRecord, error) {
	return SerialRecord{}, errNotImplemented
}

// IssueReceipt issues an outbound receipt for one in-stock serial number.
func (w *WarehouseSerialLifecycle) IssueReceipt(serialNo, customerID string) (OutboundReceipt, error) {
	return OutboundReceipt{}, errNotImplemented
}

// SettleReceipt marks an issued outbound receipt as settled.
func (w *WarehouseSerialLifecycle) SettleReceipt(receiptID string) (OutboundReceipt, error) {
	return OutboundReceipt{}, errNotImplemented
}

// AcceptReturn receives a returned serial number against its original receipt.
func (w *WarehouseSerialLifecycle) AcceptReturn(receiptID, serialNo string) (SerialRecord, error) {
	return SerialRecord{}, errNotImplemented
}

// CompleteReturn moves a returned serial number back to stock or to scrap.
func (w *WarehouseSerialLifecycle) CompleteReturn(serialNo, locationID string, scrap bool) (SerialRecord, error) {
	return SerialRecord{}, errNotImplemented
}

// SerialState returns the current record of one serial number.
func (w *WarehouseSerialLifecycle) SerialState(serialNo string) (SerialRecord, bool) {
	return SerialRecord{}, false
}

// Moves lists the move pairs of one serial number in creation order.
func (w *WarehouseSerialLifecycle) Moves(serialNo string) []MovePair {
	return nil
}

// Trace lists the append-only trace of one serial number.
func (w *WarehouseSerialLifecycle) Trace(serialNo string) []TraceEntry {
	return nil
}

// Receipt returns one outbound receipt.
func (w *WarehouseSerialLifecycle) Receipt(receiptID string) (OutboundReceipt, bool) {
	return OutboundReceipt{}, false
}

// LocationOccupancy lists the serial numbers currently occupying one location.
func (w *WarehouseSerialLifecycle) LocationOccupancy(locationID string) []string {
	return nil
}

// Snapshot serialises serial records, move pairs, receipts and traces.
func (w *WarehouseSerialLifecycle) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the ledger content with a snapshot payload.
func (w *WarehouseSerialLifecycle) Restore(data []byte) error {
	return errNotImplemented
}
