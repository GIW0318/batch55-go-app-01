package task

import (
	"errors"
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

// RecommendSlotAssembler assembles one page of recommendation slots.
type RecommendSlotAssembler struct {
	cfg AssemblerConfig
}

func NewRecommendSlotAssembler(cfg AssemblerConfig) *RecommendSlotAssembler {
	return &RecommendSlotAssembler{cfg: cfg}
}

func (a *RecommendSlotAssembler) ConfigureSlot(cfg SlotConfig) error {
	return errNotImplemented
}

func (a *RecommendSlotAssembler) SetPin(slotID string, objectIDs []string) (SlotState, error) {
	return SlotState{}, errNotImplemented
}

func (a *RecommendSlotAssembler) AssemblePage(requestID string, slotIDs []string, demands map[string]int, candidates map[string][]Candidate) (Assembly, error) {
	return Assembly{}, errNotImplemented
}

func (a *RecommendSlotAssembler) ReserveCandidate(requestID, slotID, objectID string) (Occupancy, error) {
	return Occupancy{}, errNotImplemented
}

func (a *RecommendSlotAssembler) BorrowFrom(requestID, fromSlot, toSlot string, objectIDs []string) (BorrowRecord, error) {
	return BorrowRecord{}, errNotImplemented
}

func (a *RecommendSlotAssembler) ValidateQuota(slotID string, demand, borrow int) error {
	return errNotImplemented
}

func (a *RecommendSlotAssembler) Publish(requestID string) (Assembly, error) {
	return Assembly{}, errNotImplemented
}

func (a *RecommendSlotAssembler) Degrade(requestID, slotID, reason string) (Assembly, error) {
	return Assembly{}, errNotImplemented
}

func (a *RecommendSlotAssembler) SnapshotPool(requestID string) (PoolSnapshot, error) {
	return PoolSnapshot{}, errNotImplemented
}

func (a *RecommendSlotAssembler) Release(requestID string) error {
	return errNotImplemented
}

func (a *RecommendSlotAssembler) Assembly(requestID string) (Assembly, bool) {
	return Assembly{}, false
}
