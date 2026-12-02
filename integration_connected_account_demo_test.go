package task

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func logRow(t *testing.T, stage string, c AccountConnection) {
	t.Helper()
	t.Logf("%-28s state=%-14s gen=%d attempts=%d backoff=%-6v action=%s",
		stage, c.State, c.Generation, c.Attempts, c.Backoff, c.NextAction)
}

// TestOpsHandoffDemo walks the three handoff paths required by operations:
// late result after reauthorization, permanent failure with no retry, and
// backoff capping, plus the revoked-connection entry-point matrix.
func TestOpsHandoffDemo(t *testing.T) {
	// Path 1: a late old-generation result must not overwrite the new generation.
	t.Log("== path 1: reauthorization then late old-generation result ==")
	reg := NewIntegrationConnectedAccount()
	c, err := reg.Register("conn-calendar", "user-1", "calendar", "tenant-a")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	logRow(t, "register", c)
	if _, err := reg.BeginRefresh("conn-calendar", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if c, _ = reg.Connection("conn-calendar"); true {
		logRow(t, "begin refresh gen=1", c)
	}
	if _, err := reg.CompleteRefresh("conn-calendar", 1, RefreshPermanent, "invalid_grant"); err != nil {
		t.Fatalf("permanent: %v", err)
	}
	c, _ = reg.Connection("conn-calendar")
	logRow(t, "permanent failure", c)
	if c, err = reg.Reauthorize("conn-calendar"); err != nil {
		t.Fatalf("reauthorize: %v", err)
	}
	logRow(t, "reauthorize", c)

	late, err := reg.CompleteRefresh("conn-calendar", 1, RefreshSuccess, "late result")
	if err != nil {
		t.Fatalf("late result: %v", err)
	}
	if late.Accepted {
		t.Fatalf("late old-generation result must be rejected")
	}
	c, _ = reg.Connection("conn-calendar")
	logRow(t, "late gen=1 result discarded", c)
	if c.Generation != 2 || c.State != StateConnected || c.Attempts != 0 {
		t.Fatalf("late result changed the connection: %+v", c)
	}

	// Path 2: permanent failure stops retries and produces no backoff plan.
	t.Log("== path 2: permanent failure, no further retry ==")
	reg2 := NewIntegrationConnectedAccount()
	mail, _ := reg2.Register("conn-mail", "user-1", "mail", "tenant-b")
	logRow(t, "register", mail)
	if _, err := reg2.BeginRefresh("conn-mail", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := reg2.CompleteRefresh("conn-mail", 1, RefreshPermanent, "access_denied"); err != nil {
		t.Fatalf("permanent: %v", err)
	}
	mail, _ = reg2.Connection("conn-mail")
	logRow(t, "permanent failure", mail)
	if _, err := reg2.BeginRefresh("conn-mail", 1); !errors.Is(err, ErrRefreshNotAllowed) {
		t.Fatalf("retry after permanent = %v, want ErrRefreshNotAllowed", err)
	}
	plan, err := reg2.BackoffPlan("conn-mail")
	if err != nil || plan != 0 {
		t.Fatalf("backoff after permanent = %v, %v; want 0, nil", plan, err)
	}
	t.Logf("BeginRefresh after permanent -> ErrRefreshNotAllowed; BackoffPlan -> 0 (no plan generated)")

	// Path 3: transient failures schedule bounded backoff; the policy hard-caps.
	t.Log("== path 3: transient failure backoff and hard cap ==")
	reg3 := NewIntegrationConnectedAccount()
	drive, _ := reg3.Register("conn-drive", "user-2", "drive", "tenant-c")
	logRow(t, "register", drive)
	for attempt := 1; attempt <= MaxRefreshAttempts; attempt++ {
		if _, err := reg3.BeginRefresh("conn-drive", 1); err != nil {
			t.Fatalf("begin attempt %d: %v", attempt, err)
		}
		if _, err := reg3.CompleteRefresh("conn-drive", 1, RefreshTransient, "rate_limited"); err != nil {
			t.Fatalf("complete attempt %d: %v", attempt, err)
		}
		drive, _ = reg3.Connection("conn-drive")
		logRow(t, "transient failure", drive)
		if drive.Backoff > MaxBackoff {
			t.Fatalf("backoff %v exceeds hard cap %v", drive.Backoff, MaxBackoff)
		}
	}
	if drive.State != StatePendingReauth || drive.Backoff != 0 {
		t.Fatalf("exhausted connection = %+v, want pending_reauth with zero backoff", drive)
	}
	for attempts := 1; attempts <= 6; attempts++ {
		t.Logf("policy backoffFor(attempts=%d) = %v (cap %v)", attempts, backoffFor(attempts), MaxBackoff)
	}
	if backoffFor(5) != MaxBackoff || backoffFor(6) != MaxBackoff {
		t.Fatalf("backoff must clamp at the hard cap")
	}

	// Revoked matrix: every refresh/reauth entry point errors; revoke stays idempotent.
	t.Log("== revoked connection entry-point matrix ==")
	reg4 := NewIntegrationConnectedAccount()
	revoked, _ := reg4.Register("conn-revoked", "user-3", "calendar", "tenant-d")
	if _, err := reg4.BeginRefresh("conn-revoked", 1); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := reg4.Revoke("conn-revoked"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	revoked, _ = reg4.Connection("conn-revoked")
	logRow(t, "revoked while refreshing", revoked)

	if _, err := reg4.BeginRefresh("conn-revoked", 1); !errors.Is(err, ErrConnectionRevoked) {
		t.Fatalf("BeginRefresh revoked = %v", err)
	}
	if _, err := reg4.CompleteRefresh("conn-revoked", 1, RefreshSuccess, ""); !errors.Is(err, ErrConnectionRevoked) {
		t.Fatalf("CompleteRefresh revoked = %v", err)
	}
	if _, err := reg4.Reauthorize("conn-revoked"); !errors.Is(err, ErrConnectionRevoked) {
		t.Fatalf("Reauthorize revoked = %v", err)
	}
	if err := reg4.Revoke("conn-revoked"); err != nil {
		t.Fatalf("repeated revoke must stay idempotent: %v", err)
	}
	revoked, _ = reg4.Connection("conn-revoked")
	logRow(t, "in-flight result rejected", revoked)
	if revoked.State != StateRevoked {
		t.Fatalf("revoked connection was resurrected: %+v", revoked)
	}
	t.Logf("revoked entry points: BeginRefresh/CompleteRefresh/Reauthorize -> ErrConnectionRevoked; Revoke -> nil (idempotent)")
}

// TestSerialAccessUnderConcurrency exercises the serialization guarantee under
// the race detector: begin/complete/reauthorize/revoke on one connection.
func TestSerialAccessUnderConcurrency(t *testing.T) {
	reg := NewIntegrationConnectedAccount()
	if _, err := reg.Register("conn-race", "user-1", "calendar", "tenant-a"); err != nil {
		t.Fatalf("register: %v", err)
	}

	var wg sync.WaitGroup
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for round := 0; round < 50; round++ {
				c, ok := reg.Connection("conn-race")
				if !ok {
					continue
				}
				_, _ = reg.BeginRefresh("conn-race", c.Generation)
				_, _ = reg.CompleteRefresh("conn-race", c.Generation, RefreshTransient, "timeout")
				_ = reg.CheckGeneration("conn-race", c.Generation)
				_, _ = reg.BackoffPlan("conn-race")
				_, _, _ = reg.NextActionOf("conn-race")
				_ = reg.Revoke("conn-race")
			}
		}()
	}
	wg.Wait()

	c, ok := reg.Connection("conn-race")
	if !ok {
		t.Fatalf("connection disappeared")
	}
	if c.State != StateRevoked {
		t.Fatalf("state after concurrent revoke storm = %q, want revoked", c.State)
	}
	if c.Backoff != 0 || c.NextAction != ActionNone {
		t.Fatalf("revoked connection retains scheduling data: %+v", c)
	}
}

func TestBackoffSequenceIsMonotonicAndCapped(t *testing.T) {
	previous := time.Duration(0)
	for attempts := 1; attempts <= 10; attempts++ {
		backoff := backoffFor(attempts)
		if backoff <= 0 || backoff > MaxBackoff {
			t.Fatalf("attempts %d: backoff %v outside (0, %v]", attempts, backoff, MaxBackoff)
		}
		if backoff < previous {
			t.Fatalf("backoff regressed: %v -> %v", previous, backoff)
		}
		previous = backoff
	}
	if backoffFor(10) != MaxBackoff {
		t.Fatalf("backoff beyond the cap window must equal MaxBackoff")
	}
}
