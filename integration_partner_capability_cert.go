package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrPartnerExists         = errors.New("partner already registered")
	ErrPartnerNotFound       = errors.New("partner not found")
	ErrCapabilityNotFound    = errors.New("capability not found")
	ErrQualificationExpired  = errors.New("qualification expired before opening")
	ErrCertificationRequired = errors.New("sandbox certification required for current version")
	ErrVersionConflict       = errors.New("another valid certification exists")
	ErrInvalidVersion        = errors.New("invalid capability version")
	ErrCertVersionMismatch   = errors.New("certification version does not match capability version")
	ErrInvalidRestrictedMode = errors.New("invalid restricted mode")
)

// Capability access modes.
const (
	ModeFormal   = "formal"
	ModeReadonly = "readonly"
	ModeLimited  = "limited"
)

// Certification states.
const (
	CertStateValid   = "valid"
	CertStateExpired = "expired"
	CertStateFailed  = "failed"
)

// Record kinds.
const (
	RecordDowngraded = "downgraded"
	RecordRestored   = "restored"
)

// Capability is one partner capability opened for production.
type Capability struct {
	PartnerID               string
	CapabilityID            string
	Version                 int
	Mode                    string
	RestrictedMode          string
	RateLimit               int
	QualificationID         string
	QualificationValidUntil time.Time
	CredentialsIssued       bool
	OpenedAt                time.Time
}

// SandboxCertification is one sandbox certification bound to a capability version.
type SandboxCertification struct {
	CertID       string
	PartnerID    string
	CapabilityID string
	Version      int
	Passed       bool
	State        string
	CreatedAt    time.Time
}

// VersionReport compares the capability version with its certification version.
type VersionReport struct {
	PartnerID      string
	CapabilityID   string
	OldVersion     int
	CurrentVersion int
	CertState      string
	Mode           string
}

// CapabilityState is the runtime view of one opened capability.
type CapabilityState struct {
	PartnerID    string
	CapabilityID string
	Version      int
	Mode         string
	RateLimit    int
	CertVersion  int
	CertState    string
}

// Record is one downgrade or restore entry.
type Record struct {
	Kind         string
	PartnerID    string
	CapabilityID string
	Version      int
	Mode         string
	Reason       string
	At           time.Time
}

// Verdict is the production call decision for one capability.
type Verdict struct {
	Mode           string
	LimitPerMinute int
	Allowed        bool
	Reason         string
}

// IntegrationPartnerCapabilityCert manages partner capability certification.
type IntegrationPartnerCapabilityCert struct {
}

// NewIntegrationPartnerCapabilityCert builds an empty partner registry.
func NewIntegrationPartnerCapabilityCert() *IntegrationPartnerCapabilityCert {
	return &IntegrationPartnerCapabilityCert{}
}

// RegisterPartner stores one partner qualification.
func (s *IntegrationPartnerCapabilityCert) RegisterPartner(partnerID, qualificationID string, validUntil time.Time) error {
	return errNotImplemented
}

// OpenCapability opens one capability version for production.
func (s *IntegrationPartnerCapabilityCert) OpenCapability(partnerID, capabilityID string, version int, restrictedMode string, rateLimit int, at time.Time) (Capability, error) {
	return Capability{}, errNotImplemented
}

// RegisterCertification records one sandbox certification result.
func (s *IntegrationPartnerCapabilityCert) RegisterCertification(partnerID, capabilityID, certID string, version int, passed bool) (SandboxCertification, error) {
	return SandboxCertification{}, errNotImplemented
}

// AdvanceVersion moves a capability to a new version and downgrades its access.
func (s *IntegrationPartnerCapabilityCert) AdvanceVersion(partnerID, capabilityID string, newVersion int) (VersionReport, error) {
	return VersionReport{}, errNotImplemented
}

// CapabilityState returns the runtime state of one capability.
func (s *IntegrationPartnerCapabilityCert) CapabilityState(partnerID, capabilityID string) (CapabilityState, error) {
	return CapabilityState{}, errNotImplemented
}

// CompareVersion reports the current version against its valid certification.
func (s *IntegrationPartnerCapabilityCert) CompareVersion(partnerID, capabilityID string) (VersionReport, error) {
	return VersionReport{}, errNotImplemented
}

// RestoreFormal restores full production access after a matching certification.
func (s *IntegrationPartnerCapabilityCert) RestoreFormal(partnerID, capabilityID string) (Capability, error) {
	return Capability{}, errNotImplemented
}

// CallVerdict returns the production call decision at the given time.
func (s *IntegrationPartnerCapabilityCert) CallVerdict(partnerID, capabilityID string, at time.Time) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Records returns downgrade and restore entries in order.
func (s *IntegrationPartnerCapabilityCert) Records(partnerID, capabilityID string) ([]Record, error) {
	return nil, errNotImplemented
}

// ExportSnapshot serialises the partner registry for recovery.
func (s *IntegrationPartnerCapabilityCert) ExportSnapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// RestoreSnapshot replaces the partner registry with a snapshot payload.
func (s *IntegrationPartnerCapabilityCert) RestoreSnapshot(data []byte) error {
	return errNotImplemented
}
