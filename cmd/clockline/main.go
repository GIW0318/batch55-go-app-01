package main

import (
	"fmt"
	"os"
	"sort"
	"sync"

	task "gsb/batch55-go-app-project-07"
)

func check(ok bool, message string) {
	if !ok {
		fmt.Println("FAIL:", message)
		os.Exit(1)
	}
	fmt.Println("PASS:", message)
}

func main() {
	verifyDuplicateRegisterAndScan()
	verifyFarDeadlineScanIsIdempotent()
	verifySnapshotRestoreAndNoRegression()
	verifyConcurrentRegisterAndScan()
	printClockLine()
}

func verifyDuplicateRegisterAndScan() {
	fmt.Println("\n[重复登记 / 重复扫描]")
	p := task.NewProjectImpedimentCase()
	first, err := p.Register("t-scan", "vendor-api", 1, 0)
	check(err == nil, "首次登记成功")
	second, err := p.Register("t-scan", "vendor-api", 3, 1000)
	check(err == nil && second.CaseID == first.CaseID, "同任务同原因重复登记返回原案")
	check(second.Deadline == first.Deadline && second.Owner == first.Owner, "重复登记不重置截止与责任人")

	escalations, err := p.ScanDue(task.SeverityOneWindowSeconds)
	check(err == nil && len(escalations) == 1, "到截止时扫描只升级一次")
	again, err := p.ScanDue(task.SeverityOneWindowSeconds)
	check(err == nil && len(again) == 0, "同一时刻重复扫描不叠加升级")
	after, _ := p.Case(first.CaseID)
	check(after.Severity == 2 && after.Escalations == 1, "首次升级后级别与次数正确")

	nextDeadline := task.SeverityOneWindowSeconds + task.SeverityTwoWindowSeconds
	escalations, err = p.ScanDue(nextDeadline)
	check(err == nil && len(escalations) == 1 && escalations[0].ToSeverity == 3, "第二级扫描升级到三级")
	again, err = p.ScanDue(nextDeadline)
	check(err == nil && len(again) == 0, "第二级重复扫描不叠加升级")
	maxDeadline := nextDeadline + task.SeverityThreeWindowSeconds
	traces, err := p.ScanDue(maxDeadline)
	check(err == nil && len(traces) == 0, "三级后超时不再升级")
	after, _ = p.Case(first.CaseID)
	check(after.Severity == task.MaxSeverity && after.Escalations == task.MaxEscalations && after.Deadline == maxDeadline, "最高级后不延长截止")
	traces, err = p.ScanDue(maxDeadline)
	check(err == nil && len(traces) == 0, "最高级重复扫描不重复留痕")
}

func verifySnapshotRestoreAndNoRegression() {
	fmt.Println("\n[快照恢复 / 已解除任务不回退]")
	p := task.NewProjectImpedimentCase()
	v, _ := p.Register("t-restore", "vendor-api", 1, 0)
	_, _ = p.ScanDue(task.SeverityOneWindowSeconds)
	data, err := p.Snapshot()
	check(err == nil, "升级后快照成功")
	restored := task.NewProjectImpedimentCase()
	err = restored.Restore(data)
	check(err == nil, "快照恢复成功")
	again, err := restored.ScanDue(task.SeverityOneWindowSeconds)
	check(err == nil && len(again) == 0, "恢复后重复扫描不重复升级")
	r, _ := restored.Case(v.CaseID)
	check(r.Severity == 2 && r.Escalations == 1, "恢复后沿用保存点截止时钟与升级次数")

	p2 := task.NewProjectImpedimentCase()
	c, _ := p2.Register("t-released", "vendor-api", 2, 1000)
	_, _ = p2.Grade(c.CaseID, 2, 2000)
	_, _ = p2.Claim(c.CaseID, "alice", 3000)
	_, _ = p2.MarkResolved(c.CaseID, 4000)
	_, _ = p2.SubmitVerification(c.CaseID, "photo", 5000)
	_, _ = p2.Close(c.CaseID, 6000)
	status, _ := p2.TaskStatus("t-released")
	check(!status.Blocked && status.ClosedCases == 1 && status.ActiveCases == 0, "关闭后任务已解除")
	data, _ = p2.Snapshot()
	p3 := task.NewProjectImpedimentCase()
	check(p3.Restore(data) == nil, "已解除任务快照恢复成功")
	status, _ = p3.TaskStatus("t-released")
	check(!status.Blocked && status.ClosedCases == 1 && status.ActiveCases == 0, "恢复后已解除任务不回退")
	traces, _ := p3.ScanDue(1 << 60)
	check(len(traces) == 0, "恢复后关闭案不参与扫描")
}

func verifyFarDeadlineScanIsIdempotent() {
	fmt.Println("\n[远超时 / 同刻重复扫描去重 / 快照保留闸门]")
	p := task.NewProjectImpedimentCase()
	v, _ := p.Register("t-far", "vendor-api", 1, 0)
	const farNow int64 = 100000
	first, err := p.ScanDue(farNow)
	check(err == nil && len(first) == 1, "远超时首次扫描升级一级")
	second, err := p.ScanDue(farNow)
	check(err == nil && len(second) == 0, "同一时刻重复扫描不再升级")
	data, err := p.Snapshot()
	check(err == nil, "闸门状态快照成功")
	restored := task.NewProjectImpedimentCase()
	check(restored.Restore(data) == nil, "闸门状态恢复成功")
	repeated, err := restored.ScanDue(farNow)
	check(err == nil && len(repeated) == 0, "恢复后同一时刻扫描仍不重复升级")
	if err == nil && len(repeated) == 0 {
		after, _ := restored.Case(v.CaseID)
		check(after.Severity == 2 && after.Escalations == 1, "恢复后级别与升级次数不变")
	}
}

func verifyConcurrentRegisterAndScan() {
	fmt.Println("\n[并发登记 / 并发扫描]")
	p := task.NewProjectImpedimentCase()
	const n = 64
	var wg sync.WaitGroup
	results := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v, err := p.Register("t-concurrent", "same-reason", 1, 0)
			if err != nil {
				results <- ""
				return
			}
			results <- v.CaseID
		}(i)
	}
	wg.Wait()
	close(results)
	ids := map[string]bool{}
	for id := range results {
		ids[id] = true
	}
	check(len(ids) == 1, "64 路并发同原因登记只建立 1 个活跃案")
	v, _ := p.Register("t-concurrent", "same-reason", 1, 0)

	var scanWG sync.WaitGroup
	scanResults := make(chan int, n)
	for i := 0; i < n; i++ {
		scanWG.Add(1)
		go func() {
			defer scanWG.Done()
			escalations, err := p.ScanDue(task.SeverityOneWindowSeconds)
			if err != nil {
				scanResults <- -1
				return
			}
			scanResults <- len(escalations)
		}()
	}
	scanWG.Wait()
	close(scanResults)
	total := 0
	for count := range scanResults {
		total += count
	}
	check(total == 1, "64 路并发到期扫描合计只升级 1 次")
	after, _ := p.Case(v.CaseID)
	check(after.Escalations == 1, "并发后升级次数为 1")
}

func printClockLine() {
	fmt.Println("\n[时钟线]")
	p := task.NewProjectImpedimentCase()
	a, _ := p.Register("schedule", "vendor-api", 1, 0)
	_, _ = p.Grade(a.CaseID, 2, 1000)
	_, _ = p.Claim(a.CaseID, "alice", 2000)
	escalations, _ := p.ScanDue(1000 + task.SeverityTwoWindowSeconds)
	_, _ = p.MarkResolved(a.CaseID, 30000)
	_, _ = p.SubmitVerification(a.CaseID, "photo-a", 40000)
	_, _ = p.Close(a.CaseID, 50000)

	b, _ := p.Register("schedule", "missing-artifact", 2, 100)
	_, _ = p.Grade(b.CaseID, 2, 1100)
	_, _ = p.Claim(b.CaseID, "bob", 2100)
	_, _ = p.MarkResolved(b.CaseID, 2200)
	status, _ := p.TaskStatus("schedule")
	fmt.Printf("验证 A 后状态: blocked=%v active=%d pending=%d verified=%d closed=%d reasons=%v\n",
		status.Blocked, status.ActiveCases, status.PendingVerification, status.VerifiedCases, status.ClosedCases, status.Reasons)
	_, _ = p.SubmitVerification(b.CaseID, "photo-b", 41000)
	status, _ = p.TaskStatus("schedule")
	fmt.Printf("验证 B 后、关闭 B 前状态: blocked=%v active=%d pending=%d verified=%d closed=%d reasons=%v\n",
		status.Blocked, status.ActiveCases, status.PendingVerification, status.VerifiedCases, status.ClosedCases, status.Reasons)
	_, _ = p.Close(b.CaseID, 51000)
	_, _ = p.ScanDue(1000 + task.SeverityTwoWindowSeconds + task.SeverityThreeWindowSeconds)
	status, _ = p.TaskStatus("schedule")
	fmt.Printf("全部关闭后状态: blocked=%v active=%d pending=%d verified=%d closed=%d reasons=%v\n",
		status.Blocked, status.ActiveCases, status.PendingVerification, status.VerifiedCases, status.ClosedCases, status.Reasons)

	for _, id := range []string{a.CaseID, b.CaseID} {
		events, _ := p.Timeline(id)
		sort.Slice(events, func(i, j int) bool {
			if events[i].At == events[j].At {
				return clockRank(events[i].Type) < clockRank(events[j].Type)
			}
			return events[i].At < events[j].At
		})
		v, _ := p.Case(id)
		fmt.Printf("case=%s task=%s reason=%s owner=%s evidence=%s escalations=%d\n",
			id, v.TaskID, v.Reason, v.Owner, v.Evidence, v.Escalations)
		for _, event := range events {
			switch event.Type {
			case "registered":
				fmt.Printf("  t=%4ds 登记 severity=%d deadline=%d\n", event.At, event.ToSeverity, event.Deadline)
			case "graded":
				fmt.Printf("  t=%4ds 定级 %d->%d deadline=%d\n", event.At, event.FromSeverity, event.ToSeverity, event.Deadline)
			case "claimed":
				fmt.Printf("  t=%4ds 认领 owner=%s\n", event.At, event.Owner)
			case "escalated":
				fmt.Printf("  t=%4ds 升级 %d->%d deadline=%d\n", event.At, event.FromSeverity, event.ToSeverity, event.Deadline)
			case "resolved":
				fmt.Printf("  t=%4ds 处理完成/已解决（仍阻塞）\n", event.At)
			case "verified":
				fmt.Printf("  t=%4ds 验证通过 evidence=%s\n", event.At, event.Evidence)
			case "closed":
				fmt.Printf("  t=%4ds 关闭 evidence=%s\n", event.At, event.Evidence)
			case "max_severity_overtime":
				fmt.Printf("  t=%4ds 最高级超时留痕 deadline=%d\n", event.At, event.Deadline)
			}
		}
	}
	if len(escalations) > 0 {
		fmt.Printf("A 首轮扫描升级记录: %+v\n", escalations[0])
	}
}

func clockRank(eventType string) int {
	switch eventType {
	case "registered":
		return 0
	case "graded":
		return 1
	case "claimed":
		return 2
	case "escalated":
		return 3
	case "resolved":
		return 4
	case "verified":
		return 5
	case "closed":
		return 6
	default:
		return 7
	}
}
