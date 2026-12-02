# batch55-go-app-marketing-09

## 题面

客服后台连续收到同一张小票的重复申领工单：顾客用两个账号上传同一张购物小票，两次都被受理，奖励发了两份；另一头，商户在两家门店用了相同的票号，系统却把后一张小票当成重复拒收。客服主管把两张工单和一张商户对账单并排贴在白板上，要求本周给出统一口径。问题落在模块 `gsb/batch55-go-app-marketing-09` 的文件 `marketing_receipt_claim.go`，包名 `task`，核心类型 `MarketingReceiptClaim`。它把购物小票的申领、解析、商品匹配、复核与奖励发放串成一条链，身份指纹和购买窗口是同一条链上的两道闸。关键方法签名：
NewMarketingReceiptClaim(startDate, endDate, storeTZ string) (*MarketingReceiptClaim, error)
SubmitReceipt(accountID, raw string) (ReceiptClaim, error)
Parse(raw string) (Receipt, error)
MatchItems(receipt Receipt, catalog map[string]int64) ([]ReceiptLine, error)
Review(claimID string) (ReceiptClaim, error)
Approve(claimID string) (RewardGrant, error)
Reject(claimID, reason string) error
Void(claimID string) error
ClaimStatus(claimID string) (ClaimState, error)
Fingerprint(identity ReceiptIdentity) string
ExportSnapshot() ([]byte, error)
RestoreSnapshot(data []byte) error

需要修好的行为：
1. 小票文本首行为商户、门店、终端、票号与购买时刻，用竖线分隔，购买时刻格式为 2006-01-02T15:04:05；其后每行是 SKU、数量与单价分，合计必须等于各行金额之和，格式错误返回 ErrInvalidReceipt。
2. 小票身份由商户、门店、终端、票号与购买时刻共同构成，指纹对相同身份稳定，任一字段变化都必须得到不同指纹，商户跨门店复用票号不构成重复。
3. 购买日期按门店时区解释；早于开始日或晚于结束日返回 ErrOutsideWindow，且不产生申领单。
4. 申领状态依次为已提交、解析中、待复核、已通过、已拒绝、已作废；状态只能单向推进，已通过或已拒绝之后不得再回到待复核；未知单号返回 ErrClaimNotFound。
5. 同一指纹重复提交返回原申领单并把 Duplicate 置为真，同一指纹只能存在一份申领；不同账号提交同一指纹同样如此。
6. 单张小票商品行数超过上限时仍受理，但标记为需人工复核，不得直接进入可通过状态。
7. 商品匹配按 SKU 取目录单价覆盖小票单价，目录中找不到 SKU 返回 ErrUnknownSKU；匹配结果按小票行顺序返回，数量与 SKU 保持原样，只用于计算奖励。
8. 复核通过后才允许批准；未复核直接批准返回 ErrReviewRequired，批准后重复批准返回 ErrAlreadyDecided。
9. 奖励按小票合计的百分之五计算并向下取整，批准时生成一条待发放记录，由外部发放中心扣减额度；本模块不持有库存。
10. 拒绝只把申领置为已拒绝并保留原因，不生成奖励；作废只允许发生在待复核申领上，同样不生成奖励，也不释放任何库存。
11. 复核、批准、拒绝、作废在同一把锁内完成，同一申领并发批准只能产生一条奖励记录，查询与快照读取不得看到半更新状态。
12. 快照保存申领、状态、复核标记与奖励记录，恢复后已通过申领仍为已通过且奖励只保留一条，重复指纹仍返回原单；恢复前内容要么整体替换要么保持不变。硬约束：同一指纹的提交串行处理，并发重复提交也只能落一份申领；申领量与商品行数都有硬上限，超限转人工复核而不是直接通过；本模块不预留库存，拒绝与作废都不得触碰库存。交付一份申领字段说明、指纹口径和复核记录样例，本地测试跑通即可。

## 运行方式

```bash
go test ./... -count=1
```

模块路径为 `gsb/batch55-go-app-marketing-09`，根目录实现包名为 `task`，测试位于 `tests` 目录。

申领字段、指纹口径与复核记录样例见 [`marketing_receipt_claim.md`](marketing_receipt_claim.md)。
