package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidInput            = errors.New("invalid input")
	ErrTransferExists          = errors.New("transfer order already exists")
	ErrTransferNotFound        = errors.New("transfer order not found")
	ErrBaselineNotFound        = errors.New("position baseline not found")
	ErrBaselineVersionConflict = errors.New("position baseline version already exists")
	ErrTransferState           = errors.New("transfer order state conflict")
	ErrEffectiveTooEarly       = errors.New("transfer effective date has not arrived")
	ErrTransferEffective       = errors.New("transfer order is already effective")
	ErrExceptionNotOwned       = errors.New("exception requires an accountable owner")
	ErrReceiptUnknown          = errors.New("receipt does not match a pending entitlement")
	ErrBadSnapshot             = errors.New("malformed access rebaseline snapshot")
)

// Transfer order states.
const (
	TransferDraft     = "draft"
	TransferPending   = "pending"
	TransferApplying  = "applying"
	TransferEffective = "effective"
	TransferRevoked   = "revoked"
)

// Exception states.
const (
	ExceptionRetained = "retained"
	ExceptionExpired  = "expired"
)

// Entitlement sources.
const (
	SourcePosition  = "position_baseline"
	SourceGrant     = "new_baseline_grant"
	SourceException = "exception_retention"
)

// OrgConfig carries the hard exception retention budget.
type OrgConfig struct {
	MaxExceptionRetention time.Duration
}

// BaselineEntitlement is one entitlement inside a position baseline.
type BaselineEntitlement struct {
	ID     string
	System string
}

// PositionBaseline is one immutable version of a position access baseline.
type PositionBaseline struct {
	PositionID   string
	Version      string
	Entitlements []BaselineEntitlement
}

// TransferOrder is one employee move between positions.
type TransferOrder struct {
	ID           string
	EmployeeID   string
	FromPosition string
	ToPosition   string
	FromVersion  string
	ToVersion    string
	State        string
	EffectiveAt  time.Time
	AppliedAt    time.Time
	CompletedAt  time.Time
}

// AccessDiff is the entitlement difference between two baseline versions.
type AccessDiff struct {
	Revoke []BaselineEntitlement
	Grant  []BaselineEntitlement
	Keep   []BaselineEntitlement
}

// ExceptionGrant is one old-baseline entitlement retained across the move.
type ExceptionGrant struct {
	ID            string
	TransferID    string
	EntitlementID string
	OwnerID       string
	Until         time.Time
	State         string
}

// RevokeReceipt records one system's answer for one old entitlement.
type RevokeReceipt struct {
	TransferID    string
	EntitlementID string
	System        string
	OK            bool
	At            time.Time
}

// EntitlementGrant is one active entitlement held by an employee.
type EntitlementGrant struct {
	ID     string
	System string
	Source string
}

// ApplyResult reports the per-entitlement progress of one transfer.
type ApplyResult struct {
	Transfer       TransferOrder
	Diff           AccessDiff
	PendingRevokes []BaselineEntitlement
	PendingGrants  []BaselineEntitlement
	Revoked        []BaselineEntitlement
	Granted        []BaselineEntitlement
}

// OrgTransferAccessRebaseline owns position baselines and transfer receipts.
type OrgTransferAccessRebaseline struct {
	cfg OrgConfig
}

// NewOrgTransferAccessRebaseline builds an empty access rebaseline ledger.
func NewOrgTransferAccessRebaseline(cfg OrgConfig) *OrgTransferAccessRebaseline {
	return &OrgTransferAccessRebaseline{cfg: cfg}
}

// PublishBaseline appends an immutable baseline version for a position.
func (o *OrgTransferAccessRebaseline) PublishBaseline(positionID, version string, entitlements []BaselineEntitlement) error {
	return errNotImplemented
}

// AssignPosition initialises an employee's active entitlements from the latest
// baseline of a position.
func (o *OrgTransferAccessRebaseline) AssignPosition(employeeID, positionID string) error {
	return errNotImplemented
}

// RegisterTransfer captures the two baseline versions and opens a transfer.
func (o *OrgTransferAccessRebaseline) RegisterTransfer(transferID, employeeID, fromPosition, toPosition string, effectiveAt time.Time) (TransferOrder, error) {
	return TransferOrder{}, errNotImplemented
}

// PreviewDifference computes revoke, grant and keep sets for a transfer.
func (o *OrgTransferAccessRebaseline) PreviewDifference(transferID string) (AccessDiff, error) {
	return AccessDiff{}, errNotImplemented
}

// BindException retains one old-baseline entitlement under an owner.
func (o *OrgTransferAccessRebaseline) BindException(transferID, entitlementID, ownerID string, until time.Time) (ExceptionGrant, error) {
	return ExceptionGrant{}, errNotImplemented
}

// ApplyTransfer starts the per-entitlement revoke and grant sequence.
func (o *OrgTransferAccessRebaseline) ApplyTransfer(transferID string, at time.Time) (ApplyResult, error) {
	return ApplyResult{}, errNotImplemented
}

// RecordReceipt records one system's answer for one old entitlement.
func (o *OrgTransferAccessRebaseline) RecordReceipt(transferID, entitlementID, system string, ok bool, at time.Time) (RevokeReceipt, error) {
	return RevokeReceipt{}, errNotImplemented
}

// RevokeTransfer cancels a transfer before any entitlement is changed.
func (o *OrgTransferAccessRebaseline) RevokeTransfer(transferID string, at time.Time) error {
	return errNotImplemented
}

// TransferOf returns a copy of one transfer order.
func (o *OrgTransferAccessRebaseline) TransferOf(transferID string) (TransferOrder, bool) {
	return TransferOrder{}, false
}

// ExceptionsOf lists the exception grants of a transfer.
func (o *OrgTransferAccessRebaseline) ExceptionsOf(transferID string) []ExceptionGrant {
	return nil
}

// EntitlementsOf lists the active entitlements of an employee in id order.
func (o *OrgTransferAccessRebaseline) EntitlementsOf(employeeID string) []EntitlementGrant {
	return nil
}

// Snapshot serialises the rebaseline ledger for recovery.
func (o *OrgTransferAccessRebaseline) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the rebaseline ledger with a snapshot payload.
func (o *OrgTransferAccessRebaseline) Restore(data []byte) error {
	return errNotImplemented
}
