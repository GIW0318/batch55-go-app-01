package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrCaseNotFound         = errors.New("offboarding case not found")
	ErrCaseExists           = errors.New("offboarding case already exists")
	ErrNoEntitlements       = errors.New("offboarding case has no entitlements")
	ErrDuplicateEntitlement = errors.New("duplicate entitlement in offboarding case")
	ErrTooManyEntitlements  = errors.New("offboarding entitlement limit reached")
	ErrItemNotFound         = errors.New("revocation item not found")
	ErrWrongOwner           = errors.New("revocation item assigned to another owner")
	ErrNotDue               = errors.New("revocation confirmation not overdue")
	ErrItemEscalated        = errors.New("revocation item is escalated")
	ErrItemState            = errors.New("revocation item state conflict")
	ErrInvalidIsolation     = errors.New("isolation expiry must be in the future")
	ErrUnconfirmedItems     = errors.New("offboarding case still has unconfirmed items")
	ErrEmployeeOffboarded   = errors.New("employee already offboarded")
)

// Offboarding case states.
const (
	CaseRevoking    = "revoking"
	CaseClosedState = "closed"
)

// Revocation item states.
const (
	ItemPendingConfirmation = "pending_confirmation"
	ItemRevoked             = "revoked"
	ItemEscalated           = "escalated"
	ItemIsolated            = "isolated"
)

// OffboardingConfig carries the confirmation timeout and item limit.
type OffboardingConfig struct {
	ConfirmTimeout  time.Duration
	MaxEntitlements int
}

// Entitlement is one system entitlement to recover from a leaving employee.
type Entitlement struct {
	ID      string
	System  string
	OwnerID string
}

// OffboardingCase is one employee offboarding record.
type OffboardingCase struct {
	ID          string
	EmployeeID  string
	Status      string
	EffectiveAt time.Time
	ClosedAt    time.Time
}

// RevocationItem is one entitlement recovery line of an offboarding case.
type RevocationItem struct {
	ID             string
	CaseID         string
	EntitlementID  string
	System         string
	OwnerID        string
	Status         string
	AssignedAt     time.Time
	IsolationUntil time.Time
}

// ClosureCheck reports whether an offboarding case may be closed.
type ClosureCheck struct {
	CaseID   string
	CanClose bool
	Missing  []string
	Isolated []string
}

// OrgOffboardingRevocation owns offboarding cases and entitlement recovery items.
type OrgOffboardingRevocation struct {
	cfg OffboardingConfig
	now time.Time
}

// NewOrgOffboardingRevocation builds an empty module with the given limits.
func NewOrgOffboardingRevocation(cfg OffboardingConfig) *OrgOffboardingRevocation {
	return &OrgOffboardingRevocation{cfg: cfg}
}

// Config returns the limits the module was built with.
func (o *OrgOffboardingRevocation) Config() OffboardingConfig {
	return o.cfg
}

// SetNow moves the module clock used for escalation and isolation expiry.
func (o *OrgOffboardingRevocation) SetNow(now time.Time) {
	o.now = now
}

// Initiate opens one offboarding case and expands its entitlement items.
func (o *OrgOffboardingRevocation) Initiate(employeeID string, entitlements []Entitlement, effectiveAt time.Time) (*OffboardingCase, error) {
	return nil, errNotImplemented
}

// Expand returns the revocation items of one offboarding case.
func (o *OrgOffboardingRevocation) Expand(caseID string) ([]RevocationItem, error) {
	return nil, errNotImplemented
}

// ConfirmRevoked records one owner confirmation of a recovered entitlement.
func (o *OrgOffboardingRevocation) ConfirmRevoked(caseID, itemID, ownerID string) error {
	return errNotImplemented
}

// Escalate moves one overdue confirmation to escalation.
func (o *OrgOffboardingRevocation) Escalate(caseID, itemID string) error {
	return errNotImplemented
}

// Reassign gives an escalated or pending item to another owner.
func (o *OrgOffboardingRevocation) Reassign(caseID, itemID, ownerID string) error {
	return errNotImplemented
}

// Isolate moves one item that cannot be recovered into a dated isolation.
func (o *OrgOffboardingRevocation) Isolate(caseID, itemID string, until time.Time) error {
	return errNotImplemented
}

// ProcessIsolationExpiry force revokes every isolation whose expiry has passed.
func (o *OrgOffboardingRevocation) ProcessIsolationExpiry() ([]string, error) {
	return nil, errNotImplemented
}

// CheckClosure reports missing items and isolated items of one case.
func (o *OrgOffboardingRevocation) CheckClosure(caseID string) (ClosureCheck, error) {
	return ClosureCheck{}, errNotImplemented
}

// Close closes one offboarding case when every item is recovered or isolated.
func (o *OrgOffboardingRevocation) Close(caseID string) error {
	return errNotImplemented
}

// Grant rejects a new entitlement grant once the employee has left.
func (o *OrgOffboardingRevocation) Grant(employeeID, entitlementID string) error {
	return errNotImplemented
}

// Case returns one offboarding case.
func (o *OrgOffboardingRevocation) Case(caseID string) (OffboardingCase, bool) {
	return OffboardingCase{}, false
}

// ItemState returns the state of one revocation item.
func (o *OrgOffboardingRevocation) ItemState(caseID, itemID string) (string, bool) {
	return "", false
}
