package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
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

	errInvalidArgument = errors.New("invalid argument")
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

type partner struct {
	PartnerID       string
	QualificationID string
	ValidUntil      time.Time
}

// IntegrationPartnerCapabilityCert manages partner capability certification.
type IntegrationPartnerCapabilityCert struct {
	mu             sync.Mutex
	partners       map[string]partner
	capabilities   map[string]Capability
	certifications map[string]SandboxCertification
	records        map[string][]Record
}

// NewIntegrationPartnerCapabilityCert builds an empty partner registry.
func NewIntegrationPartnerCapabilityCert() *IntegrationPartnerCapabilityCert {
	return &IntegrationPartnerCapabilityCert{
		partners:       make(map[string]partner),
		capabilities:   make(map[string]Capability),
		certifications: make(map[string]SandboxCertification),
		records:        make(map[string][]Record),
	}
}

func capabilityKey(partnerID, capabilityID string) string {
	return partnerID + "/" + capabilityID
}

// RegisterPartner stores one partner qualification.
func (s *IntegrationPartnerCapabilityCert) RegisterPartner(partnerID, qualificationID string, validUntil time.Time) error {
	if partnerID == "" || qualificationID == "" {
		return errInvalidArgument
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.partners[partnerID]; ok {
		return ErrPartnerExists
	}
	s.partners[partnerID] = partner{
		PartnerID:       partnerID,
		QualificationID: qualificationID,
		ValidUntil:      validUntil,
	}
	return nil
}

// OpenCapability opens one capability version for production.
func (s *IntegrationPartnerCapabilityCert) OpenCapability(partnerID, capabilityID string, version int, restrictedMode string, rateLimit int, at time.Time) (Capability, error) {
	if partnerID == "" || capabilityID == "" {
		return Capability{}, errInvalidArgument
	}
	if version < 1 {
		return Capability{}, ErrInvalidVersion
	}
	if restrictedMode != ModeReadonly && restrictedMode != ModeLimited {
		return Capability{}, ErrInvalidRestrictedMode
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.partners[partnerID]
	if !ok {
		return Capability{}, ErrPartnerNotFound
	}
	if !p.ValidUntil.After(at) {
		return Capability{}, ErrQualificationExpired
	}
	key := capabilityKey(partnerID, capabilityID)
	if _, ok := s.capabilities[key]; ok {
		return Capability{}, ErrVersionConflict
	}
	cert, ok := s.certifications[key]
	if !ok || cert.State != CertStateValid || !cert.Passed || cert.Version != version {
		return Capability{}, ErrCertificationRequired
	}
	capability := Capability{
		PartnerID:               partnerID,
		CapabilityID:            capabilityID,
		Version:                 version,
		Mode:                    ModeFormal,
		RestrictedMode:          restrictedMode,
		RateLimit:               rateLimit,
		QualificationID:         p.QualificationID,
		QualificationValidUntil: p.ValidUntil,
		CredentialsIssued:       true,
		OpenedAt:                at,
	}
	s.capabilities[key] = capability
	return capability, nil
}

// RegisterCertification records one sandbox certification result.
func (s *IntegrationPartnerCapabilityCert) RegisterCertification(partnerID, capabilityID, certID string, version int, passed bool) (SandboxCertification, error) {
	if partnerID == "" || capabilityID == "" || certID == "" {
		return SandboxCertification{}, errInvalidArgument
	}
	if version < 1 {
		return SandboxCertification{}, ErrInvalidVersion
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.partners[partnerID]; !ok {
		return SandboxCertification{}, ErrPartnerNotFound
	}
	key := capabilityKey(partnerID, capabilityID)
	if existing, ok := s.certifications[key]; ok && existing.State == CertStateValid {
		return SandboxCertification{}, ErrVersionConflict
	}
	state := CertStateFailed
	if passed {
		state = CertStateValid
	}
	cert := SandboxCertification{
		CertID:       certID,
		PartnerID:    partnerID,
		CapabilityID: capabilityID,
		Version:      version,
		Passed:       passed,
		State:        state,
		CreatedAt:    time.Now(),
	}
	s.certifications[key] = cert
	return cert, nil
}

// AdvanceVersion moves a capability to a new version and downgrades its access.
func (s *IntegrationPartnerCapabilityCert) AdvanceVersion(partnerID, capabilityID string, newVersion int) (VersionReport, error) {
	if newVersion < 1 {
		return VersionReport{}, ErrInvalidVersion
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := capabilityKey(partnerID, capabilityID)
	capability, ok := s.capabilities[key]
	if !ok {
		return VersionReport{}, ErrCapabilityNotFound
	}
	if newVersion == capability.Version {
		return VersionReport{}, ErrInvalidVersion
	}
	oldVersion := capability.Version
	certState := ""
	if cert, ok := s.certifications[key]; ok {
		if cert.State == CertStateValid {
			cert.State = CertStateExpired
			s.certifications[key] = cert
		}
		certState = cert.State
	}
	capability.Version = newVersion
	capability.Mode = capability.RestrictedMode
	s.capabilities[key] = capability
	s.records[key] = append(s.records[key], Record{
		Kind:         RecordDowngraded,
		PartnerID:    partnerID,
		CapabilityID: capabilityID,
		Version:      newVersion,
		Mode:         capability.Mode,
		Reason:       fmt.Sprintf("version advanced from %d to %d; previous certification expired", oldVersion, newVersion),
		At:           time.Now(),
	})
	return VersionReport{
		PartnerID:      partnerID,
		CapabilityID:   capabilityID,
		OldVersion:     oldVersion,
		CurrentVersion: newVersion,
		CertState:      certState,
		Mode:           capability.Mode,
	}, nil
}

// CapabilityState returns the runtime state of one capability.
func (s *IntegrationPartnerCapabilityCert) CapabilityState(partnerID, capabilityID string) (CapabilityState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := capabilityKey(partnerID, capabilityID)
	capability, ok := s.capabilities[key]
	if !ok {
		return CapabilityState{}, ErrCapabilityNotFound
	}
	state := CapabilityState{
		PartnerID:    partnerID,
		CapabilityID: capabilityID,
		Version:      capability.Version,
		Mode:         capability.Mode,
		RateLimit:    capability.RateLimit,
	}
	if cert, ok := s.certifications[key]; ok {
		state.CertVersion = cert.Version
		state.CertState = cert.State
	}
	return state, nil
}

// CompareVersion reports the current version against its valid certification.
func (s *IntegrationPartnerCapabilityCert) CompareVersion(partnerID, capabilityID string) (VersionReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := capabilityKey(partnerID, capabilityID)
	capability, ok := s.capabilities[key]
	if !ok {
		return VersionReport{}, ErrCapabilityNotFound
	}
	report := VersionReport{
		PartnerID:      partnerID,
		CapabilityID:   capabilityID,
		CurrentVersion: capability.Version,
		Mode:           capability.Mode,
	}
	if cert, ok := s.certifications[key]; ok {
		report.OldVersion = cert.Version
		report.CertState = cert.State
	}
	return report, nil
}

// RestoreFormal restores full production access after a matching certification.
func (s *IntegrationPartnerCapabilityCert) RestoreFormal(partnerID, capabilityID string) (Capability, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := capabilityKey(partnerID, capabilityID)
	capability, ok := s.capabilities[key]
	if !ok {
		return Capability{}, ErrCapabilityNotFound
	}
	cert, ok := s.certifications[key]
	if !ok || cert.State != CertStateValid || !cert.Passed || cert.Version != capability.Version {
		return Capability{}, ErrCertVersionMismatch
	}
	capability.Mode = ModeFormal
	s.capabilities[key] = capability
	s.records[key] = append(s.records[key], Record{
		Kind:         RecordRestored,
		PartnerID:    partnerID,
		CapabilityID: capabilityID,
		Version:      capability.Version,
		Mode:         ModeFormal,
		Reason:       fmt.Sprintf("certification %s passed for current version %d", cert.CertID, cert.Version),
		At:           time.Now(),
	})
	return capability, nil
}

// CallVerdict returns the production call decision at the given time.
func (s *IntegrationPartnerCapabilityCert) CallVerdict(partnerID, capabilityID string, at time.Time) (Verdict, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	capability, ok := s.capabilities[capabilityKey(partnerID, capabilityID)]
	if !ok {
		return Verdict{}, ErrCapabilityNotFound
	}
	switch capability.Mode {
	case ModeFormal:
		return Verdict{Mode: ModeFormal, Allowed: true, Reason: "formal access"}, nil
	case ModeReadonly:
		return Verdict{Mode: ModeReadonly, Allowed: true, Reason: "restricted to read-only calls"}, nil
	case ModeLimited:
		return Verdict{Mode: ModeLimited, LimitPerMinute: capability.RateLimit, Allowed: true, Reason: "restricted to rate-limited calls"}, nil
	default:
		return Verdict{}, ErrInvalidRestrictedMode
	}
}

// Records returns downgrade and restore entries in order.
func (s *IntegrationPartnerCapabilityCert) Records(partnerID, capabilityID string) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := capabilityKey(partnerID, capabilityID)
	if _, ok := s.capabilities[key]; !ok {
		return nil, ErrCapabilityNotFound
	}
	records := s.records[key]
	out := make([]Record, len(records))
	copy(out, records)
	return out, nil
}

type snapshot struct {
	Partners       map[string]partner              `json:"partners"`
	Capabilities   map[string]Capability           `json:"capabilities"`
	Certifications map[string]SandboxCertification `json:"certifications"`
	Records        map[string][]Record             `json:"records"`
}

// ExportSnapshot serialises the partner registry for recovery.
func (s *IntegrationPartnerCapabilityCert) ExportSnapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return json.Marshal(snapshot{
		Partners:       s.partners,
		Capabilities:   s.capabilities,
		Certifications: s.certifications,
		Records:        s.records,
	})
}

// RestoreSnapshot replaces the partner registry with a snapshot payload.
func (s *IntegrationPartnerCapabilityCert) RestoreSnapshot(data []byte) error {
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.partners = snap.Partners
	s.capabilities = snap.Capabilities
	s.certifications = snap.Certifications
	s.records = snap.Records
	if s.partners == nil {
		s.partners = make(map[string]partner)
	}
	if s.capabilities == nil {
		s.capabilities = make(map[string]Capability)
	}
	if s.certifications == nil {
		s.certifications = make(map[string]SandboxCertification)
	}
	if s.records == nil {
		s.records = make(map[string][]Record)
	}
	return nil
}
