// Command reviewprint reproduces the growth-experiment review ledger and prints
// the four records the review meeting asked for side by side: the exploratory
// marker, the empty-direction insufficient result, the rejected post-lock
// revision, and the single grouping row of the overlapping account.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	impl "gsb/batch55-go-app-growth-10"
)

type reviewCheck struct {
	failures []string
}

const (
	tableTitleWidth  = 20
	tableRecordWidth = 66
)

func (c *reviewCheck) require(ok bool, message string) {
	if !ok {
		c.failures = append(c.failures, message)
	}
}

func accountRowCount(g *impl.GrowthSubgroupPreregistration, experimentID, accountID string) int {
	count := 0
	for _, assignment := range g.Assignments(experimentID) {
		if assignment.AccountID == accountID {
			count++
		}
	}
	return count
}

func findHypothesis(g *impl.GrowthSubgroupPreregistration, experimentID, dimension, value string) *impl.Hypothesis {
	for i := range g.Hypotheses(experimentID) {
		h := g.Hypotheses(experimentID)[i]
		if h.Dimension == dimension && h.Value == value {
			return &h
		}
	}
	return nil
}

func main() {
	check := &reviewCheck{}

	book := impl.NewGrowthSubgroupPreregistration(5)
	const experimentID = "exp-growth-review"

	north, err := book.PreRegister(impl.Hypothesis{
		ExperimentID: experimentID, Dimension: "region", Value: "north",
		Direction: "increase", MinSample: 50, GroupingRule: "priority", Priority: 1,
	})
	check.require(err == nil && north != nil, "preregister region/north failed: "+errText(err))

	newCustomer, err := book.PreRegister(impl.Hypothesis{
		ExperimentID: experimentID, Dimension: "customer_stage", Value: "new_customer",
		Direction: "increase", MinSample: 20, GroupingRule: "priority", Priority: 1,
	})
	check.require(err == nil && newCustomer != nil, "preregister customer_stage/new_customer failed: "+errText(err))

	returning, err := book.PreRegister(impl.Hypothesis{
		ExperimentID: experimentID, Dimension: "customer_stage", Value: "returning",
		Direction: "decrease", MinSample: 20, GroupingRule: "priority", Priority: 2,
	})
	check.require(err == nil && returning != nil, "preregister customer_stage/returning failed: "+errText(err))

	// Record 4: one account simultaneously hits new_customer and returning.
	const overlapAccount = "acct-7788"
	overlapAssignment, assignErr := book.AssignAccount(experimentID, overlapAccount, "customer_stage", []string{"returning", "new_customer"})
	check.require(assignErr == nil && overlapAssignment != nil && overlapAssignment.Value == "new_customer",
		"priority grouping should pick new_customer, got: "+errText(assignErr))
	overlapRows := accountRowCount(book, experimentID, overlapAccount)
	check.require(overlapRows == 1, fmt.Sprintf("overlap account rows = %d, want 1", overlapRows))

	// Re-submitting the same value is idempotent and keeps one row.
	idempotent, err := book.AssignAccount(experimentID, overlapAccount, "customer_stage", []string{"new_customer"})
	check.require(err == nil && idempotent.Value == "new_customer", "idempotent re-submit failed: "+errText(err))
	overlapRowsAfterResubmit := accountRowCount(book, experimentID, overlapAccount)
	check.require(overlapRowsAfterResubmit == 1, fmt.Sprintf("after resubmit rows = %d, want 1", overlapRowsAfterResubmit))

	// A different value for the same account+dimension must not write a second row.
	_, conflictErr := book.AssignAccount(experimentID, overlapAccount, "customer_stage", []string{"returning"})
	check.require(errors.Is(conflictErr, impl.ErrAccountAlreadyGrouped),
		"conflicting value should return ErrAccountAlreadyGrouped, got: "+errText(conflictErr))
	overlapRowsAfterConflict := accountRowCount(book, experimentID, overlapAccount)
	check.require(overlapRowsAfterConflict == 1, fmt.Sprintf("after conflict rows = %d, want 1", overlapRowsAfterConflict))

	// Record 2: the twelve-sample subgroup is below its floor: no direction.
	insufficient, err := book.EvaluateSubgroup(experimentID, "region", "north", 12, "increase")
	check.require(err == nil && insufficient != nil, "below-threshold evaluate failed: "+errText(err))
	check.require(insufficient.Status == impl.FindingStatusInsufficient && insufficient.Direction == "",
		fmt.Sprintf("insufficient finding = status %q direction %q", insufficient.Status, insufficient.Direction))

	// Lock the plan before analysis proceeds.
	check.require(book.LockPlan(experimentID) == nil, "LockPlan failed")

	// Record 3: post-lock revision of the frozen expected direction is rejected.
	revisedNorth := *north
	revisedNorth.Direction = "decrease"
	_, reviseErr := book.ReviseHypothesis(revisedNorth)
	check.require(errors.Is(reviseErr, impl.ErrHypothesisImmutable),
		"post-lock revise should return ErrHypothesisImmutable, got: "+errText(reviseErr))

	_, lockedRegisterErr := book.PreRegister(impl.Hypothesis{
		ExperimentID: experimentID, Dimension: "device", Value: "mobile",
		Direction: "increase", MinSample: 10, GroupingRule: "priority",
	})
	check.require(errors.Is(lockedRegisterErr, impl.ErrPlanLocked),
		"post-lock PreRegister should return ErrPlanLocked, got: "+errText(lockedRegisterErr))

	storedNorth := findHypothesis(book, experimentID, "region", "north")
	check.require(storedNorth != nil && storedNorth.Direction == "increase",
		"frozen direction must stay increase, got: "+directionOf(storedNorth))

	// Record 1: a post-hoc, unregistered subgroup is quarantined exploratory.
	exploratory, err := book.EvaluateSubgroup(experimentID, "region", "northwest", 64, "increase")
	check.require(err == nil && exploratory != nil, "unregistered evaluate failed: "+errText(err))
	check.require(exploratory.Zone == impl.ZoneExploratory && exploratory.Status == impl.FindingStatusExploratory,
		fmt.Sprintf("exploratory finding = zone %q status %q", exploratory.Zone, exploratory.Status))

	explicitExploratory, err := book.MarkExploratory(experimentID, "device", "mobile", 30, "decrease")
	check.require(err == nil && explicitExploratory.Zone == impl.ZoneExploratory,
		"MarkExploratory failed: "+errText(err))

	// A sufficiently sampled preregistered subgroup forms a confirmed result;
	// its observed direction may conflict with the main effect and is kept.
	confirmedConflict, err := book.EvaluateSubgroup(experimentID, "region", "north", 60, "decrease")
	check.require(err == nil && confirmedConflict.Status == impl.FindingStatusConfirmed &&
		confirmedConflict.Direction == "decrease" && confirmedConflict.HypothesisID == north.ID,
		"confirmed conflict finding mismatch: "+fmt.Sprintf("%+v err=%v", confirmedConflict, err))

	// Release caliber: only the preregistered main effect counts.
	check.require(book.RecordMainEffect(experimentID, "increase", true) == nil, "RecordMainEffect failed")
	decision, err := book.DecideRelease(experimentID)
	check.require(err == nil && decision.Action == impl.DecisionActionRelease &&
		decision.Reason == impl.DecisionReasonMainEffectSignificant,
		fmt.Sprintf("release decision = %+v err=%v", decision, err))

	report, err := book.ReportFindings(experimentID)
	check.require(err == nil, "ReportFindings failed: "+errText(err))
	check.require(len(report.Confirmed) == 2 && len(report.Exploratory) == 2,
		fmt.Sprintf("report zones = %d confirmed / %d exploratory, want 2/2", len(report.Confirmed), len(report.Exploratory)))

	// Snapshot/restore keeps the ledger and analysis results consistent.
	snapshot, err := book.Snapshot()
	check.require(err == nil && len(snapshot) > 0, "Snapshot failed: "+errText(err))
	restored := impl.NewGrowthSubgroupPreregistration(5)
	check.require(restored.Restore(snapshot) == nil, "Restore failed")
	restoredReport, err := restored.ReportFindings(experimentID)
	check.require(err == nil && len(restoredReport.Confirmed) == len(report.Confirmed) &&
		len(restoredReport.Exploratory) == len(report.Exploratory), "restored report counts differ")
	restoredDecision, err := restored.DecideRelease(experimentID)
	check.require(err == nil && restoredDecision.Action == decision.Action, "restored decision differs")

	// Blind-spot guard: an unresolvable overlap ties the priority and voids
	// the involved hypotheses without writing any grouping row.
	ambiguousBook := impl.NewGrowthSubgroupPreregistration(5)
	ambiguousBook.PreRegister(impl.Hypothesis{
		ExperimentID: "exp-ambiguous", Dimension: "customer_stage", Value: "new_customer",
		Direction: "increase", MinSample: 20, GroupingRule: "priority", Priority: 1,
	})
	ambiguousBook.PreRegister(impl.Hypothesis{
		ExperimentID: "exp-ambiguous", Dimension: "customer_stage", Value: "returning",
		Direction: "decrease", MinSample: 20, GroupingRule: "priority", Priority: 1,
	})
	_, ambiguousErr := ambiguousBook.AssignAccount("exp-ambiguous", "acct-9", "customer_stage", []string{"new_customer", "returning"})
	check.require(errors.Is(ambiguousErr, impl.ErrGroupingAmbiguous),
		"tie overlap should return ErrGroupingAmbiguous, got: "+errText(ambiguousErr))
	for _, h := range ambiguousBook.Hypotheses("exp-ambiguous") {
		check.require(h.Status == impl.HypVoid, fmt.Sprintf("involved hypothesis %s should be void, status %q", h.Value, h.Status))
	}
	check.require(len(ambiguousBook.Assignments("exp-ambiguous")) == 0, "ambiguous overlap must not write a grouping row")

	// Release guard: exploratory volume cannot turn a non-significant main
	// effect into a release; a missing main effect is an error.
	holdBook := impl.NewGrowthSubgroupPreregistration(5)
	holdBook.MarkExploratory("exp-hold", "device", "mobile", 80, "decrease")
	holdBook.MarkExploratory("exp-hold", "region", "northwest", 80, "decrease")
	check.require(holdBook.RecordMainEffect("exp-hold", "none", false) == nil, "RecordMainEffect hold failed")
	holdDecision, err := holdBook.DecideRelease("exp-hold")
	check.require(err == nil && holdDecision.Action == impl.DecisionActionHold &&
		holdDecision.Reason == impl.DecisionReasonMainEffectNotSignificant,
		fmt.Sprintf("hold decision = %+v err=%v", holdDecision, err))
	_, missingErr := holdBook.DecideRelease("exp-missing")
	check.require(errors.Is(missingErr, impl.ErrMainEffectMissing),
		"missing main effect should return ErrMainEffectMissing, got: "+errText(missingErr))

	// Corrupt snapshot must not mutate the live book.
	beforeHypotheses := len(book.Hypotheses(experimentID))
	corruptErr := book.Restore([]byte("{broken-snapshot"))
	check.require(errors.Is(corruptErr, impl.ErrInvalidInput),
		"corrupt snapshot should return ErrInvalidInput, got: "+errText(corruptErr))
	check.require(len(book.Hypotheses(experimentID)) == beforeHypotheses, "corrupt restore changed existing hypotheses")

	printReviewTable(reviewRecords{
		exploratory:         exploratory,
		explicitExploratory: explicitExploratory,
		insufficient:        insufficient,
		reviseErr:           reviseErr,
		lockedRegisterErr:   lockedRegisterErr,
		storedDirection:     storedNorth.Direction,
		overlapAssignment:   overlapAssignment,
		overlapRows:         overlapRowsAfterConflict,
		decision:            decision,
		report:              report,
	})

	if len(check.failures) > 0 {
		fmt.Println()
		fmt.Println("REVIEW PRINT SELF-CHECK FAILED:")
		for _, failure := range check.failures {
			fmt.Printf("  - %s\n", failure)
		}
		os.Exit(1)
	}
	fmt.Println()
	fmt.Println("SELF-CHECK: all review records match the preregistration ledger contract.")
}

type reviewRecords struct {
	exploratory         *impl.Finding
	explicitExploratory *impl.Finding
	insufficient        *impl.Finding
	reviseErr           error
	lockedRegisterErr   error
	storedDirection     string
	overlapAssignment   *impl.Assignment
	overlapRows         int
	decision            *impl.Decision
	report              *impl.FindingsReport
}

func printReviewTable(r reviewRecords) {
	fmt.Println("================================================================================================================")
	fmt.Println("增长实验分析计划评审 · 四项记录并排核验（模块 gsb/batch55-go-app-growth-10 · 包 task）")
	fmt.Println("================================================================================================================")
	fmt.Printf("%s | %s | %s\n", padDisplay("评审核验项", tableTitleWidth), padDisplay("并排记录", tableRecordWidth), "系统判定")
	fmt.Println("-" + strings.Repeat("-", tableTitleWidth) + "+" + strings.Repeat("-", tableRecordWidth+2) + "+" + strings.Repeat("-", 22))

	printRow("① 探索标记",
		fmt.Sprintf("Evaluate(%s/%s, n=%d, dir=%q)\n   + MarkExploratory(%s/%s, n=%d, dir=%q)",
			r.exploratory.Dimension, r.exploratory.Value, r.exploratory.SampleSize, r.exploratory.Direction,
			r.explicitExploratory.Dimension, r.explicitExploratory.Value, r.explicitExploratory.SampleSize, r.explicitExploratory.Direction),
		fmt.Sprintf("zone=%s status=%s\nhypothesisID=%q → 仅入探索区", r.exploratory.Zone, r.exploratory.Status, r.exploratory.HypothesisID))

	printRow("② 空方向",
		fmt.Sprintf("Evaluate(region/north, n=%d, observed=%q)\n门槛 MinSample=50", r.insufficient.SampleSize, "increase"),
		fmt.Sprintf("status=%s\nDirection=%q（强制为空）", r.insufficient.Status, r.insufficient.Direction))

	printRow("③ 锁后修改被拒",
		fmt.Sprintf("LockPlan(exp)=ok\nRevise(north: direction increase→decrease)\nPreRegister(device/mobile)"),
		fmt.Sprintf("Revise → %v\nPreRegister → %v\n冻结方向仍为 %q", r.reviseErr, r.lockedRegisterErr, r.storedDirection))

	printRow("④ 同账户归组行数",
		fmt.Sprintf("Account=%s 同时命中 [returning, new_customer]\n归组规则 priority（Priority: new=1 < returning=2）\n重复提交同值幂等；改提 returning 被拒", r.overlapAssignment.AccountID),
		fmt.Sprintf("择一 → %s\n该账户归组表行数 = %d（旧故障为 2 行）", r.overlapAssignment.Value, r.overlapRows))

	fmt.Println("----------------------------------------------------------------------------------------------------------------")
	fmt.Printf("报告分区：确证区 %d 条（含 1 条 insufficient、1 条与主效应方向冲突的 confirmed）｜探索区 %d 条\n",
		len(r.report.Confirmed), len(r.report.Exploratory))
	fmt.Printf("发布裁决：action=%s reason=%s（仅依据 RecordMainEffect 的显著结论）\n", r.decision.Action, r.decision.Reason)
	fmt.Println("口径声明：子群冲突（north 观测 decrease vs 主效应 increase）两边保留；探索区结果再多也不进入裁决。")
	fmt.Println("          若发布结论引用了探索区结果，即说明裁决口径没有回到预注册主效应，该发布建议无效。")
	fmt.Println("================================================================================================================")
}

func printRow(title, record, verdict string) {
	recordLines := strings.Split(record, "\n")
	verdictLines := strings.Split(verdict, "\n")
	lineCount := len(recordLines)
	if len(verdictLines) > lineCount {
		lineCount = len(verdictLines)
	}
	for i := 0; i < lineCount; i++ {
		titleCell := ""
		if i == 0 {
			titleCell = title
		}
		recordCell := ""
		if i < len(recordLines) {
			recordCell = recordLines[i]
		}
		verdictCell := ""
		if i < len(verdictLines) {
			verdictCell = verdictLines[i]
		}
		fmt.Printf("%s | %s | %s\n", padDisplay(titleCell, tableTitleWidth), padDisplay(recordCell, tableRecordWidth), verdictCell)
	}
}

// displayWidth returns the terminal display width: CJK and full-width runes
// occupy two columns.
func displayWidth(value string) int {
	width := 0
	for _, r := range value {
		if r >= 0x1100 && (r <= 0x115F || r == 0x2329 || r == 0x232A ||
			(r >= 0x2E80 && r <= 0xA4CF && r != 0x303F) ||
			(r >= 0xAC00 && r <= 0xD7A3) ||
			(r >= 0xF900 && r <= 0xFAFF) ||
			(r >= 0xFE30 && r <= 0xFE4F) ||
			(r >= 0xFF00 && r <= 0xFF60) ||
			(r >= 0xFFE0 && r <= 0xFFE6) ||
			(r >= 0x1F300 && r <= 0x1FAFF) ||
			(r >= 0x20000 && r <= 0x3FFFD)) {
			width += 2
		} else {
			width++
		}
	}
	return width
}

func padDisplay(value string, width int) string {
	if gap := width - displayWidth(value); gap > 0 {
		return value + strings.Repeat(" ", gap)
	}
	return value
}

func directionOf(h *impl.Hypothesis) string {
	if h == nil {
		return "<missing>"
	}
	return h.Direction
}

func errText(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}
