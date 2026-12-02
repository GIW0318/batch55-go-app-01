# batch55-go-app-project-04 / project_resource_day_ledger

模块路径：`gsb/batch55-go-app-project-04`
包名：`task`
实现文件：`project_resource_day_ledger.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-project-04` 导入实现）

## 题面

排班复盘会上，设备管理员把一条跨三天的预约摊在三张日格子上：第二天已经画满，整条预约却仍然处在待确认，系统没有给出任何拦截；更奇怪的是，另一条占用释放之后，只有第一天的负载回落到零，后两天一直挂着一份占用。问题落在模块 `gsb/batch55-go-app-project-04` 的 `project_resource_day_ledger.go`，包名 `task`，核心类型 `ProjectResourceDayLedger`。它维护资源日历的按日容量账。关键方法签名保持如下：
NewProjectResourceDayLedger(cfg LedgerConfig) *ProjectResourceDayLedger
Config() LedgerConfig
SetNow(now time.Time)
RegisterResource(spec ResourceSpec) (ResourceInfo, error)
QueryResource(resourceID string) (ResourceInfo, bool)
SetDayCapacity(resourceID, day string, capacity int) (DayCapacity, error)
QueryDayLoad(resourceID, day string) (DayLoad, error)
SubmitRequest(req OccupationRequest) (Occupation, error)
Confirm(requestID string) (Occupation, error)
Release(requestID string) (ReleaseResult, error)
RequestStatus(requestID string) (Occupation, bool)
RejectionReason(requestID string) (Rejection, bool)
Calendar(resourceID, fromDay, toDay string) ([]DayLoad, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 登记资源校验标识、时区偏移与默认日容量；空白标识或超出允许范围的偏移返回 ErrInvalidResource，负的默认日容量返回 ErrInvalidCapacity，重复登记返回 ErrResourceExists。
2. 设置日容量只允许已登记资源与合法日期，日期非法返回 ErrInvalidDay，负容量返回 ErrInvalidCapacity，未知资源返回 ErrResourceNotFound；未单独设置的日期沿用默认日容量。
3. 提交占用只声明资源、起止时刻与每日份额；空白请求号或未知资源分别返回 ErrInvalidRequest 与 ErrResourceNotFound，结束不晚于开始返回 ErrInvalidWindow，份额小于一返回 ErrInvalidUnits。
4. 拆分由模块完成：按资源注册时的时区偏移确定日界，起止区间覆盖到的每一个本地日都计入，不足一天按一天计，结束恰在日界上不把该日算入；跨时区资源各按自己的日界归属。
5. 查询某日负载同时给出已确认合计、当前容量与是否超容量；容量下调后不再上调时，已有占用继续计入并允许暂时超过容量。
6. 确认前逐日校验“已确认日负载加本次份额不超过日容量”，任一天不足就返回 ErrDayCapacityExceeded 并整单拒绝，不做部分确认；拒绝原因记录具体日期、所需份额与当日余量。
7. 被拒绝的请求再次确认返回 ErrRequestRejected，也不能释放；待确认请求直接释放返回 ErrRequestNotConfirmed，重复释放按幂等处理。
8. 同一资源日的容量判定与写入在同一临界区完成；两个并发确认争同一天时只能有一个成功，另一个整单失败且不留下任何一天的占用。
9. 同一请求号重复提交按幂等边界处理，返回原占用或明确冲突，不生成第二份逐日份额。
10. 释放按确认时记录的逐日份额逐日归还，三天请求就归还三天；重复释放不再扣减，日负载不得出现负数。
11. 容量下调或再次上调只影响之后的确认；查询负载能同时看到已确认合计与当前容量，释放后超容量标记随之消失；容量记录按资源与日期分开保存，默认值与覆盖值不混用。
12. 快照保存资源、日容量覆盖、逐日负载、请求拆分与状态；恢复后按同一口径重算，损坏载荷返回 ErrBadSnapshot 且现有账目不变。硬约束：逐日校验与写入原子完成，整单拒绝不落半天账；拆分覆盖每一天且不足一天按一天；快照恢复要么全成要么全不成。
验收以三天的日容量账为准：把一条跨三天请求的逐日份额、确认结果与释放回补打印出来，再补一组两个并发确认争同一天的记录；账面对不上就说明拆分或临界区还有缺口。

## 运行方式

```bash
go test ./...
```
