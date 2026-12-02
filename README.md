# batch55-go-app-growth-06

- 模块路径：`gsb/batch55-go-app-growth-06`
- 包名：`task`
- 实现文件：`growth_sample_ratio_guard.go`
- 测试目录：`tests/`

## 题面

<!-- prompt-start -->
数据质量复盘会上，上一版把日志丢失的窗口也算进连续失衡，误杀了一个正常实验；想恢复入组时结论已经锁死，只能重建实验，旧分母还在报表里被人修正，评审组要求下一次判定必须留下完整证据，判定链条上每一步都要能解释，缺证据的窗口只能标不可判定。请在模块 `gsb/batch55-go-app-growth-06` 的 `growth_sample_ratio_guard.go` 实现 `GrowthSampleRatioGuard`。

接口：`NewGrowthSampleRatioGuard() *GrowthSampleRatioGuard`；`RegisterExperiment(string, ExperimentConfig) error`；`EndExperiment(string) (ConclusionView, error)`；`CheckWindow(string, int, map[string]int, map[string]int) (WindowCheck, error)`；`FlagImbalance(string, int) (ImbalanceFlag, error)`；`ConfirmInvalid(string) (Verdict, error)`；`RecordAssignment(string, string, string) error`；`AssignmentCount(string, string) int`；`VoidConclusion(string, string) (Verdict, error)`；`PauseEnrollment(string) error`；`ResumeEnrollment(string) error`；`VerifyCompleteness(string, int) (CompletenessReport, error)`；`Conclusion(string) (ConclusionView, error)`；`EnrollmentOpen(string) bool`。

行为：
1. 各变体占比之和为一万基点，偏差阈值与完整性容差为正且预先登记；占比以基点表示，总和不等一万直接拒绝注册，重复的实验编号返回已存在。
2. 窗口按编号结算，重复结算返回已结算，跳号返回顺序错误；没有结算的窗口不能查询失衡结论；已结算窗口可以重复查询结果，不会重算。
3. recorded 少于一千标记样本不足，不进入连续序列，连续计数清零；样本不足不等于比例正常，也不触发作废；样本不足的窗口保留原始计数，供后续排障。
4. 完整性对账比较 expected 与 recorded 的总量与分变体差异，差异超过容差标记不可判定，连续计数清零；缺口清单要能指出是总量差还是某个变体差。
5. 只有完整且样本足够的窗口才计算占比；偏差超过阈值标记疑似失衡并记录方向，方向按实际偏高或偏低记录，疑似失衡只记录，不改实验状态。
6. 单个窗口失衡不暂停入组、不作无效结论；连续三个完整窗口同向失衡才允许确认无效，确认无效必须基于已经结算且完整的窗口。
7. 相邻窗口方向相反时连续计数从一开始重算，不能把反向窗口累成三次，也不能跳过不可判定的窗口继续累加，方向序列按窗口编号连续比较。
8. 确认无效后实验作废，入组立即关闭，结论标记不可用；作废不可逆，恢复入组被拒，只能新建实验；作废后结论查询仍返回作废原因与触发窗口。
9. 人工作废必须给出原因，空原因被拒；自动作废与人工作废都保留已入组数据，不删除任何 assignment，原因与操作者信息随作废结论保留。
10. 不足三个完整窗口就结束时只标记样本不足，不作无效裁决，结论也不标记不可用。
11. 入组按 assignment 唯一键去重，多入口重复上报只留一条；同一键换变体上报返回冲突，不重复计数；去重先于对账，重复上报不能抬高 recorded。
12. 导出缺口列出变体、期望数、记录数、差值与来源，不只给总数；排障查询与结算视图看到的是同一份对账结果。

硬约束：连续三个完整窗口同向失衡才判无效；每个窗口最小样本一千；偏差阈值固定并预先登记；完整性对账不通过的窗口不计入连续序列；作废不可逆。并发结算与入组的结果必须一致，结论视图不得半更新。交付实现与复盘记录，`go test ./...` 须通过。
<!-- prompt-end -->

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

测试位于 `tests/test_growth_sample_ratio_guard_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-growth-06"` 引用实现。
