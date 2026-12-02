# 退稿与重开说明

本文说明 `ContentAssignmentPipeline` 中“验收不通过 → 关闭当前轮 → 开启下一轮 → 旧稿留存”的完整因果链，以及轮次用尽、取消、快照恢复与并发下的边界行为。对应实现见 `content_assignment_pipeline.go`。

## 1. 生命周期与轮次推进

约稿状态（`Assignment.Status`）与轮次账（`roundLedger.State`）是两层：约稿状态管“能不能操作”，轮次账管“每一轮走到哪一步”。

```text
Assign                Accept                 SubmitDraft                 Review(accept=true)
  │  assigned ────────► accepted ───────────► submitted ──────────────────► approved（终态，Closed=true）
  │                     ▲  ▲                    │
  │                     │  │ 下一轮 Submit       │ Review(accept=false)
  │                     │  └──────────────────────┤
  │                     │                       ▼
  │                     │                 当前轮 rejected（旧稿保留）
  │                     │                       │
  │                     │          round < 3：Round+1，新建 open 轮，状态回到 accepted
  │                     │          round = 3：Status=closed（终态），不再开新轮
  │                     │
  └─ Cancel（接受前，费用 0）──────────────► closed（终态，缓存同一结算）
                        └─ Cancel（接受后，费用 50000 分）──────────────► closed（终态，缓存同一结算）
```

- `Assign`：新建约稿为 `assigned`、`Round=1`、`Priority=normal`，并初始化第 1 轮 `open` 轮次账；重复 ID 返回 `ErrAssignmentExists`，不覆盖。
- `Accept`：仅 `assigned` 可接受，成功后 `accepted` 并置内部 `Accepted=true`（终止费依据）；未知 ID、重复接受、已取消/已关闭/已验收均返回 `ErrInvalidState`。
- `SubmitDraft`：只在当前轮尚无稿件且约稿处于可投稿流程时受理；成功后约稿 `submitted`、轮次账 `submitted`。
- `Review`：必须当前轮已有稿件，否则 `ErrNoDraft`。

## 2. 退稿一次调用内部发生什么

`Review(id, false, note)` 在同一把互斥锁的临界区内顺序完成：

1. 取约稿记录；不存在返回 `ErrAssignmentNotFound`；`closed` 返回 `ErrClosed`；`approved` 返回 `ErrInvalidState`。
2. 取当前轮次账；没有绑定稿件返回 `ErrNoDraft`。
3. 把当前轮行从 `submitted` 置为 `rejected`，记录 `ReviewNote`（退稿理由）。
4. **稿件账中的本轮 `Draft` 原样保留**：ID、正文、提交时刻、迟交标记都不改，也不删除。
5. 若当前轮 `< MaxRounds(3)`：`Assignment.Round` 加一，新增下一轮 `roundLedger{Round: n+1, State: "open"}`，约稿状态回到 `accepted`；返回 `ReviewResult{Approved:false, Round: n+1, Closed:false}`。
6. 若当前轮 `= 3`：约稿置 `closed`、`Closed=true`，不创建第 4 轮；返回 `ReviewResult{Approved:false, Round:3, Closed:true}`。

关键语义：**退稿关闭的是“当前轮”，不是约稿**（前两轮之内）。“重开”不是重置台账，而是追加一行新轮次账并把当前轮号前移；旧轮次与其稿件通过 `Rounds` 永远可查。

## 3. 旧稿去哪里、怎么查

- 每份投稿以确定性 ID `<assignmentID>#round-<round>` 存入稿件账 `Drafts map[string]Draft`；轮次账只保存 `DraftID` 绑定，正文不落在轮次行里——这就是“轮次账和稿件账分开记”。
- `Rounds(id)` 在锁内按 `round = 1..MaxRounds` 遍历轮次账，收集所有已绑定稿件的 `Draft` 值副本，按轮次升序返回；没有稿件时返回空切片（`len==0`）。
- 退稿、重开、取消都不清理稿件账。即使约稿在“已交稿后取消”，`Rounds` 仍返回已提交的各轮稿件（取消只改约稿终态并写结算）。
- 验收通过生成的可发布草稿使用独立 ID `<assignmentID>#publish-round-<n>`，也存于稿件账但不被轮次账绑定为“投稿”，因此不会混入 `Rounds`；它由 `PublishableDraft` 单独取回。

## 4. 三轮硬上限与后续请求

`MaxRounds = 3` 是硬上限：

- 第 1、2 轮退稿后可继续投稿；第 3 轮退稿后约稿 `closed`。
- 关闭后 `SubmitDraft` 一律返回 `ErrClosed`（题面行为 7 与随仓 `TestThreeRejectsCloseAssignment` 钉死）。
- 关闭后 `Review` 返回 `ErrClosed`；`Cancel` 因约稿已终态返回 `ErrInvalidState`（“已关闭的约稿不能取消”）。
- 轮次用尽路径不会再创建新轮；`SubmitDraft` 内部另有 `round > MaxRounds → ErrRoundsExhausted` 兜底。

## 5. 取消与结算

| 取消时机 | 终止费 `TerminationFeeCents` | `Settlement.Status` | `RoundsUsed` | 重复取消 |
| --- | --- | --- | --- | --- |
| 派发后、接受前（`assigned`） | `0` | `closed` | 已提交稿件的轮次数（通常 0） | 返回首次同一结算 |
| 接受后（`accepted` / 已交稿 `submitted` / 退稿待下一轮） | `50000`（`TerminationFeeCents`，即 500 元） | `closed` | 轮次账中已绑定稿件的轮行数 | 返回首次同一结算 |
| 验收通过 `approved` | — | 不产生结算 | — | `Cancel` 返回 `ErrInvalidState` |
| 三轮退稿耗尽 `closed` | — | 不产生结算 | — | `Cancel` 返回 `ErrInvalidState` |
| 未知约稿 | — | — | — | 返回 `ErrAssignmentNotFound` |

`RoundsUsed` 按“已经提交稿件的轮次数”计算，与当前轮号无关：例如第 1 轮交稿并退稿、第 2 轮也已交稿后取消，`RoundsUsed=2`；仅第 1 轮交稿后退稿再取消（随仓 `TestSettlementReportsRoundsAndFee`），`RoundsUsed=1` 且费用 50000。取消成功后结算缓存于记录中并写入快照，重复 `Cancel` 返回值完全相等；恢复快照后重复取消同样返回原结算。

## 6. 快照与恢复后的退稿历史

`ExportSnapshot` 持锁序列化全部约稿记录，包含：约稿状态（`Assignment`）、轮次账（每轮状态/绑定/验收意见）、稿件账（每轮 `Draft` 与可发布草稿）、迟交例外标记与理由、结算（含终止费）。`RestoreSnapshot` 校验 JSON 后**整体替换**当前管线内容。

恢复后：

- 已退稿轮次的稿件仍可经 `Rounds` 查到，顺序、正文、时刻、迟交标记不变；
- 已验收约稿的 `PublishableDraft` 仍可取回；
- 迟交例外登记状态保留（重复登记仍返回 `ErrLateExceptionUsed`）；
- 三轮退稿关闭的约稿恢复后仍拒绝提交（`ErrClosed`）；
- 损坏的快照字节返回错误，不改变当前管线。

## 7. 并发与原子性

- 管线内单一 `sync.Mutex` 覆盖所有读写方法：`Assign/Accept/SubmitDraft/RegisterLateException/Review/Cancel/Rounds/Priority/PublishableDraft/ExportSnapshot/RestoreSnapshot` 均在锁内完成“检查 + 推进/取副本/序列化”。
- 同一约稿的并发 `Review` 被串行化：只有一个调用完成当前轮的验收/退稿推进，其余调用在新状态上得到 `ErrNoDraft` / `ErrInvalidState` / `ErrClosed`，不会出现两个结果或半更新轮次。扩展验证以 32 个并发验收 × 20 轮重复执行，断言恰好 1 次成功且终态一致，并通过 `go test -race`。
- 同一轮并发 `SubmitDraft` 同样串行且幂等：32 个并发重试全部返回首份稿件，`Rounds` 始终只有 1 条。
- 查询方法返回值副本/新切片，快照在锁内 `json.Marshal`，调用方不会看到半更新的轮次账。

## 8. 错误哨兵对照

| 场景 | 哨兵 |
| --- | --- |
| 重复派发同一 `assignmentID` | `ErrAssignmentExists` |
| 操作未知约稿（`Accept` 除外，按题面归为状态冲突） | `ErrAssignmentNotFound` |
| `Accept` 非 `assigned`（含未知 ID、重复接受、已取消/关闭/验收） | `ErrInvalidState` |
| 非 `accepted` 流程提交、验收后提交、验收/关闭态取消 | `ErrInvalidState` |
| 未提交稿件即 `Review` | `ErrNoDraft` |
| 迟交例外重复登记 | `ErrLateExceptionUsed` |
| 轮次硬上限兜底 | `ErrRoundsExhausted` |
| 三轮退稿关闭后提交/验收 | `ErrClosed` |
| 未验收即查可发布草稿 | `ErrNotApproved` |
