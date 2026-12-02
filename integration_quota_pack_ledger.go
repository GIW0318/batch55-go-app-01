package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrClientNotFound      = errors.New("no quota packs for client")
	ErrPackExists          = errors.New("quota pack already credited")
	ErrPackNotFound        = errors.New("quota pack not found")
	ErrReservationExists   = errors.New("call already has a reservation")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrReservationClosed   = errors.New("reservation is already closed")
	ErrInsufficientQuota   = errors.New("insufficient available quota")
	ErrInvalidUnits        = errors.New("units must be positive")
	ErrInvalidExpiry       = errors.New("expiry must be set")
	ErrInvalidTTL          = errors.New("reservation ttl must be positive")
	ErrSnapshotCorrupted   = errors.New("snapshot data is corrupted")
	ErrInvalidPackID       = errors.New("pack id must be set")
	ErrInvalidClientID     = errors.New("client id must be set")
	ErrInvalidCallID       = errors.New("call id must be set")
)

// PackStatus is the lifecycle state of one quota pack.
type PackStatus string

const (
	PackActive    PackStatus = "active"
	PackExpired   PackStatus = "expired"
	PackExhausted PackStatus = "exhausted"
)

// ReservationStatus is the lifecycle state of one call reservation.
type ReservationStatus string

const (
	ReservationReserved ReservationStatus = "reserved"
	ReservationSettled  ReservationStatus = "settled"
	ReservationReleased ReservationStatus = "released"
	ReservationTimedOut ReservationStatus = "timed_out"
)

// LedgerStatus is the state of one per-pack deduction line.
type LedgerStatus string

const (
	LedgerReserved LedgerStatus = "reserved"
	LedgerSettled  LedgerStatus = "settled"
	LedgerReleased LedgerStatus = "released"
)

// PackBalance is a read-only snapshot of one pack's accounting.
type PackBalance struct {
	PackID    string
	ClientID  string
	Units     int64
	Used      int64
	Reserved  int64
	Available int64
	Voided    int64
	ExpiresAt time.Time
	Status    PackStatus
}

// Allocation is the part of a reservation held in one pack.
type Allocation struct {
	PackID string
	Units  int64
}

// Reservation records the quota held for one API call.
type Reservation struct {
	CallID      string
	ClientID    string
	Declared    int64
	Allocations []Allocation
	Status      ReservationStatus
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// Settlement reports how many declared units were refunded and how many extra
// units had to be taken from the client's remaining packs.
type Settlement struct {
	CallID    string
	Declared  int64
	Actual    int64
	Refunded  int64
	Extra     int64
	Status    ReservationStatus
	SettledAt time.Time
}

// LedgerEntry is one deduction line for a call in one pack.
type LedgerEntry struct {
	CallID   string
	ClientID string
	PackID   string
	Units    int64
	Status   LedgerStatus
	At       time.Time
}

// IntegrationQuotaPackLedger owns quota packs, call reservations and the
// per-pack deduction ledger.
type IntegrationQuotaPackLedger struct {
	mu             sync.RWMutex
	reservationTTL time.Duration
	packs          map[string]*quotaPack
	clients        map[string]bool
	reservations   map[string]*Reservation
	settlements    map[string]*Settlement
	entries        []*LedgerEntry
}

type quotaPack struct {
	id        string
	clientID  string
	units     int64
	used      int64
	reserved  int64
	expiresAt time.Time
	status    PackStatus
}

// NewIntegrationQuotaPackLedger builds an empty quota book. Reservations that
// are not settled within reservationTTL are returned to their packs by
// ReapTimedOut.
func NewIntegrationQuotaPackLedger(reservationTTL time.Duration) *IntegrationQuotaPackLedger {
	return &IntegrationQuotaPackLedger{
		reservationTTL: reservationTTL,
		packs:          make(map[string]*quotaPack),
		clients:        make(map[string]bool),
		reservations:   make(map[string]*Reservation),
		settlements:    make(map[string]*Settlement),
	}
}

// CreditPack adds a batch of quota units that expires at a fixed instant.
func (l *IntegrationQuotaPackLedger) CreditPack(packID, clientID string, units int64, expiresAt time.Time) error {
	if packID == "" {
		return ErrInvalidPackID
	}
	if clientID == "" {
		return ErrInvalidClientID
	}
	if units <= 0 {
		return ErrInvalidUnits
	}
	if expiresAt.IsZero() {
		return ErrInvalidExpiry
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.packs[packID]; exists {
		return ErrPackExists
	}
	l.packs[packID] = &quotaPack{
		id:        packID,
		clientID:  clientID,
		units:     units,
		expiresAt: expiresAt,
		status:    PackActive,
	}
	l.clients[clientID] = true
	return nil
}

// AvailableUnits returns the units a client may still reserve at the given
// instant, ignoring expired packs.
func (l *IntegrationQuotaPackLedger) AvailableUnits(clientID string, at time.Time) (int64, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if !l.clients[clientID] {
		return 0, ErrClientNotFound
	}

	var available int64
	for _, pack := range l.packs {
		if pack.clientID != clientID || !packActiveAt(pack, at) {
			continue
		}
		available += packFree(pack)
	}
	return available, nil
}

// Reserve holds declared units for a call, taking them from packs in expiry
// order. The order is intentional: units that expire first are consumed first,
// so later calls cannot strand soon-to-expire units behind a later pack.
func (l *IntegrationQuotaPackLedger) Reserve(callID, clientID string, declared int64, at time.Time) (Reservation, error) {
	if callID == "" {
		return Reservation{}, ErrInvalidCallID
	}
	if clientID == "" {
		return Reservation{}, ErrInvalidClientID
	}
	if declared <= 0 {
		return Reservation{}, ErrInvalidUnits
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.reservationTTL <= 0 {
		return Reservation{}, ErrInvalidTTL
	}
	if _, exists := l.reservations[callID]; exists {
		return Reservation{}, ErrReservationExists
	}
	if !l.clients[clientID] {
		return Reservation{}, ErrClientNotFound
	}

	candidates := l.activePacksAt(clientID, at)
	var available int64
	for _, pack := range candidates {
		available += packFree(pack)
	}
	if available < declared {
		return Reservation{}, ErrInsufficientQuota
	}

	reservation := &Reservation{
		CallID:    callID,
		ClientID:  clientID,
		Declared:  declared,
		Status:    ReservationReserved,
		CreatedAt: at,
		ExpiresAt: at.Add(l.reservationTTL),
	}

	remaining := declared
	for _, pack := range candidates {
		if remaining == 0 {
			break
		}
		take := packFree(pack)
		if take > remaining {
			take = remaining
		}
		if take == 0 {
			continue
		}
		pack.reserved += take
		reservation.Allocations = append(reservation.Allocations, Allocation{PackID: pack.id, Units: take})
		l.entries = append(l.entries, &LedgerEntry{
			CallID:   callID,
			ClientID: clientID,
			PackID:   pack.id,
			Units:    take,
			Status:   LedgerReserved,
			At:       at,
		})
		remaining -= take
	}

	l.reservations[callID] = reservation
	return cloneReservation(reservation), nil
}

// Settle converts a reservation into actual usage, refunding unused declared
// units or charging extra units.
func (l *IntegrationQuotaPackLedger) Settle(callID string, actual int64, at time.Time) (Settlement, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	reservation, exists := l.reservations[callID]
	if !exists {
		return Settlement{}, ErrReservationNotFound
	}
	if reservation.Status == ReservationSettled {
		if settlement, ok := l.settlements[callID]; ok {
			return *settlement, nil
		}
		return Settlement{}, ErrReservationClosed
	}
	if reservation.Status != ReservationReserved {
		return Settlement{}, ErrReservationClosed
	}
	if actual < 0 {
		return Settlement{}, ErrInvalidUnits
	}

	usedByPack := make(map[string]int64)
	remainingActual := actual
	for _, allocation := range reservation.Allocations {
		if remainingActual == 0 {
			break
		}
		take := allocation.Units
		if take > remainingActual {
			take = remainingActual
		}
		usedByPack[allocation.PackID] += take
		remainingActual -= take
	}

	extra := int64(0)
	if remainingActual > 0 {
		extra = remainingActual
		candidates := l.activePacksAt(reservation.ClientID, at)
		var available int64
		for _, pack := range candidates {
			available += packFree(pack)
		}
		if available < extra {
			return Settlement{}, ErrInsufficientQuota
		}
		for _, pack := range candidates {
			if remainingActual == 0 {
				break
			}
			take := packFree(pack)
			if take > remainingActual {
				take = remainingActual
			}
			if take == 0 {
				continue
			}
			usedByPack[pack.id] += take
			remainingActual -= take
		}
	}

	// All checks passed. Commit the reservation change and its final per-pack
	// deduction lines together while the ledger lock is held.
	for _, allocation := range reservation.Allocations {
		pack := l.packs[allocation.PackID]
		pack.reserved -= allocation.Units
	}
	for packID, units := range usedByPack {
		l.packs[packID].used += units
	}

	reservation.Status = ReservationSettled
	settlement := &Settlement{
		CallID:    callID,
		Declared:  reservation.Declared,
		Actual:    actual,
		Refunded:  nonNegative(reservation.Declared - actual),
		Extra:     extra,
		Status:    ReservationSettled,
		SettledAt: at,
	}
	l.settlements[callID] = settlement

	replacement := make([]LedgerEntry, 0, len(usedByPack))
	for packID, units := range usedByPack {
		if units == 0 {
			continue
		}
		replacement = append(replacement, LedgerEntry{
			CallID:   callID,
			ClientID: reservation.ClientID,
			PackID:   packID,
			Units:    units,
			Status:   LedgerSettled,
			At:       at,
		})
	}
	sortLedgerEntries(replacement, l.packs)
	l.replaceCallEntries(callID, replacement)

	return *settlement, nil
}

// Release returns every unit held by a reservation to its original pack.
func (l *IntegrationQuotaPackLedger) Release(callID string, at time.Time) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	reservation, exists := l.reservations[callID]
	if !exists {
		return ErrReservationNotFound
	}
	switch reservation.Status {
	case ReservationReleased, ReservationTimedOut:
		return nil
	case ReservationSettled:
		return ErrReservationClosed
	case ReservationReserved:
		l.releaseReservation(reservation, ReservationReleased, at)
		return nil
	default:
		return ErrReservationClosed
	}
}

// ReapTimedOut releases reservations whose TTL elapsed at the given instant.
func (l *IntegrationQuotaPackLedger) ReapTimedOut(at time.Time) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	timedOut := make([]*Reservation, 0)
	for _, reservation := range l.reservations {
		if reservation.Status != ReservationReserved {
			continue
		}
		if !at.Before(reservation.ExpiresAt) {
			timedOut = append(timedOut, reservation)
		}
	}
	sort.Slice(timedOut, func(i, j int) bool {
		if timedOut[i].CreatedAt.Equal(timedOut[j].CreatedAt) {
			return timedOut[i].CallID < timedOut[j].CallID
		}
		return timedOut[i].CreatedAt.Before(timedOut[j].CreatedAt)
	})

	reaped := make([]string, 0, len(timedOut))
	for _, reservation := range timedOut {
		l.releaseReservation(reservation, ReservationTimedOut, at)
		reaped = append(reaped, reservation.CallID)
	}
	return reaped, nil
}

// ExpirePacks marks packs whose expiry has arrived and voids their unused
// units for new reservations.
func (l *IntegrationQuotaPackLedger) ExpirePacks(at time.Time) ([]string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	expired := make([]*quotaPack, 0)
	for _, pack := range l.packs {
		if pack.status != PackActive || at.Before(pack.expiresAt) {
			continue
		}
		pack.status = PackExpired
		expired = append(expired, pack)
	}
	sort.Slice(expired, func(i, j int) bool {
		if expired[i].expiresAt.Equal(expired[j].expiresAt) {
			return expired[i].id < expired[j].id
		}
		return expired[i].expiresAt.Before(expired[j].expiresAt)
	})

	ids := make([]string, 0, len(expired))
	for _, pack := range expired {
		ids = append(ids, pack.id)
	}
	return ids, nil
}

// Ledger returns the deduction lines of one client in recording order.
func (l *IntegrationQuotaPackLedger) Ledger(clientID string) ([]LedgerEntry, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	if !l.clients[clientID] {
		return nil, ErrClientNotFound
	}
	entries := make([]LedgerEntry, 0)
	for _, entry := range l.entries {
		if entry.ClientID == clientID {
			entries = append(entries, *entry)
		}
	}
	return entries, nil
}

// PackBalance returns the pack's units, usage, reservations, voided units and
// availability.
func (l *IntegrationQuotaPackLedger) PackBalance(packID string) (PackBalance, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	pack, exists := l.packs[packID]
	if !exists {
		return PackBalance{}, ErrPackNotFound
	}
	available := int64(0)
	voided := int64(0)
	if pack.status == PackExpired {
		voided = nonNegative(packFree(pack))
	} else {
		available = packFree(pack)
	}
	return PackBalance{
		PackID:    pack.id,
		ClientID:  pack.clientID,
		Units:     pack.units,
		Used:      pack.used,
		Reserved:  pack.reserved,
		Available: available,
		Voided:    voided,
		ExpiresAt: pack.expiresAt,
		Status:    packDerivedStatus(pack),
	}, nil
}

// Reservation returns one call reservation.
func (l *IntegrationQuotaPackLedger) Reservation(callID string) (Reservation, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	reservation, exists := l.reservations[callID]
	if !exists {
		return Reservation{}, ErrReservationNotFound
	}
	return cloneReservation(reservation), nil
}

// PackStatus returns the pack lifecycle state.
func (l *IntegrationQuotaPackLedger) PackStatus(packID string) (PackStatus, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	pack, exists := l.packs[packID]
	if !exists {
		return "", ErrPackNotFound
	}
	return packDerivedStatus(pack), nil
}

// Snapshot serializes packs, reservations, settlements and ledger lines.
func (l *IntegrationQuotaPackLedger) Snapshot() ([]byte, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	state := snapshotState{
		Version:        snapshotVersion,
		ReservationTTL: int64(l.reservationTTL),
		Packs:          make([]packSnapshot, 0, len(l.packs)),
		Clients:        make([]string, 0, len(l.clients)),
		Reservations:   make([]Reservation, 0, len(l.reservations)),
		Settlements:    make([]Settlement, 0, len(l.settlements)),
		Entries:        make([]LedgerEntry, 0, len(l.entries)),
	}
	for _, pack := range l.packs {
		state.Packs = append(state.Packs, packSnapshot{
			ID:        pack.id,
			ClientID:  pack.clientID,
			Units:     pack.units,
			Used:      pack.used,
			Reserved:  pack.reserved,
			ExpiresAt: pack.expiresAt,
			Status:    pack.status,
		})
	}
	for clientID := range l.clients {
		state.Clients = append(state.Clients, clientID)
	}
	for _, reservation := range l.reservations {
		state.Reservations = append(state.Reservations, cloneReservation(reservation))
	}
	for _, settlement := range l.settlements {
		state.Settlements = append(state.Settlements, *settlement)
	}
	for _, entry := range l.entries {
		state.Entries = append(state.Entries, *entry)
	}
	sort.Slice(state.Packs, func(i, j int) bool { return state.Packs[i].ID < state.Packs[j].ID })
	sort.Strings(state.Clients)
	sort.Slice(state.Reservations, func(i, j int) bool { return state.Reservations[i].CallID < state.Reservations[j].CallID })
	sort.Slice(state.Settlements, func(i, j int) bool { return state.Settlements[i].CallID < state.Settlements[j].CallID })
	return json.Marshal(state)
}

// Restore replaces the in-memory book with snapshot data.
func (l *IntegrationQuotaPackLedger) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrSnapshotCorrupted
	}

	var state snapshotState
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrSnapshotCorrupted
	}
	packs, clients, reservations, settlements, entries, err := validateSnapshot(state)
	if err != nil {
		return ErrSnapshotCorrupted
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.reservationTTL = time.Duration(state.ReservationTTL)
	l.packs = packs
	l.clients = clients
	l.reservations = reservations
	l.settlements = settlements
	l.entries = entries
	return nil
}

const snapshotVersion = 1

type snapshotState struct {
	Version        int            `json:"version"`
	ReservationTTL int64          `json:"reservation_ttl"`
	Packs          []packSnapshot `json:"packs"`
	Clients        []string       `json:"clients"`
	Reservations   []Reservation  `json:"reservations"`
	Settlements    []Settlement   `json:"settlements"`
	Entries        []LedgerEntry  `json:"entries"`
}

type packSnapshot struct {
	ID        string     `json:"id"`
	ClientID  string     `json:"client_id"`
	Units     int64      `json:"units"`
	Used      int64      `json:"used"`
	Reserved  int64      `json:"reserved"`
	ExpiresAt time.Time  `json:"expires_at"`
	Status    PackStatus `json:"status"`
}

func (l *IntegrationQuotaPackLedger) activePacksAt(clientID string, at time.Time) []*quotaPack {
	packs := make([]*quotaPack, 0)
	for _, pack := range l.packs {
		if pack.clientID == clientID && packActiveAt(pack, at) && packFree(pack) > 0 {
			packs = append(packs, pack)
		}
	}
	sort.Slice(packs, func(i, j int) bool {
		if packs[i].expiresAt.Equal(packs[j].expiresAt) {
			return packs[i].id < packs[j].id
		}
		return packs[i].expiresAt.Before(packs[j].expiresAt)
	})
	return packs
}

func packActiveAt(pack *quotaPack, at time.Time) bool {
	return pack.status == PackActive && at.Before(pack.expiresAt)
}

func packFree(pack *quotaPack) int64 {
	return nonNegative(pack.units - pack.used - pack.reserved)
}

func packDerivedStatus(pack *quotaPack) PackStatus {
	if pack.status == PackExpired {
		return PackExpired
	}
	if packFree(pack) == 0 {
		return PackExhausted
	}
	return PackActive
}

func (l *IntegrationQuotaPackLedger) releaseReservation(reservation *Reservation, status ReservationStatus, at time.Time) {
	for _, allocation := range reservation.Allocations {
		pack := l.packs[allocation.PackID]
		pack.reserved -= allocation.Units
	}
	reservation.Status = status
	l.replaceCallEntries(reservation.CallID, []LedgerEntry{{
		CallID:   reservation.CallID,
		ClientID: reservation.ClientID,
		PackID:   releasePackID(reservation),
		Units:    0,
		Status:   LedgerReleased,
		At:       at,
	}})
}

func releasePackID(reservation *Reservation) string {
	if len(reservation.Allocations) == 0 {
		return ""
	}
	return reservation.Allocations[0].PackID
}

func (l *IntegrationQuotaPackLedger) replaceCallEntries(callID string, replacement []LedgerEntry) {
	filtered := make([]*LedgerEntry, 0, len(l.entries)+len(replacement))
	for _, entry := range l.entries {
		if entry.CallID == callID {
			continue
		}
		filtered = append(filtered, entry)
	}

	newEntries := make([]*LedgerEntry, len(replacement))
	for i := range replacement {
		entry := replacement[i]
		newEntries[i] = &entry
	}

	l.entries = append(filtered, newEntries...)
}

func sortLedgerEntries(entries []LedgerEntry, packs map[string]*quotaPack) {
	sort.Slice(entries, func(i, j int) bool {
		left := packs[entries[i].PackID]
		right := packs[entries[j].PackID]
		if left.expiresAt.Equal(right.expiresAt) {
			return entries[i].PackID < entries[j].PackID
		}
		return left.expiresAt.Before(right.expiresAt)
	})
}

func cloneReservation(reservation *Reservation) Reservation {
	clone := *reservation
	if reservation.Allocations != nil {
		clone.Allocations = append([]Allocation(nil), reservation.Allocations...)
	}
	return clone
}

func nonNegative(value int64) int64 {
	if value < 0 {
		return 0
	}
	return value
}

func validateSnapshot(state snapshotState) (map[string]*quotaPack, map[string]bool, map[string]*Reservation, map[string]*Settlement, []*LedgerEntry, error) {
	if state.Version != snapshotVersion {
		return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
	}

	clients := make(map[string]bool, len(state.Clients))
	for _, clientID := range state.Clients {
		if clientID == "" || clients[clientID] {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		clients[clientID] = true
	}

	packs := make(map[string]*quotaPack, len(state.Packs))
	for _, record := range state.Packs {
		if record.ID == "" || record.ClientID == "" || !clients[record.ClientID] {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if _, exists := packs[record.ID]; exists {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.Units <= 0 || record.Used < 0 || record.Reserved < 0 || record.Used+record.Reserved > record.Units {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.ExpiresAt.IsZero() {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.Status != PackActive && record.Status != PackExpired {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		packs[record.ID] = &quotaPack{
			id:        record.ID,
			clientID:  record.ClientID,
			units:     record.Units,
			used:      record.Used,
			reserved:  record.Reserved,
			expiresAt: record.ExpiresAt,
			status:    record.Status,
		}
	}

	reservations := make(map[string]*Reservation, len(state.Reservations))
	expectedReserved := make(map[string]int64)
	for i := range state.Reservations {
		record := state.Reservations[i]
		if record.CallID == "" || !clients[record.ClientID] || record.Declared <= 0 {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if _, exists := reservations[record.CallID]; exists {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.CreatedAt.IsZero() || record.ExpiresAt.IsZero() || !record.ExpiresAt.After(record.CreatedAt) {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if !validReservationStatus(record.Status) {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		var allocated int64
		seenPacks := make(map[string]bool)
		for _, allocation := range record.Allocations {
			pack, exists := packs[allocation.PackID]
			if !exists || allocation.Units <= 0 || pack.clientID != record.ClientID || seenPacks[allocation.PackID] {
				return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
			}
			seenPacks[allocation.PackID] = true
			allocated += allocation.Units
			if record.Status == ReservationReserved {
				expectedReserved[allocation.PackID] += allocation.Units
			}
		}
		if allocated != record.Declared {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		copyRecord := cloneReservation(&record)
		reservations[record.CallID] = &copyRecord
	}
	for packID, reserved := range expectedReserved {
		if packs[packID].reserved != reserved {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
	}
	for _, pack := range packs {
		if pack.reserved != expectedReserved[pack.id] {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
	}

	settlements := make(map[string]*Settlement, len(state.Settlements))
	for i := range state.Settlements {
		record := state.Settlements[i]
		reservation, exists := reservations[record.CallID]
		if !exists || reservation.Status != ReservationSettled {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if _, exists := settlements[record.CallID]; exists {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.Declared != reservation.Declared || record.Actual < 0 || record.Refunded < 0 || record.Extra < 0 {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.Refunded != nonNegative(record.Declared-record.Actual) || record.Extra != nonNegative(record.Actual-record.Declared) {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.Status != ReservationSettled || record.SettledAt.IsZero() {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		copyRecord := record
		settlements[record.CallID] = &copyRecord
	}
	for callID, reservation := range reservations {
		if reservation.Status == ReservationSettled {
			if _, exists := settlements[callID]; !exists {
				return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
			}
		}
	}

	entries := make([]*LedgerEntry, 0, len(state.Entries))
	for i := range state.Entries {
		record := state.Entries[i]
		reservation, exists := reservations[record.CallID]
		if !exists || record.ClientID != reservation.ClientID {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		if record.Status == LedgerReleased {
			if record.PackID != "" {
				if pack, ok := packs[record.PackID]; !ok || pack.clientID != record.ClientID {
					return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
				}
			}
		} else {
			pack, ok := packs[record.PackID]
			if !ok || pack.clientID != record.ClientID || record.Units <= 0 {
				return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
			}
		}
		if !validLedgerStatus(record.Status) || record.At.IsZero() {
			return nil, nil, nil, nil, nil, ErrSnapshotCorrupted
		}
		copyRecord := record
		entries = append(entries, &copyRecord)
	}
	return packs, clients, reservations, settlements, entries, nil
}

func validReservationStatus(status ReservationStatus) bool {
	switch status {
	case ReservationReserved, ReservationSettled, ReservationReleased, ReservationTimedOut:
		return true
	default:
		return false
	}
}

func validLedgerStatus(status LedgerStatus) bool {
	switch status {
	case LedgerReserved, LedgerSettled, LedgerReleased:
		return true
	default:
		return false
	}
}
