# batch55-go-app-marketing-02

## 题面

客服组在周一上午把三张促销码工单钉在同一块板上：第一张是未激活批次的码在门店核销成功，第二张是批次撤销后已经用过的码被一起作废，客户拿着小票来投诉，第三张是同一条码同时出现在两位合作方的分配单里。批次、分配单与核销记录原本各记各的账，出事后谁也说不清哪条码属于哪个批次、哪张分配单已经生效、撤销时该保留什么。请在模块 `gsb/batch55-go-app-marketing-02` 的 `marketing_promo_batch.go` 中补齐包 `task` 里的 `MarketingPromoBatch`，对外签名保持：`NewMarketingPromoBatch(int,int) *MarketingPromoBatch`、`CreateBatch(string,int) (PromoCodeBatch,error)`、`GenerateCodes(string,int) ([]string,error)`、`Allocate(string,string,string,[]string) (CodeAllocation,error)`、`ConfirmAllocation(string) (CodeAllocation,error)`、`Activate(string) error`、`Redeem(string,string,string) (Redemption,error)`、`Revoke(string) (RevokeResult,error)`、`Reconcile(string) (ReconcileReport,error)`。

需要修好的行为：
1. 建批次后为草稿态，批次标识不能为空，容量必须为正；生成码数不得超过容量，超限返回 ErrBatchCapacityExceeded，且这一次不产生任何码，也不得挪用同合作方已有批次的码段来凑数。
2. 码全局唯一并带批次归属，生成结果中不得出现重复；同一码只能出现在一条分配单里，重复分配返回 ErrDuplicateAllocation，另一条分配单保持待确认，已写入的分配不变。
3. 分配单创建后为待确认，确认后才生效并把码推进到可核销；分配量不得超过批次容量，单合作方累计分配量超过构造时的上限返回 ErrPartnerLimitExceeded，超限整单拒绝而不是部分写入。
4. 批次激活是码可核销的唯一前提；未激活批次调用 Redeem 返回 ErrBatchNotActive，码状态保持可核销不变，核销记录不得落账。
5. 核销只接受本批次且已分配给该合作方的码；跨批次调用返回 ErrCrossBatchCode，未分配或分配单尚未生效的码返回 ErrCodeNotAllocated，码状态和核销计数都不变。
6. 核销幂等键为码与订单组合：同码同订单重复提交返回第一次的核销快照且只计一次，同码换订单返回 ErrCodeAlreadyRedeemed；两个合作方同时提交同一码时只能有一个成功。
7. 撤销批次只作废未核销码，已核销码保留合作方、订单与批次快照；撤销结果分别给出作废数与保留清单，已作废码再核销返回 ErrCodeVoided，批次状态转已撤销。
8. 码泄露后的冻结按批次生效，只冻结泄露批次，同一合作方的其他批次仍可正常分配与核销；冻结不清空已核销快照，也不得把冻结范围扩大到整个合作方。
9. 合作方离线核销后才收到撤销指令时，补偿按先冻结新核销、再核对已核销快照、最后作废未核销码的顺序推进，不得先作废后对账；对账清单要能按码追到批次、分配单与订单。
10. 同一批次的分配与撤销串行执行，核销按码分片并行但同码互斥；Reconcile 返回的容量、生成、分配、核销、作废与未分配六项必须自洽，并发分配同一码只能有一个成功，另一个拿到明确拒绝。

硬性约束：码全局唯一并带批次校验；核销幂等键固定为码与订单；撤销只影响未核销码，已核销快照不可改写；单批次生成量与单合作方累计分配量都是硬上限，超限拒绝而不是共用码段。同一批次的分配与撤销在同一临界区完成，核销按码分片加锁，Reconcile 读取不得看到半次分配或半次核销。

交付源码、分配与核销记录，以及一份撤销对账口径说明。

## 运行方式

```bash
cd batch55-go-app-marketing-02
go test ./...
```

模块路径为 `gsb/batch55-go-app-marketing-02`，包名为 `task`，实现文件为 `marketing_promo_batch.go`。
