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

const (
	snapshotFormat  = "gsb/batch55-go-app-support-05/warranty-coverage"
	snapshotVersion = 1

	defaultWarrantyDays  = 365
	defaultMaxProofs     = 3
	defaultMaxExtensions = 2
	decisionIDPrefix     = "DEC-"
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

// snapshotPayload is the full restorable state of the service.
type snapshotPayload struct {
	Format      string             `json:"format"`
	Version     int                `json:"version"`
	Config      WarrantyConfig     `json:"config"`
	Now         time.Time          `json:"now"`
	DecisionSeq int64              `json:"decision_seq"`
	TicketOrder []string           `json:"ticket_order"`
	Profiles    []WarrantyProfile  `json:"profiles"`
	Decisions   []CoverageDecision `json:"decisions"`
}

// SupportWarrantyCoverage owns warranty profiles, proofs, extensions and decisions.
//
// All mutable business state is guarded by mu. Evaluation and ownership transfer
// on the same serial additionally share a per-serial RWMutex: evaluations take a
// non-blocking read gate so an evaluation overlapping a transfer fails fast with
// ErrTransferConflict instead of racing the handover, while the same fault ticket
// is deduplicated by a per-ticket gate and the decision ledger.
type SupportWarrantyCoverage struct {
	mu sync.RWMutex

	cfg WarrantyConfig
	now time.Time

	profiles    map[string]*WarrantyProfile
	decisions   map[string]CoverageDecision
	ticketOrder []string
	decisionSeq int64

	gatesMu     sync.Mutex
	serialGates map[string]*sync.RWMutex

	ticketMu    sync.Mutex
	ticketGates map[string]*sync.Mutex
}

// NewSupportWarrantyCoverage builds an empty coverage service with the given limits.
func NewSupportWarrantyCoverage(cfg WarrantyConfig) *SupportWarrantyCoverage {
	cfg = normalizeConfig(cfg)
	return &SupportWarrantyCoverage{
		cfg:         cfg,
		profiles:    make(map[string]*WarrantyProfile),
		decisions:   make(map[string]CoverageDecision),
		ticketOrder: make([]string, 0),
		serialGates: make(map[string]*sync.RWMutex),
		ticketGates: make(map[string]*sync.Mutex),
	}
}

func normalizeConfig(cfg WarrantyConfig) WarrantyConfig {
	if cfg.DefaultWarrantyDays <= 0 {
		cfg.DefaultWarrantyDays = defaultWarrantyDays
	}
	if cfg.MaxProofsPerSerial <= 0 {
		cfg.MaxProofsPerSerial = defaultMaxProofs
	}
	if cfg.MaxExtensionsPerSerial <= 0 {
		cfg.MaxExtensionsPerSerial = defaultMaxExtensions
	}
	return cfg
}

// Config returns the limits the service was built with.
func (s *SupportWarrantyCoverage) Config() WarrantyConfig {
	return s.cfg
}

// SetNow sets the business clock used by coverage judgements.
func (s *SupportWarrantyCoverage) SetNow(now time.Time) {
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
}

// nowLocked returns the business clock; callers must hold mu (read or write).
func (s *SupportWarrantyCoverage) nowLocked() time.Time {
	if !s.now.IsZero() {
		return s.now
	}
	return time.Now().UTC()
}

func (s *SupportWarrantyCoverage) serialGate(serial string) *sync.RWMutex {
	s.gatesMu.Lock()
	defer s.gatesMu.Unlock()
	gate, ok := s.serialGates[serial]
	if !ok {
		gate = &sync.RWMutex{}
		s.serialGates[serial] = gate
	}
	return gate
}

func (s *SupportWarrantyCoverage) ticketGate(ticket string) *sync.Mutex {
	s.ticketMu.Lock()
	defer s.ticketMu.Unlock()
	gate, ok := s.ticketGates[ticket]
	if !ok {
		gate = &sync.Mutex{}
		s.ticketGates[ticket] = gate
	}
	return gate
}

func trimSpace(value string) string {
	return strings.TrimSpace(value)
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func cloneScope(scope CoverageScope) CoverageScope {
	return CoverageScope{
		Regions:    append([]string(nil), scope.Regions...),
		Components: append([]string(nil), scope.Components...),
	}
}

func cloneProof(proof PurchaseProof) PurchaseProof {
	proof.Scope = cloneScope(proof.Scope)
	return proof
}

func cloneExtension(ext ExtensionContract) ExtensionContract {
	ext.Scope = cloneScope(ext.Scope)
	return ext
}

func cloneProfile(profile *WarrantyProfile) WarrantyProfile {
	copy := *profile
	copy.Proofs = make([]PurchaseProof, len(profile.Proofs))
	for i := range profile.Proofs {
		copy.Proofs[i] = cloneProof(profile.Proofs[i])
	}
	copy.Extensions = make([]ExtensionContract, len(profile.Extensions))
	for i := range profile.Extensions {
		copy.Extensions[i] = cloneExtension(profile.Extensions[i])
	}
	copy.Repairs = append([]RepairRecord(nil), profile.Repairs...)
	return copy
}

func cloneDecision(decision CoverageDecision) CoverageDecision {
	decision.Reasons = append([]string(nil), decision.Reasons...)
	return decision
}

// evidenceRevision is the evidence version stamped on a new decision: the number
// of evidence documents (proofs plus extension contracts) currently on file.
// The first bound document is evidence version 1, and each further binding moves
// fresh tickets to the next version while earlier decisions keep their snapshot.
func evidenceRevision(profile *WarrantyProfile) int {
	return len(profile.Proofs) + len(profile.Extensions)
}

// decisionEvidenceVersion is the version frozen onto a new decision. Bound
// evidence documents are numbered from 1 (first proof/extension); a profile
// with no evidence yet keeps the registration baseline version 1.
func decisionEvidenceVersion(profile *WarrantyProfile) int {
	if revision := evidenceRevision(profile); revision > 0 {
		return revision
	}
	return profile.EvidenceVersion
}

// coverageSpan synthesizes the covered interval.
//
// The start is the earliest proof purchase time (or manufacture + default
// warranty days when no proof exists). The end is the latest of every proof
// expiry and every attached extension expiry; contracts are never summed.
func (s *SupportWarrantyCoverage) coverageSpan(profile *WarrantyProfile) (time.Time, time.Time) {
	if len(profile.Proofs) == 0 {
		return profile.ManufacturedAt, profile.ManufacturedAt.AddDate(0, 0, s.cfg.DefaultWarrantyDays)
	}

	from := profile.Proofs[0].PurchasedAt
	until := profile.Proofs[0].ValidUntil
	for i := 1; i < len(profile.Proofs); i++ {
		if profile.Proofs[i].PurchasedAt.Before(from) {
			from = profile.Proofs[i].PurchasedAt
		}
		if profile.Proofs[i].ValidUntil.After(until) {
			until = profile.Proofs[i].ValidUntil
		}
	}
	for i := range profile.Extensions {
		if profile.Extensions[i].EndsAt.After(until) {
			until = profile.Extensions[i].EndsAt
		}
	}
	return from, until
}

// baseScope unions the regions/components granted by the bound proofs.
func baseScopeOf(profile *WarrantyProfile) CoverageScope {
	regionSet := make(map[string]struct{})
	componentSet := make(map[string]struct{})
	for _, proof := range profile.Proofs {
		for _, region := range proof.Scope.Regions {
			if region != "" {
				regionSet[region] = struct{}{}
			}
		}
		for _, component := range proof.Scope.Components {
			if component != "" {
				componentSet[component] = struct{}{}
			}
		}
	}
	scope := CoverageScope{
		Regions:    make([]string, 0, len(regionSet)),
		Components: make([]string, 0, len(componentSet)),
	}
	for region := range regionSet {
		scope.Regions = append(scope.Regions, region)
	}
	for component := range componentSet {
		scope.Components = append(scope.Components, component)
	}
	sort.Strings(scope.Regions)
	sort.Strings(scope.Components)
	return scope
}

// scopeWithin reports whether extScope is contained in baseScope. The special
// component "whole" grants every component; region lists are exact sets.
func scopeWithin(extScope, baseScope CoverageScope) bool {
	wholeComponents := containsString(baseScope.Components, ComponentWhole)
	for _, component := range extScope.Components {
		if wholeComponents {
			continue
		}
		if !containsString(baseScope.Components, component) {
			return false
		}
	}
	for _, region := range extScope.Regions {
		if !containsString(baseScope.Regions, region) {
			return false
		}
	}
	return true
}

// regionReviewReason implements the parallel-import boundary: a proof is judged
// in its registration region (PurchaseProof.Region); when that region is outside
// the regions the certificate scope covers, the ticket is routed to review.
func regionReviewReason(profile *WarrantyProfile) []string {
	var reasons []string
	for _, proof := range profile.Proofs {
		registrationRegion := trimSpace(proof.Region)
		if registrationRegion == "" || len(proof.Scope.Regions) == 0 {
			continue
		}
		if !containsString(proof.Scope.Regions, registrationRegion) {
			reasons = append(reasons, fmt.Sprintf(
				"parallel-import region boundary: proof %s is registered in %q but its warranty scope covers %v; route to manual review",
				proof.ProofID, registrationRegion, proof.Scope.Regions))
		}
	}
	return reasons
}

// Register creates the warranty profile of one serial number.
func (s *SupportWarrantyCoverage) Register(serial, holder string, manufacturedAt time.Time) (WarrantyProfile, error) {
	serial = trimSpace(serial)
	holder = trimSpace(holder)
	if serial == "" {
		return WarrantyProfile{}, ErrInvalidSerial
	}
	if holder == "" {
		return WarrantyProfile{}, ErrInvalidHolder
	}
	if manufacturedAt.IsZero() {
		return WarrantyProfile{}, ErrInvalidManufacture
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.profiles[serial]; exists {
		return WarrantyProfile{}, ErrSerialExists
	}

	profile := &WarrantyProfile{
		Serial:          serial,
		Holder:          holder,
		State:           ProfileStateRegistered,
		ManufacturedAt:  manufacturedAt,
		Proofs:          []PurchaseProof{},
		Extensions:      []ExtensionContract{},
		Repairs:         []RepairRecord{},
		EvidenceVersion: 1,
	}
	s.profiles[serial] = profile
	return cloneProfile(profile), nil
}

// AttachProof binds one purchase proof to an existing profile.
func (s *SupportWarrantyCoverage) AttachProof(proof PurchaseProof) (WarrantyProfile, error) {
	proof.ProofID = trimSpace(proof.ProofID)
	proof.Serial = trimSpace(proof.Serial)
	proof.Holder = trimSpace(proof.Holder)
	if proof.ProofID == "" || proof.Serial == "" || proof.PurchasedAt.IsZero() || proof.ValidUntil.IsZero() {
		return WarrantyProfile{}, ErrInvalidProof
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	profile, ok := s.profiles[proof.Serial]
	if !ok {
		return WarrantyProfile{}, ErrProfileNotFound
	}
	if proof.Holder != profile.Holder {
		return WarrantyProfile{}, ErrInvalidHolder
	}

	// Interval rules: purchase strictly precedes expiry, and expiry is not
	// earlier than the manufacture date.
	if !proof.PurchasedAt.Before(proof.ValidUntil) {
		return WarrantyProfile{}, ErrInvalidInterval
	}
	if proof.ValidUntil.Before(profile.ManufacturedAt) {
		return WarrantyProfile{}, ErrInvalidInterval
	}

	for i := range profile.Proofs {
		if profile.Proofs[i].ProofID == proof.ProofID {
			return WarrantyProfile{}, ErrProofExists
		}
	}

	// Hard per-serial cap: overflow is routed to manual review without touching
	// the profile state or the proofs already bound.
	if len(profile.Proofs) >= s.cfg.MaxProofsPerSerial {
		return WarrantyProfile{}, ErrManualReview
	}

	proof.Scope = cloneScope(proof.Scope)
	profile.Proofs = append(profile.Proofs, proof)
	profile.EvidenceVersion++
	return cloneProfile(profile), nil
}

// AddExtension attaches one extension contract to an existing profile.
func (s *SupportWarrantyCoverage) AddExtension(ext ExtensionContract) (WarrantyProfile, error) {
	ext.ContractID = trimSpace(ext.ContractID)
	ext.Serial = trimSpace(ext.Serial)
	ext.Holder = trimSpace(ext.Holder)
	if ext.ContractID == "" || ext.StartsAt.IsZero() || ext.EndsAt.IsZero() || !ext.StartsAt.Before(ext.EndsAt) {
		return WarrantyProfile{}, ErrInvalidExtension
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	profile, ok := s.profiles[ext.Serial]
	if !ok {
		return WarrantyProfile{}, ErrProfileNotFound
	}
	if ext.Holder != profile.Holder {
		return WarrantyProfile{}, ErrInvalidHolder
	}

	for i := range profile.Extensions {
		if profile.Extensions[i].ContractID == ext.ContractID {
			return WarrantyProfile{}, ErrExtensionExists
		}
	}

	_, baseUntil := s.coverageSpan(profile)
	// An extension may only push the endpoint out; a contract ending before the
	// synthesized base end does not extend the coverage.
	if ext.EndsAt.Before(baseUntil) {
		return WarrantyProfile{}, ErrInvalidExtension
	}

	baseScope := baseScopeOf(profile)
	if !scopeWithin(ext.Scope, baseScope) {
		return WarrantyProfile{}, ErrScopeNotAllowed
	}

	// Hard per-serial cap, same review-only semantics as proofs.
	if len(profile.Extensions) >= s.cfg.MaxExtensionsPerSerial {
		return WarrantyProfile{}, ErrManualReview
	}

	ext.Scope = cloneScope(ext.Scope)
	ext.State = ExtensionStatePending
	profile.Extensions = append(profile.Extensions, ext)
	profile.EvidenceVersion++
	return cloneProfile(profile), nil
}

// Evaluate produces or returns the frozen coverage decision of one fault ticket.
func (s *SupportWarrantyCoverage) Evaluate(serial, holder, faultTicket string) (CoverageDecision, error) {
	serial = trimSpace(serial)
	holder = trimSpace(holder)
	ticket := trimSpace(faultTicket)

	if decision, ok := s.storedDecision(ticket); ok {
		return cloneDecision(decision), nil
	}

	ticketGate := s.ticketGate(ticket)
	ticketGate.Lock()
	defer ticketGate.Unlock()

	if decision, ok := s.storedDecision(ticket); ok {
		return cloneDecision(decision), nil
	}

	// Serial gate mutual exclusion with TransferOwnership. A non-blocking read
	// attempt makes an evaluation that overlaps an active transfer fail fast.
	serialGate := s.serialGate(serial)
	if !serialGate.TryRLock() {
		return CoverageDecision{}, ErrTransferConflict
	}
	defer serialGate.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if decision, ok := s.decisions[ticket]; ok {
		return cloneDecision(decision), nil
	}
	profile := s.profiles[serial]
	if profile == nil {
		return CoverageDecision{}, ErrProfileNotFound
	}

	decision := s.buildDecisionLocked(profile, holder, ticket, s.nowLocked())
	s.decisionSeq++
	decision.DecisionID = fmt.Sprintf("%s%06d", decisionIDPrefix, s.decisionSeq)
	s.decisions[ticket] = decision
	s.ticketOrder = append(s.ticketOrder, ticket)
	return cloneDecision(decision), nil
}

func (s *SupportWarrantyCoverage) storedDecision(ticket string) (CoverageDecision, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	decision, ok := s.decisions[ticket]
	return decision, ok
}

// buildDecisionLocked computes the frozen judgement. Callers hold mu.
func (s *SupportWarrantyCoverage) buildDecisionLocked(profile *WarrantyProfile, claimHolder, ticket string, now time.Time) CoverageDecision {
	from, until := s.coverageSpan(profile)
	decision := CoverageDecision{
		FaultTicket:     ticket,
		Serial:          profile.Serial,
		Holder:          claimHolder,
		State:           DecisionStatePending,
		EvidenceVersion: decisionEvidenceVersion(profile),
		CoveredFrom:     from,
		CoveredUntil:    until,
		Reasons:         []string{},
	}

	// Coverage is bound to the current holder; a mismatch is a recorded
	// covered-out decision with a reason, never an error that interrupts the
	// ticket workflow.
	if claimHolder != profile.Holder {
		decision.State = DecisionStateExcluded
		decision.Reasons = append(decision.Reasons, fmt.Sprintf(
			"holder mismatch: ticket claimant %q is not the current holder %q of serial %s",
			claimHolder, profile.Holder, profile.Serial))
		return decision
	}

	if now.Before(from) {
		decision.State = DecisionStateExcluded
		decision.Reasons = append(decision.Reasons, fmt.Sprintf(
			"coverage window has not started at %s (covered from %s)",
			now.UTC().Format(time.RFC3339), from.UTC().Format(time.RFC3339)))
		return decision
	}
	if now.After(until) {
		decision.State = DecisionStateExcluded
		decision.Reasons = append(decision.Reasons, fmt.Sprintf(
			"coverage window ended at %s (covered until %s); synthesized end is the latest proof/extension expiry, not a summed duration",
			now.UTC().Format(time.RFC3339), until.UTC().Format(time.RFC3339)))
		return decision
	}

	if reasons := regionReviewReason(profile); len(reasons) > 0 {
		decision.State = DecisionStateReview
		decision.Reasons = append(decision.Reasons, reasons...)
		return decision
	}

	decision.State = DecisionStateCovered
	return decision
}

// TransferOwnership moves a serial number to a new holder and immediately
// invalidates the prior holder's frozen decisions for that serial.
func (s *SupportWarrantyCoverage) TransferOwnership(serial, newHolder string) (WarrantyProfile, error) {
	serial = trimSpace(serial)
	newHolder = trimSpace(newHolder)
	if newHolder == "" {
		return WarrantyProfile{}, ErrInvalidHolder
	}

	gate := s.serialGate(serial)
	gate.Lock()
	defer gate.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	profile, ok := s.profiles[serial]
	if !ok {
		return WarrantyProfile{}, ErrProfileNotFound
	}
	if newHolder == profile.Holder {
		return WarrantyProfile{}, ErrAlreadyTransferred
	}

	oldHolder := profile.Holder
	profile.Holder = newHolder
	profile.State = ProfileStateTransferred
	profile.TransferredAt = s.nowLocked()

	// The old holder's existing conclusions for this device cease to be valid.
	// Decision IDs and evidence versions are preserved for audit.
	for ticket, decision := range s.decisions {
		if decision.Serial == serial && decision.Holder == oldHolder && decision.State != DecisionStateInvalidated {
			decision.State = DecisionStateInvalidated
			decision.Reasons = append(append([]string(nil), decision.Reasons...), fmt.Sprintf(
				"ownership of %s transferred from %q to %q at %s; original holder coverage is invalidated",
				serial, oldHolder, newHolder, profile.TransferredAt.UTC().Format(time.RFC3339)))
			s.decisions[ticket] = decision
		}
	}

	return cloneProfile(profile), nil
}

// Expire advances extension and profile states to the given business time and
// returns the number of profiles that transitioned to expired in this call.
func (s *SupportWarrantyCoverage) Expire(now time.Time) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if now.IsZero() {
		now = s.nowLocked()
	}
	s.now = now

	affected := 0
	for _, profile := range s.profiles {
		for i := range profile.Extensions {
			ext := &profile.Extensions[i]
			switch {
			case !now.Before(ext.EndsAt):
				ext.State = ExtensionStateExpired
			case !now.Before(ext.StartsAt):
				ext.State = ExtensionStateActive
			default:
				ext.State = ExtensionStatePending
			}
		}

		_, until := s.coverageSpan(profile)
		if now.After(until) {
			if profile.State != ProfileStateExpired {
				profile.State = ProfileStateExpired
				affected++
			}
			continue
		}

		// Coverage is still open because at least one contract reaches past
		// the clock; registered/covered files move to covered, while an explicit
		// transfer marker is retained until the window finally closes.
		if profile.State == ProfileStateRegistered || profile.State == ProfileStateCovered {
			profile.State = ProfileStateCovered
		}
	}
	return affected, nil
}

// Decision returns a decision by fault ticket.
func (s *SupportWarrantyCoverage) Decision(faultTicket string) (CoverageDecision, bool) {
	ticket := trimSpace(faultTicket)
	decision, ok := s.storedDecision(ticket)
	if !ok {
		return CoverageDecision{}, false
	}
	return cloneDecision(decision), true
}

// DecisionLedger returns all frozen decisions in creation order.
func (s *SupportWarrantyCoverage) DecisionLedger() []CoverageDecision {
	s.mu.RLock()
	defer s.mu.RUnlock()

	ledger := make([]CoverageDecision, 0, len(s.ticketOrder))
	seen := make(map[string]struct{}, len(s.ticketOrder))
	for _, ticket := range s.ticketOrder {
		decision, ok := s.decisions[ticket]
		if !ok {
			continue
		}
		seen[ticket] = struct{}{}
		ledger = append(ledger, cloneDecision(decision))
	}
	for ticket, decision := range s.decisions {
		if _, ok := seen[ticket]; ok {
			continue
		}
		ledger = append(ledger, cloneDecision(decision))
	}
	return ledger
}

// Profile returns a deep copy of one warranty profile.
func (s *SupportWarrantyCoverage) Profile(serial string) (WarrantyProfile, bool) {
	serial = trimSpace(serial)
	s.mu.RLock()
	defer s.mu.RUnlock()
	profile, ok := s.profiles[serial]
	if !ok {
		return WarrantyProfile{}, false
	}
	return cloneProfile(profile), true
}

// Repairs returns a deep copy of the repair history of one serial number.
func (s *SupportWarrantyCoverage) Repairs(serial string) []RepairRecord {
	serial = trimSpace(serial)
	s.mu.RLock()
	defer s.mu.RUnlock()
	profile, ok := s.profiles[serial]
	if !ok {
		return nil
	}
	return append([]RepairRecord(nil), profile.Repairs...)
}

// RecordRepair appends one repair record to the serial history.
func (s *SupportWarrantyCoverage) RecordRepair(serial, repairID, note string) (RepairRecord, error) {
	serial = trimSpace(serial)
	repairID = trimSpace(repairID)
	if repairID == "" {
		return RepairRecord{}, ErrInvalidRepair
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	profile, ok := s.profiles[serial]
	if !ok {
		return RepairRecord{}, ErrProfileNotFound
	}
	for i := range profile.Repairs {
		if profile.Repairs[i].RepairID == repairID {
			return RepairRecord{}, ErrRepairExists
		}
	}

	record := RepairRecord{
		RepairID: repairID,
		Serial:   serial,
		Holder:   profile.Holder,
		At:       s.nowLocked(),
		Note:     note,
	}
	profile.Repairs = append(profile.Repairs, record)
	return record, nil
}

// Snapshot serialises profiles, proofs, extensions, repairs and decisions.
func (s *SupportWarrantyCoverage) Snapshot() ([]byte, error) {
	s.mu.RLock()
	payload := snapshotPayload{
		Format:      snapshotFormat,
		Version:     snapshotVersion,
		Config:      s.cfg,
		Now:         s.now,
		DecisionSeq: s.decisionSeq,
		TicketOrder: append([]string(nil), s.ticketOrder...),
		Profiles:    make([]WarrantyProfile, 0, len(s.profiles)),
		Decisions:   make([]CoverageDecision, 0, len(s.decisions)),
	}
	for _, profile := range s.profiles {
		payload.Profiles = append(payload.Profiles, cloneProfile(profile))
	}
	sort.Slice(payload.Profiles, func(i, j int) bool {
		return payload.Profiles[i].Serial < payload.Profiles[j].Serial
	})
	for _, ticket := range s.ticketOrder {
		if decision, ok := s.decisions[ticket]; ok {
			payload.Decisions = append(payload.Decisions, cloneDecision(decision))
		}
	}
	for ticket, decision := range s.decisions {
		if !containsString(payload.TicketOrder, ticket) {
			payload.Decisions = append(payload.Decisions, cloneDecision(decision))
		}
	}
	s.mu.RUnlock()

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode warranty snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the service content with a snapshot payload. The payload is
// fully decoded and validated before any live state is touched, so a corrupt
// payload returns ErrBadSnapshot and leaves the current content unchanged.
func (s *SupportWarrantyCoverage) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	profiles := make(map[string]*WarrantyProfile, len(payload.Profiles))
	for i := range payload.Profiles {
		profile := payload.Profiles[i]
		if trimSpace(profile.Serial) == "" {
			return ErrBadSnapshot
		}
		if _, exists := profiles[profile.Serial]; exists {
			return ErrBadSnapshot
		}
		copy := profile
		profiles[profile.Serial] = &copy
	}

	decisions := make(map[string]CoverageDecision, len(payload.Decisions))
	for _, decision := range payload.Decisions {
		ticket := trimSpace(decision.FaultTicket)
		if ticket == "" {
			return ErrBadSnapshot
		}
		if _, exists := decisions[ticket]; exists {
			return ErrBadSnapshot
		}
		decision.FaultTicket = ticket
		decisions[ticket] = decision
	}

	order := make([]string, 0, len(payload.TicketOrder))
	for _, ticket := range payload.TicketOrder {
		ticket = trimSpace(ticket)
		if ticket != "" {
			order = append(order, ticket)
		}
	}

	s.mu.Lock()
	s.cfg = normalizeConfig(payload.Config)
	if !payload.Now.IsZero() {
		s.now = payload.Now
	}
	s.profiles = profiles
	s.decisions = decisions
	s.ticketOrder = order
	s.decisionSeq = payload.DecisionSeq
	s.mu.Unlock()
	return nil
}
