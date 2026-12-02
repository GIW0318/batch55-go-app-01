# batch55-go-app-org-06

## 题面

季度权限复核抽到一张越权工单：员工调岗已生效一周，新旧岗位的合同库都能打开，两边都显示已授权。复核记录里只有已完成状态，找不到逐系统回收回执。问题落在模块 `gsb/batch55-go-app-org-06` 的文件 `org_transfer_access_rebaseline.go`，包名 `task`，核心类型 `OrgTransferAccessRebaseline`。它维护岗位基线版本、调岗单、权益差集与回执，关键方法如下：
NewOrgTransferAccessRebaseline(cfg OrgConfig) *OrgTransferAccessRebaseline
PublishBaseline(positionID, version string, entitlements []BaselineEntitlement) error
AssignPosition(employeeID, positionID string) error
RegisterTransfer(transferID, employeeID, fromPosition, toPosition string, effectiveAt time.Time) (TransferOrder, error)
PreviewDifference(transferID string) (AccessDiff, error)
BindException(transferID, entitlementID, ownerID string, until time.Time) (ExceptionGrant, error)
ApplyTransfer(transferID string, at time.Time) (ApplyResult, error)
RecordReceipt(transferID, entitlementID, system string, ok bool, at time.Time) (RevokeReceipt, error)
RevokeTransfer(transferID string, at time.Time) error
TransferOf(transferID string) (TransferOrder, bool)
ExceptionsOf(transferID string) []ExceptionGrant
EntitlementsOf(employeeID string) []EntitlementGrant
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 岗位基线按位置和版本追加，版本重复返回 ErrBaselineVersionConflict，位置或版本为空、权益标识为空或重复都返回 ErrInvalidInput，已发布版本只读。
2. 员工当前权益由 AssignPosition 按岗位最新基线初始化，同一权益只保留一条。
3. 登记调岗要求单号、员工、新旧岗位非空且新旧不同，两侧基线都必须存在，否则返回 ErrBaselineNotFound；登记生成草稿后进入待生效，并冻结两侧版本。
4. 差集预览只读：旧基线专有权益列入回收，新基线专有权益列入授予，两侧同标识权益列入保留；同一标识不得同时出现在回收与授予。
5. 例外承接只允许在待生效阶段登记，权益必须落在回收集合内，责任人不能为空，保留截止须晚于生效且在最长保留期内，否则拒绝。
6. 生效时刻之前调用生效入口返回 ErrEffectiveTooEarly，调岗单保持待生效，权益与回执不变；撤销调岗只允许在待生效阶段，撤销后调岗单转已撤销且不改动权益，其他状态撤销返回 ErrTransferState。
7. 到达生效时刻后进入生效中：旧基线专有权益逐项生成待回收项，新基线专有权益先不授予；共同权益不重复授予；同一调岗重复调用生效入口只推进不重复生成。
8. 回执按权益与系统逐项登记：成功回执移除该旧权益并记为已回收，失败回执保留该旧权益并记录失败；权益不在回收集合、系统不匹配或调岗单尚未进入生效中都返回 ErrReceiptUnknown。
9. 所有非例外回收项都收到回执后才进入授予阶段：全部成功则授予新权益并把调岗单转已生效；只要有一项失败，仍授予新权益但调岗单停留在生效中，旧失败项与新权益同时存在，形成双重权限等待补偿，不得标记完成。
10. 例外权益不进入回收清单，也不要求回收回执，生效完成后仍以例外来源保留在员工身上；没有责任人的例外不得保留，必须回到回收清单。
11. 生效日恰逢岗位基线发布新版本时，调岗单仍按登记时冻结的版本求差，不改写回收或授予集合。
12. 员工在生效前已提交但未决的访问申请按提交时的旧岗位基线判定，不因调岗自动改判。
硬约束：旧基线专有权益在完成前必须全部有回执；例外必须有责任人且保留期有硬上限；撤销只能在生效前；生效入口、回执登记与授予必须在同一临界区完成。快照保存基线版本、调岗单、差集、例外与回执，恢复后待回收项与已回收项一致，载荷损坏返回 ErrBadSnapshot 且现有内容不变。交付前把一张调岗单的逐项权益处置表打印出来：旧基线专有、新基线授予、共同保留、例外承接各一列，逐系统回执状态单列；没有回执的旧权益不得出现在已完成行。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-org-06`，包名 `task`，源码文件 `org_transfer_access_rebaseline.go`，测试位于 `tests/test_org_transfer_access_rebaseline_test.go`。只使用标准库。

## 处置表打印

修复后可用标准库命令复现一张调岗单的逐项权益处置表（旧基线专有、新基线授予、共同保留、例外承接四列，逐系统回执状态单列，并给出完成判定）：

```bash
go run ./cmd/disposition_report
```

输出样例保存在 `artifacts/disposition_report.md`。样例同时包含成功回收与失败回执（双重权限等待补偿），用于核对“没有回执的旧权益不得出现在已完成行”。
