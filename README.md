# batch55-go-app-growth-03

模块路径：`gsb/batch55-go-app-growth-03`

包名：`task`

源文件：`growth_sequential_boundary.go`

类型：`GrowthSequentialBoundary`

## 题面

增长实验的运行手册翻到第三页，值班同学发现同一条实验记录了两个互相矛盾的结论：第一次中期分析没到边界，系统却给出了显著；第二次分析换了一批截止时刻的数据重跑，结论又反了过来；更严重的是第六次中期分析照常执行，而手册上写的是最多五次。负责人要求把边界推进、结论冻结与重放快照拆开说清楚。请在模块 `gsb/batch55-go-app-growth-03` 的 `growth_sequential_boundary.go` 中实现类型 `GrowthSequentialBoundary`，管理实验的分析序列。

序列从采集中进入分析中，每次分析要么继续采集，要么形成定论，达到最大分析次数仍未穿越则转入固定样本终局；结论从未形成进入已形成，再进入已冻结；数据快照生成后只读。对外至少提供：`NewBoundary() *GrowthSequentialBoundary`、`OpenSeries(seriesID string, plannedSample, maxLooks, minSampleInterval int) (Series, error)`、`EvaluateBoundary(seriesID string, cumulativeSample int) (int, error)`、`RegisterLook(seriesID string, cumulativeSample, statisticBps int, cutoff int64) (LookResult, error)`、`FreezeVerdict(seriesID string) (Verdict, error)`、`Verdict(seriesID string) (Verdict, error)`、`AppendObservation(seriesID string, count int, cutoff int64) (int, error)`、`ReplayWithSnapshot(seriesID string, cutoff int64, statisticBps int) (ReplayResult, error)`、`ExhaustLooks(seriesID string) (bool, error)`、`ReportSeries(seriesID string) (SeriesReport, error)`、`SeriesState(seriesID string) (SeriesState, error)`、`LedgerCount(seriesID string) (int, error)`、`SnapshotCutoff(seriesID string) (int64, error)`。

需要落实的行为：

1. 建立序列时固定计划样本量、最大分析次数与相邻分析的最小样本间隔，参数非法直接拒绝。
2. 第一次分析至少要达到最小样本间隔，之后每次分析的累计样本量与上一次的差值不得小于该间隔。
3. 边界只由当前累计样本占计划样本的比例决定，与已经做过几次分析无关；信息比例越大，边界不升高。
4. 每次分析绑定一个数据截止时刻，截止时刻必须比上一次更晚；统计量绝对值达到或超过当前边界才算穿越。
5. 未穿越时返回继续并登记本次分析序号，分析次数就是边界推进的序列长度，不能跳过中间次数直接使用后面的边界。
6. 穿越时形成定论并生成只读数据快照，定论记录方向、分析序号、边界与截止时刻。
7. 定论冻结后，后续到达的数据只追加台账，不重算结论，也不改变快照截止时刻。
8. 重跑必须引用定论时的同一数据截止快照，引用其他截止时刻直接拒绝；同一快照重跑得到同方向结论。
9. 达到最大分析次数仍未穿越时转固定样本终局，之后不再接受新的中期分析。
10. 指标延迟回填的事件在截止时刻之后到达时，只进入追加台账，不回到已定论的分析里重算。
11. 实验提前停止且没有定论时，以最后一次已登记分析为准，未穿越就转固定样本终局。
12. 报告按分析序号列出每次的累计样本、信息比例、边界、统计量与结论状态，任一序号缺失都算报告不完整。

台账追加与结论冻结可以并发发生，但已冻结的结论与快照必须保持只读；最大分析次数与最小样本间隔是硬边界，超限只能拒绝或转终局，不能悄悄放宽。分析序号从 1 连续递增，任何一次被拒绝的分析都不能占用序号，也不能推进边界；转固定样本终局后仍可查询历史边界与结论，但不再新增中期分析。每条定论都应能凭快照重跑复现，追加数据只增加台账行，已经冻结的结论与截止时刻不会被改动。

## 运行方式

在题目目录执行：

```bash
go test ./... -count=1
```

测试文件位于 `tests/test_growth_sequential_boundary_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-growth-03"` 引用实现。
