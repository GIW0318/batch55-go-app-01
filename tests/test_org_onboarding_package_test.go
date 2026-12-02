package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-08"
)

func mustNoError(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func effectiveDay() time.Time {
	return time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
}

func findOnboardingTask(tasks []impl.OnboardingTask, id string) (impl.OnboardingTask, bool) {
	for _, task := range tasks {
		if task.TaskID == id {
			return task, true
		}
	}
	return impl.OnboardingTask{}, false
}

func findGrant(grants []impl.Grant, key string) (impl.Grant, bool) {
	for _, grant := range grants {
		if grant.GrantKey == key {
			return grant, true
		}
	}
	return impl.Grant{}, false
}

func TestCreatePackageStartsCreated(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	pkg, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	if pkg.Status != impl.PackageCreated {
		t.Fatalf("package status = %q, want %q", pkg.Status, impl.PackageCreated)
	}
	if pkg.PersonID != "person-1" || !pkg.EffectiveAt.Equal(effectiveDay()) {
		t.Fatalf("package identity = %+v, want person-1 with effective day", pkg)
	}
	if pkg.Version != 1 {
		t.Fatalf("package version = %d, want 1", pkg.Version)
	}
}

func TestAddTaskMovesPackageToPreparing(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	pkg, ok := svc.Package("pkg-1")
	if !ok {
		t.Fatal("package pkg-1 missing")
	}
	if pkg.Status != impl.PackagePreparing {
		t.Fatalf("package status = %q, want %q", pkg.Status, impl.PackagePreparing)
	}
	task, ok := svc.Task("pkg-1", "account")
	if !ok {
		t.Fatal("task account missing")
	}
	if task.Status != impl.OnboardingPending || task.Layer != 0 {
		t.Fatalf("task = %+v, want pending at layer 0", task)
	}
}

func TestAddTaskRejectsUnknownDependency(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	err = svc.AddTask("pkg-1", "door", []string{"missing"}, true)
	if !errors.Is(err, impl.ErrDependencyNotFound) {
		t.Fatalf("unknown dependency error = %v, want ErrDependencyNotFound", err)
	}
}

func TestAddTaskRejectsDuplicateID(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	err = svc.AddTask("pkg-1", "account", nil, true)
	if !errors.Is(err, impl.ErrTaskExists) {
		t.Fatalf("duplicate task error = %v, want ErrTaskExists", err)
	}
}

func TestAddTaskComputesLayers(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	mustNoError(t, svc.AddTask("pkg-1", "door", []string{"account"}, true))
	mustNoError(t, svc.AddTask("pkg-1", "training", []string{"door"}, false))
	tasks := svc.Tasks("pkg-1")
	for id, wantLayer := range map[string]int{"account": 0, "door": 1, "training": 2} {
		task, ok := findOnboardingTask(tasks, id)
		if !ok {
			t.Fatalf("task %s missing", id)
		}
		if task.Layer != wantLayer {
			t.Fatalf("task %s layer = %d, want %d", id, task.Layer, wantLayer)
		}
	}
}

func TestExecuteRootTaskSucceeds(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	task, err := svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	if task.Status != impl.OnboardingSuccess {
		t.Fatalf("task status = %q, want %q", task.Status, impl.OnboardingSuccess)
	}
}

func TestExecuteTaskBeforeDependencyRejected(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	mustNoError(t, svc.AddTask("pkg-1", "door", []string{"account"}, true))
	_, err = svc.ExecuteTask("pkg-1", "door", false)
	if err == nil {
		t.Fatal("dependent task ran before its prerequisite")
	}
	task, ok := svc.Task("pkg-1", "door")
	if !ok {
		t.Fatal("door task missing")
	}
	if task.Status != impl.OnboardingPending {
		t.Fatalf("door task status = %q, want pending", task.Status)
	}
}

func TestDependencyFailureBlocksOnlyDownstream(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	mustNoError(t, svc.AddTask("pkg-1", "door", []string{"account"}, true))
	mustNoError(t, svc.AddTask("pkg-1", "training", nil, false))
	_, err = svc.ExecuteTask("pkg-1", "account", true)
	mustNoError(t, err)
	_, err = svc.ExecuteTask("pkg-1", "door", false)
	if !errors.Is(err, impl.ErrTaskBlocked) {
		t.Fatalf("blocked task error = %v, want ErrTaskBlocked", err)
	}
	door, ok := svc.Task("pkg-1", "door")
	if !ok {
		t.Fatal("door task missing")
	}
	if door.Status != impl.OnboardingBlocked {
		t.Fatalf("door task status = %q, want %q", door.Status, impl.OnboardingBlocked)
	}
	training, err := svc.ExecuteTask("pkg-1", "training", false)
	mustNoError(t, err)
	if training.Status != impl.OnboardingSuccess {
		t.Fatalf("independent training task status = %q, want success", training.Status)
	}
}

func TestExecuteTaskAfterDependencySucceeds(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	mustNoError(t, svc.AddTask("pkg-1", "door", []string{"account"}, true))
	_, err = svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	door, err := svc.ExecuteTask("pkg-1", "door", false)
	mustNoError(t, err)
	if door.Status != impl.OnboardingSuccess {
		t.Fatalf("dependent task status = %q, want success", door.Status)
	}
}

func TestGrantsStayPendingBeforeEffectiveDate(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	mustNoError(t, svc.DeclareGrant("pkg-1", "account", "mailbox"))
	_, err = svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	grants := svc.Grants("pkg-1")
	if len(grants) != 1 {
		t.Fatalf("grant count = %d, want 1", len(grants))
	}
	if grants[0].Status != impl.GrantPendingActivation {
		t.Fatalf("grant status before effective date = %q, want %q", grants[0].Status, impl.GrantPendingActivation)
	}
}

func TestActivateBeforeEffectiveDateRejected(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	mustNoError(t, svc.DeclareGrant("pkg-1", "account", "mailbox"))
	_, err = svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	_, err = svc.Activate("pkg-1", effectiveDay().Add(-time.Hour))
	if !errors.Is(err, impl.ErrNotEffectiveYet) {
		t.Fatalf("early activation error = %v, want ErrNotEffectiveYet", err)
	}
	pkg, ok := svc.Package("pkg-1")
	if !ok {
		t.Fatal("package pkg-1 missing")
	}
	if pkg.Status == impl.PackageActive {
		t.Fatal("package became active before effective date")
	}
	grant, ok := findGrant(svc.Grants("pkg-1"), "mailbox")
	if !ok {
		t.Fatal("mailbox grant missing")
	}
	if grant.Status != impl.GrantPendingActivation {
		t.Fatalf("grant status after rejected activation = %q, want pending", grant.Status)
	}
}

func TestActivateOnEffectiveDateActivatesGrants(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, true))
	mustNoError(t, svc.DeclareGrant("pkg-1", "account", "mailbox"))
	_, err = svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	result, err := svc.Activate("pkg-1", effectiveDay())
	mustNoError(t, err)
	if result.Status != impl.PackageActive {
		t.Fatalf("activation status = %q, want %q", result.Status, impl.PackageActive)
	}
	if len(result.ActivatedGrants) != 1 || result.ActivatedGrants[0] != "mailbox" {
		t.Fatalf("activated grants = %v, want [mailbox]", result.ActivatedGrants)
	}
	grant, ok := findGrant(svc.Grants("pkg-1"), "mailbox")
	if !ok {
		t.Fatal("mailbox grant missing")
	}
	if grant.Status != impl.GrantActive {
		t.Fatalf("grant status = %q, want active", grant.Status)
	}
}

func TestCancelRollsBackReversibleTasks(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "mailbox", nil, true))
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, false))
	_, err = svc.ExecuteTask("pkg-1", "mailbox", false)
	mustNoError(t, err)
	_, err = svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	report, err := svc.Cancel("pkg-1")
	mustNoError(t, err)
	if report.Status != impl.PackageCancelled {
		t.Fatalf("cancel report status = %q, want cancelled", report.Status)
	}
	if len(report.RolledBack) != 1 || report.RolledBack[0] != "mailbox" {
		t.Fatalf("rolled back tasks = %v, want [mailbox]", report.RolledBack)
	}
	mailbox, ok := svc.Task("pkg-1", "mailbox")
	if !ok {
		t.Fatal("mailbox task missing")
	}
	if mailbox.Status != impl.OnboardingRolledBack {
		t.Fatalf("mailbox task status = %q, want rolled_back", mailbox.Status)
	}
	account, ok := svc.Task("pkg-1", "account")
	if !ok {
		t.Fatal("account task missing")
	}
	if account.Status != impl.OnboardingSuccess {
		t.Fatalf("irreversible account task status = %q, want success", account.Status)
	}
}

func TestCancelReportsIrreversibleTasksForRecycling(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, false))
	_, err = svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	report, err := svc.Cancel("pkg-1")
	mustNoError(t, err)
	if len(report.Recycled) != 1 || report.Recycled[0] != "account" {
		t.Fatalf("recycled tasks = %v, want [account]", report.Recycled)
	}
	stored, ok := svc.RollbackReport("pkg-1")
	if !ok {
		t.Fatal("rollback report missing")
	}
	if len(stored.Recycled) != 1 || stored.Recycled[0] != "account" {
		t.Fatalf("stored recycled tasks = %v, want [account]", stored.Recycled)
	}
	account, ok := svc.Task("pkg-1", "account")
	if !ok {
		t.Fatal("account task missing")
	}
	if account.Status != impl.OnboardingSuccess {
		t.Fatalf("irreversible task status = %q, want success preserved", account.Status)
	}
}

func TestCancelAfterActivationRevokesGrants(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("pkg-1", "person-1", effectiveDay())
	mustNoError(t, err)
	mustNoError(t, svc.AddTask("pkg-1", "account", nil, false))
	mustNoError(t, svc.DeclareGrant("pkg-1", "account", "mailbox"))
	_, err = svc.ExecuteTask("pkg-1", "account", false)
	mustNoError(t, err)
	_, err = svc.Activate("pkg-1", effectiveDay())
	mustNoError(t, err)
	report, err := svc.Cancel("pkg-1")
	mustNoError(t, err)
	if len(report.RevokedGrants) != 1 || report.RevokedGrants[0] != "mailbox" {
		t.Fatalf("revoked grants = %v, want [mailbox]", report.RevokedGrants)
	}
	grant, ok := findGrant(svc.Grants("pkg-1"), "mailbox")
	if !ok {
		t.Fatal("mailbox grant missing")
	}
	if grant.Status != impl.GrantRevoked {
		t.Fatalf("grant status after cancellation = %q, want revoked", grant.Status)
	}
	pkg, ok := svc.Package("pkg-1")
	if !ok {
		t.Fatal("package pkg-1 missing")
	}
	if pkg.Status != impl.PackageCancelled {
		t.Fatalf("package status = %q, want cancelled", pkg.Status)
	}
}
