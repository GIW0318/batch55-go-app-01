package task

import (
	"errors"
	"testing"

	impl "gsb/batch55-go-app-integration-04"
)

func registerConnection(t *testing.T, i *impl.IntegrationConnectedAccount, id, userID string) impl.AccountConnection {
	t.Helper()
	c, err := i.Register(id, userID, "calendar", "tenant-a")
	if err != nil {
		t.Fatalf("register %s: %v", id, err)
	}
	return c
}

func TestRegisterCreatesConnectedConnection(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	c := registerConnection(t, i, "conn-1", "user-1")
	if c.State != impl.StateConnected {
		t.Fatalf("state = %q, want %q", c.State, impl.StateConnected)
	}
	if c.Generation != 1 {
		t.Fatalf("generation = %d, want 1", c.Generation)
	}
	if c.Attempts != 0 || c.Backoff != 0 || c.NextAction != impl.ActionNone {
		t.Fatalf("unexpected initial connection: %+v", c)
	}
	if _, err := i.Register("conn-1", "user-1", "calendar", "tenant-a"); !errors.Is(err, impl.ErrConnectionExists) {
		t.Fatalf("duplicate register: got %v, want ErrConnectionExists", err)
	}
	if _, err := i.Register("conn-2", "user-1", "", "tenant-a"); !errors.Is(err, impl.ErrInvalidConnection) {
		t.Fatalf("empty provider: got %v, want ErrInvalidConnection", err)
	}
}

func TestBeginRefreshRequiresCurrentGeneration(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.BeginRefresh("conn-1", 2); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale begin: got %v, want ErrStaleGeneration", err)
	}
	started, err := i.BeginRefresh("conn-1", 1)
	if err != nil {
		t.Fatalf("begin refresh: %v", err)
	}
	if started.State != impl.StateRefreshing {
		t.Fatalf("state = %q, want %q", started.State, impl.StateRefreshing)
	}
	if _, err := i.BeginRefresh("conn-1", 1); !errors.Is(err, impl.ErrRefreshNotAllowed) {
		t.Fatalf("double begin: got %v, want ErrRefreshNotAllowed", err)
	}
}

func TestBeginRefreshRejectsPendingReauth(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := i.CompleteRefresh("conn-1", 1, impl.RefreshPermanent, "invalid_grant"); err != nil {
		t.Fatalf("complete permanent: %v", err)
	}
	if _, err := i.BeginRefresh("conn-1", 1); !errors.Is(err, impl.ErrRefreshNotAllowed) {
		t.Fatalf("begin after permanent: got %v, want ErrRefreshNotAllowed", err)
	}
}

func TestCompleteRefreshSuccess(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	result, err := i.CompleteRefresh("conn-1", 1, impl.RefreshSuccess, "")
	if err != nil {
		t.Fatalf("complete success: %v", err)
	}
	if !result.Accepted || result.Outcome != impl.RefreshSuccess || result.State != impl.StateConnected || result.NextAction != impl.ActionNone {
		t.Fatalf("unexpected result: %+v", result)
	}
	c, _ := i.Connection("conn-1")
	if c.State != impl.StateConnected || c.Attempts != 0 || c.Backoff != 0 {
		t.Fatalf("unexpected connection after success: %+v", c)
	}
	backoff, err := i.BackoffPlan("conn-1")
	if err != nil {
		t.Fatalf("backoff plan: %v", err)
	}
	if backoff != 0 {
		t.Fatalf("backoff = %v, want 0", backoff)
	}
}

func TestClassifyFailureCodes(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	permanent := []string{"invalid_grant", "invalid_client", "unauthorized_client", "access_denied"}
	for _, detail := range permanent {
		if got := i.ClassifyFailure(detail); got != impl.RefreshPermanent {
			t.Fatalf("classify %q = %q, want %q", detail, got, impl.RefreshPermanent)
		}
	}
	transient := []string{"rate_limited", "timeout", "server_error", "unexpected_eof"}
	for _, detail := range transient {
		if got := i.ClassifyFailure(detail); got != impl.RefreshTransient {
			t.Fatalf("classify %q = %q, want %q", detail, got, impl.RefreshTransient)
		}
	}
}

func TestPermanentFailureMovesToPendingReauth(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	result, err := i.CompleteRefresh("conn-1", 1, impl.RefreshPermanent, "invalid_grant")
	if err != nil {
		t.Fatalf("complete permanent: %v", err)
	}
	if !result.Accepted || result.State != impl.StatePendingReauth || result.NextAction != impl.ActionReauthorize {
		t.Fatalf("unexpected result: %+v", result)
	}
	c, _ := i.Connection("conn-1")
	if c.State != impl.StatePendingReauth || c.NextAction != impl.ActionReauthorize || c.Backoff != 0 {
		t.Fatalf("unexpected connection: %+v", c)
	}
	backoff, err := i.BackoffPlan("conn-1")
	if err != nil {
		t.Fatalf("backoff plan: %v", err)
	}
	if backoff != 0 {
		t.Fatalf("permanent failure backoff = %v, want 0", backoff)
	}
}

func TestTransientFailureSchedulesBoundedBackoff(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin 1: %v", err)
	}
	if _, err := i.CompleteRefresh("conn-1", 1, impl.RefreshTransient, "timeout"); err != nil {
		t.Fatalf("complete 1: %v", err)
	}
	first, err := i.BackoffPlan("conn-1")
	if err != nil {
		t.Fatalf("backoff 1: %v", err)
	}
	if first <= 0 || first > impl.MaxBackoff {
		t.Fatalf("first backoff = %v, want within (0, %v]", first, impl.MaxBackoff)
	}
	c, _ := i.Connection("conn-1")
	if c.State != impl.StateRetryLimited || c.NextAction != impl.ActionRetry {
		t.Fatalf("unexpected retry state: %+v", c)
	}
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin 2: %v", err)
	}
	if _, err := i.CompleteRefresh("conn-1", 1, impl.RefreshTransient, "timeout"); err != nil {
		t.Fatalf("complete 2: %v", err)
	}
	second, err := i.BackoffPlan("conn-1")
	if err != nil {
		t.Fatalf("backoff 2: %v", err)
	}
	if second < first || second > impl.MaxBackoff {
		t.Fatalf("second backoff = %v, want between %v and %v", second, first, impl.MaxBackoff)
	}
}

func TestTransientExhaustionMovesToPendingReauth(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	for attempt := 0; attempt < impl.MaxRefreshAttempts; attempt++ {
		if _, err := i.BeginRefresh("conn-1", 1); err != nil {
			t.Fatalf("begin attempt %d: %v", attempt+1, err)
		}
		if _, err := i.CompleteRefresh("conn-1", 1, impl.RefreshTransient, "server_error"); err != nil {
			t.Fatalf("complete attempt %d: %v", attempt+1, err)
		}
	}
	c, _ := i.Connection("conn-1")
	if c.State != impl.StatePendingReauth || c.NextAction != impl.ActionReauthorize {
		t.Fatalf("connection after retry exhaustion: %+v", c)
	}
	backoff, err := i.BackoffPlan("conn-1")
	if err != nil {
		t.Fatalf("backoff plan: %v", err)
	}
	if backoff != 0 {
		t.Fatalf("exhausted backoff = %v, want 0", backoff)
	}
}

func TestReauthorizeIncrementsGeneration(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := i.CompleteRefresh("conn-1", 1, impl.RefreshPermanent, "invalid_grant"); err != nil {
		t.Fatalf("complete permanent: %v", err)
	}
	reauthorized, err := i.Reauthorize("conn-1")
	if err != nil {
		t.Fatalf("reauthorize: %v", err)
	}
	if reauthorized.State != impl.StateConnected || reauthorized.Generation != 2 || reauthorized.Attempts != 0 {
		t.Fatalf("unexpected reauthorized connection: %+v", reauthorized)
	}
	if err := i.CheckGeneration("conn-1", 2); err != nil {
		t.Fatalf("check current generation: %v", err)
	}
	if err := i.CheckGeneration("conn-1", 1); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("check old generation: got %v, want ErrStaleGeneration", err)
	}
}

func TestReauthorizeRejectedWhenNotPending(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.Reauthorize("conn-1"); !errors.Is(err, impl.ErrReauthNotAllowed) {
		t.Fatalf("reauthorize connected: got %v, want ErrReauthNotAllowed", err)
	}
}

func TestLateOldGenerationRefreshDiscarded(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := i.CompleteRefresh("conn-1", 1, impl.RefreshPermanent, "invalid_grant"); err != nil {
		t.Fatalf("complete permanent: %v", err)
	}
	if _, err := i.Reauthorize("conn-1"); err != nil {
		t.Fatalf("reauthorize: %v", err)
	}
	result, err := i.CompleteRefresh("conn-1", 1, impl.RefreshSuccess, "late")
	if err != nil {
		t.Fatalf("late old generation result: %v", err)
	}
	if result.Accepted {
		t.Fatalf("old generation result must be discarded: %+v", result)
	}
	if result.State != impl.StateConnected || result.NextAction != impl.ActionNone {
		t.Fatalf("late result changed state: %+v", result)
	}
	c, _ := i.Connection("conn-1")
	if c.Generation != 2 || c.State != impl.StateConnected {
		t.Fatalf("connection after late result: %+v", c)
	}
}

func TestRevokeBlocksRefresh(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if err := i.Revoke("conn-1"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	c, _ := i.Connection("conn-1")
	if c.State != impl.StateRevoked || c.NextAction != impl.ActionNone {
		t.Fatalf("unexpected revoked connection: %+v", c)
	}
	if _, err := i.BeginRefresh("conn-1", 1); !errors.Is(err, impl.ErrConnectionRevoked) {
		t.Fatalf("refresh revoked: got %v, want ErrConnectionRevoked", err)
	}
	if _, err := i.Reauthorize("conn-1"); !errors.Is(err, impl.ErrConnectionRevoked) {
		t.Fatalf("reauthorize revoked: got %v, want ErrConnectionRevoked", err)
	}
	if err := i.Revoke("conn-1"); err != nil {
		t.Fatalf("repeated revoke must be idempotent: %v", err)
	}
}

func TestConnectionsByUser(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-a", "user-1")
	registerConnection(t, i, "conn-b", "user-2")
	first := i.Connections("user-1")
	if len(first) != 1 || first[0].ID != "conn-a" {
		t.Fatalf("user-1 connections = %+v", first)
	}
	second := i.Connections("user-2")
	if len(second) != 1 || second[0].ID != "conn-b" {
		t.Fatalf("user-2 connections = %+v", second)
	}
	if len(i.Connections("user-3")) != 0 {
		t.Fatalf("unknown user must have no connections")
	}
}

func TestNextActionAndGenerationCheck(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	state, action, err := i.NextActionOf("conn-1")
	if err != nil {
		t.Fatalf("next action: %v", err)
	}
	if state != impl.StateConnected || action != impl.ActionNone {
		t.Fatalf("next action = %q/%q, want connected/none", state, action)
	}
	if err := i.CheckGeneration("conn-1", 1); err != nil {
		t.Fatalf("check generation: %v", err)
	}
	if err := i.CheckGeneration("conn-1", 9); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("check wrong generation: got %v, want ErrStaleGeneration", err)
	}
	if err := i.CheckGeneration("missing", 1); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("check missing connection: got %v, want ErrConnectionNotFound", err)
	}
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	state, action, err = i.NextActionOf("conn-1")
	if err != nil {
		t.Fatalf("next action refreshing: %v", err)
	}
	if state != impl.StateRefreshing || action != impl.ActionNone {
		t.Fatalf("refreshing next action = %q/%q", state, action)
	}
}

func TestUnknownOutcomeAndMissingConnection(t *testing.T) {
	i := impl.NewIntegrationConnectedAccount()
	registerConnection(t, i, "conn-1", "user-1")
	if _, err := i.CompleteRefresh("missing", 1, impl.RefreshSuccess, ""); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("complete missing: got %v, want ErrConnectionNotFound", err)
	}
	if _, err := i.BeginRefresh("conn-1", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := i.CompleteRefresh("conn-1", 1, impl.RefreshOutcome("weird"), ""); !errors.Is(err, impl.ErrUnknownOutcome) {
		t.Fatalf("unknown outcome: got %v, want ErrUnknownOutcome", err)
	}
	if _, err := i.BackoffPlan("missing"); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("backoff missing: got %v, want ErrConnectionNotFound", err)
	}
}
