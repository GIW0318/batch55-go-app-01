# 货损按损失项拆开核定与分录配对

## 题面

月度承运商索赔对账会上，财务把三张赔付单摊开：同一票货损被整单只扣了一次免赔额，拆成三个损失项后反而多赔了六百；另一张单子在合同换版后按新比例重算，已经在账上核销的金额被追溯改小；还有一笔赔付到账后库存损失又冲了一次，库存台账出现负数。问题落在模块 `gsb/batch55-go-app-warehouse-10` 的 `warehouse_loss_apportionment.go`，类型为 `WarehouseLossApportionment`，需要把整单口径改成逐项核定，并把合同版本、证据与分录配对钉在同一条链上。

对外入口保持以下签名：`NewWarehouseLossApportionment() *WarehouseLossApportionment`；`RegisterContractVersion(CarrierContractVersion) error`；`ActivateContract(carrierID string, version int, at time.Time) error`；`ContractAt(carrierID string, at time.Time) (CarrierContractVersion, error)`；`RegisterLossItem(LossItem) (LossItem, error)`；`SubmitEvidence(itemID string, evidence EvidenceItem) (EvidenceItem, error)`；`AcceptEvidence(itemID, evidenceID string) error`；`ReturnEvidence(itemID, evidenceID string) error`；`AssessItem(itemID string) (ApportionmentDetail, error)`；`CreatePaymentEntry(itemID string) (PaymentEntry, error)`；`CreateWriteOffEntry(itemID string) (WriteOffEntry, error)`；`PairAndPost(itemID string) (SettlementPair, error)`；`Apportionment(itemID string) (ApportionmentDetail, error)`；`PaymentLedger(carrierID string) ([]PaymentEntry, error)`。

需要落实的行为与边界：

1. 损失项独立登记、独立核定，不按整单合并；每一项有自己的损失金额、发生时刻与承运商，项与项之间互不抵扣。
2. 承运合同版本按草稿、已生效、被替代推进；同一承运商同一版本只能登记一次；责任比例限定在 0 到 100，超出范围时返回 `ErrInvalidRatio`。
3. 核定取损失发生时刻当时已生效的最新合同版本；合同换版只影响换版后发生的损失，不追溯已经核定的损失项；没有覆盖该时刻的已生效版本时返回 `ErrNoContractVersion`。
4. 可赔金额按损失金额乘责任比例再减该项免赔额计算，结果低于 0 取 0，高于该项赔付上限取上限；责任比例与免赔额只能逐项适用；承运份额即可赔金额，我方份额为损失金额减承运份额。
5. 证据逐项提交、接受或退回；未接受证据的损失项不得核定；证据被退回后必须重新提交并接受，项才能回到可核定。
6. 已核定项金额、合同版本与责任份额冻结；再次核定返回 `ErrAlreadyAssessed`，退回其证据返回 `ErrItemLocked`，已核定金额不变。
7. 同一损失项最多生成一条赔付分录和一条损失核销分录，重复生成返回 `ErrEntryExists`；分录只追加，不改库存数量。
8. 两条分录必须配对后才能入账；缺少任一条时 `PairAndPost` 返回 `ErrEntriesMissing`；入账后两条分录与配对记录都置为 posted。
9. 同一损失项只核销一次，重复入账返回 `ErrAlreadySettled`；库存损失冲减金额不得因重试而增加，赔付到账也不得二次冲减。
10. 按承运商导出赔付台账，只返回该承运商的分录；未核定的项不进入台账。
11. 部分包裹丢失时按件拆成多个损失项，每一项独立适用自己的免赔额与赔付上限，不共享整票额度。
12. 承运商拒赔后的内部责任转移不改写已核定金额；同一损失项跨合同版本发生时，以损失发生时刻的版本为准，不在版本之间拆分核算。

硬性约束：合同版本必须按损失发生时刻取快照，换版不得追溯已核定项；责任比例与免赔额只逐项适用，任何整单合并口径都视为错误；同一损失项最多一条核销分录和一条赔付分录且必须配对，重复请求只能返回既有结果；证据未接受的项不得核定，退回证据不得改变已核定金额；核定额、生成分录与配对入账按损失项串行，同一项并发操作只能产生一套分录与一次库存冲减。

完成后交付 `warehouse_loss_apportionment.go` 的完整实现与一次 `go test ./...` 记录，测试目录保持原样；核定与配对入账的并发场景自行补测，每个金额都要能从合同快照与损失项复算出来。

## 模块与运行方式

- 模块路径：`gsb/batch55-go-app-warehouse-10`
- 包名：`task`
- 实现文件：`warehouse_loss_apportionment.go`
- 测试目录：`tests/`，测试文件 `test_warehouse_loss_apportionment_test.go`

在模块根目录执行：

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```
