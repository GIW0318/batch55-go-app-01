package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidEvent        = errors.New("invalid bounce event")
	ErrInvalidAddress      = errors.New("invalid recipient address")
	ErrInvalidKind         = errors.New("invalid bounce kind")
	ErrInvalidCode         = errors.New("invalid SMTP code")
	ErrRecordLimit         = errors.New("bounce record limit reached")
	ErrSuppressionNotFound = errors.New("suppression not found")
	ErrNotRecoverable      = errors.New("suppression cannot be recovered automatically")
	ErrOperatorRequired    = errors.New("manual release needs an operator")
	ErrBadSnapshot         = errors.New("malformed suppression snapshot")
)

// Bounce kinds.
const (
	BounceHard      = "hard"
	BounceSoft      = "soft"
	BounceComplaint = "complaint"
)

// Suppression scopes.
const (
	ScopeGlobal    = "global"
	ScopeTenant    = "tenant"
	ScopeComplaint = "complaint"
)

// Suppression lifecycle states.
const (
	SuppressionRegistered = "registered"
	SuppressionReleased   = "released"
)

// SuppressionConfig carries the soft-bounce threshold and the hard limits.
type SuppressionConfig struct {
	SoftBounceThreshold int
	MaxRecords          int
}

// BounceEvent is one delivery report received from a sending path.
type BounceEvent struct {
	Address    string
	TenantID   string
	Kind       string
	SMTPCode   int
	Diagnostic string
	At         time.Time
}

// BounceRecord is the ledger entry of one reported bounce.
type BounceRecord struct {
	RecordID   string
	Address    string
	TenantID   string
	Kind       string
	Scope      string
	Count      int
	At         time.Time
	Diagnostic string
}

// Suppression is one active or released suppression entry.
type Suppression struct {
	Address    string
	TenantID   string
	Kind       string
	Scope      string
	State      string
	Reason     string
	Operator   string
	CreatedAt  time.Time
	ReleasedAt time.Time
}

// SendDecision is the pre-send check result for one tenant and address.
type SendDecision struct {
	TenantID string
	Address  string
	Allowed  bool
	Scope    string
	Reason   string
}

// RecoveryResult is the outcome of one automatic recovery verification.
type RecoveryResult struct {
	TenantID  string
	Address   string
	Recovered bool
	Scope     string
	Reason    string
}

// MessagingBounceSuppression classifies bounces and scopes suppressions.
type MessagingBounceSuppression struct {
	cfg SuppressionConfig
	now time.Time
}

// NewMessagingBounceSuppression builds an empty module with the given limits.
func NewMessagingBounceSuppression(cfg SuppressionConfig) *MessagingBounceSuppression {
	return &MessagingBounceSuppression{cfg: cfg}
}

// Config returns the threshold and limits of the module.
func (m *MessagingBounceSuppression) Config() SuppressionConfig {
	return m.cfg
}

// SetNow moves the module clock used for new records.
func (m *MessagingBounceSuppression) SetNow(now time.Time) {
	m.now = now
}

// Classify maps one SMTP code to a bounce kind.
func (m *MessagingBounceSuppression) Classify(code int) (string, error) {
	return "", errNotImplemented
}

// ReportBounce registers one hard, soft or complaint bounce.
func (m *MessagingBounceSuppression) ReportBounce(ev BounceEvent) (BounceRecord, error) {
	return BounceRecord{}, errNotImplemented
}

// RegisterComplaint registers one complaint address for manual release only.
func (m *MessagingBounceSuppression) RegisterComplaint(address, tenantID, reason string) (Suppression, error) {
	return Suppression{}, errNotImplemented
}

// SoftBounceCount returns the soft bounce count of one tenant and address.
func (m *MessagingBounceSuppression) SoftBounceCount(tenantID, address string) int {
	return 0
}

// CheckSend decides whether one tenant may send to one address.
func (m *MessagingBounceSuppression) CheckSend(tenantID, address string) (SendDecision, error) {
	return SendDecision{}, errNotImplemented
}

// SuppressionFor returns the active suppression that applies to one tenant.
func (m *MessagingBounceSuppression) SuppressionFor(tenantID, address string) (Suppression, bool) {
	return Suppression{}, false
}

// VerifyRecovery runs the automatic recovery check for one suppression.
func (m *MessagingBounceSuppression) VerifyRecovery(tenantID, address string) (RecoveryResult, error) {
	return RecoveryResult{}, errNotImplemented
}

// ManualRelease releases one suppression on behalf of an operator.
func (m *MessagingBounceSuppression) ManualRelease(address, operator string) (Suppression, error) {
	return Suppression{}, errNotImplemented
}

// SuppressionRecords returns every suppression in creation order.
func (m *MessagingBounceSuppression) SuppressionRecords() []Suppression {
	return nil
}

// BounceRecords returns every reported bounce in arrival order.
func (m *MessagingBounceSuppression) BounceRecords() []BounceRecord {
	return nil
}

// Snapshot serialises bounces, suppressions and per-tenant soft counts.
func (m *MessagingBounceSuppression) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (m *MessagingBounceSuppression) Restore(data []byte) error {
	return errNotImplemented
}
