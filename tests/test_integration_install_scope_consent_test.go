package task

import (
	"errors"
	"sort"
	"sync"
	"testing"

	impl "gsb/batch55-go-app-integration-01"
)

func sameScopes(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	left := append([]string(nil), got...)
	right := append([]string(nil), want...)
	sort.Strings(left)
	sort.Strings(right)
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func mustPublish(t *testing.T, i *impl.IntegrationInstallScopeConsent, version int, scopes ...string) impl.ScopeSet {
	t.Helper()
	set, err := i.PublishScopeSet(version, scopes)
	if err != nil {
		t.Fatalf("PublishScopeSet(%d,%v) failed: %v", version, scopes, err)
	}
	return set
}

func mustRegisterInstall(t *testing.T, i *impl.IntegrationInstallScopeConsent, installID, appID, tenantID string, version int) impl.Install {
	t.Helper()
	install, err := i.RegisterInstall(installID, appID, tenantID, version)
	if err != nil {
		t.Fatalf("RegisterInstall(%q,%q,%q,%d) failed: %v", installID, appID, tenantID, version, err)
	}
	return install
}

func mustUpgradeInstall(t *testing.T, i *impl.IntegrationInstallScopeConsent, installID string, version int) {
	t.Helper()
	if err := i.UpgradeInstall(installID, version); err != nil {
		t.Fatalf("UpgradeInstall(%q,%d) failed: %v", installID, version, err)
	}
}

func mustConsent(t *testing.T, i *impl.IntegrationInstallScopeConsent, installID string) {
	t.Helper()
	if err := i.Consent(installID); err != nil {
		t.Fatalf("Consent(%q) failed: %v", installID, err)
	}
}

func mustIssueCredential(t *testing.T, i *impl.IntegrationInstallScopeConsent, installID string) impl.Credential {
	t.Helper()
	credential, err := i.IssueCredential(installID)
	if err != nil {
		t.Fatalf("IssueCredential(%q) failed: %v", installID, err)
	}
	return credential
}

func TestPublishScopeSetAppendsOnly(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	first := mustPublish(t, i, 1, "write", "read")
	if first.Version != 1 || !sameScopes(first.Scopes, []string{"read", "write"}) {
		t.Fatalf("first scope set = %+v", first)
	}
	mustPublish(t, i, 2, "read", "write", "admin")
	if _, err := i.PublishScopeSet(1, []string{"read"}); !errors.Is(err, impl.ErrScopeSetVersion) {
		t.Fatalf("duplicate version error = %v, want ErrScopeSetVersion", err)
	}
	stored, ok := i.ScopeSet(2)
	if !ok || !sameScopes(stored.Scopes, []string{"admin", "read", "write"}) {
		t.Fatalf("stored scope set = %+v, %v", stored, ok)
	}
	if _, ok := i.ScopeSet(9); ok {
		t.Fatalf("unknown scope set reported present")
	}
}

func TestPublishRejectsInvalidScopes(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	if _, err := i.PublishScopeSet(0, []string{"read"}); !errors.Is(err, impl.ErrInvalidScopeSet) {
		t.Fatalf("zero version error = %v, want ErrInvalidScopeSet", err)
	}
	if _, err := i.PublishScopeSet(1, nil); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("empty scopes error = %v, want ErrInvalidScope", err)
	}
	if _, err := i.PublishScopeSet(1, []string{"read", ""}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("blank scope error = %v, want ErrInvalidScope", err)
	}
	if _, err := i.PublishScopeSet(1, []string{"read", "read"}); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("duplicate scope error = %v, want ErrInvalidScope", err)
	}
}

func TestRegisterInstallStartsActive(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	install := mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	if install.State != impl.InstallStateActive || install.ScopeSetVersion != 1 || install.PendingVersion != 0 {
		t.Fatalf("install = %+v", install)
	}
	if !sameScopes(install.GrantedScopes, []string{"read", "write"}) {
		t.Fatalf("granted scopes = %+v", install.GrantedScopes)
	}
	if _, err := i.RegisterInstall("ins-2", "app-calendar", "tenant-a", 9); !errors.Is(err, impl.ErrScopeSetNotFound) {
		t.Fatalf("unknown scope set error = %v, want ErrScopeSetNotFound", err)
	}
	if _, err := i.RegisterInstall("ins-1", "app-calendar", "tenant-b", 1); !errors.Is(err, impl.ErrInstallExists) {
		t.Fatalf("duplicate install error = %v, want ErrInstallExists", err)
	}
	if _, err := i.RegisterInstall("", "app-calendar", "tenant-a", 1); !errors.Is(err, impl.ErrInvalidInstall) {
		t.Fatalf("empty install id error = %v, want ErrInvalidInstall", err)
	}
}

func TestIssueCredentialUsesGrantedScopes(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	credential := mustIssueCredential(t, i, "ins-1")
	if credential.InstallID != "ins-1" || credential.State != impl.CredentialStateActive {
		t.Fatalf("credential = %+v", credential)
	}
	if !sameScopes(credential.Scopes, []string{"read", "write"}) {
		t.Fatalf("credential scopes = %+v", credential.Scopes)
	}
	resolved, err := i.ResolveCredential(credential.ID)
	if err != nil || resolved.State != impl.CredentialStateActive || !sameScopes(resolved.Scopes, []string{"read", "write"}) {
		t.Fatalf("resolved credential = %+v, %v", resolved, err)
	}
	if _, err := i.ResolveCredential("missing"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown credential error = %v, want ErrCredentialNotFound", err)
	}
}

func TestUpgradeWithAddedScopeWaitsForConsent(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	mustPublish(t, i, 2, "read", "write", "admin")
	mustUpgradeInstall(t, i, "ins-1", 2)
	install, ok := i.Install("ins-1")
	if !ok || install.State != impl.InstallStatePendingConsent || install.PendingVersion != 2 {
		t.Fatalf("install after upgrade = %+v, %v", install, ok)
	}
	if !sameScopes(install.PendingScopes, []string{"admin"}) {
		t.Fatalf("pending scopes = %+v", install.PendingScopes)
	}
	diff, err := i.ScopeDiff("ins-1")
	if err != nil {
		t.Fatalf("ScopeDiff failed: %v", err)
	}
	if !sameScopes(diff.Added, []string{"admin"}) || len(diff.Removed) != 0 || !sameScopes(diff.Unchanged, []string{"read", "write"}) {
		t.Fatalf("scope diff = %+v", diff)
	}
}

func TestPendingConsentDoesNotIssueNewScope(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	mustPublish(t, i, 2, "read", "write", "admin")
	mustUpgradeInstall(t, i, "ins-1", 2)
	credential := mustIssueCredential(t, i, "ins-1")
	if !sameScopes(credential.Scopes, []string{"read", "write"}) {
		t.Fatalf("pending credential scopes = %+v, want old scopes only", credential.Scopes)
	}
	resolved, err := i.ResolveCredential(credential.ID)
	if err != nil || !sameScopes(resolved.Scopes, []string{"read", "write"}) {
		t.Fatalf("resolved pending credential = %+v, %v", resolved, err)
	}
}

func TestConsentAppliesAddedScopes(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	oldCredential := mustIssueCredential(t, i, "ins-1")
	mustPublish(t, i, 2, "read", "write", "admin")
	mustUpgradeInstall(t, i, "ins-1", 2)
	mustConsent(t, i, "ins-1")
	install, ok := i.Install("ins-1")
	if !ok || install.State != impl.InstallStateActive || install.ScopeSetVersion != 2 || len(install.PendingScopes) != 0 {
		t.Fatalf("install after consent = %+v, %v", install, ok)
	}
	newCredential := mustIssueCredential(t, i, "ins-1")
	if !sameScopes(newCredential.Scopes, []string{"admin", "read", "write"}) {
		t.Fatalf("new credential scopes = %+v", newCredential.Scopes)
	}
	resolved, err := i.ResolveCredential(oldCredential.ID)
	if err != nil || !sameScopes(resolved.Scopes, []string{"read", "write"}) {
		t.Fatalf("old credential after consent = %+v, %v", resolved, err)
	}
}

func TestRejectKeepsInstallWithOldScopes(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	mustPublish(t, i, 2, "read", "write", "admin")
	mustUpgradeInstall(t, i, "ins-1", 2)
	if err := i.Reject("ins-1"); err != nil {
		t.Fatalf("Reject failed: %v", err)
	}
	install, ok := i.Install("ins-1")
	if !ok || install.State != impl.InstallStateRejected || len(install.PendingScopes) != 0 {
		t.Fatalf("install after reject = %+v, %v", install, ok)
	}
	credential := mustIssueCredential(t, i, "ins-1")
	if !sameScopes(credential.Scopes, []string{"read", "write"}) {
		t.Fatalf("scopes after reject = %+v, want old scopes", credential.Scopes)
	}
}

func TestConsentIsSerialized(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	mustPublish(t, i, 2, "read", "write", "admin")
	mustUpgradeInstall(t, i, "ins-1", 2)
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for n := 0; n < workers; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- i.Consent("ins-1")
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Consent error = %v", err)
		}
	}
	install, ok := i.Install("ins-1")
	if !ok || install.State != impl.InstallStateActive || len(install.PendingScopes) != 0 {
		t.Fatalf("install after concurrent consent = %+v, %v", install, ok)
	}
	credential := mustIssueCredential(t, i, "ins-1")
	if !sameScopes(credential.Scopes, []string{"admin", "read", "write"}) {
		t.Fatalf("credential after concurrent consent = %+v", credential.Scopes)
	}
}

func TestNarrowScopesDegradesExistingCredential(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	mustPublish(t, i, 2, "read", "write", "admin")
	mustUpgradeInstall(t, i, "ins-1", 2)
	mustConsent(t, i, "ins-1")
	credential := mustIssueCredential(t, i, "ins-1")
	if err := i.NarrowScopes("ins-1", []string{"admin"}); err != nil {
		t.Fatalf("NarrowScopes failed: %v", err)
	}
	resolved, err := i.ResolveCredential(credential.ID)
	if err != nil {
		t.Fatalf("ResolveCredential failed: %v", err)
	}
	if resolved.State != impl.CredentialStateDowngraded {
		t.Fatalf("resolved state = %q, want %q", resolved.State, impl.CredentialStateDowngraded)
	}
	if !sameScopes(resolved.Scopes, []string{"read", "write"}) {
		t.Fatalf("resolved scopes = %+v, want read and write", resolved.Scopes)
	}
	fresh := mustIssueCredential(t, i, "ins-1")
	if !sameScopes(fresh.Scopes, []string{"read", "write"}) {
		t.Fatalf("fresh credential scopes = %+v", fresh.Scopes)
	}
}

func TestNarrowRejectsUngrantedScope(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	if err := i.NarrowScopes("ins-1", []string{"billing"}); !errors.Is(err, impl.ErrScopeNotGranted) {
		t.Fatalf("ungranted narrow error = %v, want ErrScopeNotGranted", err)
	}
	if err := i.NarrowScopes("ins-1", nil); !errors.Is(err, impl.ErrInvalidScope) {
		t.Fatalf("empty narrow error = %v, want ErrInvalidScope", err)
	}
	credential := mustIssueCredential(t, i, "ins-1")
	if !sameScopes(credential.Scopes, []string{"read", "write"}) {
		t.Fatalf("scopes after rejected narrow = %+v", credential.Scopes)
	}
}

func TestUpgradeRemovalTakesEffectImmediately(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	credential := mustIssueCredential(t, i, "ins-1")
	mustPublish(t, i, 2, "read")
	mustUpgradeInstall(t, i, "ins-1", 2)
	install, ok := i.Install("ins-1")
	if !ok || install.State != impl.InstallStateActive || install.ScopeSetVersion != 2 {
		t.Fatalf("install after removal upgrade = %+v, %v", install, ok)
	}
	if !sameScopes(install.GrantedScopes, []string{"read"}) {
		t.Fatalf("granted scopes after removal = %+v", install.GrantedScopes)
	}
	resolved, err := i.ResolveCredential(credential.ID)
	if err != nil || resolved.State != impl.CredentialStateDowngraded || !sameScopes(resolved.Scopes, []string{"read"}) {
		t.Fatalf("credential after removal = %+v, %v", resolved, err)
	}
}

func TestUpgradeAddAndRemoveTogether(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read", "write")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	credential := mustIssueCredential(t, i, "ins-1")
	mustPublish(t, i, 2, "read", "admin")
	mustUpgradeInstall(t, i, "ins-1", 2)
	install, ok := i.Install("ins-1")
	if !ok || install.State != impl.InstallStatePendingConsent {
		t.Fatalf("install after mixed upgrade = %+v, %v", install, ok)
	}
	if !sameScopes(install.GrantedScopes, []string{"read"}) {
		t.Fatalf("granted scopes = %+v, want write removed immediately", install.GrantedScopes)
	}
	if !sameScopes(install.PendingScopes, []string{"admin"}) {
		t.Fatalf("pending scopes = %+v", install.PendingScopes)
	}
	diff, err := i.ScopeDiff("ins-1")
	if err != nil || !sameScopes(diff.Added, []string{"admin"}) || !sameScopes(diff.Removed, []string{"write"}) {
		t.Fatalf("scope diff = %+v, %v", diff, err)
	}
	resolved, err := i.ResolveCredential(credential.ID)
	if err != nil || !sameScopes(resolved.Scopes, []string{"read"}) {
		t.Fatalf("credential after mixed upgrade = %+v, %v", resolved, err)
	}
}

func TestUninstallInvalidatesCredentials(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	credential := mustIssueCredential(t, i, "ins-1")
	if err := i.Uninstall("ins-1"); err != nil {
		t.Fatalf("Uninstall failed: %v", err)
	}
	install, ok := i.Install("ins-1")
	if !ok || install.State != impl.InstallStateUninstalled {
		t.Fatalf("install after uninstall = %+v, %v", install, ok)
	}
	if _, err := i.IssueCredential("ins-1"); !errors.Is(err, impl.ErrInstallUninstalled) {
		t.Fatalf("issue after uninstall error = %v, want ErrInstallUninstalled", err)
	}
	if _, err := i.ResolveCredential(credential.ID); !errors.Is(err, impl.ErrInstallUninstalled) {
		t.Fatalf("resolve after uninstall error = %v, want ErrInstallUninstalled", err)
	}
}

func TestCredentialsListedPerInstall(t *testing.T) {
	i := impl.NewIntegrationInstallScopeConsent()
	mustPublish(t, i, 1, "read")
	mustRegisterInstall(t, i, "ins-1", "app-calendar", "tenant-a", 1)
	first := mustIssueCredential(t, i, "ins-1")
	second := mustIssueCredential(t, i, "ins-1")
	if first.ID == second.ID {
		t.Fatalf("credential ids are equal: %q", first.ID)
	}
	list := i.Credentials("ins-1")
	if len(list) != 2 {
		t.Fatalf("credential list = %+v", list)
	}
	if list[0].ID != first.ID || list[1].ID != second.ID {
		t.Fatalf("credential order = %+v", list)
	}
}
