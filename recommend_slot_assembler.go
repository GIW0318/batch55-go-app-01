package task

import (
	"errors"
	"sort"
	"sync"
)

const (
	SlotStatusPending   = "pending"
	SlotStatusSatisfied = "satisfied"
	SlotStatusBorrowed  = "borrowed"
	SlotStatusDegraded  = "degraded"

	AssemblyStatusAssembling = "assembling"
	AssemblyStatusPublished  = "published"
	AssemblyStatusDegraded   = "degraded"
	AssemblyStatusReleased   = "released"

	OccupancyReserved  = "reserved"
	OccupancyDisplayed = "displayed"
	OccupancyReleased  = "released"

	BorrowStatusTransferred = "transferred"
)

var (
	ErrSlotNotFound     = errors.New("recommendation slot not found")
	ErrSlotExists       = errors.New("recommendation slot already configured")
	ErrInvalidConfig    = errors.New("invalid recommendation slot config")
	ErrTooManySlots     = errors.New("too many slots in one page")
	ErrDuplicateSlot    = errors.New("duplicate slot in one page")
	ErrInvalidDemand    = errors.New("invalid slot demand")
	ErrObjectClaimed    = errors.New("candidate already claimed by a slot")
	ErrNoBorrowable     = errors.New("no unreserved candidate available to borrow")
	ErrBorrowDirection  = errors.New("borrow must come from a higher priority slot")
	ErrBorrowQuota      = errors.New("borrow amount exceeds the allowed share")
	ErrBorrowFloor      = errors.New("borrow would leave the lending slot below its floor")
	ErrInvalidBorrow    = errors.New("invalid borrow request")
	ErrRequestNotFound  = errors.New("assembly request not found")
	ErrRequestExists    = errors.New("assembly request already exists")
	ErrAlreadyPublished = errors.New("assembly already published")
	errNotImplemented   = errors.New("not implemented")
)

// AssemblerConfig carries the page-level hard limits.
type AssemblerConfig struct {
	MaxSlots      int
	MaxDemand     int
	BorrowPercent int
}

// Candidate is one ranked object that can be placed in a slot.
type Candidate struct {
	ID       string
	Category string
	Rank     int
}

// SlotConfig is the stable configuration of one recommendation slot.
type SlotConfig struct {
	ID          string
	Priority    int
	Floor       int
	CategoryCap int
	Order       int
}

// SlotState is the per-request view of one slot.
type SlotState struct {
	ID            string
	Priority      int
	Demand        int
	Floor         int
	Status        string
	Items         []string
	Borrowed      int
	DegradeReason string
	Pins          []string
}

// Occupancy is one object-to-slot claim.
type Occupancy struct {
	ObjectID string
	SlotID   string
	State    string
}

// BorrowRecord is one accepted transfer between slots.
type BorrowRecord struct {
	RequestID string
	FromSlot  string
	ToSlot    string
	ObjectIDs []string
	Amount    int
	Status    string
}

// Assembly is the full result of one page assembly.
type Assembly struct {
	RequestID     string
	Status        string
	Slots         []SlotState
	Occupancies   []Occupancy
	Borrows       []BorrowRecord
	DegradeReason string
}

// PoolSnapshot is the occupancy snapshot at request end.
type PoolSnapshot struct {
	RequestID   string
	Occupancies []Occupancy
	Released    bool
}

// pinFallbackReason records that the primary pin was unavailable and the
// single downgrade level (the designated fallback or the top ranked candidate)
// was used instead.
const pinFallbackReason = "pin_unavailable_fallback"

// RecommendSlotAssembler assembles one page of recommendation slots.
//
// Configuration (slot configs and pin chains) is shared across requests and
// guarded by the assembler mutex. Each request owns an assemblyState with its
// own mutex, so operations on the same request serialize while different
// requests proceed in parallel. Every observable Assembly/PoolSnapshot is a
// deep copy taken under the request lock, so readers always see a complete
// old or new state.
type RecommendSlotAssembler struct {
	mu       sync.Mutex
	cfg      AssemblerConfig
	slots    map[string]SlotConfig
	pins     map[string][]string
	requests map[string]*assemblyState
}

// assemblyState is the single ledger of one request: the assembly sheet,
// the occupancy table and the borrow records.
type assemblyState struct {
	mu            sync.Mutex
	id            string
	status        string
	degradeReason string
	released      bool
	slots         []*slotState
	slotByID      map[string]*slotState
	occupancies   []*occupancyState
	occupied      map[string]*occupancyState
	borrows       []BorrowRecord
}

// slotState is the per-request working view of one configured slot.
type slotState struct {
	cfg           SlotConfig
	id            string
	demand        int
	floor         int
	status        string
	reason        string
	pins          []string
	items         []string
	borrowed      int
	pool          []Candidate
	poolIDs       map[string]bool
	categoryCount map[string]int
}

// occupancyState is one row of the occupancy table. Free candidates have no
// row; a row is born when an object is reserved and follows the request
// lifecycle reserved -> displayed -> released.
type occupancyState struct {
	objectID string
	slotID   string
	state    string
}

// NewRecommendSlotAssembler builds an assembler with the given hard limits.
// Zero-valued limits fall back to the contract defaults (8 slots, demand
// 1..20, 30% borrow share).
func NewRecommendSlotAssembler(cfg AssemblerConfig) *RecommendSlotAssembler {
	if cfg.MaxSlots <= 0 {
		cfg.MaxSlots = 8
	}
	if cfg.MaxDemand <= 0 {
		cfg.MaxDemand = 20
	}
	if cfg.BorrowPercent <= 0 {
		cfg.BorrowPercent = 30
	}
	return &RecommendSlotAssembler{
		cfg:      cfg,
		slots:    make(map[string]SlotConfig),
		pins:     make(map[string][]string),
		requests: make(map[string]*assemblyState),
	}
}

// ensureLocked initializes maps and contract defaults for a zero-value
// assembler. Callers must hold a.mu.
func (a *RecommendSlotAssembler) ensureLocked() {
	if a.slots == nil {
		a.slots = make(map[string]SlotConfig)
	}
	if a.pins == nil {
		a.pins = make(map[string][]string)
	}
	if a.requests == nil {
		a.requests = make(map[string]*assemblyState)
	}
	if a.cfg.MaxSlots <= 0 {
		a.cfg.MaxSlots = 8
	}
	if a.cfg.MaxDemand <= 0 {
		a.cfg.MaxDemand = 20
	}
	if a.cfg.BorrowPercent <= 0 {
		a.cfg.BorrowPercent = 30
	}
}

// ConfigureSlot registers the stable configuration of a slot. A slot ID can
// only be configured once.
func (a *RecommendSlotAssembler) ConfigureSlot(cfg SlotConfig) error {
	if cfg.ID == "" {
		return ErrInvalidConfig
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.ensureLocked()
	if _, exists := a.slots[cfg.ID]; exists {
		return ErrSlotExists
	}
	a.slots[cfg.ID] = cfg
	return nil
}

// SetPin records the ordered pin chain of a slot. The first ID is the pinned
// object; the optional second ID is the one-level fallback used when the pin
// is missing. The returned SlotState is the configured (pending) view.
func (a *RecommendSlotAssembler) SetPin(slotID string, objectIDs []string) (SlotState, error) {
	a.mu.Lock()
	cfg, ok := a.slots[slotID]
	if !ok {
		a.mu.Unlock()
		return SlotState{}, ErrSlotNotFound
	}
	pins := cloneStrings(objectIDs)
	a.pins[slotID] = pins
	a.mu.Unlock()
	return SlotState{
		ID:       slotID,
		Priority: cfg.Priority,
		Floor:    cfg.Floor,
		Status:   SlotStatusPending,
		Pins:     cloneStrings(pins),
	}, nil
}

// AssemblePage validates the page and builds the complete assembly sheet for
// requestID. All validation happens before the request ledger is published.
func (a *RecommendSlotAssembler) AssemblePage(requestID string, slotIDs []string, demands map[string]int, candidates map[string][]Candidate) (Assembly, error) {
	a.mu.Lock()
	a.ensureLocked()
	if _, exists := a.requests[requestID]; exists {
		a.mu.Unlock()
		return Assembly{}, ErrRequestExists
	}
	if len(slotIDs) > a.cfg.MaxSlots {
		a.mu.Unlock()
		return Assembly{}, ErrTooManySlots
	}
	seen := make(map[string]bool, len(slotIDs))
	for _, slotID := range slotIDs {
		if seen[slotID] {
			a.mu.Unlock()
			return Assembly{}, ErrDuplicateSlot
		}
		seen[slotID] = true
	}

	slots := make([]*slotState, 0, len(slotIDs))
	for _, slotID := range slotIDs {
		cfg, ok := a.slots[slotID]
		if !ok {
			a.mu.Unlock()
			return Assembly{}, ErrSlotNotFound
		}
		demand := demands[slotID]
		if demand < 1 || demand > a.cfg.MaxDemand {
			a.mu.Unlock()
			return Assembly{}, ErrInvalidDemand
		}
		pool := normalizeCandidates(candidates[slotID])
		poolIDs := make(map[string]bool, len(pool))
		for _, candidate := range pool {
			poolIDs[candidate.ID] = true
		}
		slots = append(slots, &slotState{
			cfg:           cfg,
			id:            slotID,
			demand:        demand,
			floor:         cfg.Floor,
			status:        SlotStatusPending,
			pins:          cloneStrings(a.pins[slotID]),
			pool:          pool,
			poolIDs:       poolIDs,
			categoryCount: make(map[string]int),
		})
	}
	a.mu.Unlock()

	request := &assemblyState{
		id:       requestID,
		status:   AssemblyStatusAssembling,
		slotByID: make(map[string]*slotState, len(slots)),
		occupied: make(map[string]*occupancyState),
	}
	for _, slot := range slots {
		request.slots = append(request.slots, slot)
		request.slotByID[slot.id] = slot
	}

	a.mu.Lock()
	if _, exists := a.requests[requestID]; exists {
		a.mu.Unlock()
		return Assembly{}, ErrRequestExists
	}
	a.requests[requestID] = request
	a.mu.Unlock()

	request.mu.Lock()
	defer request.mu.Unlock()

	processingOrder := make([]int, len(slots))
	for index := range processingOrder {
		processingOrder[index] = index
	}
	sort.SliceStable(processingOrder, func(i, j int) bool {
		left := slots[processingOrder[i]]
		right := slots[processingOrder[j]]
		if left.cfg.Priority != right.cfg.Priority {
			return left.cfg.Priority > right.cfg.Priority
		}
		if left.cfg.Order != right.cfg.Order {
			return left.cfg.Order < right.cfg.Order
		}
		return processingOrder[i] < processingOrder[j]
	})

	claim := func(slot *slotState, candidate Candidate) {
		occupancy := &occupancyState{
			objectID: candidate.ID,
			slotID:   slot.id,
			state:    OccupancyReserved,
		}
		request.occupancies = append(request.occupancies, occupancy)
		request.occupied[candidate.ID] = occupancy
		slot.items = append(slot.items, candidate.ID)
		if candidate.Category != "" {
			slot.categoryCount[candidate.Category]++
		}
	}
	claimID := func(slot *slotState, objectID string) {
		candidate := Candidate{ID: objectID}
		for _, pooled := range slot.pool {
			if pooled.ID == objectID {
				candidate = pooled
				break
			}
		}
		claim(slot, candidate)
	}
	canClaim := func(slot *slotState, objectID string) bool {
		if objectID == "" || request.occupied[objectID] != nil {
			return false
		}
		return slot.poolIDs[objectID]
	}

	// Phase 1: every pin is adjudicated before priority-based reservations.
	// Pinned slots themselves are ordered by priority (then Order), so a pin
	// on a lower-priority slot still beats every ordinary candidate.
	for _, index := range processingOrder {
		slot := slots[index]
		if len(slot.pins) == 0 {
			continue
		}
		primary := slot.pins[0]
		if canClaim(slot, primary) {
			claimID(slot, primary)
			continue
		}

		// The pin is missing (delisted) or already lost the cross-slot race:
		// downgrade exactly one level to the registered fallback, otherwise
		// take the first rank-eligible candidate as the backstop.
		fallback := ""
		if len(slot.pins) >= 2 && canClaim(slot, slot.pins[1]) {
			fallback = slot.pins[1]
		} else {
			for _, candidate := range slot.pool {
				if request.occupied[candidate.ID] != nil {
					continue
				}
				if slot.cfg.CategoryCap > 0 && slot.categoryCount[candidate.Category] >= slot.cfg.CategoryCap {
					continue
				}
				fallback = candidate.ID
				break
			}
		}
		slot.status = SlotStatusDegraded
		slot.reason = pinFallbackReason
		if fallback != "" {
			claimID(slot, fallback)
		}
	}

	// Phase 2: high-priority slots reserve their demand in Rank order before
	// lower-priority slots. Over-cap categories and already-claimed objects are
	// skipped; the normalized pool already sorted by Rank and deduped.
	for _, index := range processingOrder {
		slot := slots[index]
		needed := slot.demand - len(slot.items)
		for _, candidate := range slot.pool {
			if needed <= 0 {
				break
			}
			if request.occupied[candidate.ID] != nil {
				continue
			}
			if slot.cfg.CategoryCap > 0 && slot.categoryCount[candidate.Category] >= slot.cfg.CategoryCap {
				continue
			}
			claim(slot, candidate)
			needed--
		}
		if slot.status != SlotStatusDegraded {
			if len(slot.items) >= slot.demand {
				slot.status = SlotStatusSatisfied
			} else {
				slot.status = SlotStatusPending
			}
		}
	}

	return request.snapshot(), nil
}

// ReserveCandidate manually reserves one object for a slot of a request.
// Cross-slot exclusivity is enforced exactly like assembly reservations.
func (a *RecommendSlotAssembler) ReserveCandidate(requestID, slotID, objectID string) (Occupancy, error) {
	request, err := a.requestFor(requestID)
	if err != nil {
		return Occupancy{}, err
	}
	request.mu.Lock()
	defer request.mu.Unlock()

	slot := request.slotByID[slotID]
	if slot == nil {
		return Occupancy{}, ErrSlotNotFound
	}
	if objectID == "" {
		return Occupancy{}, ErrInvalidConfig
	}
	if existing := request.occupied[objectID]; existing != nil {
		return Occupancy{}, ErrObjectClaimed
	}
	occupancy := &occupancyState{
		objectID: objectID,
		slotID:   slotID,
		state:    OccupancyReserved,
	}
	request.occupancies = append(request.occupancies, occupancy)
	request.occupied[objectID] = occupancy
	slot.items = append(slot.items, objectID)
	for _, candidate := range slot.pool {
		if candidate.ID == objectID && candidate.Category != "" {
			slot.categoryCount[candidate.Category]++
			break
		}
	}
	return Occupancy{ObjectID: objectID, SlotID: slotID, State: OccupancyReserved}, nil
}

// BorrowFrom transfers previously unreserved candidates of a higher-priority
// slot into a lower-priority slot. Every rule is validated before any state
// change, so a rejected borrow is an all-or-nothing no-op.
func (a *RecommendSlotAssembler) BorrowFrom(requestID, fromSlotID, toSlotID string, objectIDs []string) (BorrowRecord, error) {
	request, err := a.requestFor(requestID)
	if err != nil {
		return BorrowRecord{}, err
	}
	request.mu.Lock()
	defer request.mu.Unlock()

	from := request.slotByID[fromSlotID]
	to := request.slotByID[toSlotID]
	if from == nil || to == nil {
		return BorrowRecord{}, ErrSlotNotFound
	}
	if from.cfg.Priority <= to.cfg.Priority {
		return BorrowRecord{}, ErrBorrowDirection
	}

	amount := len(objectIDs)
	if amount == 0 {
		return BorrowRecord{}, ErrInvalidBorrow
	}
	for _, objectID := range objectIDs {
		if objectID == "" {
			return BorrowRecord{}, ErrInvalidBorrow
		}
	}

	quota := to.demand * a.cfg.BorrowPercent / 100
	if amount > quota {
		return BorrowRecord{}, ErrBorrowQuota
	}

	for _, objectID := range objectIDs {
		if !from.poolIDs[objectID] {
			return BorrowRecord{}, ErrNoBorrowable
		}
		if request.occupied[objectID] != nil {
			return BorrowRecord{}, ErrObjectClaimed
		}
	}

	freeCandidates := 0
	for _, candidate := range from.pool {
		if request.occupied[candidate.ID] == nil {
			freeCandidates++
		}
	}
	if freeCandidates-amount < effectiveFloor(from.floor) {
		return BorrowRecord{}, ErrBorrowFloor
	}

	record := BorrowRecord{
		RequestID: requestID,
		FromSlot:  fromSlotID,
		ToSlot:    toSlotID,
		ObjectIDs: cloneStrings(objectIDs),
		Amount:    amount,
		Status:    BorrowStatusTransferred,
	}
	request.borrows = append(request.borrows, record)
	to.borrowed += amount
	to.status = SlotStatusBorrowed

	for _, objectID := range objectIDs {
		occupancy := &occupancyState{
			objectID: objectID,
			slotID:   toSlotID,
			state:    OccupancyReserved,
		}
		request.occupancies = append(request.occupancies, occupancy)
		request.occupied[objectID] = occupancy
		to.items = append(to.items, objectID)
	}

	return BorrowRecord{
		RequestID: record.RequestID,
		FromSlot:  record.FromSlot,
		ToSlot:    record.ToSlot,
		ObjectIDs: cloneStrings(record.ObjectIDs),
		Amount:    record.Amount,
		Status:    record.Status,
	}, nil
}

// ValidateQuota checks a borrow amount against the slot demand and the
// configured borrow share (integer floor). The slotID identifies the slot the
// quota belongs to; the numeric contract is independent of stored config.
func (a *RecommendSlotAssembler) ValidateQuota(slotID string, demand, borrow int) error {
	_ = slotID
	a.mu.Lock()
	a.ensureLocked()
	maxDemand := a.cfg.MaxDemand
	percent := a.cfg.BorrowPercent
	a.mu.Unlock()

	if demand < 1 || demand > maxDemand {
		return ErrInvalidDemand
	}
	if borrow < 0 {
		return ErrInvalidBorrow
	}
	quota := demand * percent / 100
	if borrow > quota {
		return ErrBorrowQuota
	}
	return nil
}

// Publish closes the assembly: the sheet becomes published and every
// occupancy becomes displayed. Publishing an already published sheet fails
// with ErrAlreadyPublished.
func (a *RecommendSlotAssembler) Publish(requestID string) (Assembly, error) {
	request, err := a.requestFor(requestID)
	if err != nil {
		return Assembly{}, err
	}
	request.mu.Lock()
	defer request.mu.Unlock()

	if request.status == AssemblyStatusPublished {
		return Assembly{}, ErrAlreadyPublished
	}
	request.status = AssemblyStatusPublished
	for _, occupancy := range request.occupancies {
		occupancy.state = OccupancyDisplayed
	}
	return request.snapshot(), nil
}

// Degrade marks one slot degraded with a reason and marks the assembly
// degraded. Occupancy rows and slot items are retained in full.
func (a *RecommendSlotAssembler) Degrade(requestID, slotID, reason string) (Assembly, error) {
	request, err := a.requestFor(requestID)
	if err != nil {
		return Assembly{}, err
	}
	request.mu.Lock()
	defer request.mu.Unlock()

	slot := request.slotByID[slotID]
	if slot == nil {
		return Assembly{}, ErrSlotNotFound
	}
	slot.status = SlotStatusDegraded
	slot.reason = reason
	request.status = AssemblyStatusDegraded
	request.degradeReason = reason
	return request.snapshot(), nil
}

// SnapshotPool returns the current occupancy table and the release marker.
func (a *RecommendSlotAssembler) SnapshotPool(requestID string) (PoolSnapshot, error) {
	request, err := a.requestFor(requestID)
	if err != nil {
		return PoolSnapshot{}, err
	}
	request.mu.Lock()
	defer request.mu.Unlock()

	snapshot := PoolSnapshot{
		RequestID: requestID,
		Released:  request.released,
	}
	for _, occupancy := range request.occupancies {
		snapshot.Occupancies = append(snapshot.Occupancies, Occupancy{
			ObjectID: occupancy.objectID,
			SlotID:   occupancy.slotID,
			State:    occupancy.state,
		})
	}
	return snapshot, nil
}

// Release marks every occupancy of the request as released and closes the
// assembly as released. The rows are retained for audit but no object remains
// in a reserved/displayed state.
func (a *RecommendSlotAssembler) Release(requestID string) error {
	request, err := a.requestFor(requestID)
	if err != nil {
		return err
	}
	request.mu.Lock()
	defer request.mu.Unlock()

	for _, occupancy := range request.occupancies {
		occupancy.state = OccupancyReleased
	}
	request.released = true
	request.status = AssemblyStatusReleased
	return nil
}

// Assembly returns a deep copy of the request assembly sheet.
func (a *RecommendSlotAssembler) Assembly(requestID string) (Assembly, bool) {
	request, err := a.requestFor(requestID)
	if err != nil {
		return Assembly{}, false
	}
	request.mu.Lock()
	defer request.mu.Unlock()
	return request.snapshot(), true
}

func (a *RecommendSlotAssembler) requestFor(requestID string) (*assemblyState, error) {
	a.mu.Lock()
	request := a.requests[requestID]
	a.mu.Unlock()
	if request == nil {
		return nil, ErrRequestNotFound
	}
	return request, nil
}

// snapshot builds a deep copy of the assembly. Callers must hold request.mu
// (or the request must not be published yet).
func (r *assemblyState) snapshot() Assembly {
	assembly := Assembly{
		RequestID:     r.id,
		Status:        r.status,
		DegradeReason: r.degradeReason,
	}
	for _, slot := range r.slots {
		assembly.Slots = append(assembly.Slots, SlotState{
			ID:            slot.id,
			Priority:      slot.cfg.Priority,
			Demand:        slot.demand,
			Floor:         slot.cfg.Floor,
			Status:        slot.status,
			Items:         cloneStrings(slot.items),
			Borrowed:      slot.borrowed,
			DegradeReason: slot.reason,
			Pins:          cloneStrings(slot.pins),
		})
	}
	for _, occupancy := range r.occupancies {
		assembly.Occupancies = append(assembly.Occupancies, Occupancy{
			ObjectID: occupancy.objectID,
			SlotID:   occupancy.slotID,
			State:    occupancy.state,
		})
	}
	for _, record := range r.borrows {
		assembly.Borrows = append(assembly.Borrows, BorrowRecord{
			RequestID: record.RequestID,
			FromSlot:  record.FromSlot,
			ToSlot:    record.ToSlot,
			ObjectIDs: cloneStrings(record.ObjectIDs),
			Amount:    record.Amount,
			Status:    record.Status,
		})
	}
	return assembly
}

func cloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

// normalizeCandidates sorts candidates by Rank ascending with a stable sort
// for equal ranks, drops empty IDs and keeps the first occurrence of each
// object ID.
func normalizeCandidates(candidates []Candidate) []Candidate {
	sorted := append([]Candidate(nil), candidates...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Rank < sorted[j].Rank
	})
	normalized := make([]Candidate, 0, len(sorted))
	seen := make(map[string]bool, len(sorted))
	for _, candidate := range sorted {
		if candidate.ID == "" || seen[candidate.ID] {
			continue
		}
		seen[candidate.ID] = true
		normalized = append(normalized, candidate)
	}
	return normalized
}

// effectiveFloor is max(1, floor): a configured floor of zero still keeps at
// least one unreserved candidate in the lending slot.
func effectiveFloor(floor int) int {
	if floor < 1 {
		return 1
	}
	return floor
}
