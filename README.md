# batch55-go-app-org-04 / org_sod_conflict_guard

模块路径：`gsb/batch55-go-app-org-04`
包名：`task`
实现文件：`org_sod_conflict_guard.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-org-04` 导入实现）

## 题面

审计问询函列出一名运维主管：他同时持有变更申请与变更审批两个角色，系统却显示“无冲突”，审批记录里还挂着一条已经过期的例外；另一名同事在批量授予后只拿到一半角色，冲突清单却空着。问题落在模块 `gsb/batch55-go-app-org-04` 的 `org_sod_conflict_guard.go`，包名 `task`，核心类型 `OrgSodConflictGuard`。它管理职责分离冲突矩阵与限时例外。关键方法签名保持如下：
NewOrgSodConflictGuard(cfg SodConfig) *OrgSodConflictGuard
Config() SodConfig
SetNow(now time.Time)
AddConflictPair(a, b string) error
RemoveConflictPair(a, b string) error
IsConflictPair(a, b string) bool
PrecheckGrant(holderID string, roles []string) (PrecheckResult, error)
GrantRoles(holderID string, roles []string) (GrantResult, error)
RevokeRoles(holderID string, roles []string) (RevokeResult, error)
RequestException(holderID, roleA, roleB, reason string, expiresAt time.Time) (SodException, error)
ApproveException(exceptionID, approver string) (SodException, error)
QueryException(exceptionID string) (SodException, bool)
SweepExpired() (int, error)
Conflicts(holderID string) ([]ConflictRecord, error)
ConflictList() ([]ConflictListItem, error)
HolderView(holderID string) (HolderView, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 冲突对按两个角色登记并双向生效，重复登记任一方向返回 ErrDuplicatePair；空白、同一角色或缺少角色都返回 ErrInvalidPair。
2. 移除冲突对同样双向生效，未登记的组合返回 ErrPairNotFound；移除后已有持有人的冲突状态立即按新矩阵重算。
3. 授予预检必须按“持有人现有角色加本批新增角色”的最终集合整体判断，不能只看新增角色；预检时持有人为空返回 ErrInvalidHolder，任一角色项为空返回 ErrInvalidRoles，最终集合命中冲突返回可解释的冲突清单。
4. 批量授予只要命中未覆盖冲突就整批进入冲突待决，不部分生效，已有角色保持不变，新增角色一个也不写入；结果回传已生效角色与被持有角色。
5. 冲突待决结果只列未被生效例外覆盖的组合；被例外覆盖的组合不计入冲突清单，但仍保留在预检明细里。
6. 例外申请绑定具体持有人与具体冲突对，必须带原因与绝对到期时刻；持有人为空返回 ErrInvalidHolder，到期时刻不晚于当前时刻或原因为空返回 ErrInvalidException，角色对不在矩阵里返回 ErrInvalidPair。
7. 例外审批要求审批人非空，只把待批例外激活；未审批的例外不能放行授予，审批后的例外可让该持有人该角色对通过预检。
8. 例外只覆盖它绑定的持有人与角色对，其他持有人或同持有人的其他冲突对仍按冲突处理。
9. 例外采用绝对到期，到期后由扫描置为已撤销并恢复冲突判定；例外不得续期，同一持有人同一冲突对只保留一条生效例外。
10. 角色移除后立即重算冲突状态与冲突清单，持有人视图同步反映剩余角色、生效例外和未覆盖冲突；视图中的角色、例外与冲突必须来自同一时刻的快照。
11. 全局冲突清单按持有人与角色对稳定排序；角色模板升级引入新的冲突组合时，已有持有人按升级后的矩阵重新判定。
12. 快照保存冲突矩阵、持有人角色、例外状态与到期时刻；恢复后已撤销例外不得复活，批量授予仍按最终集合预检，损坏载荷返回 ErrBadSnapshot 且现有内容不变。硬约束：批量授予按最终集合原子预检，冲突时整批不落；冲突对双向对称；例外绑定持有人与角色对且绝对到期；同一持有人同一冲突对最多一条生效例外。
交付前请打印一名持有人的完整视图：最终角色集合、命中的冲突对、生效例外的到期时刻，以及角色移除后的冲突清单；视图里还能看到已到期例外，就说明回收扫描没有接上。

## 运行方式

```bash
go test ./...
```
