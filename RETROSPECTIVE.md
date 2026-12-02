# 复盘记录：GrowthSampleRatioGuard（`gsb/batch55-go-app-growth-06`）

## 一、事件经过

上一版增长实验占比守卫在数据质量复盘会上被确认误杀了一个正常实验：

- 日志丢失的窗口没有通过完整性对账，但旧实现把这些“缺证据”的窗口也放进了连续失衡计数，凑出“连续三个窗口同向失衡”，触发自动作废。
- 作废后结论锁死为不可用、入组立即关闭；恢复入组的请求被不可逆状态拒绝，业务只能新建实验重跑。
- 旧报表里的分母仍在被人工修正，判定当时依赖的计数与最终报表口径不一致，事后无法逐窗解释“为什么是这三次”。

评审组的要求转化为本次交付的硬约束：

1. 判定链条每一步都必须可解释、可重查，证据随窗口留存。
2. 缺证据的窗口只能标记“不可判定”，绝不能计入连续序列。
3. 只有“完整 + 样本足够 + 偏差超阈值 + 连续三个同向”同时成立，才允许判无效。
4. 作废不可逆，但已入组数据与作废原因/操作者信息必须保留。
5. 并发结算与入组结果一致，结论视图不得半更新；`go test ./...` 必须通过。

## 二、根因与修复思路

| 根因 | 后果 | 本次修复 |
| --- | --- | --- |
| 把“日志丢失/对账失败”当成可参与计数的窗口 | 丢日志窗口被累成三连，误杀正常实验 | 对账失败 → `WindowIncomplete`（不可判定），连续计数清零，永不进入占比判定 |
| 对账结果没有唯一事实源，结算与排障可能各算一遍 | 报表修正后无法复核当时结论 | `CheckWindow` 结算时一次性生成 `CompletenessReport` 并入库，`VerifyCompleteness` 只返回同一份存储结果的副本 |
| 入组多入口重复上报可抬高计数 | 去重晚于对账，分母被污染 | `RecordAssignment` 以 assignment 唯一键去重，先落台账后计数；同键换变体直接冲突且不计数 |
| 状态迁移与视图组装非原子 | 并发下可能读到半更新结论 | 单把互斥锁覆盖全部状态；所有视图返回值拷贝，map/slice 深拷贝 |
| 作废与证据/数据保留脱节 | 作废后无法解释触发窗口与原因 | 自动/人工作废都生成 `Verdict`（原因、触发窗口、结论态），assignment 台账只增不删 |

核心原则：**缺证据不等于正常，也不等于失衡；它只能是“不可判定”，并且会打断连续性。**

## 三、判定链条与实现位置

实现全部在 `growth_sample_ratio_guard.go`，测试见 `tests/test_growth_sample_ratio_guard_test.go`（既有 15 项）与 `tests/zz_local_spec_test.go`（本次补充 11 项规格测试）。

1. **预注册（规则 1）** — `RegisterExperiment`（`growth_sample_ratio_guard.go:219`）
   - 变体占比以基点表示，求和必须恰好 `10000`，否则 `ErrInvalidRatio`；负占比、空/重名变体同样拒绝。
   - `DeviationThresholdBasisPoints`、`CompletenessToleranceBasisPoints` 必须为正且不超过 `10000`，分别返回 `ErrInvalidThreshold` / `ErrInvalidTolerance`。
   - 实验编号重复返回 `ErrExperimentExists`；注册成功即入组开放（`EnrollmentOpen` 为 true）。配置切片做拷贝，避免调用方事后篡改预注册计划。

2. **按号结算（规则 2）** — `CheckWindow`（`growth_sample_ratio_guard.go:314`）
   - 每个实验维护 `nextWindow`（从 1 开始）。窗口已存在 → `ErrWindowAlreadyChecked`；编号不等于下一个结算号 → `ErrWindowOutOfOrder`（重复判定优先于跳号判定，保证“重结窗口 1”返回已结算）。
   - 未结算窗口 `FlagImbalance` / `VerifyCompleteness` 返回 `ErrWindowNotChecked`。
   - 已结算窗口的查询只读存储证据，不重算（`FlagImbalance` 见 `growth_sample_ratio_guard.go:377`，`VerifyCompleteness` 见 `growth_sample_ratio_guard.go:541`）。

3. **完整性对账（规则 4、12）** — `reconcileWindow`（`growth_sample_ratio_guard.go:636`）
   - 比较总量（`ExpectedTotal` vs `RecordedTotal`）与并集内每个变体（注册顺序优先，额外键排序兜底）。
   - 相对偏差按基点换算：`|recorded-expected|*10000/expected`；严格大于预登记容差才判 `Complete=false`（边界相等视为通过）。
   - 每个差值非零的行生成一个 `Gap`：`Variant`（总量行为空串）、`Expected`、`Recorded`、`Difference`（带符号）、`Source`（`total` 或 `variant`，常量 `GapSourceTotal`/`GapSourceVariant`），清单能直接区分“总量差”与“某变体差”。
   - 对账不通过的窗口状态为 `incomplete`，连续计数清零；原始 expected/recorded 计数随 `windowRecord` 保留。

4. **最小样本闸门（规则 3）** — `CheckWindow` 的样本分支（`growth_sample_ratio_guard.go:345`）
   - 窗口 `RecordedTotal < MinWindowSample`（常量固定为 `1000`，按窗口总量判定）→ `WindowInsufficient`，`Streak=0`、`Imbalanced=false`、方向留空。
   - 样本不足既不判正常也不触发作废；对账完全相等时 `Complete` 仍为 true（`Complete` 只表达对账结果，样本是独立闸门），原始计数保留供排障。

5. **占比与方向（规则 5）** — `evaluateRatio`（`growth_sample_ratio_guard.go:729`）
   - 仅对“对账完整且样本足量”的窗口计算：实际占比 `recorded[v]*10000/recordedTotal`，与预注册 `ShareBasisPoints` 比较。
   - 偏差严格大于阈值才标记疑似失衡（阈值边界相等 → `normal`，与 `TestDeviationAtThresholdIsNormal` 一致）。
   - 方向按实际高低记录为 `over:<variant>` / `under:<variant>`；取超过阈值的最大绝对偏差变体，平局按注册顺序，保证方向序列确定。两变体 50/50 时 `{1200,800}` → `over:A`（与既有测试锁定一致），反向 `{800,1200}` → `under:A`。
   - 疑似失衡只写窗口证据与连续计数，不改实验状态、不停入组。

6. **连续同向状态机（规则 6、7）** — `advanceStreakLocked`（`growth_sample_ratio_guard.go:600`）
   - 同一方向连续出现则 `Streak+1`；方向变化从 1 重新起算；`normal`/`insufficient`/`incomplete` 任一出现即清零。
   - 窗口严格按 1,2,3… 结算，因此方向序列就是按窗口编号连续比较，不存在跳号空洞，也不会跳过不可判定窗口累加。
   - 每个 `WindowCheck.Streak` 是“截至本窗口的同向失衡 run 长度”；`ImbalanceFlag.Confirmed = 已存储的 Imbalanced && Streak >= 3`。

7. **确认无效（规则 6、8）** — `ConfirmInvalid`（`growth_sample_ratio_guard.go:401`）
   - 仅当当前未断链 `streak >= 3`（即末尾三个连续窗口都已结算、对账完整、样本足量且同向疑似）才成功；否则 `ErrInsufficientWindows`。
   - 返回 `Verdict{Status: "voided", Reason: "ratio_imbalance", Window: 三连达成的触发窗口, Conclusion: "unavailable"}`，并原子执行 `applyVoidLocked`（`growth_sample_ratio_guard.go:582`）：置作废、关闭入组、保留原因/操作者（自动为 `system`）/触发窗口/裁决指针。

8. **作废不可逆与结论留存（规则 8、9）**
   - 作废后 `EnrollmentOpen` 恒为 false；`ResumeEnrollment` 返回 `ErrExperimentVoided`（`growth_sample_ratio_guard.go:524`）；`Pause`、`RecordAssignment`、`CheckWindow`、重复 `ConfirmInvalid`/`VoidConclusion` 均以 `ErrExperimentVoided` 拒绝。
   - `Conclusion`（`growth_sample_ratio_guard.go:559`）对作废实验返回 `ConclusionUnavailable` 与作废原因；`Verdict.Window` 保留触发窗口，`FlagImbalance(triggerWindow)` 仍可回放当时的方向与 streak。
   - 人工作废 `VoidConclusion`（`growth_sample_ratio_guard.go:476`）：空白原因（含纯空格）→ `ErrReasonRequired`；原因原文保留，操作者审计标记为 `reviewer`。自动/人工都不删除任何 assignment，`AssignmentCount` 与 `ConclusionView.Enrolled` 仍返回完整台账。
   - 作废后只能注册新实验（新状态独立，既有 `TestVoidIsIrreversibleAndNewExperimentIsIndependent` 覆盖）。

9. **正常结束（规则 10）** — `EndExperiment`（`growth_sample_ratio_guard.go:282`）
   - 统计可判定窗口（状态为 `normal`/`suspected`，即通过两道证据闸门）数量；少于 3 个 → `ConclusionInsufficient`（原因码 `fewer_than_three_complete_windows`），不做无效裁决、不标记不可用；达到 3 个 → `ConclusionAvailable`。
   - 重复结束幂等返回同一视图；已作废实验结束时返回作废视图，不覆盖作废结论。

10. **入组去重（规则 11）** — `RecordAssignment`（`growth_sample_ratio_guard.go:434`）/ `AssignmentCount`（`growth_sample_ratio_guard.go:463`）
    - 以 `assignmentID` 为实验内唯一键：同键同变体重复上报幂等成功；同键换变体 → `ErrAssignmentConflict`，原绑定与计数不变；不同键并发上报各自计数。
    - 去重发生在计数之前，重复上报不可能抬高 `AssignmentCount`，也不会进入任何对账分母。
    - 暂停期间写入返回新增哨兵 `ErrEnrollmentClosed`；作废后写入返回 `ErrExperimentVoided`。

11. **并发一致性（硬约束）**
    - `GrowthSampleRatioGuard` 内嵌 `sync.Mutex`，所有公开方法在持锁期间完成“校验→状态迁移→构造视图”，临界区无外部回调。
    - `ConclusionView.Enrolled`、`CompletenessReport.Gaps`、窗口输入 maps 均做拷贝；返回值不别名内部状态。零值 `&GrowthSampleRatioGuard{}` 也可直接使用（map 懒初始化）。

## 四、验证记录

在模块根目录执行（本沙箱默认 `GOCACHE` 指向只读 home，故显式指定可写缓存）：

```bash
export GOCACHE=/tmp/gocache-uid64719 GOPATH=/tmp/gopath-uid64719
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
go test ./... -count=5 -race
```

结果：

- `go build ./...`、`go vet ./...` 通过；`gofmt -l .` 无输出。
- 既有 15 个测试全部通过（含三连失衡作废、反向重置、阈值边界、样本不足、跳号/重复结算、作废不可逆、100 并发去重等）。
- 新增 11 个规格测试全部通过，覆盖：缺口来源/字段与回放一致性、丢日志窗口断链且不可跳过、`under:A` 反向链与触发窗口、样本不足清零且保留计数、assignment 去重/冲突/64 并发同键、暂停/恢复/作废全生命周期与台账保留、End 三种结局、未结算查询、32 并发同窗口结算恰好一次成功、容差边界、20+20 读写并发 race；合计 26 个测试。
- `go test ./... -count=5 -race` 连续 5 轮无数据竞争、无 flaky。

## 五、给评审组的后续建议

- 报表分母应直接消费 `VerifyCompleteness` 的结构化 `Gaps`（含 `source=total|variant`），不再人工改分母后与裁决口径脱节。
- 监控 `incomplete`/`insufficient` 窗口占比；这类窗口只应触发数据管道告警，不应进入实验效力判定。
- 作废裁决建议额外落审计日志（操作者、时间、触发窗口、当时三份窗口报告快照）；当前进程内已保留原因、操作者类别与触发窗口，接口固定未引入新字段。
- 后续可把本文件的 12 条行为清单固化为回归测试矩阵，任何对连续序列/对账规则的改动都必须先跑 `go test ./... -race`。
