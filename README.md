# batch55-go-app-warehouse-09 / warehouse_consignment_ownership

模块路径：`gsb/batch55-go-app-warehouse-09`
包名：`task`
实现文件：`warehouse_consignment_ownership.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-warehouse-09` 导入实现）

## 题面

月末寄售对账，实物在库六十、已出库三十，所有权账供应商持有六十、己方持有三十，两账合计都是九十；实盘只有五十五时，有人把五件差额直接冲了供应商持有，另一张退供单又把己方持有的三十一起退走。财务要求两本账、实盘差异与退供记录在同一天解释清楚。问题落在模块 `gsb/batch55-go-app-warehouse-09` 的文件 `warehouse_consignment_ownership.go`，包名 `task`，核心类型 `WarehouseConsignmentOwnership`。关键方法签名如下：
NewWarehouseConsignmentOwnership(cfg ConsignmentConfig) *WarehouseConsignmentOwnership
Config() ConsignmentConfig
SetNow(now time.Time)
ReceiveBatch(batchID, location, supplier string, qty int, receivedAt time.Time) error
Consume(supplier string, qty int) ([]string, error)
OpenTransfer(batchID string, qty int) (*TransferOrder, error)
ExecuteTransfer(orderID string) error
CompleteTransfer(orderID string) error
CancelTransfer(orderID string) error
SubmitStocktake(batchID string, counted int) (Variance, error)
AllocateVariance(batchID string, supplierPart, ownPart int) error
SettleVariance(batchID string, supplierPart, ownPart int) error
SubmitReturn(batchID string, qty int) (*ReturnOrder, error)
ClosePeriod() error
Physical(batchID string) (PhysicalPosition, bool)
Ownership(batchID string) (OwnershipPosition, bool)
TransferOrder(orderID string) (TransferOrder, bool)
TransferOrders() []TransferOrder
Variances() []Variance
Balanced(batchID string) (bool, error)

需要做到的行为：
1. ReceiveBatch 同时把数量记进实物在库与所有权供应商持有，两本账从收货起同量对齐。
2. Consume 按收货时刻先进先出选批，先校验可动用在库总量，足够才逐批开出待执行转移单；不足时整笔返回 ErrInsufficientStock，不留下半批订单。待执行订单只占数量，不改两本账。
3. 同一批次同一时刻只允许一张未完成的所有权转移单；已有未完成单时再次消耗整笔返回 ErrTransferInFlight，实物与所有权都不推进。
4. ExecuteTransfer 只对转移单执行第一段：实物在库转消耗中，配对供应商持有转转移中，两处数量相等。
5. CompleteTransfer 只对转移中订单执行第二段：消耗中转已出库，配对转移中转己方持有；重复执行或跳过第一段都返回 ErrOrderState。
6. SubmitStocktake 只调整实物在库量，实盘与账面的差额生成带符号待摊，状态为待摊；实物合计与所有权合计加待摊必须相等；盘亏为负、盘盈为正，符号要保留到分摊。
7. 盘盈差额没有来源批次可挂时，待摊先落在批次待摊栏，分摊时按供应商持有与己方持有的比例落账，不得直接增加任一侧所有权。
8. 存在未结待摊的期间 ClosePeriod 返回 ErrPendingVariance；AllocateVariance 或 SettleVariance 按差额分摊后待摊状态为已分摊，两账重新相等，ClosePeriod 才允许通过。
9. SubmitReturn 从实物在库与供应商持有同减，且不超过未消耗、未被转移单占用的数量；己方持有与转移中不可退供，超退整笔返回 ErrReturnExceedsHeld，成功后退供单置为已退供。
10. 同一供应商多批次可退时，退供按收货先后选批，收货先后相同再按剩余效期，不得只挑某一批把数量一次退空。
11. 盘点发生在所有权转移单执行中途时，待摊数量按实物扣减前的账面在库计算，转移单执行完成后再按新的在库量重算。

硬约束：同一批次恒有实物在库加消耗中加已出库等于供应商持有加转移中加己方持有加待摊，无待摊时两账总量必须相等；每笔消耗必须同批次同数量成对推进两账，同一批次同时只能有一张未完成转移单，盘点只改实物账，存在未结待摊的期间不得结账，退供只动供应商持有的未消耗部分；消耗选批、转移执行与退供提交必须按固定顺序串行，并发下不得出现同一批次同量被转移两次。交付前请把每个批次的实物三栏、所有权三栏、待摊与退供单并排核对：任何一栏对不上，先查是不是把盘点差额直接冲进了所有权，或把己方持有的数量退给了供应商。两本账合计与实盘差异必须能在一张表上说清，不能靠手工冲抵。

## 运行方式

```bash
go test ./...
```
