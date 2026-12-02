# batch55-go-app-messaging-04

模块路径：`gsb/batch55-go-app-messaging-04`
包名：`task`
源文件：`messaging_reminder_occurrence.go`

## 题面

值班手册的提醒故障页记着一条时间线：上午九点用户点了完成，十点的会议提醒仍然弹出；十点零五分用户点稍后，原提醒记录被新时刻覆盖，客服再也查不到它原本属于哪一次；十一点服务重启，同一条九点半的发生又被扫描器触发了一遍。请在模块 `gsb/batch55-go-app-messaging-04` 的 `messaging_reminder_occurrence.go` 中实现 `MessagingReminderOccurrence`，把提醒定义、发生实例与派生血缘分开记账。

对外接口保持一致：`NewMessagingReminderOccurrence() *MessagingReminderOccurrence`、`CreateReminder(reminderID string, plan []time.Time, now time.Time) error`、`Reschedule(reminderID string, plan []time.Time, now time.Time) error`、`GenerateOccurrences(reminderID string, until time.Time) ([]Occurrence, error)`、`Trigger(occurrenceID string, at time.Time) error`、`Acknowledge(occurrenceID string, at time.Time) error`、`Snooze(occurrenceID string, at time.Time) (string, error)`、`Complete(reminderID string, now time.Time) ([]string, error)`、`MarkMissed(reminderID string, now time.Time) ([]string, error)`、`Pause(reminderID string) error`、`OccurrenceInfo(occurrenceID string) (Occurrence, error)`、`Lineage(occurrenceID string) ([]string, error)`、`TriggerCount(occurrenceID string) (int, error)`、`Snapshot() ([]byte, error)`、`Restore(data []byte) error`。

行为要求：
1. `CreateReminder` 登记提醒与计划时刻，空编号、空计划、乱序或重复时刻返回参数错误，重复提醒编号返回已存在错误，初始状态为启用。
2. `GenerateOccurrences` 只按计划生成尚未生成的发生，重复调用返回同一批发生，不产生重复实例。
3. 每个发生独立经历待触发、已触发、已确认、已稍后、已错过与已取消，发生标识与提醒标识、计划时刻一一对应。
4. `Trigger` 只对首次触发生效，同一发生重复触发保持幂等，触发时刻保留第一次，`TriggerCount` 始终为一。
5. `Acknowledge` 只接受已触发的发生，未触发返回状态错误，确认后发生不再回到待触发。
6. `Snooze` 在原发生上派生新发生并记录父发生，原发生转为已稍后并指向派生发生，派生链可通过 `Lineage` 从根到叶完整追溯。
7. `Complete` 只取消未来仍待触发的发生，已触发、已确认、已稍后与已错过的发生全部保留，提醒状态转为已完成。
8. 停机恢复时，计划时刻已过且尚未触发的发生标记为已错过，不补发也不补触发；恢复后只按计划生成后续发生。
9. `Reschedule` 不允许把计划时刻改到当前时刻之前，已触发与已确认的发生不受改期影响。
10. `Pause` 只能从启用进入暂停，重复暂停返回状态错误；暂停提醒不得被重复完成。
11. `Snapshot` 与 `Restore` 要还原提醒状态、发生状态、触发次数与派生父子关系，恢复后同一发生不重复触发。
12. 停机窗口跨过多个发生时刻时逐条标记已错过；同一发生连续两次稍后返回状态错误，不产生两条派生链。

状态说明：提醒按启用状态、暂停、已完成或已过期推进；发生按待触发、已触发、已确认、已稍后、已错过或已取消推进；派生发生只继承计划时刻与父关系，不复制原发生的触发状态。计划时刻、发生标识与触发计数三者必须对得上，客服按任一项都能复现当时的提醒链路。完成与稍后都必须先校验发生当前状态，再一次性写回发生与血缘，避免留下半条链路。

硬约束：完成只取消未来发生；同一发生只触发一次；稍后提醒保留原发生血缘；错过的发生不补发；提醒、发生与触发计数的恢复必须一致；并发触发同一发生只允许一次状态推进。

把实现和测试一起交付；运行 `go test ./...` 后，另写一页讲清发生状态机、派生子关系与停机恢复的判定顺序。

## 运行

```bash
go test ./...
```
