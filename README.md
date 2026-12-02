# 紧急采购的事后追认与到期反转

## 题面

季度对账会上，财务把三张紧急采购单并排投影：第一张只有一行暂定批准，仓库却已经收了四次货；第二张在追认窗口最后两小时补了正式审批，通过后仍被挂在例外清单里；第三张窗口过期三天，系统没有把它推进到待撤销，收货还在继续，处置同学点下反转时，已入库的两台设备也被一起冲掉。采购部坚持紧急单先保交付，财务坚持审批不能缺，结果两边各记一套账。请在模块 `gsb/batch55-go-app-procure-08` 的 `procure_emergency_ratification.go` 修复 `ProcureEmergencyRatification`。

接口保持如下：`NewProcureEmergencyRatification() *ProcureEmergencyRatification`；`CreateProvisional(key, sku string, quantity int, at time.Time) (*EmergencyOrder, error)`；`Order(orderID string, at time.Time) error`；`Receive(orderID string, quantity int, at time.Time) error`；`SubmitRatification(orderID, actor string, at time.Time) (*Ratification, error)`；`ApproveRatification(orderID, approver string, at time.Time) error`；`RejectRatification(orderID, reason string, at time.Time) (*Reversal, error)`；`ExpireScan(now time.Time) ([]string, error)`；`StartReversal(orderID, reason string, at time.Time) (*Reversal, error)`；`OrderState(orderID string) (OrderState, error)`；`RatificationState(orderID string) (RatificationState, error)`；`QuantitySummary(orderID string) (ordered, received, reversed int, err error)`；`Snapshot() Snapshot`；`Restore(Snapshot) error`。

需要做到：

1. CreateProvisional 以业务键创建暂定批准采购单，窗口固定四十八小时、从暂定批准时刻起算；同一业务键重复创建返回同一张单，不新增第二张。
2. 暂定批准期间允许下单和收货，单据全程标记为待追认，收货数量累计到单据上，但不得越过订购数量。
3. 窗口内提交正式审批；一张采购单只有一条追认记录，重复提交返回首次记录，不生成第二张采购单。
4. 追认批准后，采购单转为普通采购单，追认记录为已批准，后续收货按普通单继续登记。
5. 追认被拒后立即执行反转，未收货数量归零，已收货数量进入例外账，采购单进入已反转终态。
6. 到期扫描在窗口未到时不得改动单据；到期后只把单据推进到待撤销并阻断新的收货，不自动反转；重复扫描幂等，只返回本次新推进的单号，扫描本身不改动已收货数量和例外账。
7. 待撤销状态下追认一律拒绝，返回 ErrRatificationWindow；该状态下新的收货返回 ErrReceiptBlocked，已收货数量保持不变。
8. 反转必须由处置动作 StartReversal 触发，只冲销未收货数量；重复反转返回首次结果，反转数量与例外账都不再变化。
9. 已反转为终态，下单、收货、提交追认和再次扫描都返回 ErrInvalidOrderState，不得改变状态或数量。
10. 窗口内已经发生部分收货的紧急单，追认仍按同一张单受理，不另开采购单；追认被拒时按第 5 条执行，已经发生的收货不因追认被撤销。
11. 已反转采购单的例外账由处置人调用 DisposeException 登记处置结论，未登记处置的条目保持可见，处置动作不改变已反转状态。
12. 追认窗口按四十八小时硬性计算，到期扫描与反转都必须幂等；窗口内提交和批准走同一张追认记录，不得因为调用次数改变结果。

公开面还包括 `OrderCount() int`、`Ratifications() []Ratification`、`ExceptionLedger() []ExceptionEntry` 与 `DisposeException(orderID, resolution string, at time.Time) error`。硬约束：同一业务键的创建和同一采购单的追认写入必须串行，并发创建同一业务键只能得到一张采购单；Snapshot 与 Restore 要还原采购单状态、追认记录、反转数量与例外账；窗口到期只推进状态，反转只由处置动作触发。交付以采购单状态、追认记录条数、三类数量和例外账明细为准，财务口径不需要跟着改。

## 模块与运行

- 模块路径：`gsb/batch55-go-app-procure-08`
- 包名：`task`
- 实现文件：`procure_emergency_ratification.go`
- 测试文件：`tests/test_procure_emergency_ratification_test.go`

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
