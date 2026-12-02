package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-integration-08"
)

var sandboxBase = time.Date(2026, 8, 10, 22, 0, 0, 0, time.UTC)

func newSandbox(t *testing.T) *impl.IntegrationSandboxEpoch {
	t.Helper()
	return impl.NewIntegrationSandboxEpoch(impl.SandboxConfig{MaxTestCredentialsPerEpoch: 8})
}

func mustIssueCredential(t *testing.T, s *impl.IntegrationSandboxEpoch, label string) impl.Credential {
	t.Helper()
	credential, err := s.IssueTestCredential(label)
	if err != nil {
		t.Fatalf("IssueTestCredential(%q) error: %v", label, err)
	}
	return credential
}

func resetScope(taskID string) impl.ResetScope {
	return impl.ResetScope{
		TaskID:       taskID,
		ResourceIDs:  []string{"db-sandbox", "cache-sandbox"},
		FixtureNames: []string{"orders"},
	}
}

func mustRequestReset(t *testing.T, s *impl.IntegrationSandboxEpoch, taskID string) impl.ResetTask {
	t.Helper()
	task, err := s.RequestReset(resetScope(taskID))
	if err != nil {
		t.Fatalf("RequestReset(%q) error: %v", taskID, err)
	}
	return task
}

func mustClean(t *testing.T, s *impl.IntegrationSandboxEpoch, taskID string) impl.CleanReport {
	t.Helper()
	report, err := s.CleanEnvironment(taskID)
	if err != nil {
		t.Fatalf("CleanEnvironment(%q) error: %v", taskID, err)
	}
	return report
}

func mustSwitch(t *testing.T, s *impl.IntegrationSandboxEpoch, taskID string) impl.EpochState {
	t.Helper()
	epoch, err := s.SwitchEpoch(taskID)
	if err != nil {
		t.Fatalf("SwitchEpoch(%q) error: %v", taskID, err)
	}
	return epoch
}

func TestInitialEpochAndCredentialCap(t *testing.T) {
	s := impl.NewIntegrationSandboxEpoch(impl.SandboxConfig{MaxTestCredentialsPerEpoch: 2})
	s.SetNow(sandboxBase)
	epoch := s.CurrentEpoch()
	if epoch.Epoch != 1 || epoch.State != impl.EnvStateAvailable {
		t.Fatalf("initial epoch = %+v, want epoch 1 available", epoch)
	}
	first := mustIssueCredential(t, s, "suite-a")
	second := mustIssueCredential(t, s, "suite-b")
	if first.Epoch != 1 || second.Epoch != 1 {
		t.Fatalf("test credential epochs = %d/%d, want 1/1", first.Epoch, second.Epoch)
	}
	if first.Class != impl.CredentialClassTest || first.State != impl.CredentialStateValid {
		t.Fatalf("test credential = %+v, want test class valid", first)
	}
	third, err := s.IssueTestCredential("suite-c")
	if !errors.Is(err, impl.ErrCredentialLimit) {
		t.Fatalf("third IssueTestCredential error = %v, want %v", err, impl.ErrCredentialLimit)
	}
	if third.CredentialID != "" {
		t.Fatalf("rejected credential still has id %q", third.CredentialID)
	}
	check, err := s.ValidateCredential(first.CredentialID)
	if err != nil {
		t.Fatalf("ValidateCredential error: %v", err)
	}
	if !check.Valid || check.Epoch != 1 || check.Class != impl.CredentialClassTest {
		t.Fatalf("credential check = %+v, want valid test epoch 1", check)
	}
}

func TestRequestResetDoesNotAdvanceEpoch(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	mustIssueCredential(t, s, "suite-a")
	task := mustRequestReset(t, s, "task-1")
	if task.State != impl.ResetStateAccepted {
		t.Fatalf("reset task state = %q, want %q", task.State, impl.ResetStateAccepted)
	}
	if task.FromEpoch != 1 || task.ToEpoch != 2 {
		t.Fatalf("reset task epochs = %d->%d, want 1->2", task.FromEpoch, task.ToEpoch)
	}
	epoch := s.CurrentEpoch()
	if epoch.Epoch != 1 || epoch.State != impl.EnvStateResetting {
		t.Fatalf("epoch during reset = %+v, want epoch 1 resetting", epoch)
	}
	if current, ok := s.ResetTask("task-1"); !ok || current.State != impl.ResetStateAccepted {
		t.Fatalf("stored reset task = %+v ok=%v, want accepted", current, ok)
	}
}

func TestSuccessfulResetInvalidatesOldCredential(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	old := mustIssueCredential(t, s, "suite-a")
	mustRequestReset(t, s, "task-1")
	mustClean(t, s, "task-1")
	epoch := mustSwitch(t, s, "task-1")
	if epoch.Epoch != 2 || epoch.State != impl.EnvStateAvailable {
		t.Fatalf("epoch after switch = %+v, want epoch 2 available", epoch)
	}
	task, ok := s.ResetTask("task-1")
	if !ok || task.State != impl.ResetStateSwitched {
		t.Fatalf("reset task after switch = %+v ok=%v, want switched", task, ok)
	}
	if _, err := s.ValidateCredential(old.CredentialID); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("old credential validation error = %v, want %v", err, impl.ErrCredentialRevoked)
	}
	revoked := s.RevokedCredentials(1)
	if len(revoked) != 1 || revoked[0].CredentialID != old.CredentialID {
		t.Fatalf("revoked credentials of epoch 1 = %+v, want the old credential", revoked)
	}
	if revoked[0].State != impl.CredentialStateInvalidated {
		t.Fatalf("revoked credential state = %q, want %q", revoked[0].State, impl.CredentialStateInvalidated)
	}
	if _, err := s.ValidateCredential(old.CredentialID); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("old credential was restored by repeated validation: %v", err)
	}
}

func TestNewEpochCredentialValidAfterSwitch(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	old := mustIssueCredential(t, s, "suite-a")
	mustRequestReset(t, s, "task-1")
	mustClean(t, s, "task-1")
	mustSwitch(t, s, "task-1")
	fresh := mustIssueCredential(t, s, "suite-b")
	if fresh.Epoch != 2 {
		t.Fatalf("new credential epoch = %d, want 2", fresh.Epoch)
	}
	check, err := s.ValidateCredential(fresh.CredentialID)
	if err != nil {
		t.Fatalf("ValidateCredential new credential error: %v", err)
	}
	if !check.Valid || check.Epoch != 2 {
		t.Fatalf("new credential check = %+v, want valid epoch 2", check)
	}
	if _, err := s.ValidateCredential(old.CredentialID); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("old credential validation error = %v, want %v", err, impl.ErrCredentialRevoked)
	}
}

func TestFailedResetRollsBackToOriginalEpoch(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	old := mustIssueCredential(t, s, "suite-a")
	mustRequestReset(t, s, "task-1")
	mustClean(t, s, "task-1")
	failed, err := s.RollbackReset("task-1", "cleanup-failed")
	if err != nil {
		t.Fatalf("RollbackReset error: %v", err)
	}
	if failed.State != impl.ResetStateFailedRolledBack || failed.Reason != "cleanup-failed" {
		t.Fatalf("rolled back task = %+v, want failed_rolled_back with reason", failed)
	}
	if failed.FromEpoch != 1 || failed.ToEpoch != 1 {
		t.Fatalf("rolled back epochs = %d->%d, want 1->1", failed.FromEpoch, failed.ToEpoch)
	}
	epoch := s.CurrentEpoch()
	if epoch.Epoch != 1 || epoch.State != impl.EnvStateAvailable {
		t.Fatalf("epoch after rollback = %+v, want epoch 1 available", epoch)
	}
	if check, err := s.ValidateCredential(old.CredentialID); err != nil || !check.Valid {
		t.Fatalf("old credential after rollback = %+v err=%v, want valid", check, err)
	}
	if revoked := s.RevokedCredentials(1); len(revoked) != 0 {
		t.Fatalf("rollback invalidated credentials: %+v", revoked)
	}
	if _, err := s.RequestReset(resetScope("task-2")); err != nil {
		t.Fatalf("RequestReset after rollback error: %v", err)
	}
}

func TestProductionCredentialInScopeRejectedAtAcceptance(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	prod, err := s.RegisterProductionCredential("prod-key")
	if err != nil {
		t.Fatalf("RegisterProductionCredential error: %v", err)
	}
	if prod.Class != impl.CredentialClassProduction || prod.State != impl.CredentialStateValid {
		t.Fatalf("production credential = %+v, want production class valid", prod)
	}
	mustIssueCredential(t, s, "suite-a")
	scope := resetScope("task-bad")
	scope.CredentialIDs = []string{"prod-key"}
	if err := s.IsolationCheck(scope); !errors.Is(err, impl.ErrProductionInScope) {
		t.Fatalf("IsolationCheck error = %v, want %v", err, impl.ErrProductionInScope)
	}
	if _, err := s.RequestReset(scope); !errors.Is(err, impl.ErrProductionInScope) {
		t.Fatalf("RequestReset with production credential error = %v, want %v", err, impl.ErrProductionInScope)
	}
	if _, ok := s.ResetTask("task-bad"); ok {
		t.Fatalf("reset task was accepted despite production credential in scope")
	}
	epoch := s.CurrentEpoch()
	if epoch.Epoch != 1 || epoch.State != impl.EnvStateAvailable {
		t.Fatalf("epoch after rejected reset = %+v, want epoch 1 available", epoch)
	}
}

func TestProductionResourceInScopeRejectedAtAcceptance(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	if err := s.RegisterProductionResource("prod-db"); err != nil {
		t.Fatalf("RegisterProductionResource error: %v", err)
	}
	scope := resetScope("task-bad")
	scope.ResourceIDs = append(scope.ResourceIDs, "prod-db")
	if _, err := s.RequestReset(scope); !errors.Is(err, impl.ErrProductionInScope) {
		t.Fatalf("RequestReset with production resource error = %v, want %v", err, impl.ErrProductionInScope)
	}
	if _, ok := s.ResetTask("task-bad"); ok {
		t.Fatalf("reset task was accepted despite production resource in scope")
	}
	cleanScope := resetScope("task-good")
	if err := s.IsolationCheck(cleanScope); err != nil {
		t.Fatalf("IsolationCheck on clean scope error: %v", err)
	}
}

func TestProductionCredentialRemainsValidDuringReset(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	if _, err := s.RegisterProductionCredential("prod-key"); err != nil {
		t.Fatalf("RegisterProductionCredential error: %v", err)
	}
	mustIssueCredential(t, s, "suite-a")
	mustRequestReset(t, s, "task-1")
	check, err := s.ValidateCredential("prod-key")
	if err != nil {
		t.Fatalf("ValidateCredential production during reset error: %v", err)
	}
	if !check.Valid || check.Class != impl.CredentialClassProduction {
		t.Fatalf("production credential during reset = %+v, want valid production", check)
	}
	if _, err := s.RollbackReset("task-1", "aborted"); err != nil {
		t.Fatalf("RollbackReset error: %v", err)
	}
	if check, err := s.ValidateCredential("prod-key"); err != nil || !check.Valid {
		t.Fatalf("production credential after rollback = %+v err=%v, want valid", check, err)
	}
}

func TestResetStepsRequireOrder(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	mustRequestReset(t, s, "task-1")
	if _, err := s.SwitchEpoch("task-1"); !errors.Is(err, impl.ErrResetState) {
		t.Fatalf("SwitchEpoch before clean error = %v, want %v", err, impl.ErrResetState)
	}
	report := mustClean(t, s, "task-1")
	if report.CleanedResources != 2 {
		t.Fatalf("cleaned resource count = %d, want 2", report.CleanedResources)
	}
	if _, err := s.CleanEnvironment("task-1"); !errors.Is(err, impl.ErrResetState) {
		t.Fatalf("second CleanEnvironment error = %v, want %v", err, impl.ErrResetState)
	}
	mustSwitch(t, s, "task-1")
	if _, err := s.RollbackReset("task-1", "late"); !errors.Is(err, impl.ErrResetState) {
		t.Fatalf("RollbackReset after switch error = %v, want %v", err, impl.ErrResetState)
	}
}

func TestUnknownCredentialRejected(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	if _, err := s.ValidateCredential("missing-key"); !errors.Is(err, impl.ErrCredentialUnknown) {
		t.Fatalf("ValidateCredential unknown error = %v, want %v", err, impl.ErrCredentialUnknown)
	}
	if _, err := s.RegisterProductionCredential(""); !errors.Is(err, impl.ErrInvalidCredentialID) {
		t.Fatalf("RegisterProductionCredential empty error = %v, want %v", err, impl.ErrInvalidCredentialID)
	}
	if err := s.RegisterProductionResource(""); !errors.Is(err, impl.ErrInvalidResourceID) {
		t.Fatalf("RegisterProductionResource empty error = %v, want %v", err, impl.ErrInvalidResourceID)
	}
}

func TestRevokedCredentialsListedPerEpoch(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	first := mustIssueCredential(t, s, "suite-a")
	second := mustIssueCredential(t, s, "suite-b")
	mustRequestReset(t, s, "task-1")
	mustClean(t, s, "task-1")
	mustSwitch(t, s, "task-1")

	revoked := s.RevokedCredentials(1)
	if len(revoked) != 2 {
		t.Fatalf("revoked credential count = %d, want 2", len(revoked))
	}
	ids := map[string]bool{}
	for _, credential := range revoked {
		ids[credential.CredentialID] = true
		if credential.State != impl.CredentialStateInvalidated || credential.Epoch != 1 {
			t.Fatalf("revoked credential = %+v, want epoch 1 invalidated", credential)
		}
	}
	if !ids[first.CredentialID] || !ids[second.CredentialID] {
		t.Fatalf("revoked credentials = %v, want both old credentials", ids)
	}
	fresh := mustIssueCredential(t, s, "suite-c")
	if revoked := s.RevokedCredentials(2); len(revoked) != 0 {
		t.Fatalf("new epoch revoked credentials = %+v, want none", revoked)
	}
	if check, err := s.ValidateCredential(fresh.CredentialID); err != nil || !check.Valid {
		t.Fatalf("fresh credential check = %+v err=%v, want valid", check, err)
	}
	if _, err := s.ValidateCredential(second.CredentialID); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("old credential validation error = %v, want %v", err, impl.ErrCredentialRevoked)
	}
}

func TestFixtureSnapshotIsReadOnlyPerEpoch(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	mustIssueCredential(t, s, "suite-a")
	fixture, err := s.CaptureFixture("orders")
	if err != nil {
		t.Fatalf("CaptureFixture error: %v", err)
	}
	if fixture.Epoch != 1 || !fixture.ReadOnly {
		t.Fatalf("fixture = %+v, want epoch 1 read only", fixture)
	}
	if fixtures := s.Fixtures(1); len(fixtures) != 1 {
		t.Fatalf("epoch 1 fixture count = %d, want 1", len(fixtures))
	}
	mustRequestReset(t, s, "task-1")
	mustClean(t, s, "task-1")
	mustSwitch(t, s, "task-1")
	second, err := s.CaptureFixture("orders")
	if err != nil {
		t.Fatalf("CaptureFixture after switch error: %v", err)
	}
	if second.Epoch != 2 || !second.ReadOnly {
		t.Fatalf("fixture after switch = %+v, want epoch 2 read only", second)
	}
	if fixtures := s.Fixtures(2); len(fixtures) != 1 || fixtures[0].Name != "orders" {
		t.Fatalf("epoch 2 fixtures = %+v, want one orders snapshot", fixtures)
	}
}

func TestSnapshotRestoreKeepsEpochCredentialsAndTasks(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	old := mustIssueCredential(t, s, "suite-a")
	mustRequestReset(t, s, "task-1")
	mustClean(t, s, "task-1")
	mustSwitch(t, s, "task-1")
	fresh := mustIssueCredential(t, s, "suite-b")
	if _, err := s.CaptureFixture("orders"); err != nil {
		t.Fatalf("CaptureFixture error: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot error: %v", err)
	}

	restored := newSandbox(t)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore error: %v", err)
	}
	epoch := restored.CurrentEpoch()
	if epoch.Epoch != 2 || epoch.State != impl.EnvStateAvailable {
		t.Fatalf("restored epoch = %+v, want epoch 2 available", epoch)
	}
	if check, err := restored.ValidateCredential(fresh.CredentialID); err != nil || !check.Valid {
		t.Fatalf("restored new credential = %+v err=%v, want valid", check, err)
	}
	if _, err := restored.ValidateCredential(old.CredentialID); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("restored old credential error = %v, want %v", err, impl.ErrCredentialRevoked)
	}
	if task, ok := restored.ResetTask("task-1"); !ok || task.State != impl.ResetStateSwitched {
		t.Fatalf("restored task = %+v ok=%v, want switched", task, ok)
	}
	if revoked := restored.RevokedCredentials(1); len(revoked) != 1 {
		t.Fatalf("restored revoked count = %d, want 1", len(revoked))
	}
	if fixtures := restored.Fixtures(2); len(fixtures) != 1 {
		t.Fatalf("restored fixture count = %d, want 1", len(fixtures))
	}
}

func TestRestoreRejectsCorruptSnapshot(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	credential := mustIssueCredential(t, s, "suite-a")
	if err := s.Restore([]byte("not-a-sandbox-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("Restore corrupt error = %v, want %v", err, impl.ErrBadSnapshot)
	}
	if check, err := s.ValidateCredential(credential.CredentialID); err != nil || !check.Valid {
		t.Fatalf("credential after rejected restore = %+v err=%v, want valid", check, err)
	}
	if epoch := s.CurrentEpoch(); epoch.Epoch != 1 || epoch.State != impl.EnvStateAvailable {
		t.Fatalf("epoch after rejected restore = %+v, want epoch 1 available", epoch)
	}
}

func TestConcurrentResetRequestsSingleAcceptance(t *testing.T) {
	s := newSandbox(t)
	s.SetNow(sandboxBase)
	mustIssueCredential(t, s, "suite-a")

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	accepted := 0
	inProgress := 0
	other := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_, err := s.RequestReset(resetScope(fmt.Sprintf("task-%d", n)))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				accepted++
			case errors.Is(err, impl.ErrResetInProgress):
				inProgress++
			default:
				other++
			}
		}(i)
	}
	wg.Wait()

	if accepted != 1 || inProgress != workers-1 || other != 0 {
		t.Fatalf("concurrent reset outcomes: accepted=%d in_progress=%d other=%d, want 1/%d/0", accepted, inProgress, other, workers-1)
	}
	epoch := s.CurrentEpoch()
	if epoch.Epoch != 1 || epoch.State != impl.EnvStateResetting {
		t.Fatalf("epoch after concurrent requests = %+v, want epoch 1 resetting", epoch)
	}
	stored := 0
	for i := 0; i < workers; i++ {
		if _, ok := s.ResetTask(fmt.Sprintf("task-%d", i)); ok {
			stored++
		}
	}
	if stored != 1 {
		t.Fatalf("stored reset task count = %d, want 1", stored)
	}
}
