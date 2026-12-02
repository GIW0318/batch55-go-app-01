package task

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotImplemented       = errors.New("not implemented")
	ErrNotFound             = errors.New("not found")
	ErrDuplicateID          = errors.New("duplicate id")
	ErrInvalidInput         = errors.New("invalid input")
	ErrInvalidState         = errors.New("invalid state")
	ErrProtectionConflict   = errors.New("active protection window exists")
	ErrRenewalExhausted     = errors.New("renewal already used")
	ErrExpiredReadOnly      = errors.New("expired registration is read-only")
	ErrConflictLimit        = errors.New("conflict limit reached, manual review required")
	ErrRegistrationLimit    = errors.New("registration capacity reached, manual review required")
	ErrManualReviewNotFound = errors.New("manual review item not found")
)

const (
	RegDraft           = "draft"
	RegPending         = "pending"
	RegApproved        = "approved"
	RegProtected       = "protected"
	RegExpired         = "expired"
	RegRevoked         = "revoked"
	RegWon             = "won"
	RegConflictPending = "conflict_pending"
	RegRejected        = "rejected"

	ConflictPending      = "pending"
	ConflictKeepExisting = "keep_existing"
	ConflictRejectNew    = "reject_new"
	ConflictJointFollow  = "joint_follow"

	WindowInactive = "inactive"
	WindowActive   = "active"
	WindowRenewed  = "renewed"
	WindowExpired  = "expired"

	ManualReviewPending      = "pending"
	ManualReviewAcknowledged = "acknowledged"
	ManualReviewResolved     = "resolved"

	ManualKindRegistration = "registration"
	ManualKindConflict     = "conflict"

	EvidenceSideNew      = "new"
	EvidenceSideExisting = "existing"
	EvidenceSideDecision = "decision"

	DefaultMaxRegistrationsPerCustomerLine = 100
	DefaultMaxConflictsPerRegistration     = 20
	DefaultResolverID                      = "marketing-director"
)

// DealRegistration is a channel deal registration owned by one sales owner.
type DealRegistration struct {
	ID            string
	CustomerID    string
	ProductLine   string
	OwnerID       string
	State         string
	SubmittedAt   time.Time
	ApprovedAt    time.Time
	RejectedAt    time.Time
	RejectReason  string
	ClosedAt      time.Time
	CloseReason   string
	ConflictID    string
	JointFollow   bool
	ManualReview  bool
	ManualQueueID string
}

// ProtectionWindow is an exclusive protection interval granted to a registration.
type ProtectionWindow struct {
	ID             string
	RegistrationID string
	CustomerID     string
	ProductLine    string
	Start          time.Time
	End            time.Time
	State          string
	RenewalCount   int
	RenewedAt      time.Time
	ClosedAt       time.Time
	CloseReason    string
	Paused         bool
	PauseCount     int
	Pauses         []PauseInterval
	RenewalHistory []RenewalRecord
}

// Conflict records a dispute between two registrations on the same customer and line.
type Conflict struct {
	ID                string
	NewID             string
	ExistingID        string
	CustomerID        string
	ProductLine       string
	State             string
	Resolution        string
	RaisedAt          time.Time
	ResolvedAt        time.Time
	ResolverID        string
	NewEvidence       []string
	ExistingEvidence  []string
	EvidenceLocations []string
	ManualReview      bool
	ManualQueueID     string
}

// EvidenceRecord is an immutable index entry for evidence supplied with a conflict.
type EvidenceRecord struct {
	ID         string
	ConflictID string
	Side       string
	Sequence   int
	Reference  string
	Location   string
	WrittenAt  time.Time
}

// PauseInterval records one direct-sales intervention pause without changing the deadline.
type PauseInterval struct {
	ID             string
	RegistrationID string
	StartedAt      time.Time
	ResumedAt      time.Time
	ResumeReason   string
	Reason         string
	Open           bool
}

// RenewalRecord is the append-only history of the single permitted renewal.
type RenewalRecord struct {
	RegistrationID string
	Sequence       int
	At             time.Time
	PreviousEnd    time.Time
	NewEnd         time.Time
}

// ManualReviewItem is the overflow queue marker retained for human handling.
type ManualReviewItem struct {
	ID          string
	Kind        string
	RefID       string
	CustomerID  string
	ProductLine string
	Status      string
	Reason      string
	CreatedAt   time.Time
}

// CustomerOwnerAssignment is the effective ownership master record at an instant.
type CustomerOwnerAssignment struct {
	CustomerID  string
	OwnerID     string
	EffectiveAt time.Time
	ChangeID    string
}

// CustomerMerger records a customer acquisition without migrating historical deals.
type CustomerMerger struct {
	ID             string
	FromCustomerID string
	ToCustomerID   string
	OwnerID        string
	EffectiveAt    time.Time
}

// MarketingDealConfig tunes the in-memory ledger limits and default adjudication actor.
type MarketingDealConfig struct {
	MaxRegistrationsPerCustomerLine int
	MaxConflictsPerRegistration     int
	DefaultResolverID               string
}

// MarketingDealRegistration coordinates registrations, protection windows and conflicts.
//
// All state-changing operations take the same mutex. This makes approval, window
// opening, renewal, expiry scanning and conflict resolution for a customer and
// product line strictly serial, while query methods receive defensive copies.
type MarketingDealRegistration struct {
	mu sync.Mutex

	registrations map[string]DealRegistration
	windows       map[string]ProtectionWindow
	conflicts     map[string]Conflict
	evidence      map[string]EvidenceRecord
	manualItems   map[string]ManualReviewItem
	manualOrder   []string

	customerOwners map[string][]CustomerOwnerAssignment
	mergers        map[string]CustomerMerger

	conflictSeq int
	manualSeq   int
	pauseSeq    int
	mergerSeq   int

	maxRegistrationsPerKey int
	maxConflictsPerReg     int
	defaultResolver        string
}

// NewMarketingDealRegistration returns an empty registration ledger.
func NewMarketingDealRegistration() *MarketingDealRegistration {
	return NewMarketingDealRegistrationWithConfig(MarketingDealConfig{})
}

// NewMarketingDealRegistrationWithConfig returns a ledger with explicit capacity policy.
func NewMarketingDealRegistrationWithConfig(cfg MarketingDealConfig) *MarketingDealRegistration {
	m := &MarketingDealRegistration{
		registrations:  make(map[string]DealRegistration),
		windows:        make(map[string]ProtectionWindow),
		conflicts:      make(map[string]Conflict),
		evidence:       make(map[string]EvidenceRecord),
		manualItems:    make(map[string]ManualReviewItem),
		customerOwners: make(map[string][]CustomerOwnerAssignment),
		mergers:        make(map[string]CustomerMerger),

		maxRegistrationsPerKey: DefaultMaxRegistrationsPerCustomerLine,
		maxConflictsPerReg:     DefaultMaxConflictsPerRegistration,
		defaultResolver:        DefaultResolverID,
	}
	if cfg.MaxRegistrationsPerCustomerLine > 0 {
		m.maxRegistrationsPerKey = cfg.MaxRegistrationsPerCustomerLine
	}
	if cfg.MaxConflictsPerRegistration > 0 {
		m.maxConflictsPerReg = cfg.MaxConflictsPerRegistration
	}
	if cfg.DefaultResolverID != "" {
		m.defaultResolver = cfg.DefaultResolverID
	}
	return m
}

func (m *MarketingDealRegistration) ensureLocked() {
	if m.registrations == nil {
		m.registrations = make(map[string]DealRegistration)
	}
	if m.windows == nil {
		m.windows = make(map[string]ProtectionWindow)
	}
	if m.conflicts == nil {
		m.conflicts = make(map[string]Conflict)
	}
	if m.evidence == nil {
		m.evidence = make(map[string]EvidenceRecord)
	}
	if m.manualItems == nil {
		m.manualItems = make(map[string]ManualReviewItem)
	}
	if m.customerOwners == nil {
		m.customerOwners = make(map[string][]CustomerOwnerAssignment)
	}
	if m.mergers == nil {
		m.mergers = make(map[string]CustomerMerger)
	}
	if m.maxRegistrationsPerKey <= 0 {
		m.maxRegistrationsPerKey = DefaultMaxRegistrationsPerCustomerLine
	}
	if m.maxConflictsPerReg <= 0 {
		m.maxConflictsPerReg = DefaultMaxConflictsPerRegistration
	}
	if m.defaultResolver == "" {
		m.defaultResolver = DefaultResolverID
	}
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneWindow(window ProtectionWindow) ProtectionWindow {
	cloned := window
	cloned.Pauses = append([]PauseInterval(nil), window.Pauses...)
	cloned.RenewalHistory = append([]RenewalRecord(nil), window.RenewalHistory...)
	return cloned
}

func cloneConflict(conflict Conflict) Conflict {
	cloned := conflict
	cloned.NewEvidence = cloneStrings(conflict.NewEvidence)
	cloned.ExistingEvidence = cloneStrings(conflict.ExistingEvidence)
	cloned.EvidenceLocations = cloneStrings(conflict.EvidenceLocations)
	return cloned
}

func isEffectiveWindowState(state string) bool {
	return state == WindowActive || state == WindowRenewed
}

func windowCoversAt(window ProtectionWindow, at time.Time) bool {
	return isEffectiveWindowState(window.State) && !at.Before(window.Start) && at.Before(window.End)
}

func windowsOverlap(start, end time.Time, window ProtectionWindow) bool {
	return isEffectiveWindowState(window.State) && start.Before(window.End) && window.Start.Before(end)
}

func sortWindowsByStart(windows []ProtectionWindow) {
	sort.SliceStable(windows, func(i, j int) bool {
		if !windows[i].Start.Equal(windows[j].Start) {
			return windows[i].Start.Before(windows[j].Start)
		}
		return windows[i].RegistrationID < windows[j].RegistrationID
	})
}

func (m *MarketingDealRegistration) coveringWindowLocked(customerID, productLine string, at time.Time) (ProtectionWindow, bool) {
	var matches []ProtectionWindow
	for _, window := range m.windows {
		if window.CustomerID != customerID || window.ProductLine != productLine {
			continue
		}
		if windowCoversAt(window, at) {
			matches = append(matches, window)
		}
	}
	if len(matches) == 0 {
		return ProtectionWindow{}, false
	}
	sortWindowsByStart(matches)
	return matches[0], true
}

func (m *MarketingDealRegistration) overlappingWindowLocked(customerID, productLine string, start, end time.Time) (ProtectionWindow, bool) {
	var matches []ProtectionWindow
	for _, window := range m.windows {
		if window.CustomerID != customerID || window.ProductLine != productLine {
			continue
		}
		if windowsOverlap(start, end, window) {
			matches = append(matches, window)
		}
	}
	if len(matches) == 0 {
		return ProtectionWindow{}, false
	}
	sortWindowsByStart(matches)
	return matches[0], true
}

func isOpenRegistrationState(state string) bool {
	switch state {
	case RegPending, RegApproved, RegProtected, RegConflictPending:
		return true
	default:
		return false
	}
}

func (m *MarketingDealRegistration) countOpenRegistrationsForKeyLocked(customerID, productLine string) int {
	count := 0
	for _, registration := range m.registrations {
		if registration.CustomerID == customerID &&
			registration.ProductLine == productLine &&
			isOpenRegistrationState(registration.State) {
			count++
		}
	}
	return count
}

func (m *MarketingDealRegistration) countConflictsForRegistrationLocked(registrationID string) int {
	count := 0
	for _, conflict := range m.conflicts {
		if conflict.NewID == registrationID || conflict.ExistingID == registrationID {
			count++
		}
	}
	return count
}

func evidenceLocation(conflictID, side string, sequence int) string {
	return fmt.Sprintf("ledger://marketing-deal/conflicts/%s/%s/%03d", conflictID, side, sequence)
}

func (m *MarketingDealRegistration) enqueueManualLocked(kind, refID, customerID, productLine, reason string, at time.Time) ManualReviewItem {
	m.manualSeq++
	item := ManualReviewItem{
		ID:          fmt.Sprintf("MR-%06d", m.manualSeq),
		Kind:        kind,
		RefID:       refID,
		CustomerID:  customerID,
		ProductLine: productLine,
		Status:      ManualReviewPending,
		Reason:      reason,
		CreatedAt:   at,
	}
	m.manualItems[item.ID] = item
	m.manualOrder = append(m.manualOrder, item.ID)
	return item
}

func (m *MarketingDealRegistration) expireRegistrationLocked(registrationID string, now time.Time) {
	if window, ok := m.windows[registrationID]; ok &&
		isEffectiveWindowState(window.State) &&
		!now.Before(window.End) {
		window.State = WindowExpired
		m.windows[registrationID] = window
	}
	if registration, ok := m.registrations[registrationID]; ok && registration.State == RegProtected {
		registration.State = RegExpired
		m.registrations[registrationID] = registration
	}
}

// Submit records a new registration in pending state. Duplicate IDs never overwrite
// an existing registration or its evidence.
func (m *MarketingDealRegistration) Submit(id, customerID, productLine, ownerID string, at time.Time) (DealRegistration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if id == "" || customerID == "" || productLine == "" || ownerID == "" {
		return DealRegistration{}, ErrInvalidInput
	}
	if _, exists := m.registrations[id]; exists {
		return m.registrations[id], ErrDuplicateID
	}

	registration := DealRegistration{
		ID:          id,
		CustomerID:  customerID,
		ProductLine: productLine,
		OwnerID:     ownerID,
		State:       RegPending,
		SubmittedAt: at,
	}

	if m.countOpenRegistrationsForKeyLocked(customerID, productLine) >= m.maxRegistrationsPerKey {
		item := m.enqueueManualLocked(
			ManualKindRegistration, id, customerID, productLine,
			fmt.Sprintf("customer/product-line registration capacity %d reached", m.maxRegistrationsPerKey),
			at,
		)
		registration.ManualReview = true
		registration.ManualQueueID = item.ID
		m.registrations[id] = registration
		return registration, ErrRegistrationLimit
	}

	m.registrations[id] = registration
	return registration, nil
}

// Approve moves a pending registration to approved, or to conflict pending when an
// absolute-time protection window already covers the approval instant.
func (m *MarketingDealRegistration) Approve(id string, at time.Time) (DealRegistration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	registration, ok := m.registrations[id]
	if !ok {
		return DealRegistration{}, ErrNotFound
	}
	if registration.State == RegExpired {
		return registration, ErrExpiredReadOnly
	}
	if registration.State != RegPending {
		return registration, ErrInvalidState
	}

	if _, conflict := m.coveringWindowLocked(registration.CustomerID, registration.ProductLine, at); conflict {
		registration.State = RegConflictPending
		registration.ApprovedAt = at
		m.registrations[id] = registration
		return registration, ErrProtectionConflict
	}

	registration.State = RegApproved
	registration.ApprovedAt = at
	m.registrations[id] = registration
	return registration, nil
}

// Reject records a rejection and its timestamp for a pending registration.
func (m *MarketingDealRegistration) Reject(id string, at time.Time) (DealRegistration, error) {
	return m.RejectWithReason(id, "rejected", at)
}

// RejectWithReason records a rejection reason without changing immutable submission data.
func (m *MarketingDealRegistration) RejectWithReason(id, reason string, at time.Time) (DealRegistration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	registration, ok := m.registrations[id]
	if !ok {
		return DealRegistration{}, ErrNotFound
	}
	if registration.State == RegExpired {
		return registration, ErrExpiredReadOnly
	}
	if registration.State != RegPending {
		return registration, ErrInvalidState
	}
	if reason == "" {
		reason = "rejected"
	}

	registration.State = RegRejected
	registration.RejectedAt = at
	registration.RejectReason = reason
	m.registrations[id] = registration
	return registration, nil
}

// OpenWindow opens an absolute interval for an approved registration. Overlapping
// effective protection routes the new registration to conflict pending instead of
// creating a second exclusive window.
func (m *MarketingDealRegistration) OpenWindow(id string, start, end time.Time) (ProtectionWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	registration, ok := m.registrations[id]
	if !ok {
		return ProtectionWindow{}, ErrNotFound
	}
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return ProtectionWindow{}, ErrInvalidInput
	}
	if registration.State == RegExpired {
		return ProtectionWindow{}, ErrExpiredReadOnly
	}
	if registration.State != RegApproved || registration.JointFollow {
		return ProtectionWindow{}, ErrInvalidState
	}
	if existing, ok := m.windows[id]; ok && isEffectiveWindowState(existing.State) {
		return cloneWindow(existing), ErrInvalidState
	}
	if _, conflict := m.overlappingWindowLocked(registration.CustomerID, registration.ProductLine, start, end); conflict {
		registration.State = RegConflictPending
		m.registrations[id] = registration
		return ProtectionWindow{}, ErrProtectionConflict
	}

	window := ProtectionWindow{
		ID:             "WIN-" + id,
		RegistrationID: id,
		CustomerID:     registration.CustomerID,
		ProductLine:    registration.ProductLine,
		Start:          start,
		End:            end,
		State:          WindowActive,
	}
	m.windows[id] = window

	registration.State = RegProtected
	m.registrations[id] = registration
	return cloneWindow(window), nil
}

// RaiseConflict files both sides' evidence atomically and creates stable evidence
// locations that remain readable after resolution.
func (m *MarketingDealRegistration) RaiseConflict(newID, existingID string, newEvidence, existingEvidence []string, at time.Time) (Conflict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if newID == "" || existingID == "" {
		return Conflict{}, ErrInvalidInput
	}
	newRegistration, newOK := m.registrations[newID]
	existingRegistration, existingOK := m.registrations[existingID]
	if !newOK || !existingOK {
		return Conflict{}, ErrNotFound
	}
	if newID == existingID ||
		newRegistration.CustomerID != existingRegistration.CustomerID ||
		newRegistration.ProductLine != existingRegistration.ProductLine {
		return Conflict{}, ErrInvalidInput
	}

	m.conflictSeq++
	conflictID := fmt.Sprintf("CF-%06d", m.conflictSeq)
	conflict := Conflict{
		ID:                conflictID,
		NewID:             newID,
		ExistingID:        existingID,
		CustomerID:        newRegistration.CustomerID,
		ProductLine:       newRegistration.ProductLine,
		State:             ConflictPending,
		RaisedAt:          at,
		NewEvidence:       cloneStrings(newEvidence),
		ExistingEvidence:  cloneStrings(existingEvidence),
		EvidenceLocations: make([]string, 0, len(newEvidence)+len(existingEvidence)),
	}

	writeEvidence := func(side string, evidence []string) {
		for sequence, reference := range evidence {
			location := evidenceLocation(conflictID, side, sequence)
			conflict.EvidenceLocations = append(conflict.EvidenceLocations, location)
			m.evidence[location] = EvidenceRecord{
				ID:         fmt.Sprintf("EV-%s-%s-%03d", conflictID, side, sequence+1),
				ConflictID: conflictID,
				Side:       side,
				Sequence:   sequence,
				Reference:  reference,
				Location:   location,
				WrittenAt:  at,
			}
		}
	}
	writeEvidence(EvidenceSideNew, conflict.NewEvidence)
	writeEvidence(EvidenceSideExisting, conflict.ExistingEvidence)

	if newRegistration.State == RegPending || newRegistration.State == RegApproved {
		newRegistration.State = RegConflictPending
	}
	newRegistration.ConflictID = conflictID
	m.registrations[newID] = newRegistration

	if existingRegistration.State == RegPending || existingRegistration.State == RegApproved {
		existingRegistration.State = RegConflictPending
	}
	existingRegistration.ConflictID = conflictID
	m.registrations[existingID] = existingRegistration

	newCount := m.countConflictsForRegistrationLocked(newID)
	existingCount := m.countConflictsForRegistrationLocked(existingID)
	overCapacity := newCount >= m.maxConflictsPerReg || existingCount >= m.maxConflictsPerReg

	m.conflicts[conflictID] = conflict
	if !overCapacity {
		return cloneConflict(conflict), nil
	}

	item := m.enqueueManualLocked(
		ManualKindConflict, conflictID, conflict.CustomerID, conflict.ProductLine,
		fmt.Sprintf("conflict record capacity %d per registration reached", m.maxConflictsPerReg),
		at,
	)
	conflict.ManualReview = true
	conflict.ManualQueueID = item.ID
	m.conflicts[conflictID] = conflict

	return cloneConflict(conflict), fmt.Errorf("%w: %s", ErrConflictLimit, conflictID)
}

// ResolveConflict closes a pending conflict exactly once using the configured
// default adjudicator. A repeated call returns the stored result unchanged.
func (m *MarketingDealRegistration) ResolveConflict(conflictID, decision string, at time.Time) (Conflict, error) {
	return m.ResolveConflictAs(conflictID, decision, m.defaultResolver, at)
}

// ResolveConflictAs records the explicit adjudicator and keeps one-shot semantics.
func (m *MarketingDealRegistration) ResolveConflictAs(conflictID, decision, resolverID string, at time.Time) (Conflict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	conflict, ok := m.conflicts[conflictID]
	if !ok {
		return Conflict{}, ErrNotFound
	}
	if conflict.State != ConflictPending {
		return cloneConflict(conflict), nil
	}

	switch decision {
	case ConflictKeepExisting, ConflictRejectNew, ConflictJointFollow:
	default:
		return Conflict{}, ErrInvalidInput
	}

	decisionLocation := evidenceLocation(conflictID, EvidenceSideDecision, 0)
	conflict.State = decision
	conflict.Resolution = decision
	conflict.ResolvedAt = at
	if resolverID == "" {
		resolverID = m.defaultResolver
	}
	conflict.ResolverID = resolverID
	conflict.EvidenceLocations = append(conflict.EvidenceLocations, decisionLocation)
	m.evidence[decisionLocation] = EvidenceRecord{
		ID:         fmt.Sprintf("EV-%s-DECISION-001", conflictID),
		ConflictID: conflictID,
		Side:       EvidenceSideDecision,
		Sequence:   0,
		Reference:  decision,
		Location:   decisionLocation,
		WrittenAt:  at,
	}

	newRegistration := m.registrations[conflict.NewID]
	existingRegistration := m.registrations[conflict.ExistingID]
	newRegistration.ConflictID = conflictID
	existingRegistration.ConflictID = conflictID

	switch decision {
	case ConflictKeepExisting, ConflictRejectNew:
		newRegistration.State = RegRejected
		newRegistration.RejectedAt = at
		newRegistration.RejectReason = decision
		newRegistration.JointFollow = false
		m.registrations[conflict.NewID] = newRegistration
		m.registrations[conflict.ExistingID] = existingRegistration

	case ConflictJointFollow:
		newRegistration.State = RegApproved
		newRegistration.JointFollow = true
		if newRegistration.ApprovedAt.IsZero() {
			newRegistration.ApprovedAt = at
		}
		m.registrations[conflict.NewID] = newRegistration
		m.registrations[conflict.ExistingID] = existingRegistration
	}

	if conflict.ManualQueueID != "" {
		if item, exists := m.manualItems[conflict.ManualQueueID]; exists && item.Status == ManualReviewPending {
			item.Status = ManualReviewResolved
			m.manualItems[item.ID] = item
		}
		conflict.ManualReview = false
	}

	m.conflicts[conflictID] = conflict
	return cloneConflict(conflict), nil
}

// Renew extends the absolute end of a protected window exactly once. Owner, scope
// and start are unchanged; the second renewal is rejected and the old end remains.
func (m *MarketingDealRegistration) Renew(id string, newEnd time.Time, at time.Time) (ProtectionWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	registration, ok := m.registrations[id]
	if !ok {
		return ProtectionWindow{}, ErrNotFound
	}
	if registration.State == RegRejected {
		if window, exists := m.windows[id]; exists {
			return cloneWindow(window), ErrInvalidState
		}
		return ProtectionWindow{}, ErrInvalidState
	}
	if registration.State == RegExpired {
		if window, exists := m.windows[id]; exists {
			return cloneWindow(window), ErrExpiredReadOnly
		}
		return ProtectionWindow{}, ErrExpiredReadOnly
	}
	window, ok := m.windows[id]
	if !ok {
		return ProtectionWindow{}, ErrInvalidState
	}
	if window.State == WindowExpired {
		return cloneWindow(window), ErrExpiredReadOnly
	}
	if registration.State != RegProtected || !isEffectiveWindowState(window.State) {
		return cloneWindow(window), ErrInvalidState
	}
	if !at.Before(window.End) {
		m.expireRegistrationLocked(id, at)
		window = m.windows[id]
		return cloneWindow(window), ErrExpiredReadOnly
	}
	if window.RenewalCount >= 1 || len(window.RenewalHistory) >= 1 {
		return cloneWindow(window), ErrRenewalExhausted
	}
	if newEnd.IsZero() || !newEnd.After(window.End) {
		return cloneWindow(window), ErrInvalidInput
	}

	previousEnd := window.End
	window.End = newEnd
	window.RenewalCount = 1
	window.State = WindowRenewed
	window.RenewedAt = at
	window.RenewalHistory = append(window.RenewalHistory, RenewalRecord{
		RegistrationID: id,
		Sequence:       1,
		At:             at,
		PreviousEnd:    previousEnd,
		NewEnd:         newEnd,
	})
	m.windows[id] = window
	return cloneWindow(window), nil
}

// Expire marks every effective window whose absolute end is at or before now.
// Returned registration IDs are ordered by submission time and then ID.
func (m *MarketingDealRegistration) Expire(now time.Time) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	var dueIDs []string
	for id, window := range m.windows {
		if isEffectiveWindowState(window.State) && !now.Before(window.End) {
			dueIDs = append(dueIDs, id)
		}
	}
	sort.SliceStable(dueIDs, func(i, j int) bool {
		left := m.registrations[dueIDs[i]]
		right := m.registrations[dueIDs[j]]
		if !left.SubmittedAt.Equal(right.SubmittedAt) {
			return left.SubmittedAt.Before(right.SubmittedAt)
		}
		return dueIDs[i] < dueIDs[j]
	})

	expired := make([]string, 0, len(dueIDs))
	for _, id := range dueIDs {
		m.expireRegistrationLocked(id, now)
		expired = append(expired, id)
	}
	return expired
}

// Registration returns one registration by id.
func (m *MarketingDealRegistration) Registration(id string) (DealRegistration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	registration, ok := m.registrations[id]
	if !ok {
		return DealRegistration{}, ErrNotFound
	}
	return registration, nil
}

// Window returns one protection window by registration id.
func (m *MarketingDealRegistration) Window(id string) (ProtectionWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	window, ok := m.windows[id]
	if !ok {
		return ProtectionWindow{}, ErrNotFound
	}
	return cloneWindow(window), nil
}

// ActiveFor returns the registration whose exclusive protection interval covers at.
func (m *MarketingDealRegistration) ActiveFor(customerID, productLine string, at time.Time) (DealRegistration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	window, ok := m.coveringWindowLocked(customerID, productLine, at)
	if !ok {
		return DealRegistration{}, ErrNotFound
	}
	registration, ok := m.registrations[window.RegistrationID]
	if !ok {
		return DealRegistration{}, ErrNotFound
	}
	return registration, nil
}

// ConflictsFor returns the conflict history of one registration in raised order.
func (m *MarketingDealRegistration) ConflictsFor(registrationID string) []Conflict {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	var conflicts []Conflict
	for _, conflict := range m.conflicts {
		if conflict.NewID == registrationID || conflict.ExistingID == registrationID {
			conflicts = append(conflicts, cloneConflict(conflict))
		}
	}
	sort.SliceStable(conflicts, func(i, j int) bool {
		if !conflicts[i].RaisedAt.Equal(conflicts[j].RaisedAt) {
			return conflicts[i].RaisedAt.Before(conflicts[j].RaisedAt)
		}
		return conflicts[i].ID < conflicts[j].ID
	})
	return conflicts
}

// RenewalCount reports how many renewals a registration has used.
func (m *MarketingDealRegistration) RenewalCount(registrationID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if _, ok := m.registrations[registrationID]; !ok {
		return 0, ErrNotFound
	}
	window, ok := m.windows[registrationID]
	if !ok {
		return 0, nil
	}
	return window.RenewalCount, nil
}

// Conflict returns one conflict by conflict id.
func (m *MarketingDealRegistration) Conflict(conflictID string) (Conflict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	conflict, ok := m.conflicts[conflictID]
	if !ok {
		return Conflict{}, ErrNotFound
	}
	return cloneConflict(conflict), nil
}

// EvidenceRecords returns the immutable evidence index for a conflict, including
// both parties' evidence and the one-time decision record.
func (m *MarketingDealRegistration) EvidenceRecords(conflictID string) ([]EvidenceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	conflict, ok := m.conflicts[conflictID]
	if !ok {
		return nil, ErrNotFound
	}
	records := make([]EvidenceRecord, 0, len(conflict.EvidenceLocations))
	for _, location := range conflict.EvidenceLocations {
		if record, exists := m.evidence[location]; exists {
			records = append(records, record)
		}
	}
	return records, nil
}

// EvidenceRecordAt returns one immutable evidence record by logical location.
func (m *MarketingDealRegistration) EvidenceRecordAt(location string) (EvidenceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	record, ok := m.evidence[location]
	if !ok {
		return EvidenceRecord{}, ErrNotFound
	}
	return record, nil
}

// ManualQueue returns all overflow items in creation order.
func (m *MarketingDealRegistration) ManualQueue() []ManualReviewItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	items := make([]ManualReviewItem, 0, len(m.manualOrder))
	for _, id := range m.manualOrder {
		if item, ok := m.manualItems[id]; ok {
			items = append(items, item)
		}
	}
	return items
}

// ManualQueueFor returns overflow items for one customer and product line.
func (m *MarketingDealRegistration) ManualQueueFor(customerID, productLine string) []ManualReviewItem {
	items := m.ManualQueue()
	filtered := make([]ManualReviewItem, 0, len(items))
	for _, item := range items {
		if item.CustomerID == customerID && item.ProductLine == productLine {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// AcknowledgeManualReview marks a queue item as acknowledged by a human operator.
func (m *MarketingDealRegistration) AcknowledgeManualReview(itemID string) (ManualReviewItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	item, ok := m.manualItems[itemID]
	if !ok {
		return ManualReviewItem{}, ErrManualReviewNotFound
	}
	if item.Status == ManualReviewPending {
		item.Status = ManualReviewAcknowledged
		m.manualItems[itemID] = item
	}
	return item, nil
}

// RevokeRegistration ends an active protection because the deal was revoked.
func (m *MarketingDealRegistration) RevokeRegistration(id string, at time.Time, reason string) (DealRegistration, error) {
	return m.endProtection(id, RegRevoked, at, reason)
}

// MarkRegistrationWon ends an active protection because the deal was won.
func (m *MarketingDealRegistration) MarkRegistrationWon(id string, at time.Time, reason string) (DealRegistration, error) {
	return m.endProtection(id, RegWon, at, reason)
}

// Revoke is the concise lifecycle alias used by callers that only need the error.
func (m *MarketingDealRegistration) Revoke(id string, at time.Time) error {
	_, err := m.RevokeRegistration(id, at, "revoked")
	return err
}

// MarkWon is the concise lifecycle alias used by callers that only need the error.
func (m *MarketingDealRegistration) MarkWon(id string, at time.Time) error {
	_, err := m.MarkRegistrationWon(id, at, "won")
	return err
}

func (m *MarketingDealRegistration) endProtection(id, finalState string, at time.Time, reason string) (DealRegistration, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	registration, ok := m.registrations[id]
	if !ok {
		return DealRegistration{}, ErrNotFound
	}
	window, ok := m.windows[id]
	if !ok {
		return registration, ErrInvalidState
	}
	if registration.State == RegExpired || window.State == WindowExpired {
		return registration, ErrExpiredReadOnly
	}
	if registration.State == finalState || window.State == WindowInactive {
		return registration, nil
	}
	if registration.State != RegProtected || !isEffectiveWindowState(window.State) {
		return registration, ErrInvalidState
	}
	if reason == "" {
		reason = finalState
	}

	registration.State = finalState
	registration.ClosedAt = at
	registration.CloseReason = reason
	m.registrations[id] = registration

	window.State = WindowInactive
	window.ClosedAt = at
	window.CloseReason = reason
	m.windows[id] = window
	return registration, nil
}

// PauseProtection records a direct-sales intervention interval. The protected end
// and renewal count are deliberately unchanged.
func (m *MarketingDealRegistration) PauseProtection(id string, at time.Time, reason string) (ProtectionWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	registration, ok := m.registrations[id]
	if !ok {
		return ProtectionWindow{}, ErrNotFound
	}
	window, ok := m.windows[id]
	if !ok {
		return ProtectionWindow{}, ErrNotFound
	}
	if registration.State == RegExpired || window.State == WindowExpired {
		return cloneWindow(window), ErrExpiredReadOnly
	}
	if registration.State != RegProtected || !isEffectiveWindowState(window.State) {
		return cloneWindow(window), ErrInvalidState
	}
	if !at.Before(window.End) {
		m.expireRegistrationLocked(id, at)
		window = m.windows[id]
		return cloneWindow(window), ErrExpiredReadOnly
	}
	for _, interval := range window.Pauses {
		if interval.Open {
			return cloneWindow(window), ErrInvalidState
		}
	}
	if reason == "" {
		reason = "direct-sales intervention"
	}

	m.pauseSeq++
	interval := PauseInterval{
		ID:             fmt.Sprintf("PAUSE-%06d", m.pauseSeq),
		RegistrationID: id,
		StartedAt:      at,
		Reason:         reason,
		Open:           true,
	}
	window.Pauses = append(window.Pauses, interval)
	window.Paused = true
	window.PauseCount = len(window.Pauses)
	m.windows[id] = window
	return cloneWindow(window), nil
}

// ResumeProtection closes the latest open pause interval while retaining the
// original absolute protection deadline.
func (m *MarketingDealRegistration) ResumeProtection(id string, at time.Time, reason string) (ProtectionWindow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	window, ok := m.windows[id]
	if !ok {
		return ProtectionWindow{}, ErrNotFound
	}
	openIndex := -1
	for index := range window.Pauses {
		if window.Pauses[index].Open {
			openIndex = index
		}
	}
	if openIndex < 0 {
		return cloneWindow(window), ErrInvalidState
	}
	if at.Before(window.Pauses[openIndex].StartedAt) {
		return cloneWindow(window), ErrInvalidInput
	}

	interval := window.Pauses[openIndex]
	interval.Open = false
	interval.ResumedAt = at
	interval.ResumeReason = reason
	window.Pauses[openIndex] = interval
	window.Paused = false
	m.windows[id] = window
	return cloneWindow(window), nil
}

// Pause is the concise alias for PauseProtection.
func (m *MarketingDealRegistration) Pause(id string, at time.Time, reason string) (ProtectionWindow, error) {
	return m.PauseProtection(id, at, reason)
}

// Resume is the concise alias for ResumeProtection.
func (m *MarketingDealRegistration) Resume(id string, at time.Time, reason string) (ProtectionWindow, error) {
	return m.ResumeProtection(id, at, reason)
}

// PauseWindow is an explicit alias for PauseProtection.
func (m *MarketingDealRegistration) PauseWindow(id string, at time.Time, reason string) (ProtectionWindow, error) {
	return m.PauseProtection(id, at, reason)
}

// ResumeWindow is an explicit alias for ResumeProtection.
func (m *MarketingDealRegistration) ResumeWindow(id string, at time.Time, reason string) (ProtectionWindow, error) {
	return m.ResumeProtection(id, at, reason)
}

// AssignCustomerOwner records the customer master owner effective at an instant.
// It does not rewrite any historical registration owner.
func (m *MarketingDealRegistration) AssignCustomerOwner(customerID, ownerID string, effectiveAt time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if customerID == "" || ownerID == "" {
		return ErrInvalidInput
	}
	m.customerOwners[customerID] = append(m.customerOwners[customerID], CustomerOwnerAssignment{
		CustomerID:  customerID,
		OwnerID:     ownerID,
		EffectiveAt: effectiveAt,
	})
	return nil
}

// RecordCustomerMerger records an acquisition effective event. Historical windows
// keep their original owner, interval and renewal count.
func (m *MarketingDealRegistration) RecordCustomerMerger(merger CustomerMerger) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	if merger.FromCustomerID == "" || merger.ToCustomerID == "" || merger.EffectiveAt.IsZero() {
		return ErrInvalidInput
	}
	if merger.ID == "" {
		m.mergerSeq++
		merger.ID = fmt.Sprintf("MRG-%06d", m.mergerSeq)
	}
	m.mergers[merger.ID] = merger
	if merger.OwnerID != "" {
		m.customerOwners[merger.ToCustomerID] = append(m.customerOwners[merger.ToCustomerID], CustomerOwnerAssignment{
			CustomerID:  merger.ToCustomerID,
			OwnerID:     merger.OwnerID,
			EffectiveAt: merger.EffectiveAt,
			ChangeID:    merger.ID,
		})
	}
	return nil
}

func (m *MarketingDealRegistration) customerOwnerAtLocked(customerID string, at time.Time) (string, error) {
	assignments := m.customerOwners[customerID]
	var selected CustomerOwnerAssignment
	found := false
	for _, assignment := range assignments {
		if assignment.EffectiveAt.After(at) {
			continue
		}
		if !found || assignment.EffectiveAt.After(selected.EffectiveAt) {
			selected = assignment
			found = true
		}
	}
	if !found {
		return "", ErrNotFound
	}
	return selected.OwnerID, nil
}

// CustomerOwnerAt returns the master-data owner effective at at. Historical
// registration OwnerID values remain the attribution recorded at submission.
func (m *MarketingDealRegistration) CustomerOwnerAt(customerID string, at time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensureLocked()

	var latestMerger CustomerMerger
	mergerFound := false
	for _, merger := range m.mergers {
		if merger.FromCustomerID != customerID || merger.EffectiveAt.After(at) {
			continue
		}
		if !mergerFound || merger.EffectiveAt.After(latestMerger.EffectiveAt) {
			latestMerger = merger
			mergerFound = true
		}
	}
	if mergerFound {
		if latestMerger.OwnerID != "" {
			return latestMerger.OwnerID, nil
		}
		return m.customerOwnerAtLocked(latestMerger.ToCustomerID, at)
	}
	return m.customerOwnerAtLocked(customerID, at)
}
