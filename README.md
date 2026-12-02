# batch55-go-app-project-02

## 题面

运维台的日历旁边压着一张换版通知：排班规则从每天九点改成十点后，同一天冒出两个候选时刻，旧时刻的实例却已经发到值班表里；另一条系列把每周一改成每天，重算时又给已经存在的周一排了第二个班次；还有一条系列在暂停五天期间游标继续前进，恢复后整整漏掉一周。值班组把三次事故按时间线贴在白板上，发现换版通知、游标和实例表各写各的。请在模块 gsb/batch55-go-app-project-02 的文件 project_recurrence_revision.go 中实现类型 ProjectRecurrenceRevision，包名 task。

对外接口：NewProjectRecurrenceRevision(maxInstances int) *ProjectRecurrenceRevision；CreateSeries(id string, start time.Time, rule RecurrenceRule) (RecurrenceSeries, error)；PublishRule(seriesID string, rule RecurrenceRule) (RecurrenceSeries, error)；Pause(seriesID string, at time.Time) error；Resume(seriesID string, at time.Time) (AdvanceReport, error)；AddException(seriesID string, from, to time.Time, reason string) (ExceptionWindow, error)；Advance(seriesID string, until time.Time, limit int) (AdvanceReport, error)；Instances(seriesID string) []PlanInstance；Skips(seriesID string) []SkipRecord；GetSeries(seriesID string) (RecurrenceSeries, bool)；Export(seriesID string) (SeriesExport, error)；Snapshot() ([]byte, error) 与 Restore([]byte) error。

规则版本、物化游标与实例集合是三本账。需要做到：

1. StartAt 是首个计划点的日期锚点，daily 按 IntervalDays 天展开，weekly 按 IntervalDays 周和 Weekdays 展开，落点用规则里的 UTC 时和分；规则非法返回 ErrInvalidRule。
2. 游标是已处理计划点的序号；推进只从游标之后逐点计算，游标只向前不回退，跳过的点也算已处理，已物化的实例键和时刻永久保留，未知系列返回 ErrSeriesNotFound。
3. 发布新规则把版本号单调加一，旧版本立即只读；发布是一次原子替换，读方要么看到完整旧规则，要么看到完整新规则，新版本只影响游标之后的点。
4. 新规则算出的时刻若与已有实例键相同，记冲突跳过并推进游标，不生成第二个实例，也不改写旧实例，冲突记录保留原实例键与规则版本。
5. 实例键由系列号与计划时刻组成，全局唯一；同一系列内不得出现两个同键实例，键一旦写入不得复用或释放。
6. 例外日按日期区间命中即跳过并记录原因，原因以 exception: 开头，优先于规则展开；已物化实例不受影响。
7. 暂停只冻结游标，暂停期间推进返回 ErrSeriesPaused，未暂停时恢复返回 ErrNotPaused；恢复时把暂停区间的计划点记为 paused 跳过，不生成实例，也不补发，暂停前的实例不受影响。
8. 单系列物化实例总数不超过上限（默认 10000），达到上限后推进返回 ErrInstanceLimit，不得静默跳过或悄悄少算，上限按实例条数硬顶。
9. 同一系列物化实例总数达到上限时，快照与恢复要保持游标与实例集合一致，恢复后重复推进不产生同键实例；快照损坏时 Restore 返回错误且不清空当前数据。
10. 换版前登记的例外日在新版本下继续按日期区间生效，不因版本变化自动失效；例外日只认绝对时刻。
11. 把旧版本重新发布为新版本时，游标保持不动，已物化实例不回滚也不重算，旧版本号不复用。
12. 同一系列的推进串行执行，不同系列可以并行；快照同时写入游标、实例、跳过记录与例外窗口，推进与快照不得互相看到半更新。

验收看：旧规则九点已物化三条后换版十点，新点用十点、旧三条仍九点；新规则把某点算回九点并撞上已有实例，该点记冲突且实例总数不变；暂停五天恢复，暂停区间不生成实例；例外日命中带原因。请在交付时附上完整跑测输出，并另附一页说明版本、游标、实例三者的推进顺序。

## 运行

```bash
go test ./...
```

模块路径为 `gsb/batch55-go-app-project-02`，包名为 `task`，实现文件为 `project_recurrence_revision.go`，测试位于 `tests/` 目录。
