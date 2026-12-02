# 角色合并时的持有人迁移、冲突重检与旧角色退役

## 题面

权限审计报告里，两个相似角色的合并被标成高风险：合并预检时两名持有人在新角色下会同时拿到审批与写入，仍被批量迁移；另一名持有人已经进入滞留名单，旧角色却被切到只读并准备退役；退役检查只看了缓存计数，旧角色上还挂着三个人。问题落在模块 `gsb/batch55-go-app-org-10` 的 `org_role_consolidation_migrator.go`，类型为 `OrgRoleConsolidationMigrator`，需要把预检、迁移、只读与退役做成一条能逐人复盘的合并链。

对外入口保持以下签名：`NewOrgRoleConsolidationMigrator() *OrgRoleConsolidationMigrator`；`RegisterRole(RoleDefinition) error`；`AddExclusionGroup(ExclusionGroup) error`；`RegisterHolder(HolderBinding) error`；`CreatePlan(sourceRoleID, targetRoleID string, excludes []string) (ConsolidationPlan, error)`；`PreviewUnion(planID string) ([]string, error)`；`HolderDiff(planID string) (HolderDiff, error)`；`RecheckConflicts(planID string) (HolderDiff, error)`；`RegisterExemption(planID, holderID, reason string) error`；`Migrate(planID string) (MigrationResult, error)`；`SetReadOnly(planID string) (int, error)`；`GrantRole(holderID, roleID string) error`；`RetireOldRole(planID string) (RetireResult, error)`；`PermissionsOf(holderID string) ([]string, error)`。

需要落实的行为与边界：

1. 合并后的权限集合为两个角色的权限并集减去显式排除；预览结果按名称排序、去重，排除项不得出现在结果里；预览不修改角色本身，也不写入合并单之外的状态；同一角色标识重复登记返回 `ErrRoleExists`，源或目标角色不存在返回 `ErrRoleNotFound`。
2. 合并单按草稿、预检中、可迁移、已合并推进；未完成冲突重检的合并单不能迁移，非法推进返回 `ErrPlanState`。
3. 冲突重检按持有人迁移后的完整权限集合与互斥组判定；只有本次迁移新引入互斥组合的持有人进入滞留名单。
4. 冲突持有人不得迁移，其角色绑定与权限集合保持原样；预检与迁移结果中的滞留名单必须一致；滞留持有人仍保留原有操作能力，不因合并单降权。
5. 无冲突持有人一次性迁移：旧角色绑定移除、新角色绑定生效；同一持有人重复迁移不得产生第二条新角色绑定。
6. 例外登记只接受本合并单旧角色下的持有人；登记后该持有人不迁移并进入例外名单，未知持有人返回 `ErrHolderNotInPlan`。
7. 旧角色切入只读后拒绝任何新授予并返回 `ErrRoleReadOnly`，提示改授新角色；SetReadOnly 的返回值是旧角色剩余持有人数；向新角色授予照常成功。
8. 退役要求旧角色处于只读且持有人为零；仍有持有人时返回 `ErrHoldersRemain` 与滞留名单，旧角色保持只读。
9. 合并单版本随预检、迁移、只读与退役递增；基于旧版本发起的迁移或退役一律拒绝，不能出现半套迁移；版本不一致时先重检再重试，不允许跳过版本。
10. 同一持有人同时持有两个待合并角色时，迁移后只保留一条新角色绑定，不重复计人，也不因重复持有本身产生冲突。
11. 只读切换时仍有未完成的迁移批次，未完成批次整体转为滞留，不再继续迁移，退役必须等滞留清零后重试。
12. 角色按启用、只读、已退役推进；退役后授予返回 `ErrRoleRetired`；中止的合并单不再允许迁移，重新合并必须新建合并单。

硬性约束：合并后的权限集合只能是两角色并集减去显式排除，不得保留任一角色的私有权限；冲突持有人不得迁移，冲突判定必须逐人可解释；旧角色退役要求持有人为零且只读期不接受新授予；迁移与退役按合并单版本串行，同一版本只能完成一次迁移，读取权限集合时不得看到新旧绑定并存；例外与滞留都计入旧角色持有人数，只有迁移成功才减人。

完成后交付 `org_role_consolidation_migrator.go` 的完整实现和一次 `go test ./...` 记录，测试目录不得改动；迁移与退役的并发批次自行补测，每个冲突结论都要能追溯到具体权限与互斥组。

## 模块与运行方式

- 模块路径：`gsb/batch55-go-app-org-10`
- 包名：`task`
- 实现文件：`org_role_consolidation_migrator.go`
- 测试目录：`tests/`，测试文件 `test_org_role_consolidation_migrator_test.go`

在模块根目录执行：

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```
