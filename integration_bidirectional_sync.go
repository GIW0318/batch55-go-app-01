package task

import (
	"errors"
	"fmt"
	"sync"
)

// ChangeRequest is one field change arriving from a sync side.
type ChangeRequest struct {
	RecordID    string
	Field       string
	Side        string
	Value       string
	BaseVersion int
}

// ChangeDecision reports how a change was handled.
type ChangeDecision struct {
	RecordID   string
	Field      string
	Side       string
	Outcome    string
	Applied    bool
	Version    int
	ConflictID string
}

// ConflictView is the pending or resolved conflict for one record field.
type ConflictView struct {
	RecordID    string
	Field       string
	OwnerSide   string
	OtherSide   string
	OwnerValue  string
	OtherValue  string
	BaseVersion int
	Status      string
}

// RecordView is the externally visible state of one synced record.
type RecordView struct {
	RecordID   string
	State      string
	SyncPaused bool
	Values     map[string]string
	Sources    map[string]string
	Versions   map[string]int
}

// Sync sides.
const (
	SideUpstream   = "upstream"
	SideDownstream = "downstream"
)

// Change outcomes.
const (
	OutcomeApplied    = "applied"
	OutcomeOverridden = "overridden"
	OutcomeConflict   = "conflict"
	OutcomeResolved   = "resolved"
)

// Record states.
const (
	RecordConsistent = "consistent"
	RecordConflict   = "conflict"
	RecordResolved   = "resolved"
)

// Conflict states.
const (
	ConflictPending  = "pending"
	ConflictResolved = "resolved"
)

var (
	ErrOwnershipExists      = errors.New("field already has a different owner")
	ErrOwnershipNotDeclared = errors.New("field ownership not declared")
	ErrRecordNotFound       = errors.New("sync record not found")
	ErrRecordExists         = errors.New("sync record already exists")
	ErrSyncPaused           = errors.New("record sync is paused by an unresolved conflict")
	ErrConflictNotFound     = errors.New("conflict not found")
	ErrConflictPending      = errors.New("conflict is still pending")
	ErrConflictResolved     = errors.New("conflict already resolved")
	ErrStaleChange          = errors.New("change base version is not current")
	ErrInvalidSide          = errors.New("invalid sync side")
	ErrInvalidArgument      = errors.New("invalid argument")
)

// candidateState is a non-owner proposal that never touched the official value.
type candidateState struct {
	side        string
	value       string
	baseVersion int
	cfgVersion  int
}

// fieldState is the per-field official truth: value, supplying side and the
// monotonically advancing data version.
type fieldState struct {
	value   string
	source  string
	version int
	cand    *candidateState
}

// syncRecord is one customer record and all of its fields.
type syncRecord struct {
	id     string
	state  string
	paused bool
	fields map[string]*fieldState
}

// conflictState snapshots both competing proposals and the ownership judgment
// in force when the conflict was created. It is immutable once recorded.
type conflictState struct {
	id          string
	recordID    string
	field       string
	ownerSide   string
	otherSide   string
	ownerValue  string
	otherValue  string
	baseVersion int
	status      string
	keepSide    string
	version     int
}

// IntegrationBidirectionalSync owns field ownership and the conflict queue.
//
// Every public operation is serialized by mu so that version advancement and
// the value/source update of a field happen as one atomic step; RecordView
// returns fresh maps and therefore never exposes a half-updated record.
type IntegrationBidirectionalSync struct {
	mu          sync.Mutex
	cfgVersion  int
	owners      map[string]string
	records     map[string]*syncRecord
	conflicts   map[string]*conflictState
	conflictSeq int
}

// NewIntegrationBidirectionalSync creates an empty sync registry.
func NewIntegrationBidirectionalSync() *IntegrationBidirectionalSync {
	return &IntegrationBidirectionalSync{
		owners:    make(map[string]string),
		records:   make(map[string]*syncRecord),
		conflicts: make(map[string]*conflictState),
	}
}

func validSyncSide(side string) bool {
	return side == SideUpstream || side == SideDownstream
}

// DeclareOwnership assigns the single owner side of a new field. Declaring the
// same owner again is idempotent; declaring a different owner is rejected and
// leaves the configuration version unchanged.
func (s *IntegrationBidirectionalSync) DeclareOwnership(field, ownerSide string) error {
	if field == "" {
		return fmt.Errorf("%w: empty field name", ErrInvalidArgument)
	}
	if !validSyncSide(ownerSide) {
		return fmt.Errorf("%w: %q", ErrInvalidSide, ownerSide)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, ok := s.owners[field]; ok {
		if existing == ownerSide {
			return nil
		}
		return fmt.Errorf("%w: field %q is owned by %q and cannot be declared for %q",
			ErrOwnershipExists, field, existing, ownerSide)
	}

	s.cfgVersion++
	s.owners[field] = ownerSide
	return nil
}

// ReviseOwnership changes a field's owner under the expected configuration
// version. The optimistic version check ensures concurrent configuration
// edits are not mixed; every successful revision advances the config version.
func (s *IntegrationBidirectionalSync) ReviseOwnership(field, newOwner string, expectedVersion int) error {
	if field == "" {
		return fmt.Errorf("%w: empty field name", ErrInvalidArgument)
	}
	if !validSyncSide(newOwner) {
		return fmt.Errorf("%w: %q", ErrInvalidSide, newOwner)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	currentOwner, ok := s.owners[field]
	if !ok {
		return fmt.Errorf("%w: field %q", ErrOwnershipNotDeclared, field)
	}
	if expectedVersion != s.cfgVersion {
		return fmt.Errorf("%w: ownership config expected version %d but current version is %d",
			ErrStaleChange, expectedVersion, s.cfgVersion)
	}
	if currentOwner == newOwner {
		return nil
	}

	s.cfgVersion++
	s.owners[field] = newOwner
	return nil
}

// Ownership returns the field's single owner side together with the current
// ownership configuration version governing that assignment.
func (s *IntegrationBidirectionalSync) Ownership(field string) (string, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	owner, ok := s.owners[field]
	if !ok {
		return "", 0, false
	}
	return owner, s.cfgVersion, true
}

// OwnershipVersion returns the current ownership configuration version.
func (s *IntegrationBidirectionalSync) OwnershipVersion() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfgVersion
}

// Seed creates a record with initial field values at data version zero.
// Seeding does not require ownership to be declared; undeclared seeded fields
// simply reject later changes until ownership is declared.
func (s *IntegrationBidirectionalSync) Seed(recordID string, values map[string]string) error {
	if recordID == "" {
		return fmt.Errorf("%w: empty record id", ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.records[recordID]; exists {
		return fmt.Errorf("%w: %q", ErrRecordExists, recordID)
	}

	record := &syncRecord{
		id:     recordID,
		state:  RecordConsistent,
		fields: make(map[string]*fieldState, len(values)),
	}
	for field, value := range values {
		record.fields[field] = &fieldState{value: value, source: "", version: 0}
	}
	s.records[recordID] = record
	return nil
}

// ReceiveChange accepts a change and applies, overrides or conflicts it. The
// ownership judgment is taken from the configuration version effective when
// the call is serialized; already recorded candidates and conflicts keep the
// judgment they were received with.
func (s *IntegrationBidirectionalSync) ReceiveChange(req ChangeRequest) (ChangeDecision, error) {
	if req.RecordID == "" || req.Field == "" {
		return ChangeDecision{}, fmt.Errorf("%w: missing record id or field", ErrInvalidArgument)
	}
	if !validSyncSide(req.Side) {
		return ChangeDecision{}, fmt.Errorf("%w: %q", ErrInvalidSide, req.Side)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.records[req.RecordID]
	if !ok {
		return ChangeDecision{}, fmt.Errorf("%w: %q", ErrRecordNotFound, req.RecordID)
	}

	// A conflict pause freezes the whole record: no field may change and no
	// version may advance until the conflict is adjudicated and resumed.
	if record.paused {
		return ChangeDecision{RecordID: req.RecordID, Field: req.Field, Side: req.Side},
			fmt.Errorf("%w: record %q field %q", ErrSyncPaused, req.RecordID, req.Field)
	}

	ownerSide, declared := s.owners[req.Field]
	if !declared {
		// No candidate is stored and the record view is untouched; other
		// fields of the record are unaffected.
		return ChangeDecision{}, fmt.Errorf("%w: field %q", ErrOwnershipNotDeclared, req.Field)
	}

	field := record.fields[req.Field]
	if field == nil {
		field = &fieldState{value: "", source: "", version: 0}
		record.fields[req.Field] = field
	}

	if ownerSide == req.Side {
		// Owner submissions must be based on the current field version.
		if req.BaseVersion != field.version {
			return ChangeDecision{RecordID: req.RecordID, Field: req.Field, Side: req.Side},
				fmt.Errorf("%w: field %q base version %d is not current version %d",
					ErrStaleChange, req.Field, req.BaseVersion, field.version)
		}

		// A pending proposal from the other side based on the same version
		// means both sides edited the owned field from one baseline: queue a
		// conflict and pause the record instead of silently overwriting.
		if field.cand != nil && field.cand.side != req.Side && field.cand.baseVersion == req.BaseVersion {
			conflict := s.createConflictLocked(record, req.Field, ownerSide, field.cand, req)
			record.state = RecordConflict
			record.paused = true
			field.cand = nil
			return ChangeDecision{
				RecordID:   req.RecordID,
				Field:      req.Field,
				Side:       req.Side,
				Outcome:    OutcomeConflict,
				Applied:    false,
				Version:    field.version,
				ConflictID: conflict.id,
			}, nil
		}

		// Apply value, source and version together under the same lock. Empty
		// values are normal changes and still advance the version.
		field.value = req.Value
		field.source = req.Side
		field.version++
		field.cand = nil
		record.state = RecordConsistent
		return ChangeDecision{
			RecordID: req.RecordID,
			Field:    req.Field,
			Side:     req.Side,
			Outcome:  OutcomeApplied,
			Applied:  true,
			Version:  field.version,
		}, nil
	}

	// Non-owner side: retain the proposal as a candidate only. The official
	// value, source and version are untouched; the candidate keeps its base
	// version for later adjudication.
	field.cand = &candidateState{
		side:        req.Side,
		value:       req.Value,
		baseVersion: req.BaseVersion,
		cfgVersion:  s.cfgVersion,
	}
	return ChangeDecision{
		RecordID: req.RecordID,
		Field:    req.Field,
		Side:     req.Side,
		Outcome:  OutcomeOverridden,
		Applied:  false,
		Version:  field.version,
	}, nil
}

// createConflictLocked snapshots both proposals and the ownership sides in
// force at conflict creation. The caller holds s.mu.
func (s *IntegrationBidirectionalSync) createConflictLocked(record *syncRecord, field, ownerSide string,
	candidate *candidateState, req ChangeRequest) *conflictState {
	s.conflictSeq++
	conflict := &conflictState{
		id:          fmt.Sprintf("conflict-%s-%s-%d", record.id, field, s.conflictSeq),
		recordID:    record.id,
		field:       field,
		ownerSide:   ownerSide,
		otherSide:   candidate.side,
		ownerValue:  req.Value,
		otherValue:  candidate.value,
		baseVersion: req.BaseVersion,
		status:      ConflictPending,
	}
	s.conflicts[record.id] = conflict
	return conflict
}

// PendingConflict returns the conflict currently held for a record. A conflict
// remains visible after adjudication with status "resolved" so the audit trail
// and the one-shot resolution result stay queryable.
func (s *IntegrationBidirectionalSync) PendingConflict(recordID string) (ConflictView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	conflict, ok := s.conflicts[recordID]
	if !ok {
		return ConflictView{}, false
	}
	return ConflictView{
		RecordID:    conflict.recordID,
		Field:       conflict.field,
		OwnerSide:   conflict.ownerSide,
		OtherSide:   conflict.otherSide,
		OwnerValue:  conflict.ownerValue,
		OtherValue:  conflict.otherValue,
		BaseVersion: conflict.baseVersion,
		Status:      conflict.status,
	}, true
}

// ResolveConflict keeps exactly one side of a pending conflict and applies
// that side's retained value once. Keeping either the owner side or the
// candidate side is legal. A second resolution returns ErrConflictResolved
// without changing value or version. The record stays paused afterwards and
// must be resumed explicitly.
func (s *IntegrationBidirectionalSync) ResolveConflict(recordID, field, keepSide string) (ChangeDecision, error) {
	if recordID == "" || field == "" {
		return ChangeDecision{}, fmt.Errorf("%w: missing record id or field", ErrInvalidArgument)
	}
	if !validSyncSide(keepSide) {
		return ChangeDecision{}, fmt.Errorf("%w: %q", ErrInvalidSide, keepSide)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.records[recordID]
	if !ok {
		return ChangeDecision{}, fmt.Errorf("%w: %q", ErrRecordNotFound, recordID)
	}
	conflict, ok := s.conflicts[recordID]
	if !ok || conflict.field != field {
		return ChangeDecision{}, fmt.Errorf("%w: record %q field %q", ErrConflictNotFound, recordID, field)
	}
	if conflict.status == ConflictResolved {
		return ChangeDecision{
			RecordID:   recordID,
			Field:      field,
			Side:       keepSide,
			Outcome:    OutcomeResolved,
			Applied:    false,
			Version:    conflict.version,
			ConflictID: conflict.id,
		}, fmt.Errorf("%w: record %q field %q", ErrConflictResolved, recordID, field)
	}

	var keepValue, keepSource string
	switch keepSide {
	case conflict.ownerSide:
		keepValue = conflict.ownerValue
		keepSource = conflict.ownerSide
	case conflict.otherSide:
		keepValue = conflict.otherValue
		keepSource = conflict.otherSide
	default:
		return ChangeDecision{}, fmt.Errorf("%w: side %q is not a party to conflict %s",
			ErrInvalidArgument, keepSide, conflict.id)
	}

	resolvedField := record.fields[field]
	if resolvedField == nil {
		resolvedField = &fieldState{}
		record.fields[field] = resolvedField
	}

	// The adjudication lands value, source and version together.
	resolvedField.value = keepValue
	resolvedField.source = keepSource
	resolvedField.version++
	resolvedField.cand = nil

	conflict.status = ConflictResolved
	conflict.keepSide = keepSide
	conflict.version = resolvedField.version

	record.state = RecordResolved
	// record.paused intentionally stays true until Resume is called.
	return ChangeDecision{
		RecordID:   recordID,
		Field:      field,
		Side:       keepSide,
		Outcome:    OutcomeResolved,
		Applied:    true,
		Version:    resolvedField.version,
		ConflictID: conflict.id,
	}, nil
}

// Resume lifts the record pause after the held conflict has been adjudicated.
// Resuming a record whose conflict is still pending returns ErrConflictPending.
// Resuming an already consistent/resumed record is an idempotent no-op.
func (s *IntegrationBidirectionalSync) Resume(recordID string) error {
	if recordID == "" {
		return fmt.Errorf("%w: empty record id", ErrInvalidArgument)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.records[recordID]
	if !ok {
		return fmt.Errorf("%w: %q", ErrRecordNotFound, recordID)
	}

	if record.paused {
		conflict, ok := s.conflicts[recordID]
		if !ok || conflict.status == ConflictPending {
			return fmt.Errorf("%w: record %q", ErrConflictPending, recordID)
		}
	}

	record.paused = false
	record.state = RecordConsistent
	return nil
}

// RecordView returns a snapshot of the visible record state. The returned maps
// are fresh copies, so callers cannot mutate registry state and readers never
// observe a partially applied update.
func (s *IntegrationBidirectionalSync) RecordView(recordID string) (RecordView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.records[recordID]
	if !ok {
		return RecordView{}, fmt.Errorf("%w: %q", ErrRecordNotFound, recordID)
	}

	values := make(map[string]string, len(record.fields))
	sources := make(map[string]string, len(record.fields))
	versions := make(map[string]int, len(record.fields))
	for field, state := range record.fields {
		values[field] = state.value
		sources[field] = state.source
		versions[field] = state.version
	}

	return RecordView{
		RecordID:   record.id,
		State:      record.state,
		SyncPaused: record.paused,
		Values:     values,
		Sources:    sources,
		Versions:   versions,
	}, nil
}

// FieldSource returns the side that supplied the current value of a field.
func (s *IntegrationBidirectionalSync) FieldSource(recordID, field string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	record, ok := s.records[recordID]
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrRecordNotFound, recordID)
	}
	state, ok := record.fields[field]
	if !ok {
		return "", fmt.Errorf("%w: record %q field %q", ErrInvalidArgument, recordID, field)
	}
	return state.source, nil
}
