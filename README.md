# batch55-go-app-warehouse-03 / warehouse_serial_lifecycle

模块路径：`gsb/batch55-go-app-warehouse-03`
包名：`task`
实现文件：`warehouse_serial_lifecycle.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-warehouse-03` 导入实现）

## 题面

仓库交接班时，客服把一条投诉转给库管：客户退回来的序列号在系统里同时显示在 A、B 两个库位，A 库位的拣货员说货已经走了，B 库位的复核员说从来没收到；再查退货单，发现回库的序列号根本不是原出库凭据上的那一件。问题落在模块 `gsb/batch55-go-app-warehouse-03` 的 `warehouse_serial_lifecycle.go`，包名 `task`，类型 `WarehouseSerialLifecycle`，负责序列号身份、库位占用、移动配对与出库凭据。关键方法签名保持如下：

NewWarehouseSerialLifecycle(cfg WarehouseConfig) *WarehouseSerialLifecycle
Config() WarehouseConfig
SetNow(now time.Time)
RegisterSerial(serialNo, sku string) (SerialRecord, error)
BindLocation(serialNo, locationID string) (SerialRecord, error)
StartMove(serialNo, fromLocation, toLocation string) (MovePair, error)
ConfirmArrival(moveID string) (SerialRecord, error)
CancelMove(moveID string) (SerialRecord, error)
IssueReceipt(serialNo, customerID string) (OutboundReceipt, error)
SettleReceipt(receiptID string) (OutboundReceipt, error)
AcceptReturn(receiptID, serialNo string) (SerialRecord, error)
CompleteReturn(serialNo, locationID string, scrap bool) (SerialRecord, error)
SerialState(serialNo string) (SerialRecord, bool)
Trace(serialNo string) []TraceEntry
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 登记序列号要求序列号与 SKU 都非空，重复序列号返回 ErrSerialExists，空值返回 ErrInvalidSerial；登记后状态为已登记且没有库位，履历从序号 1 开始。
2. 绑定库位只接受已登记且没有有效占用的序列号，库位容量按配置硬顶；成功后状态为在库并记录库位。已有库位再绑定返回 ErrSerialOccupied，库位已满返回 ErrLocationFull，在途序列号返回 ErrSerialInTransit。
3. 发起移动要求序列号在出发库位在库、出发与到达库位不同、到达库位仍有容量；生成一个已离开的移动配对，序列号转为在途且清空库位，出发端与到达端对这个序列号都不可再分配。同一序列号已有未闭合配对时返回 ErrMoveInProgress。
4. 确认到达只接受未闭合配对，配对转为已到达，序列号回到在库并归属到达库位，出发库位释放；履历追加一条带两端与配对号的记录。
5. 撤销移动只接受未闭合配对，配对转为已撤销，序列号回到出发库位且恢复在库；重复撤销或在撤销后确认到达都返回 ErrMoveNotOpen。
6. 签发凭据要求序列号在库且没有未闭合移动，凭据保存签发时的 SKU、库位与客户快照，序列号转为已出库并清空库位；已出库或退货在检的序列号再签发返回 ErrSerialNotInStock。
7. 核销只作用于已签发凭据，核销后状态为已核销；重复核销返回 ErrReceiptState；只有已核销凭据才能受理退货，未核销凭据退货返回 ErrReceiptNotSettled。
8. 受理退货必须引用原出库凭据且序列号与凭据一致，不存在返回 ErrReceiptNotFound，不一致返回 ErrReceiptMismatch，已退过返回 ErrReceiptReturned；受理后序列号转退货在检，凭据转已退货。部分退货按新凭据另立，不改写原凭据数量。
9. 退货在检期间禁止再次出库，再签发返回 ErrSerialNotInStock；CompleteReturn 可把序列号退回指定库位恢复在库，或标记报废；返修后重新入库沿用原序列号，不另发新号。
10. 跨仓调拨时，在途序列号不属于出发仓也不属于到达仓，库位占用只统计在库序列号，履历同时保留配对两端，供交接班核对。
11. 履历只追加不修改，序号从 1 连续递增，查询返回独立副本；出库凭据保留签发时字段快照，后续库位或 SKU 变化不影响旧凭据。
12. 快照保存序列号、库位占用、移动配对、凭据与履历，恢复后状态、占用与配对闭合情况一致；载荷损坏返回 ErrBadSnapshot 且不破坏现有账。硬性约束：同一序列号同刻最多一个有效库位占用，在途两端都不可分配；单库位占用不超过配置容量；退货回库必须引用原凭据；所有占用与配对变更在同一临界区完成，并发发起移动只能成功一个。整理一张序列号履历样例，标出移动配对的两端与退货引用的原凭据号，供交接班核对。

## 运行方式

```bash
go test ./...
```
