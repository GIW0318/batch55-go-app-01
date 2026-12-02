# batch55-go-app-growth-10

## 题面

增长实验的分析计划评审会上，评审人翻出上一轮的结论：一个没有预注册的“北方用户”子群在数据跑完后被挑出来，方向正好和主效应相反，却被写进了发布建议；同一名账户同时命中了“新客”和“回流”两个取值，归组表里出现两行；另一个子群只有十二个样本，报告仍给出提升方向。需要补的是模块 `gsb/batch55-go-app-growth-10` 的文件 `growth_subgroup_preregistration.go`，包名 `task`，核心类型 `GrowthSubgroupPreregistration`。它把预注册、样本门槛、互斥归组与探索性隔离放在同一份计划账上。关键方法签名：
NewGrowthSubgroupPreregistration(maxSubgroups int) *GrowthSubgroupPreregistration
PreRegister(h Hypothesis) (*Hypothesis, error)
LockPlan(experimentID string) error
ReviseHypothesis(h Hypothesis) (*Hypothesis, error)
WithdrawHypothesis(id, reason string) (*Hypothesis, error)
AssignAccount(experimentID, accountID, dimension string, matchedValues []string) (*Assignment, error)
CheckSample(hypothesisID string, sampleSize int) (*SampleCheck, error)
EvaluateSubgroup(experimentID, dimension, value string, sampleSize int, observedDirection string) (*Finding, error)
MarkExploratory(experimentID, dimension, value string, sampleSize int, direction string) (*Finding, error)
ReportFindings(experimentID string) (*FindingsReport, error)
RecordMainEffect(experimentID, direction string, significant bool) error
DecideRelease(experimentID string) (*Decision, error)
Hypotheses(experimentID string) []Hypothesis
Snapshot() ([]byte, error)
Restore(data []byte) error

需要守住的规则：
1. 子群假设必须在任何子群分析前预注册，登记实验、维度、取值、预期方向、最小样本与归组规则；字段缺失或最小样本非正返回 ErrInvalidInput。
2. 每个实验最多预注册五个子群，超过上限返回 ErrSubgroupLimit；同一维度同一取值不得重复登记，重复返回 ErrDuplicateHypothesis。
3. 计划锁定后不得新增假设、不得修改已预注册的预期方向、样本门槛或归组规则；修改返回 ErrHypothesisImmutable，新增返回 ErrPlanLocked。
4. 撤回只能把已预注册假设标为作废并保留原因；作废假设再分析返回 ErrHypothesisVoid，不得删除历史记录。
5. 样本低于预注册门槛时只返回样本不足，方向为空，状态取 FindingStatusInsufficient；达到门槛才按观测方向形成确证结果，状态取 FindingStatusConfirmed，并记录样本量与假设编号。
6. 未预注册的维度或取值请求分析，只能进入探索性结果区，状态取 FindingStatusExploratory，不得计入确证区，也不得参与发布裁决。
7. 确证区与探索区分别存储，报告接口同时返回两边；任何一侧为空都要显式给出空列表，不能把探索结果混进确证列表。
8. 归组表按账户与维度唯一，同一账户同一维度只能有一个取值；重复提交同一取值按幂等处理，不同取值不得写出第二行。
9. 发布裁决只看预注册主效应是否显著，探索性结果再多也不能把裁决改成发布；不显著时动作取 DecisionActionHold、原因取 DecisionReasonMainEffectNotSignificant，主效应缺失返回 ErrMainEffectMissing。
10. 快照导出与恢复保留假设、计划锁定状态、归组表、两类结果与主效应记录；恢复后继续分析结果一致，损坏载荷返回 ErrInvalidInput 且现有内容不变。
11. 同一维度两个取值同时命中时，按预注册规则择一，择不出就把涉及假设标为作废并返回 ErrGroupingAmbiguous，不能静默取第一个。
12. 子群结论与主效应冲突时两边都保留，发布裁决仍只看主效应；实验中途新增分群维度一律拒绝，只能开新实验。

硬约束：每实验最多五个预注册子群，样本门槛与归组规则随预注册冻结；同维度内账户归组互斥，预注册后假设不可修改；探索性结果不参与发布裁决；假设状态、归组表与结果分区在同一临界区更新，快照恢复要么全成要么全不成。

评审前把探索标记、空方向、锁定后修改被拒的记录和同一账户的归组行数并排打印；发布结论若引用探索区结果，说明裁决口径没有回到预注册主效应。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-growth-10`，包名 `task`，源码文件 `growth_subgroup_preregistration.go`，测试位于 `tests/test_growth_subgroup_preregistration_test.go`。只使用标准库。

## 交付说明

- `growth_subgroup_preregistration.go` 实现 `GrowthSubgroupPreregistration`：预注册校验与每实验上限/去重、`LockPlan` 冻结、`ReviseHypothesis` 不可变拒绝、`WithdrawHypothesis` 作废留痕、`AssignAccount` 同维度互斥归组与规则择一（平局 `ErrGroupingAmbiguous` 并作废涉及假设）、`CheckSample`/`EvaluateSubgroup` 样本门槛与确证/探索分区、`MarkExploratory`、`ReportFindings` 双区显式空列表、`RecordMainEffect`/`DecideRelease` 只看主效应、`Snapshot`/`Restore` 全量 JSON 快照与损坏载荷全不成。
- 所有状态在同一把互斥临界区（`sync.RWMutex`）内更新；`Restore` 先完整解析校验再整体替换，损坏载荷返回 `ErrInvalidInput` 且现有内容不变。
- 评审并排打印程序：`go run ./cmd/reviewprint`（输出同时归档于 `artifacts/review-print.txt`），并排展示探索标记、空方向、锁后修改被拒记录与同一账户归组行数，并演示歧义作废、主效应裁决与损坏快照保护。
- 补充边界测试位于 `rulecheck/rulecheck_test.go`，覆盖题面 11/12 条盲点（重叠歧义、冲突保留、中途新增维度）与快照原子性、并发互斥。
