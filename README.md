# API 调用方配额包的预占、结算与到期回收

## 模块

模块路径 `gsb/batch55-go-app-integration-05`，包名 `task`，实现文件 `integration_quota_pack_ledger.go`，核心类型 `IntegrationQuotaPackLedger`。

## 题面

月底接口用量对账会上，财务把调用明细和配额包余额并排投影：一批调用在包到期后仍然扣到了已过期包的额度，另一批调用的预占在失败后没有回到原包，可扣减流水里却出现了两条记录；同一个调用方手里两个包到期时刻不同，新调用却先扣了到期更晚的那个。请在模块 `gsb/batch55-go-app-integration-05` 的 `integration_quota_pack_ledger.go` 中实现 `IntegrationQuotaPackLedger`，把包余额、预占余额与扣减流水分开记账。对账组要求把预占、结算、释放和到期回收四段账对齐到同一条调用链上，并说明跨包扣减为什么按到期先后走。

公开入口如下：`NewIntegrationQuotaPackLedger(reservationTTL time.Duration) *IntegrationQuotaPackLedger`、`CreditPack(packID, clientID string, units int64, expiresAt time.Time) error`、`AvailableUnits(clientID string, at time.Time) (int64, error)`、`Reserve(callID, clientID string, declared int64, at time.Time) (Reservation, error)`、`Settle(callID string, actual int64, at time.Time) (Settlement, error)`、`Release(callID string, at time.Time) error`、`ReapTimedOut(at time.Time) ([]string, error)`、`ExpirePacks(at time.Time) ([]string, error)`、`Ledger(clientID string) ([]LedgerEntry, error)`、`PackBalance(packID string) (PackBalance, error)`、`Reservation(callID string) (Reservation, error)`、`PackStatus(packID string) (PackStatus, error)`、`Snapshot() ([]byte, error)`、`Restore(data []byte) error`。

1. 配额包入账时记录调用方、单元数与到期时刻，包初始为生效；同一包号只能入账一次，包号、调用方与到期时刻都要校验，非正单元数拒绝。
2. 可用额度只统计未过期且仍生效的包，等于单元数减已用再减已预占；过期包立即退出可用额度，未用部分作废。
3. 调用按声明单元预占，预占按包到期时刻升序取量；额度不足时整笔拒绝，不产生部分预占。
4. 结算按实际单元多退少补：实际小于声明时退回差额，实际大于声明时从剩余可用包补扣；补扣不足时整笔结算拒绝，原预占保持不变；同一调用重复结算幂等，只保留一条扣减记录。
5. 调用失败释放预占，额度回到原包，扣减流水只保留一条释放记录，不重复记账。
6. 预占超过保留时长自动释放，释放后原包额度可再次被预占；未超时的预占不受扫描影响。
7. 过期包不得新增预占；扫描后包状态转为已过期，已预占的调用仍可按原归属结算，过期扫描可重复执行，已过期包不重复计数。
8. 跨包扣减按到期时刻升序，先耗尽最早到期的包，再使用后面的包。
9. 调用结算晚于原包到期时，仍按预占归属从原包结算，不把额度改记到新包。
10. 同一调用同时命中多个包时，按到期顺序拆成多条扣减明细，结算时合并为一次调用结果。
11. 包余额与预占余额分列，任何查询都不得把预占量算进可用量；释放与结算后两个余额同时回正。
12. 导出快照包含包、预占、结算与流水；恢复后可用额度、预占归属与流水顺序保持一致。

硬约束：预占与结算对同一调用只记一次，重复结算或重复释放幂等；过期包不得新增预占，未用额度作废；扣减严格按包到期时刻升序。预占、结算、释放、到期扫描对同一调用方串行，查询可用额度与流水的并发读只能看到完整旧账或完整新账；快照恢复后未结算的预占仍挂在原包上，超时扫描不会误伤刚恢复的预占；流水按记录顺序返回，同一调用的扣减与释放不得拆成两条。

对账口径表要能逐包回答单元数、已用量、预占量与作废量，每个包的到期时刻单列一栏；预占超时与跨包顺序的核对结论写在表后。

## 运行方式

```bash
cd batch55-go-app-integration-05
go test ./... -count=1
```

## 对账口径表

`PackBalance(packID)` 按包返回以下列，可直接作为逐包对账明细：

| 列 | 字段 | 口径 |
| --- | --- | --- |
| 包号 | `PackID` | 唯一配额包编号 |
| 调用方 | `ClientID` | 包归属调用方 |
| 单元数 | `Units` | 入账总额度 |
| 已用量 | `Used` | 已结算的实际扣减 |
| 预占量 | `Reserved` | 尚未结算或释放的持有量 |
| 可用量 | `Available` | 生效且未到期时的 `Units - Used - Reserved`；过期包为 0 |
| 作废量 | `Voided` | 过期包中未使用且未预占的额度；预占释放后转入作废量 |
| 到期时刻 | `ExpiresAt` | 包的独立到期列 |
| 状态 | `Status` | `active`、`exhausted` 或 `expired` |

核对结论：

- 预占超时：`ReapTimedOut(at)` 只回收 `ExpiresAt <= at` 的未结算预占；额度回到原包，过期包的回包额度进入作废量，且只保留一条 `released` 流水。
- 跨包顺序：预占、超额结算和跨包扣减都按 `ExpiresAt` 升序取量，到期相同时按包号稳定排序；先耗尽最早到期包，避免临期额度被后续包“遮挡”而浪费。
