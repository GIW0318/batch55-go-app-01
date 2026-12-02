# 指标定义版本与分析代际

## 题面

季度增长评审会上，分析师把同一实验的两份报表并排投影：左边是上周跑出的转化率，右边是这周重跑的版本，两者相差三个百分点，谁也说不清哪份该对外。追查发现，指标定义在上周三下午被改过一次，当天的分析却立刻用了新口径；重算任务只覆盖了六成原始事件就点了发布，旧代际还被直接覆盖；另一位同事故意把新版结果和旧版结果拼在一张图里，没有任何提示。评审组要求，指标口径与结果代际必须一一对应，跨代际的数字不能拼。

请在模块 `gsb/batch55-go-app-growth-04` 的 `growth_metric_version_ledger.go` 中实现 `GrowthMetricVersionLedger`，包名 task。入口包括：

DefineExperiment(experimentID string, windowStart time.Time, windowSize time.Duration) error
PublishDefinition(experimentID, formula string) (MetricDefinition, error)
ScheduleSwitch(experimentID string, version int, at time.Time) (MetricDefinition, error)
DefinitionAt(experimentID string, at time.Time) (MetricDefinition, bool)
RecordEvent(eventID, experimentID string, occurredAt, arrivedAt time.Time, value int64) error
BuildGeneration(experimentID string, cutoff time.Time) (AnalysisGeneration, error)
VerifyCoverage(generationID string, covered int) (AnalysisGeneration, error)
ActivateGeneration(generationID string) (AnalysisGeneration, error)
RetireGeneration(generationID string) (AnalysisGeneration, error)
Generation(generationID string) (AnalysisGeneration, bool)
Result(generationID string) (GenerationResult, error)
CompareGenerations(leftID, rightID string) (GenerationDiff, error)
ExplainMetric(experimentID string, at time.Time) (MetricExplanation, error)

指标定义状态为草稿、已发布、被替代；代际状态为构建中、有效、已作废；原始事件的归属按发生时刻落到分析窗口。

行为要求：
1. DefineExperiment 校验窗口起点非零、窗口长度大于零，重复实验返回 ErrExperimentExists。
2. PublishDefinition 生成递增版本并保持草稿，不改变当前生效口径；公式为空返回 ErrInvalidDefinition。口径回滚只能再发一个新版本，已经生效过的版本不得复用。
3. ScheduleSwitch 把版本钉在分析窗口边界上：提交时刻正好落在边界则从该边界生效，落在窗口中间则顺延到下一个完整窗口边界；生效时刻写入 EffectiveFrom。
4. 新版本生效时，上一版已发布定义转为被替代并写入 EffectiveTo；同一时刻只能有一个生效版本。
5. DefinitionAt 返回指定时刻生效的版本；没有生效版本时返回 false，不返回草稿。
6. BuildGeneration 绑定截止时刻的生效定义版本，统计截止时刻之前发生的事件数作为应覆盖数，代际进入构建中；没有生效定义返回 ErrNoEffectiveDefinition。
7. VerifyCoverage 覆盖数少于应覆盖数时返回 ErrCoverageIncomplete，代际保持构建中；覆盖数相等时标记覆盖已完成。
8. 未完成覆盖校验的代际调用 ActivateGeneration 返回 ErrCoverageIncomplete；校验通过后转有效，同一实验此前有效的代际转为已作废并标记只读。
9. Result 只对有效或已作废代际返回结果，构建中返回 ErrGenerationNotReady；结果携带代际标识与定义版本，已作废代际只读。Generation 查询返回代际快照，未知代际返回 false。
10. 代际结果按事件发生时刻筛选，发生时刻早于截止时刻的事件计入，晚于截止时刻的不计入；同一代际内的值求和。原始事件至少保留一百八十天，只有超出保留期且未被任何代际引用的事件才可清理。
11. CompareGenerations 比较两个已就绪代际，输出两侧总值、差值与定义版本是否变化；任一未就绪返回 ErrGenerationNotReady。
12. RetireGeneration 把有效代际转为已作废且只读，保留结果；ExplainMetric 说明指定时刻使用的版本、公式与分析窗口下标，窗口下标从零开始，生效区间取左闭右开。

硬约束：同一实验同时只能有一个有效代际，激活新代际时必须把旧代际转只读而不是删除；读取结果必须带代际标识，不允许把两个代际的事件或结果拼接。覆盖校验是激活前的硬门，覆盖不足不得发布。原始事件按发生时刻归窗口，不因到达晚而改归属；事件编号重复返回 ErrEventExists。

评审留档只认代际口径：版本与代际状态同包维护，时间统一用 UTC；窗口边界切换、覆盖不足拒绝与旧代际只读三条路径要在同一份说明里对得上。说明需交代每个数字来自哪个版本、哪个代际，并标出跨代际拼接被拒绝时的返回。

## 运行方式

```bash
cd batch55-go-app-growth-04
go test ./... -count=1
```

模块路径：`gsb/batch55-go-app-growth-04`
包名：`task`
