package task

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch55-go-app-org-08"
)

func edgeMustOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func edgeMustFail(t *testing.T, err error, want error) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error wrapping %v, got nil", want)
	}
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want errors.Is %v", err, want)
	}
}

func edgeDay(offset time.Duration) time.Time {
	return effectiveDay().Add(offset)
}

// 行为 10：同一人员同一生效日重复提交返回原实例，不新建任务、不重复声明授权。
func TestEdgeDuplicateSubmissionSamePersonDayReturnsOriginal(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	day := effectiveDay()

	first, err := svc.CreatePackage("dup-1", "person-dup", day)
	edgeMustOK(t, err)
	if first.PackageID != "dup-1" || first.Version != 1 {
		t.Fatalf("first = %+v", first)
	}

	second, err := svc.CreatePackage("dup-2", "person-dup", day)
	edgeMustOK(t, err)
	if second.PackageID != "dup-1" {
		t.Fatalf("duplicate submission returned %+v, want original dup-1", second)
	}

	if _, ok := svc.Package("dup-2"); !ok {
		t.Fatal("alias package id dup-2 should resolve")
	}
	edgeMustOK(t, svc.AddTask("dup-2", "account", nil, true))
	edgeMustOK(t, svc.DeclareGrant("dup-1", "account", "mailbox"))

	if tasks := svc.Tasks("dup-1"); len(tasks) != 1 || tasks[0].TaskID != "account" {
		t.Fatalf("tasks = %+v, want single account", tasks)
	}
	if grants := svc.Grants("dup-2"); len(grants) != 1 || grants[0].GrantKey != "mailbox" {
		t.Fatalf("grants via alias = %+v, want single mailbox", grants)
	}

	if err := svc.DeclareGrant("dup-1", "account", "mailbox"); !errors.Is(err, impl.ErrGrantExists) {
		t.Fatalf("duplicate grant err = %v, want ErrGrantExists", err)
	}

	// 同 packageID 同身份重试是幂等的：创建本身不再递增 Version。
	beforeRetry, _ := svc.Package("dup-1")
	retry, err := svc.CreatePackage("dup-1", "person-dup", day)
	edgeMustOK(t, err)
	if retry.Version != beforeRetry.Version {
		t.Fatalf("idempotent retry create bumped version: got %d want %d", retry.Version, beforeRetry.Version)
	}

	// 同一 packageID 被不同人员/生效时刻复用属于标识冲突。
	_, err = svc.CreatePackage("dup-1", "other-person", day)
	edgeMustFail(t, err, impl.ErrPackageExists)
}

// 行为 11：包不存在的所有入口都返回 ErrPackageNotFound。
func TestEdgePackageNotFoundAcrossEntries(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	missing := "ghost"

	if _, ok := svc.Package(missing); ok {
		t.Fatal("Package(missing) should report absent")
	}
	if got := svc.Tasks(missing); got != nil {
		t.Fatalf("Tasks(missing) = %v, want nil", got)
	}
	if got := svc.Grants(missing); got != nil {
		t.Fatalf("Grants(missing) = %v, want nil", got)
	}
	if _, ok := svc.RollbackReport(missing); ok {
		t.Fatal("RollbackReport(missing) should report absent")
	}
	edgeMustFail(t, svc.AddTask(missing, "t", nil, true), impl.ErrPackageNotFound)
	edgeMustFail(t, svc.DeclareGrant(missing, "t", "g"), impl.ErrPackageNotFound)
	_, err := svc.ExecuteTask(missing, "t", false)
	edgeMustFail(t, err, impl.ErrPackageNotFound)
	_, err = svc.Activate(missing, effectiveDay())
	edgeMustFail(t, err, impl.ErrPackageNotFound)
	_, err = svc.Cancel(missing)
	edgeMustFail(t, err, impl.ErrPackageNotFound)
	_, err = svc.ExplainGrants(missing)
	edgeMustFail(t, err, impl.ErrPackageNotFound)
	_, err = svc.PostponeEffectiveAt(missing, edgeDay(24*time.Hour))
	edgeMustFail(t, err, impl.ErrPackageNotFound)
}

// 自依赖成环被拒绝；重复任务返回 ErrTaskExists；被拒任务不入账。
func TestEdgeCycleAndDuplicateTaskSentinels(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, err := svc.CreatePackage("p", "person", effectiveDay())
	edgeMustOK(t, err)

	err = svc.AddTask("p", "loop", []string{"loop"}, true)
	edgeMustFail(t, err, impl.ErrDependencyCycle)

	edgeMustOK(t, svc.AddTask("p", "a", nil, true))
	err = svc.AddTask("p", "a", nil, true)
	edgeMustFail(t, err, impl.ErrTaskExists)

	if tasks := svc.Tasks("p"); len(tasks) != 1 {
		t.Fatalf("rejected self-loop task should not be registered, tasks=%d", len(tasks))
	}
}

// 失败原因只记在被阻断的任务自己身上，不污染无关分支。
func TestEdgeBlockReasonStaysOnBlockedTask(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, _ = svc.CreatePackage("p", "person", effectiveDay())
	edgeMustOK(t, svc.AddTask("p", "account", nil, true))
	edgeMustOK(t, svc.AddTask("p", "door", []string{"account"}, true))
	edgeMustOK(t, svc.AddTask("p", "training", nil, false))

	failed, err := svc.ExecuteTask("p", "account", true)
	edgeMustOK(t, err)
	if failed.Status != impl.OnboardingFailed || failed.Failure == "" {
		t.Fatalf("account = %+v, want failed with reason", failed)
	}

	_, err = svc.ExecuteTask("p", "door", false)
	edgeMustFail(t, err, impl.ErrTaskBlocked)

	door, _ := svc.Task("p", "door")
	if door.Status != impl.OnboardingBlocked || !strings.Contains(door.Failure, "account") {
		t.Fatalf("door = %+v, want blocked with reason referencing account", door)
	}
	training, _ := svc.Task("p", "training")
	if training.Failure != "" {
		t.Fatalf("unrelated training task got failure reason: %q", training.Failure)
	}
	trainingResult, err := svc.ExecuteTask("p", "training", false)
	edgeMustOK(t, err)
	if trainingResult.Status != impl.OnboardingSuccess {
		t.Fatalf("independent branch = %+v, want success", trainingResult)
	}
}

// 前置失败后允许补办：前置重跑成功，被阻断支路可继续成功。
func TestEdgeRemediationAfterUpstreamRecovery(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, _ = svc.CreatePackage("p", "person", effectiveDay())
	edgeMustOK(t, svc.AddTask("p", "account", nil, true))
	edgeMustOK(t, svc.AddTask("p", "door", []string{"account"}, true))

	_, err := svc.ExecuteTask("p", "account", true)
	edgeMustOK(t, err)
	_, err = svc.ExecuteTask("p", "door", false)
	edgeMustFail(t, err, impl.ErrTaskBlocked)

	recovered, err := svc.ExecuteTask("p", "account", false)
	edgeMustOK(t, err)
	if recovered.Status != impl.OnboardingSuccess || recovered.Failure != "" {
		t.Fatalf("account retry = %+v, want success with cleared reason", recovered)
	}
	door, err := svc.ExecuteTask("p", "door", false)
	edgeMustOK(t, err)
	if door.Status != impl.OnboardingSuccess {
		t.Fatalf("door after recovery = %+v, want success", door)
	}
	pkg, _ := svc.Package("p")
	if pkg.Status != impl.PackagePendingEffective {
		t.Fatalf("package status = %q, want pending_effective", pkg.Status)
	}
}

// 行为 9：生效日推迟，部分任务已完成时进度保持、授权仍待激活，
// 旧时刻激活被拒；补齐剩余任务后在新生效时刻统一激活。
func TestEdgePostponeKeepsProgressAndGate(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	day := effectiveDay()
	_, _ = svc.CreatePackage("p", "person", day)
	edgeMustOK(t, svc.AddTask("p", "account", nil, true))
	edgeMustOK(t, svc.AddTask("p", "training", nil, false))
	edgeMustOK(t, svc.DeclareGrant("p", "account", "mailbox"))
	_, err := svc.ExecuteTask("p", "account", false)
	edgeMustOK(t, err)

	later := day.Add(7 * 24 * time.Hour)
	pkg, err := svc.PostponeEffectiveAt("p", later)
	edgeMustOK(t, err)
	if !pkg.EffectiveAt.Equal(later) || pkg.Status != impl.PackagePreparing {
		t.Fatalf("postponed package = %+v, want new effective day and preparing", pkg)
	}

	account, _ := svc.Task("p", "account")
	if account.Status != impl.OnboardingSuccess {
		t.Fatalf("completed task changed after postpone: %s", account.Status)
	}
	training, _ := svc.Task("p", "training")
	if training.Status != impl.OnboardingPending {
		t.Fatalf("unfinished task changed after postpone: %s", training.Status)
	}
	grant, _ := findGrant(svc.Grants("p"), "mailbox")
	if grant.Status != impl.GrantPendingActivation {
		t.Fatalf("grant after postpone = %s, want pending_activation", grant.Status)
	}

	// 旧生效时刻相对新时刻仍是“未到”，时间门控优先，激活被拒且不留半激活。
	_, err = svc.Activate("p", day)
	edgeMustFail(t, err, impl.ErrNotEffectiveYet)
	grant, _ = findGrant(svc.Grants("p"), "mailbox")
	if grant.Status != impl.GrantPendingActivation {
		t.Fatalf("grant changed after rejected activation: %s", grant.Status)
	}

	// 新时刻已到但培训任务未完成：完整性拦截。
	_, err = svc.Activate("p", later)
	edgeMustFail(t, err, impl.ErrTasksIncomplete)

	_, err = svc.ExecuteTask("p", "training", false)
	edgeMustOK(t, err)

	result, err := svc.Activate("p", later)
	edgeMustOK(t, err)
	if result.Status != impl.PackageActive || len(result.ActivatedGrants) != 1 ||
		result.ActivatedGrants[0] != "mailbox" {
		t.Fatalf("activation at new day = %+v", result)
	}
}

// 激活要求全部任务成功；时间门控优先于完整性检查，且失败不留状态。
func TestEdgeActivateGateOrderAndIncomplete(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	day := effectiveDay()
	_, _ = svc.CreatePackage("p", "person", day)
	edgeMustOK(t, svc.AddTask("p", "account", nil, true))
	edgeMustOK(t, svc.AddTask("p", "training", nil, false))
	edgeMustOK(t, svc.DeclareGrant("p", "account", "mailbox"))
	_, _ = svc.ExecuteTask("p", "account", false)
	_, _ = svc.ExecuteTask("p", "training", true)

	_, err := svc.Activate("p", day.Add(-time.Hour))
	edgeMustFail(t, err, impl.ErrNotEffectiveYet)

	_, err = svc.Activate("p", day)
	edgeMustFail(t, err, impl.ErrTasksIncomplete)

	grant, _ := findGrant(svc.Grants("p"), "mailbox")
	if grant.Status != impl.GrantPendingActivation {
		t.Fatalf("grant = %s, want still pending", grant.Status)
	}
	pkg, _ := svc.Package("p")
	if pkg.Status == impl.PackageActive {
		t.Fatal("package must not activate with incomplete tasks")
	}
}

// 重复激活幂等：清单与授权状态不重复发放。
func TestEdgeRepeatedActivationIdempotent(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	day := effectiveDay()
	_, _ = svc.CreatePackage("p", "person", day)
	edgeMustOK(t, svc.AddTask("p", "account", nil, true))
	edgeMustOK(t, svc.DeclareGrant("p", "account", "mailbox"))
	_, _ = svc.ExecuteTask("p", "account", false)

	first, err := svc.Activate("p", day)
	edgeMustOK(t, err)
	second, err := svc.Activate("p", day.Add(time.Hour))
	edgeMustOK(t, err)
	if len(second.ActivatedGrants) != 1 || second.ActivatedGrants[0] != "mailbox" {
		t.Fatalf("second activation = %+v", second)
	}
	if len(first.ActivatedGrants) != len(second.ActivatedGrants) {
		t.Fatal("repeated activation changed grant list")
	}
	grants := svc.Grants("p")
	if len(grants) != 1 || grants[0].Status != impl.GrantActive {
		t.Fatalf("grants = %+v", grants)
	}
}

// 取消回滚按逆层级：链 c(L2)->b(L1)->a(L0) 先回 c 再 b 再 a；
// 不可逆任务进回收清单并带回收单去向；报告逐条可查。
func TestEdgeCancelReverseLayerOrderAndDestinations(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, _ = svc.CreatePackage("p", "person", effectiveDay())
	edgeMustOK(t, svc.AddTask("p", "a", nil, true))
	edgeMustOK(t, svc.AddTask("p", "b", []string{"a"}, true))
	edgeMustOK(t, svc.AddTask("p", "c", []string{"b"}, true))
	edgeMustOK(t, svc.AddTask("p", "account", nil, false))
	for _, id := range []string{"a", "b", "c", "account"} {
		_, err := svc.ExecuteTask("p", id, false)
		edgeMustOK(t, err)
	}

	report, err := svc.Cancel("p")
	edgeMustOK(t, err)
	wantRollback := []string{"c", "b", "a"}
	if len(report.RolledBack) != len(wantRollback) {
		t.Fatalf("RolledBack = %v, want %v", report.RolledBack, wantRollback)
	}
	for i, want := range wantRollback {
		if report.RolledBack[i] != want {
			t.Fatalf("RolledBack order = %v, want %v", report.RolledBack, wantRollback)
		}
	}
	if len(report.Recycled) != 1 || report.Recycled[0] != "account" {
		t.Fatalf("Recycled = %v, want [account]", report.Recycled)
	}

	statusByID := map[string]impl.TaskStatus{}
	for _, task := range svc.Tasks("p") {
		statusByID[task.TaskID] = task.Status
	}
	for id, want := range map[string]impl.TaskStatus{
		"a": impl.OnboardingRolledBack, "b": impl.OnboardingRolledBack, "c": impl.OnboardingRolledBack,
		"account": impl.OnboardingSuccess,
	} {
		if statusByID[id] != want {
			t.Fatalf("task %s status = %s, want %s", id, statusByID[id], want)
		}
	}

	var recycleStep *impl.CancelStep
	for i := range report.Steps {
		step := report.Steps[i]
		if step.TaskID == "account" && step.Classification == impl.CancelStepRecycled {
			recycleStep = &step
		}
	}
	if recycleStep == nil {
		t.Fatalf("report steps missing recycle entry: %+v", report.Steps)
	}
	if recycleStep.Destination != "recycle-ticket:p:account" {
		t.Fatalf("recycle destination = %q", recycleStep.Destination)
	}

	stored, ok := svc.RollbackReport("p")
	if !ok || len(stored.Steps) != len(report.Steps) || len(stored.RolledBack) != 3 {
		t.Fatalf("stored report = %+v ok=%v", stored, ok)
	}

	_, err = svc.ExecuteTask("p", "a", false)
	edgeMustFail(t, err, impl.ErrPackageCancelled)
	again, err := svc.Cancel("p")
	edgeMustOK(t, err)
	if len(again.RolledBack) != 3 || again.RolledBack[0] != "c" {
		t.Fatalf("second cancel changed report: %+v", again.RolledBack)
	}
}

// 生效前取消：可逆任务回滚、不可逆任务回收；待激活授权从未发放，保留记录与解释。
func TestEdgeCancelBeforeActivationPendingGrantsExplained(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, _ = svc.CreatePackage("p", "person", effectiveDay())
	edgeMustOK(t, svc.AddTask("p", "mailbox", nil, true))
	edgeMustOK(t, svc.AddTask("p", "account", nil, false))
	edgeMustOK(t, svc.DeclareGrant("p", "mailbox", "mailbox-grant"))
	_, _ = svc.ExecuteTask("p", "mailbox", false)
	_, _ = svc.ExecuteTask("p", "account", false)

	report, err := svc.Cancel("p")
	edgeMustOK(t, err)
	if len(report.RolledBack) != 1 || report.RolledBack[0] != "mailbox" {
		t.Fatalf("RolledBack = %v", report.RolledBack)
	}
	if len(report.Recycled) != 1 || report.Recycled[0] != "account" {
		t.Fatalf("Recycled = %v", report.Recycled)
	}
	if len(report.RevokedGrants) != 0 {
		t.Fatalf("pending grants must not be revoked as active: %v", report.RevokedGrants)
	}
	grants := svc.Grants("p")
	if len(grants) != 1 || grants[0].Status != impl.GrantPendingActivation {
		t.Fatalf("pending grant should be retained, got %+v", grants)
	}

	explanations, err := svc.ExplainGrants("p")
	edgeMustOK(t, err)
	if len(explanations) != 1 {
		t.Fatalf("explanations = %d", len(explanations))
	}
	ex := explanations[0]
	if ex.PersonID != "person" || ex.TaskID != "mailbox" || !ex.EffectiveAt.Equal(effectiveDay()) {
		t.Fatalf("explanation identity = %+v", ex)
	}
	if ex.GrantStatus != impl.GrantPendingActivation || !strings.Contains(ex.Reason, "取消") {
		t.Fatalf("explanation should explain cancellation: %+v", ex)
	}
}

// 激活后取消：全部已激活授权原子撤销，解释链可指回激活与撤销时刻。
func TestEdgeCancelAfterActivationRevokesAllGrantsWithExplanation(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	day := effectiveDay()
	_, _ = svc.CreatePackage("p", "person", day)
	edgeMustOK(t, svc.AddTask("p", "account", nil, false))
	for _, key := range []string{"mailbox", "door-access", "vpn"} {
		edgeMustOK(t, svc.DeclareGrant("p", "account", key))
	}
	_, _ = svc.ExecuteTask("p", "account", false)
	_, err := svc.Activate("p", day)
	edgeMustOK(t, err)

	report, err := svc.Cancel("p")
	edgeMustOK(t, err)
	if len(report.RevokedGrants) != 3 {
		t.Fatalf("RevokedGrants = %v, want all 3", report.RevokedGrants)
	}
	for _, grant := range svc.Grants("p") {
		if grant.Status != impl.GrantRevoked {
			t.Fatalf("grant %s status = %s, want revoked", grant.GrantKey, grant.Status)
		}
	}
	explanations, err := svc.ExplainGrants("p")
	edgeMustOK(t, err)
	for _, ex := range explanations {
		if ex.GrantStatus != impl.GrantRevoked || ex.ActivatedAt.IsZero() || ex.RevokedAt.IsZero() {
			t.Fatalf("explanation %+v missing timestamps/status", ex)
		}
		if !strings.Contains(ex.Reason, "撤销") || !strings.Contains(ex.Reason, "account") {
			t.Fatalf("reason not traceable: %s", ex.Reason)
		}
	}
}

// 单包任务数与授权条数上限。
func TestEdgeRegistrationLimits(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, _ = svc.CreatePackage("tasks-p", "person", effectiveDay())
	for i := 0; i < impl.MaxTasksPerPackage; i++ {
		edgeMustOK(t, svc.AddTask("tasks-p", fmt.Sprintf("t-%d", i), nil, true))
	}
	err := svc.AddTask("tasks-p", "t-over", nil, true)
	edgeMustFail(t, err, impl.ErrLimitExceeded)
	if len(svc.Tasks("tasks-p")) != impl.MaxTasksPerPackage {
		t.Fatal("rejected task should not be counted")
	}

	_, _ = svc.CreatePackage("grants-p", "person2", effectiveDay())
	edgeMustOK(t, svc.AddTask("grants-p", "root", nil, true))
	for i := 0; i < impl.MaxGrantsPerPackage; i++ {
		edgeMustOK(t, svc.DeclareGrant("grants-p", "root", fmt.Sprintf("g-%d", i)))
	}
	err = svc.DeclareGrant("grants-p", "root", "g-over")
	edgeMustFail(t, err, impl.ErrLimitExceeded)
	if len(svc.Grants("grants-p")) != impl.MaxGrantsPerPackage {
		t.Fatal("rejected grant should not be counted")
	}
}

// 读方拿到的是副本，外部修改不影响服务内账本。
func TestEdgeReadSnapshotsAreCopies(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	_, _ = svc.CreatePackage("p", "person", effectiveDay())
	edgeMustOK(t, svc.AddTask("p", "account", nil, false))
	edgeMustOK(t, svc.AddTask("p", "door", []string{"account"}, true))
	edgeMustOK(t, svc.DeclareGrant("p", "account", "mailbox"))
	_, _ = svc.ExecuteTask("p", "account", false)
	_, _ = svc.ExecuteTask("p", "door", false)
	_, _ = svc.Activate("p", effectiveDay())
	_, _ = svc.Cancel("p")

	tasks := svc.Tasks("p")
	tasks[0].Status = impl.OnboardingFailed
	tasks[1].DependsOn[0] = "mutated-dep"
	again, _ := svc.Task("p", "door")
	if len(again.DependsOn) != 1 || again.DependsOn[0] != "account" {
		t.Fatalf("task dependency leaked through copy: %+v", again.DependsOn)
	}

	grants := svc.Grants("p")
	grants[0].Status = impl.GrantActive
	raw, _ := findGrant(svc.Grants("p"), "mailbox")
	if raw.Status != impl.GrantRevoked {
		t.Fatalf("grant snapshot mutation leaked: %s", raw.Status)
	}

	report, _ := svc.RollbackReport("p")
	report.RolledBack = append(report.RolledBack, "fake")
	stored, _ := svc.RollbackReport("p")
	if len(stored.RolledBack) != 1 || stored.RolledBack[0] != "door" {
		t.Fatalf("stored RolledBack = %v, want [door]", stored.RolledBack)
	}
	if len(stored.Recycled) != 1 || stored.Recycled[0] != "account" {
		t.Fatalf("stored Recycled = %v, want [account]", stored.Recycled)
	}
}

// 并发激活与取消：按包串行，授权清单在任意读快照中状态一致，无半激活/交错。
func TestEdgeConcurrentActivateCancelSerialization(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	effective := time.Now().Add(-time.Hour)
	_, _ = svc.CreatePackage("race-p", "person-race", effective)
	edgeMustOK(t, svc.AddTask("race-p", "account", nil, false))
	for i := 0; i < 5; i++ {
		edgeMustOK(t, svc.DeclareGrant("race-p", "account", fmt.Sprintf("g%d", i)))
	}
	_, err := svc.ExecuteTask("race-p", "account", false)
	edgeMustOK(t, err)

	const writers = 32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if i%2 == 0 {
				_, _ = svc.Activate("race-p", time.Now())
			} else {
				_, _ = svc.Cancel("race-p")
			}
		}(i)
	}
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for r := 0; r < 8; r++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				grants := svc.Grants("race-p")
				if len(grants) != 5 {
					t.Errorf("grant count = %d, want 5", len(grants))
					return
				}
				first := grants[0].Status
				for _, g := range grants[1:] {
					if g.Status != first {
						t.Errorf("mixed grant statuses in snapshot: %+v", grants)
						return
					}
				}
				_, _ = svc.Package("race-p")
			}
		}()
	}
	close(start)
	wg.Wait()
	close(stop)
	readers.Wait()

	pkg, ok := svc.Package("race-p")
	if !ok || pkg.Status != impl.PackageCancelled {
		t.Fatalf("final package = %+v ok=%v, want cancelled", pkg, ok)
	}
	grants := svc.Grants("race-p")
	unique := map[impl.GrantStatus]int{}
	for _, g := range grants {
		unique[g.Status]++
	}
	if len(unique) != 1 {
		t.Fatalf("final grants not uniform: %v", unique)
	}
	if len(grants) != 5 {
		t.Fatalf("grant count changed: %d", len(grants))
	}
	report, ok := svc.RollbackReport("race-p")
	if !ok {
		t.Fatal("cancel report missing after race")
	}
	for _, key := range report.RevokedGrants {
		g, found := findGrant(grants, key)
		if !found || g.Status != impl.GrantRevoked {
			t.Fatalf("revoked grant %s inconsistent: %+v", key, g)
		}
	}
}

// 不同包之间互不干扰，可并行走完各自流程。
func TestEdgeIndependentPackagesDoNotCrossTalk(t *testing.T) {
	svc := impl.NewOrgOnboardingPackage()
	day := effectiveDay()
	for _, id := range []string{"pa", "pb"} {
		_, err := svc.CreatePackage(id, "person-"+id, day)
		edgeMustOK(t, err)
		edgeMustOK(t, svc.AddTask(id, "t", nil, true))
		edgeMustOK(t, svc.DeclareGrant(id, "t", "g-"+id))
		_, err = svc.ExecuteTask(id, "t", false)
		edgeMustOK(t, err)
	}
	ra, err := svc.Activate("pa", day)
	edgeMustOK(t, err)
	rc, err := svc.Cancel("pb")
	edgeMustOK(t, err)
	if len(ra.ActivatedGrants) != 1 || ra.ActivatedGrants[0] != "g-pa" {
		t.Fatalf("pa activation = %+v", ra)
	}
	if len(rc.RolledBack) != 1 || rc.RolledBack[0] != "t" {
		t.Fatalf("pb cancel = %+v", rc)
	}
	if ga := svc.Grants("pa"); ga[0].Status != impl.GrantActive {
		t.Fatalf("pa grant = %+v", ga)
	}
	if gb := svc.Grants("pb"); gb[0].Status != impl.GrantPendingActivation {
		t.Fatalf("pb grant should stay pending after cancel-before-activation: %+v", gb)
	}
}
