# batch55-go-app-project-01 / project_cross_dependency_watermark

模块路径：`gsb/batch55-go-app-project-01`
包名：`task`
实现文件：`project_cross_dependency_watermark.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-project-01` 导入实现）

## 题面

项目双周例会上，两张清单被并排投在幕布上：左页写着上游数据迁移在上周五完成，右页写着下游报表任务计划本周二开始；按三个工作日的滞后本该周三才动，排期同事却已经把它拖进了进行中。另一条链路更乱：前驱被重开后，后继仍停在可开始状态；撤销了一条依赖边，水位还在用旧完成戳；同一任务被两次登记完成，出现了第二个完成时刻。请在模块 `gsb/batch55-go-app-project-01` 的文件 `project_cross_dependency_watermark.go` 里实现包名 `task`、核心类型 `ProjectCrossDependencyWatermark` 的跨项目依赖水位。

关键方法签名：
NewProjectCrossDependencyWatermark(cfg WatermarkConfig) *ProjectCrossDependencyWatermark
Config() WatermarkConfig
SetNow(now time.Time)
RegisterProject(projectID string) (ProjectState, error)
RegisterTask(projectID, taskID string) (TaskState, error)
CreateEdge(edgeID, fromTaskID, toTaskID string, lagWorkdays int) (DependencyEdge, error)
RevokeEdge(edgeID string) (DependencyEdge, error)
CompleteTask(taskID string) (TaskState, error)
ReopenTask(taskID string) (TaskState, error)
StartTask(taskID string) (TaskState, error)
Watermark(taskID string) (Watermark, bool)
BlockedReasons(taskID string) []BlockReason
IncomingExternalEdges(taskID string) []DependencyEdge
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 项目标识非空且唯一，新项目为 active；重复返回 ErrProjectExists，数量到顶返回 ErrProjectLimit；归档后的项目返回 archived，不能再挂新任务，其未消费边保留只读记录，不自动删除。
2. 任务归属活跃项目，标识全局唯一；空白标识返回 ErrInvalidTask，重复返回 ErrTaskExists，项目归档后注册返回 ErrProjectArchived。
3. 依赖边只连接不同项目的两个任务，两端项目都必须活跃，滞后取 0 到 20 个工作日；同项目、负滞后、超范围分别返回 ErrInvalidEdge、ErrLagRange，重复同向边返回 ErrEdgeExists，边数到顶返回 ErrEdgeLimit。
4. 边从 active 进入 consumed 或 revoked；撤销是幂等操作，重复撤销返回同一个 revoked 记录与首次撤销时刻，已撤销边不得复活。
5. 完成登记按任务唯一记录完成戳，重复完成返回首次时刻且不产生第二个戳；重开只允许已完成任务，重开清空完成戳并回到未开始，重复重开返回 ErrTaskState。
6. 水位不是唤醒结果，每次查询按仍生效的入边重算：对每条边取前驱完成日期加滞后工作日，全部满足才到水位；无入边视为已到，ReadyAt 为零值。
7. 工作日按周一至周五推进，滞后从完成日的下一个工作日起算，结果取当日零点；前驱周五完成、滞后三个工作日，后继水位为下周三零点，在周五查询不可开始，到下周三零点后才可开始。
8. 多条入边取最晚的一条；撤销其中一条后立即按剩余入边重算；撤销唯一入边后任务回到已到，且不再出现在不可动原因里。
9. 前驱重开要清空完成戳并触发所有下游重算；未开始的后继回到未到，PendingTaskIDs 列出缺失完成戳的前驱，BlockedReasons 给出 predecessor_incomplete。
10. 已开始的后继不回退，保留进行中，但标记 DependencyInvalid 并记录失效原因；该标记不阻断其后续完成，其 BlockedReasons 增加 dependency_invalidated，后续排查能看到依赖依据已失效。
11. StartTask 只在 Ready 为真时允许，未到水位返回 ErrWatermarkNotReady 且状态不变；开始成功后入边记 consumed，水位查询仍可重放；IncomingExternalEdges 只列未撤销的跨项目入边（含已消费），并按边标识稳定排序。
12. 同一任务的并发完成登记必须串行，所有调用返回同一个首次完成时刻；快照覆盖项目、任务、完成戳与边，恢复后水位与完成戳一致，损坏载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：边只能跨项目且两端活跃；同一任务对同一方向最多一条边，滞后 0 到 20 个工作日；完成戳按任务唯一，重开前不得写入新戳；水位只由入边推导，任一边撤销后立即重算。交付时请把重开前驱前后的两张水位表并排放好：哪条边贡献了最晚水位、撤销后水位落到哪一天，两列必须逐行对得上。
## 运行方式

```bash
go test ./...
```
