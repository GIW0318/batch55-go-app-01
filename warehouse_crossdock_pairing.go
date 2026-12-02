package task

import (
	"errors"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInput    = errors.New("invalid input")
	ErrArrivalExists   = errors.New("arrival already exists")
	ErrArrivalNotFound = errors.New("arrival not found")
	ErrDemandExists    = errors.New("outbound demand already exists")
	ErrDemandNotFound  = errors.New("outbound demand not found")
	ErrPairingNotFound = errors.New("pairing record not found")
	ErrWindowClosed    = errors.New("pairing window is closed")
	ErrOverPair        = errors.New("pairing quantity exceeds available quantity")
	ErrPairingState    = errors.New("pairing record state conflict")
	ErrDockBusy        = errors.New("no dock position is free")
	ErrBadSnapshot     = errors.New("malformed crossdock snapshot")
)

// Arrival line states.
const (
	ArrivalAtDock          = "at_dock"
	ArrivalPairing         = "pairing"
	ArrivalPartiallyPaired = "partially_paired"
	ArrivalFullyPaired     = "fully_paired"
	ArrivalWindowClosed    = "window_closed"
	ArrivalPutaway         = "putaway"
	ArrivalCompleted       = "completed"
)

// Outbound demand states.
const (
	DemandOpen      = "open"
	DemandFulfilled = "fulfilled"
	DemandPartially = "partially_paired"
	DemandUnmatched = "unmatched"
)

// Pairing record states.
const (
	PairPending  = "pending"
	PairPaired   = "paired"
	PairLoaded   = "loaded"
	PairCanceled = "canceled"
)

// Dock states.
const (
	DockFree     = "free"
	DockOccupied = "occupied"
)

// CrossdockConfig fixes the number of dock positions.
type CrossdockConfig struct {
	MaxDocks int
}

// ArrivalLine is one inbound line staged on a dock position.
type ArrivalLine struct {
	ID             string
	SKU            string
	Quantity       int
	PairedQuantity int
	State          string
	Dock           int
	WindowClosed   bool
	Version        int
}

// DemandLine is one outbound requirement that may be paired at the dock.
type DemandLine struct {
	ID              string
	SKU             string
	Quantity        int
	PairingQuantity int
	LoadedQuantity  int
	State           string
}

// PairingRecord is one pairing allocation between an arrival line and a demand
// line.
type PairingRecord struct {
	ID        string
	ArrivalID string
	DemandID  string
	Quantity  int
	State     string
	Sequence  int
}

// PutawayTask is the transfer-to-storage task created when the window closes
// with unpaired quantity.
type PutawayTask struct {
	ID        string
	ArrivalID string
	SKU       string
	Quantity  int
	State     string
}

// WindowCloseResult reports the closing ledger of one arrival line.
type WindowCloseResult struct {
	ArrivalID        string
	UnpairedQuantity int
	Putaway          *PutawayTask
	State            string
}

// DockState is one dock position and its current arrival.
type DockState struct {
	Dock      int
	ArrivalID string
	State     string
}

// WarehouseCrossdockPairing owns dock staging, pairing and putaway ledgers.
type WarehouseCrossdockPairing struct {
	cfg CrossdockConfig
}

// NewWarehouseCrossdockPairing builds an empty crossdock ledger.
func NewWarehouseCrossdockPairing(cfg CrossdockConfig) *WarehouseCrossdockPairing {
	return &WarehouseCrossdockPairing{cfg: cfg}
}

// RegisterArrival stages an inbound line on a free dock position.
func (w *WarehouseCrossdockPairing) RegisterArrival(arrivalID, sku string, qty int) (ArrivalLine, error) {
	return ArrivalLine{}, errNotImplemented
}

// RegisterDemand records an outbound requirement.
func (w *WarehouseCrossdockPairing) RegisterDemand(demandID, sku string, qty int) (DemandLine, error) {
	return DemandLine{}, errNotImplemented
}

// SubmitPairing pairs part of an arrival line against a demand line.
func (w *WarehouseCrossdockPairing) SubmitPairing(arrivalID, demandID string, qty int) (PairingRecord, error) {
	return PairingRecord{}, errNotImplemented
}

// CancelPairing cancels a pending pairing and restores demand quantity only.
func (w *WarehouseCrossdockPairing) CancelPairing(pairingID string) (PairingRecord, error) {
	return PairingRecord{}, errNotImplemented
}

// ConfirmLoaded marks a paired allocation as loaded and may release the dock.
func (w *WarehouseCrossdockPairing) ConfirmLoaded(pairingID string) (PairingRecord, error) {
	return PairingRecord{}, errNotImplemented
}

// CloseWindow closes the pairing window and creates the putaway task.
func (w *WarehouseCrossdockPairing) CloseWindow(arrivalID string) (WindowCloseResult, error) {
	return WindowCloseResult{}, errNotImplemented
}

// PutawayTasks lists the putaway tasks generated for an arrival line.
func (w *WarehouseCrossdockPairing) PutawayTasks(arrivalID string) []PutawayTask {
	return nil
}

// ArrivalOf returns a copy of one arrival line.
func (w *WarehouseCrossdockPairing) ArrivalOf(arrivalID string) (ArrivalLine, bool) {
	return ArrivalLine{}, false
}

// DemandOf returns a copy of one outbound demand.
func (w *WarehouseCrossdockPairing) DemandOf(demandID string) (DemandLine, bool) {
	return DemandLine{}, false
}

// PairingsFor lists the pairing records of an arrival line in creation order.
func (w *WarehouseCrossdockPairing) PairingsFor(arrivalID string) []PairingRecord {
	return nil
}

// DockOccupancy lists every dock position and its current arrival.
func (w *WarehouseCrossdockPairing) DockOccupancy() []DockState {
	return nil
}

// Snapshot serialises the crossdock ledger for recovery.
func (w *WarehouseCrossdockPairing) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the crossdock ledger with a snapshot payload.
func (w *WarehouseCrossdockPairing) Restore(data []byte) error {
	return errNotImplemented
}
