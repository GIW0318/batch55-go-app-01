// Command audit reconstructs the privacy processing-agreement incident from
// the internal audit story and prints the sign/freeze comparison table plus
// every activity admission/blocking basis. It drives the real task package
// through the whole lifecycle and asserts the two gates stay independent.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	impl "gsb/batch55-go-app-privacy-10"
)

var auditBase = time.Date(2026, 6, 8, 10, 0, 0, 0, time.UTC)

const (
	scopeData    = "scope-data"
	scopeNew     = "scope-new"
	scopeRevoke  = "scope-revoke"
	attDPNote    = "att-dp-note"
	attDPIA      = "att-dpia"
	attNewTerm   = "att-new-term"
	attRevBreach = "att-rev-breach"
	clawLawful   = "clause-lawful-basis"
	clawRights   = "clause-data-subject-rights"
	clawRetain   = "clause-retention"
	clawExport   = "clause-cross-border-transfer"
	clawGhost    = "clause-ghost-not-in-set"
)

type checkResult struct {
	name   string
	ok     bool
	detail string
}

type report struct {
	builder strings.Builder
	checks  []checkResult
}

func (r *report) printf(format string, args ...any) {
	fmt.Fprintf(&r.builder, format, args...)
}

func (r *report) check(name string, ok bool, detail string) {
	r.checks = append(r.checks, checkResult{name: name, ok: ok, detail: detail})
}

func (r *report) wantError(name string, err error, target error, contains ...string) {
	ok := errors.Is(err, target)
	detail := fmt.Sprintf("err=%v", err)
	if ok {
		for _, sub := range contains {
			if !strings.Contains(err.Error(), sub) {
				ok = false
				detail = fmt.Sprintf("error %q does not contain %q (err=%v)", err.Error(), sub, err)
				break
			}
		}
	}
	r.check(name, ok, detail)
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

func stateLabel(state string) string {
	switch state {
	case impl.AgreementStateDraft:
		return "草稿 draft"
	case impl.AgreementStatePending:
		return "待签署 pending_signature"
	case impl.AgreementStateEffective:
		return "有效 effective"
	case impl.AgreementStateExpired:
		return "已到期 expired"
	case impl.AgreementStateRevoked:
		return "已撤销 revoked"
	default:
		return state
	}
}

func activityStateLabel(state string) string {
	switch state {
	case impl.ActivityStateAdmitted:
		return "已准入 admitted"
	case impl.ActivityStateBlocked:
		return "已阻断 blocked"
	case impl.ActivityStateCompleted:
		return "已完成 completed"
	default:
		return state
	}
}

func main() {
	cfg := impl.AgreementConfig{
		RequiredAttachments: map[string][]string{
			scopeData:   {attDPNote, attDPIA},
			scopeNew:    {attNewTerm},
			scopeRevoke: {attRevBreach},
		},
	}
	g := impl.NewPrivacyProcessingAgreementGate(cfg)
	g.SetNow(auditBase)
	rep := &report{}

	agreeOrder := make([]string, 0)
	agreeNote := make(map[string]string)
	actOrder := make([]string, 0)
	actRec := make(map[string]impl.ProcessingActivity)

	trackAgree := func(id string, note string) {
		agreeOrder = append(agreeOrder, id)
		agreeNote[id] = note
	}
	trackAct := func(a impl.ProcessingActivity) {
		if _, exists := actRec[a.ActivityID]; !exists {
			actOrder = append(actOrder, a.ActivityID)
		}
		actRec[a.ActivityID] = a
	}

	must := func(err error, ctx string) {
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", ctx, err)
			os.Exit(2)
		}
	}

	// ---- Clause sets -------------------------------------------------------
	must(g.RegisterClauseSet(1, []string{clawLawful, clawRights, clawRetain}), "register v1")
	cs1, err := g.CurrentClauseSet()
	must(err, "current v1")
	rep.check("条款集 v1 注册并成为当前", cs1.Version == 1 && len(cs1.ClauseIDs) == 3, fmt.Sprintf("version=%d clauses=%d", cs1.Version, len(cs1.ClauseIDs)))

	// ---- Incident defect A: missing the data-processing description --------
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-missing-note", ProcessorID: "proc-omega", BusinessScope: scopeData,
		ClauseSetVersion: 1, EffectiveUntil: auditBase.Add(24 * time.Hour),
		Attachments: []impl.AttachmentRef{{AttachmentID: attDPIA, ClauseID: clawRights}},
	})
	must(err, "create ag-missing-note")
	trackAgree("ag-missing-note", "签署被拒：必附的《数据处理说明》缺失，协议停在待签署")
	_, err = g.SubmitForSignature("ag-missing-note")
	must(err, "submit ag-missing-note")
	_, err = g.Sign("ag-missing-note")
	rep.wantError("缺陷A 缺数据处理说明→ErrMissingAttachment", err, impl.ErrMissingAttachment, attDPNote)
	if a, ok := g.AgreementState("ag-missing-note"); ok {
		rep.check("缺陷A 拒绝后停在 pending_signature", a.State == impl.AgreementStatePending, "state="+a.State)
	}

	// ---- Incident defect B: attachment references a clause absent from v1 ----
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-ghost-clause", ProcessorID: "proc-omega", BusinessScope: scopeData,
		ClauseSetVersion: 1, EffectiveUntil: auditBase.Add(24 * time.Hour),
		Attachments: []impl.AttachmentRef{
			{AttachmentID: attDPNote, ClauseID: clawLawful},
			{AttachmentID: attDPIA, ClauseID: clawGhost},
		},
	})
	must(err, "create ag-ghost-clause")
	trackAgree("ag-ghost-clause", "签署被拒：附件引用了签署时条款集不存在的条款，协议停在待签署")
	_, err = g.SubmitForSignature("ag-ghost-clause")
	must(err, "submit ag-ghost-clause")
	_, err = g.Sign("ag-ghost-clause")
	rep.wantError("缺陷B 引用不存在条款→ErrUnknownClause", err, impl.ErrUnknownClause, clawGhost)
	if a, ok := g.AgreementState("ag-ghost-clause"); ok {
		rep.check("缺陷B 拒绝后停在 pending_signature", a.State == impl.AgreementStatePending, "state="+a.State)
	}

	// ---- Correct master agreement -----------------------------------------
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-master", ProcessorID: "proc-omega", BusinessScope: scopeData,
		ClauseSetVersion: 1, EffectiveUntil: auditBase.Add(24 * time.Hour),
		Attachments: []impl.AttachmentRef{
			{AttachmentID: attDPNote, ClauseID: clawLawful},
			{AttachmentID: attDPIA, ClauseID: clawRights},
		},
	})
	must(err, "create ag-master")
	trackAgree("ag-master", "签署通过：必附齐全、条款均存在；冻结 v1 条款 3 条与附件 2 份后生效")
	_, err = g.SubmitForSignature("ag-master")
	must(err, "submit ag-master")
	masterSigned, err := g.Sign("ag-master")
	must(err, "sign ag-master")
	rep.check("ag-master 生效并记录签署时刻", masterSigned.State == impl.AgreementStateEffective && masterSigned.SignedAt.Equal(auditBase),
		fmt.Sprintf("state=%s signedAt=%s", masterSigned.State, formatTime(masterSigned.SignedAt)))
	rep.check("ag-master 冻结条款数=3、附件数=2", len(masterSigned.FrozenClauseIDs) == 3 && len(masterSigned.Attachments) == 2,
		fmt.Sprintf("frozenClauses=%d attachments=%d", len(masterSigned.FrozenClauseIDs), len(masterSigned.Attachments)))

	// ---- Duplicate effective agreement conflict ----------------------------
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-dup", ProcessorID: "proc-omega", BusinessScope: scopeData,
		ClauseSetVersion: 1, EffectiveUntil: auditBase.Add(24 * time.Hour),
		Attachments: []impl.AttachmentRef{
			{AttachmentID: attDPNote, ClauseID: clawLawful},
			{AttachmentID: attDPIA, ClauseID: clawRights},
		},
	})
	must(err, "create ag-dup")
	trackAgree("ag-dup", "签署被拒：同一处理者+范围已有有效协议 ag-master（ErrAgreementConflict）")
	_, err = g.SubmitForSignature("ag-dup")
	must(err, "submit ag-dup")
	_, err = g.Sign("ag-dup")
	rep.wantError("并存两份有效协议→ErrAgreementConflict", err, impl.ErrAgreementConflict, "ag-master")

	// ---- Stale clause-set agreement prepared on v1, signed after v2 -------
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-stale", ProcessorID: "proc-omega", BusinessScope: scopeData,
		ClauseSetVersion: 1, EffectiveUntil: auditBase.Add(24 * time.Hour),
		Attachments: []impl.AttachmentRef{
			{AttachmentID: attDPNote, ClauseID: clawLawful},
			{AttachmentID: attDPIA, ClauseID: clawRights},
		},
	})
	must(err, "create ag-stale")
	trackAgree("ag-stale", "签署被拒：协议钉住 v1，签署时当前条款集已是 v2（ErrClauseSetStale）")
	_, err = g.SubmitForSignature("ag-stale")
	must(err, "submit ag-stale")

	// ---- Clause-set revision must not move the frozen master --------------
	must(g.RegisterClauseSet(2, []string{clawLawful, clawRights, clawRetain, clawExport}), "register v2")
	_, err = g.Sign("ag-stale")
	rep.wantError("条款集改版后旧版本签署→ErrClauseSetStale", err, impl.ErrClauseSetStale)

	masterAfterRev, _ := g.AgreementState("ag-master")
	rep.check("条款集改版/新增条款不改冻结", len(masterAfterRev.FrozenClauseIDs) == 3 &&
		masterAfterRev.FrozenClauseIDs[2] == clawRetain && len(masterAfterRev.Attachments) == 2,
		fmt.Sprintf("frozen=%v attachments=%d", masterAfterRev.FrozenClauseIDs, len(masterAfterRev.Attachments)))
	_, err = g.AddAttachment("ag-master", "att-extra", clawExport)
	rep.wantError("签署后增附件→ErrAgreementSigned", err, impl.ErrAgreementSigned)
	_, err = g.RemoveAttachment("ag-master", attDPNote)
	rep.wantError("签署后删附件→ErrAgreementSigned", err, impl.ErrAgreementSigned)
	masterAfterOps, _ := g.AgreementState("ag-master")
	rep.check("增删被拒后冻结清单仍为 2 份", len(masterAfterOps.Attachments) == 2, fmt.Sprintf("attachments=%d", len(masterAfterOps.Attachments)))
	masterAudit := g.AuditLog("ag-master")
	signedAudit := false
	for _, e := range masterAudit {
		if e.Action == "signed" {
			signedAudit = true
		}
	}
	rep.check("ag-master 留有 signed 审计", signedAudit, fmt.Sprintf("entries=%d", len(masterAudit)))

	// ---- Activities admitted while master is effective --------------------
	act001, err := g.AdmitActivity("act-001", "proc-omega", scopeData)
	must(err, "admit act-001")
	trackAct(act001)
	rep.check("act-001 准入到 ag-master", act001.State == impl.ActivityStateAdmitted && act001.AgreementID == "ag-master",
		fmt.Sprintf("state=%s agreement=%s", act001.State, act001.AgreementID))
	act002, err := g.AdmitActivity("act-002", "proc-omega", scopeData)
	must(err, "admit act-002")
	trackAct(act002)

	g.SetNow(auditBase.Add(30 * time.Minute))
	done001, err := g.CompleteActivity("act-001")
	must(err, "complete act-001")
	trackAct(done001)
	rep.check("act-001 完成并写入完成时刻", done001.State == impl.ActivityStateCompleted && done001.CompletedAt.Equal(auditBase.Add(30*time.Minute)),
		"completedAt="+formatTime(done001.CompletedAt))

	// ---- Scope switch: new scope only admits against its own agreement ----
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-newscope", ProcessorID: "proc-omega", BusinessScope: scopeNew,
		ClauseSetVersion: 2, EffectiveUntil: auditBase.Add(72 * time.Hour),
		Attachments: []impl.AttachmentRef{{AttachmentID: attNewTerm, ClauseID: clawLawful}},
	})
	must(err, "create ag-newscope")
	trackAgree("ag-newscope", "新业务范围 scope-new 按 v2 条款集独立签署生效，冻结 4 条款/1 附件")
	_, err = g.SubmitForSignature("ag-newscope")
	must(err, "submit ag-newscope")
	newScopeSigned, err := g.Sign("ag-newscope")
	must(err, "sign ag-newscope")
	rep.check("ag-newscope 生效且冻结 v2 全部 4 条", newScopeSigned.State == impl.AgreementStateEffective && len(newScopeSigned.FrozenClauseIDs) == 4,
		fmt.Sprintf("state=%s frozen=%d", newScopeSigned.State, len(newScopeSigned.FrozenClauseIDs)))
	actScopeNew, err := g.AdmitActivity("act-scope-new", "proc-omega", scopeNew)
	must(err, "admit act-scope-new")
	trackAct(actScopeNew)
	rep.check("act-scope-new 准入到 ag-newscope", actScopeNew.State == impl.ActivityStateAdmitted && actScopeNew.AgreementID == "ag-newscope",
		fmt.Sprintf("state=%s agreement=%s", actScopeNew.State, actScopeNew.AgreementID))
	dataScopeActs := g.Activities("proc-omega", scopeData)
	leaked := false
	for _, a := range dataScopeActs {
		if a.ActivityID == "act-scope-new" {
			leaked = true
		}
	}
	rep.check("范围隔离：scope-data 活动列表不含 scope-new 活动", !leaked, fmt.Sprintf("scope-data activities=%d", len(dataScopeActs)))

	// ---- Expiry scan at t0+25h (master deadline t0+24h) ------------------
	expireAt := auditBase.Add(25 * time.Hour)
	g.SetNow(expireAt)
	expiredCount, err := g.ExpireAgreements(expireAt)
	must(err, "expire")
	rep.check("到期扫描把 1 份有效协议转已到期", expiredCount == 1, fmt.Sprintf("expired=%d", expiredCount))
	masterExpired, _ := g.AgreementState("ag-master")
	rep.check("ag-master 转 expired 并记录终止时刻", masterExpired.State == impl.AgreementStateExpired && masterExpired.TerminatedAt.Equal(expireAt),
		"state="+masterExpired.State+" terminatedAt="+formatTime(masterExpired.TerminatedAt))

	act003, err := g.AdmitActivity("act-003", "proc-omega", scopeData)
	must(err, "admit act-003 after expiry")
	trackAct(act003)
	rep.check("到期后新活动 act-003 被阻断并写明依据", act003.State == impl.ActivityStateBlocked && strings.Contains(act003.BlockReason, "ag-master"),
		"reason="+act003.BlockReason)

	done002, err := g.CompleteActivity("act-002")
	must(err, "complete act-002 after expiry")
	trackAct(done002)
	rep.check("到期前已准入的 act-002 到期后仍可完成", done002.State == impl.ActivityStateCompleted, "state="+done002.State)
	_, err = g.CompleteActivity("act-003")
	rep.wantError("已阻断活动 act-003 不可完成→ErrActivityBlocked", err, impl.ErrActivityBlocked)
	_, err = g.AdmitActivity("act-003", "proc-omega", scopeData)
	rep.wantError("活动标识重复→ErrActivityExists", err, impl.ErrActivityExists)

	// ---- Re-sign (补签) the same scope; only future activities reopen -----
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-renew", ProcessorID: "proc-omega", BusinessScope: scopeData,
		ClauseSetVersion: 2, EffectiveUntil: auditBase.Add(72 * time.Hour),
		Attachments: []impl.AttachmentRef{
			{AttachmentID: attDPNote, ClauseID: clawLawful},
			{AttachmentID: attDPIA, ClauseID: clawRights},
		},
	})
	must(err, "create ag-renew")
	trackAgree("ag-renew", "补签协议经草稿一步签署生效（前置 ag-master 已到期）；只对未来活动开放准入")
	renewSigned, err := g.Sign("ag-renew") // deliberate: no SubmitForSignature, mirrors acceptance flow
	must(err, "direct sign ag-renew")
	rep.check("补签 ag-renew 生效、签署时刻=t2、冻结 v2 4 条款/2 附件",
		renewSigned.State == impl.AgreementStateEffective && renewSigned.SignedAt.Equal(expireAt) &&
			len(renewSigned.FrozenClauseIDs) == 4 && len(renewSigned.Attachments) == 2,
		fmt.Sprintf("state=%s signedAt=%s frozen=%d attachments=%d", renewSigned.State, formatTime(renewSigned.SignedAt),
			len(renewSigned.FrozenClauseIDs), len(renewSigned.Attachments)))
	act004, err := g.AdmitActivity("act-004", "proc-omega", scopeData)
	must(err, "admit act-004 after renew")
	trackAct(act004)
	rep.check("补签后未来活动 act-004 准入到 ag-renew", act004.State == impl.ActivityStateAdmitted && act004.AgreementID == "ag-renew",
		fmt.Sprintf("state=%s agreement=%s", act004.State, act004.AgreementID))
	_, err = g.CompleteActivity("act-003")
	rep.wantError("补签不恢复已阻断 act-003→仍 ErrActivityBlocked（两道门独立）", err, impl.ErrActivityBlocked)

	// ---- Revoke story with audit who/when/why -----------------------------
	revokeAt := auditBase.Add(26 * time.Hour)
	g.SetNow(revokeAt)
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-breach", ProcessorID: "proc-breach", BusinessScope: scopeRevoke,
		ClauseSetVersion: 2, EffectiveUntil: revokeAt.Add(24 * time.Hour),
		Attachments: []impl.AttachmentRef{{AttachmentID: attRevBreach, ClauseID: clawRetain}},
	})
	must(err, "create ag-breach")
	trackAgree("ag-breach", "生效后因处理者违约被撤销，审计保留原因与时刻；新活动立即阻断")
	_, err = g.SubmitForSignature("ag-breach")
	must(err, "submit ag-breach")
	_, err = g.Sign("ag-breach")
	must(err, "sign ag-breach")
	actRev1, err := g.AdmitActivity("act-rev-1", "proc-breach", scopeRevoke)
	must(err, "admit act-rev-1")
	trackAct(actRev1)
	revokeReason := "处理者越权向第三方提供个人数据，合规复核认定违反处理者协议第 3 条"
	revoked, err := g.Revoke("ag-breach", revokeReason)
	must(err, "revoke ag-breach")
	rep.check("撤销转 revoked 并保留原因/时刻", revoked.State == impl.AgreementStateRevoked &&
		revoked.RevokeReason == revokeReason && revoked.TerminatedAt.Equal(revokeAt),
		fmt.Sprintf("state=%s at=%s", revoked.State, formatTime(revoked.TerminatedAt)))
	revAudit := g.AuditLog("ag-breach")
	revEntryOK := false
	for _, e := range revAudit {
		if e.Action == "revoked" && e.Reason == revokeReason && e.At.Equal(revokeAt) {
			revEntryOK = true
		}
	}
	rep.check("撤销审计含 action=revoked、原因与时刻", revEntryOK, fmt.Sprintf("entries=%+v", revAudit))

	actRevNew, err := g.AdmitActivity("act-rev-new", "proc-breach", scopeRevoke)
	must(err, "admit act-rev-new after revoke")
	trackAct(actRevNew)
	rep.check("撤销后新活动 act-rev-new 立即阻断并写明撤销原因",
		actRevNew.State == impl.ActivityStateBlocked && strings.Contains(actRevNew.BlockReason, revokeReason),
		"reason="+actRevNew.BlockReason)
	doneRev1, err := g.CompleteActivity("act-rev-1")
	must(err, "complete act-rev-1 after revoke")
	trackAct(doneRev1)
	rep.check("撤销前已准入的 act-rev-1 仍可完成", doneRev1.State == impl.ActivityStateCompleted, "state="+doneRev1.State)
	_, err = g.CompleteActivity("act-rev-new")
	rep.wantError("撤销后阻断活动不可完成→ErrActivityBlocked", err, impl.ErrActivityBlocked)
	_, err = g.Revoke("ag-breach", "again")
	rep.wantError("对已撤销协议再撤销→ErrAgreementState", err, impl.ErrAgreementState)
	_, err = g.CreateAgreement(impl.AgreementSpec{
		AgreementID: "ag-breach-draft", ProcessorID: "proc-breach", BusinessScope: scopeRevoke,
		ClauseSetVersion: 2, EffectiveUntil: revokeAt.Add(24 * time.Hour),
	})
	must(err, "create ag-breach-draft")
	trackAgree("ag-breach-draft", "草稿协议不允许撤销（ErrAgreementState）")
	_, err = g.Revoke("ag-breach-draft", "x")
	rep.wantError("对草稿撤销→ErrAgreementState", err, impl.ErrAgreementState)

	// ---- Snapshot / restore atomicity -------------------------------------
	data, err := g.Snapshot()
	must(err, "snapshot")
	g2 := impl.NewPrivacyProcessingAgreementGate(cfg)
	if err := g2.Restore(data); err != nil {
		fmt.Fprintf(os.Stderr, "restore: %v\n", err)
		os.Exit(2)
	}
	for _, id := range []string{"ag-master", "ag-renew", "ag-newscope", "ag-breach", "ag-missing-note", "ag-ghost-clause", "ag-dup", "ag-stale"} {
		a, ok := g2.AgreementState(id)
		if !ok {
			rep.check("快照恢复协议 "+id, false, "missing")
			continue
		}
		rep.check("快照恢复协议 "+id+" 状态一致", a.State == mustState(id), "restored="+a.State)
	}
	if _, err := g2.CompleteActivity("act-003"); !errors.Is(err, impl.ErrActivityBlocked) {
		rep.check("恢复后阻断活动仍不可完成", false, fmt.Sprintf("err=%v", err))
	} else {
		rep.check("恢复后 act-003 仍为阻断且不可完成", true, "ErrActivityBlocked")
	}
	if err := g2.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		rep.check("损坏快照→ErrBadSnapshot", false, fmt.Sprintf("err=%v", err))
	} else {
		rep.check("损坏快照→ErrBadSnapshot", true, "payload={broken")
	}
	renewAfterBad, ok := g2.AgreementState("ag-renew")
	rep.check("损坏恢复不覆盖现有内容（ag-renew 仍有效）", ok && renewAfterBad.State == impl.AgreementStateEffective,
		fmt.Sprintf("ok=%v state=%s", ok, renewAfterBad.State))

	// ---- Render the comparison tables -------------------------------------
	rep.printf("# 签署与准入对照表（合规复核重建）\n\n")
	rep.printf("- 模块：`gsb/batch55-go-app-privacy-10`，包 `task`，类型 `PrivacyProcessingAgreementGate`\n")
	rep.printf("- 审计基准时钟：%s（UTC）；条款集：v1=%s，v2 新增 %s\n",
		formatTime(auditBase), `[lawful-basis, data-subject-rights, retention]`, "cross-border-transfer")
	rep.printf("- 必附附件配置：`scope-data=[att-dp-note(数据处理说明), att-dpia(影响评估)]`；`scope-new=[att-new-term]`；`scope-revoke=[att-rev-breach]`\n\n")

	rep.printf("## 一、签署一致性与冻结对照\n\n")
	rep.printf("| 协议 ID | 处理者 | 业务范围 | 引用条款集 | 必附附件齐全 | 冻结数（条款/附件） | 有效期至 (UTC) | 状态 | 签署/终止时刻 (UTC) | 签署校验与结论 |\n")
	rep.printf("| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, id := range agreeOrder {
		a, ok := g.AgreementState(id)
		if !ok {
			continue
		}
		required := cfg.RequiredAttachments[a.BusinessScope]
		present := map[string]bool{}
		for _, ref := range a.Attachments {
			present[ref.AttachmentID] = true
		}
		var missing []string
		for _, req := range required {
			if !present[req] {
				missing = append(missing, req)
			}
		}
		requiredCell := "是"
		if len(missing) > 0 {
			requiredCell = "否：缺 `" + strings.Join(missing, "`, `") + "`"
		}
		frozenClauses := len(a.FrozenClauseIDs)
		frozenAttachments := 0
		if a.State == impl.AgreementStateEffective || a.State == impl.AgreementStateExpired || a.State == impl.AgreementStateRevoked {
			frozenAttachments = len(a.Attachments)
		}
		frozenCell := fmt.Sprintf("%d / %d", frozenClauses, frozenAttachments)
		times := formatTime(a.SignedAt)
		if !a.TerminatedAt.IsZero() {
			times += "；终止 " + formatTime(a.TerminatedAt)
		}
		note := agreeNote[id]
		if a.State == impl.AgreementStateRevoked && a.RevokeReason != "" {
			note += "；撤销原因：" + a.RevokeReason
		}
		rep.printf("| `%s` | `%s` | `%s` | v%d | %s | %s | %s | %s | %s | %s |\n",
			id, a.ProcessorID, a.BusinessScope, a.ClauseSetVersion, requiredCell, frozenCell,
			formatTime(a.EffectiveUntil), stateLabel(a.State), times, note)
	}

	rep.printf("\n## 二、活动准入 / 阻断依据\n\n")
	rep.printf("| 活动 ID | 处理者 | 业务范围 | 命中协议 | 状态 | 登记时刻 (UTC) | 完成时刻 (UTC) | 准入或阻断依据 |\n")
	rep.printf("| --- | --- | --- | --- | --- | --- | --- | --- |\n")
	for _, id := range actOrder {
		a := actRec[id]
		basis := ""
		switch a.State {
		case impl.ActivityStateBlocked:
			basis = "阻断：" + a.BlockReason
		case impl.ActivityStateCompleted:
			basis = fmt.Sprintf("准入：匹配有效协议 `%s`（处理者+范围一致且在有效期内）；已完成", a.AgreementID)
		default:
			basis = fmt.Sprintf("准入：匹配有效协议 `%s`（处理者+范围一致且在有效期内）", a.AgreementID)
		}
		rep.printf("| `%s` | `%s` | `%s` | `%s` | %s | %s | %s | %s |\n",
			a.ActivityID, a.ProcessorID, a.BusinessScope, dash(a.AgreementID), activityStateLabel(a.State),
			formatTime(a.CreatedAt), formatTime(a.CompletedAt), basis)
	}

	rep.printf("\n## 三、两道门独立性与不变量校验\n\n")
	passed, failed := 0, 0
	for _, c := range rep.checks {
		mark := "PASS"
		if c.ok {
			passed++
		} else {
			failed++
			mark = "FAIL"
		}
		rep.printf("- [%s] %s%s\n", mark, c.name, detailSuffix(c.detail))
	}
	rep.printf("\n**校验合计：%d 通过 / %d 失败。**\n", passed, failed)
	rep.printf("\n关键结论：补签协议 `ag-renew` 生效后，此前在 `ag-master` 到期时被阻断的 `act-003` 仍返回 `ErrActivityBlocked`，" +
		"未被补签恢复——签署一致性门与活动准入门相互独立，不存在“补签后恢复已阻断活动”的合并路径。\n")

	output := rep.builder.String()
	fmt.Print(output)
	if path := os.Args[1]; path != "" {
		if err := os.WriteFile(path, []byte(output), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write report %s: %v\n", path, err)
		}
	}
	if failed > 0 {
		os.Exit(1)
	}
}

func mustState(id string) string {
	switch id {
	case "ag-master":
		return impl.AgreementStateExpired
	case "ag-renew", "ag-newscope":
		return impl.AgreementStateEffective
	case "ag-breach":
		return impl.AgreementStateRevoked
	default:
		return impl.AgreementStatePending
	}
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func detailSuffix(detail string) string {
	if detail == "" {
		return ""
	}
	return "（" + detail + "）"
}
