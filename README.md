# 客户成功任务的触发、去重、静默与重新武装

## 题面

客户成功周会上，续约风险看板被业务指着问：同一个账户同一个规则在同一周生成了两张任务，两个客户经理各打了一遍电话；一条任务被静默到月底，静默结束后又冒出一条新任务；另一条任务已经进行中，触发条件消失时却被系统取消，客户经理做到一半的记录全断了。复盘时还发现，触发记录只有一行“已消费”，谁也说不清下一周期为什么不再触发。请在模块 `gsb/batch55-go-app-success-08` 的 `success_task_trigger.go` 修复 `SuccessTaskTrigger`。

接口保持如下：`NewSuccessTaskTrigger() *SuccessTaskTrigger`；`EvaluateTrigger(accountID, ruleID string, conditionMet bool, at time.Time) (*Evaluation, error)`；`CreateTask(accountID, ruleID, period string, at time.Time) (*SuccessTask, error)`；`Snooze(taskID string, until time.Time, at time.Time) error`；`Start(taskID string) error`；`Complete(taskID string, at time.Time) error`；`Close(taskID, reason string, at time.Time) error`；`Cancel(taskID, reason string, at time.Time) error`；`Rearm(accountID, ruleID string, at time.Time) error`；`TaskState(taskID string) (TaskState, error)`；`TaskByKey(accountID, ruleID, period string) (*SuccessTask, error)`；`TriggerRecord(accountID, ruleID string) (TriggerRecord, error)`；`SnapshotTriggers() (Snapshot, error)`；`RestoreTriggers(Snapshot) error`。

需要做到：

1. 规则、账户、周期三者构成任务唯一键；同一键最多一个任务，重复触发返回已有任务，不新建第二条。
2. 周期按触发时刻归属，跨周期不续用上一周期的任务；任务上的周期字段就是触发时刻所属的周期。
3. EvaluateTrigger 在条件满足且触发器已武装时创建或返回任务，新任务状态为待处理；触发器初始为已触发，创建任务后立即转为已消费，同一周期重复求值不再创建。
4. Snooze 只推迟任务的可触达时间，最长三十天，不消耗触发、不取消任务、不改变任务状态；静默到期后任务仍回到待处理，不需要重新创建。
5. 条件消失时记录一次不满足观察；只取消待处理任务，已经进行中的任务保持进行中；取消动作要留下原因，条件恢复后也不能把已取消任务复活。
6. 进行中任务只能 Complete 或显式 Close，Cancel 一律拒绝；待处理任务可以 Cancel。
7. Start 把待处理任务推进到进行中，Complete 把进行中任务置为已完成，Close 置为已关闭并保留关闭原因。
8. 条件再次满足前必须 Rearm；Rearm 要求先有一次条件不满足的观察记录，否则返回 ErrConditionStillMet。
9. 重新武装之后，下一周期条件满足可以再触发并生成新任务；未重新武装时下一周期不得生成任务。
10. 规则被停用时，未开始任务取消，进行中任务保留到完成，停用不是取消进行中任务的理由。
11. 账户合并时两个账户的既有任务不合并、不迁移，保留各自记录；新周期按合并后的账户生成任务。
12. 触发记录按已触发、已消费、待重新武装推进；已消费的触发记录在没有重新武装之前，任何周期都不再产生新任务；快照要同时输出任务状态与触发记录状态。

公开面还包括 `Tasks() []SuccessTask`、`PeriodFor(at time.Time) string`、`SetRuleEnabled(ruleID string, enabled bool) error` 与 `MergeAccounts(fromAccountID, toAccountID string) error`。硬约束：同一账户同一规则的求值必须串行，并发求值只能产生一个任务；任务状态迁移只允许待处理到进行中、进行中到已完成或已关闭、待处理到已取消；每规则每账户每周期最多一个任务，静默上限三十天；SnapshotTriggers 与 RestoreTriggers 要还原任务、静默截止和触发记录。交付以任务唯一键、任务状态、静默截止和触发记录状态为准，客户成功看板按这些字段复核。

## 模块与运行

- 模块路径：`gsb/batch55-go-app-success-08`
- 包名：`task`
- 实现文件：`success_task_trigger.go`
- 测试文件：`tests/test_success_task_trigger_test.go`

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
