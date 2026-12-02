package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidAgreement   = errors.New("invalid agreement argument")
	ErrInvalidClauseSet   = errors.New("invalid clause set")
	ErrClauseSetStale     = errors.New("clause set version is stale")
	ErrClauseSetNotFound  = errors.New("clause set not found")
	ErrAgreementExists    = errors.New("agreement already exists")
	ErrAgreementNotFound  = errors.New("agreement not found")
	ErrAgreementSigned    = errors.New("agreement is already signed")
	ErrAgreementState     = errors.New("agreement state does not allow the operation")
	ErrAgreementConflict  = errors.New("another effective agreement covers the processor and scope")
	ErrMissingAttachment  = errors.New("required attachment is missing")
	ErrAttachmentExists   = errors.New("attachment already exists")
	ErrAttachmentNotFound = errors.New("attachment not found")
	ErrUnknownClause      = errors.New("attachment references an unknown clause")
	ErrActivityExists     = errors.New("processing activity already exists")
	ErrActivityNotFound   = errors.New("processing activity not found")
	ErrActivityBlocked    = errors.New("processing activity is blocked")
	ErrBadSnapshot        = errors.New("malformed agreement snapshot")
)

// Agreement states.
const (
	AgreementStateDraft     = "draft"
	AgreementStatePending   = "pending_signature"
	AgreementStateEffective = "effective"
	AgreementStateExpired   = "expired"
	AgreementStateRevoked   = "revoked"
)

// Processing activity states.
const (
	ActivityStateAdmitted  = "admitted"
	ActivityStateBlocked   = "blocked"
	ActivityStateCompleted = "completed"
)

// AgreementConfig carries the mandatory attachments per business scope.
type AgreementConfig struct {
	RequiredAttachments map[string][]string
	ClauseSets          map[int][]string
}

// ClauseSet is one immutable version of terms clauses.
type ClauseSet struct {
	Version   int
	ClauseIDs []string
}

// AttachmentRef ties one attachment to a clause in a clause set.
type AttachmentRef struct {
	AttachmentID string
	ClauseID     string
}

// AgreementSpec is the request to draft a processor agreement.
type AgreementSpec struct {
	AgreementID      string
	ProcessorID      string
	BusinessScope    string
	ClauseSetVersion int
	EffectiveUntil   time.Time
	Attachments      []AttachmentRef
}

// ProcessorAgreement is a processor agreement and its frozen signing content.
type ProcessorAgreement struct {
	AgreementID      string
	ProcessorID      string
	BusinessScope    string
	ClauseSetVersion int
	State            string
	Attachments      []AttachmentRef
	FrozenClauseIDs  []string
	EffectiveUntil   time.Time
	CreatedAt        time.Time
	SignedAt         time.Time
	TerminatedAt     time.Time
	RevokeReason     string
}

// ProcessingActivity is one processing activity request against an agreement.
type ProcessingActivity struct {
	ActivityID    string
	ProcessorID   string
	BusinessScope string
	AgreementID   string
	State         string
	BlockReason   string
	CreatedAt     time.Time
	CompletedAt   time.Time
}

// AuditEntry records one agreement lifecycle action.
type AuditEntry struct {
	AgreementID string
	Action      string
	Reason      string
	At          time.Time
}

// PrivacyProcessingAgreementGate governs signing consistency and activity admission.
type PrivacyProcessingAgreementGate struct {
	cfg AgreementConfig
}

// NewPrivacyProcessingAgreementGate builds an empty agreement gate.
func NewPrivacyProcessingAgreementGate(cfg AgreementConfig) *PrivacyProcessingAgreementGate {
	return &PrivacyProcessingAgreementGate{cfg: cfg}
}

// Config returns the configured attachments and clause sets.
func (g *PrivacyProcessingAgreementGate) Config() AgreementConfig {
	return g.cfg
}

// SetNow moves the agreement clock.
func (g *PrivacyProcessingAgreementGate) SetNow(now time.Time) {
}

// RegisterClauseSet publishes a new clause set version and makes it current.
func (g *PrivacyProcessingAgreementGate) RegisterClauseSet(version int, clauseIDs []string) error {
	return errNotImplemented
}

// CurrentClauseSet returns a copy of the current clause set.
func (g *PrivacyProcessingAgreementGate) CurrentClauseSet() (ClauseSet, error) {
	return ClauseSet{}, errNotImplemented
}

// CreateAgreement drafts a processor agreement against the current clause set.
func (g *PrivacyProcessingAgreementGate) CreateAgreement(spec AgreementSpec) (ProcessorAgreement, error) {
	return ProcessorAgreement{}, errNotImplemented
}

// AddAttachment adds one attachment reference to a draft agreement.
func (g *PrivacyProcessingAgreementGate) AddAttachment(agreementID, attachmentID, clauseID string) (ProcessorAgreement, error) {
	return ProcessorAgreement{}, errNotImplemented
}

// RemoveAttachment removes one attachment reference from a draft agreement.
func (g *PrivacyProcessingAgreementGate) RemoveAttachment(agreementID, attachmentID string) (ProcessorAgreement, error) {
	return ProcessorAgreement{}, errNotImplemented
}

// SubmitForSignature moves a draft agreement into the pending signature state.
func (g *PrivacyProcessingAgreementGate) SubmitForSignature(agreementID string) (ProcessorAgreement, error) {
	return ProcessorAgreement{}, errNotImplemented
}

// Sign validates attachments and clauses, then freezes and activates the agreement.
func (g *PrivacyProcessingAgreementGate) Sign(agreementID string) (ProcessorAgreement, error) {
	return ProcessorAgreement{}, errNotImplemented
}

// AdmitActivity admits one processing activity against an effective agreement.
func (g *PrivacyProcessingAgreementGate) AdmitActivity(activityID, processorID, scope string) (ProcessingActivity, error) {
	return ProcessingActivity{}, errNotImplemented
}

// CompleteActivity finishes a previously admitted activity.
func (g *PrivacyProcessingAgreementGate) CompleteActivity(activityID string) (ProcessingActivity, error) {
	return ProcessingActivity{}, errNotImplemented
}

// ExpireAgreements expires effective agreements whose end time has passed.
func (g *PrivacyProcessingAgreementGate) ExpireAgreements(now time.Time) (int, error) {
	return 0, errNotImplemented
}

// Revoke terminates an effective agreement and records the reason.
func (g *PrivacyProcessingAgreementGate) Revoke(agreementID, reason string) (ProcessorAgreement, error) {
	return ProcessorAgreement{}, errNotImplemented
}

// AgreementState returns a copy of one agreement record.
func (g *PrivacyProcessingAgreementGate) AgreementState(agreementID string) (ProcessorAgreement, bool) {
	return ProcessorAgreement{}, false
}

// Activities returns the processing activities for one processor and scope.
func (g *PrivacyProcessingAgreementGate) Activities(processorID, scope string) []ProcessingActivity {
	return nil
}

// AuditLog returns the lifecycle audit entries for one agreement.
func (g *PrivacyProcessingAgreementGate) AuditLog(agreementID string) []AuditEntry {
	return nil
}

// Snapshot serialises the agreement gate for recovery.
func (g *PrivacyProcessingAgreementGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the agreement gate content with a snapshot payload.
func (g *PrivacyProcessingAgreementGate) Restore(data []byte) error {
	return errNotImplemented
}
