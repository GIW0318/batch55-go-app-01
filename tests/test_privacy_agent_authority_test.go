package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-privacy-09"
)

var privacyTestNow = time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC)

const privacyUniformReply = "请求无法处理"

func newPrivacyModule(maxOpen, maxAuthorities int) *impl.PrivacyAgentAuthority {
	m := impl.NewPrivacyAgentAuthority(impl.AuthorityConfig{
		MaxOpenRequests: maxOpen,
		MaxAuthorities:  maxAuthorities,
		UniformReply:    privacyUniformReply,
	})
	m.SetNow(privacyTestNow)
	return m
}

func mustRegisterSubject(t *testing.T, m *impl.PrivacyAgentAuthority, subjectID string) impl.Subject {
	t.Helper()
	subject, err := m.RegisterSubject(subjectID)
	if err != nil {
		t.Fatalf("RegisterSubject(%q) failed: %v", subjectID, err)
	}
	return subject
}

func validAuthority(authorityID, subjectID string, scopes []string) impl.AgentAuthority {
	return impl.AgentAuthority{
		AuthorityID: authorityID,
		SubjectID:   subjectID,
		AgentID:     "agent-9",
		Scopes:      scopes,
		ValidFrom:   privacyTestNow,
		ValidUntil:  privacyTestNow.Add(24 * time.Hour),
	}
}

func mustRegisterAuthority(t *testing.T, m *impl.PrivacyAgentAuthority, auth impl.AgentAuthority) impl.AgentAuthority {
	t.Helper()
	registered, err := m.RegisterAuthority(auth)
	if err != nil {
		t.Fatalf("RegisterAuthority(%q) failed: %v", auth.AuthorityID, err)
	}
	return registered
}

func requestFor(requestID, subjectID, requesterID, action, authorityID string) impl.AgentRequest {
	return impl.AgentRequest{
		RequestID:   requestID,
		SubjectID:   subjectID,
		RequesterID: requesterID,
		Action:      action,
		AuthorityID: authorityID,
	}
}

func mustSubmitRequest(t *testing.T, m *impl.PrivacyAgentAuthority, req impl.AgentRequest) impl.AgentRequest {
	t.Helper()
	submitted, err := m.SubmitRequest(req)
	if err != nil {
		t.Fatalf("SubmitRequest(%q) failed: %v", req.RequestID, err)
	}
	return submitted
}

func mustVerify(t *testing.T, m *impl.PrivacyAgentAuthority, requestID string) impl.Verification {
	t.Helper()
	verification, err := m.VerifyAuthority(requestID)
	if err != nil {
		t.Fatalf("VerifyAuthority(%q) failed: %v", requestID, err)
	}
	return verification
}

func requestState(t *testing.T, m *impl.PrivacyAgentAuthority, requestID string) impl.AgentRequest {
	t.Helper()
	state, ok := m.RequestState(requestID)
	if !ok {
		t.Fatalf("RequestState(%q) not found", requestID)
	}
	return state
}

func TestRegisterAuthorityValidation(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")

	auth := mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	if auth.State != impl.AuthoritySubmitted || auth.Revoked {
		t.Fatalf("registered authority = %+v, want submitted and not revoked", auth)
	}
	if _, err := m.RegisterAuthority(validAuthority("auth-1", "subject-1", []string{impl.ActionAccess})); !errors.Is(err, impl.ErrAuthorityExists) {
		t.Fatalf("duplicate authority error = %v, want ErrAuthorityExists", err)
	}
	if _, err := m.RegisterSubject("  "); !errors.Is(err, impl.ErrInvalidSubject) {
		t.Fatalf("blank subject error = %v, want ErrInvalidSubject", err)
	}
	if _, err := m.RegisterSubject("subject-1"); !errors.Is(err, impl.ErrSubjectExists) {
		t.Fatalf("duplicate subject error = %v, want ErrSubjectExists", err)
	}
	bad := validAuthority("auth-x", "subject-1", []string{impl.ActionAccess})
	bad.AuthorityID = "  "
	if _, err := m.RegisterAuthority(bad); !errors.Is(err, impl.ErrInvalidAuthority) {
		t.Fatalf("blank authority error = %v, want ErrInvalidAuthority", err)
	}
	if _, err := m.RegisterAuthority(validAuthority("auth-x", "subject-1", nil)); !errors.Is(err, impl.ErrInvalidAuthority) {
		t.Fatalf("empty scopes error = %v, want ErrInvalidAuthority", err)
	}
	if _, err := m.RegisterAuthority(validAuthority("auth-x", "subject-1", []string{"admin"})); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("unknown scope error = %v, want ErrInvalidScope", err)
	}
	if _, err := m.RegisterAuthority(validAuthority("auth-x", "subject-9", []string{impl.ActionAccess})); !errors.Is(err, impl.ErrSubjectNotFound) {
		t.Fatalf("unknown subject authority error = %v, want ErrSubjectNotFound", err)
	}
	state, ok := m.AuthorityState("auth-1")
	if !ok || len(state.Scopes) != 1 || state.Scopes[0] != impl.ActionAccess {
		t.Fatalf("AuthorityState = %+v ok=%v, want auth-1 with access scope", state, ok)
	}
}

func TestSubmitRequestValidation(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))

	submitted := mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	if submitted.State != impl.RequestAccepted || submitted.Version != 1 {
		t.Fatalf("submitted request = %+v, want accepted version 1", submitted)
	}
	if _, err := m.SubmitRequest(requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1")); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate request error = %v, want ErrRequestExists", err)
	}
	bad := []impl.AgentRequest{
		requestFor("  ", "subject-1", "requester-1", impl.ActionAccess, "auth-1"),
		requestFor("req-x", "  ", "requester-1", impl.ActionAccess, "auth-1"),
		requestFor("req-x", "subject-1", "  ", impl.ActionAccess, "auth-1"),
		requestFor("req-x", "subject-1", "requester-1", impl.ActionAccess, "  "),
	}
	for _, candidate := range bad {
		if _, err := m.SubmitRequest(candidate); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("SubmitRequest(%+v) error = %v, want ErrInvalidRequest", candidate, err)
		}
	}
	if _, err := m.SubmitRequest(requestFor("req-x", "subject-1", "requester-1", "erase", "auth-1")); !errors.Is(err, impl.ErrInvalidAction) {
		t.Fatalf("unknown action error = %v, want ErrInvalidAction", err)
	}
	if state := requestState(t, m, "req-1"); state.State != impl.RequestAccepted {
		t.Fatalf("state after rejected submissions = %q, want accepted", state.State)
	}
	if _, ok := m.RequestState("req-missing"); ok {
		t.Fatal("unknown request reported as present")
	}
	if requests := m.Requests(); len(requests) != 1 {
		t.Fatalf("request list = %v, want one request", requests)
	}
}

func TestVerifySuccessMovesToProcessing(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess, impl.ActionDelete}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))

	verification := mustVerify(t, m, "req-1")
	if !verification.Passed {
		t.Fatalf("verification = %+v, want passed", verification)
	}
	if verification.UniformReply != "" {
		t.Fatalf("successful verification reply = %q, want empty", verification.UniformReply)
	}
	if verification.RequestID != "req-1" {
		t.Fatalf("verification request = %q, want req-1", verification.RequestID)
	}
	state := requestState(t, m, "req-1")
	if state.State != impl.RequestProcessing || state.Reply != "" {
		t.Fatalf("request after verification = %+v, want processing without reply", state)
	}
	if state.Version < 2 {
		t.Fatalf("request version after verification = %d, want at least 2", state.Version)
	}
	authority, ok := m.AuthorityState("auth-1")
	if !ok || authority.State != impl.AuthorityValid {
		t.Fatalf("authority after successful verification = %+v ok=%v, want valid", authority, ok)
	}
}

func TestScopeMismatchGivesUnifiedReply(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionDelete, "auth-1"))

	verification := mustVerify(t, m, "req-1")
	if verification.Passed {
		t.Fatalf("verification = %+v, want scope rejection", verification)
	}
	if verification.UniformReply != privacyUniformReply {
		t.Fatalf("verification reply = %q, want %q", verification.UniformReply, privacyUniformReply)
	}
	state := requestState(t, m, "req-1")
	if state.State != impl.RequestHeld || state.Reply != privacyUniformReply {
		t.Fatalf("request after scope mismatch = %+v, want held with the unified reply", state)
	}
}

func TestUnknownSubjectAndMissingAuthorityUseSameReply(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-subject", "subject-ghost", "requester-1", impl.ActionAccess, "auth-1"))
	mustSubmitRequest(t, m, requestFor("req-authority", "subject-1", "requester-1", impl.ActionAccess, "auth-ghost"))
	mustSubmitRequest(t, m, requestFor("req-scope", "subject-1", "requester-1", impl.ActionDelete, "auth-1"))

	first := mustVerify(t, m, "req-subject")
	second := mustVerify(t, m, "req-authority")
	third := mustVerify(t, m, "req-scope")
	for _, verification := range []impl.Verification{first, second, third} {
		if verification.Passed {
			t.Fatalf("verification passed unexpectedly: %+v", verification)
		}
		if verification.UniformReply != privacyUniformReply {
			t.Fatalf("verification reply = %q, want %q", verification.UniformReply, privacyUniformReply)
		}
	}
	for _, requestID := range []string{"req-subject", "req-authority", "req-scope"} {
		state := requestState(t, m, requestID)
		if state.State != impl.RequestHeld || state.Reply != privacyUniformReply {
			t.Fatalf("request %q after failure = %+v, want held with unified reply", requestID, state)
		}
	}
}

func TestExpiredAndNotYetValidAuthorityFail(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	early := validAuthority("auth-early", "subject-1", []string{impl.ActionAccess})
	early.ValidFrom = privacyTestNow.Add(2 * time.Hour)
	early.ValidUntil = privacyTestNow.Add(3 * time.Hour)
	mustRegisterAuthority(t, m, early)
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustSubmitRequest(t, m, requestFor("req-2", "subject-1", "requester-1", impl.ActionAccess, "auth-early"))

	m.SetNow(privacyTestNow.Add(25 * time.Hour))
	expired := mustVerify(t, m, "req-1")
	if expired.Passed || expired.UniformReply != privacyUniformReply {
		t.Fatalf("expired verification = %+v, want uniform rejection", expired)
	}
	state := requestState(t, m, "req-1")
	if state.State != impl.RequestHeld || state.Reply != privacyUniformReply {
		t.Fatalf("expired request = %+v, want held", state)
	}
	m.SetNow(privacyTestNow)
	notYet := mustVerify(t, m, "req-2")
	if notYet.Passed || notYet.UniformReply != privacyUniformReply {
		t.Fatalf("not-yet-valid verification = %+v, want uniform rejection", notYet)
	}
	if authority, ok := m.AuthorityState("auth-1"); !ok || authority.State == impl.AuthorityValid {
		t.Fatalf("expired authority state = %+v ok=%v, want not valid", authority, ok)
	}
}

func TestRevokeTerminatesUnfinishedRequests(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess, impl.ActionDelete}))
	mustSubmitRequest(t, m, requestFor("req-a", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustSubmitRequest(t, m, requestFor("req-b", "subject-1", "requester-1", impl.ActionDelete, "auth-1"))
	mustSubmitRequest(t, m, requestFor("req-c", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustVerify(t, m, "req-c")

	report, err := m.RevokeAuthority("auth-1", "agent contract ended")
	if err != nil {
		t.Fatalf("RevokeAuthority failed: %v", err)
	}
	if report.Count != 3 || len(report.Terminated) != 3 {
		t.Fatalf("revocation report = %+v, want three terminated requests", report)
	}
	if report.Terminated[0] != "req-a" || report.Terminated[1] != "req-b" || report.Terminated[2] != "req-c" {
		t.Fatalf("terminated requests = %v, want req-a req-b req-c", report.Terminated)
	}
	for _, requestID := range []string{"req-a", "req-b", "req-c"} {
		state := requestState(t, m, requestID)
		if state.State != impl.RequestTerminated {
			t.Fatalf("request %q after revocation = %+v, want terminated", requestID, state)
		}
	}
	authority, ok := m.AuthorityState("auth-1")
	if !ok || !authority.Revoked || authority.State != impl.AuthorityRevoked {
		t.Fatalf("revoked authority = %+v ok=%v, want revoked", authority, ok)
	}
	again, err := m.RevokeAuthority("auth-1", "repeat")
	if err != nil {
		t.Fatalf("second RevokeAuthority failed: %v", err)
	}
	if again.Count != 0 {
		t.Fatalf("second revocation report = %+v, want no new terminations", again)
	}
}

func TestRevokedRequestCannotComplete(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustVerify(t, m, "req-1")
	if _, err := m.RevokeAuthority("auth-1", "credential lost"); err != nil {
		t.Fatalf("RevokeAuthority failed: %v", err)
	}
	state := requestState(t, m, "req-1")
	if state.State != impl.RequestTerminated {
		t.Fatalf("request after revocation = %+v, want terminated", state)
	}
	if _, err := m.CompleteRequest("req-1", state.Version); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("complete terminated error = %v, want ErrStateConflict", err)
	}
	if got := requestState(t, m, "req-1"); got.State != impl.RequestTerminated {
		t.Fatalf("state after rejected completion = %q, want terminated", got.State)
	}
}

func TestResumeReVerifiesAuthority(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))

	m.SetNow(privacyTestNow.Add(25 * time.Hour))
	failed := mustVerify(t, m, "req-1")
	if failed.Passed || requestState(t, m, "req-1").State != impl.RequestHeld {
		t.Fatalf("expired verification = %+v, want held request", failed)
	}
	m.SetNow(privacyTestNow.Add(time.Hour))
	resumed, err := m.ResumeRequest("req-1")
	if err != nil {
		t.Fatalf("ResumeRequest failed: %v", err)
	}
	if resumed.State != impl.RequestProcessing || resumed.Reply != "" {
		t.Fatalf("resumed request = %+v, want processing without reply", resumed)
	}
}

func TestHoldAndResumeWithValidAuthority(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))

	held, err := m.HoldRequest("req-1", "awaiting manual review")
	if err != nil {
		t.Fatalf("HoldRequest failed: %v", err)
	}
	if held.State != impl.RequestHeld || held.HoldReason != "awaiting manual review" {
		t.Fatalf("held request = %+v, want held with reason", held)
	}
	resumed, err := m.ResumeRequest("req-1")
	if err != nil {
		t.Fatalf("ResumeRequest failed: %v", err)
	}
	if resumed.State != impl.RequestProcessing {
		t.Fatalf("resumed request = %+v, want processing", resumed)
	}
	if _, err := m.HoldRequest("req-missing", "x"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("hold unknown request error = %v, want ErrRequestNotFound", err)
	}
}

func TestCompleteRequestChecksVersion(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustVerify(t, m, "req-1")
	current := requestState(t, m, "req-1")

	if _, err := m.CompleteRequest("req-1", current.Version-1); !errors.Is(err, impl.ErrVersionStale) {
		t.Fatalf("stale completion error = %v, want ErrVersionStale", err)
	}
	if state := requestState(t, m, "req-1"); state.State != impl.RequestProcessing || state.Version != current.Version {
		t.Fatalf("state after stale completion = %+v, want unchanged processing", state)
	}
	completed, err := m.CompleteRequest("req-1", current.Version)
	if err != nil {
		t.Fatalf("CompleteRequest failed: %v", err)
	}
	if completed.State != impl.RequestCompleted {
		t.Fatalf("completed request = %+v, want completed", completed)
	}
	if _, err := m.CompleteRequest("req-1", completed.Version); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("second completion error = %v, want ErrStateConflict", err)
	}
}

func TestTerminateRequestIsIdempotent(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))

	first, err := m.TerminateRequest("req-1", "requester withdrew")
	if err != nil {
		t.Fatalf("TerminateRequest failed: %v", err)
	}
	if first.State != impl.RequestTerminated {
		t.Fatalf("terminated request = %+v, want terminated", first)
	}
	second, err := m.TerminateRequest("req-1", "repeat")
	if err != nil {
		t.Fatalf("second TerminateRequest failed: %v", err)
	}
	if second.State != impl.RequestTerminated || second.Version != first.Version {
		t.Fatalf("second termination = %+v, want unchanged terminated record", second)
	}
	if _, err := m.CompleteRequest("req-1", second.Version); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("complete terminated error = %v, want ErrStateConflict", err)
	}
	if _, err := m.VerifyAuthority("req-1"); !errors.Is(err, impl.ErrStateConflict) {
		t.Fatalf("verify terminated error = %v, want ErrStateConflict", err)
	}
}

func TestOpenRequestAndAuthorityLimits(t *testing.T) {
	m := newPrivacyModule(1, 1)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterSubject(t, m, "subject-2")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	if _, err := m.RegisterAuthority(validAuthority("auth-2", "subject-2", []string{impl.ActionAccess})); !errors.Is(err, impl.ErrLimitReached) {
		t.Fatalf("authority over limit error = %v, want ErrLimitReached", err)
	}
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	if _, err := m.SubmitRequest(requestFor("req-2", "subject-1", "requester-1", impl.ActionAccess, "auth-1")); !errors.Is(err, impl.ErrLimitReached) {
		t.Fatalf("request over limit error = %v, want ErrLimitReached", err)
	}
	if _, err := m.TerminateRequest("req-1", "done"); err != nil {
		t.Fatalf("TerminateRequest failed: %v", err)
	}
	if _, err := m.SubmitRequest(requestFor("req-2", "subject-1", "requester-1", impl.ActionAccess, "auth-1")); err != nil {
		t.Fatalf("SubmitRequest after freeing slot failed: %v", err)
	}
}

func TestVerificationIsNotCachedAcrossRequests(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-a", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustSubmitRequest(t, m, requestFor("req-b", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustVerify(t, m, "req-a")

	m.SetNow(privacyTestNow.Add(25 * time.Hour))
	second := mustVerify(t, m, "req-b")
	if second.Passed || second.UniformReply != privacyUniformReply {
		t.Fatalf("later verification = %+v, want a fresh expiry rejection", second)
	}
	if state := requestState(t, m, "req-a"); state.State != impl.RequestProcessing {
		t.Fatalf("earlier request changed to %q, want processing", state.State)
	}
	if state := requestState(t, m, "req-b"); state.State != impl.RequestHeld {
		t.Fatalf("later request state = %q, want held", state.State)
	}
}

func TestSnapshotRestoreAndMalformedPayload(t *testing.T) {
	m := newPrivacyModule(8, 8)
	mustRegisterSubject(t, m, "subject-1")
	mustRegisterAuthority(t, m, validAuthority("auth-1", "subject-1", []string{impl.ActionAccess}))
	mustSubmitRequest(t, m, requestFor("req-1", "subject-1", "requester-1", impl.ActionAccess, "auth-1"))
	mustVerify(t, m, "req-1")
	original := requestState(t, m, "req-1")

	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPrivacyModule(8, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state := requestState(t, restored, "req-1")
	if state.State != impl.RequestProcessing || state.Version != original.Version || state.Reply != "" {
		t.Fatalf("restored request = %+v, want processing at version %d", state, original.Version)
	}
	authority, ok := restored.AuthorityState("auth-1")
	if !ok || authority.SubjectID != "subject-1" || len(authority.Scopes) != 1 {
		t.Fatalf("restored authority = %+v ok=%v, want auth-1", authority, ok)
	}
	if err := restored.Restore([]byte(`{"requests":`)); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed Restore error = %v, want ErrBadSnapshot", err)
	}
	if state := requestState(t, restored, "req-1"); state.State != impl.RequestProcessing {
		t.Fatalf("state after malformed restore = %q, want processing", state.State)
	}
}
