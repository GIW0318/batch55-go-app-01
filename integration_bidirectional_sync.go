package task

import "errors"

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
	errNotImplemented = errors.New("not implemented")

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

// IntegrationBidirectionalSync owns field ownership and the conflict queue.
type IntegrationBidirectionalSync struct{}

// NewIntegrationBidirectionalSync creates an empty sync registry.
func NewIntegrationBidirectionalSync() *IntegrationBidirectionalSync {
	return &IntegrationBidirectionalSync{}
}

// DeclareOwnership assigns the single owner side of a new field.
func (s *IntegrationBidirectionalSync) DeclareOwnership(field, ownerSide string) error {
	return errNotImplemented
}

// ReviseOwnership changes a field's owner under the expected configuration version.
func (s *IntegrationBidirectionalSync) ReviseOwnership(field, newOwner string, expectedVersion int) error {
	return errNotImplemented
}

// Ownership returns the owner side and ownership version of a field.
func (s *IntegrationBidirectionalSync) Ownership(field string) (string, int, bool) {
	return "", 0, false
}

// OwnershipVersion returns the current ownership configuration version.
func (s *IntegrationBidirectionalSync) OwnershipVersion() int {
	return 0
}

// Seed creates a record with initial values on both sides.
func (s *IntegrationBidirectionalSync) Seed(recordID string, values map[string]string) error {
	return errNotImplemented
}

// ReceiveChange accepts a change and applies, overrides or conflicts it.
func (s *IntegrationBidirectionalSync) ReceiveChange(req ChangeRequest) (ChangeDecision, error) {
	return ChangeDecision{}, errNotImplemented
}

// PendingConflict returns the conflict currently held for a record.
func (s *IntegrationBidirectionalSync) PendingConflict(recordID string) (ConflictView, bool) {
	return ConflictView{}, false
}

// ResolveConflict applies one side of a conflict exactly once.
func (s *IntegrationBidirectionalSync) ResolveConflict(recordID, field, keepSide string) (ChangeDecision, error) {
	return ChangeDecision{}, errNotImplemented
}

// Resume lifts the pause after a conflict has been resolved.
func (s *IntegrationBidirectionalSync) Resume(recordID string) error {
	return errNotImplemented
}

// RecordView returns the visible record state with value sources and versions.
func (s *IntegrationBidirectionalSync) RecordView(recordID string) (RecordView, error) {
	return RecordView{}, errNotImplemented
}

// FieldSource returns the side that supplied the current field value.
func (s *IntegrationBidirectionalSync) FieldSource(recordID, field string) (string, error) {
	return "", errNotImplemented
}
