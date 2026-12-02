package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidPair       = errors.New("invalid conflict pair")
	ErrDuplicatePair     = errors.New("conflict pair already exists")
	ErrPairNotFound      = errors.New("conflict pair not found")
	ErrInvalidHolder     = errors.New("invalid holder")
	ErrInvalidRoles      = errors.New("invalid role set")
	ErrInvalidException  = errors.New("invalid exception request")
	ErrExceptionExists   = errors.New("exception already exists for holder and pair")
	ErrExceptionNotFound = errors.New("exception not found")
	ErrExceptionState    = errors.New("exception state conflict")
	ErrInvalidApprover   = errors.New("invalid approver")
	ErrBadSnapshot       = errors.New("malformed sod snapshot")
)

// Grant outcomes.
const (
	GrantApplied         = "applied"
	GrantPendingConflict = "conflict_pending"
)

// Exception states.
const (
	ExceptionPending  = "pending"
	ExceptionActive   = "active"
	ExceptionExpired  = "expired"
	ExceptionRejected = "rejected"
)

// SodConfig carries the hard limit of the module.
type SodConfig struct {
	MaxExceptionsPerHolder int
}

// ConflictPair is one symmetric separation-of-duties conflict pair.
type ConflictPair struct {
	RoleA string
	RoleB string
}

// ConflictRecord is one conflicting or exception-covered role pair.
type ConflictRecord struct {
	HolderID    string
	RoleA       string
	RoleB       string
	ExceptionID string
	Covered     bool
}

// GrantResult reports whether a whole batch of roles was applied.
type GrantResult struct {
	HolderID     string
	Status       string
	AppliedRoles []string
	HeldRoles    []string
	Conflicts    []ConflictRecord
}

// PrecheckResult reports the final role set and its uncovered conflicts.
type PrecheckResult struct {
	HolderID   string
	Allowed    bool
	FinalRoles []string
	Conflicts  []ConflictRecord
}

// SodException is a one-time, absolutely expiring conflict exception.
type SodException struct {
	ExceptionID string
	HolderID    string
	RoleA       string
	RoleB       string
	Reason      string
	Approver    string
	State       string
	RequestedAt time.Time
	ApprovedAt  time.Time
	ExpiresAt   time.Time
}

// RevokeResult reports roles removed and the recomputed conflicts.
type RevokeResult struct {
	HolderID       string
	RemovedRoles   []string
	RemainingRoles []string
	Conflicts      []ConflictRecord
}

// HolderView is the full role, exception and conflict view of one holder.
type HolderView struct {
	HolderID         string
	Roles            []string
	ActiveExceptions []SodException
	Conflicts        []ConflictRecord
}

// ConflictListItem is one uncovered conflict across all holders.
type ConflictListItem struct {
	HolderID string
	RoleA    string
	RoleB    string
}

// OrgSodConflictGuard owns conflict pairs, role grants and timed exceptions.
type OrgSodConflictGuard struct {
	cfg SodConfig
	now time.Time
}

// NewOrgSodConflictGuard builds an empty module with the given limit.
func NewOrgSodConflictGuard(cfg SodConfig) *OrgSodConflictGuard {
	return &OrgSodConflictGuard{cfg: cfg}
}

// Config returns the limit the module was built with.
func (g *OrgSodConflictGuard) Config() SodConfig {
	return g.cfg
}

// SetNow moves the module clock used by exception expiry.
func (g *OrgSodConflictGuard) SetNow(now time.Time) {
	g.now = now
}

// AddConflictPair registers one symmetric conflict pair.
func (g *OrgSodConflictGuard) AddConflictPair(a, b string) error {
	return errNotImplemented
}

// RemoveConflictPair removes one symmetric conflict pair.
func (g *OrgSodConflictGuard) RemoveConflictPair(a, b string) error {
	return errNotImplemented
}

// IsConflictPair reports whether two roles form a conflict pair.
func (g *OrgSodConflictGuard) IsConflictPair(a, b string) bool {
	return false
}

// PrecheckGrant evaluates the final role set before a batch grant.
func (g *OrgSodConflictGuard) PrecheckGrant(holderID string, roles []string) (PrecheckResult, error) {
	return PrecheckResult{}, errNotImplemented
}

// GrantRoles applies a whole batch of roles only when no uncovered conflict remains.
func (g *OrgSodConflictGuard) GrantRoles(holderID string, roles []string) (GrantResult, error) {
	return GrantResult{}, errNotImplemented
}

// RevokeRoles removes roles and recomputes conflicts immediately.
func (g *OrgSodConflictGuard) RevokeRoles(holderID string, roles []string) (RevokeResult, error) {
	return RevokeResult{}, errNotImplemented
}

// RequestException creates a one-time exception bound to a holder and pair.
func (g *OrgSodConflictGuard) RequestException(holderID, roleA, roleB, reason string, expiresAt time.Time) (SodException, error) {
	return SodException{}, errNotImplemented
}

// ApproveException activates a pending exception.
func (g *OrgSodConflictGuard) ApproveException(exceptionID, approver string) (SodException, error) {
	return SodException{}, errNotImplemented
}

// QueryException returns one exception record.
func (g *OrgSodConflictGuard) QueryException(exceptionID string) (SodException, bool) {
	return SodException{}, false
}

// SweepExpired revokes every exception whose absolute expiry has passed.
func (g *OrgSodConflictGuard) SweepExpired() (int, error) {
	return 0, errNotImplemented
}

// Conflicts returns the uncovered conflicts of one holder.
func (g *OrgSodConflictGuard) Conflicts(holderID string) ([]ConflictRecord, error) {
	return nil, errNotImplemented
}

// ConflictList returns every uncovered conflict across holders.
func (g *OrgSodConflictGuard) ConflictList() ([]ConflictListItem, error) {
	return nil, errNotImplemented
}

// HolderView returns roles, active exceptions and conflicts of one holder.
func (g *OrgSodConflictGuard) HolderView(holderID string) (HolderView, error) {
	return HolderView{}, errNotImplemented
}

// Snapshot serialises pairs, roles and exceptions for recovery.
func (g *OrgSodConflictGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (g *OrgSodConflictGuard) Restore(data []byte) error {
	return errNotImplemented
}
