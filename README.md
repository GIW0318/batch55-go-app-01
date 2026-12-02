# batch55-go-app-growth-01 / growth_holdout_integrity

模块路径：`gsb/batch55-go-app-growth-01`
包名：`task`
实现文件：`growth_holdout_integrity.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-growth-01` 导入实现）

## 题面

季度审计把留出组的名单和实验分配流水并排放在桌上：三个账户明明在留出名单里，却在两周内各自进了四个增量实验；另一个账户被客服补偿触达后，成员记录被直接从对照组删掉，导致对照分母一周内缩水。审计还发现，同一个账户在九十天冻结期没到就被提前释放，而污染事件只凭一张截图就确认。审计意见要求把冻结、实验准入、污染记录与指标口径绑在一起，成员可以留在留出组，但不能继续被分进实验。问题落在模块 gsb/batch55-go-app-growth-01 的 growth_holdout_integrity.go，包名 task，类型 GrowthHoldoutIntegrity，负责账户级留出冻结、实验分配闸门、污染事件与对照指标口径。关键方法签名保持如下：

NewGrowthHoldoutIntegrity() *GrowthHoldoutIntegrity
Freeze(accountID string, now time.Time) (HoldoutMember, error)
Member(accountID string) (HoldoutMember, bool)
RequestAssignment(accountID, experimentID string, now time.Time) (Assignment, error)
Release(accountID string, now time.Time) error
ReportContamination(eventID, accountID, source string, now time.Time) (ContaminationEvent, error)
AddEvidence(eventID, evidence string) error
ConfirmContamination(eventID string, now time.Time) error
ExcludeContamination(eventID string) error
Metrics() HoldoutMetrics
CompleteReview() error
MergeAccounts(primary, secondary string, now time.Time) error
Events(accountID string) []ContaminationEvent

需要修好的行为：
1. 冻结按账户写入，冻结期固定九十天，记录冻结时刻、到期时刻与冻结规则版本；同一账户同一周期只有一条成员记录，重复冻结按幂等返回首次结果，不得新建第二条。
2. 实验分配请求先查留出名单，命中冻结或污染成员一律拒绝并返回 ErrHoldoutMember，不进入任何增量实验；非成员返回已分配结果。
3. 实验结束不释放留出成员，只有冻结到期后的 Release 才改变状态；到期前释放返回 ErrFreezeNotExpired，重复释放返回 ErrAlreadyReleased；释放留下成员状态变更与污染历史，不删除记录。
4. 释放只改成员状态，不删除成员记录；释放后账户可进入新实验，冻结周期与污染历史仍可按账户查询。
5. 污染上报只接受留出成员，未知账户返回 ErrMemberNotFound；事件号重复返回首次结果，同一事件号换账户上报返回 ErrEventConflict。
6. 污染确认需要两条互不相同的证据，证据不足返回 ErrEvidenceInsufficient，重复追加同一证据不得凑数；确认后成员仍留在留出组，状态为已污染，但不再计入对照指标。
7. 排除污染事件只关闭事件本身，成员保持冻结与对照资格；已确认事件不能再排除，已关闭事件不能再追加证据。
8. 指标口径固定：成员总数不因污染确认而减少，活跃成员包含污染成员，对照可用数等于活跃成员减污染成员；污染率等于已确认污染账户数除以成员总数。
9. 污染率超过一成时标记需要人工复核并拒绝新的冻结，CompleteReview 记录复核完成后才允许继续入组；复核期间旧成员状态与指标不变。
10. 账户合并后留出资格按合并后主账户继承，冻结到期时刻不变，污染记录随并；人工补偿触达必须登记污染事件，未登记的补偿在复核时标记为未知污染。
11. 实验结束、账户合并与人工补偿三条旁路都可能改动成员状态，实现必须分别给出确定口径：实验结束不释放，合并继承周期，补偿必须留污染痕迹。
12. 硬性约束：冻结周期九十天，污染确认需要两条独立证据，同一账户同一周期只有一条成员记录，重复冻结按幂等处理并按冻结规则版本固定，污染率超过一成触发人工复核；同一账户的冻结、分配、释放与污染确认必须串行并在同一临界区完成，成员分母不得因污染或实验结束而漂移。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
