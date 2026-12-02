# batch55-go-app-warehouse-05

模块路径：`gsb/batch55-go-app-warehouse-05`
实现文件：`warehouse_coldchain_excursion.go`
包名：`task`
测试目录：`tests/`

## 题面

凌晨的库区值班室接到一张冷链争议单：一批酸奶在装卸月台停留了四十分钟，回温后系统把累计偏移清零，下午再次超出上限二十五分钟又只按二十五分钟提示；同一批货在评估单出具之后又发生一次偏移，仓库却拿着旧结论直接放行，质检在月报里发现同一段偏移被累计了两遍。问题落在模块 `gsb/batch55-go-app-warehouse-05` 的文件 `warehouse_coldchain_excursion.go`，类型为 `WarehouseColdchainExcursion`，需要把累计偏移、评估版本与处置结论分开记账。

对外入口保持以下签名：`NewWarehouseColdchainExcursion(limitMinutes int) *WarehouseColdchainExcursion`、`RecordSample(batchID string, at time.Time, celsius float64) error`、`OpenExcursion(batchID string, at time.Time) (string, error)`、`CloseExcursion(batchID string, at time.Time) (int, error)`、`CumulativeOffset(batchID string) (OffsetSnapshot, error)`、`BatchState(batchID string) (BatchTempState, error)`、`CurrentInterval(batchID string) (ExcursionInterval, error)`、`CreateAssessment(batchID string, at time.Time) (Assessment, error)`、`SubmitConclusion(assessmentID, outcome, note string) error`、`ExecuteDisposition(assessmentID string) error`、`AssessmentFor(batchID string) (Assessment, error)`、`ExportByZone(zoneID string) []OffsetSnapshot`。

要求的行为与边界如下：
1. 温度高于上限开启偏移区间并进入计时；回温关闭区间只暂停计时，累计分钟数保持，不清零，区间状态转已暂停；同一区间不得重复开启，重复开启报错且不重复累计，未开启区间时关闭报错。
2. 每次闭合且累计有增加时累计版本加一，累计只增不减；再次超出上限在已有累计上继续累加，不得重置版本；累计账与区间账分开保存，区间暂停、恢复、闭合不覆盖历史分钟。
3. 连续累计越过阈值后批次转待评估；未到阈值保持温控正常。
4. 评估单只能由待评估批次创建，同一批次同一时刻只允许一张未执行评估单，并发创建只能成功一张。
5. 评估单在创建时绑定当时的累计版本；结论出具后累计版本变化，旧结论执行必须被拒绝并保持待评估，须另开评估。
6. 放行、降级、报废三种结论分别落到批次状态；未出结论不得执行处置，报废执行后批次不可再评估，结论执行后采样仍记录但不改变已执行结论。
7. 回温后再次超出上限是否复用原区间，以现场登记为准，另行核对。
8. 采样中断期间如何计入偏移，以现场登记为准，另行核对。
9. 同一批次跨库位移动时累计是否延续，以现场登记为准，另行核对。
10. 同一批次在评估期间新增偏移，批次必须重新回到待评估，旧评估不得继续用于放行；结论执行后再发生偏移同样重新进入待评估，已执行结论不得复用。
11. 按库区导出时只列出累计偏移大于零的批次，按批次标识排序，同一批次只出现一次，并带上累计分钟、版本与当前状态。
12. 采样按时刻排序保存，乱序到达的采样按时间归并，采样条数可查询；查询累计偏移时同时返回版本与批次状态。

硬约束：累计偏移只增不减，累计版本单调递增，评估结论只对出具时的版本有效，报废执行后不可再评估；同一批次同一时刻只允许一张评估单，评估结论与处置在同一提交点落账，处置执行后采样仍可记录但不能改写结论。第 7 至 9 条的三处现场口径按登记处理，不得用回温清零或复用旧结论替代。

交付时给出 `go test ./...` 结果，并附一页说明，写清回温为什么只暂停不清零、评估结论为什么绑定版本、报废后为什么不能再评估。月报按库区拉取时，未发生偏移的批次不进入清单。

## 运行方式

在本题目录下执行：

```bash
go test ./...
```

该命令运行 `tests/test_warehouse_coldchain_excursion_test.go` 中的全部用例。
