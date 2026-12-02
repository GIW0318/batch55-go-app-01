# batch55-go-app-org-01 / org_role_template_instantiator

模块路径：`gsb/batch55-go-app-org-01`
包名：`task`
实现文件：`org_role_template_instantiator.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-org-01` 导入实现）

## 题面

权限审计在季度抽查里翻到一张三栏表：模板版本、实例现值、本地覆盖。表上有一行写着模板已删除成本价查看，实例却仍保留该权限，负责人栏空着；另一行模板新增导出权限，实例升级后没拿到；同一个实例在批量升级里点过一次，修订号连跳两格，权限只改了一半。请在模块 `gsb/batch55-go-app-org-01` 的文件 `org_role_template_instantiator.go` 里实现包名 `task`、核心类型 `OrgRoleTemplateInstantiator` 的角色模板实例化账。

关键方法签名：
NewOrgRoleTemplateInstantiator(cfg RoleTemplateConfig) *OrgRoleTemplateInstantiator
Config() RoleTemplateConfig
SetNow(now time.Time)
PublishTemplate(templateID string, permissions []string) (TemplateVersion, error)
GetTemplate(templateID string, version int) (TemplateVersion, bool)
ListTemplateVersions(templateID string) []TemplateVersion
Instantiate(templateID string, version int, instanceID, owner string) (RoleInstance, error)
SetOverride(instanceID, permission string, granted bool) (RoleInstance, error)
ClearOverride(instanceID, permission string) (RoleInstance, error)
PreviewUpgrade(instanceID string, targetVersion int) (UpgradePreview, error)
ApplyUpgrade(instanceID string, targetVersion, expectedRevision int) (UpgradeResult, error)
BatchApply(instanceIDs []string, targetVersion int) (BatchUpgradeResult, error)
GetInstance(instanceID string) (RoleInstance, bool)
ListGaps(instanceID string) []UpgradeGap
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 模板版本只追加不修改：发布要求模板标识非空、权限列表非空，权限去重后排序，版本号从一递增，旧版本转 superseded，已发布版本不能再改。
2. 实例化绑定一个已发布版本，复制该版本权限为实例现值，本地覆盖为空，修订号从一始；实例重复返回 ErrInstanceExists，版本不存在返回 ErrTemplateVersion，实例数到顶返回 ErrInstanceLimit。
3. 本地覆盖按权限逐项登记，覆盖值可为授予或拒绝；设置后实例现值跟随覆盖值，修订号递增，状态转 has_override。清空覆盖时该项回落到当前已应用模板的值，并移除覆盖标记。
4. 升级预览输出三栏差异：模板目标值、实例现值、是否本地覆盖；未被覆盖的差异标为 add 或 remove，未变的标为 unchanged，被覆盖的标为 keep_override。
5. 所有本地覆盖项都进入升级缺口清单，缺口带权限、实例现值、原因与负责人；覆盖项本身的值不因新模板改变。
6. 模板目标版本删除了某个仍被本地覆盖的权限时，整次升级阻断：预览返回 Blocked，阻断原因写在差异表上，并列出所有阻断项及负责人；阻断时不得应用任何其他差异。
7. 应用升级先校验期望修订号，不一致返回 ErrVersionConflict；目标版本必须高于实例已应用版本，否则返回 ErrVersionOrder；两项校验通过后按模板快照逐权限比对。
8. 单实例升级原子完成：未被覆盖的权限按目标模板增删，被覆盖的权限保持原值，应用版本与修订号一起更新，缺口清单随实例保存；Applied 只列实际增删，失败不得留下半新实例。
9. 同一实例的升级请求串行执行；两个并发请求携带同一期望修订号时只能一个成功，另一个返回 ErrVersionConflict，实例最终停在新版本且修订号只加一；预览后模板再发新版时，应用仍按指定目标版本执行。
10. 批量升级按实例逐个完成，每个实例要么整体升级要么保持原样；被阻断的实例列入 Blocked 并带负责人，其余实例正常应用，不得因为一个实例失败而回滚已完成的实例。
11. 已应用版本高于或等于目标版本时不得降级；模板删除普通权限（未被覆盖）时实例现值随之删除，模板新增权限时实例获得该权限。
12. 快照保存模板版本、实例现值、覆盖与缺口，恢复后已应用版本、修订号和覆盖保持不变；损坏载荷返回 ErrBadSnapshot 且现有实例不受影响。

硬约束：本地覆盖项永不被模板升级改写；单实例升级原子完成；模板删除被覆盖权限必须阻断并列负责人；同一实例的升级按修订号串行。交付前请把一张被阻断的三栏差异表补全：模板删了哪项、实例为何还留着、负责人是谁，三栏与阻断清单必须逐行一致；同一被删权限在多个实例被覆盖时按实例逐条列出，不合并成一条。
## 运行方式

```bash
go test ./...
```
