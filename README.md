# batch55-go-app-org-08

## 题面

新同事入职日当天，账号已经建好，门禁卡却没有开，邮箱也没激活；补办时运维发现前置的账号任务失败了，后面的门禁任务却照样执行，还把失败原因记到了培训任务上。问题落在模块 `gsb/batch55-go-app-org-08` 的 `org_onboarding_package.go`，类型是 `OrgOnboardingPackage`。它负责入职包实例、依赖任务执行、生效日门控与取消回滚，入口保持下列签名：
`NewOrgOnboardingPackage() *OrgOnboardingPackage`
`CreatePackage(packageID, personID string, effectiveAt time.Time) (Package, error)`
`AddTask(packageID, taskID string, dependsOn []string, reversible bool) error`
`DeclareGrant(packageID, taskID, grantKey string) error`
`ExecuteTask(packageID, taskID string, fail bool) (OnboardingTask, error)`
`Activate(packageID string, at time.Time) (ActivationResult, error)`
`Cancel(packageID string) (CancelReport, error)`
`Package(packageID string) (Package, bool)`
`Grants(packageID string) []Grant`

入职包不是任务清单的简单集合。任务之间有硬前置，前置失败只能阻断依赖它的那条支路，不能把整包停掉；访问授权也不能跟着任务成功一起放出，必须等到入职日那一刻统一激活。取消时还要分清哪些动作能回滚、哪些只能开回收单，不能把已经建好的账号当成没发生过。

具体行为：
1. 创建入职包后状态为已创建，登记任务后进入准备中；任务按依赖计算层级，依赖不存在或成环时拒绝。
2. 任务执行前检查全部前置任务成功；前置未成功时任务转被阻断，错误记在该任务上，不记到无关分支。
3. 前置失败只阻断下游，独立分支继续执行并可以成功。
4. 所有任务成功后包进入待生效；访问授权在生效日之前一律待激活。
5. 生效日按绝对时刻判定；未到生效日调用激活返回 `ErrNotEffectiveYet`，授权保持不变。
6. 到生效日且任务全部成功才激活，授权从待激活转已激活，返回激活清单。
7. 取消只回滚标记为可逆且已成功的任务；不可逆任务进入回收清单，已激活授权转已撤销。
8. 取消后包状态为已取消，任务不能再执行，回滚报告保留可查。
9. 入职日被推迟而部分任务已完成时，已完成任务保持成功，授权仍待激活，等待新的生效时刻。
10. 同一人员同一生效日重复提交入职包返回原实例，不新建任务、不重复声明授权。
11. 重复声明同一授权标识返回 `ErrGrantExists`，任务重复返回 `ErrTaskExists`，包不存在返回 `ErrPackageNotFound`，任务被阻断返回 `ErrTaskBlocked`。

硬约束：同一入职包的任务执行、授权激活与取消按包串行，激活与取消不能交错，读方看到的是完整授权清单，不能出现一半已激活一半待激活又被撤销；授权只在生效日激活，提前调用不能留下半激活状态，重复激活不重复发授权；单包任务数与授权条数有上限，超出拒绝，取消回滚按逆层级顺序进行，先回滚下游再回滚上游，已激活授权必须走撤销而不是直接删除。授权清单要能按人逐条解释，某条为什么没激活、为什么被撤销，都要能指回具体任务和生效时刻。回滚报告也不能只给数量，要列出任务标识与回收去向。

交付时本地 `go test ./...` 必须无失败，附一份入职包从创建、执行、激活到取消的状态流转说明，点明前置失败时哪些分支继续、哪些分支停下，以及取消后可逆任务与不可逆任务各自的去向。

## 运行方式

模块路径：`gsb/batch55-go-app-org-08`

包名：`task`

实现文件：`org_onboarding_package.go`

用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-org-08` 导入实现）

在题包根目录执行：

```bash
go test ./...
```

也可以先执行 `go build ./...` 与 `go vet ./...`。
