# batch55-go-app-org-03 / org_position_headcount_ledger

模块路径：`gsb/batch55-go-app-org-03`
包名：`task`
实现文件：`org_position_headcount_ledger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-org-03` 导入实现）

## 题面

季度编制对账会上，HRBP 把两张部门余额表并排投影：A 部门批准 10 个编制、在岗 10 人，表格却仍显示可招 2 人；B 部门刚给候选人发出录用通知，同一个岗位又被另一名招聘专员锁了一次。财务追问余额口径，现场没有人能说清批准、在岗与锁定招聘三者是怎么相减的。问题落在模块 `gsb/batch55-go-app-org-03` 的 `org_position_headcount_ledger.go`，包名 `task`，类型 `OrgPositionHeadcountLedger`，负责编制计划、岗位开闭、名额锁定、录用占编与跨部门调动。关键方法签名保持如下：

NewOrgPositionHeadcountLedger() *OrgPositionHeadcountLedger
SetNow(now time.Time)
PublishPlan(planID, departmentID string, approved int) (HeadcountPlan, error)
CurrentPlan(departmentID string) (HeadcountPlan, bool)
CreatePosition(positionID, departmentID, title string) (Position, error)
OpenPosition(positionID string) (Position, error)
ClosePosition(positionID string) (Position, error)
LockHeadcount(positionID, candidateID string, ttl time.Duration) (HeadcountLock, error)
ReleaseLock(lockID string) (HeadcountLock, error)
Hire(positionID, lockID, employeeID string) (Position, error)
ReleasePosition(positionID string) (Position, error)
StartTransfer(sourcePositionID, targetPositionID, employeeID string) (Transfer, error)
CommitTransfer(transferID string) (Transfer, error)
CancelTransfer(transferID string) (Transfer, error)
Balance(departmentID string) DepartmentBalance
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 发布编制计划要求计划标识与部门标识非空、批准数不小于零，部门版本号从 1 递增；当前计划按最新版本计算余额，负数或空标识返回 ErrInvalidPlan。
2. 创建岗位要求部门已有当前计划，岗位标识全局唯一，新岗位停在计划中并记录当时的计划版本；无计划返回 ErrPlanNotFound，重复岗位返回 ErrPositionExists。
3. 开放岗位只接受计划中状态，开放后可被锁定；重复开放返回 ErrPositionState，已关闭岗位也不能再开放。
4. 锁定名额只接受开放且无在岗的岗位，锁定必须带正的绝对有效期；同一岗位已有有效锁定时返回 ErrHeadcountUnavailable，部门剩余名额为零时返回 ErrHeadcountExhausted。
5. 锁定到期按绝对时刻判断，余额不再统计过期锁定，录用过期锁定返回 ErrLockExpired；过期本身不产生在岗，也不永久占用名额。
6. 录用要求锁定有效、岗位仍开放、员工标识非空，录用后在岗加一、锁定减一，岗位转已占用并记录员工；已录用或已释放的锁定再录用返回 ErrLockState。
7. 释放岗位只接受已占用岗位，释放后在岗减一并回到开放状态；重复释放返回 ErrPositionState，释放不存在的岗位返回 ErrPositionNotFound。
8. 关闭岗位前必须无在岗且无有效锁定，有在岗返回 ErrPositionOccupied，有有效锁定返回 ErrPositionLocked；关闭后余额不再包含该岗位，重复关闭返回 ErrPositionState。
9. 跨部门调动先检查源岗位由该员工占用、目标岗位开放且属于另一部门、目标部门仍有剩余名额；启动调动只锁目标名额，源岗位在生效前继续占编。
10. 调动生效时目标岗位转为已占用、源岗位释放并转开放，目标锁定减一、目标在岗加一、源在岗减一，两个部门余额守恒；重复生效返回 ErrTransferState，不存在的调动返回 ErrTransferNotFound。
11. 调动生效前可以撤销，撤销只释放目标锁定，源部门在岗保持不变；编制计划下调到低于当前在岗数时，余额如实显示差额，不抹平也不自动清退在岗。
12. Occupants 返回部门在岗清单，Balance 返回计划版本、批准、在岗、锁定与剩余；快照保存计划、岗位、锁定与调动，恢复后余额与调动状态一致，载荷损坏返回 ErrBadSnapshot 且不破坏现有账。硬性约束：部门在岗加锁定不得超过批准编制；录用与调动都先锁目标名额再释放来源名额，两步都不可透支；锁定带绝对过期；关闭岗位前必须无在岗且无锁定；所有占编与释放操作在同一临界区完成，并发锁定同一岗位只能成功一个。最后交一张两部门守恒差额表，批准、在岗、锁定、剩余四栏逐项对账，差额为零才算结清。

## 运行方式

```bash
go test ./...
```
