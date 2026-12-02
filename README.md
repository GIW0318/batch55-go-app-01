# batch55-go-app-org-09 / org_offboarding_revocation

模块路径：`gsb/batch55-go-app-org-09`
包名：`task`
实现文件：`org_offboarding_revocation.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-org-09` 导入实现）

## 题面

离职两周的员工仍能登录三个系统，值班记录按时间线摊开：主账号当天停了，项目组授权还在；一张回收确认超时后被系统当成已完成；隔离到期那天原持有者始终没有回话，访问却照旧。安全复核要求每一条回收都落到具体的人与具体的到期日。问题落在模块 `gsb/batch55-go-app-org-09` 的文件 `org_offboarding_revocation.go`，包名 `task`，核心类型 `OrgOffboardingRevocation`。关键方法签名如下：
NewOrgOffboardingRevocation(cfg OffboardingConfig) *OrgOffboardingRevocation
Config() OffboardingConfig
SetNow(now time.Time)
Initiate(employeeID string, entitlements []Entitlement, effectiveAt time.Time) (*OffboardingCase, error)
Expand(caseID string) ([]RevocationItem, error)
ConfirmRevoked(caseID, itemID, ownerID string) error
Escalate(caseID, itemID string) error
Reassign(caseID, itemID, ownerID string) error
Isolate(caseID, itemID string, until time.Time) error
ProcessIsolationExpiry() ([]string, error)
CheckClosure(caseID string) (ClosureCheck, error)
Close(caseID string) error
Grant(employeeID, entitlementID string) error
Case(caseID string) (OffboardingCase, bool)
ItemState(caseID, itemID string) (string, bool)

需要做到的行为：
1. Initiate 为每项权益展开一条回收项并指派系统持有者，回收项初始为待确认，离职单进入回收中；重复的权益标识返回 ErrDuplicateEntitlement，权益为空返回错误；离职单标识按员工生成，同一员工重复发起返回原单；回收项的指派时刻为离职生效时刻。
2. ConfirmRevoked 只接受当前指派持有者的确认，确认后回收项转已回收；非指派持有者确认返回 ErrWrongOwner，状态不变。
3. Escalate 只在确认超时后生效，提前调用返回 ErrNotDue；超时后回收项转已升级，而不是被当成已回收。
4. Reassign 把已升级回收项重新指派给新持有者并回到待确认，原持有者失去确认权，新持有者可再次确认。
5. Isolate 把无法回收的权益转入带到期日的隔离，到期日必须晚于当前时刻；过去时刻返回 ErrInvalidIsolation，回收项保持原状态；隔离期间只保留到期日前的审计窗口。
6. 隔离到期时无论原持有者是否回应，ProcessIsolationExpiry 都强制回收到期隔离项并返回回收项标识，已回收记录写明强制。
7. CheckClosure 要求每项已回收，或已隔离且带未来到期日；待确认与已升级都算缺口，返回缺口清单；结案检查不修改状态，缺口清单按回收项标识排列，已隔离项单列在 Isolated 字段，便于逐项追问。
8. Close 只在结案检查通过后把离职单置为已结案；存在缺口返回 ErrUnconfirmedItems，离职单保持回收中。
9. 离职生效后 Grant 拒绝该员工的新权益授予并返回 ErrEmployeeOffboarded；未发起离职的员工与未生效的授予照常通过。
10. 离职员工是某系统唯一管理员时，该项升级为系统级托管并保留缺口，不得因为确认人缺失而直接结案。
11. 法律保留要求保留部分访问记录时，相关回收项转入带保留标识的隔离，不按普通回收项删除或回收。
12. 同一离职单的确认、升级、重指派与隔离串行提交，重复确认只生效一次；结案后回收项不可再变，隔离到期处理只作用于已生效隔离。

硬约束：结案要求每项已回收或有隔离到期日，离职生效后拒绝新授予，隔离到期必须强制回收；确认超时、隔离到期日与权益条数都是硬上限，同一员工重复发起离职单返回原单；同一离职单的状态推进按固定顺序串行，确认超时按固定时限判定，隔离到期日与权益条数都有硬上限；重复确认、重复升级与结案后的任何变更都必须被拒绝，且不产生第二条历史。交付时按离职单时间线逐步核对：谁确认了哪一项、哪一项升级后重新指派、哪一项进了隔离、隔离到期有没有强制回收，缺一环就说明结案门槛被绕过了。每一项缺口都要能指回具体持有者与到期日。

## 运行方式

```bash
go test ./...
```
