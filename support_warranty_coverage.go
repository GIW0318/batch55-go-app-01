package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidSerial      = errors.New("invalid serial number")
	ErrSerialExists       = errors.New("serial number already registered")
	ErrProfileNotFound    = errors.New("warranty profile not found")
	ErrInvalidHolder      = errors.New("invalid holder")
	ErrInvalidManufacture = errors.New("invalid manufacture date")
	ErrProofExists        = errors.New("purchase proof already attached")
	ErrInvalidProof       = errors.New("invalid purchase proof")
	ErrManualReview       = errors.New("record limit reached, manual review required")
	ErrExtensionExists    = errors.New("extension contract already attached")
	ErrInvalidExtension   = errors.New("invalid extension contract")
	ErrScopeNotAllowed    = errors.New("extension scope exceeds base coverage")
	ErrInvalidInterval    = errors.New("invalid coverage interval")
	ErrAlreadyTransferred = errors.New("ownership already transferred")
	ErrTransferConflict   = errors.New("profile is being evaluated")
	ErrInvalidRepair      = errors.New("invalid repair record")
	ErrRepairExists       = errors.New("repair record already exists")
	ErrBadSnapshot        = errors.New("malformed warranty snapshot")
)

// Profile states.
const (
	ProfileStateUnregistered = "unregistered"
	ProfileStateRegistered   = "registered"
	ProfileStateCovered      = "covered"
	ProfileStateExpired      = "expired"
	ProfileStateTransferred  = "transferred"
	ProfileStateDenied       = "denied"
)

// Decision states.
const (
	DecisionStatePending     = "pending"
	DecisionStateCovered     = "covered_in"
	DecisionStateExcluded    = "covered_out"
	DecisionStateReview      = "review_required"
	DecisionStateInvalidated = "invalidated"
)

// Extension states.
const (
	ExtensionStatePending = "pending"
	ExtensionStateActive  = "active"
	ExtensionStateExpired = "expired"
)

// Coverage components.
const (
	ComponentWhole   = "whole"
	ComponentBattery = "battery"
)

// WarrantyConfig carries the hard limits of the module.
type WarrantyConfig struct {
	DefaultWarrantyDays    int
	MaxProofsPerSerial     int
	MaxExtensionsPerSerial int
}

// CoverageScope is the region and component set a proof or extension covers.
type CoverageScope struct {
	Regions    []string
	Components []string
}

// PurchaseProof is one proof of purchase bound to a serial number.
type PurchaseProof struct {
	ProofID     string
	Serial      string
	Holder      string
	Region      string
	PurchasedAt time.Time
	ValidUntil  time.Time
	Scope       CoverageScope
}

// ExtensionContract is one extension contract attached to a serial number.
type ExtensionContract struct {
	ContractID string
	Serial     string
	Holder     string
	StartsAt   time.Time
	EndsAt     time.Time
	Scope      CoverageScope
	State      string
}

// RepairRecord is one repair kept in the serial history.
type RepairRecord struct {
	RepairID string
	Serial   string
	Holder   string
	At       time.Time
	Note     string
}

// WarrantyProfile is the current warranty file of one serial number.
type WarrantyProfile struct {
	Serial          string
	Holder          string
	State           string
	ManufacturedAt  time.Time
	Proofs          []PurchaseProof
	Extensions      []ExtensionContract
	Repairs         []RepairRecord
	EvidenceVersion int
	TransferredAt   time.Time
}

// CoverageDecision is one frozen coverage judgement for one fault ticket.
type CoverageDecision struct {
	DecisionID      string
	FaultTicket     string
	Serial          string
	Holder          string
	State           string
	EvidenceVersion int
	CoveredFrom     time.Time
	CoveredUntil    time.Time
	Reasons         []string
}

// SupportWarrantyCoverage owns warranty profiles, proofs, extensions and decisions.
type SupportWarrantyCoverage struct {
	cfg WarrantyConfig
	now time.Time
}

// NewSupportWarrantyCoverage builds an empty coverage service with the given limits.
func NewSupportWarrantyCoverage(cfg WarrantyConfig) *SupportWarrantyCoverage {
	return &SupportWarrantyCoverage{cfg: cfg}
}

// Config returns the limits the service was built with.
func (s *SupportWarrantyCoverage) Config() WarrantyConfig {
	return s.cfg
}

// SetNow sets the business clock used by coverage judgements.
func (s *SupportWarrantyCoverage) SetNow(now time.Time) {
	s.now = now
}

// Register creates the warranty profile of one serial number.
func (s *SupportWarrantyCoverage) Register(serial, holder string, manufacturedAt time.Time) (WarrantyProfile, error) {
	return WarrantyProfile{}, errNotImplemented
}

// AttachProof binds one purchase proof to an existing profile.
func (s *SupportWarrantyCoverage) AttachProof(proof PurchaseProof) (WarrantyProfile, error) {
	return WarrantyProfile{}, errNotImplemented
}

// AddExtension attaches one extension contract to an existing profile.
func (s *SupportWarrantyCoverage) AddExtension(ext ExtensionContract) (WarrantyProfile, error) {
	return WarrantyProfile{}, errNotImplemented
}

// Evaluate produces or returns the frozen coverage decision of one fault ticket.
func (s *SupportWarrantyCoverage) Evaluate(serial, holder, faultTicket string) (CoverageDecision, error) {
	return CoverageDecision{}, errNotImplemented
}

// TransferOwnership moves a serial number to a new holder.
func (s *SupportWarrantyCoverage) TransferOwnership(serial, newHolder string) (WarrantyProfile, error) {
	return WarrantyProfile{}, errNotImplemented
}

// Expire advances extension and profile states to the given time.
func (s *SupportWarrantyCoverage) Expire(now time.Time) (int, error) {
	return 0, errNotImplemented
}

// Decision returns a decision by fault ticket.
func (s *SupportWarrantyCoverage) Decision(faultTicket string) (CoverageDecision, bool) {
	return CoverageDecision{}, false
}

// Profile returns a copy of one warranty profile.
func (s *SupportWarrantyCoverage) Profile(serial string) (WarrantyProfile, bool) {
	return WarrantyProfile{}, false
}

// Repairs returns the repair history of one serial number.
func (s *SupportWarrantyCoverage) Repairs(serial string) []RepairRecord {
	return nil
}

// RecordRepair appends one repair record to the serial history.
func (s *SupportWarrantyCoverage) RecordRepair(serial, repairID, note string) (RepairRecord, error) {
	return RepairRecord{}, errNotImplemented
}

// Snapshot serialises profiles, extensions, repairs and decisions.
func (s *SupportWarrantyCoverage) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the service content with a snapshot payload.
func (s *SupportWarrantyCoverage) Restore(data []byte) error {
	return errNotImplemented
}
