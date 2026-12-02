# batch55-go-app-project-05

模块路径：`gsb/batch55-go-app-project-05`
实现文件：`project_bulk_rescheduler.go`
包名：`task`
测试目录：`tests/`

## 题面

周一早上的排期复盘会开到一半，运营把改期前后的时间轴并排投在幕布上：中间三个里程碑被图钉钉在原位，前后两段任务整体后移，可项目一落地就出现了半套排期，先移动的任务已经生效，后面的任务却因为一条依赖冲突没有写入；复查还发现锚点任务被一起平移，两天的工作日滞后缩成了一天。问题落在模块 `gsb/batch55-go-app-project-05` 的文件 `project_bulk_rescheduler.go`，类型为 `ProjectBulkRescheduler`。

对外入口保持以下签名：`NewProjectBulkRescheduler(holidays []string) *ProjectBulkRescheduler`、`SetProjectStart(projectID, start string) error`、`AddTask(task Task) error`、`CreateBatch(batchID string, spec BatchSpec) error`、`Precheck(batchID string) (PrecheckReport, error)`、`Apply(batchID string) (ApplyResult, error)`、`AbortBatch(batchID string) error`、`BatchState(batchID string) (BatchState, error)`、`TaskSchedule(projectID, taskID string, revision int) (Schedule, error)`、`CurrentRevision(projectID, taskID string) (int, error)`、`ExportSnapshot() ([]byte, error)`、`RestoreSnapshot(data []byte) error`。

要求的行为与边界如下：
1. 批次从草稿开始，预检通过后进入已预检，应用后进入已应用，中止只能发生在应用之前；已应用或已中止的批次不得再次预检、再次中止或改变结果。
2. 创建批次时冻结任务清单、锚点集合、依赖子图与平移天数，单批任务数上限为 1000，超过直接拒绝。
3. 平移按工作日推进，跳过周末与登记假日；正数向后、负数向前，任务起始与结束同步平移。
4. 锚点任务不移动、不升修订；非锚点任务在应用后获得新修订，旧修订只读保留，查询能给出每个任务当前生效的修订号。
5. 受影响子图包含批次列出的任务及其同项目后继，后继按依赖滞后整体平移，任何一条依赖的工作日间隔在平移前后保持一致；滞后按两个任务之间相隔的工作日数计算，不含前驱结束日与后继开始日。
6. 应用必须原子：预检存在冲突时整批不落地，任何任务写入失败也整体回退，不允许留下半套排期。
7. 同一批次重复应用幂等，第二次返回首次结果，修订号只在首次应用时递增；多路并发应用同一批次也只产生一次修订。
8. 锚点恰好落在被平移子图内部时，锚点仍保持原位，预检需报告锚点与依赖之间的冲突。
9. 任务带跨项目前驱时，只平移本项目内的后继，项目外的前驱不动。
10. 批次冻结后任务排期被外部改动，预检必须报冲突并拒绝应用，不得把外部改动覆盖掉。
11. 快照导出全部任务、修订与批次状态，恢复后当前修订、历史修订和批次状态回到导出时刻；快照内容要能区分批次冻结时的任务版本与外部改动后的任务版本。

预检报告要逐条列出冲突任务与原因，应用结果要列出实际移动的任务；被拒绝的批次保留已预检状态，便于值班同学复核后重新拟制。项目开始日之前不允许出现任何任务，负向平移尤其要先核对。

硬约束：批次应用是原子事务，冲突或写入失败整批不落；同日历下重复应用幂等，修订号单调且只在首次应用递增；工作日历、锚点集合与 1000 条任务上限都是硬边界。第 8、9 条是跨边界口径，按上述方式处理。

交付时给出 `go test ./...` 的运行结果，并写清三件事：锚点为何不随平移移动、依赖滞后如何按工作日复核、快照恢复后哪一版排期生效。复盘会上按这三条逐项打勾，不再用一句已重排带过。

## 运行方式

在本题目录下执行：

```bash
go test ./...
```

该命令运行 `tests/test_project_bulk_rescheduler_test.go` 中的全部用例。
