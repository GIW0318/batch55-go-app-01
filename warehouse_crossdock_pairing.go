package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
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

const (
	putawayTaskPending  = "pending"
	snapshotSchemaCross = "gsb-batch55-go-app-warehouse-crossdock-v1"
)

// snapshotDockSlot persists one dock position assignment.
type snapshotDockSlot struct {
	Dock      int    `json:"dock"`
	ArrivalID string `json:"arrival_id"`
}

// snapshotPayload is the serialised crossdock ledger envelope.
type snapshotPayload struct {
	Schema    string             `json:"schema"`
	Config    CrossdockConfig    `json:"config"`
	Arrivals  []ArrivalLine      `json:"arrivals"`
	Demands   []DemandLine       `json:"demands"`
	Pairings  []PairingRecord    `json:"pairings"`
	Tasks     []PutawayTask      `json:"tasks"`
	DockSlots []snapshotDockSlot `json:"dock_slots"`
	PairSeq   int                `json:"pair_seq"`
	TaskSeq   int                `json:"task_seq"`
}

// WarehouseCrossdockPairing owns dock staging, pairing and putaway ledgers.
//
// The mutex serialises every ledger transition. The pairing cap checks and
// the corresponding record/quantity updates happen in one critical section,
// so concurrent submissions can never over-pair an arrival line.
type WarehouseCrossdockPairing struct {
	mu sync.Mutex

	cfg CrossdockConfig

	arrivals map[string]*ArrivalLine
	demands  map[string]*DemandLine
	pairings map[string]*PairingRecord
	tasks    map[string]*PutawayTask

	arrivalOrder []string
	demandOrder  []string
	pairOrder    []string
	taskOrder    []string

	// docks maps a 1-based dock number to the arrival staged on it.
	docks map[int]string

	pairSeq int
	taskSeq int
}

// NewWarehouseCrossdockPairing builds an empty crossdock ledger.
func NewWarehouseCrossdockPairing(cfg CrossdockConfig) *WarehouseCrossdockPairing {
	return &WarehouseCrossdockPairing{
		cfg:      cfg,
		arrivals: make(map[string]*ArrivalLine),
		demands:  make(map[string]*DemandLine),
		pairings: make(map[string]*PairingRecord),
		tasks:    make(map[string]*PutawayTask),
		docks:    make(map[int]string),
	}
}

// RegisterArrival stages an inbound line on a free dock position.
func (w *WarehouseCrossdockPairing) RegisterArrival(arrivalID, sku string, qty int) (ArrivalLine, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if arrivalID == "" || sku == "" || qty <= 0 {
		return ArrivalLine{}, ErrInvalidInput
	}
	if _, exists := w.arrivals[arrivalID]; exists {
		return ArrivalLine{}, ErrArrivalExists
	}

	dock := 0
	for candidate := 1; candidate <= w.cfg.MaxDocks; candidate++ {
		if w.docks[candidate] == "" {
			dock = candidate
			break
		}
	}
	if dock == 0 {
		return ArrivalLine{}, ErrDockBusy
	}

	line := ArrivalLine{
		ID:             arrivalID,
		SKU:            sku,
		Quantity:       qty,
		PairedQuantity: 0,
		State:          ArrivalAtDock,
		Dock:           dock,
		WindowClosed:   false,
		Version:        1,
	}
	w.arrivals[arrivalID] = &line
	w.arrivalOrder = append(w.arrivalOrder, arrivalID)
	w.docks[dock] = arrivalID
	return line, nil
}

// RegisterDemand records an outbound requirement.
func (w *WarehouseCrossdockPairing) RegisterDemand(demandID, sku string, qty int) (DemandLine, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if demandID == "" || sku == "" || qty <= 0 {
		return DemandLine{}, ErrInvalidInput
	}
	if _, exists := w.demands[demandID]; exists {
		return DemandLine{}, ErrDemandExists
	}

	line := DemandLine{
		ID:       demandID,
		SKU:      sku,
		Quantity: qty,
		State:    DemandOpen,
	}
	w.demands[demandID] = &line
	w.demandOrder = append(w.demandOrder, demandID)
	return line, nil
}

// SubmitPairing pairs part of an arrival line against a demand line.
func (w *WarehouseCrossdockPairing) SubmitPairing(arrivalID, demandID string, qty int) (PairingRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if arrivalID == "" || demandID == "" || qty <= 0 {
		return PairingRecord{}, ErrInvalidInput
	}

	arrival, ok := w.arrivals[arrivalID]
	if !ok {
		return PairingRecord{}, ErrArrivalNotFound
	}
	if arrival.WindowClosed {
		return PairingRecord{}, ErrWindowClosed
	}

	demand, ok := w.demands[demandID]
	if !ok {
		return PairingRecord{}, ErrDemandNotFound
	}
	if arrival.SKU != demand.SKU {
		return PairingRecord{}, ErrInvalidInput
	}

	// Both cap checks run before any ledger mutation, so a failed side leaves
	// no pairing record and no quantity changes.
	if qty > arrival.Quantity-arrival.PairedQuantity {
		return PairingRecord{}, ErrOverPair
	}
	if qty > demand.Quantity-demand.PairingQuantity {
		return PairingRecord{}, ErrOverPair
	}

	w.pairSeq++
	record := PairingRecord{
		ID:        fmt.Sprintf("pair-%d", w.pairSeq),
		ArrivalID: arrivalID,
		DemandID:  demandID,
		Quantity:  qty,
		State:     PairPaired,
		Sequence:  w.pairSeq,
	}
	w.pairings[record.ID] = &record
	w.pairOrder = append(w.pairOrder, record.ID)

	arrival.PairedQuantity += qty
	if arrival.PairedQuantity >= arrival.Quantity {
		arrival.State = ArrivalFullyPaired
	} else {
		arrival.State = ArrivalPartiallyPaired
	}
	arrival.Version++

	demand.PairingQuantity += qty
	if demand.PairingQuantity >= demand.Quantity {
		demand.State = DemandFulfilled
	} else {
		demand.State = DemandPartially
	}

	return record, nil
}

// CancelPairing cancels a paired allocation before the window closes and
// restores demand quantity only. The arrival's paired ledger is intentionally
// left untouched so the same allocated batch cannot be paired out twice.
func (w *WarehouseCrossdockPairing) CancelPairing(pairingID string) (PairingRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, ok := w.pairings[pairingID]
	if !ok {
		return PairingRecord{}, ErrPairingNotFound
	}

	arrival := w.arrivals[record.ArrivalID]
	if arrival != nil && arrival.WindowClosed {
		return PairingRecord{}, ErrWindowClosed
	}
	if record.State != PairPaired {
		return PairingRecord{}, ErrPairingState
	}

	record.State = PairCanceled

	if demand := w.demands[record.DemandID]; demand != nil {
		demand.PairingQuantity -= record.Quantity
		switch {
		case demand.PairingQuantity >= demand.Quantity:
			demand.State = DemandFulfilled
		case demand.PairingQuantity > 0:
			demand.State = DemandPartially
		default:
			demand.PairingQuantity = 0
			demand.State = DemandOpen
		}
	}
	if arrival != nil {
		arrival.Version++
	}

	return *record, nil
}

// ConfirmLoaded marks a paired allocation as loaded and releases the arrival
// dock once no paired-but-unloaded record remains for that arrival.
func (w *WarehouseCrossdockPairing) ConfirmLoaded(pairingID string) (PairingRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	record, ok := w.pairings[pairingID]
	if !ok {
		return PairingRecord{}, ErrPairingNotFound
	}
	if record.State != PairPaired {
		return PairingRecord{}, ErrPairingState
	}

	record.State = PairLoaded
	if demand := w.demands[record.DemandID]; demand != nil {
		demand.LoadedQuantity += record.Quantity
	}

	w.releaseDockWhenArrivalFinished(record.ArrivalID)
	if arrival := w.arrivals[record.ArrivalID]; arrival != nil {
		arrival.Version++
	}

	return *record, nil
}

// CloseWindow closes the pairing window for one arrival line and creates the
// single putaway task for any unpaired quantity. It is a one-way transition.
func (w *WarehouseCrossdockPairing) CloseWindow(arrivalID string) (WindowCloseResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	arrival, ok := w.arrivals[arrivalID]
	if !ok {
		return WindowCloseResult{}, ErrArrivalNotFound
	}
	if arrival.WindowClosed {
		return WindowCloseResult{}, ErrWindowClosed
	}

	unpaired := arrival.Quantity - arrival.PairedQuantity
	arrival.WindowClosed = true
	arrival.Version++

	result := WindowCloseResult{
		ArrivalID:        arrivalID,
		UnpairedQuantity: unpaired,
	}

	if unpaired > 0 {
		w.taskSeq++
		task := PutawayTask{
			ID:        fmt.Sprintf("putaway-%d", w.taskSeq),
			ArrivalID: arrivalID,
			SKU:       arrival.SKU,
			Quantity:  unpaired,
			State:     putawayTaskPending,
		}
		stored := task
		w.tasks[task.ID] = &stored
		w.taskOrder = append(w.taskOrder, task.ID)

		taskCopy := task
		result.Putaway = &taskCopy
		arrival.State = ArrivalPutaway
	} else {
		arrival.State = ArrivalCompleted
	}

	result.State = arrival.State
	return result, nil
}

// PutawayTasks lists the putaway tasks generated for an arrival line.
func (w *WarehouseCrossdockPairing) PutawayTasks(arrivalID string) []PutawayTask {
	w.mu.Lock()
	defer w.mu.Unlock()

	tasks := make([]PutawayTask, 0)
	for _, id := range w.taskOrder {
		task := w.tasks[id]
		if task.ArrivalID == arrivalID {
			tasks = append(tasks, *task)
		}
	}
	return tasks
}

// ArrivalOf returns a copy of one arrival line.
func (w *WarehouseCrossdockPairing) ArrivalOf(arrivalID string) (ArrivalLine, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	line, ok := w.arrivals[arrivalID]
	if !ok {
		return ArrivalLine{}, false
	}
	return *line, true
}

// DemandOf returns a copy of one outbound demand.
func (w *WarehouseCrossdockPairing) DemandOf(demandID string) (DemandLine, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	line, ok := w.demands[demandID]
	if !ok {
		return DemandLine{}, false
	}
	return *line, true
}

// PairingsFor lists the pairing records of an arrival line in creation order.
func (w *WarehouseCrossdockPairing) PairingsFor(arrivalID string) []PairingRecord {
	w.mu.Lock()
	defer w.mu.Unlock()

	records := make([]PairingRecord, 0)
	for _, id := range w.pairOrder {
		record := w.pairings[id]
		if record.ArrivalID == arrivalID {
			records = append(records, *record)
		}
	}
	return records
}

// DockOccupancy lists every dock position and its current arrival.
func (w *WarehouseCrossdockPairing) DockOccupancy() []DockState {
	w.mu.Lock()
	defer w.mu.Unlock()

	states := make([]DockState, 0, w.cfg.MaxDocks)
	for dock := 1; dock <= w.cfg.MaxDocks; dock++ {
		arrivalID := w.docks[dock]
		if arrivalID != "" {
			states = append(states, DockState{
				Dock:      dock,
				ArrivalID: arrivalID,
				State:     DockOccupied,
			})
		} else {
			states = append(states, DockState{
				Dock:      dock,
				ArrivalID: "",
				State:     DockFree,
			})
		}
	}
	return states
}

// Snapshot serialises the crossdock ledger for recovery.
func (w *WarehouseCrossdockPairing) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	payload := snapshotPayload{
		Schema:    snapshotSchemaCross,
		Config:    w.cfg,
		Arrivals:  make([]ArrivalLine, 0, len(w.arrivalOrder)),
		Demands:   make([]DemandLine, 0, len(w.demandOrder)),
		Pairings:  make([]PairingRecord, 0, len(w.pairOrder)),
		Tasks:     make([]PutawayTask, 0, len(w.taskOrder)),
		DockSlots: make([]snapshotDockSlot, 0, w.cfg.MaxDocks),
		PairSeq:   w.pairSeq,
		TaskSeq:   w.taskSeq,
	}

	for _, id := range w.arrivalOrder {
		payload.Arrivals = append(payload.Arrivals, *w.arrivals[id])
	}
	for _, id := range w.demandOrder {
		payload.Demands = append(payload.Demands, *w.demands[id])
	}
	for _, id := range w.pairOrder {
		payload.Pairings = append(payload.Pairings, *w.pairings[id])
	}
	for _, id := range w.taskOrder {
		payload.Tasks = append(payload.Tasks, *w.tasks[id])
	}
	for dock := 1; dock <= w.cfg.MaxDocks; dock++ {
		payload.DockSlots = append(payload.DockSlots, snapshotDockSlot{
			Dock:      dock,
			ArrivalID: w.docks[dock],
		})
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode crossdock snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the crossdock ledger with a snapshot payload. The payload
// is fully decoded and validated before the live ledger is touched, so a
// corrupt snapshot leaves the current contents unchanged.
func (w *WarehouseCrossdockPairing) Restore(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if err := validateSnapshotPayload(&payload); err != nil {
		return err
	}

	arrivals := make(map[string]*ArrivalLine, len(payload.Arrivals))
	arrivalOrder := make([]string, 0, len(payload.Arrivals))
	for index := range payload.Arrivals {
		line := payload.Arrivals[index]
		arrivals[line.ID] = &line
		arrivalOrder = append(arrivalOrder, line.ID)
	}

	demands := make(map[string]*DemandLine, len(payload.Demands))
	demandOrder := make([]string, 0, len(payload.Demands))
	for index := range payload.Demands {
		line := payload.Demands[index]
		demands[line.ID] = &line
		demandOrder = append(demandOrder, line.ID)
	}

	pairings := make(map[string]*PairingRecord, len(payload.Pairings))
	pairOrder := make([]string, 0, len(payload.Pairings))
	for index := range payload.Pairings {
		record := payload.Pairings[index]
		pairings[record.ID] = &record
		pairOrder = append(pairOrder, record.ID)
	}

	tasks := make(map[string]*PutawayTask, len(payload.Tasks))
	taskOrder := make([]string, 0, len(payload.Tasks))
	for index := range payload.Tasks {
		task := payload.Tasks[index]
		tasks[task.ID] = &task
		taskOrder = append(taskOrder, task.ID)
	}

	docks := make(map[int]string, len(payload.DockSlots))
	for _, slot := range payload.DockSlots {
		if slot.ArrivalID != "" {
			docks[slot.Dock] = slot.ArrivalID
		}
	}

	w.cfg = payload.Config
	w.arrivals = arrivals
	w.demands = demands
	w.pairings = pairings
	w.tasks = tasks
	w.arrivalOrder = arrivalOrder
	w.demandOrder = demandOrder
	w.pairOrder = pairOrder
	w.taskOrder = taskOrder
	w.docks = docks
	w.pairSeq = payload.PairSeq
	w.taskSeq = payload.TaskSeq
	return nil
}

// releaseDockWhenArrivalFinished frees the arrival's dock once every pairing
// still in the paired state has been loaded. Canceled records are terminal and
// do not hold the dock; a single loaded pairing never releases the dock while
// another paired record for the same arrival remains.
func (w *WarehouseCrossdockPairing) releaseDockWhenArrivalFinished(arrivalID string) {
	for _, id := range w.pairOrder {
		record := w.pairings[id]
		if record.ArrivalID == arrivalID && record.State == PairPaired {
			return
		}
	}
	arrival := w.arrivals[arrivalID]
	if arrival == nil || arrival.Dock <= 0 {
		return
	}
	delete(w.docks, arrival.Dock)
	arrival.Dock = 0
}

func validateSnapshotPayload(payload *snapshotPayload) error {
	bad := func(reason string) error {
		return fmt.Errorf("%w: %s", ErrBadSnapshot, reason)
	}

	if payload.Schema != snapshotSchemaCross {
		return bad("unrecognized snapshot schema")
	}
	if payload.Config.MaxDocks < 0 {
		return bad("invalid dock configuration")
	}

	arrivalIDs := make(map[string]struct{}, len(payload.Arrivals))
	for _, line := range payload.Arrivals {
		if line.ID == "" || line.SKU == "" || line.Quantity <= 0 {
			return bad("invalid arrival line")
		}
		if _, duplicate := arrivalIDs[line.ID]; duplicate {
			return bad("duplicate arrival id")
		}
		arrivalIDs[line.ID] = struct{}{}
		if line.PairedQuantity < 0 || line.PairedQuantity > line.Quantity {
			return bad("arrival paired quantity out of range")
		}
		if line.Dock < 0 || line.Dock > payload.Config.MaxDocks {
			return bad("arrival dock out of range")
		}
	}

	demandIDs := make(map[string]struct{}, len(payload.Demands))
	for _, line := range payload.Demands {
		if line.ID == "" || line.SKU == "" || line.Quantity <= 0 {
			return bad("invalid demand line")
		}
		if _, duplicate := demandIDs[line.ID]; duplicate {
			return bad("duplicate demand id")
		}
		demandIDs[line.ID] = struct{}{}
		if line.PairingQuantity < 0 || line.PairingQuantity > line.Quantity {
			return bad("demand pairing quantity out of range")
		}
		if line.LoadedQuantity < 0 || line.LoadedQuantity > line.PairingQuantity {
			return bad("demand loaded quantity out of range")
		}
	}

	pairingIDs := make(map[string]struct{}, len(payload.Pairings))
	pairSequenceMax := 0
	for _, record := range payload.Pairings {
		if record.ID == "" || record.ArrivalID == "" || record.DemandID == "" || record.Quantity <= 0 {
			return bad("invalid pairing record")
		}
		if _, duplicate := pairingIDs[record.ID]; duplicate {
			return bad("duplicate pairing id")
		}
		pairingIDs[record.ID] = struct{}{}
		if _, ok := arrivalIDs[record.ArrivalID]; !ok {
			return bad("pairing references unknown arrival")
		}
		if _, ok := demandIDs[record.DemandID]; !ok {
			return bad("pairing references unknown demand")
		}
		switch record.State {
		case PairPending, PairPaired, PairLoaded, PairCanceled:
		default:
			return bad("unknown pairing state")
		}
		if record.Sequence <= 0 {
			return bad("invalid pairing sequence")
		}
		if record.Sequence > pairSequenceMax {
			pairSequenceMax = record.Sequence
		}
	}
	if payload.PairSeq < pairSequenceMax {
		return bad("pair sequence counter is behind records")
	}

	taskIDs := make(map[string]struct{}, len(payload.Tasks))
	tasksPerArrival := make(map[string]int)
	for _, task := range payload.Tasks {
		if task.ID == "" || task.ArrivalID == "" || task.SKU == "" || task.Quantity <= 0 {
			return bad("invalid putaway task")
		}
		if _, duplicate := taskIDs[task.ID]; duplicate {
			return bad("duplicate putaway task id")
		}
		taskIDs[task.ID] = struct{}{}
		if _, ok := arrivalIDs[task.ArrivalID]; !ok {
			return bad("putaway task references unknown arrival")
		}
		tasksPerArrival[task.ArrivalID]++
	}
	for _, count := range tasksPerArrival {
		if count > 1 {
			return bad("multiple putaway tasks for one arrival")
		}
	}

	dockByNumber := make(map[int]string, len(payload.DockSlots))
	for _, slot := range payload.DockSlots {
		if slot.Dock < 1 || slot.Dock > payload.Config.MaxDocks {
			return bad("dock number out of range")
		}
		if _, duplicate := dockByNumber[slot.Dock]; duplicate {
			return bad("duplicate dock slot")
		}
		dockByNumber[slot.Dock] = slot.ArrivalID
		if slot.ArrivalID != "" {
			if _, ok := arrivalIDs[slot.ArrivalID]; !ok {
				return bad("dock references unknown arrival")
			}
		}
	}

	arrivalOnDock := make(map[string]int)
	for dock, arrivalID := range dockByNumber {
		if arrivalID == "" {
			continue
		}
		if previous, occupied := arrivalOnDock[arrivalID]; occupied && previous != dock {
			return bad("arrival occupies multiple docks")
		}
		arrivalOnDock[arrivalID] = dock
	}
	for _, line := range payload.Arrivals {
		if line.Dock == 0 {
			continue
		}
		occupant, ok := dockByNumber[line.Dock]
		if !ok || occupant != line.ID {
			return bad("arrival dock assignment is inconsistent")
		}
	}

	return nil
}
