package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-integration-02"
)

func installToRetention(t *testing.T, m *impl.IntegrationInstallUninstall, installID string) (string, string) {
	t.Helper()
	installed, err := m.Install(installID, "tenant-1")
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if _, err := m.BeginUninstall(installID, 100); err != nil {
		t.Fatalf("BeginUninstall returned error: %v", err)
	}
	if err := m.Freeze(installID); err != nil {
		t.Fatalf("Freeze returned error: %v", err)
	}
	reclaimed, err := m.ReclaimCredentials(installID)
	if err != nil {
		t.Fatalf("ReclaimCredentials returned error: %v", err)
	}
	if len(reclaimed.Credentials) != 1 {
		t.Fatalf("reclaimed credentials = %v, want 1", reclaimed.Credentials)
	}
	return installed.Credential, reclaimed.Credentials[0]
}

func TestInstallEffectiveWithCredential(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installed, err := m.Install("install-1", "tenant-1")
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if installed.Status != impl.InstallEffective {
		t.Fatalf("installation status = %q, want %q", installed.Status, impl.InstallEffective)
	}
	if installed.Credential == "" {
		t.Fatalf("installation credential is empty")
	}
	if installed.TenantID != "tenant-1" {
		t.Fatalf("installation tenant = %q, want tenant-1", installed.TenantID)
	}
}

func TestCallRejectsWrongCredential(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installed, err := m.Install("install-1", "tenant-1")
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if err := m.CallWithCredential("install-1", "wrong-credential"); !errors.Is(err, impl.ErrCredentialRejected) {
		t.Fatalf("wrong credential error = %v, want ErrCredentialRejected", err)
	}
	if err := m.CallWithCredential("install-1", installed.Credential); err != nil {
		t.Fatalf("valid credential returned error: %v", err)
	}
}

func TestUninstallAcceptRejectsOldCredential(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installed, err := m.Install("install-1", "tenant-1")
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if _, err := m.BeginUninstall("install-1", 100); err != nil {
		t.Fatalf("BeginUninstall returned error: %v", err)
	}
	if err := m.CallWithCredential("install-1", installed.Credential); !errors.Is(err, impl.ErrCredentialRejected) {
		t.Fatalf("credential call after uninstall accept error = %v, want ErrCredentialRejected", err)
	}
	status, err := m.InstallationStatus("install-1")
	if err != nil {
		t.Fatalf("InstallationStatus returned error: %v", err)
	}
	if status != impl.InstallUninstalling {
		t.Fatalf("installation status = %q, want %q", status, impl.InstallUninstalling)
	}
}

func TestFreezeRequiresUninstall(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	if _, err := m.Install("install-1", "tenant-1"); err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if err := m.Freeze("install-1"); !errors.Is(err, impl.ErrInvalidStage) {
		t.Fatalf("Freeze before uninstall error = %v, want ErrInvalidStage", err)
	}
	if _, err := m.BeginUninstall("install-1", 100); err != nil {
		t.Fatalf("BeginUninstall returned error: %v", err)
	}
	if err := m.Freeze("install-1"); err != nil {
		t.Fatalf("Freeze returned error: %v", err)
	}
	status, err := m.InstallationStatus("install-1")
	if err != nil {
		t.Fatalf("InstallationStatus returned error: %v", err)
	}
	if status != impl.InstallDisabled {
		t.Fatalf("freeze status = %q, want %q", status, impl.InstallDisabled)
	}
}

func TestReclaimRequiresFreeze(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installed, err := m.Install("install-1", "tenant-1")
	if err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if _, err := m.BeginUninstall("install-1", 100); err != nil {
		t.Fatalf("BeginUninstall returned error: %v", err)
	}
	if _, err := m.ReclaimCredentials("install-1"); !errors.Is(err, impl.ErrInvalidStage) {
		t.Fatalf("reclaim before freeze error = %v, want ErrInvalidStage", err)
	}
	if err := m.Freeze("install-1"); err != nil {
		t.Fatalf("Freeze returned error: %v", err)
	}
	result, err := m.ReclaimCredentials("install-1")
	if err != nil {
		t.Fatalf("ReclaimCredentials returned error: %v", err)
	}
	if len(result.Credentials) != 1 || result.Credentials[0] != installed.Credential {
		t.Fatalf("reclaimed credentials = %v, want the issued credential", result.Credentials)
	}
	if result.Status != impl.InstallRetention {
		t.Fatalf("reclaim status = %q, want %q", result.Status, impl.InstallRetention)
	}
}

func TestReclaimedCredentialRejected(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	oldCredential, _ := installToRetention(t, m, "install-1")
	if err := m.CallWithCredential("install-1", oldCredential); !errors.Is(err, impl.ErrCredentialRejected) {
		t.Fatalf("reclaimed credential error = %v, want ErrCredentialRejected", err)
	}
}

func TestDrainEventsRecordsDrained(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installToRetention(t, m, "install-1")
	result, err := m.DrainEvents("install-1", []string{"ev-1", "ev-2"})
	if err != nil {
		t.Fatalf("DrainEvents returned error: %v", err)
	}
	if len(result.Drained) != 2 || len(result.Pending) != 0 {
		t.Fatalf("drain result = %+v, want 2 drained and none pending", result)
	}
}

func TestAdjudicateBeforeDeadlineRejected(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installToRetention(t, m, "install-1")
	if _, err := m.DrainEvents("install-1", []string{"ev-1"}); err != nil {
		t.Fatalf("DrainEvents returned error: %v", err)
	}
	if _, err := m.AdjudicateDrainDeadline("install-1", 104); !errors.Is(err, impl.ErrDrainDeadlineNotReached) {
		t.Fatalf("adjudicate before deadline error = %v, want ErrDrainDeadlineNotReached", err)
	}
}

func TestAdjudicateAfterDeadlineClearsDrainedEvents(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installToRetention(t, m, "install-1")
	if _, err := m.DrainEvents("install-1", []string{"ev-1"}); err != nil {
		t.Fatalf("DrainEvents returned error: %v", err)
	}
	result, err := m.AdjudicateDrainDeadline("install-1", 106)
	if err != nil {
		t.Fatalf("AdjudicateDrainDeadline returned error: %v", err)
	}
	if !result.Cleared {
		t.Fatalf("adjudication did not clear the drain stage: %+v", result)
	}
	if len(result.Discarded) != 0 {
		t.Fatalf("discarded events = %v, want none because ev-1 was already drained", result.Discarded)
	}
	if len(result.Drained) != 1 || result.Drained[0] != "ev-1" {
		t.Fatalf("drained events = %v, want [ev-1]", result.Drained)
	}
}

func TestPurgeBeforeRetentionRejected(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installToRetention(t, m, "install-1")
	if _, err := m.Purge("install-1", 129); !errors.Is(err, impl.ErrPurgeBeforeRetention) {
		t.Fatalf("purge before retention error = %v, want ErrPurgeBeforeRetention", err)
	}
}

func TestReinstallWithinRetentionKeepsIdentity(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	oldCredential, _ := installToRetention(t, m, "install-1")
	result, err := m.Reinstall("install-1", 110)
	if err != nil {
		t.Fatalf("Reinstall returned error: %v", err)
	}
	if result.Status != impl.InstallEffective || !result.RestoredIdentity {
		t.Fatalf("reinstall result = %+v, want effective with identity restored", result)
	}
	if result.Credential == "" || result.Credential == oldCredential {
		t.Fatalf("reinstall credential = %q, want a new non-empty credential", result.Credential)
	}
	if err := m.CallWithCredential("install-1", oldCredential); !errors.Is(err, impl.ErrCredentialRejected) {
		t.Fatalf("old credential after reinstall error = %v, want ErrCredentialRejected", err)
	}
	if err := m.CallWithCredential("install-1", result.Credential); err != nil {
		t.Fatalf("new credential after reinstall returned error: %v", err)
	}
}

func TestReinstallAfterRetentionRejected(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installToRetention(t, m, "install-1")
	if _, err := m.Reinstall("install-1", 131); !errors.Is(err, impl.ErrRetentionExpired) {
		t.Fatalf("reinstall after retention error = %v, want ErrRetentionExpired", err)
	}
}

func TestPurgeAfterRetentionTerminal(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	oldCredential, _ := installToRetention(t, m, "install-1")
	result, err := m.Purge("install-1", 130)
	if err != nil {
		t.Fatalf("Purge returned error: %v", err)
	}
	if result.Status != impl.InstallPurged {
		t.Fatalf("purge status = %q, want %q", result.Status, impl.InstallPurged)
	}
	if err := m.CallWithCredential("install-1", oldCredential); !errors.Is(err, impl.ErrCredentialRejected) {
		t.Fatalf("credential call after purge error = %v, want ErrCredentialRejected", err)
	}
	if _, err := m.Reinstall("install-1", 131); !errors.Is(err, impl.ErrReinstallAfterPurge) {
		t.Fatalf("reinstall after purge error = %v, want ErrReinstallAfterPurge", err)
	}
}

func TestStageReceiptTracksProgress(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	if _, err := m.Install("install-1", "tenant-1"); err != nil {
		t.Fatalf("Install returned error: %v", err)
	}
	if _, err := m.BeginUninstall("install-1", 100); err != nil {
		t.Fatalf("BeginUninstall returned error: %v", err)
	}
	if err := m.Freeze("install-1"); err != nil {
		t.Fatalf("Freeze returned error: %v", err)
	}
	if _, err := m.ReclaimCredentials("install-1"); err != nil {
		t.Fatalf("ReclaimCredentials returned error: %v", err)
	}
	receipt, err := m.StageReceipt("install-1")
	if err != nil {
		t.Fatalf("StageReceipt returned error: %v", err)
	}
	if receipt.Stage != impl.InstallRetention {
		t.Fatalf("stage receipt = %q, want %q", receipt.Stage, impl.InstallRetention)
	}
	if len(receipt.History) < 2 {
		t.Fatalf("stage history = %v, want at least 2 entries", receipt.History)
	}
}

func TestConcurrentReinstallAndPurgeSingleWinner(t *testing.T) {
	m := impl.NewIntegrationInstallUninstall(30, 5)
	installToRetention(t, m, "install-1")
	errs := make([]error, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = m.Reinstall("install-1", 110)
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = m.Purge("install-1", 130)
	}()
	wg.Wait()
	success := 0
	for _, err := range errs {
		if err == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("concurrent reinstall/purge succeeded %d times, want exactly 1 (errors: %v)", success, errs)
	}
	status, err := m.InstallationStatus("install-1")
	if err != nil {
		t.Fatalf("InstallationStatus returned error: %v", err)
	}
	if status != impl.InstallEffective && status != impl.InstallPurged {
		t.Fatalf("final installation status = %q, want effective or purged", status)
	}
}
