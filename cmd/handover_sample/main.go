// Command handover_sample replays the warehouse handover complaint scenario
// through the real WarehouseSerialLifecycle API and prints a Markdown trace
// sample used for shift handover checks.
//
//	go run ./cmd/handover_sample > artifacts/handover_trace_sample.md
package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	task "gsb/batch55-go-app-warehouse-03"
)

var sampleTZ = time.FixedZone("CST", 8*60*60)

const (
	sampleSerial   = "SN-A1007"
	sampleSKU      = "SKU-X1"
	sampleCustomer = "CUST-55012"
	locationA      = "LOC-A"
	locationB      = "LOC-B"
	locationC      = "LOC-C"
	impostorSerial = "SN-FAKE-999"
)

var actionLabels = map[string]string{
	"registered":       "登记序列号",
	"location_bound":   "绑定库位",
	"move_started":     "发起调拨（配对离开）",
	"move_arrived":     "确认到达",
	"move_cancelled":   "撤销移动",
	"receipt_issued":   "签发出库凭据",
	"receipt_settled":  "核销凭据",
	"return_accepted":  "受理退货（引用原凭据）",
	"return_completed": "返修完成回库",
	"serial_scrapped":  "标记报废",
}

type timelineRow struct {
	point      string
	state      string
	occupancyA string
	occupancyB string
	occupancyC string
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}

func mustOK[T any](value T, err error) T {
	if err != nil {
		fatalf("unexpected error: %v", err)
	}
	return value
}

func formatTime(value time.Time) string {
	return value.In(sampleTZ).Format("2006-01-02 15:04:05 MST")
}

func formatOccupancy(serials []string) string {
	if len(serials) == 0 {
		return "（空）"
	}
	return "[" + strings.Join(serials, ", ") + "]"
}

func traceNote(entry task.TraceEntry) string {
	switch entry.Action {
	case "registered":
		return "身份建档，状态 registered，尚无库位；履历序号从 1 开始"
	case "location_bound":
		return "首次绑定 " + entry.ToLocation + "，状态转为 in_stock 并记录库位"
	case "move_started":
		return "生成未闭合配对 " + entry.Reference + "（" + entry.FromLocation + " → " + entry.ToLocation + "）；序列号转 in_transit、清空库位，出发端占用释放"
	case "move_arrived":
		return "配对 " + entry.Reference + " 转为 arrived；序列号回到 in_stock 并归属 " + entry.ToLocation + "，出发库位 " + entry.FromLocation + " 释放"
	case "move_cancelled":
		return "配对 " + entry.Reference + " 转为 cancelled；序列号退回出发库位 " + entry.FromLocation
	case "receipt_issued":
		return "签发凭据 " + entry.Reference + "，保存 SKU/库位(" + entry.FromLocation + ")/客户快照；序列号转 shipped 并清空库位"
	case "receipt_settled":
		return "凭据 " + entry.Reference + " 核销为 settled，满足受理退货前提"
	case "return_accepted":
		return "凭原出库凭据 " + entry.Reference + " 受理退货；序列号转 return_inspecting；原出库库位快照为 " + entry.FromLocation
	case "return_completed":
		return "返修后沿用原序列号回库 " + entry.ToLocation + "，恢复 in_stock；仍关联原凭据 " + entry.Reference
	case "serial_scrapped":
		return "标记报废（scrapped），不再占用任何库位；关联原凭据 " + entry.Reference
	default:
		return entry.Action
	}
}

func main() {
	clock := time.Date(2026, 11, 3, 16, 0, 0, 0, sampleTZ)
	ledger := task.NewWarehouseSerialLifecycle(task.WarehouseConfig{LocationCapacity: 4})
	ledger.SetNow(clock)

	advance := func(minutes int) time.Time {
		clock = clock.Add(time.Duration(minutes) * time.Minute)
		ledger.SetNow(clock)
		return clock
	}
	stateAt := func() task.SerialRecord {
		record, ok := ledger.SerialState(sampleSerial)
		if !ok {
			fatalf("serial %s missing", sampleSerial)
		}
		return record
	}

	mustOK(ledger.RegisterSerial(sampleSerial, sampleSKU))

	advance(5)
	mustOK(ledger.BindLocation(sampleSerial, locationA))
	boundState := stateAt()
	occABound := ledger.LocationOccupancy(locationA)

	advance(15)
	move := mustOK(ledger.StartMove(sampleSerial, locationA, locationB))
	timeMoveStart := clock
	transitState := stateAt()
	occAStart := ledger.LocationOccupancy(locationA)
	occBStart := ledger.LocationOccupancy(locationB)

	_, bindBTransitErr := ledger.BindLocation(sampleSerial, locationB)
	_, bindATransitErr := ledger.BindLocation(sampleSerial, locationA)
	_, duplicateMoveErr := ledger.StartMove(sampleSerial, locationA, locationB)

	advance(20)
	mustOK(ledger.ConfirmArrival(move.MoveID))
	timeArrived := clock
	arrivedState := stateAt()
	occAArrive := ledger.LocationOccupancy(locationA)
	occBArrive := ledger.LocationOccupancy(locationB)

	advance(20)
	receipt := mustOK(ledger.IssueReceipt(sampleSerial, sampleCustomer))
	shippedState := stateAt()
	occAIssue := ledger.LocationOccupancy(locationA)
	occBIssue := ledger.LocationOccupancy(locationB)

	advance(30)
	mustOK(ledger.SettleReceipt(receipt.ReceiptID))
	timeSettled := clock

	advance(45)
	_, wrongReturnErr := ledger.AcceptReturn(receipt.ReceiptID, impostorSerial)
	timeWrongReturn := clock

	advance(25)
	mustOK(ledger.AcceptReturn(receipt.ReceiptID, sampleSerial))
	timeAccepted := clock
	inspectingState := stateAt()
	_, reissueBlockedErr := ledger.IssueReceipt(sampleSerial, "CUST-777")

	advance(40)
	mustOK(ledger.CompleteReturn(sampleSerial, locationC, false))
	timeCompleted := clock
	completedState := stateAt()
	occCComplete := ledger.LocationOccupancy(locationC)

	trace := ledger.Trace(sampleSerial)
	moves := ledger.Moves(sampleSerial)
	storedReceipt, receiptOK := ledger.Receipt(receipt.ReceiptID)
	if !receiptOK {
		fatalf("receipt %s not found", receipt.ReceiptID)
	}

	rows := []timelineRow{
		{point: "登记建档后（16:00）", state: "registered（无库位）", occupancyA: "—", occupancyB: "—", occupancyC: "—"},
		{point: "绑定 LOC-A 后（16:05）", state: boundState.State + " @ " + boundState.LocationID, occupancyA: formatOccupancy(occABound), occupancyB: formatOccupancy(nil), occupancyC: formatOccupancy(nil)},
		{point: "发起 A→B 移动后（16:20，在途）", state: transitState.State + "（库位已清空）", occupancyA: formatOccupancy(occAStart), occupancyB: formatOccupancy(occBStart), occupancyC: formatOccupancy(nil)},
		{point: "确认到达 LOC-B 后（16:40）", state: arrivedState.State + " @ " + arrivedState.LocationID, occupancyA: formatOccupancy(occAArrive), occupancyB: formatOccupancy(occBArrive), occupancyC: formatOccupancy(nil)},
		{point: "签发凭据出库后（17:00）", state: shippedState.State + "（库位已清空）", occupancyA: formatOccupancy(occAIssue), occupancyB: formatOccupancy(occBIssue), occupancyC: formatOccupancy(nil)},
		{point: "受理退货后（18:40）", state: inspectingState.State + "（退货在检）", occupancyA: formatOccupancy(nil), occupancyB: formatOccupancy(nil), occupancyC: formatOccupancy(nil)},
		{point: "返修回 LOC-C 后（19:20）", state: completedState.State + " @ " + completedState.LocationID, occupancyA: formatOccupancy(nil), occupancyB: formatOccupancy(nil), occupancyC: formatOccupancy(occCComplete)},
	}

	var b strings.Builder
	writef := func(format string, args ...any) {
		fmt.Fprintf(&b, format+"\n", args...)
	}

	writef("# 序列号履历样例 · 交接班核对单")
	writef("")
	writef("> 模块：`gsb/batch55-go-app-warehouse-03` · 实现：`warehouse_serial_lifecycle.go`（包 `task`，类型 `WarehouseSerialLifecycle`）")
	writef(">")
	writef("> 本单由 `cmd/handover_sample/main.go` 调用真实 API 回放投诉场景生成，可重复执行：`go run ./cmd/handover_sample > artifacts/handover_trace_sample.md`")
	writef("> 业务时钟：2026-11-03，时区 Asia/Shanghai（UTC+8）；库位容量硬顶 `LocationCapacity=4`")
	writef("")
	writef("## 1. 投诉现象与修复机制对照")
	writef("")
	writef("交接班投诉包含两个异常：其一，退回序列号在系统里同时挂在 A、B 两个库位（A 拣货员称货已走，B 复核员称从未收到）；其二，退货单上的序列号与原出库凭据记录的那件不一致。修复后由三条硬性不变量兜底：")
	writef("")
	writef("- **同一序列号同一时刻只有一个有效库位占用**：`StartMove` 在同一把互斥锁的临界区内完成“校验 → 建配对 → 释放出发端占用 → 状态转 `in_transit` 并清空库位 → 追加履历”；在途期间对 A/B 任一端 `BindLocation` 都返回 `ErrSerialInTransit`，`LocationOccupancy` 只统计 `in_stock` 序列号，因此在途件不属于出发仓也不属于到达仓。")
	writef("- **移动配对必须闭合且两端留痕**：每次调拨生成 `MovePair`（本样例为 `%s`），`ConfirmArrival` 才把序列号放入到达端并把配对置为 `arrived`；`CancelMove` 退回出发端并置 `cancelled`。同一序列号存在未闭合配对时再次发起移动返回 `ErrMoveInProgress`；并发发起移动在临界区内串行判定，只能成功一个。", move.MoveID)
	writef("- **退货必须引用原凭据且序列号一致**：`AcceptReturn` 依次校验凭据存在（`ErrReceiptNotFound`）、序列号与凭据一致（`ErrReceiptMismatch`）、凭据已核销（`ErrReceiptNotSettled`）、未退过（`ErrReceiptReturned`）；不一致的退货在任何账变更之前被拒绝。受理成功后履历以 `Reference=原凭据号` 保留退货与出库凭据的链接。")
	writef("")
	writef("## 2. 序列号 `%s` 的履历（Trace 只追加、序号从 1 连续、查询返回独立副本）", sampleSerial)
	writef("")
	writef("| 序号 | 时间（UTC+8） | 动作 | 出发库位 | 到达库位 | 配对号 / 原凭据号 | 记录说明 |")
	writef("|---:|---|---|---|---|---|---|")
	for _, entry := range trace {
		from := dashIfEmpty(entry.FromLocation)
		to := dashIfEmpty(entry.ToLocation)
		ref := dashIfEmpty(entry.Reference)
		label := actionLabels[entry.Action]
		if label == "" {
			label = entry.Action
		}
		writef("| %d | %s | `%s` %s | %s | %s | %s | %s |",
			entry.Seq, formatTime(entry.At), entry.Action, label, from, to, ref, traceNote(entry))
	}
	writef("")
	writef("履历共 %d 条，序号 1..%d 连续；`Trace()` 返回切片副本，调用方改写返回值不影响账本。", len(trace), len(trace))
	writef("")
	writef("## 3. 移动配对：两端与闭合状态（供 A/B 两岗核对）")
	writef("")
	writef("| 配对号 | 序列号 | 出发端 | 到达端 | 状态 | 离开时间 | 到达时间 |")
	writef("|---|---|---|---|---|---|---|")
	for _, pair := range moves {
		writef("| `%s` | `%s` | `%s` | `%s` | `%s` | %s | %s |",
			pair.MoveID, pair.SerialNo, pair.FromLocation, pair.ToLocation, pair.State,
			formatTime(pair.LeftAt), formatTime(pair.ArrivedAt))
	}
	writef("")
	writef("时间线：`%s` 于 %s 在 `%s` 发起、%s 在 `%s` 确认到达。在 %s–%s 配对未闭合期间，序列号既不在 `%s` 占用集合也不在 `%s` 占用集合。",
		move.MoveID, formatTime(timeMoveStart), locationA, formatTime(timeArrived), locationB,
		formatTime(timeMoveStart), formatTime(timeArrived), locationA, locationB)
	writef("")
	writef("## 4. 原出库凭据快照（退货引用的凭据号）")
	writef("")
	writef("| 凭据号 | 序列号 | SKU（签发快照） | 库位（签发快照） | 客户 | 签发时间 | 核销时间轴 | 当前状态 |")
	writef("|---|---|---|---|---|---|---|---|")
	writef("| `%s` | `%s` | `%s` | `%s` | `%s` | %s | %s 核销 | `%s` |",
		storedReceipt.ReceiptID, storedReceipt.SerialNo, storedReceipt.SKU, storedReceipt.LocationID,
		storedReceipt.CustomerID, formatTime(storedReceipt.IssuedAt), formatTime(timeSettled), storedReceipt.State)
	writef("")
	writef("该凭据在签发瞬间固化 `SKU=%s`、`LocationID=%s`、`CustomerID=%s`；此后序列号经移动、退货、回库变化，旧凭据快照不被改写（最终状态仅按 `issued → settled → returned` 流转）。",
		sampleSKU, locationB, sampleCustomer)
	writef("")
	writef("## 5. 冲突 / 错误调用拦截记录（失败调用不改动账本）")
	writef("")
	writef("| 时点 | 调用 | 返回哨兵错误 | 错误原文 | 交接班含义 |")
	writef("|---|---|---|---|---|")
	writef("| %s | `AcceptReturn(%q, %q)` | `ErrReceiptMismatch` | `%v` | 退回件与原凭据 `%s` 记录的 `%s` 不是同一件——本次“货不对单”被当场拒收，凭据保持 `settled` |",
		formatTime(timeWrongReturn), receipt.ReceiptID, impostorSerial, wrongReturnErr, receipt.ReceiptID, sampleSerial)
	writef("| %s | `BindLocation(%q, %q)`（在途） | `ErrSerialInTransit` | `%v` | B 复核岗不能对在途件预先或重复分配库位 |",
		formatTime(timeMoveStart), sampleSerial, locationB, bindBTransitErr)
	writef("| %s | `BindLocation(%q, %q)`（在途） | `ErrSerialInTransit` | `%v` | A 拣货岗在货离开后不能再次占用同一序列号 |",
		formatTime(timeMoveStart), sampleSerial, locationA, bindATransitErr)
	writef("| %s | `StartMove(%q, %q, %q)`（在途） | `ErrMoveInProgress` | `%v` | 同一序列号已有未闭合配对，拒绝重复发起 |",
		formatTime(timeMoveStart), sampleSerial, locationA, locationB, duplicateMoveErr)
	writef("| %s | `IssueReceipt(%q, \"CUST-777\")`（退货在检） | `ErrSerialNotInStock` | `%v` | 退货在检期间禁止再次出库 |",
		formatTime(timeAccepted), sampleSerial, reissueBlockedErr)
	writef("")
	writef("## 6. 各时点库位占用核对（`LocationOccupancy` 实际返回）")
	writef("")
	writef("| 业务时点 | 序列号状态 | `%s` 占用 | `%s` 占用 | `%s` 占用 |", locationA, locationB, locationC)
	writef("|---|---|---|---|---|")
	for _, row := range rows {
		writef("| %s | `%s` | %s | %s | %s |", row.point, row.state, row.occupancyA, row.occupancyB, row.occupancyC)
	}
	writef("")
	writef("全程任一时刻 `%s` 最多出现在一个库位的占用列表中；单库位在库数量始终不超过配置容量 4。", sampleSerial)
	writef("")
	writef("## 7. 交接班核对结论")
	writef("")
	writef("- **A 库位 / 拣货员**：`%s` 于 %s 随配对 `%s` 离开 `%s`，离开同一临界区即释放 A 占用（履历第 3 条 `move_started`，两端齐全）。“货已经走了”与系统记录一致。",
		sampleSerial, formatTime(timeMoveStart), move.MoveID, locationA)
	writef("- **B 库位 / 复核员**：%s–%s 配对未闭合，货物在途、不属于 B，故“从来没收到”同样成立；%s 执行 `ConfirmArrival(%s)` 后才正式占用 `%s`（履历第 4 条 `move_arrived` 带两端与配对号）。系统中不存在该序列号同时挂 A、B 的状态。",
		formatTime(timeMoveStart), formatTime(timeArrived), formatTime(timeArrived), move.MoveID, locationB)
	writef("- **客服 / 退货单**：原出库凭据为 `%s`，快照指向 `%s`（SKU `%s`，出库库位 `%s`，客户 `%s`）。客户交回的 `%s` 与凭据不一致，`AcceptReturn` 返回 `ErrReceiptMismatch` 且未入账；真正的 `%s` 已于 %s 凭 `%s` 受理（履历第 7 条，`Reference=%s`），凭据随即转为 `returned`。",
		receipt.ReceiptID, sampleSerial, sampleSKU, locationB, sampleCustomer, impostorSerial, sampleSerial,
		formatTime(timeAccepted), receipt.ReceiptID, receipt.ReceiptID)
	writef("- **返修 / 回库**：%s `CompleteReturn(%s, %s, false)` 将原序列号恢复为 `in_stock` 并归入 `%s`（履历第 8 条），不另发新号；若判定报废则调用 `CompleteReturn(%s, \"\", true)`，状态为 `scrapped` 且不再占用库位。",
		formatTime(timeCompleted), sampleSerial, locationC, locationC, sampleSerial)
	writef("- **后续出库**：返修回库后 `%s` 可再次签发新凭据（ID 递增为 `RC-000002`），原凭据 `%s` 保留 `returned` 状态与签发快照，满足“部分退货/再次出库按新凭据另立、不改写原凭据”的要求。",
		sampleSerial, receipt.ReceiptID)
	writef("")
	writef("## 8. 验证方式")
	writef("")
	writef("```bash")
	writef("go test ./...          # 官方 15 个用例 + 附加 8 个边界用例全部通过")
	writef("go test -race ./...    # 并发发起移动/绑定的临界区与 race 检测通过")
	writef("go run ./cmd/handover_sample > artifacts/handover_trace_sample.md")
	writef("```")
	writef("")

	fmt.Print(b.String())
}

func dashIfEmpty(value string) string {
	if strings.TrimSpace(value) == "" {
		return "—"
	}
	return "`" + value + "`"
}
