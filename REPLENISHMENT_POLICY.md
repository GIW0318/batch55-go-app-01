# 补货口径说明（gsb/batch55-go-app-warehouse-07 · warehouse_replenish_point.go）

> 复盘会问题：补货点 50、可用 40、在途 5，却建议补 15；释放后需求窗口变化改写任务数量；
> 已取消任务库位预占未归还；容量预占被做成商品可售库存预留。
> 本文统一「补货点快照 → 任务冻结 → 目标库位体积/承重预占」的计算口径，并给出
> 建议量、任务状态、库位剩余容量三本账的核对方法与验证输出。

- 模块：`gsb/batch55-go-app-warehouse-07`，包名 `task`
- 核心类型：`WarehouseReplenishPoint`（文件 `warehouse_replenish_point.go`）
- 门槛测试：`tests/test_warehouse_replenish_point_test.go` 共 15 个用例，`go test ./...` 全过，未改动、未跳过。
- 附加验证：`warehouse_replenish_point_verify_test.go`（并发释放/取消、快照恢复生命周期、口径走查、安全库存分摊），`-race` 通过。

## 0. 一句话结论

题面种子场景（补货点 `50`、可用 `40`、在途 `5`）的正确建议量是：

```
建议量 = 补货点 50 − 可用 40 − 在途 5 = 5
```

- `15 = 50 − 40 + 5`：把在途当成了加项（符号错误），或等价于把在途重复计入；
- `0`：把同一在途批次同时抵了「补货点缺口」和「可用量」，重复抵扣；
- 正确实现中在途只在公式里扣一次，且 `Available` 只来自已确认入库/出库的数量账，不含在途。

## 1. 三本账与数据模型

系统在一把互斥锁内维护三套互相独立、可勾稽的台账：

| 账本 | 来源/字段 | 口径 |
| --- | --- | --- |
| 数量账（可用） | `RecordReceipt` / `RecordConsumption` | `Available(bin,sku) = Σ已确认入库 − Σ已登记出库`，不含在途、不含容量 |
| 需求/快照账 | `ComputePoint` → `ReplenishPoint`（追加历史） | 补货点快照，24h 有效；过期拒绝出建议/释放 |
| 任务账 | `ProposeTask` / `ReleaseTask` / `Start` / `Complete` / `Cancel` / `Merge` | 任务数量在释放时冻结，状态机单向流转 |
| 容量账 | `SetBinCapacity` + `CapacityReservation` + `BinCapacity` + `CapacitySettlement` | 只核算目标库位体积/承重：`Total / Used(完成结算) / Reserved(开放任务预占)` |
| 在途账（派生） | `RecordInbound` 批次 + 已释放任务 | `InTransit = 未到期望时刻的 inbound 批次 + 已释放/执行中任务冻结量` |

关键边界：**容量预占不是商品可售库存预留**。预占量只由 `SKUProfile.UnitVolume/UnitWeight × 任务数量` 决定，
不扣减 SKU 可售数量，不读取在途量，也不占用任务目标库位以外的任何库位。

## 2. 补货点计算过程（行为 1、3）

公式（严格按题面）：

```
窗口需求总量 DemandTotal = Σ 窗口内同一 bin+sku 已登记出库消耗 qty
窗口日均需求（向上取整）  = ceil(DemandTotal / WindowDays)
补货点 Point              = ceil(DemandTotal / WindowDays) × LeadTimeDays + SafetyStock
快照有效期               = ComputedAt + PointTTLSeconds（PointTTLSeconds = 24×60×60 = 86400 秒）
```

窗口区间为 `[at − WindowDays × 86400, at]`（天按 86400 秒换算，与快照 TTL 同一时间轴），
只统计该区间内 `RecordConsumption` 记录；补货点**不读取在途量**，因此在途高低不会直接抬高补货点。

题面种子（`seedBin`，`ComputePoint("B1","SKU1", windowDays=5, leadTimeDays=2, safetyStock=10, at=5000)`）：

| 步骤 | 数值 |
| --- | --- |
| 出库记录 | 5 笔 × 20，时间戳 `1000,2000,3000,4000,5000`，全部落在窗口内 |
| `DemandTotal` | `5 × 20 = 100`（测试断言 `point.DemandTotal == 100`） |
| 日均向上取整 | `ceil(100 / 5) = 20` |
| 提前期部分 | `20 × 2 = 40` |
| 安全库存 | `10` |
| **补货点 `Point`** | `40 + 10 = 50`（测试断言 `point.Point == 50`） |
| 快照时间 | `ComputedAt = 5000`，`ExpiresAt = 5000 + 86400 = 91400`，`Valid = true` |

快照口径：

- 每次 `ComputePoint` 都追加一条快照，**旧快照保留**，可用 `PointHistory(bin,sku)` 做历史查询；
- `Suggestion` / `ProposeTask` / `ReleaseTask` 只认最近一条有效快照；`at > ExpiresAt` 即返回
  `ErrPointExpired`（`TestPointExpires` 在 `5000+86400+1 = 91401` 断言该错误），必须重算后才能出建议；
- 释放时还会校验任务携带的 `FrozenExpiresAt`，过期快照不能继续用于释放任务。

补货点只随需求窗口、提前期、安全库存变化；需求窗口变化后重新 `ComputePoint` 才产生新快照，
已释放任务绑定的旧快照与冻结依据不受影响。

## 3. 建议量计算过程（行为 2、硬约束）

固定公式，在途只扣一次：

```
建议量 Quantity = Point − Available − InTransit
```

题面种子在 `at = 5000`（任务尚未创建）时：

| 项 | 计算 | 值 |
| --- | --- | --- |
| `Point` | 见第 2 节 | `50` |
| `Available` | `RecordReceipt(140@0)` − `5 × RecordConsumption(20)` = `140 − 100` | `40` |
| `InTransit` | `RecordInbound(5, expectedAt=1000000)`，查询时刻 5000 < 1000000，批次未到期望时刻 | `5` |
| **`Quantity`** | `50 − 40 − 5` | **`5`** |

对应测试：`TestSuggestionSubtractsTransitOnce` 断言 `(Point, Available, InTransit, Quantity) = (50,40,5,5)`；
`TestInTransitCountsOnce` 断言 `InTransit(...,5000) == 5`。

防重复抵扣的设计：

- `Available` 只汇总已确认入库（`RecordReceipt`）与出库消耗（`RecordConsumption`），**天然不含在途批次**；
- 在途只在 `InTransit` 一处进入公式；同一个 inbound 批次不会既进可用又进在途；
- 公式不做 `max(0, …)` 静默截断：`Quantity <= 0` 时 `Suggestion` 返回带完整明细的建议与
  `ErrNoReplenishment`，`ProposeTask` 直接返回 `ErrNoReplenishment` 且**不创建任务**
  （硬约束：建议量不足返回无需补货，而不是释放零数量任务）。

## 4. 在途口径（行为 10、快照勾稽）

`InTransit(binID, sku, at)` 是派生量，由两部分相加：

```
InTransit = A + B
A = Σ inbound 批次 qty，满足 bin+sku 相同 且 at < ExpectedAt
B = Σ 同 bin+sku 任务 Quantity，状态为 TaskReleased / TaskExecuting
```

- **A：独立在途批次**。`RecordInbound(bin,sku,qty,expectedAt)` 登记到货计划；在到达期望入库时刻前
  计入可抵扣在途；`at >= ExpectedAt` 后移出（到点视为到货，实物确认另由 `RecordReceipt` 登记进数量账）。
  `TestInTransitByExpectedArrival`：`InTransit@5000 = 5`，`InTransit@1000001 = 0`。
- **B：已释放任务的冻结数量**。任务释放即形成本轮补货在途，释放后仍计入在途；
  任务完成、取消或被合并关闭后移出。草稿（`TaskProposed`）不计入。

题面链路的数字勾稽（也是 `TestSnapshotRestore` 的断言）：

| 时刻/状态 | A 独立批次 | B 已释放任务 | `InTransit` |
| --- | --- | --- | --- |
| `@5000`，仅种子 | 5（expectedAt=1000000 未到） | 0（尚无任务） | **5** |
| `@5100` 释放 qty=5 任务后，`@6000` 查询 | 5 | 5（`TaskReleased`，冻结量 5） | **10** |
| 快照恢复到新实例后 `@6000` | 5（记录恢复） | 5（任务恢复为 Released） | **10** |
| 取消该任务后 `@6001` | 5 | 0（`TaskCancelled`） | **5** |
| 任务完成后 `@6000` | 5 | 0（`TaskCompleted`） | **5** |

由此保证行为 10 的三条要求：

1. 任务释放后其数量仍在在途账中，下一轮建议自动把本轮补货计入管道，不会立刻开出第二次补货；
   演示程序中释放后第二轮 `Suggestion` 得 `50 − 40 − 10 = 0` 并返回 `ErrNoReplenishment`，
   再次 `ProposeTask` 同样被拒。
2. 在途晚到（批次到 ExpectedAt）只会改变下一轮派生值，**不触发**对已释放任务的改小或取消；
   任务数量一经释放不可改。
3. 未确认/未到点的在途按登记口径计入 A；已确认入库走 `RecordReceipt` 增加 `Available`。

## 5. 任务冻结与生命周期（行为 4、5、8、9）

### 5.1 提案与冻结

- `ProposeTask(bin,sku,at)`：用当前有效快照按第 3 节计算建议量，创建 `TaskProposed` 草稿，
  `Quantity = 当前建议量`，并写入冻结依据 `FrozenPoint/FrozenAvailable/FrozenInTransit`
  与 `FrozenExpiresAt`（快照到期时刻）。草稿不占容量、不限制同键多草稿
  （`TestOneOpenTaskPerBinSKU` 中连续两次 `ProposeTask` 均成功）。
- `ReleaseTask(taskID,at)` 成功时密封：校验任务为 `Proposed`、快照未过期、同 bin+sku 无
  `Released/Executing` 开放任务、容量充足；随后创建 Held 预占，状态转 `TaskReleased`，
  回填 `ReservedVolume/ReservedWeight` 与 `ReleasedAt`。
- 冻结后任何需求变化都不改写任务：`TestReleaseFreezesQuantity` 在释放后追加
  `RecordConsumption(10 @6000)`，再查任务仍为 `Quantity=5` 且冻结依据 `(50,40,5)`。

### 5.2 同库位同 SKU 唯一开放任务

- 「开放任务」= 状态 `TaskReleased` 或 `TaskExecuting`（持有容量预占）；草稿不阻塞首次释放。
- 释放时在同一临界区内扫描同 bin+sku 的其他开放任务，存在即返回 `ErrOpenTaskExists`，
  被拒任务保持 `TaskProposed`、不产生预占（`TestOneOpenTaskPerBinSKU`：先释放 T1 成功，
  再释放 T2 返回 `ErrOpenTaskExists`，T2 仍为 Proposed）。
- 只有完成、取消或合并（源任务转 `TaskMerged`）后，该键才允许再开新任务。

### 5.3 状态机与取消/完成

```
Proposed ──Release──▶ Released ──Start──▶ Executing ──Complete(actualV,actualW)──▶ Completed
   │                    │                        │
   └──── Cancel ────────┴──── Cancel ────────────┴──────────────────────────────▶ Cancelled
Proposed/Released/Executing ──MergeTasks──▶ 新合并任务(Proposed 或 Released)；源任务全部 Merged
```

- **取消**（`TestCancelReleasesReservation`）：`Released/Executing` 任务把 Held 预占全额归还——
  库位 `ReservedVolume/ReservedWeight` 减去预占量，`CapacityReservation.State → ReservationReleased`，
  任务 `→ TaskCancelled`；取消后再次取消/执行均返回 `ErrTaskState`，不可再执行。
  草稿取消无预占，直接转 Cancelled。
- **完成**（`TestStartAndCompleteTask`）：`CompleteTask(taskID, actualVolume, actualWeight, at)`
  按实际入库体积/承重结算：核销原计划预占（`Reserved −= 计划量`），库位 `Used += 实际量`，
  预占记录 `→ ReservationConsumed` 且**保留计划值不被静默改写**；同时追加
  `CapacitySettlement{Planned, Actual, DiffVolume, DiffWeight, At}`，可通过
  `Settlement(taskID)` / `Settlements()` 查询差额。任务数量始终是释放时冻结值。

### 5.4 合并（行为 9）

- 仅允许同一 SKU 的任务合并（不限制库位，官方用例合并 `B1` 与 `B2` 的两条 SKU1 草稿）；
  少于 2 条、重复 ID、不存在、已终结（Completed/Cancelled/Merged）或跨 SKU 均拒绝。
- 数量求和生成一条新任务（新 TaskID），所有源任务转 `TaskMerged`；`MergeRecord` 记录来源 ID、
  目标库位、合计数量与时间。官方 `TestMergeProposedTasks`：合并后 `State=TaskProposed`、`Quantity=10`，
  两条源任务均为 `TaskMerged`。
- 若源任务含已释放/执行中任务：先在锁内做合并后容量校验（按「源预占将归还」后的余量），
  失败整体拒绝、无任何写入；成功后归还各源预占，再按 `合计数量 × 单位用量` 在合并目标库位
  （取首个源任务库位）**重算一条** Held 预占，不重复占用容量；目标键存在合并集合外的开放任务时
  返回 `ErrOpenTaskExists`。

## 6. 目标库位体积/承重预占口径（行为 6、7）

预占量与剩余容量校验（释放临界区内原子完成）：

```
needVolume = task.Quantity × SKUProfile.UnitVolume
needWeight = task.Quantity × SKUProfile.UnitWeight
remainingVolume = BinCapacity.TotalVolume − UsedVolume − ReservedVolume
remainingWeight = BinCapacity.TotalWeight − UsedWeight − ReservedWeight
若 needVolume > remainingVolume 或 needWeight > remainingWeight → ErrCapacityExceeded
```

- `SetSKUProfile("SKU1",1,1)` + 数量 5 → 预占 `(Volume=5, Weight=5)`，
  `BinUsage("B1").ReservedVolume/ReservedWeight == (5,5)`
  （`TestReservationHeldOnRelease`）。
- `SetSKUProfile("SKU1",2,3)` + 数量 5 → 预占 `(10,15)`，库位已预占 `(10,15)`
  （`TestReservationUsesUnitProfile`）。
- 容量不足拒绝（`TestReleaseRequiresCapacity`）：`SetBinCapacity("B2", 3, 100)`，
  单位用量 `(1,1)`、任务数量 5 → 需要体积 5，而 `剩余体积 = 3 − 0 − 0 = 3 < 5`，
  返回 `ErrCapacityExceeded`；随后断言任务仍为 `TaskProposed`、
  `Reservation(taskID)` 返回 `ErrReservationMiss`——**拒绝路径不留下任何部分预占或半开任务**。
- 容量账与数量账分离：`RecordReceipt/RecordConsumption` 只改数量账，不直接改容量 `Used`；
  容量 `Used` 只在任务完成按实际入库结算时增加。预占只影响目标库位的 `Reserved` 计数器，
  与 SKU 可售数量、在途量无关，也不占用其他库位。

并发原子性：`WarehouseReplenishPoint` 内部只有一把 `sync.Mutex`，所有导出方法
（含 `ReleaseTask` 的「容量检查 + 预占 + 状态翻转」、`CancelTask` 的「归还 + 状态翻转」、
`MergeTasks` 的校验/归还/重算、`Snapshot/Restore`）都在临界区内完成。因此：

- 容量检查与预占是原子的，不会有两个释放同时通过同一笔剩余容量；
- 同一库位同一 SKU 的释放与取消互斥；
- 并发释放同一键时恰有一个成功，其余得到 `ErrOpenTaskExists`；
- 并发取消/释放不会重复预占或漏归还。

附加压测 `TestVerifyConcurrentReleaseCancel`：48 个草稿并发释放同一 B1/SKU1
（断言成功数=1、`ErrOpenTaskExists`=47），随后 10 轮「并发取消当前开放任务 + 8 个新草稿并发释放」
churn，每轮后核对 `BinUsage.Reserved* == Σ Held 预占`、每键活跃任务 ≤1、Held 预占与
`Quantity×单位用量` 一致、计数器非负；收尾取消后 `Reserved=(0,0)`。该用例在
`go test -race` 下通过，并以 `-count=20` 重复压测通过。

## 7. 快照恢复一致性（硬约束）

`Snapshot()` 将全部台账序列化为 JSON：库位容量账、SKU 档案、入库/出库/在途记录、
全部补货点历史、任务（含冻结依据）、预占记录、完成差额、安全库存分摊、合并记录与任务序号。

`Restore(data)` 在新实例上重建所有 map/slice，并**以 `State=Held` 的预占记录为准重建
库位 `ReservedVolume/ReservedWeight` 计数器**（容量账对账），`Used` 等结算字段原样恢复；
`Available` 与 `InTransit` 由记录+任务派生，因此恢复后天然一致。

官方 `TestSnapshotRestore`（单跑命令见第 10 节）断言恢复后：

- 任务 `TaskID` 状态 `TaskReleased`、`Quantity == 5`；
- 预占状态 `ReservationHeld`、`Volume == 5`；
- `Available("B1","SKU1") == 40`；
- `InTransit("B1","SKU1",6000) == 10`（5 个独立在途批次 + 5 个已释放任务）。

附加 `TestVerifySnapshotRestoreLifecycle` 进一步验证：恢复实例上取消任务后预占全额归还、
在途回落为 5；完成差额 `(计划(5,5) → 实际(6,4)，Diff=(+1,-1))` 与 Consumed 计划值
跨快照恢复仍可查询，恢复后库位 `Used=(6,4)`、`Reserved=(0,0)`。

## 8. 共享安全库存分摊与差额可查（行为 11）

- `SetSharedSafetyStock(sku, total, binIDs)` 登记同一 SKU 跨多库位的共享安全库存池：
  按库位数整除取底，余数按 `binIDs` 顺序每个库位加 1，返回份额 map，并可经
  `SafetyStockPool(sku)` 查询。
- 各库位调用 `ComputePoint(..., safetyStock=该库位份额, ...)`，每次计算追加一条
  `SafetyAllocation{SKU,BinID,SafetyStock,Point,ComputedAt}`；`SafetyAllocations(sku)` /
  `AllAllocations()` 可查分摊明细，份额合计等于池总量。
  附加用例 `TestVerifySharedSafetyAllocation`：总量 11 跨 B1/B2/B3 → `(4,4,3)`，
  三个库位快照点分别为 4/4/3（窗口无消耗时 `Point = 安全库存份额`），分摊合计 11。
- 容量预占与实际入库体积/承重的差额由 `CapacitySettlement` 永久留痕（见 5.3），
  任务数量与预占计划记录均不被静默改写。

## 9. 三本账核对清单（运营复盘可直接照做）

对每个 `(binID, sku)` 按顺序核对：

1. **建议量账**：取最近有效 `ReplenishPoint`（未过期），核对
   `Point = ceil(窗口消耗/窗口天数)×提前期 + 安全库存`；
   `Available = 入库−出库`；`InTransit = 未到点批次 + 活跃任务量`；
   `Quantity = Point − Available − InTransit`（种子场景必须为 5）。
2. **任务状态账**：`OpenTask/ActiveTasks` 确认同键至多一条 Released/Executing；
   每条任务 `Quantity` 与 `Frozen*` 不可变；终态任务（Completed/Cancelled/Merged）齐备；
   失败释放的草稿仍为 Proposed 且无预占。
3. **库位容量账**：`BinUsage` 的 `Reserved*` 必须等于 `Reservations()` 中所有 Held 之和；
   每条 Held 预占 `(Volume,Weight) == 任务.Quantity × SKUProfile 单位用量`；
   取消后 Reserved 归零、预占 Released；完成后 Reserved 核销、Used 增实际、Settlement 差额可查；
   合并后只有一条合并任务的一条重算预占，源预占均 Released。
4. **恢复核对**：`Snapshot → 新实例 Restore` 后重复 1–3，任务/预占/在途数字一致。

## 10. 验证输出与复现命令

环境：Go `go1.23.4 linux/amd64`；沙箱默认 `GOCACHE` 目录只读，以下命令均带
`GOCACHE=/tmp/gocache-wh`（普通环境无需该变量）。原始完整日志见仓库 `VERIFICATION_OUTPUT.txt`。

```bash
# 门槛：15 个官方用例全过（tests/ 包），外加根包 4 个附加验证用例
GOCACHE=/tmp/gocache-wh go test ./... -count=1 -v

# 快照恢复单跑（官方用例）
GOCACHE=/tmp/gocache-wh go test ./tests/ -run '^TestSnapshotRestore$' -v -count=1

# 并发释放/取消单跑 + race
GOCACHE=/tmp/gocache-wh go test . -run '^TestVerifyConcurrentReleaseCancel$' -race -v -count=1

# 全模块 race
GOCACHE=/tmp/gocache-wh go test -race ./... -count=1

# 并发压测重复 20 轮
GOCACHE=/tmp/gocache-wh go test . -run '^TestVerifyConcurrentReleaseCancel$' -count=20

# 静态检查/格式
GOCACHE=/tmp/gocache-wh go vet ./...
gofmt -l .   # 无输出
```

门槛结果（`go test ./... -count=1 -v`，官方 15 用例全部 `--- PASS`）：

```
--- PASS: TestComputePointFormula (0.00s)
--- PASS: TestSuggestionSubtractsTransitOnce (0.00s)
--- PASS: TestInTransitCountsOnce (0.00s)
--- PASS: TestReleaseFreezesQuantity (0.00s)
--- PASS: TestReleaseRequiresCapacity (0.00s)
--- PASS: TestOneOpenTaskPerBinSKU (0.00s)
--- PASS: TestCancelReleasesReservation (0.00s)
--- PASS: TestStartAndCompleteTask (0.00s)
--- PASS: TestReservationHeldOnRelease (0.00s)
--- PASS: TestReservationUsesUnitProfile (0.00s)
--- PASS: TestPointExpires (0.00s)
--- PASS: TestInTransitByExpectedArrival (0.00s)
--- PASS: TestMergeProposedTasks (0.00s)
--- PASS: TestSnapshotRestore (0.00s)
--- PASS: TestAvailableAfterConsumption (0.00s)
PASS
ok  	gsb/batch55-go-app-warehouse-07/tests
```

附加验证（根包，同样全过）：

```
--- PASS: TestVerifyConcurrentReleaseCancel (0.00s)   # -race
--- PASS: TestVerifySnapshotRestoreLifecycle (0.00s)  # -race
--- PASS: TestVerifyPolicyWalkthrough (0.00s)         # -race
--- PASS: TestVerifySharedSafetyAllocation (0.00s)   # -race
ok  	gsb/batch55-go-app-warehouse-07
ok  	gsb/batch55-go-app-warehouse-07/tests      # go test -race ./...
```

题面数字链路的程序演算输出（节选，完整见 `VERIFICATION_OUTPUT.txt` 第 6 段）：

```
[1] 补货点: 窗口消耗总量=100 (5笔 x 20); 窗口天数=5; 日均向上取整=ceil(100/5)=20
    补货点 = ceil(100/5) x 提前期2 + 安全库存10 = 20 x 2 + 10 = 50; 快照 ExpiresAt=91400 (24h)
[2] 可用量(数量账) = 已确认入库140 - 窗口内出库100 = 40
    在途量 = 已登记未到期望时刻批次 5 (ExpectedAt=1000000, 查询@5000) = 5
    建议量 = 补货点50 - 可用40 - 在途5 = 5   （错误值15=50-40+5；0=在途重复抵扣）
[3] 任务 RP-000001 释放: 数量冻结=5; 冻结依据=(补货点50, 可用40, 在途5)
    容量预占 = 单位用量(1,1) x 数量5 = (体积5, 承重5), 状态=Held(1)
    库位 B1 容量账: 总容量=(1000,500), 已用=(0,0), 已预占=(5,5)
[4] 释放后下一轮: 在途 = 独立批次5 + 已释放任务冻结量5 = 10; 建议量 = 50-40-10 = 0
    ProposeTask => ... ErrNoReplenishment ...（不释放零数量/重复任务）
[5] 容量拒绝 B2: 总=(3,100) 已用=(0,0) 已预占=(0,0) -> 剩余=(3,100); 体积剩余 3 < 需求5
    Release err = ErrCapacityExceeded: ... need volume/weight=(5,5), remaining=(3,100)
    任务状态仍为 Proposed(0); Reservation 查询 err = ErrReservationMiss（无部分预占/半开任务）
[6] 取消 RP-000001: 状态=Cancelled(4); 预占状态=Released(3); B1 已预占=(0,0) 全部归还
[7] 单位用量(2,3) x 数量5 => 预占=(10,15)（只占目标库位 B1，与可售/在途无关）
[8] 完成(实际体积6,承重4): 差额 Settlement 计划=(5,5) 实际=(6,4) 差额=(体积+1, 承重-1)
    预占保留计划值(5,5) 转 Consumed(2); 库位 已用=(6,4) 已预占=(0,0)
[9] 快照恢复后: 任务 Completed 数量=5(未改写); 差额仍可查=(+1,-1); 可用=40; 在途@6000=5
[10] 快照过期 @91401: err = ErrPointExpired
[11] 共享安全库存 11 跨 B1/B2/B3 => map[B1:4 B2:4 B3:3]，分摊留痕合计 11
```

## 11. 交付文件

- `warehouse_replenish_point.go`：`WarehouseReplenishPoint` 完整实现（快照/建议/任务/容量预占/合并/快照恢复/审计查询）。
- `warehouse_replenish_point_verify_test.go`：新增的并发与恢复验证测试（不修改 `tests/` 下官方 15 用例）。
- `tests/test_warehouse_replenish_point_test.go`：官方门槛测试，原样保留。
- `REPLENISHMENT_POLICY.md`：本补货口径文档。
- `VERIFICATION_OUTPUT.txt`：完整验证命令输出归档。
