# batch55-go-app-project-06

## 题面

月中对账会上，财务与项目经理各拿一份工时表：一份写估算，一份写已耗，两边对同一项任务给出的剩余量相差整整一倍，谁也说不出哪个数字可信。翻查记录才发现，估算被改过三次，已耗却只增不减，关闭时又没有核对剩余量，几个口径叠在一起，账面自然对不上。问题落在模块 `gsb/batch55-go-app-project-06` 的文件 `project_effort_baseline.go`，包名 `task`，核心类型 `ProjectEffortBaseline`。它维护任务的工作量基线与消耗账，关键方法如下：
NewProjectEffortBaseline(cfg EffortConfig) *ProjectEffortBaseline
CreateTask(taskID, title string) (EffortTask, error)
SubmitBaseline(taskID string, hours int) (BaselineRevision, error)
ApproveBaseline(taskID, revisionID string) (BaselineRevision, error)
RecordConsumption(taskID, entryKey, memberID string, hours int) (ConsumptionEntry, error)
ReverseConsumption(taskID, entryKey string, hours int) (ConsumptionEntry, error)
Rebase(taskID string, hours int) (BaselineRevision, error)
CloseTask(taskID, mode, reason string) (EffortTask, error)
ReopenTask(taskID string) (EffortTask, error)
Remaining(taskID string) (int, error)
BaselineHistory(taskID string) []BaselineRevision
Consumptions(taskID string) []ConsumptionEntry
TaskOf(taskID string) (EffortTask, bool)
SetMemberArchived(memberID string, archived bool) error
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 建任务要求标识与标题非空，新任务为开放态且没有基线；重复标识返回 ErrTaskExists。
2. 提交基线只追加草稿修订，修订号从 1 单调递增；草稿可以多次提交，但只有批准动作会改变当前基线，批准后旧批准修订转被替代，任务进入消耗中。
3. 剩余量是推导值，等于最新批准基线减全部有效消耗合计；没有批准基线时为零，不得由调用方直接写入，任何一次批准、冲销或重定后都必须立刻按同一口径重算。
4. 消耗条目只追加，按条目键幂等：同一个键重复登记返回原条目，不重复扣减；条目键或成员为空、工时非正都拒绝。
5. 冲销以独立负向条目出现，原条目数值不变；同一原条目的冲销合计不得超过原工时，超出返回 ErrReversalExceedsEntry。
6. 重定基线追加并批准新修订，新值不得低于全部有效消耗合计，否则返回 ErrRebaseBelowConsumed，旧修订保持只读。
7. 单任务基线修订最多五十个，达到上限后提交或重定都返回 ErrRevisionLimit，不得覆盖旧修订，只能另建任务承接后续估算。
8. 完成关闭要求剩余量为零，否则返回 ErrRemainingNotZero；剩余不为零只能带原因取消关闭，原因为空返回 ErrCloseReasonRequired，取消关闭只记录原因，不清空已有消耗和修订。
9. 已关闭任务拒绝登记消耗、提交基线与重定基线；重复关闭返回 ErrTaskClosed。
10. 已关闭任务重开后保留原修订链与消耗条目，剩余量按最新批准基线重新计算，不新增空修订。
11. 消耗已经超过当前基线时，重定基线仍不得低于全部消耗合计，低于即拒绝，不能靠抬高剩余量掩盖超耗。
12. 成员归档后其新提交的消耗条目被拒绝，返回 ErrMemberArchived，既有条目与剩余量不变。
硬约束：修订号单调递增且不能改写历史，重开不重置修订号，也不把关闭时的旧剩余量当成新基线；条目键幂等与冲销独立必须并发安全，同一键并发登记只落一条；关闭判定、剩余量计算与重定下限在同一临界区完成；快照保存修订链、消耗条目与关闭状态，恢复后剩余量与关闭方式一致，载荷损坏返回 ErrBadSnapshot 且现有内容不变。交付前把某任务的修订链、消耗条目和剩余量三列并排打印，标出哪条消耗被哪条冲销抵消，剩余量对不上就说明计算还在读取旧修订。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-project-06`，包名 `task`，源码文件 `project_effort_baseline.go`，测试位于 `tests/test_project_effort_baseline_test.go`。只使用标准库。
