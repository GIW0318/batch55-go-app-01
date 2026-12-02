// Command audit reconstructs the procurement onboarding archives from the
// internal-audit story and prints one admission-checklist row per supplier.
//
// It drives the real task package through the whole chain (register ->
// qualification submit -> validate -> supplement -> duplicate review ->
// activate -> sweep) and asserts that the three discovered incidents are
// closed by the fixed state machine. The checklist is computed from the
// current qualification records at the audit moment, so a row stuck in
// pending_supplement always names the item the validator is looking at.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	impl "gsb/batch55-go-app-procure-10"
)

var (
	t0      = time.Date(2026, 5, 11, 8, 0, 0, 0, time.UTC)
	auditAt = time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
)

type rowSpec struct {
	ID    string
	Label string
	Story string
}

type audit struct {
	desk   *impl.ProcureSupplierOnboarding
	failed int
	passed int
}

func main() {
	a := &audit{desk: impl.NewProcureSupplierOnboarding(impl.OnboardingConfig{
		RequiredByCategory: map[string][]string{
			"electronics": {"q-iso", "q-warranty"},
		},
		MaxResubmits: 3,
	})}

	rows := a.buildPopulation()
	fmt.Print(a.renderChecklist(rows))

	fmt.Println()
	section("一、三起档案事故在固定状态机下的闭环断言")
	a.verifyPopulation()

	section("二、并发激活与快照恢复硬约束")
	a.verifyConcurrencyAndSnapshot()

	section("三、审计处置演练（keep/reject、补件、续期重激活）")
	a.remediationDrill()

	fmt.Println()
	fmt.Printf("审计重建完成：断言通过 %d 条，失败 %d 条。\n", a.passed, a.failed)
	if a.failed != 0 {
		os.Exit(1)
	}
	fmt.Println("ALL AUDIT CHECKS PASSED")
}

func section(title string) {
	fmt.Println()
	fmt.Println("==================================================================================")
	fmt.Println(title)
	fmt.Println("==================================================================================")
}

func (a *audit) check(cond bool, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if cond {
		a.passed++
		fmt.Printf("  [PASS] %s\n", msg)
		return
	}
	a.failed++
	fmt.Printf("  [FAIL] %s\n", msg)
}

func (a *audit) must(err error, what string) {
	if err != nil {
		fmt.Printf("  [FATAL] %s: %v\n", what, err)
		os.Exit(1)
	}
}

func (a *audit) register(id, name, legal, bank string) impl.OnboardingCase {
	c, err := a.desk.Register(impl.SupplierRegistration{
		SupplierID:  id,
		Name:        name,
		Category:    "electronics",
		LegalEntity: legal,
		BankAccount: bank,
	})
	a.must(err, "register "+id)
	return c
}

func (a *audit) submit(id, item, doc string, until time.Time) {
	_, err := a.desk.SubmitQualification(id, item, doc, until)
	a.must(err, fmt.Sprintf("submit %s/%s", id, item))
}

// buildPopulation reconstructs the audit population up to the extraction
// moment (including the expiry sweep) and returns stable checklist row specs.
func (a *audit) buildPopulation() []rowSpec {
	p := a.desk

	// 档案袋一：质保声明缺失，准入案却显示合格准备激活。
	p.SetNow(t0)
	a.register("A-WARRANTY-MISSING", "华宇电子（质保声明袋）", "LE-HUAYU-01", "BA-HUAYU-0001")
	a.submit("A-WARRANTY-MISSING", "q-iso", "doc-iso-huayu", t0.Add(400*24*time.Hour))
	// q-warranty 质保声明不在档案袋中：从未提交。
	p.SetNow(t0.Add(2 * 24 * time.Hour))
	_, err := p.Validate("A-WARRANTY-MISSING")
	a.must(err, "validate A")
	_, err = p.Activate("A-WARRANTY-MISSING")
	_ = err // 预期失败，断言在 verifyPopulation 中

	// 档案袋二：银行账户与库内老供应商完全相同。
	p.SetNow(t0)
	a.register("B-OLD-VENDOR", "恒信五金（库内老供应商）", "LE-HENGXIN-CO", "BA-BANK-62220001")
	a.submit("B-OLD-VENDOR", "q-iso", "doc-iso-hengxin-old", t0.Add(400*24*time.Hour))
	a.submit("B-OLD-VENDOR", "q-warranty", "doc-war-hengxin-old", t0.Add(400*24*time.Hour))
	_, err = p.Validate("B-OLD-VENDOR")
	a.must(err, "validate B1")
	_, err = p.Activate("B-OLD-VENDOR")
	a.must(err, "activate B1")

	a.register("B-BANK-TWIN", "恒信关联贸易（同账户不同主体）", "LE-AFFILIATE-TRADING", "BA-BANK-62220001")
	_, err = p.Activate("B-BANK-TWIN")
	_ = err // 预期 ErrDuplicateReview

	a.register("B-LEGAL-TWIN", "恒信五金（同法定主体重登记）", "LE-HENGXIN-CO", "BA-NEW-ACCOUNT-99")
	_, err = p.Validate("B-LEGAL-TWIN")
	_ = err // 预期 ErrDuplicateReview

	// 档案袋三：质量体系证书早已过期，状态仍是活跃。
	a.register("C-CERT-EXPIRED", "精工质量（体系证书过期案）", "LE-QC-LAB-03", "BA-QC-0003")
	a.submit("C-CERT-EXPIRED", "q-iso", "doc-qms-cert-2025", t0.Add(10*24*time.Hour)) // 2026-05-21 到期
	a.submit("C-CERT-EXPIRED", "q-warranty", "doc-war-qc", t0.Add(400*24*time.Hour))
	_, err = p.Validate("C-CERT-EXPIRED")
	a.must(err, "validate C")
	_, err = p.Activate("C-CERT-EXPIRED")
	a.must(err, "activate C")

	// 正常合规供应商对照。
	a.register("D-HEALTHY", "安泰电子（合规标杆）", "LE-GOOD-04", "BA-GOOD-0004")
	a.submit("D-HEALTHY", "q-iso", "doc-iso-good", t0.Add(365*24*time.Hour))
	a.submit("D-HEALTHY", "q-warranty", "doc-war-good", t0.Add(365*24*time.Hour))
	_, err = p.Validate("D-HEALTHY")
	a.must(err, "validate D")
	_, err = p.Activate("D-HEALTHY")
	a.must(err, "activate D")

	// 补件三次仍缺：达到上限转拒绝。
	a.register("E-LIMIT-REJECTED", "无源贸易（补件超限案）", "LE-NO-DOCS-05", "BA-NO-0005")
	for i := 0; i < 3; i++ {
		_, err = p.Validate("E-LIMIT-REJECTED")
		a.must(err, fmt.Sprintf("validate E #%d", i+1))
	}
	_, err = p.Activate("E-LIMIT-REJECTED")
	_ = err // 预期 ErrCaseRejected

	// 审计时刻巡检：按传入时刻检查活跃供应商。
	p.SetNow(auditAt)
	_, err = p.SweepExpired(auditAt)
	a.must(err, "sweep")

	return []rowSpec{
		{ID: "A-WARRANTY-MISSING", Label: "华宇电子", Story: "档案袋一：质保声明缺失"},
		{ID: "B-OLD-VENDOR", Label: "恒信五金(老档案)", Story: "档案袋二：被同账户命中的老供应商"},
		{ID: "B-BANK-TWIN", Label: "恒信关联贸易", Story: "档案袋二：同银行账户/不同法定主体"},
		{ID: "B-LEGAL-TWIN", Label: "恒信五金重登记", Story: "档案袋二：同法定主体/新账户"},
		{ID: "C-CERT-EXPIRED", Label: "精工质量", Story: "档案袋三：体系证书过期仍活跃"},
		{ID: "D-HEALTHY", Label: "安泰电子", Story: "合规对照"},
		{ID: "E-LIMIT-REJECTED", Label: "无源贸易", Story: "补件三次超限拒绝"},
	}
}

func (a *audit) renderChecklist(rows []rowSpec) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 采购供应商准入清单（内审重建）\n\n")
	fmt.Fprintf(&b, "- 模块：`gsb/batch55-go-app-procure-10`；核心类型：`task.ProcureSupplierOnboarding`\n")
	fmt.Fprintf(&b, "- 审计抽取时刻：%s（UTC）；品类配置：electronics 必需 `q-iso`、`q-warranty`；补件上限 3 次\n",
		auditAt.Format("2006-01-02 15:04"))
	fmt.Fprintf(&b, "- 缺失/过期列按审计时刻读取**当前**资质记录（同一资质项替换后的唯一凭证）计算\n")
	fmt.Fprintf(&b, "- 每个供应商一行；状态列同时给出准入案状态与供应商记录状态\n\n")
	fmt.Fprintf(&b, "| 供应商ID | 名称 | 品类 | 缺失或过期资质 @%s | 补件次数 | 重复复核结论 | 当前状态（准入案 / 供应商） |\n",
		auditAt.Format("2006-01-02"))
	fmt.Fprintf(&b, "| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		c, ok := a.desk.CaseState(r.ID)
		if !ok {
			fmt.Fprintf(&b, "| `%s` | %s | - | 档案不存在 | - | - | - |\n", r.ID, r.Label)
			continue
		}
		s, _ := a.desk.SupplierState(r.ID)
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %d | %s | %s / %s |\n",
			r.ID, r.Label, c.Category, a.deficiencyCell(c), c.Attempts, a.duplicateCell(c),
			caseStateCN(c.State), supplierStateCN(s.State))
	}
	fmt.Fprintf(&b, "\n")
	return b.String()
}

func (a *audit) deficiencyCell(c impl.OnboardingCase) string {
	required := a.desk.Config().RequiredByCategory[c.Category]
	quals := a.desk.Qualifications(c.SupplierID)
	byCode := make(map[string]impl.Qualification, len(quals))
	for _, q := range quals {
		byCode[q.ItemCode] = q
	}
	var problems []string
	for _, code := range required {
		q, ok := byCode[code]
		switch {
		case !ok:
			problems = append(problems, "缺失 `"+code+"`")
		case q.ValidUntil.Before(auditAt):
			problems = append(problems, fmt.Sprintf("过期 `%s`(至 %s)", code, q.ValidUntil.Format("2006-01-02")))
		}
	}
	if len(problems) == 0 {
		return "无（必需资质均有效）"
	}
	return strings.Join(problems, "；")
}

func (a *audit) duplicateCell(c impl.OnboardingCase) string {
	if !c.HasDuplicate {
		return "无"
	}
	stateCN := map[string]string{
		impl.DuplicateStatePending:  "待裁决",
		impl.DuplicateStateKept:     "已保留",
		impl.DuplicateStateRejected: "已拒绝",
	}[c.Duplicate.State]
	return fmt.Sprintf("%s命中 `%s` → `%s`（%s/%s）",
		matchOnCN(c.Duplicate.MatchedOn), c.Duplicate.MatchedSupplierID,
		c.Duplicate.State, c.Duplicate.State, stateCN)
}

func matchOnCN(on string) string {
	switch on {
	case "legal_entity":
		return "法定主体"
	case "bank_account":
		return "银行账户"
	default:
		return on
	}
}

func caseStateCN(state string) string {
	switch state {
	case impl.CaseStateRegistered:
		return "已登记 registered"
	case impl.CaseStateScreening:
		return "筛查中 screening"
	case impl.CaseStateDuplicateReview:
		return "重复复核中 duplicate_review"
	case impl.CaseStatePendingSupplement:
		return "待补件 pending_supplement"
	case impl.CaseStateQualified:
		return "已合格 qualified"
	case impl.CaseStateRejected:
		return "已拒绝 rejected"
	default:
		return state
	}
}

func supplierStateCN(state string) string {
	switch state {
	case impl.SupplierStatePotential:
		return "潜在 potential"
	case impl.SupplierStateActive:
		return "活跃 active"
	case impl.SupplierStateSuspended:
		return "暂停 suspended"
	default:
		return state
	}
}

func (a *audit) verifyPopulation() {
	p := a.desk

	c, _ := p.CaseState("A-WARRANTY-MISSING")
	a.check(c.State == impl.CaseStatePendingSupplement && c.Attempts == 1,
		"档案袋一：缺质保声明 -> 停在待补件且补件次数=1（实际 state=%s attempts=%d）", c.State, c.Attempts)
	_, err := p.Activate("A-WARRANTY-MISSING")
	a.check(errors.Is(err, impl.ErrNotQualified),
		"档案袋一：缺件状态激活被拒 ErrNotQualified（实际 %v）", err)

	c, _ = p.CaseState("B-BANK-TWIN")
	a.check(c.State == impl.CaseStateDuplicateReview && c.Duplicate.MatchedOn == "bank_account" &&
		c.Duplicate.MatchedSupplierID == "B-OLD-VENDOR" && c.Duplicate.State == impl.DuplicateStatePending,
		"档案袋二a：同银行账户不同法定主体 -> bank_account 复核待裁决（match=%s→%s/%s）",
		c.Duplicate.MatchedOn, c.Duplicate.MatchedSupplierID, c.Duplicate.State)
	_, err = p.Activate("B-BANK-TWIN")
	a.check(errors.Is(err, impl.ErrDuplicateReview),
		"档案袋二a：复核未裁决激活被拒 ErrDuplicateReview（实际 %v）", err)
	s, _ := p.SupplierState("B-BANK-TWIN")
	a.check(s.State == impl.SupplierStatePotential,
		"档案袋二a：重复档案裁决前仅为 potential，不存在第二条活跃记录（实际 %s）", s.State)

	c, _ = p.CaseState("B-LEGAL-TWIN")
	a.check(c.State == impl.CaseStateDuplicateReview && c.Duplicate.MatchedOn == "legal_entity" &&
		c.Duplicate.MatchedSupplierID == "B-OLD-VENDOR",
		"档案袋二b：同法定主体 -> legal_entity 复核待裁决（match=%s→%s）",
		c.Duplicate.MatchedOn, c.Duplicate.MatchedSupplierID)
	_, err = p.Validate("B-LEGAL-TWIN")
	a.check(errors.Is(err, impl.ErrDuplicateReview),
		"档案袋二b：复核未裁决逐项校验被拒 ErrDuplicateReview（实际 %v）", err)

	c, _ = p.CaseState("E-LIMIT-REJECTED")
	a.check(c.State == impl.CaseStateRejected && c.Attempts == 3,
		"补件上限：三次校验仍缺件 -> rejected 且 Attempts=3（实际 state=%s attempts=%d）", c.State, c.Attempts)
	_, err = p.Activate("E-LIMIT-REJECTED")
	a.check(errors.Is(err, impl.ErrCaseRejected),
		"补件超限拒绝案激活被拒 ErrCaseRejected（实际 %v）", err)

	s, _ = p.SupplierState("C-CERT-EXPIRED")
	a.check(s.State == impl.SupplierStateSuspended && strings.Contains(s.SuspendReason, "q-iso"),
		"档案袋三：巡检把过期体系证书供应商转暂停并记录原因（state=%s reason=%s）", s.State, s.SuspendReason)
	s, _ = p.SupplierState("D-HEALTHY")
	a.check(s.State == impl.SupplierStateActive, "合规对照供应商巡检后仍为 active（实际 %s）", s.State)
	s, _ = p.SupplierState("B-OLD-VENDOR")
	a.check(s.State == impl.SupplierStateActive, "库内老供应商资质有效，巡检后仍 active（实际 %s）", s.State)
}

func (a *audit) verifyConcurrencyAndSnapshot() {
	p := a.desk

	a.register("F-CONCURRENT", "并发激活压力户", "LE-CONC-06", "BA-CONC-0006")
	a.submit("F-CONCURRENT", "q-iso", "doc-iso-conc", t0.Add(30*24*time.Hour))
	a.submit("F-CONCURRENT", "q-warranty", "doc-war-conc", t0.Add(30*24*time.Hour))
	p.SetNow(t0)
	_, err := p.Validate("F-CONCURRENT")
	a.must(err, "validate F")

	const n = 64
	var wg sync.WaitGroup
	start := make(chan struct{})
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, e := p.Activate("F-CONCURRENT")
			errCh <- e
		}()
	}
	close(start)
	wg.Wait()
	close(errCh)
	success := 0
	for e := range errCh {
		if e == nil {
			success++
		}
	}
	a.check(success == 1, "并发激活：64 路同时提交仅 1 个成功（实际 %d）", success)
	s, _ := p.SupplierState("F-CONCURRENT")
	a.check(s.State == impl.SupplierStateActive, "并发胜出后供应商为 active（实际 %s）", s.State)

	data, err := p.Snapshot()
	a.must(err, "snapshot")
	restored := impl.NewProcureSupplierOnboarding(impl.OnboardingConfig{
		RequiredByCategory: map[string][]string{"electronics": {"q-iso", "q-warranty"}},
		MaxResubmits:       3,
	})
	a.must(restored.Restore(data), "restore")

	c, ok := restored.CaseState("E-LIMIT-REJECTED")
	a.check(ok && c.Attempts == 3 && c.State == impl.CaseStateRejected,
		"快照恢复：补件计数=3 与拒绝结论保持（实际 attempts=%d state=%s）", c.Attempts, c.State)
	c2, ok := restored.CaseState("B-BANK-TWIN")
	a.check(ok && c2.Duplicate.State == impl.DuplicateStatePending && c2.HasDuplicate,
		"快照恢复：重复复核待裁决结论保持（实际 dup=%s on=%s）", c2.Duplicate.State, c2.Duplicate.MatchedOn)
	c4, ok := restored.CaseState("A-WARRANTY-MISSING")
	a.check(ok && c4.Attempts == 1 && c4.State == impl.CaseStatePendingSupplement,
		"快照恢复：待补件计数=1 与状态保持（实际 attempts=%d state=%s）", c4.Attempts, c4.State)

	if err := restored.Restore([]byte("{broken")); !errors.Is(err, impl.ErrBadSnapshot) {
		a.check(false, "损坏快照返回 ErrBadSnapshot（实际 %v）", err)
	} else {
		a.check(true, "损坏快照返回 ErrBadSnapshot")
	}
	if c3, ok := restored.CaseState("C-CERT-EXPIRED"); ok && c3.State == impl.CaseStateQualified {
		s3, _ := restored.SupplierState("C-CERT-EXPIRED")
		a.check(s3.State == impl.SupplierStateSuspended,
			"损坏恢复后现有内容不变：C 仍为暂停（实际 %s）", s3.State)
	} else {
		a.check(false, "损坏恢复后 C 档案丢失或状态翻转")
	}
}

func (a *audit) remediationDrill() {
	p := a.desk

	// 档案袋一：找到质保声明 -> 同项补录新凭证 -> 校验合格 -> 激活。
	p.SetNow(auditAt)
	a.submit("A-WARRANTY-MISSING", "q-warranty", "doc-warranty-found-in-bag", auditAt.Add(180*24*time.Hour))
	c, err := p.Validate("A-WARRANTY-MISSING")
	a.must(err, "re-validate A after supplement")
	a.check(c.State == impl.CaseStateQualified, "袋一：补入质保声明后校验转已合格（实际 %s）", c.State)
	s, err := p.Activate("A-WARRANTY-MISSING")
	a.must(err, "activate A after fix")
	a.check(s.State == impl.SupplierStateActive, "袋一：供应商激活为 active（实际 %s）", s.State)

	// 档案袋二a：同账户重复主体裁决 reject。
	c, err = p.ResolveDuplicate("B-BANK-TWIN", "reject")
	a.must(err, "resolve B2 reject")
	a.check(c.State == impl.CaseStateRejected && c.Duplicate.State == impl.DuplicateStateRejected,
		"袋二a：银行账户重复裁决 reject -> 准入案已拒绝")
	_, err = p.Activate("B-BANK-TWIN")
	a.check(errors.Is(err, impl.ErrCaseRejected), "袋二a：拒绝后激活返回 ErrCaseRejected（实际 %v）", err)

	// 档案袋二b：同法定主体裁决 keep -> 筛查 -> 补全 -> 校验 -> 激活。
	c, err = p.ResolveDuplicate("B-LEGAL-TWIN", "keep")
	a.must(err, "resolve B3 keep")
	a.check(c.State == impl.CaseStateScreening && c.Duplicate.State == impl.DuplicateStateKept,
		"袋二b：法定主体重复裁决 keep -> 放回筛查中")
	a.submit("B-LEGAL-TWIN", "q-iso", "doc-iso-legal-new", auditAt.Add(365*24*time.Hour))
	a.submit("B-LEGAL-TWIN", "q-warranty", "doc-war-legal-new", auditAt.Add(365*24*time.Hour))
	c, err = p.Validate("B-LEGAL-TWIN")
	a.must(err, "validate B3")
	a.check(c.State == impl.CaseStateQualified, "袋二b：补全资质后转已合格（实际 %s）", c.State)
	s, err = p.Activate("B-LEGAL-TWIN")
	a.must(err, "activate B3")
	a.check(s.State == impl.SupplierStateActive, "袋二b：裁决保留后激活为 active（实际 %s）", s.State)

	// 档案袋三：未续期重激活被重新校验拦下；续期替换旧证书后重走校验并恢复活跃。
	_, err = p.Activate("C-CERT-EXPIRED")
	a.check(errors.Is(err, impl.ErrNotQualified), "袋三：未续期时暂停户重激活被重新校验拦下 ErrNotQualified（实际 %v）", err)
	a.submit("C-CERT-EXPIRED", "q-iso", "doc-qms-cert-renewed-2026", auditAt.Add(180*24*time.Hour))
	c, err = p.Validate("C-CERT-EXPIRED")
	a.must(err, "re-validate C after renewal")
	a.check(c.State == impl.CaseStateQualified, "袋三：续期新凭证替换旧证书后校验合格（实际 %s）", c.State)
	s, err = p.Activate("C-CERT-EXPIRED")
	a.must(err, "reactivate C")
	a.check(s.State == impl.SupplierStateActive && s.ActivatedAt.Equal(auditAt),
		"袋三：重走全部校验后暂停户重新激活 active，激活时刻=%s（实际 %s/%s）",
		auditAt.Format(time.RFC3339), s.State, s.ActivatedAt.Format(time.RFC3339))
}
