package task

import (
	"errors"
	"time"
)

var (
	ErrNotImplemented     = errors.New("not implemented")
	ErrNotFound           = errors.New("not found")
	ErrDuplicateID        = errors.New("duplicate id")
	ErrInvalidInput       = errors.New("invalid input")
	ErrInvalidState       = errors.New("invalid state")
	ErrProtectionConflict = errors.New("active protection window exists")
	ErrRenewalExhausted   = errors.New("renewal already used")
	ErrExpiredReadOnly    = errors.New("expired registration is read-only")
	ErrConflictLimit      = errors.New("conflict limit reached, manual review required")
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
)

// DealRegistration is a channel deal registration owned by one sales owner.
type DealRegistration struct {
	ID          string
	CustomerID  string
	ProductLine string
	OwnerID     string
	State       string
	SubmittedAt time.Time
	ApprovedAt  time.Time
	ConflictID  string
	JointFollow bool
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
}

// Conflict records a dispute between two registrations on the same customer and line.
type Conflict struct {
	ID               string
	NewID            string
	ExistingID       string
	CustomerID       string
	ProductLine      string
	State            string
	Resolution       string
	RaisedAt         time.Time
	ResolvedAt       time.Time
	NewEvidence      []string
	ExistingEvidence []string
}

// MarketingDealRegistration coordinates registrations, protection windows and conflicts.
type MarketingDealRegistration struct {
	registrations map[string]DealRegistration
	windows       map[string]ProtectionWindow
	conflicts     map[string]Conflict
	conflictSeq   int
}

// NewMarketingDealRegistration returns an empty registration ledger.
func NewMarketingDealRegistration() *MarketingDealRegistration {
	return &MarketingDealRegistration{
		registrations: make(map[string]DealRegistration),
		windows:       make(map[string]ProtectionWindow),
		conflicts:     make(map[string]Conflict),
	}
}

// Submit records a new registration in pending state.
func (m *MarketingDealRegistration) Submit(id, customerID, productLine, ownerID string, at time.Time) (DealRegistration, error) {
	return DealRegistration{}, ErrNotImplemented
}

// Approve moves a pending registration to approved or conflict pending.
func (m *MarketingDealRegistration) Approve(id string, at time.Time) (DealRegistration, error) {
	return DealRegistration{}, ErrNotImplemented
}

// OpenWindow opens a protection window for an approved registration.
func (m *MarketingDealRegistration) OpenWindow(id string, start, end time.Time) (ProtectionWindow, error) {
	return ProtectionWindow{}, ErrNotImplemented
}

// RaiseConflict files a conflict between a new registration and an existing one.
func (m *MarketingDealRegistration) RaiseConflict(newID, existingID string, newEvidence, existingEvidence []string, at time.Time) (Conflict, error) {
	return Conflict{}, ErrNotImplemented
}

// ResolveConflict closes a pending conflict with one of the allowed decisions.
func (m *MarketingDealRegistration) ResolveConflict(conflictID, decision string, at time.Time) (Conflict, error) {
	return Conflict{}, ErrNotImplemented
}

// Renew extends a protection window once without changing its scope.
func (m *MarketingDealRegistration) Renew(id string, newEnd time.Time, at time.Time) (ProtectionWindow, error) {
	return ProtectionWindow{}, ErrNotImplemented
}

// Expire marks all protection windows ending at or before now as expired.
func (m *MarketingDealRegistration) Expire(now time.Time) []string {
	return nil
}

// Registration returns one registration by id.
func (m *MarketingDealRegistration) Registration(id string) (DealRegistration, error) {
	return DealRegistration{}, ErrNotImplemented
}

// Window returns one protection window by registration id.
func (m *MarketingDealRegistration) Window(id string) (ProtectionWindow, error) {
	return ProtectionWindow{}, ErrNotImplemented
}

// ActiveFor returns the registration whose protection window covers at.
func (m *MarketingDealRegistration) ActiveFor(customerID, productLine string, at time.Time) (DealRegistration, error) {
	return DealRegistration{}, ErrNotImplemented
}

// ConflictsFor returns the conflict history of one registration.
func (m *MarketingDealRegistration) ConflictsFor(registrationID string) []Conflict {
	return nil
}

// RenewalCount reports how many renewals a registration has used.
func (m *MarketingDealRegistration) RenewalCount(registrationID string) (int, error) {
	return 0, ErrNotImplemented
}
