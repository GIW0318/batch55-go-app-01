package task

import (
	"errors"
	"time"
)

var (
	errNotImplemented = errors.New("not implemented")

	ErrInvalidRequest    = errors.New("invalid request")
	ErrRequestExists     = errors.New("request already exists")
	ErrRequestNotFound   = errors.New("request not found")
	ErrInvalidSubject    = errors.New("invalid subject")
	ErrSubjectExists     = errors.New("subject already registered")
	ErrSubjectNotFound   = errors.New("subject not found")
	ErrInvalidAuthority  = errors.New("invalid authority")
	ErrAuthorityExists   = errors.New("authority already registered")
	ErrAuthorityNotFound = errors.New("authority not found")
	ErrInvalidScope      = errors.New("invalid authority scope")
	ErrInvalidAction     = errors.New("invalid request action")
	ErrLimitReached      = errors.New("open request or authority limit reached")
	ErrStateConflict     = errors.New("request state conflict")
	ErrVersionStale      = errors.New("request version is stale")
	ErrBadSnapshot       = errors.New("malformed privacy snapshot")
)

// Request actions a data subject may ask for.
const (
	ActionAccess      = "access"
	ActionDelete      = "delete"
	ActionRectify     = "rectify"
	ActionPortability = "portability"
)

// Request lifecycle states.
const (
	RequestAccepted   = "accepted"
	RequestVerifying  = "verifying"
	RequestProcessing = "processing"
	RequestCompleted  = "completed"
	RequestTerminated = "terminated"
	RequestHeld       = "held"
)

// Authority lifecycle states.
const (
	AuthoritySubmitted = "submitted"
	AuthorityValid     = "valid"
	AuthorityExpired   = "expired"
	AuthorityRevoked   = "revoked"
)

// AuthorityConfig carries the unified reply and the hard limits.
type AuthorityConfig struct {
	MaxOpenRequests int
	MaxAuthorities  int
	UniformReply    string
}

// Subject is one registered data subject.
type Subject struct {
	SubjectID string
}

// AgentRequest is one data subject request submitted by a requester.
type AgentRequest struct {
	RequestID   string
	SubjectID   string
	RequesterID string
	Action      string
	AuthorityID string
	State       string
	Version     int
	Reply       string
	HoldReason  string
	CreatedAt   time.Time
}

// AgentAuthority is one agent credential with scope and validity.
type AgentAuthority struct {
	AuthorityID  string
	SubjectID    string
	AgentID      string
	Scopes       []string
	ValidFrom    time.Time
	ValidUntil   time.Time
	State        string
	Revoked      bool
	RevokeReason string
}

// Verification is the result of one authority check.
type Verification struct {
	RequestID      string
	Passed         bool
	UniformReply   string
	Reason         string
	AuthorityState string
	CheckedAt      time.Time
}

// RevocationReport lists the requests terminated by one authority revocation.
type RevocationReport struct {
	AuthorityID string
	Terminated  []string
	Count       int
}

// PrivacyAgentAuthority separates requesters from data subjects.
type PrivacyAgentAuthority struct {
	cfg AuthorityConfig
	now time.Time
}

// NewPrivacyAgentAuthority builds an empty module with the given limits.
func NewPrivacyAgentAuthority(cfg AuthorityConfig) *PrivacyAgentAuthority {
	return &PrivacyAgentAuthority{cfg: cfg}
}

// Config returns the limits and unified reply of the module.
func (m *PrivacyAgentAuthority) Config() AuthorityConfig {
	return m.cfg
}

// SetNow moves the module clock used for authority validity checks.
func (m *PrivacyAgentAuthority) SetNow(now time.Time) {
	m.now = now
}

// RegisterSubject registers one data subject.
func (m *PrivacyAgentAuthority) RegisterSubject(subjectID string) (Subject, error) {
	return Subject{}, errNotImplemented
}

// SubmitRequest registers one request without verifying its authority.
func (m *PrivacyAgentAuthority) SubmitRequest(req AgentRequest) (AgentRequest, error) {
	return AgentRequest{}, errNotImplemented
}

// RegisterAuthority registers one agent authority credential.
func (m *PrivacyAgentAuthority) RegisterAuthority(auth AgentAuthority) (AgentAuthority, error) {
	return AgentAuthority{}, errNotImplemented
}

// VerifyAuthority checks the request authority and moves the request.
func (m *PrivacyAgentAuthority) VerifyAuthority(requestID string) (Verification, error) {
	return Verification{}, errNotImplemented
}

// HoldRequest parks one request without processing it.
func (m *PrivacyAgentAuthority) HoldRequest(requestID, reason string) (AgentRequest, error) {
	return AgentRequest{}, errNotImplemented
}

// ResumeRequest re-verifies and resumes one held request.
func (m *PrivacyAgentAuthority) ResumeRequest(requestID string) (AgentRequest, error) {
	return AgentRequest{}, errNotImplemented
}

// CompleteRequest finishes one processing request at an expected version.
func (m *PrivacyAgentAuthority) CompleteRequest(requestID string, expectedVersion int) (AgentRequest, error) {
	return AgentRequest{}, errNotImplemented
}

// RevokeAuthority revokes one credential and terminates unfinished requests.
func (m *PrivacyAgentAuthority) RevokeAuthority(authorityID, reason string) (RevocationReport, error) {
	return RevocationReport{}, errNotImplemented
}

// TerminateRequest terminates one unfinished request.
func (m *PrivacyAgentAuthority) TerminateRequest(requestID, reason string) (AgentRequest, error) {
	return AgentRequest{}, errNotImplemented
}

// RequestState returns one request record.
func (m *PrivacyAgentAuthority) RequestState(requestID string) (AgentRequest, bool) {
	return AgentRequest{}, false
}

// Requests returns every request in identifier order.
func (m *PrivacyAgentAuthority) Requests() []AgentRequest {
	return nil
}

// AuthorityState returns one authority record.
func (m *PrivacyAgentAuthority) AuthorityState(authorityID string) (AgentAuthority, bool) {
	return AgentAuthority{}, false
}

// AuthorityLedger returns every authority in identifier order.
func (m *PrivacyAgentAuthority) AuthorityLedger() []AgentAuthority {
	return nil
}

// Snapshot serialises subjects, authorities, requests and the clock.
func (m *PrivacyAgentAuthority) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the module content with a snapshot payload.
func (m *PrivacyAgentAuthority) Restore(data []byte) error {
	return errNotImplemented
}
