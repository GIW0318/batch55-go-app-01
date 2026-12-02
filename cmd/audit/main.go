package main

import (
	"fmt"
	"os"
	"time"

	impl "gsb/batch55-go-app-org-07"
)

var cst = time.FixedZone("Asia/Shanghai", 8*60*60)

func ts(month, day, hour, minute int) int64 {
	return time.Date(2026, time.Month(month), day, hour, minute, 0, 0, cst).Unix()
}

func fmtTS(at int64) string {
	if at == 0 {
		return "-"
	}
	return time.Unix(at, 0).In(cst).Format("2006-01-02 15:04")
}

func logf(format string, args ...any) {
	fmt.Printf(format+"\n", args...)
}

func stateName(state impl.ApprovalState) string {
	switch state {
	case impl.ApprovalSubmitted:
		return "submitted(已提交)"
	case impl.ApprovalInProgress:
		return "in_progress(审批中)"
	case impl.ApprovalApproved:
		return "approved(已批准)"
	case impl.ApprovalRejected:
		return "rejected(已拒绝)"
	case impl.ApprovalWithdrawn:
		return "withdrawn(已撤回)"
	case impl.ApprovalExhausted:
		return "exhausted_manual(待裁决)"
	default:
		return fmt.Sprintf("unknown(%d)", int(state))
	}
}

func nodeStateName(state impl.NodeState) string {
	if state == impl.NodeInvalid {
		return "invalid(失效)"
	}
	return "available(可用)"
}

func check(cond bool, msg string) {
	if !cond {
		fmt.Fprintln(os.Stderr, "AUDIT CHECK FAILED:", msg)
		os.Exit(1)
	}
}

// addEdge 登记并立即激活一条管理边，返回边 ID。
func addEdge(o *impl.OrgManagementChainSnapshot, employee, manager string, at int64) string {
	edge, err := o.RegisterEdge(employee, manager, at)
	if err != nil {
		panic(err)
	}
	active, err := o.ActivateEdge(edge.EdgeID, at)
	if err != nil {
		panic(err)
	}
	return active.EdgeID
}

func printFrozenChain(o *impl.OrgManagementChainSnapshot, requestID, label string) {
	chain, err := o.Chain(requestID)
	if err != nil {
		panic(err)
	}
	logf("    %s（共 %d 级，顺序冻结）:", label, len(chain))
	for _, node := range chain {
		logf("      L%d 审批人=%-8s 节点状态=%-16s 来源边=%s", node.Level, node.EmployeeID, nodeStateName(node.State), node.SourceEdgeID)
	}
}

func printTraces(view impl.ApprovalView) {
	for _, trace := range view.Traces {
		switch trace.Kind {
		case impl.TraceNodeInvalid:
			logf("      痕迹[失效登记] L%d %s 于 %s 被标记失效（首次失效时刻 %s）",
				trace.Level, trace.ApproverID, fmtTS(trace.At), fmtTS(trace.InvalidatedAt))
		case impl.TraceDegradeSkip:
			to := trace.ToApprover
			if to == "" {
				to = "<快照内无可用者>"
			}
			logf("      痕迹[降级跳过] L%d %s（失效于 %s）在 %s 推进时被跳过：%s -> %s",
				trace.Level, trace.ApproverID, fmtTS(trace.InvalidatedAt), fmtTS(trace.At),
				orDash(trace.FromApprover), to)
		case impl.TraceFallback:
			logf("      痕迹[兜底触发] 策略=%s 目标状态=%s 时刻=%s",
				policyName(trace.Policy), stateName(trace.State), fmtTS(trace.At))
			logf("        原因: %s", trace.Reason)
		case impl.TraceWithdraw:
			logf("      痕迹[撤回] 提交人 %s 于 %s 撤回", trace.ApproverID, fmtTS(trace.At))
		case impl.TraceAdjudicate:
			logf("      痕迹[人工裁决] 裁决人=%s 结论=%s 时刻=%s", trace.ApproverID, stateName(trace.State), fmtTS(trace.At))
		case impl.TraceVacationNote:
			logf("      痕迹[休假代理排除] L%d 主管 %s 休假代理信息：%s", trace.Level, trace.ApproverID, trace.Reason)
		}
	}
}

func policyName(policy impl.FallbackPolicy) string {
	if policy == impl.FallbackAutoReject {
		return "auto_reject(自动拒绝)"
	}
	return "manual(人工裁决)"
}

func orDash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

type summaryRow struct {
	ID        string
	Requester string
	Chain     string
	Invalid   string
	Degrade   string
	Final     string
	Fallback  string
}

func approveMust(o *impl.OrgManagementChainSnapshot, requestID, approver string, at int64) impl.ApprovalView {
	view, err := o.Approve(requestID, approver, at)
	if err != nil {
		panic(fmt.Sprintf("Approve(%s,%s): %v", requestID, approver, err))
	}
	return view
}

func main() {
	logf("==================================================================================")
	logf("模块 gsb/batch55-go-app-org-07 · 文件 org_management_chain_snapshot.go")
	logf("链快照与失效降级 · 逐单审计重建报告（由 cmd/audit 可复跑生成）")
	logf("时间轴：2026-11-01 组织生效 ~ 2026-12-03 审计日（Asia/Shanghai）")
	logf("==================================================================================")

	o := impl.NewOrgManagementChainSnapshot()

	// ---- 组织图准备：A 单的旧三级链（上周批次共用的旧主管线） ----
	addEdge(o, "E-100", "M-1", ts(11, 1, 9, 0))
	addEdge(o, "M-1", "M-2", ts(11, 1, 9, 1))
	addEdge(o, "M-2", "M-3", ts(11, 1, 9, 2))
	// A 单更替后的新主管线（新单才会用到）
	addEdge(o, "M-9", "M-8", ts(11, 1, 9, 3))
	addEdge(o, "M-8", "M-7", ts(11, 1, 9, 4))

	// ---- B/C/D 各自独立的三级链：人事失效事件互不串扰 ----
	addEdge(o, "E-200", "B-M1", ts(11, 1, 9, 5))
	addEdge(o, "B-M1", "B-M2", ts(11, 1, 9, 6))
	addEdge(o, "B-M2", "B-M3", ts(11, 1, 9, 7))
	addEdge(o, "E-300", "C-M1", ts(11, 1, 9, 8))
	addEdge(o, "C-M1", "C-M2", ts(11, 1, 9, 9))
	addEdge(o, "C-M2", "C-M3", ts(11, 1, 9, 10))
	addEdge(o, "E-400", "D-M1", ts(11, 1, 9, 11))
	addEdge(o, "D-M1", "D-M2", ts(11, 1, 9, 12))
	addEdge(o, "D-M2", "D-M3", ts(11, 1, 9, 13))

	// ---- E 单：一月内两次换主管 + 新主管休假代理 ----
	addEdge(o, "E-500", "W-M1", ts(11, 2, 9, 0))
	addEdge(o, "W-M1", "W-M2", ts(11, 2, 9, 1))
	addEdge(o, "W-M2", "W-M3", ts(11, 2, 9, 2))
	addEdge(o, "N-M9", "N-M8", ts(11, 2, 9, 3))
	addEdge(o, "N-M8", "N-M7", ts(11, 2, 9, 4))
	addEdge(o, "N-M10", "N-M11", ts(11, 2, 9, 5))
	addEdge(o, "N-M11", "N-M12", ts(11, 2, 9, 6))
	check(o.RegisterVacation("N-M10", "P-VAC", ts(12, 1, 0, 0), ts(12, 10, 23, 59)) == nil, "register vacation")

	rows := make([]summaryRow, 0, 7)

	// ================= 上周批次提交（2026-11-24 10:00） =================
	batchAt := ts(11, 24, 10, 0)
	logf("\n[批次提交] 2026-11-24 10:00 上周批次 A/B/C/D 同时提交，各自冻结快照")
	viewA, err := o.Submit("R-20261124-A", "E-100", 12000, impl.FallbackManual, batchAt)
	check(err == nil, "submit A: "+fmt.Sprint(err))
	viewB, err := o.Submit("R-20261124-B", "E-200", 8600, impl.FallbackManual, batchAt+60)
	check(err == nil, "submit B: "+fmt.Sprint(err))
	viewC, err := o.Submit("R-20261124-C", "E-300", 32000, impl.FallbackAutoReject, batchAt+120)
	check(err == nil, "submit C: "+fmt.Sprint(err))
	viewD, err := o.Submit("R-20261124-D", "E-400", 15000, impl.FallbackManual, batchAt+180)
	check(err == nil, "submit D: "+fmt.Sprint(err))
	_ = viewA
	_ = viewB
	_ = viewC
	_ = viewD

	// ================= 单据 A：新旧主管边界 =================
	logf("\n------------------------------------------------------------------------------------")
	logf("[单据 A] R-20261124-A  主管更替边界：旧单仍走提交时冻结的旧链 M-1->M-2->M-3")
	logf("  提交时刻=%s 提交人=E-100 金额=12000 兜底策略=人工", fmtTS(batchAt))
	printFrozenChain(o, "R-20261124-A", "提交时冻结链")

	changeAt := ts(11, 27, 10, 0)
	retired, err := o.RetireEdge("E-100", changeAt)
	check(err == nil, "retire old E-100 edge: "+fmt.Sprint(err))
	logf("  主管更替 @%s：停用旧边 %s（E-100->M-1, 状态=%s, 被替代时刻=%s；旧边不删除）",
		fmtTS(changeAt), retired.EdgeID, edgeStateName(retired.State), fmtTS(retired.SupersededAt))
	newEdge, err := o.RegisterEdge("E-100", "M-9", changeAt)
	check(err == nil, "register new edge: "+fmt.Sprint(err))
	activated, err := o.ActivateEdge(newEdge.EdgeID, changeAt+3600)
	check(err == nil, "activate new edge: "+fmt.Sprint(err))
	logf("  激活新边 %s（E-100->M-9）@%s；此时若再激活第二条生效边将返回 ErrEffectiveEdgeExists",
		activated.EdgeID, fmtTS(changeAt+3600))
	historyEdge, err := o.EffectiveEdge("E-100", ts(11, 26, 12, 0))
	check(err == nil && historyEdge.ManagerID == "M-1", "historical edge query must return old M-1")
	logf("  历史链查询 EffectiveEdge(E-100, 2026-11-26 12:00) => 旧边经理=%s（被替代边保留可查）", historyEdge.ManagerID)
	if _, err := o.ActivateEdge(newEdge.EdgeID, changeAt+7200); err != nil {
		// 同一条边幂等激活不报错；下面用一条全新候选边验证重复生效拦截
	}
	dup, err := o.RegisterEdge("E-100", "M-DUP", changeAt+7200)
	check(err == nil, "register dup candidate")
	_, dupErr := o.ActivateEdge(dup.EdgeID, changeAt+7300)
	check(dupErr != nil, "second effective edge must be rejected")
	logf("  重复生效边拦截：ActivateEdge(E-100->M-DUP) => %v", dupErr)

	// 新单按新组织图冻结
	newView, err := o.Submit("R-20261127-NEW", "E-100", 5000, impl.FallbackManual, changeAt+7200)
	check(err == nil, "submit new order: "+fmt.Sprint(err))
	logf("  更替后新单 R-20261127-NEW 提交 @%s，冻结链为新主管线：", fmtTS(changeAt+7200))
	for _, node := range newView.Chain {
		logf("      L%d 审批人=%s 来源边=%s", node.Level, node.EmployeeID, node.SourceEdgeID)
	}
	oldChain, _ := o.Chain("R-20261124-A")
	check(oldChain[0].EmployeeID == "M-1" && oldChain[2].EmployeeID == "M-3", "A snapshot must stay old chain")
	logf("  边界校验：旧单 A 链首仍=%s、链尾仍=%s，未被重新解析给新主管 M-9", oldChain[0].EmployeeID, oldChain[2].EmployeeID)

	approveMust(o, "R-20261124-A", "M-1", ts(11, 28, 10, 0))
	vA2 := approveMust(o, "R-20261124-A", "M-2", ts(11, 28, 11, 0))
	check(vA2.CurrentApprover == "M-3", "A current after M-2 = M-3")
	vAFinal := approveMust(o, "R-20261124-A", "M-3", ts(11, 28, 12, 0))
	check(vAFinal.State == impl.ApprovalApproved, "A must be approved")
	logf("  旧单 A 按旧快照逐级审批：M-1@11-28 10:00 -> M-2@11:00 -> M-3@12:00 => %s", stateName(vAFinal.State))
	for _, step := range []struct {
		who string
		at  int64
	}{
		{"M-9", ts(11, 28, 13, 0)},
		{"M-8", ts(11, 28, 14, 0)},
		{"M-7", ts(11, 28, 15, 0)},
	} {
		approveMust(o, "R-20261127-NEW", step.who, step.at)
	}
	vNewFinal, _ := o.Request("R-20261127-NEW")
	check(vNewFinal.State == impl.ApprovalApproved, "new order must be approved via new chain")
	logf("  新单 R-20261127-NEW 按新快照 M-9->M-8->M-7 走完 => %s", stateName(vNewFinal.State))
	rows = append(rows, summaryRow{
		ID: "R-20261124-A", Requester: "E-100", Chain: "M-1→M-2→M-3(旧边)",
		Invalid: "无", Degrade: "无（逐级审批）", Final: stateName(vAFinal.State), Fallback: "未触发",
	})
	rows = append(rows, summaryRow{
		ID: "R-20261127-NEW", Requester: "E-100", Chain: "M-9→M-8→M-7(新边)",
		Invalid: "无", Degrade: "无（新单边界对照）", Final: stateName(vNewFinal.State), Fallback: "未触发",
	})

	// ================= 单据 B：二级离职，快照内降级 =================
	logf("\n------------------------------------------------------------------------------------")
	logf("[单据 B] R-20261124-B  二级审批人 B-M2 离职：只在原快照内向后降级到 B-M3，不转链耗尽")
	logf("  提交时刻=%s 提交人=E-200 金额=8600 兜底策略=人工", fmtTS(batchAt+60))
	printFrozenChain(o, "R-20261124-B", "提交时冻结链")
	leaveAt := ts(11, 29, 9, 0)
	countB, err := o.InvalidateApprover("B-M2", leaveAt)
	check(err == nil, "invalidate B-M2: "+fmt.Sprint(err))
	vBAfterInvalid, _ := o.Request("R-20261124-B")
	logf("  离职事件 @%s InvalidateApprover(B-M2) 影响单据数=%d", fmtTS(leaveAt), countB)
	logf("  此时 B-M2 是未来节点（当前轮次在 B-M1）：单据当前节点=%s，链位置不变", vBAfterInvalid.CurrentApprover)
	printTraces(vBAfterInvalid)

	vB1 := approveMust(o, "R-20261124-B", "B-M1", ts(11, 29, 10, 0))
	check(vB1.CurrentApprover == "B-M3", "B degrade target must be B-M3")
	logf("  B-M1 审批通过 @%s 后，按快照顺序跨过失效的 B-M2，当前节点降级为=%s", fmtTS(ts(11, 29, 10, 0)), vB1.CurrentApprover)
	vBFinal := approveMust(o, "R-20261124-B", "B-M3", ts(11, 29, 11, 0))
	check(vBFinal.State == impl.ApprovalApproved, "B must be approved via degraded snapshot")
	logf("  降级后节点 B-M3 审批 @%s => %s（未跨快照补入新组织图人员）", fmtTS(ts(11, 29, 11, 0)), stateName(vBFinal.State))
	logf("  完整降级痕迹：")
	printTraces(vBFinal)
	rows = append(rows, summaryRow{
		ID: "R-20261124-B", Requester: "E-200", Chain: "B-M1→B-M2→B-M3",
		Invalid: "B-M2(L2) @2026-11-29 09:00",
		Degrade: "B-M1 通过后跳过 B-M2 → B-M3",
		Final:   stateName(vBFinal.State), Fallback: "未触发（快照内仍有可用者）",
	})

	// ================= 单据 C：全链失效，自动拒绝 =================
	logf("\n------------------------------------------------------------------------------------")
	logf("[单据 C] R-20261124-C  快照三级节点全部失效：按 auto_reject 兜底转已拒绝并记链耗尽")
	logf("  提交时刻=%s 提交人=E-300 金额=32000 兜底策略=自动拒绝", fmtTS(batchAt+120))
	printFrozenChain(o, "R-20261124-C", "提交时冻结链")
	cSteps := []struct {
		who string
		at  int64
	}{
		{"C-M1", ts(11, 30, 9, 0)},
		{"C-M2", ts(11, 30, 9, 5)},
		{"C-M3", ts(11, 30, 9, 10)},
	}
	for _, step := range cSteps {
		cnt, err := o.InvalidateApprover(step.who, step.at)
		check(err == nil, "invalidate C: "+fmt.Sprint(err))
		vStep, _ := o.Request("R-20261124-C")
		logf("  失效 %s @%s 影响单据数=%d -> 单据状态=%s 当前节点=%q",
			step.who, fmtTS(step.at), cnt, stateName(vStep.State), orDash(vStep.CurrentApprover))
	}
	vCFinal, _ := o.Request("R-20261124-C")
	check(vCFinal.State == impl.ApprovalRejected, "C must be auto rejected")
	check(vCFinal.Fallback == impl.FallbackAutoReject && vCFinal.FallbackAt == cSteps[2].at, "C fallback policy/time")
	logf("  兜底结果：%s；兜底触发时刻=%s", stateName(vCFinal.State), fmtTS(vCFinal.FallbackAt))
	logf("  链耗尽原因：%s", vCFinal.ExhaustionReason)
	logf("  完整留痕：")
	printTraces(vCFinal)
	rows = append(rows, summaryRow{
		ID: "R-20261124-C", Requester: "E-300", Chain: "C-M1→C-M2→C-M3",
		Invalid:  "C-M1/L1、C-M2/L2、C-M3/L3 @2026-11-30 09:00~09:10",
		Degrade:  "C-M1→(跨C-M2)→C-M3；C-M3 失效后快照内无可用者",
		Final:    stateName(vCFinal.State),
		Fallback: fmt.Sprintf("auto_reject @%s，链耗尽原因已记录", fmtTS(vCFinal.FallbackAt)),
	})

	// ================= 单据 D：全链失效，人工兜底 + 裁决闭环 =================
	logf("\n------------------------------------------------------------------------------------")
	logf("[单据 D] R-20261124-D  快照三级节点全部失效：按 manual 兜底转待裁决并留痕，随后人工裁决")
	logf("  提交时刻=%s 提交人=E-400 金额=15000 兜底策略=人工裁决", fmtTS(batchAt+180))
	printFrozenChain(o, "R-20261124-D", "提交时冻结链")
	dSteps := []struct {
		who string
		at  int64
	}{
		{"D-M1", ts(12, 1, 9, 0)},
		{"D-M2", ts(12, 1, 9, 5)},
		{"D-M3", ts(12, 1, 9, 10)},
	}
	for _, step := range dSteps {
		cnt, err := o.InvalidateApprover(step.who, step.at)
		check(err == nil, "invalidate D: "+fmt.Sprint(err))
		vStep, _ := o.Request("R-20261124-D")
		logf("  失效 %s @%s 影响单据数=%d -> 单据状态=%s 当前节点=%q",
			step.who, fmtTS(step.at), cnt, stateName(vStep.State), orDash(vStep.CurrentApprover))
	}
	vDExhausted, _ := o.Request("R-20261124-D")
	check(vDExhausted.State == impl.ApprovalExhausted, "D must be exhausted manual")
	logf("  兜底结果：%s；触发时刻=%s", stateName(vDExhausted.State), fmtTS(vDExhausted.FallbackAt))
	logf("  链耗尽原因：%s", vDExhausted.ExhaustionReason)
	adjudicateAt := ts(12, 2, 14, 0)
	vDFinal, err := o.Adjudicate("R-20261124-D", "AUDITOR-01", true, adjudicateAt)
	check(err == nil, "adjudicate D: "+fmt.Sprint(err))
	check(vDFinal.State == impl.ApprovalApproved, "D adjudicated approve")
	logf("  人工裁决员 AUDITOR-01 于 %s 裁决批准 -> %s（兜底留痕与裁决决策均保留）", fmtTS(adjudicateAt), stateName(vDFinal.State))
	logf("  完整留痕：")
	printTraces(vDFinal)
	rows = append(rows, summaryRow{
		ID: "R-20261124-D", Requester: "E-400", Chain: "D-M1→D-M2→D-M3",
		Invalid:  "D-M1/L1、D-M2/L2、D-M3/L3 @2026-12-01 09:00~09:10",
		Degrade:  "逐级降级至 D-M3 后失效，快照耗尽",
		Final:    stateName(vDFinal.State) + "（人工裁决批准）",
		Fallback: fmt.Sprintf("manual→待裁决 @%s；AUDITOR-01 于 %s 裁决", fmtTS(vDExhausted.FallbackAt), fmtTS(adjudicateAt)),
	})

	// ================= 单据 E：一月两次换主管 + 休假代理 =================
	logf("\n------------------------------------------------------------------------------------")
	logf("[单据 E] R-20261125-EA / R-20261203-EB  一月内两次换主管：旧单不改；休假代理不入快照")
	eaAt := ts(11, 25, 10, 0)
	_, err = o.Submit("R-20261125-EA", "E-500", 20000, impl.FallbackManual, eaAt)
	check(err == nil, "submit EA: "+fmt.Sprint(err))
	logf("  旧单 EA 提交 @%s（第一次换主管之前），提交时冻结链：", fmtTS(eaAt))
	printFrozenChain(o, "R-20261125-EA", "提交时冻结链")

	change1 := ts(11, 28, 9, 0)
	if _, err := o.RetireEdge("E-500", change1); err != nil {
		panic(err)
	}
	e1edge, err := o.RegisterEdge("E-500", "N-M9", change1)
	check(err == nil, "E change1 register")
	if _, err := o.ActivateEdge(e1edge.EdgeID, change1+600); err != nil {
		panic(err)
	}
	logf("  第一次换主管 @%s：E-500 旧边 W-M1 停用，新边 E-500->N-M9 生效", fmtTS(change1))

	change2 := ts(12, 2, 10, 0)
	if _, err := o.RetireEdge("E-500", change2); err != nil {
		panic(err)
	}
	e2edge, err := o.RegisterEdge("E-500", "N-M10", change2)
	check(err == nil, "E change2 register")
	if _, err := o.ActivateEdge(e2edge.EdgeID, change2+600); err != nil {
		panic(err)
	}
	logf("  第二次换主管 @%s（距第一次 4 天，同一月内）：E-500->N-M9 停用，E-500->N-M10 生效", fmtTS(change2))

	// 旧单 EA 在两次更替之间/之后仍按 W 链走完
	for _, step := range []struct {
		who string
		at  int64
	}{
		{"W-M1", ts(11, 29, 14, 0)},
		{"W-M2", ts(11, 29, 15, 0)},
		{"W-M3", ts(11, 29, 16, 0)},
	} {
		approveMust(o, "R-20261125-EA", step.who, step.at)
	}
	vEAFinal, _ := o.Request("R-20261125-EA")
	check(vEAFinal.State == impl.ApprovalApproved, "EA old order approved on old snapshot")
	logf("  旧单 EA 于 11-29 按原快照 W-M1->W-M2->W-M3 走完 => %s（两次换主管均不改旧单）", stateName(vEAFinal.State))

	ebAt := ts(12, 3, 9, 0)
	proxy, onLeave := o.VacationProxy("N-M10", ebAt)
	check(onLeave && proxy == "P-VAC", "N-M10 must be on vacation with P-VAC at EB submit")
	vEB, err := o.Submit("R-20261203-EB", "E-500", 9000, impl.FallbackManual, ebAt)
	check(err == nil, "submit EB: "+fmt.Sprint(err))
	logf("  新单 EB 提交 @%s；新主管 N-M10 处于休假代理期，代理人=%s（代理不写入快照）", fmtTS(ebAt), proxy)
	for _, node := range vEB.Chain {
		check(node.EmployeeID != "P-VAC", "proxy P-VAC must never be a chain node")
		logf("      L%d 审批人=%s 来源边=%s", node.Level, node.EmployeeID, node.SourceEdgeID)
	}
	check(vEB.Chain[0].EmployeeID == "N-M10", "EB chain head must be real manager N-M10")
	for _, step := range []struct {
		who string
		at  int64
	}{
		{"N-M10", ts(12, 3, 10, 0)},
		{"N-M11", ts(12, 3, 11, 0)},
		{"N-M12", ts(12, 3, 12, 0)},
	} {
		approveMust(o, "R-20261203-EB", step.who, step.at)
	}
	vEBFinal, _ := o.Request("R-20261203-EB")
	check(vEBFinal.State == impl.ApprovalApproved, "EB approved")
	logf("  新单 EB 按真实主管链 N-M10->N-M11->N-M12 走完 => %s；快照中无代理 P-VAC", stateName(vEBFinal.State))
	logf("  休假排除留痕：")
	printTraces(vEBFinal)
	rows = append(rows, summaryRow{
		ID: "R-20261125-EA", Requester: "E-500", Chain: "W-M1→W-M2→W-M3(提交时旧边)",
		Invalid: "无", Degrade: "无（期间两次换主管，旧单不变）",
		Final: stateName(vEAFinal.State), Fallback: "未触发",
	})
	rows = append(rows, summaryRow{
		ID: "R-20261203-EB", Requester: "E-500", Chain: "N-M10→N-M11→N-M12(第二次换主管新边)",
		Invalid: "无", Degrade: "无（N-M10 休假代理 P-VAC 未入快照）",
		Final: stateName(vEBFinal.State), Fallback: "未触发",
	})

	// ================= 逐单汇总表 =================
	logf("\n==================================================================================")
	logf("逐单审计汇总（提交时链 / 失效节点 / 降级后节点 / 兜底结果）")
	logf("==================================================================================")
	logf("%-16s %-8s %-34s %-42s %-46s %-22s %s", "单据", "提交人", "提交时冻结链", "失效节点", "降级路径/降级后节点", "最终状态", "兜底结果")
	for _, row := range rows {
		logf("%-16s %-8s %-34s %-42s %-46s %-22s %s", row.ID, row.Requester, row.Chain, row.Invalid, row.Degrade, row.Final, row.Fallback)
	}

	// ================= 快照/恢复补跑自检 =================
	data, err := o.Snapshot()
	check(err == nil, "snapshot: "+fmt.Sprint(err))
	restored := impl.NewOrgManagementChainSnapshot()
	check(restored.Restore(data) == nil, "restore")
	for _, id := range []string{
		"R-20261124-A", "R-20261127-NEW", "R-20261124-B", "R-20261124-C",
		"R-20261124-D", "R-20261125-EA", "R-20261203-EB",
	} {
		before, err := o.Request(id)
		check(err == nil, "request "+id)
		after, err := restored.Request(id)
		check(err == nil, "restored request "+id)
		check(after.State == before.State && after.CurrentApprover == before.CurrentApprover, "restore state/current for "+id)
		chainBefore, _ := o.Chain(id)
		chainAfter, _ := restored.Chain(id)
		check(len(chainAfter) == len(chainBefore), "restore chain length "+id)
		for i := range chainBefore {
			check(chainAfter[i].EmployeeID == chainBefore[i].EmployeeID && chainAfter[i].SourceEdgeID == chainBefore[i].SourceEdgeID,
				"restore frozen node "+id)
		}
	}
	logf("\n恢复补跑自检通过：Snapshot/Restore 后 7 张单据的状态、当前节点、链顺序与来源边全部一致，当前节点无回退、终态决策无翻转。")
	logf("审计重建完成：全部断言通过。")
}

func edgeStateName(state impl.EdgeState) string {
	switch state {
	case impl.EdgePending:
		return "pending(待生效)"
	case impl.EdgeEffective:
		return "effective(生效)"
	case impl.EdgeSuperseded:
		return "superseded(被替代)"
	default:
		return fmt.Sprintf("unknown(%d)", int(state))
	}
}
