# batch55-go-app-warehouse-06

## 题面

月台交接班的看板上还留着上周三的两行记录：一行写“到货一百、需求八十，剩余二十也装走了”，另一行写“窗口关了还在收配对”。两行都不是库存数量的问题，而是配对账没有封口。问题落在模块 `gsb/batch55-go-app-warehouse-06` 的文件 `warehouse_crossdock_pairing.go`，包名 `task`，核心类型 `WarehouseCrossdockPairing`。它维护到货行、出库需求、配对记录与月台位，关键方法如下：
NewWarehouseCrossdockPairing(cfg CrossdockConfig) *WarehouseCrossdockPairing
RegisterArrival(arrivalID, sku string, qty int) (ArrivalLine, error)
RegisterDemand(demandID, sku string, qty int) (DemandLine, error)
SubmitPairing(arrivalID, demandID string, qty int) (PairingRecord, error)
CancelPairing(pairingID string) (PairingRecord, error)
ConfirmLoaded(pairingID string) (PairingRecord, error)
CloseWindow(arrivalID string) (WindowCloseResult, error)
PutawayTasks(arrivalID string) []PutawayTask
ArrivalOf(arrivalID string) (ArrivalLine, bool)
DemandOf(demandID string) (DemandLine, bool)
PairingsFor(arrivalID string) []PairingRecord
DockOccupancy() []DockState
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 登记到货要求标识、货品编码非空且数量为正，重复标识返回 ErrArrivalExists；月台位从 1 开始顺序编号，新到货占用编号最小的空闲月台并进入已到月台态，全部月台被占返回 ErrDockBusy。
2. 登记出库需求要求标识、货品编码非空且数量为正，重复标识返回 ErrDemandExists，新需求为开放态，可先于到货登记。
3. 提交配对要求到货与需求都存在、货品编码一致、数量为正且窗口未关闭；同一到货行已配对数量加本次不得超过到货数量，需求侧同样不得超量，超出返回 ErrOverPair，任何一侧失败都不落配对记录。
4. 配对成功只写配对账并生成越库流转，不改变库存账面；到货行按已配对数量转部分配对或全部配对，需求行按累计配对数转部分满足或已满足。
5. 撤销配对只允许在窗口关闭前且配对仍为已配对，撤销后配对转已撤销，只回补需求侧数量，到货行已配对数量保持不变，所以同一批货不能被重复配出。
6. 已装车配对不可撤销，撤销请求返回 ErrPairingState；装车确认只允许已配对记录，成功后配对转已装车并累计需求已装数量。
7. 月台位按到货单占用和释放，同一到货行的全部配对都装车后才释放月台；仍有已配对未装车的记录时月台保持占用。
8. 关闭配对窗口是单向动作，关闭时未配对数量等于到货数量减已配对数量；大于零就整批生成一条转上架任务并把到货单转已转上架，等于零直接把到货单转已完成。
9. 窗口关闭后提交配对一律返回 ErrWindowClosed，重复关闭同样返回 ErrWindowClosed，已生成的转上架任务不得追加、拆分或改写数量。
10. 同一出库行由多个到货行部分满足时，装车顺序按配对建立顺序排列，后建立的配对不得插队。
11. 到货发生破损需要替换已配对数量时，原配对保留原数量和原状态，只能对另一条到货行新建配对补足，不得就地改数。
12. 快照保存到货行、需求行、配对记录、转上架任务与月台占用，恢复后同一到货行的已配对数量、窗口状态与月台占用保持一致；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
硬约束：同一到货行已配对数量不得超过到货数量，这条上限在配对提交与并发提交时都成立；窗口关闭是单向的，关闭后没有第二条入口能改写配对账；月台占用与释放按到货单计，不能因单条配对装车就把整单月台释放；配对、撤销、装车与关窗按到货行版本串行。交付前把每个到货行的到货量、已配对数、未配对数、转上架量和月台状态并排列出，数字对不上就说明配对账还在直接改库存或把撤销当成回补到货量。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-warehouse-06`，包名 `task`，源码文件 `warehouse_crossdock_pairing.go`，测试位于 `tests/test_warehouse_crossdock_pairing_test.go`。只使用标准库。
