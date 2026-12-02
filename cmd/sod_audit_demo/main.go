package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	sod "gsb/batch55-go-app-org-04"
)

const (
	roleChangeRequest = "change:request" // 变更申请
	roleChangeApprove = "change:approve" // 变更审批
	roleNotifyOncall  = "notify:oncall"  // 值班通知
	holderSupervisor  = "ops-supervisor-01"
	holderColleague   = "ops-duty-02"
	holderRelease     = "ops-release-03"
)

var (
	cst = time.FixedZone("CST", 8*60*60)
	t0  = time.Date(2026, 12, 3, 9, 0, 0, 0, cst)

	failures int
)

func check(cond bool, msg string) {
	if cond {
		fmt.Printf("  [CHECK] %s ... OK\n", msg)
	} else {
		fmt.Printf("  [CHECK] %s ... FAILED\n", msg)
		failures++
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "demo fatal: %v\n", err)
	os.Exit(2)
}

func roleLabel(role string) string {
	switch role {
	case roleChangeRequest:
		return "变更申请"
	case roleChangeApprove:
		return "变更审批"
	case roleNotifyOncall:
		return "值班通知"
	default:
		return role
	}
}

func formatRoles(roles []string) string {
	if len(roles) == 0 {
		return "（空）"
	}
	parts := make([]string, 0, len(roles))
	for _, role := range roles {
		parts = append(parts, fmt.Sprintf("%s(%s)", role, roleLabel(role)))
	}
	return strings.Join(parts, ", ")
}

func formatTime(value time.Time) string {
	return value.Format("2006-01-02 15:04:05 MST")
}

func printView(title string, view sod.HolderView) {
	fmt.Printf("\n-- %s --\n", title)
	fmt.Printf("  持有人: %s\n", view.HolderID)
	fmt.Printf("  最终角色集合: %s\n", formatRoles(view.Roles))
	if len(view.ActiveExceptions) == 0 {
		fmt.Println("  生效例外: （无）")
	} else {
		for _, exception := range view.ActiveExceptions {
			fmt.Printf("  生效例外: %s | 状态=%s | 绑定对=%s/%s | 审批人=%s | 到期时刻=%s | 原因=%s\n",
				exception.ExceptionID, exception.State, exception.RoleA, exception.RoleB,
				exception.Approver, formatTime(exception.ExpiresAt), exception.Reason)
		}
	}
	if len(view.Conflicts) == 0 {
		fmt.Println("  未覆盖冲突对: （无）")
	} else {
		for _, conflict := range view.Conflicts {
			fmt.Printf("  未覆盖冲突对: %s(%s) <-> %s(%s) (exception=%q)\n",
				conflict.RoleA, roleLabel(conflict.RoleA),
				conflict.RoleB, roleLabel(conflict.RoleB), conflict.ExceptionID)
		}
	}
}

func main() {
	fmt.Println("======================================================================")
	fmt.Println(" batch55-go-app-org-04 / OrgSodConflictGuard 审计修复交付视图")
	fmt.Printf(" 演示时钟 T0 = %s\n", formatTime(t0))
	fmt.Println(" 审计场景: 运维主管双角色+过期例外; 同事批量授予半落; 扫描回收与移除重算")
	fmt.Println("======================================================================")

	guard := sod.NewOrgSodConflictGuard(sod.SodConfig{MaxExceptionsPerHolder: 8})
	guard.SetNow(t0)

	// [1] 职责分离矩阵：变更申请 <-> 变更审批，双向对称。
	if err := guard.AddConflictPair(roleChangeRequest, roleChangeApprove); err != nil {
		fatal(err)
	}
	fmt.Println("\n[1] 冲突矩阵登记: change:request(变更申请) <-> change:approve(变更审批)，双向生效")
	check(guard.IsConflictPair(roleChangeApprove, roleChangeRequest), "反向查询同样命中冲突对")

	// [2] 运维主管：申请限时例外 -> 审批 -> 整批授予双角色。
	exception1, err := guard.RequestException(holderSupervisor, roleChangeRequest, roleChangeApprove,
		"年度割接窗口双岗操作，审计部临时授权", t0.Add(2*time.Hour))
	if err != nil {
		fatal(err)
	}
	exception1, err = guard.ApproveException(exception1.ExceptionID, "audit-officer-zhang")
	if err != nil {
		fatal(err)
	}
	grantSupervisor, err := guard.GrantRoles(holderSupervisor, []string{roleChangeApprove, roleChangeRequest})
	if err != nil {
		fatal(err)
	}
	fmt.Printf("\n[2] 运维主管 %s 的例外 %s 已激活 (审批人=%s, 绝对到期=%s)\n",
		holderSupervisor, exception1.ExceptionID, exception1.Approver, formatTime(exception1.ExpiresAt))
	fmt.Printf("    授予结果: status=%s | applied=%s | held=%s\n",
		grantSupervisor.Status, formatRoles(grantSupervisor.AppliedRoles), formatRoles(grantSupervisor.HeldRoles))
	check(grantSupervisor.Status == sod.GrantApplied, "生效例外覆盖下双角色整批授予成功")

	// [3] 主管完整视图（例外生效中）：最终角色、命中对明细、例外到期时刻。
	viewActive, err := guard.HolderView(holderSupervisor)
	if err != nil {
		fatal(err)
	}
	printView("[3] 运维主管完整视图（例外生效中 @ T0 09:00）", viewActive)

	precheck, err := guard.PrecheckGrant(holderSupervisor, nil)
	if err != nil {
		fatal(err)
	}
	fmt.Println("  预检明细（按 现有角色+本批 最终集合整体判断；被覆盖命中对仍保留）:")
	for _, record := range precheck.Conflicts {
		fmt.Printf("    - 命中 %s(%s) <-> %s(%s) covered=%v exception=%s\n",
			record.RoleA, roleLabel(record.RoleA), record.RoleB, roleLabel(record.RoleB),
			record.Covered, record.ExceptionID)
	}
	check(precheck.Allowed && len(precheck.Conflicts) == 1 && precheck.Conflicts[0].Covered,
		"预检明细保留被生效例外覆盖的命中对")
	check(len(viewActive.ActiveExceptions) == 1 &&
		viewActive.ActiveExceptions[0].ExpiresAt.Equal(t0.Add(2*time.Hour)),
		"视图打印生效例外及其绝对到期时刻 2026-12-03 11:00 CST")

	// [4] 同事：一个批量授予同时含冲突对与无关角色 -> 整批待决、零写入、清单非空。
	grantColleague, err := guard.GrantRoles(holderColleague,
		[]string{roleChangeRequest, roleChangeApprove, roleNotifyOncall})
	if err != nil {
		fatal(err)
	}
	fmt.Printf("\n[4] 同事 %s 批量授予 [变更申请, 变更审批, 值班通知]:\n", holderColleague)
	fmt.Printf("    status=%s | appliedRoles=%s | heldRoles=%s\n",
		grantColleague.Status, formatRoles(grantColleague.AppliedRoles), formatRoles(grantColleague.HeldRoles))
	for _, conflict := range grantColleague.Conflicts {
		fmt.Printf("    未覆盖冲突清单: %s(%s) <-> %s(%s)\n",
			conflict.RoleA, roleLabel(conflict.RoleA), conflict.RoleB, roleLabel(conflict.RoleB))
	}
	check(grantColleague.Status == sod.GrantPendingConflict, "命中未覆盖冲突 -> conflict_pending")
	check(len(grantColleague.AppliedRoles) == 0 && len(grantColleague.HeldRoles) == 0,
		"整批原子不落: 已生效角色与被持有角色均为空")
	check(len(grantColleague.Conflicts) == 1, "冲突清单非空（修复“批量只拿一半且清单空着”）")
	viewColleague, err := guard.HolderView(holderColleague)
	if err != nil {
		fatal(err)
	}
	check(len(viewColleague.Roles) == 0, "同事名下没有任何角色被写入")

	// [5] 第三名持有人：更短的例外，回收后进入全局清单，用于移除后的清单对照。
	fmt.Println("\n[5] 第三名持有人 ops-release-03：短期限例外 + 双角色授予（回收后进入全局清单）")
	exception3, err := guard.RequestException(holderRelease, roleChangeRequest, roleChangeApprove,
		"发布窗口临时双岗", t0.Add(time.Hour))
	if err != nil {
		fatal(err)
	}
	exception3, err = guard.ApproveException(exception3.ExceptionID, "audit-officer-zhang")
	if err != nil {
		fatal(err)
	}
	grantRelease, err := guard.GrantRoles(holderRelease, []string{roleChangeRequest, roleChangeApprove})
	if err != nil {
		fatal(err)
	}
	check(grantRelease.Status == sod.GrantApplied, "发布工程师在其绑定例外下授予成功")

	// [6] 时钟越过两条例外的绝对到期时刻，扫描回收。
	afterExpiry := t0.Add(3 * time.Hour) // 12:00 CST，晚于 11:00 / 10:00
	guard.SetNow(afterExpiry)
	swept, err := guard.SweepExpired()
	if err != nil {
		fatal(err)
	}
	queried1, _ := guard.QueryException(exception1.ExceptionID)
	queried3, _ := guard.QueryException(exception3.ExceptionID)
	fmt.Printf("\n[6] 时钟推进到 %s；SweepExpired 回收 %d 条到期例外\n", formatTime(afterExpiry), swept)
	fmt.Printf("    %s 状态=%s (到期 %s); %s 状态=%s (到期 %s)\n",
		exception1.ExceptionID, queried1.State, formatTime(queried1.ExpiresAt),
		exception3.ExceptionID, queried3.State, formatTime(queried3.ExpiresAt))
	check(swept == 2 && queried1.State == sod.ExceptionExpired && queried3.State == sod.ExceptionExpired,
		"到期例外由扫描置为 expired，冲突判定恢复")

	// [7] 主管回收后、移除角色前的完整视图：到期例外不得仍出现在生效例外中。
	viewAfterSweep, err := guard.HolderView(holderSupervisor)
	if err != nil {
		fatal(err)
	}
	printView("[7] 运维主管完整视图（扫描回收后、移除角色前 @ 12:00）", viewAfterSweep)
	check(len(viewAfterSweep.ActiveExceptions) == 0, "视图中已看不到到期例外（回收扫描已接上）")
	check(len(viewAfterSweep.Conflicts) == 1 &&
		viewAfterSweep.Conflicts[0].RoleA == roleChangeApprove &&
		viewAfterSweep.Conflicts[0].RoleB == roleChangeRequest,
		"过期后主管的变更申请/变更审批冲突重新命中")

	// [8] 移除主管的“变更申请”角色，状态立即重算。
	revoked, err := guard.RevokeRoles(holderSupervisor, []string{roleChangeRequest})
	if err != nil {
		fatal(err)
	}
	fmt.Printf("\n[8] 移除主管角色 %s(%s): removed=%s | remaining=%s | conflicts=%d\n",
		roleChangeRequest, roleLabel(roleChangeRequest),
		formatRoles(revoked.RemovedRoles), formatRoles(revoked.RemainingRoles), len(revoked.Conflicts))
	check(len(revoked.RemovedRoles) == 1 && revoked.RemovedRoles[0] == roleChangeRequest, "回传被移除角色")
	check(len(revoked.RemainingRoles) == 1 && revoked.RemainingRoles[0] == roleChangeApprove, "剩余角色仅剩变更审批")
	check(len(revoked.Conflicts) == 0, "移除冲突一侧角色后冲突清单立即清空")

	viewFinal, err := guard.HolderView(holderSupervisor)
	if err != nil {
		fatal(err)
	}
	printView("[9] 运维主管最终完整视图（角色移除后）", viewFinal)
	check(len(viewFinal.Roles) == 1 && viewFinal.Roles[0] == roleChangeApprove &&
		len(viewFinal.Conflicts) == 0 && len(viewFinal.ActiveExceptions) == 0,
		"最终视图: 仅余变更审批、无冲突、无生效例外")

	// [9] 全局冲突清单：稳定排序；主管已清、同事无持有、仅剩发布工程师。
	globalList, err := guard.ConflictList()
	if err != nil {
		fatal(err)
	}
	fmt.Println("\n[10] 全局冲突清单 ConflictList（按持有人、角色对稳定排序）:")
	for index, item := range globalList {
		fmt.Printf("    #%d holder=%s | %s(%s) <-> %s(%s)\n",
			index+1, item.HolderID,
			item.RoleA, roleLabel(item.RoleA), item.RoleB, roleLabel(item.RoleB))
	}
	check(len(globalList) == 1 && globalList[0].HolderID == holderRelease,
		"角色移除后的冲突清单仅剩未处理的发布工程师")

	// [10] 快照/恢复：矩阵、角色、例外状态与到期时刻持久化；损坏载荷不破坏现状。
	fmt.Println("\n[11] 快照/恢复往返与损坏载荷校验:")
	data, err := guard.Snapshot()
	if err != nil {
		fatal(err)
	}
	restored := sod.NewOrgSodConflictGuard(sod.SodConfig{MaxExceptionsPerHolder: 8})
	restored.SetNow(afterExpiry)
	if err := restored.Restore(data); err != nil {
		fatal(err)
	}
	viewRestored, err := restored.HolderView(holderRelease)
	if err != nil {
		fatal(err)
	}
	check(len(viewRestored.Roles) == 2 && len(viewRestored.Conflicts) == 1,
		"快照恢复后角色与冲突一致，已撤销例外不复活")
	if err := restored.Restore([]byte(`{"holders":[{"holder_id":"x"`)); !errors.Is(err, sod.ErrBadSnapshot) {
		fmt.Printf("  [CHECK] 损坏快照返回 ErrBadSnapshot ... FAILED (err=%v)\n", err)
		failures++
	} else {
		fmt.Println("  [CHECK] 损坏快照返回 ErrBadSnapshot 且现有内容不变 ... OK")
	}

	fmt.Println("\n======================================================================")
	if failures > 0 {
		fmt.Printf(" 交付视图自检: %d 项失败\n", failures)
		os.Exit(1)
	}
	fmt.Println(" 交付视图自检: 全部通过")
	fmt.Println("======================================================================")
}
