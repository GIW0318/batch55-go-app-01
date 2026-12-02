# batch55-go-app-privacy-07 / privacy_retention_migration

模块路径：`gsb/batch55-go-app-privacy-07`
包名：`task`
实现文件：`privacy_retention_migration.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-privacy-07` 导入实现）

## 题面

合规审计把保留策略的版本对照表翻到第三页，指着一组对不上的数字：某类数据的保留期从三年改成两年，迁移清单却把没改过的类也一起列了进去；执行到一半，法务刚冻结的两个对象被改到了新到期日；更严重的是迁移进行中又发布了新版本，旧计划还在继续吸收对象，旧代际的对象也被改了到期日。审计把版本、计划与对象三份材料逐条对齐，发现口径从一开始就没有分开。到期扫描与法律保留冻结由既有的 59539 retention_hold_controller 负责，本模块只做差异、计划冻结与代际推进。审计意见只有一句：差异、冻结与代际三本账必须分开记。问题落在模块 gsb/batch55-go-app-privacy-07 的 privacy_retention_migration.go，包名 task，类型 PrivacyRetentionMigration。关键方法签名如下：

PublishPolicy(version int, rules []RetentionRule, at time.Time) error
Policy(version int) (RetentionPolicy, bool)
LatestPolicy() (RetentionPolicy, bool)
AddObject(obj DataObject) error
ObjectState(objectID string) (DataObject, bool)
Diff(fromVersion, toVersion int) ([]ClassDiff, error)
CreatePlan(fromVersion, toVersion int, at time.Time) (string, error)
FreezePlan(planID string, at time.Time) error
StartPlan(planID string) error
ExecutePlan(planID string, at time.Time) (MigrationResult, error)
VoidPlan(planID, reason string) error
PlanInfo(planID string) (MigrationPlan, bool)

需要修好的行为：
1. 策略版本号必须递增发布，重复版本或倒序版本拒绝；发布后旧版本转已替代，最新版本立即生效。
2. 差异清单逐类比较保留月数与计算依据，变化的类标记为已变化，未变化的类也列在清单里但标记未变化。
3. 迁移计划只把到期日实际发生变化的对象纳入成员，未变化类的对象不进入；成员按对象标识稳定排序。
4. 计划成员冻结后不可增删，冻结只允许一次；冻结前可以补成员，冻结后补成员拒绝。
5. 执行前计划必须从冻结转执行；草稿、已完成、已作废的计划不能执行；作废只能在完成前进行。
6. 执行按成员逐个迁移，把对象策略版本与到期日更新到目标版本，迁移清单与跳过清单分别可查。
7. 法律保留对象在执行时跳过并保留原策略与原到期日，不因计划目标版本而改写到期日。
8. 执行中发布新策略时当前计划转旧代际只读，只读计划不能执行，也不能再加入成员或修改到期日。
9. 旧计划转旧代际后，新计划只按新旧两个版本的差异建立成员，不回头吸收旧代际已经处理过的对象。
10. 迁移中途对象被新的法律保留命中时，该对象停在原策略与原到期日，后续同名计划不得再次改写它。
11. 两个版本的保留期数字相同但计算依据从创建日换成关闭日时，按对象实际到期日判断是否纳入，而不是只比数字。
12. 策略版本会连续迭代，每次发布形成独立的发布批次与迁移记录，历史批次、计划与对象状态分别留存，审计时可以按批次、计划与对象逐条核对发布与迁移的先后关系。

硬性约束：只有到期日变化的对象进入迁移清单；法律保留对象跳过并留在旧策略；计划冻结后成员集合不变；执行中发布新策略使当前计划转旧代际只读；迁移按对象版本幂等，重复执行不产生二次改写；计划代际单调递增，不允许回退到旧代际继续执行。快照导出要能恢复策略版本、对象状态、计划成员与代际计数。交付时给出差异清单、冻结计划与代际台账各一份。

## 运行方式

```bash
go test ./...
```
