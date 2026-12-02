# 提醒发生台账设计：状态机、派生血缘与停机恢复判定顺序

模块 `gsb/batch55-go-app-messaging-04`，实现文件 `messaging_reminder_occurrence.go`，
测试见 `tests/test_messaging_reminder_occurrence_test.go`（题面 15 条）与
`messaging_reminder_occurrence_extra_test.go`（边界与时间线回放）。

## 1. 三本账加一本计数账

故障页的三个事故同源：把“提醒定义”“某一次发生”“稍后派生的新时刻”写成了同一条记录，
于是完成会误伤未来发生、稍后会覆盖原发生、重启会重复触发。实现把记账拆开：

- **定义账 `reminders`**：`Reminder{ID, Status, Plan, CreatedAt}`。一个提醒一条，
  `Plan` 是当前计划时刻（严格递增），`Reschedule` 只改这本账。
- **实例账 `occurrences`**：`Occurrence{ID, ReminderID, ScheduledAt, Status, ParentID, SnoozedTo, TriggeredAt}`。
  每个计划时刻、每次稍后派生都是独立实例；`GenerateOccurrences` 按“提醒 + 计划时刻”
  去重，`byReminder` 保留创建顺序，`OccurrenceList` 可查全部实例。
- **血缘账 `lineage`**：`parent[child]=parent` 与 `children[parent]=[]child` 两张边表，
  与实例上的 `ParentID`/`SnoozedTo` 双向对应；`Lineage(id)` 沿父边从根走到该节点。
- **触发计数账 `triggered`**：`occurrenceID -> 次数`。首次触发写 1，之后任何重复触发
  （含重启后扫描器重放）都不再自增；`TriggerCount` 与实例状态共同保证“只触发一次”。

所有公开方法都在同一把 `sync.Mutex` 临界区内完成“校验—写回”，快照在锁内序列化，
因此并发触发/稍后同一发生时只有一次状态推进，稍后的实例与血缘边也是一次性写齐，
不会留下半条链路。

## 2. 提醒状态机（定义账）

| 状态 | 进入条件 | 允许的动作 |
| --- | --- | --- |
| `enabled` 启用 | `CreateReminder` 成功 | `Pause`、`Complete`、`Reschedule`、生成/触发/恢复扫描 |
| `paused` 暂停 | 仅 `enabled` 经 `Pause` 进入；重复 `Pause` 返回 `ErrInvalidTransition` | `Complete`（暂停后仍可一次性完成）、恢复扫描 |
| `completed` 已完成 | `Complete` 成功；重复 `Complete` 返回 `ErrReminderCompleted` | 终态 |
| `expired` 已过期 | `MarkMissed` 扫描后计划窗口已全部过去且无 `pending` 实例 | 终态 |

`Pause` 只做 `enabled -> paused` 单向迁移；`Complete` 对 `completed` 直接报错，
保证“暂停/完成都不能被重复执行”。

## 3. 发生状态机（实例账）

```
                 Trigger(首次, 计数 0->1)
   pending ───────────────────────────────► triggered
      │                                          │
      │ MarkMissed(到期未触发)                    ├─ Acknowledge ──► acknowledged（终态）
      ▼                                          │
   missed（终态，不补发）                         ├─ Snooze ──────► snoozed（原发生终态，
      │                                          │                  SnoozedTo 指向派生实例）
      │ Complete（仅 ScheduledAt > now 的        │
      │   pending 未来发生）                     ▼
      └──────────────────────────────► cancelled（终态）

   snoozed 原发生 ──派生──► 新 pending 发生（ParentID 指向原发生，
                             只继承新计划时刻与父关系，不复制触发状态/计数）
```

关键守卫（先校验当前状态，再一次性写回）：

- `Trigger`：实例不存在 → `ErrOccurrenceNotFound`；计数已为 1（`triggered/acknowledged/snoozed`
  等已触发态）→ 幂等成功，保留第一次 `TriggeredAt`，计数恒为 1；`pending` 才做
  CAS 式推进；`missed/cancelled` → `ErrOccurrenceNotPending`。
- `Acknowledge`：只接受 `triggered`。`pending/missed/cancelled`（计数为 0）→ `ErrNotTriggered`；
  `acknowledged/snoozed` → `ErrInvalidTransition`。确认后永不回退。
- `Snooze`：只接受 `triggered`。成功时同临界区内完成四件事：建派生 `pending` 实例、
  追加 `byReminder`、写血缘边、把原发生置 `snoozed` 并写 `SnoozedTo`。对已是 `snoozed`
  的同一发生再次稍后 → `ErrInvalidTransition` 且**不产生**新实例/新边（连续两次稍后
  不会出现两条派生链）。派生实例计数为 0、`TriggeredAt` 为零值。
- `Complete`：只把 `ScheduledAt.After(now)` 的 `pending` 置 `cancelled` 并返回其 ID；
  `triggered/acknowledged/snoozed/missed` 一律保留。`ScheduledAt <= now` 的待触发实例
  不属于“未来发生”，留给恢复扫描判定。
- `MarkMissed`：把 `status=pending` 且 `ScheduledAt <= now` 的实例逐条置 `missed`，
  返回列表按计划时刻升序；不触发、不补发、不重建。

## 4. 派生子关系与可追溯链路

- 计划实例没有父节点（`ParentID == ""`），ID 由单调序列分配并随快照持久化；
  每个实例都同时持有 `ReminderID` 与 `ScheduledAt`，故“计划时刻、发生标识、触发计数”
  三者可按任一项交叉复现：`OccurrenceInfo(id)` 看时刻与状态，`TriggerCount(id)` 看次数，
  `Lineage(id)` 看整条派生链。
- 每次稍后形成一条 `parent -> child` 边；同一原发生只能稍后一次，因此链是线性的
  `根计划发生 -> 第一次稍后 -> 第二次稍后 -> …`。`Lineage(leaf)` 从叶节点沿
  `parent` 上溯到根，再按根到叶顺序返回完整 ID 切片（题面测试要求的
  `[first, second, third]` 即此顺序）。
- `Snapshot` 把提醒、实例、`byReminder`、触发计数与血缘边作为一个 JSON 单元导出；
  `Restore` 校验版本与引用完整性后整体替换四本账，并用实例上的 `ParentID` 对账重建
  血缘索引。恢复后链可继续延伸、序列 ID 不碰撞、已触发发生重放 `Trigger` 仍幂等。

## 5. 停机恢复的判定顺序（重启后按此顺序执行）

1. **还原账本**：`Restore(snapshot)`（或进程持久化状态）。提醒状态、各发生状态、
   触发计数、父子边一次性回到停机前；快照损坏/引用缺失直接报错，不带着半套状态运行。
2. **扫描补账（不补触发）**：调用 `MarkMissed(reminderID, now)`，对该提醒下所有
   `pending` 且 `ScheduledAt <= now` 的实例按时间升序逐条置 `missed`。停机窗口跨过
   多个时刻时返回全部命中 ID；已经 `triggered` 的 09:30 发生不受影响，扫描器重放
   `Trigger` 时凭计数 1 幂等跳过，不会二次弹出。
3. **只生成后续计划发生**：随后按调度 horizon 调用 `GenerateOccurrences(reminderID, until)`。
   它按当前 `Plan` 只创建尚未有计划实例的槽位；已存在（含已 `missed`）的槽位原样返回，
   绝不重新生成错过的实例。改期后的新计划槽位会生成新实例，旧实例保留原时刻。
4. **正常触发与用户动作**：扫描器只对仍为 `pending` 的实例 `Trigger`；`missed/cancelled`
   被状态守卫拒绝；用户确认/稍后/完成继续走第 3 节的状态守卫，写回与血缘同事务完成。

边界口径：`Generate` 与 `MarkMissed` 的截止均为闭区间（`ScheduledAt <= until/now`）；
`Complete` 的“未来”为严格之后（`ScheduledAt.After(now)`），所以完成时刻已到期但尚未
触发的 pending 实例由第 2 步恢复扫描判为错过，而不是被完成取消。

## 6. 对故障页三条时间线的闭环

- **09:00 完成、10:00 仍弹**：`Complete` 当场把 10:00（及 09:30）等未来 pending
  实例置 `cancelled`；之后扫描 `Trigger` 这些 ID 得到 `ErrOccurrenceNotPending`，不再弹窗。
- **10:05 稍后覆盖原记录**：`Snooze` 新建带 `ParentID` 的派生实例，原 10:00 实例保留为
  `snoozed` 且 `SnoozedTo` 指向新实例；`Lineage(派生ID)` 返回
  `[原10:00, 稍后新时刻]`，客服可还原它原本属于哪一次。
- **11:00 重启重复触发 09:30**：触发计数与 `TriggeredAt` 随快照恢复；并发/重放
  `Trigger` 只推进一次；停机期间到期未触发的其余发生由 `MarkMissed` 逐条标记，
  不补发、不补触发。

## 7. 验证

```bash
go build ./...
go vet ./...
gofmt -l .          # 无输出
go test ./... -count=1
go test ./... -count=1 -race
```

当前结果：题面 15 条测试与新增 11 组边界/回放测试（含 3 个时间线子场景）全部通过，
`-race` 与 `-count=3 -shuffle=on` 下均稳定。若本机默认 `GOCACHE` 只读，可加
`GOCACHE=/tmp/go-build-uid64758` 后再运行。
