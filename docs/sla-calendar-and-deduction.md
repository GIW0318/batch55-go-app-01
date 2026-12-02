# 工作日历与暂停扣减口径（SupportSlaTimer）

适用模块：`gsb/batch55-go-app-support-01`，包名 `task`，核心实现 `support_sla_timer.go`。
本文档与实现、验收测试（`tests/test_support_sla_timer_test.go`）及重启对账记录
（`docs/reconciliation_before.json`、`docs/reconciliation_after.json`）保持同一口径。

## 1. 四件事各自落在计时器上

| 口径主题 | 实现位置 | 关键保证 |
| --- | --- | --- |
| 工作时段为底 | `businessOverlap` / `advanceBusiness`，由 `Elapsed`、`Deadline`、`reconcileLocked` 调用 | 只累计 `SlaPolicy.Windows` 内的时间；午休、夜间、周末一律不计时 |
| 暂停扣减 | `Pause` / `Resume` / `PauseInterval`，游标在暂停起止间跳变 | 绝对时刻记录、区间互不重叠、每段只扣一次；`PauseHistory()` 含未关闭区间 |
| 额度上限 | `MaxPausePerInterval`、`PauseQuota`、`MaxPauseIntervals` 与 `reconcileLocked` | 单次计入封顶；累计额度固定只增不减；途中用尽自动闭合当前区间并恢复计时；条数超限拒绝新暂停 |
| 到点升级 | `TriggerEscalation` + 单一 `sync.Mutex` | 到点（`Elapsed >= Target`）才允许；记录写入与 `SlaBreached` 迁移在同一临界区；全局只一条 |

所有公开方法共用一把 `sync.Mutex`，`Pause`、`Resume`、`TriggerEscalation`、`Snapshot`、
`Restore` 全部串行；`PauseHistory`、`Escalations` 等读取方法返回副本。

## 2. 统一时间线与时区

- 策略窗口只有“星期 + 当天分钟数”（`WorkWindow.Weekday/StartMinute/EndMinute`），不带时区；
  计时器把所有端点先 `time.Time.UTC()` 归一化到同一条 UTC 时间线，再做星期、分钟与区间比较。
- 绝对时刻的先后与相等用 `time.Time.Before/After/Equal`（按瞬时比较，与时区无关）；
  窗口切分用 UTC 日历日。传入 `+08:00` 的 09:00 与 UTC 的 01:00 是同一瞬时，结果一致
  （见根包测试 `TestEndpointsInDifferentZonesAreSameTimeline`）。
- 区间端点均为绝对时刻；`Pause(at)` 不允许早于 `Start(at)`，`Resume(at)` 不允许早于暂停起点。

## 3. 工作日历口径

每个窗口是某星期几的 `[StartMinute, EndMinute)` 半开区间（分钟从 00:00 起算）。
`businessOverlap(a, b)` 按 UTC 日历日逐日、逐窗口求交并求和：

```
businessOverlap(a, b) = Σ_days Σ_windows | [a,b] ∩ [day(w.Start), day(w.End)] |
```

- 窗口外时间（午休 12:00–13:00、夜间 17:00–次日 09:00、周六周日）贡献为 0。
- 同一天可配置多个窗口（对账场景用 `09:00–12:00` 与 `13:00–17:00` 两个窗口表达午休）。
- `advanceBusiness(from, amount)` 是逆运算：从 `from` 起沿窗口时间轴推进 `amount` 个
  **工作分钟**，返回到达的绝对时刻，自动跨过窗口间隙与周末。`Deadline` 与额度用尽时刻
  都用它反推。

验收用例中的两个基准算例（策略为周一至周五 09:00–17:00 单窗口，Target=8h）：

- 周五 2026-11-27 16:00 启动，到周一 2026-11-30 10:00：周五 16:00–17:00 计 60 分钟，
  周六日 0，周一 09:00–10:00 计 60 分钟 → `Elapsed = 2h`（`TestElapsedSkipsTimeOutsideBusinessHours`）。
- 周五 13:00 启动、Target 8h：周五 13:00–17:00 消耗 4h，周一 09:00–13:00 消耗 4h →
  `Deadline = 2026-11-30 13:00 UTC`（`TestDeadlineSkipsNonBusinessDays`）。

## 4. 计时模型：一个游标，不重复扣减

计时器内部维护：

- `consumed`：截至游标 `cursor` 已累计的工作时长；
- `cursor`：会计水标记，所有 `[Start, cursor]` 内的运行时间已结算。

结算规则（`reconcileLocked(now)`，每次 `Elapsed/Pause/Resume/Trigger/TransferTo` 都会调用）：

1. 若当前没有打开的暂停（`activeIdx < 0`，状态为 running/resumed/breached 等）：
   `consumed += businessOverlap(cursor, now)`，然后 `cursor = now`。
2. 若有打开的暂停且额度未触发自动闭合：**不累计**，游标停在暂停起点。
3. `Pause(at)` 先把运行时间结算到 `at`（游标落到暂停起点），再追加一条 `StartedAt=at`
   的历史区间并置 `SlaPaused`。
4. `Resume(at)` 闭合区间，把游标直接跳到 `at`。于是整个暂停跨度（含其中的窗口外时间）
   天然落在 `[旧游标, 新游标]` 之外，`Elapsed` 不含暂停区间，且每段只跳过一次——
   这正是对“重复扣减”缺陷的根因修复。

基础算例（`TestPauseIntervalIsDeductedFromElapsed`）：周一 09:00 启动；10:00–11:00 暂停
1 小时；12:00 观测。工作时间共 09:00–12:00 = 3h，暂停落在窗口内 1h 被游标跳过 →
`Elapsed(12:00) = 2h`，`PauseQuotaUsed() = 1h`。

## 5. 暂停扣减台账与额度

每条 `PauseInterval` 保存绝对起止与 `Counted`（计入额度的时长）。扣减金额按下列顺序确定：

```
covered = businessOverlap(StartedAt, EndedAt)          # 暂停落在工作窗口内的时长
Counted = min(covered, MaxPausePerInterval)            # 单次封顶
Counted = min(Counted, PauseQuota - quotaUsed)         # 累计固定额度封顶
quotaUsed += Counted                                   # 仅在区间闭合时增加，单调不减
```

- **单次封顶**：暂停实际持续可以远超 `MaxPausePerInterval`；超出部分仍处于暂停状态、
  仍不消耗 `Elapsed`（游标照常跳过整段），但 `Counted` 只记封顶值、不占额度。
  验收 `TestPausePerIntervalCap`：暂停 10:00–11:00（窗口内 60m），
  `MaxPausePerInterval=15m` → `Counted=15m`，而 `Elapsed(12:00)=2h`（3h−60m 暂停覆盖）。
- **累计额度固定**：`PauseQuota` 是整张工单的固定额度；`quotaUsed` 只随区间闭合增加，
  `Snapshot/Restore` 原样携带，`TransferTo` 不改写，因此重启、转派都不会回涨。
- **途中用尽自动恢复**（行为 4，`TestPauseQuotaExhaustionResumesTimer`）：
  打开的暂停在结算时若 `剩余额度 > 0` 且 `单次封顶 >= 剩余额度`（额度约束先于单次封顶生效），
  并且暂停自起点起已覆盖至少 `剩余额度` 的工作时间，则用 `advanceBusiness(pauseStart, 剩余额度)`
  求出额度用尽时刻 `e`：当前区间以 `e` 为 `EndedAt`、`Counted=剩余额度` 立即入历史，
  `quotaUsed` 恰好达到 `PauseQuota`，状态置回 `SlaRunning`，游标跳到 `e`，随后正常累计
  `[e, now]`。算例：额度 30m，第二段暂停 09:20 开始，剩余 10m → 区间在 **09:30** 自动闭合
  （`Counted=10m`）；`Elapsed(10:00)=30m`（09:30–10:00 的 30m 恢复计时），状态 `running`，
  历史两条、第二条 `EndedAt=09:30`。
- **条数上限**：`len(PauseHistory()) >= MaxPauseIntervals` 时新 `Pause` 返回
  `ErrPauseLimitReached`，被拒区间不入历史（`TestPauseIntervalLimitReached`）。
- **重叠拒绝**：存在未闭合暂停时再 `Pause` 一律 `ErrPauseOverlap`；与已闭合区间比较时
  新暂停起点早于任一旧区间终点也拒绝；首尾相接（`at == 旧 EndedAt`）允许
  （`TestOverlappingPauseIsRejected`、额度用尽算例中 09:20 首尾相接）。
- **强制恢复**：`Resume(at, true)` 只把 `Forced=true` 写入同一条历史区间，不删除、不覆盖
  任何已有区间（`TestForcedResumeKeepsPauseHistory`）。
- 额度已用尽后再开新暂停返回 `ErrPauseQuotaExhausted`（根包测试
  `TestPauseQuotaGateAfterExhaustion`）。

## 6. Deadline 反推口径

`Deadline()` 不使用墙钟外推，而是从当前会计游标反推剩余目标工作时长：

```
remaining = Target - consumed
Deadline  = advanceBusiness(cursor, remaining)
```

由于暂停区间在闭合（或额度截断自动闭合）时已经把游标推过暂停跨度，已记录的每一段暂停
都按其落在工作窗口内的时长把截止时刻等量顺延一次，跨窗口、跨周末由 `advanceBusiness`
按日历顺延，不存在重复扣减。

- `TestDeadlineExtendsByCountedPause`：周一 09:00 启动，09:00–10:00 暂停并恢复
  （`Counted=1h`），`consumed=0`、`cursor=周一10:00`、剩余 8h → 周一 10:00–17:00 推进 7h，
  再到周二 09:00–10:00 推进 1h → `Deadline = 2026-12-01 10:00 UTC`。
- `TestDeadlineSkipsNonBusinessDays`：见第 3 节，跨周末落到周一 13:00。

## 7. 到点升级与并发

- 到点判定用同一套会计结果：`reconcileLocked(now)` 后 `consumed >= Target` 才允许升级；
  提前调用返回 `ErrEscalationNotDue` 且状态保持 `running`（`TestEscalationBeforeDueIsRejected`）。
- `TriggerEscalation` 在互斥临界区内完成：结算 → 已升级则返回
  `ErrEscalationAlreadyTriggered` → 到点校验 → 追加唯一 `EscalationRecord` →
  状态迁移为 `SlaBreached`。记录写入与状态迁移不可分割。
- 八路并发在同一到点时刻调用（`TestConcurrentEscalationProducesOneRecord`，并以
  `-count=20 -race` 反复验证）：恰好 1 个调用成功返回记录，其余 7 个得到
  `ErrEscalationAlreadyTriggered`，`Escalations()` 长度恒为 1。
- 重复调用（无论时间先后）都返回 `ErrEscalationAlreadyTriggered`，记录不新增
  （`TestEscalationTriggersOnlyOnce`）。

## 8. 转派、快照与重启

- `TransferTo(team, at)` 只更新归属团队（`AssignedTeam()`）；调用时先把会计结算到 `at`，
  但 `ticketID`、策略、`consumed`、`cursor`、`history`、`quotaUsed`、`escalations`
  与当前暂停状态全部不变，历史不重置（根包 `TestTransferPreservesTimingAndHistory`）。
- `Snapshot()` 输出带版本号的 JSON，包含：策略（含 Windows）、`ticketID`、团队、
  `started/startAt`、`state`、`consumed`、`cursor`、`quotaUsed`、完整 `history`
  （含未闭合区间与 `activeIdx`）、升级记录。
- `Restore` 整体替换接收计时器状态；重启后 `State()` 仍为 `paused`，可继续 `Resume`
  并得到与未中断一致的 `Elapsed`（`TestSnapshotRestoreKeepsPauseAndElapsed`）。
- 对账场景的快照字节数 1406，SHA-256 两次独立运行为
  `bb0565fb86eca8e5f230c336813231b5344902e809cc11551699358450b2ddb2`（确定性）。

## 9. 重启前后两份对账记录：每次扣减落在哪个窗口

复现场景（`reconcile` 包，`go run ./cmd/reconcile -outdir docs` 重新生成）：

- 策略：周一至周五 `09:00–12:00`、`13:00–17:00`（午休 1 小时不计）；`Target=14h`；
  `MaxPausePerInterval=2h`；`PauseQuota=3h(180m)`；`MaxPauseIntervals=6`。
- 工单 `T-RECON-01`，2026-11-30（周一）09:00 启动；后转派 `team-tier2-incident`。
- 到点时刻 `2026-12-02（周三）12:00 UTC`，八路并发触发升级，1 成功 / 7 已触发。

三次暂停的逐窗口扣减台账（与 `docs/reconciliation_before.json` 一致）：

| # | 暂停绝对区间 (UTC) | 业务覆盖 | 落在的工作窗口 | 窗口内扣减 | Counted 入额度 | 说明 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 11-30 10:00 → 11:30 | 90m | 周一 `09:00–12:00`，重叠 10:00–11:30 | 90m | 90m | 完全在上午窗口；累计额度 90/180 |
| 2 | 11-30 12:00 → 14:00 | 60m | 周一 `13:00–17:00`，重叠 13:00–14:00 | 60m | 60m | 12:00–13:00 午休 60m 窗口外，不计；累计 150/180 |
| 3 | 11-30 16:30 → **11-30 17:00**（自动闭合） | 30m | 周一 `13:00–17:00`，重叠 16:30–17:00 | 30m | 30m | 剩余额度仅 30m，在周一 17:00 额度用尽，区间以该时刻截断并自动恢复计时；原请求跨到周二 09:30 的部分转为运行时间（周二 09:00–09:30 计 30m） |

额度合计 `90+60+30 = 180m = PauseQuota`，`PauseQuotaRemaining=0`；升级记录恰好 1 条，
触发于 `2026-12-02T12:00:00Z`，最终状态 `breached`，`Elapsed=840m=Target`。

**重启对账结论**（`docs/reconciliation_after.json`，由全新计时器 `Restore` 同一快照后读出）：

- `pause_quota_used_minutes = 180`，与重启前完全相等，额度没有回涨；
- `pause_interval_count = 3`，三条区间的起止、`Counted`、原因、`Forced` 逐条相等；
- `escalation_count = 1`，记录 `T-RECON-01 @ 2026-12-02T12:00:00Z` 原样保留，没有第二条；
- 团队 `team-tier2-incident`、状态 `breached`、`elapsed=840m`、`deadline=2026-12-02T12:00Z`
  全部一致；记录中 `restart_matches_before=true`，机器可读比对明细为空
  （完整字段见 `docs/reconciliation_report.json` 的 `match_details`）。

自动化等价证明：`reconcile/reconcile_test.go::TestReconciliationSurvivesRestart`
在 `go test ./...` 中重复执行同一对账并断言上述全部不变量。

## 10. 三个必演场景与验证命令

```bash
# 全部验收 + 新增对账/时区/转派测试
GOCACHE=/tmp/gocache-<uid> go test ./... -count=1

# 并发安全：竞赛检测 + 重复 20 轮
GOCACHE=/tmp/gocache-<uid> go test ./... -count=1 -race

# 重新生成重启前后对账记录
GOCACHE=/tmp/gocache-<uid> go run ./cmd/reconcile -outdir docs
```

- 暂停一小时再恢复，已消耗不含暂停：`TestPauseIntervalIsDeductedFromElapsed`（Elapsed=2h）。
- 累计额度用尽自动恢复：`TestPauseQuotaExhaustionResumesTimer`（第二条 09:30 自动闭合，Elapsed(10:00)=30m，State=running）。
- 八路并发同时到点只留一条升级：`TestConcurrentEscalationProducesOneRecord`（1 成功、7 已触发、记录数 1）。
