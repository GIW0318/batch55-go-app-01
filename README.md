# 实名制活动票的持有人链与入场退款归属

## 模块

模块路径 `gsb/batch55-go-app-marketing-05`，包名 `task`，实现文件 `marketing_ticket_transfer.go`，核心类型 `MarketingTicketTransfer`。

## 题面

周五晚场的活动散场后，客服台同时收到两起投诉：一位观众说自己三天前就把票转给了朋友，闸机却仍允许原持有人入场；另一位观众退款到账后才发现，钱退给了最早的购票人，而票早已转手两次。运营翻出票务记录，发现转让申请只要提交就被当成已转出，受让方的实名核验结果没有人复核；已入场的票还能被再次挂出转让；退款也没有先清理未完成的转让申请。请在模块 `gsb/batch55-go-app-marketing-05` 的 `marketing_ticket_transfer.go` 中实现 `MarketingTicketTransfer`，以不可变的持有人链作为唯一事实源。运营要求把每一手转让、核验结果和退款去向都落到链上，任何时点都能回答票现在归谁、谁有权入场、钱该退给谁。

公开入口如下：`NewMarketingTicketTransfer(eventTicketLimit, maxTransfersPerTicket int) *MarketingTicketTransfer`、`IssueTicket(ticketID, eventID, holderID string, at time.Time) error`、`SetTransferWindow(eventID string, start, end time.Time) error`、`StartTransfer(ticketID, fromHolderID, toHolderID string, at time.Time) (string, error)`、`VerifyTransferee(ticketID, requestID string, passed bool, at time.Time) error`、`CommitTransfer(ticketID, requestID string, at time.Time) error`、`Admit(ticketID, holderID string, at time.Time) error`、`Refund(ticketID, holderID string, at time.Time) (RefundResult, error)`、`HolderChain(ticketID string) ([]HolderLink, error)`、`Status(ticketID string) (TicketStatus, error)`、`PendingTransfers(ticketID string) ([]TransferRequest, error)`、`CancelEvent(eventID string, at time.Time) (int, error)`。

1. 出票即登记首个持有人，持有人链只追加不删除，历史链节转为只读，链节记录取得时刻、来源与对应转让单号；票初始为已售，只有当前持有人可以发起转让。
2. 转让窗口按活动配置，窗口外登记一律拒绝；窗口内重复提交同一张票的转让，只保留一个待核验申请。
3. 受让方必须完成实名核验，核验通过前持有人不变更、原持有人仍可入场；核验拒绝时票回到可转让状态，链上不新增链节。
4. 核验通过后提交转让，旧链节失效、新链节生效，票转已转让；转让次数达到上限后拒绝新的转让。
5. 入场只认当前持有人，非当前持有人一律拒绝；已入场、已退款或已作废的票不可再转让。
6. 退款只退当前持有人；退款前先撤销该票全部未完成转让申请，并回报撤销条数。
7. 已入场票申请退款要先拒绝；已退款票再次退款或入场都要拒绝。
8. 单活动出票量有硬上限，超限拒绝出票且不影响已出票的记录，作废票不释放名额。
9. 多手转让后，原持有人申请退款时先按当前持有人判定拦截，不得触碰当前持有人的退款权利。
10. 活动取消时，未完成转让申请随票一并撤销，已入场与已退款的票不重复处理。
11. 实名核验失败后再次申请受冷却约束，冷却内重复提交只返回拒绝，不生成新申请。
12. 转让登记、核验、提交、入场与退款串行执行；查询持有人链与待办转让时不得看到半切换状态。

硬约束：当前持有人唯一且必须是通过实名核验的受让方，链上任何时刻只有一个生效链节；入场与退款都只读取当前链节。转让申请、核验结果与持有人切换必须落在同一次登记里，失败时链、状态和待办申请一起回滚。单票转让次数与单活动票量都是硬顶，超限只拒绝当次请求。持有人链快照必须能完整恢复，恢复后的当前持有人、转让次数与待办申请与中断前一致。查询持有人链与退款结果时按链节顺序返回，旧链接不得被覆盖。

最后交回实现、完整的持有人链导出与一张状态转移表；表里要能逐手回答票归谁、核验是否通过、退款为何落到这个人。

## 运行方式

```bash
cd batch55-go-app-marketing-05
go test ./... -count=1
```
