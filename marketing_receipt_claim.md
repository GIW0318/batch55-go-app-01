# 购物小票申领口径

## 申领字段说明

| 字段 | 含义 | 口径 |
| --- | --- | --- |
| `ClaimID` | 申领单号 | 由 `claim-` 加完整指纹生成，同一指纹复用同一单号 |
| `AccountID` | 提交账号 | 仅记录首次提交账号，不参与去重判断 |
| `Fingerprint` | 小票身份指纹 | 见下节，是唯一申领索引 |
| `Status` | 申领状态 | `submitted`、`parsing`、`pending_review`、`approved`、`rejected`、`voided` |
| `NeedsManualReview` | 人工复核标记 | 商品行数超过 `MaxReceiptLines`，或申领量达到 `MaxClaims` 后，转为人工复核 |
| `Reviewed` | 复核完成标记 | 只有 `pending_review` 可置为 `true`；批准前必须为 `true` |
| `Duplicate` | 重复提交标记 | 仅出现在重复提交的返回副本上；原申领状态和字段不被覆盖 |
| `RejectReason` | 拒绝原因 | 拒绝时保留，拒绝和作废都不会生成奖励 |
| `Lines` | 小票商品行 | 保持小票行序、SKU 和数量；商品匹配仅覆盖目录单价 |
| `TotalCents` | 小票合计（分） | 每行 `数量 × 单价分` 之和 |
| `CreatedAt` | 首次受理时刻 | 后续重复账号提交不会改写 |

状态按 `submitted -> parsing -> pending_review -> approved` 或
`pending_review -> rejected/voided` 单向推进。对外提交完成后状态为
`pending_review`；`approved`、`rejected`、`voided` 均为终态。未知单号返回
`ErrClaimNotFound`。作废仅允许从 `pending_review` 发起。

## 指纹口径

指纹由以下五个业务字段共同构成，缺一不可：

1. 商户号 `MerchantID`
2. 门店号 `StoreID`
3. 终端号 `TerminalID`
4. 票号 `TicketNo`
5. 购买时刻 `PurchasedAt`，统一转为 UTC 后按纳秒精度格式化

实现使用 SHA-256，并对每个字段增加 8 字节长度前缀后再哈希，避免字段拼接歧义。
因此同一身份稳定得到同一指纹；任一业务字段变化都会改变指纹。商户在不同门店使用
相同票号时，由于 `StoreID` 不同，不会被视为重复小票。

## 复核记录样例

以一张 12.00 元、商品行数超限的小票为例：

```json
{
  "claim_id": "claim-<fingerprint>",
  "status_before": "pending_review",
  "needs_manual_review": true,
  "reviewed": true,
  "review_result": "pending_approval",
  "status_after_review": "pending_review",
  "status_after_approve": "approved",
  "reward": {
    "claim_id": "claim-<fingerprint>",
    "amount_cents": 60,
    "status": "pending"
  }
}
```

复核动作写入 `Reviewed=true`，不直接发放奖励；批准后状态变为 `approved`，并按
小票合计的 5% 向下取整生成 `pending` 奖励记录。奖励由外部发放中心负责额度扣减，
本模块不持有、不预留、不释放库存。同一申领并发批准只产生一条奖励记录。

## 快照口径

快照保存窗口配置、全部申领、状态、复核标记、拒绝原因、商品行和奖励记录。恢复在
完整校验通过后一次性替换内存状态；反序列化或校验失败时保持原状态不变。重复提交
在恢复后仍通过指纹返回原申领单。
