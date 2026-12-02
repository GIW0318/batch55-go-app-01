# batch55-go-app-integration-01 / integration_install_scope_consent

模块路径：`gsb/batch55-go-app-integration-01`
包名：`task`
实现文件：`integration_install_scope_consent.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-integration-01` 导入实现）

## 题面

应用市场周三升级了日历插件的权限清单：管理员在租户后台看到安装仍显示已生效，凭据里却多出一个谁也没审过的通讯录范围；另一边，运营把写权限收窄之后，十分钟前签发的旧凭据仍能写入。更糟的是，有租户点了拒绝新增范围，整个安装被一并删除，旧范围的自动化任务全部停摆。权限评审要求把范围集版本、安装同意和凭据解析拆开说明，新增范围未同意前只能按旧范围签发，收窄立即生效。问题落在模块 gsb/batch55-go-app-integration-01 的 integration_install_scope_consent.go，包名 task，类型 IntegrationInstallScopeConsent，负责范围集发布、安装登记、范围差异、同意或拒绝、凭据签发与收窄。关键方法签名保持如下：

NewIntegrationInstallScopeConsent() *IntegrationInstallScopeConsent
PublishScopeSet(version int, scopes []string) (ScopeSet, error)
RegisterInstall(installID, appID, tenantID string, version int) (Install, error)
Install(installID string) (Install, bool)
ScopeDiff(installID string) (ScopeDiff, error)
Consent(installID string) error
Reject(installID string) error
IssueCredential(installID string) (Credential, error)
ResolveCredential(credentialID string) (Credential, error)
NarrowScopes(installID string, scopes []string) error
UpgradeInstall(installID string, newVersion int) error
Uninstall(installID string) error
Credentials(installID string) []Credential

需要修好的行为：
1. 范围集版本只追加：版本号非正返回 ErrInvalidScopeSet，重复或回退返回 ErrScopeSetVersion；范围列表为空、含空白项或同版本重复范围返回 ErrInvalidScope，发布后的范围集不可修改。
2. 安装登记只接受已发布的范围集版本，未知版本返回 ErrScopeSetNotFound；安装标识、应用标识或租户标识空白返回 ErrInvalidInstall，重复安装返回 ErrInstallExists；新安装处于已生效状态并继承该版本全部范围。
3. 升级到含新增范围的新版本后，安装转待重同意，新增范围进入待同意列表，差异接口以当前已生效版本的范围集为基准逐项给出新增、移除与未变范围；升级到相同或更低版本返回 ErrInvalidUpgrade。
4. 待重同意期间签发凭据只能携带旧范围，新增范围绝不进入凭据；待同意项不能因为再次签发、查询或同意以外的操作被悄悄授予。
5. 同意把待同意范围并入已授予范围，安装回到已生效，新签发凭据可携带全部范围；同意前已经签发的旧凭据不被自动扩大；重复同意幂等，无待同意项时返回 nil 且已授予范围不变。
6. 拒绝只清空待同意项并保留原安装与旧范围，安装状态为已拒绝但不得删除；拒绝后签发的凭据仍只携带旧范围，旧范围功能继续可用。
7. 范围收窄立即从已授予范围移除，既有凭据在解析时同步降级，返回结果标记降级且不再包含被收窄范围；收窄未授予范围返回 ErrScopeNotGranted，空收窄返回 ErrInvalidScope。
8. 升级同时包含新增与移除时，移除立即生效并使既有凭据降级，新增只进待同意；同意后新增才可用，拒绝则保持移除后的旧范围。
9. 卸载后安装状态为已卸载，签发新凭据与解析既有凭据都返回 ErrInstallUninstalled；卸载不得把安装记录删除，重复卸载保持幂等。
10. 凭据按安装逐一列出，签发顺序稳定；解析未知凭据返回 ErrCredentialNotFound，解析结果以解析当时安装的有效范围为准，不返回签发时的快照。
11. 同一应用被多个租户安装且只有部分租户重同意时，各安装的待同意项必须互不影响；应用回滚到旧版本时，已产生的待同意项按什么口径处理，这两处要在实现中给出确定策略，不能让一个租户的同意替另一个租户放行新范围。
12. 硬性约束：新增范围未同意前不得签发，范围收窄立即生效，拒绝新增范围保留旧安装；同一安装的同意、拒绝、升级与收窄必须串行并在同一临界区完成，范围集版本只追加，待同意项有到期上限，超过上限按拒绝处理并保留旧安装。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
