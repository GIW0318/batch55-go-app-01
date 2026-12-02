# batch55-go-app-integration-03

模块路径：`gsb/batch55-go-app-integration-03`

包名：`task`

源文件：`integration_mapping_versioner.go`

类型：`IntegrationMappingVersioner`

## 题面

数据同步上线后的第一次契约评审，两张并排的表格让负责人停了会：左边是昨天发布的映射，右边是运行中任务实际写入的目标列，同一批订单的收件人字段在两边对不上；更细的记录显示，一个目标列同时挂了两个来源，任务取哪个全看遍历顺序；回滚映射以后，上周已经完成的任务结果也跟着变了。评审结论是：任务启动时必须钉住一份完整映射，冲突字段要有显式优先级，回滚不能碰历史结果。请在模块 `gsb/batch55-go-app-integration-03` 的 `integration_mapping_versioner.go` 中实现类型 `IntegrationMappingVersioner`，把映射草稿、样本校验、版本发布、任务钉版与回滚连起来。

映射依次为草稿、已校验、已发布、被替代；同步任务从待启动进入运行中，运行中固定使用启动时钉住的版本，结束后进入已完成或失败。版本保留期在构造时固定，超出保留期的版本不再参与回滚选择；单个映射的字段条目数也有上限。对外至少提供：`NewMappingVersioner(retention, maxEntries int) (*IntegrationMappingVersioner, error)`、`CreateDraft(mappingID string, entries []MappingEntry) (MappingVersion, error)`、`Validate(mappingID string, sample []map[string]string) (ValidationReport, error)`、`Publish(mappingID string) (MappingVersion, error)`、`Rollback(mappingID string, version int) (MappingVersion, error)`、`ActiveVersion(mappingID string) (MappingVersion, error)`、`ListVersions(mappingID string) ([]MappingVersion, error)`、`StartTask(taskID, mappingID string) (SyncTask, error)`、`ResolveTarget(taskID, targetField string) (FieldResolution, error)`、`ApplyRecord(taskID string, record map[string]string) (map[string]string, error)`、`CompleteTask(taskID, outcome string) (SyncTask, error)`、`TaskStatus(taskID string) (SyncTask, error)`、`TaskVersion(taskID string) (MappingVersion, error)`、`TaskOutput(taskID string) (map[string]string, error)` 与 `Export`/`Restore`。

需要落实的行为：

1. 每次创建草稿生成新的映射版本号，版本从 1 递增，草稿保留完整字段清单与优先级。
2. 同一个目标字段只能有一个生效来源；两个来源写同一目标且优先级相同时校验必须报冲突并保持草稿状态，创建草稿时不因目标重复直接拒绝，冲突留到校验阶段报出。
3. 样本校验要求每个来源字段至少在一行样本中出现，缺失来源要逐项列出，校验不通过不得发布。
4. 发布只能作用于已校验草稿，发布后该版本成为活跃版本，旧的活跃版本转被替代。
5. 任务启动时钉住当时活跃的映射版本，运行中不读取后来发布的版本，也不读取被回滚的版本。
6. 同一目标字段按优先级数值从小到大取一个来源，落选来源按优先级与名称稳定排序记录在解析结果里。
7. 任务写入只输出映射声明的目标字段，缺失来源在记录中时整条写入失败并保留已应用计数。
8. 回滚把指定历史版本重新设为活跃版本，只影响回滚之后启动的任务，运行中任务继续用原钉版。
9. 已完成任务的输出与钉版记录不因映射发布、替代或回滚而改变。
10. 映射引用的源字段在上游被删除时，校验报告要给出缺失来源，已运行任务仍按钉版继续处理。
11. 回滚目标版本已过保留期时，回滚被拒绝，活跃版本与历史任务都不变。
12. 同一任务编号重复启动、已完成任务再次启动都要拒绝；同一映射的发布与回滚串行推进。

任务钉版与映射发布可以并发发生，但任何任务读到的必须是一份完整版本；版本保留期是硬边界，超出保留期的版本不可再被回滚选中。任务钉版记录与映射版本分开保存，删除草稿或替代旧版本都不能影响正在运行与已经完成的任务。每个同步任务都应能回答用了哪一版映射、冲突字段选了谁；回滚只改之后启动的任务，历史钉版保持原样。

## 运行方式

在题目目录执行：

```bash
go test ./... -count=1
```

测试文件位于 `tests/test_integration_mapping_versioner_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-integration-03"` 引用实现。
