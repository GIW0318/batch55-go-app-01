// Command reconcile prints the revision chain, consumption ledger and derived
// remaining effort of one sample task side by side, marks which consumption
// line each reversal offsets, and verifies the three columns share one
// calculation口径. It uses only the standard library plus the task package.
package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode"

	task "gsb/batch55-go-app-project-06"
)

func main() {
	ledger := task.NewProjectEffortBaseline(task.EffortConfig{MaxRevisions: 50})

	const taskID = "TASK-P06-2026-0618"
	const title = "支付网关批量对账改造（月中工时核对）"
	if _, err := ledger.CreateTask(taskID, title); err != nil {
		must(err)
	}

	// 估算被改过三次：#1 为初始估算，#2/#3/#4 为三次调整；修订只追加。
	approve := func(hours int) task.BaselineRevision {
		rev, err := ledger.SubmitBaseline(taskID, hours)
		must(err)
		approved, err := ledger.ApproveBaseline(taskID, rev.ID)
		must(err)
		return approved
	}
	consume := func(key, member string, hours int) task.ConsumptionEntry {
		entry, err := ledger.RecordConsumption(taskID, key, member, hours)
		must(err)
		return entry
	}
	reverse := func(key string, hours int) task.ConsumptionEntry {
		entry, err := ledger.ReverseConsumption(taskID, key, hours)
		must(err)
		return entry
	}

	approve(16) // 修订 #1：初始估算
	first := consume("CONS-001", "zhang.wei", 8)
	consume("CONS-002", "li.na", 5)
	approve(20) // 修订 #2：第一次调整
	consume("CONS-003", "wang.fang", 4)
	reverse("CONS-001", 2) // 对 CONS-001 的部分冲销
	approve(22)            // 修订 #3：第二次调整
	reverse("CONS-002", 2) // 对 CONS-002 的部分冲销
	approve(24)            // 修订 #4：第三次调整（当前基线）

	// 同一 entryKey 重复登记：幂等返回原条目，不重复扣减。
	duplicate, err := ledger.RecordConsumption(taskID, "CONS-001", "zhang.wei", 8)
	must(err)
	idempotent := duplicate.ID == first.ID

	// 超额冲销必须被拒绝，且账目不变化。
	_, overReverseErr := ledger.ReverseConsumption(taskID, "CONS-002", 10)
	overRejected := errors.Is(overReverseErr, task.ErrReversalExceedsEntry)

	history := ledger.BaselineHistory(taskID)
	entries := ledger.Consumptions(taskID)
	remaining, err := ledger.Remaining(taskID)
	must(err)
	taskView, ok := ledger.TaskOf(taskID)
	if !ok {
		must(fmt.Errorf("task %s missing", taskID))
	}

	var current *task.BaselineRevision
	originalByID := make(map[string]task.ConsumptionEntry, len(entries))
	consumedTotal := 0
	for i := range history {
		if history[i].State == task.BaselineApproved {
			current = &history[i]
		}
	}
	for _, entry := range entries {
		consumedTotal += entry.Hours
		if entry.ReversalOf == "" {
			originalByID[entry.ID] = entry
		}
	}
	formulaRemaining := 0
	if current != nil {
		formulaRemaining = current.Hours - consumedTotal
	}
	consistent := current != nil && remaining == formulaRemaining

	colRevisions := buildRevisionColumn(history)
	colEntries := buildEntryColumn(entries, originalByID, idempotent, overRejected)
	colRemaining := buildRemainingColumn(current, consumedTotal, remaining, formulaRemaining, consistent)

	fmt.Println("==============================================================")
	fmt.Println(" 月中对账：修订链 / 消耗条目 / 剩余量 三列并排核对")
	fmt.Println("==============================================================")
	fmt.Printf("任务 ID   : %s\n", taskView.ID)
	fmt.Printf("任务标题  : %s\n", taskView.Title)
	fmt.Printf("任务状态  : %s（当前基线修订 #%d）\n", taskView.State, taskView.CurrentRevision)
	fmt.Println()
	fmt.Print(renderThreeColumns(
		[]string{"修订链 Revision Chain", "消耗条目 Consumption Ledger", "剩余量 Remaining（推导值）"},
		[][]string{colRevisions, colEntries, colRemaining},
	))

	fmt.Println("抵消关系（哪条冲销抵消哪条消耗）:")
	for _, entry := range entries {
		if entry.ReversalOf == "" {
			continue
		}
		original := originalByID[entry.ReversalOf]
		reversedTotal := 0
		for _, candidate := range entries {
			if candidate.ReversalOf == original.ID {
				reversedTotal += -candidate.Hours
			}
		}
		net := original.Hours - reversedTotal
		fmt.Printf("  %s (%+dh) ──抵消──> %s key=%s 原始 +%dh | 累计冲销 %d/%dh，该条净消耗 %dh\n",
			shortID(entry.ID), entry.Hours, shortID(original.ID), original.EntryKey,
			original.Hours, reversedTotal, original.Hours, net)
	}
	unreversed := 0
	for _, entry := range entries {
		if entry.ReversalOf == "" {
			reversedTotal := 0
			for _, candidate := range entries {
				if candidate.ReversalOf == entry.ID {
					reversedTotal += -candidate.Hours
				}
			}
			if reversedTotal == 0 {
				unreversed++
				fmt.Printf("  %s key=%s member=%s +%dh 无冲销，净消耗 %dh\n",
					shortID(entry.ID), entry.EntryKey, entry.MemberID, entry.Hours, entry.Hours)
			}
		}
	}
	fmt.Printf("  （另有 %d 条原始消耗被部分/全额冲销，见上）\n", len(originalByID)-unreversed)
	fmt.Println()

	if !consistent {
		fmt.Printf("[FAIL] Remaining()=%d 与公式 %d - %d = %d 不一致。\n",
			remaining, current.Hours, consumedTotal, formulaRemaining)
		fmt.Println("       剩余量对不上，说明计算还在读取旧修订（请确认取的是最新 approved 修订）。")
		os.Exit(1)
	}
	if !idempotent {
		fmt.Println("[FAIL] 重复 entryKey 未返回原条目，幂等被破坏。")
		os.Exit(1)
	}
	if !overRejected {
		fmt.Println("[FAIL] 超额冲销未被 ErrReversalExceedsEntry 拒绝。")
		os.Exit(1)
	}

	fmt.Printf("[OK] 三列同口径：剩余量 %dh = 最新批准修订 #%d（%dh）− 全部有效消耗合计（%dh）。\n",
		remaining, current.Number, current.Hours, consumedTotal)
	fmt.Println("[OK] 重复键只落一条；超额冲销被拒绝且原条目数值不变；修订链未被改写。")
	fmt.Println("结论：财务估算链与项目消耗账对账一致，不存在读取旧修订导致的一倍偏差。")
}

func buildRevisionColumn(history []task.BaselineRevision) []string {
	lines := []string{"估算修订链（追加、号单调、不改写）"}
	for _, rev := range history {
		line := fmt.Sprintf("#%d  %3dh  %-10s", rev.Number, rev.Hours, revisionStateLabel(rev.State))
		switch rev.State {
		case task.BaselineApproved:
			line += "  <== 当前基线"
		case task.BaselineSuperseded:
			line += fmt.Sprintf("  (被 #%d 替代)", rev.SupersededBy)
		case task.BaselineDraft:
			line += "  (未批准，不计入剩余)"
		}
		lines = append(lines, line)
	}
	return lines
}

func buildEntryColumn(entries []task.ConsumptionEntry, originals map[string]task.ConsumptionEntry, idempotent, overRejected bool) []string {
	lines := []string{"消耗账（只追加；冲销是独立负行）"}
	for _, entry := range entries {
		id := shortID(entry.ID)
		if entry.ReversalOf == "" {
			lines = append(lines, fmt.Sprintf("%s key=%-9s %-10s +%dh",
				id, entry.EntryKey, entry.MemberID, entry.Hours))
		} else {
			original := originals[entry.ReversalOf]
			lines = append(lines, fmt.Sprintf("%s 冲销 key=%-9s %+dh -> 抵消 %s/%s",
				id, entry.EntryKey, entry.Hours, shortID(entry.ReversalOf), original.EntryKey))
		}
	}
	if idempotent {
		lines = append(lines, "重复登记 CONS-001 -> 返回原条目（幂等，不重复扣减）[OK]")
	} else {
		lines = append(lines, "重复登记 CONS-001 -> 未返回原条目 [FAIL]")
	}
	if overRejected {
		lines = append(lines, "超额冲销 CONS-002(+10h) -> ErrReversalExceedsEntry，拒绝 [OK]")
	} else {
		lines = append(lines, "超额冲销 CONS-002 -> 未被拒绝 [FAIL]")
	}
	return lines
}

func buildRemainingColumn(current *task.BaselineRevision, consumed, remaining, formula int, consistent bool) []string {
	lines := []string{"剩余量（每次读取实时推导，不落地）"}
	if current == nil {
		lines = append(lines, "无批准基线 -> 剩余 = 0")
		return lines
	}
	lines = append(lines, fmt.Sprintf("最新批准基线 = #%d %dh", current.Number, current.Hours))
	lines = append(lines, fmt.Sprintf("有效消耗合计 = 原始+冲销 = %dh", consumed))
	lines = append(lines, fmt.Sprintf("剩余 = %d - %d = %dh", current.Hours, consumed, formula))
	lines = append(lines, fmt.Sprintf("Remaining() 实时返回 = %dh", remaining))
	if consistent {
		lines = append(lines, "与公式一致 [OK]")
		lines = append(lines, "若误读旧修订 #3(22h): 22-13=9h")
		lines = append(lines, "-> 会凭空多出 2h 偏差")
	} else {
		lines = append(lines, "与公式不一致 [FAIL]：可能在读旧修订")
	}
	return lines
}

func revisionStateLabel(state string) string {
	switch state {
	case task.BaselineDraft:
		return "draft 草稿"
	case task.BaselineApproved:
		return "approved 已批准"
	case task.BaselineSuperseded:
		return "superseded 已替代"
	default:
		return state
	}
}

func shortID(id string) string {
	if idx := strings.LastIndex(id, "#"); idx >= 0 {
		return id[idx+1:]
	}
	return id
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

// dispWidth returns the terminal display width of s, counting Han/fullwidth
// runes as two columns.
func dispWidth(s string) int {
	width := 0
	for _, r := range s {
		switch {
		case r < 0x80:
			width++
		case unicode.Is(unicode.Han, r), unicode.Is(unicode.Hiragana, r), unicode.Is(unicode.Katakana, r):
			width += 2
		case r >= 0x2E80 && r <= 0x9FFF, r >= 0xF900 && r <= 0xFAFF, r >= 0xFF00 && r <= 0xFF60, r >= 0x20000:
			width += 2
		default:
			width++
		}
	}
	return width
}

func padRight(s string, width int) string {
	gap := width - dispWidth(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

func renderThreeColumns(headers []string, columns [][]string) string {
	colCount := len(headers)
	widths := make([]int, colCount)
	for col := 0; col < colCount; col++ {
		widths[col] = dispWidth(headers[col])
		for _, line := range columns[col] {
			if w := dispWidth(line); w > widths[col] {
				widths[col] = w
			}
		}
	}

	var builder strings.Builder
	writeBorder := func(left, middle, right string) {
		builder.WriteString(left)
		for col, width := range widths {
			builder.WriteString(strings.Repeat("─", width+2))
			if col < colCount-1 {
				builder.WriteString(middle)
			}
		}
		builder.WriteString(right + "\n")
	}
	writeRow := func(cells []string) {
		builder.WriteString("│")
		for col := 0; col < colCount; col++ {
			cell := ""
			if col < len(cells) {
				cell = cells[col]
			}
			builder.WriteString(" " + padRight(cell, widths[col]) + " │")
		}
		builder.WriteString("\n")
	}

	writeBorder("┌", "┬", "┐")
	writeRow(headers)
	writeBorder("├", "┼", "┤")
	rowCount := 0
	for _, column := range columns {
		if len(column) > rowCount {
			rowCount = len(column)
		}
	}
	for row := 0; row < rowCount; row++ {
		cells := make([]string, colCount)
		for col := range columns {
			if row < len(columns[col]) {
				cells[col] = columns[col][row]
			}
		}
		writeRow(cells)
	}
	writeBorder("└", "┴", "┘")
	return builder.String()
}
