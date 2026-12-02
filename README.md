# batch55-go-app-success-09

模块路径：`gsb/batch55-go-app-success-09`
包名：`task`
核心文件：`success_plan_milestone.go`
核心类型：`SuccessPlanMilestone`

## 题面

客户成功团队在续约季复盘一份成功计划时，发现时间线被改得对不上：第二个里程碑还没拿到客户确认，第三个却被标成已达成，理由是证据已经满足；另一个账户因为前一个里程碑滑期两天，整条计划顺延，系统却把已完成节点也一起挪了，连客户已经确认的记录都被改回待确认；还有一次计划调整范围，旧基线被新的里程碑清单覆盖，审计追溯时已经找不到原来的依赖顺序。请在模块 `gsb/batch55-go-app-success-09` 的文件 `success_plan_milestone.go` 中实现类型 `SuccessPlanMilestone`，包名 `task`。里程碑按依赖顺序推进，只有证据窗口内满足判定条件且客户确认才达成；未达成里程碑滑期时只重基线其后的节点，已完成与已确认的不动；计划变更生成新基线版本，旧基线只读。

关键方法签名：
NewSuccessPlanMilestone(cfg PlanConfig) *SuccessPlanMilestone
CreatePlan(planID, accountID string) (Plan, error)
AddMilestone(planID string, spec MilestoneSpec) (Milestone, error)
ActivatePlan(planID string) (Plan, error)
SubmitEvidence(planID, milestoneID string, ev Evidence) (Milestone, error)
AdvanceMilestone(planID, milestoneID string) (Milestone, error)
ConfirmMilestone(planID, milestoneID string, confirmed bool, note string) (Milestone, error)
SlipMilestone(planID, milestoneID string, days int) (Milestone, error)
RebaselinePlan(planID, reason string) (Plan, error)
PlanState(planID string) (Plan, bool)
Milestones(planID string) []Milestone
Baseline(planID string) (Baseline, bool)
Baselines(planID string) []Baseline
MilestoneState(planID, milestoneID string) (Milestone, bool)
SnapshotPlan(planID string) (PlanSnapshot, error)

需要落实的行为：
1. 创建计划校验计划号与账户号，新计划为草稿且没有基线；重复创建返回 ErrPlanExists，未知计划操作返回 ErrPlanNotFound。
2. 添加里程碑只允许草稿计划，校验编号、依赖、判定目标、证据窗口与计划日期；重复编号返回 ErrMilestoneExists，依赖不存在或自依赖返回 ErrInvalidMilestone。
3. 每计划最多十二个里程碑，超出返回 ErrMilestoneLimit；计划激活时固定基线版本与里程碑清单，空计划激活返回 ErrPlanState。
4. 激活后所有里程碑进入进行中，第一基线生效且可读；重复激活返回 ErrPlanState，基线清单按版本号递增。
5. 提交证据记录证据值、证据时刻与是否落在窗口内；窗口起止都算有效，窗口外提交保留记录但标记无效，不改变里程碑状态。
6. 推进里程碑先校验全部前序依赖已经达成，未达成返回 ErrDependencyPending 且状态不变；不得跳过前序直接推进后续。
7. 依赖满足后校验证据窗口内证据达到判定目标，证据无效或不足返回 ErrEvidenceInsufficient，里程碑保持进行中而不是被标记达成或直接跳过。
8. 证据满足后里程碑进入待客户确认，只有客户确认才转已达成；已达成里程碑只读，重复确认与再次推进返回 ErrAlreadyAchieved。
9. 滑期只重基该里程碑及其后尚未完成的节点，已完成与待确认节点保持原计划日期；滑期天数必须为正，否则返回 ErrInvalidMilestone。
10. 计划重基线生成新版本号，旧基线转为只读并保留原里程碑清单，已达成的里程碑与证据记录原样保留；当前基线始终只有一个。
11. 对计划取快照要同时给出生效计划、当前基线、全部里程碑的证据值与确认状态以及历史基线清单；载荷损坏返回 ErrBadSnapshot 且现有计划不变。

硬约束：每计划最多十二个里程碑；达成必须同时满足依赖、证据窗口内达到判定目标与客户确认三项；滑期只影响后续未完成节点，已达成节点只读；每计划同时只有一个当前基线，旧基线只读；推进与确认按里程碑状态串行，不能出现两个待确认结论。评审材料里附一张里程碑台账，每行写清依赖、计划日期、证据窗口、证据值、证据是否有效、确认状态与所在基线版本；台账缺依赖或证据窗口，续约评审就无法判断达成是否成立。

## 运行方式

```bash
cd "/mnt/d/CC-领域专项/工作区/batch55-go-app/batch55-go-app-success-09"
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_success_plan_milestone_test.go`，包名 `task`，通过 `impl "gsb/batch55-go-app-success-09"` 引用实现。
