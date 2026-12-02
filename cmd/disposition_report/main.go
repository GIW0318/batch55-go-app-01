package main

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	org "gsb/batch55-go-app-org-06"
)

type receiptLog struct {
	records []org.RevokeReceipt
}

func (l *receiptLog) add(receipt org.RevokeReceipt) {
	l.records = append(l.records, receipt)
}

func (l *receiptLog) statusFor(entitlementID, system string) string {
	parts := make([]string, 0)
	for _, receipt := range l.records {
		if receipt.EntitlementID != entitlementID || receipt.System != system {
			continue
		}
		mark := "成功"
		if !receipt.OK {
			mark = "失败"
		}
		parts = append(parts, fmt.Sprintf("%s@%sUTC", mark, receipt.At.UTC().Format("01-02 15:04")))
	}
	if len(parts) == 0 {
		return "无回执"
	}
	return strings.Join(parts, "；")
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "report fatal:", err)
		os.Exit(1)
	}
}

func stateCN(state string) string {
	switch state {
	case org.TransferPending:
		return "待生效"
	case org.TransferApplying:
		return "生效中（回执/补偿进行中）"
	case org.TransferEffective:
		return "已生效（全部回收完成）"
	case org.TransferRevoked:
		return "已撤销"
	default:
		return state
	}
}

type detailRow struct {
	category string
	id       string
	system   string
	action   string
	receipt  string
	owner    string
	source   string
}

func main() {
	cfg := org.OrgConfig{MaxExceptionRetention: 90 * 24 * time.Hour}
	ledger := org.NewOrgTransferAccessRebaseline(cfg)
	log := &receiptLog{}

	t0 := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	effectiveAt := t0.Add(24 * time.Hour)
	const (
		transferID   = "TR-20260602-007"
		employeeID   = "emp-1024"
		fromPosition = "pos-contract-researcher"
		fromVersion  = "v1"
		toPosition   = "pos-contract-review"
		toVersion    = "v2"
	)

	must(ledger.PublishBaseline(fromPosition, fromVersion, []org.BaselineEntitlement{
		{ID: "ent_contract_lib", System: "contract-library"},
		{ID: "ent_crm_export", System: "crm"},
		{ID: "ent_legacy_vault", System: "vault"},
		{ID: "ent_contract_search", System: "contract-library"},
	}))
	must(ledger.PublishBaseline(toPosition, toVersion, []org.BaselineEntitlement{
		{ID: "ent_contract_search", System: "contract-library"},
		{ID: "ent_review_queue", System: "review-system"},
		{ID: "ent_approval_flow", System: "workflow"},
	}))
	must(ledger.AssignPosition(employeeID, fromPosition))

	order, err := ledger.RegisterTransfer(transferID, employeeID, fromPosition, toPosition, effectiveAt)
	must(err)

	// Rule 11: a new baseline version is published on the effective day on
	// both sides; the order keeps the versions frozen at registration.
	must(ledger.PublishBaseline(fromPosition, "v2", []org.BaselineEntitlement{
		{ID: "ent_contract_lib", System: "contract-library"},
		{ID: "ent_crm_export", System: "crm"},
		{ID: "ent_legacy_vault", System: "vault"},
		{ID: "ent_contract_search", System: "contract-library"},
		{ID: "ent_policy_pack", System: "policy-hub"},
	}))
	must(ledger.PublishBaseline(toPosition, "v3", []org.BaselineEntitlement{
		{ID: "ent_contract_search", System: "contract-library"},
		{ID: "ent_review_queue", System: "review-system"},
		{ID: "ent_approval_flow", System: "workflow"},
		{ID: "ent_risk_check", System: "risk-engine"},
	}))

	exceptionUntil := effectiveAt.Add(60 * 24 * time.Hour)
	exception, err := ledger.BindException(transferID, "ent_legacy_vault", "ops-li", exceptionUntil)
	must(err)

	diff, err := ledger.PreviewDifference(transferID)
	must(err)

	if _, err := ledger.ApplyTransfer(transferID, effectiveAt); err != nil {
		must(err)
	}
	receiptOK, err := ledger.RecordReceipt(transferID, "ent_contract_lib", "contract-library", true, effectiveAt.Add(2*time.Hour))
	must(err)
	log.add(receiptOK)
	receiptFail, err := ledger.RecordReceipt(transferID, "ent_crm_export", "crm", false, effectiveAt.Add(3*time.Hour))
	must(err)
	log.add(receiptFail)

	progress, err := ledger.ApplyTransfer(transferID, effectiveAt.Add(4*time.Hour))
	must(err)
	finalOrder, _ := ledger.TransferOf(transferID)
	exceptions := ledger.ExceptionsOf(transferID)
	grants := ledger.EntitlementsOf(employeeID)

	sourceByID := make(map[string]string, len(grants))
	for _, grant := range grants {
		sourceByID[grant.ID] = grant.Source
	}
	revokedIDs := make(map[string]bool)
	for _, item := range progress.Revoked {
		revokedIDs[item.ID] = true
	}
	pendingIDs := make(map[string]bool)
	for _, item := range progress.PendingRevokes {
		pendingIDs[item.ID] = true
	}
	exceptedIDs := make(map[string]org.ExceptionGrant)
	for _, ex := range exceptions {
		exceptedIDs[ex.EntitlementID] = ex
	}

	oldRevoke := make([]org.BaselineEntitlement, 0)
	for _, item := range diff.Revoke {
		if _, excepted := exceptedIDs[item.ID]; excepted {
			continue
		}
		oldRevoke = append(oldRevoke, item)
	}

	var out strings.Builder
	w := func(format string, args ...any) {
		fmt.Fprintf(&out, format+"\n", args...)
	}

	w("======================================================================================")
	w("调岗单逐项权益处置表  模块 gsb/batch55-go-app-org-06  包 task")
	w("======================================================================================")
	w("调岗单号        : %s", transferID)
	w("员工            : %s", employeeID)
	w("岗位迁移        : %s@%s -> %s@%s（登记时冻结，全程按冻结版本求差）", fromPosition, order.FromVersion, toPosition, order.ToVersion)
	w("生效时刻        : %s UTC", effectiveAt.Format("2006-01-02 15:04:05"))
	w("例外保留硬上限  : %.0f 天；本单例外截止 %s UTC（留存 %.0f 天）", cfg.MaxExceptionRetention.Hours()/24, exception.Until.UTC().Format("2006-01-02 15:04"), exception.Until.Sub(effectiveAt).Hours()/24)
	w("生效日新版本    : %s 发布 %s@v2、%s@v3；规则11 不改写本单回收/授予集合", effectiveAt.Format("2006-01-02"), fromPosition, toPosition)
	w("调岗单状态      : %s = %s", finalOrder.State, stateCN(finalOrder.State))
	w("")

	w("一、四列处置总表（旧基线专有 / 新基线授予 / 共同保留 / 例外承接 各一列，逐系统回执状态单列）")
	w("")
	w("| 旧基线专有（回收清单） | 逐系统回执状态 | 新基线授予 | 共同保留 | 例外承接 |")
	w("| --- | --- | --- | --- | --- |")
	rows := max3(len(oldRevoke), len(diff.Grant), len(diff.Keep), len(exceptions))
	for i := 0; i < rows; i++ {
		oldCell, receiptCell := "—", "—"
		if i < len(oldRevoke) {
			item := oldRevoke[i]
			verdict := "待回收"
			if revokedIDs[item.ID] {
				verdict = "已回收（成功回执并移除）"
			} else if pendingIDs[item.ID] {
				verdict = "未完成（失败/待补偿，旧权益保留）"
			}
			oldCell = fmt.Sprintf("%s [%s] → %s", item.ID, item.System, verdict)
			receiptCell = fmt.Sprintf("%s 系统回执：%s", item.System, log.statusFor(item.ID, item.System))
		}
		grantCell := "—"
		if i < len(diff.Grant) {
			item := diff.Grant[i]
			grantCell = fmt.Sprintf("%s [%s] → 已授予（来源 %s）", item.ID, item.System, org.SourceGrant)
		}
		keepCell := "—"
		if i < len(diff.Keep) {
			item := diff.Keep[i]
			keepCell = fmt.Sprintf("%s [%s] → 共同保留一条，不重复授予", item.ID, item.System)
		}
		excCell := "—"
		if i < len(exceptions) {
			ex := exceptions[i]
			excCell = fmt.Sprintf("%s [%s] 责任人=%s 截止=%s → 例外承接（%s）",
				ex.EntitlementID, revokeSystemOf(diff, ex.EntitlementID), ex.OwnerID,
				ex.Until.UTC().Format("2006-01-02 15:04"), ex.State)
		}
		w("| %s | %s | %s | %s | %s |", oldCell, receiptCell, grantCell, keepCell, excCell)
	}
	w("")

	detail := make([]detailRow, 0, len(diff.Revoke)+len(diff.Grant)+len(diff.Keep))
	for _, item := range oldRevoke {
		action := "生成待回收项；等待逐系统回执"
		source := sourceByID[item.ID]
		if revokedIDs[item.ID] {
			action = "成功回执：移除旧权益，记为已回收"
			source = "（已移除）"
		} else if pendingIDs[item.ID] {
			action = "失败回执：保留旧权益，与新权益形成双重权限，等待补偿"
		}
		detail = append(detail, detailRow{
			category: "旧基线专有·回收", id: item.ID, system: item.System,
			action: action, receipt: log.statusFor(item.ID, item.System),
			owner: "—", source: sourceOrPosition(source, item.System),
		})
	}
	for _, ex := range exceptions {
		detail = append(detail, detailRow{
			category: "例外承接", id: ex.EntitlementID, system: revokeSystemOf(diff, ex.EntitlementID),
			action:  "不进入回收清单、不要求回执；生效后以例外来源保留",
			receipt: "免回执（规则10）",
			owner:   fmt.Sprintf("%s / 截止 %s", ex.OwnerID, ex.Until.UTC().Format("2006-01-02 15:04")),
			source:  sourceByID[ex.EntitlementID],
		})
	}
	for _, item := range diff.Grant {
		detail = append(detail, detailRow{
			category: "新基线授予", id: item.ID, system: item.System,
			action:  "全部非例外回收项收到回执后授予（失败时仍授予）",
			receipt: "授予侧，无回收回执", owner: "—", source: sourceByID[item.ID],
		})
	}
	for _, item := range diff.Keep {
		detail = append(detail, detailRow{
			category: "共同保留", id: item.ID, system: item.System,
			action:  "两侧同标识权益保留唯一一条，不重复授予",
			receipt: "无需回收回执", owner: "—", source: sourceByID[item.ID],
		})
	}

	w("二、逐项权益处置明细（含逐系统回执状态单列）")
	w("")
	w("| 处置分类 | 权益ID | 系统 | 处置动作 | 逐系统回执状态 | 责任人/保留截止 | 员工当前来源 |")
	w("| --- | --- | --- | --- | --- | --- | --- |")
	for _, row := range detail {
		w("| %s | %s | %s | %s | %s | %s | %s |",
			row.category, row.id, row.system, row.action, row.receipt, row.owner, row.source)
	}
	w("")

	w("三、完成判定与硬约束校验")
	w("")
	w("[已完成行] 仅包含“已有回执且成功回收”的旧基线专有权益：")
	completed := make([]string, 0)
	for _, item := range oldRevoke {
		if revokedIDs[item.ID] {
			completed = append(completed, fmt.Sprintf("  - %s [%s]：%s，已从 %s 移除并记为已回收",
				item.ID, item.System, log.statusFor(item.ID, item.System), employeeID))
		}
	}
	if len(completed) == 0 {
		w("  - （无）")
	} else {
		w("%s", strings.Join(completed, "\n"))
	}
	w("[未完成/补偿行] 失败或尚无回执的旧权益不得进入已完成行：")
	incomplete := make([]string, 0)
	for _, item := range oldRevoke {
		if pendingIDs[item.ID] || (!revokedIDs[item.ID] && !pendingIDs[item.ID]) {
			incomplete = append(incomplete, fmt.Sprintf("  - %s [%s]：%s；旧权益仍在 %s 手中，新权益已授予 → 双重权限等待补偿，调岗单停留 %s",
				item.ID, item.System, log.statusFor(item.ID, item.System), employeeID, finalOrder.State))
		}
	}
	if len(incomplete) == 0 {
		w("  - （无）")
	} else {
		w("%s", strings.Join(incomplete, "\n"))
	}
	w("[例外承接] 责任人非空且保留期不超过硬上限，例外不进回收清单、不要求回执：")
	for _, ex := range exceptions {
		withinCap := ex.Until.Sub(effectiveAt) <= cfg.MaxExceptionRetention
		w("  - %s [%s]：责任人=%s，截止=%s，留存 %.0f 天，硬上限内=%v，当前来源=%s",
			ex.EntitlementID, revokeSystemOf(diff, ex.EntitlementID), ex.OwnerID,
			ex.Until.UTC().Format("2006-01-02 15:04"), ex.Until.Sub(effectiveAt).Hours()/24, withinCap,
			sourceByID[ex.EntitlementID])
	}
	w("[员工当前权益] %s（按权益ID排序）：", employeeID)
	current := make([]string, 0, len(grants))
	for _, grant := range grants {
		current = append(current, fmt.Sprintf("%s[%s]=%s", grant.ID, grant.System, grant.Source))
	}
	sort.Strings(current)
	w("  - %s", strings.Join(current, ", "))
	receiptedCount, successCount := 0, 0
	for _, item := range oldRevoke {
		hasReceipt := false
		for _, r := range log.records {
			if r.EntitlementID == item.ID && r.System == item.System {
				hasReceipt = true
				if r.OK {
					successCount++
				}
			}
		}
		if hasReceipt {
			receiptedCount++
		}
	}
	w("[硬约束] 非例外回收项回执覆盖 %d/%d；成功 %d 项、失败 %d 项；调岗单状态=%s",
		receiptedCount, len(oldRevoke), successCount, len(oldRevoke)-successCount, finalOrder.State)
	if finalOrder.State == org.TransferEffective {
		w("结论：全部旧专有权益均有成功回执，新权益已授予，调岗单标记已生效。")
	} else {
		w("结论：存在失败/未闭环回收项，即使新权益已授予，调岗单仍保持 %s，不得标记完成；补偿成功回执到达后才转已生效。", org.TransferApplying)
	}

	fmt.Print(out.String())

	// Smoke assertions for the report scenario.
	if finalOrder.State != org.TransferApplying {
		fmt.Fprintf(os.Stderr, "assert: expected applying, got %s\n", finalOrder.State)
		os.Exit(2)
	}
	if len(progress.PendingRevokes) != 1 || progress.PendingRevokes[0].ID != "ent_crm_export" {
		fmt.Fprintf(os.Stderr, "assert: pending revokes = %+v\n", progress.PendingRevokes)
		os.Exit(2)
	}
	if len(progress.Granted) != 2 {
		fmt.Fprintf(os.Stderr, "assert: granted = %+v\n", progress.Granted)
		os.Exit(2)
	}
	for _, ex := range exceptions {
		if ex.OwnerID == "" || ex.Until.Sub(effectiveAt) > cfg.MaxExceptionRetention {
			fmt.Fprintf(os.Stderr, "assert: invalid exception %+v\n", ex)
			os.Exit(2)
		}
	}
}

func revokeSystemOf(diff org.AccessDiff, entitlementID string) string {
	for _, item := range diff.Revoke {
		if item.ID == entitlementID {
			return item.System
		}
	}
	return "—"
}

func sourceOrPosition(source, system string) string {
	if source == "" {
		return org.SourcePosition + "(" + system + ")"
	}
	return source
}

func max3(values ...int) int {
	max := 0
	for _, value := range values {
		if value > max {
			max = value
		}
	}
	return max
}
