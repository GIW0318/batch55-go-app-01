package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

var (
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
	cfg         AuthorityConfig
	now         time.Time
	subjects    map[string]Subject
	authorities map[string]AgentAuthority
	requests    map[string]AgentRequest
}

// NewPrivacyAgentAuthority builds an empty module with the given limits.
func NewPrivacyAgentAuthority(cfg AuthorityConfig) *PrivacyAgentAuthority {
	return &PrivacyAgentAuthority{
		cfg:         cfg,
		now:         time.Now(),
		subjects:    make(map[string]Subject),
		authorities: make(map[string]AgentAuthority),
		requests:    make(map[string]AgentRequest),
	}
}

// Config returns the limits and unified reply of the module.
func (m *PrivacyAgentAuthority) Config() AuthorityConfig {
	return m.cfg
}

// SetNow moves the module clock used for authority validity checks.
func (m *PrivacyAgentAuthority) SetNow(now time.Time) {
	m.now = now
}

func validAction(action string) bool {
	switch action {
	case ActionAccess, ActionDelete, ActionRectify, ActionPortability:
		return true
	}
	return false
}

func scopeCovers(scopes []string, action string) bool {
	for _, scope := range scopes {
		if scope == action {
			return true
		}
	}
	return false
}

func isFinalState(state string) bool {
	return state == RequestCompleted || state == RequestTerminated
}

// RegisterSubject registers one data subject.
func (m *PrivacyAgentAuthority) RegisterSubject(subjectID string) (Subject, error) {
	if strings.TrimSpace(subjectID) == "" {
		return Subject{}, ErrInvalidSubject
	}
	if _, exists := m.subjects[subjectID]; exists {
		return Subject{}, ErrSubjectExists
	}
	subject := Subject{SubjectID: subjectID}
	m.subjects[subjectID] = subject
	return subject, nil
}

// SubmitRequest registers one request without verifying its authority.
func (m *PrivacyAgentAuthority) SubmitRequest(req AgentRequest) (AgentRequest, error) {
	if strings.TrimSpace(req.RequestID) == "" ||
		strings.TrimSpace(req.SubjectID) == "" ||
		strings.TrimSpace(req.RequesterID) == "" ||
		strings.TrimSpace(req.AuthorityID) == "" {
		return AgentRequest{}, ErrInvalidRequest
	}
	if !validAction(req.Action) {
		return AgentRequest{}, ErrInvalidAction
	}
	if _, exists := m.requests[req.RequestID]; exists {
		return AgentRequest{}, ErrRequestExists
	}
	if m.cfg.MaxOpenRequests > 0 && m.openRequestCount() >= m.cfg.MaxOpenRequests {
		return AgentRequest{}, ErrLimitReached
	}
	req.State = RequestAccepted
	req.Version = 1
	req.Reply = ""
	req.HoldReason = ""
	req.CreatedAt = m.now
	m.requests[req.RequestID] = req
	return req, nil
}

func (m *PrivacyAgentAuthority) openRequestCount() int {
	count := 0
	for _, req := range m.requests {
		if !isFinalState(req.State) {
			count++
		}
	}
	return count
}

// RegisterAuthority registers one agent authority credential.
func (m *PrivacyAgentAuthority) RegisterAuthority(auth AgentAuthority) (AgentAuthority, error) {
	if strings.TrimSpace(auth.AuthorityID) == "" ||
		strings.TrimSpace(auth.SubjectID) == "" ||
		strings.TrimSpace(auth.AgentID) == "" ||
		len(auth.Scopes) == 0 ||
		auth.ValidFrom.IsZero() || auth.ValidUntil.IsZero() ||
		!auth.ValidFrom.Before(auth.ValidUntil) {
		return AgentAuthority{}, ErrInvalidAuthority
	}
	for _, scope := range auth.Scopes {
		if !validAction(scope) {
			return AgentAuthority{}, ErrInvalidScope
		}
	}
	if _, exists := m.subjects[auth.SubjectID]; !exists {
		return AgentAuthority{}, ErrSubjectNotFound
	}
	if _, exists := m.authorities[auth.AuthorityID]; exists {
		return AgentAuthority{}, ErrAuthorityExists
	}
	if m.cfg.MaxAuthorities > 0 && len(m.authorities) >= m.cfg.MaxAuthorities {
		return AgentAuthority{}, ErrLimitReached
	}
	auth.State = AuthoritySubmitted
	auth.Revoked = false
	auth.RevokeReason = ""
	auth.Scopes = append([]string(nil), auth.Scopes...)
	m.authorities[auth.AuthorityID] = auth
	return auth, nil
}

// VerifyAuthority checks the request authority and moves the request.
func (m *PrivacyAgentAuthority) VerifyAuthority(requestID string) (Verification, error) {
	req, exists := m.requests[requestID]
	if !exists {
		return Verification{}, ErrRequestNotFound
	}
	if isFinalState(req.State) {
		return Verification{}, ErrStateConflict
	}
	verification := Verification{RequestID: requestID, CheckedAt: m.now}
	auth, found := m.authorities[req.AuthorityID]
	reason := ""
	switch {
	case !found:
		reason = "authority credential not found"
	case auth.Revoked:
		reason = "authority credential revoked"
		verification.AuthorityState = AuthorityRevoked
	case m.now.Before(auth.ValidFrom) || m.now.After(auth.ValidUntil):
		reason = "authority credential outside validity window"
		if m.now.After(auth.ValidUntil) {
			auth.State = AuthorityExpired
			m.authorities[auth.AuthorityID] = auth
		}
		verification.AuthorityState = auth.State
	case auth.SubjectID != req.SubjectID:
		reason = "authority subject does not match request subject"
		verification.AuthorityState = auth.State
	case !scopeCovers(auth.Scopes, req.Action):
		reason = "authority scope does not cover request action"
		verification.AuthorityState = auth.State
	}
	if reason != "" {
		verification.Passed = false
		verification.UniformReply = m.cfg.UniformReply
		verification.Reason = reason
		req.State = RequestHeld
		req.Reply = m.cfg.UniformReply
		req.Version++
		m.requests[requestID] = req
		return verification, nil
	}
	auth.State = AuthorityValid
	m.authorities[auth.AuthorityID] = auth
	verification.Passed = true
	verification.UniformReply = ""
	verification.AuthorityState = AuthorityValid
	req.State = RequestProcessing
	req.Reply = ""
	req.HoldReason = ""
	req.Version++
	m.requests[requestID] = req
	return verification, nil
}

// HoldRequest parks one request without processing it.
func (m *PrivacyAgentAuthority) HoldRequest(requestID, reason string) (AgentRequest, error) {
	req, exists := m.requests[requestID]
	if !exists {
		return AgentRequest{}, ErrRequestNotFound
	}
	if isFinalState(req.State) {
		return AgentRequest{}, ErrStateConflict
	}
	req.State = RequestHeld
	req.HoldReason = reason
	req.Version++
	m.requests[requestID] = req
	return req, nil
}

// ResumeRequest re-verifies and resumes one held request.
func (m *PrivacyAgentAuthority) ResumeRequest(requestID string) (AgentRequest, error) {
	req, exists := m.requests[requestID]
	if !exists {
		return AgentRequest{}, ErrRequestNotFound
	}
	if isFinalState(req.State) {
		return AgentRequest{}, ErrStateConflict
	}
	if _, err := m.VerifyAuthority(requestID); err != nil {
		return AgentRequest{}, err
	}
	return m.requests[requestID], nil
}

// CompleteRequest finishes one processing request at an expected version.
func (m *PrivacyAgentAuthority) CompleteRequest(requestID string, expectedVersion int) (AgentRequest, error) {
	req, exists := m.requests[requestID]
	if !exists {
		return AgentRequest{}, ErrRequestNotFound
	}
	if isFinalState(req.State) {
		return AgentRequest{}, ErrStateConflict
	}
	if expectedVersion != req.Version {
		return AgentRequest{}, ErrVersionStale
	}
	req.State = RequestCompleted
	req.Version++
	m.requests[requestID] = req
	return req, nil
}

// RevokeAuthority revokes one credential and terminates unfinished requests.
func (m *PrivacyAgentAuthority) RevokeAuthority(authorityID, reason string) (RevocationReport, error) {
	auth, exists := m.authorities[authorityID]
	if !exists {
		return RevocationReport{}, ErrAuthorityNotFound
	}
	report := RevocationReport{AuthorityID: authorityID, Terminated: []string{}}
	if !auth.Revoked {
		auth.Revoked = true
		auth.State = AuthorityRevoked
		auth.RevokeReason = reason
		m.authorities[authorityID] = auth
		for id, req := range m.requests {
			if req.AuthorityID != authorityID || isFinalState(req.State) {
				continue
			}
			req.State = RequestTerminated
			req.Version++
			m.requests[id] = req
			report.Terminated = append(report.Terminated, id)
		}
		sort.Strings(report.Terminated)
	}
	report.Count = len(report.Terminated)
	return report, nil
}

// TerminateRequest terminates one unfinished request.
func (m *PrivacyAgentAuthority) TerminateRequest(requestID, reason string) (AgentRequest, error) {
	req, exists := m.requests[requestID]
	if !exists {
		return AgentRequest{}, ErrRequestNotFound
	}
	if req.State == RequestTerminated {
		return req, nil
	}
	if req.State == RequestCompleted {
		return AgentRequest{}, ErrStateConflict
	}
	req.State = RequestTerminated
	req.HoldReason = reason
	req.Version++
	m.requests[requestID] = req
	return req, nil
}

// RequestState returns one request record.
func (m *PrivacyAgentAuthority) RequestState(requestID string) (AgentRequest, bool) {
	req, exists := m.requests[requestID]
	return req, exists
}

// Requests returns every request in identifier order.
func (m *PrivacyAgentAuthority) Requests() []AgentRequest {
	requests := make([]AgentRequest, 0, len(m.requests))
	for _, req := range m.requests {
		requests = append(requests, req)
	}
	sort.Slice(requests, func(i, j int) bool { return requests[i].RequestID < requests[j].RequestID })
	return requests
}

// AuthorityState returns one authority record.
func (m *PrivacyAgentAuthority) AuthorityState(authorityID string) (AgentAuthority, bool) {
	auth, exists := m.authorities[authorityID]
	if !exists {
		return AgentAuthority{}, false
	}
	auth.Scopes = append([]string(nil), auth.Scopes...)
	return auth, true
}

// AuthorityLedger returns every authority in identifier order.
func (m *PrivacyAgentAuthority) AuthorityLedger() []AgentAuthority {
	authorities := make([]AgentAuthority, 0, len(m.authorities))
	for _, auth := range m.authorities {
		auth.Scopes = append([]string(nil), auth.Scopes...)
		authorities = append(authorities, auth)
	}
	sort.Slice(authorities, func(i, j int) bool { return authorities[i].AuthorityID < authorities[j].AuthorityID })
	return authorities
}

type snapshotPayload struct {
	Subjects    []Subject        `json:"subjects"`
	Authorities []AgentAuthority `json:"authorities"`
	Requests    []AgentRequest   `json:"requests"`
	Now         time.Time        `json:"now"`
}

// Snapshot serialises subjects, authorities, requests and the clock.
func (m *PrivacyAgentAuthority) Snapshot() ([]byte, error) {
	payload := snapshotPayload{
		Subjects:    make([]Subject, 0, len(m.subjects)),
		Authorities: m.AuthorityLedger(),
		Requests:    m.Requests(),
		Now:         m.now,
	}
	for _, subject := range m.subjects {
		payload.Subjects = append(payload.Subjects, subject)
	}
	sort.Slice(payload.Subjects, func(i, j int) bool { return payload.Subjects[i].SubjectID < payload.Subjects[j].SubjectID })
	return json.Marshal(payload)
}

// Restore replaces the module content with a snapshot payload.
func (m *PrivacyAgentAuthority) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	subjects := make(map[string]Subject, len(payload.Subjects))
	for _, subject := range payload.Subjects {
		if strings.TrimSpace(subject.SubjectID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := subjects[subject.SubjectID]; exists {
			return ErrBadSnapshot
		}
		subjects[subject.SubjectID] = subject
	}
	authorities := make(map[string]AgentAuthority, len(payload.Authorities))
	for _, auth := range payload.Authorities {
		if strings.TrimSpace(auth.AuthorityID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := authorities[auth.AuthorityID]; exists {
			return ErrBadSnapshot
		}
		auth.Scopes = append([]string(nil), auth.Scopes...)
		authorities[auth.AuthorityID] = auth
	}
	requests := make(map[string]AgentRequest, len(payload.Requests))
	for _, req := range payload.Requests {
		if strings.TrimSpace(req.RequestID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := requests[req.RequestID]; exists {
			return ErrBadSnapshot
		}
		requests[req.RequestID] = req
	}
	m.subjects = subjects
	m.authorities = authorities
	m.requests = requests
	m.now = payload.Now
	return nil
}
