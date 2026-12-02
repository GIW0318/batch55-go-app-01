# batch55-go-app-procure-02 / procure_rfq_awarder

模块路径：`gsb/batch55-go-app-procure-02`
包名：`task`
实现文件：`procure_rfq_awarder.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-procure-02` 导入实现）

## 题面

<!-- prompt-start -->
季度审计抽到一张网络设备询价单，采购员把截止前五分钟的屏幕截图和截止后的比价表钉在同一页：截图上只有自家一条报价，比价表却按行列出四家供应商的最低价；另一张单子里，同一个供应商在同一行改了三次价，授标时用的却是第一次的金额；还有一行被先后点给两家供应商，系统都回了成功。审计问得很直接：密封边界、版本替换和按行授标到底谁先谁后。问题落在模块 gsb/batch55-go-app-procure-02 的 procure_rfq_awarder.go，包名 task，类型 ProcureRfqAwarder，负责询价单、密封报价版本、截止开封与按行授标。关键方法签名如下：

NewProcureRfqAwarder() *ProcureRfqAwarder
CreateRfq(rfqID, title string, lines []RfqLine, deadline time.Time) (RfqView, error)
OpenRfq(rfqID string) (RfqView, error)
InviteSuppliers(rfqID string, suppliers []string) error
SubmitBid(rfqID, supplier, lineID string, amount int64, at time.Time) (BidView, error)
ModifyBid(rfqID, supplier, lineID string, amount int64, at time.Time) (BidView, error)
CloseRfq(rfqID string, at time.Time) (RfqView, error)
OpenComparison(rfqID string) ([]LineComparison, error)
AwardLine(rfqID, lineID, supplier string, at time.Time) (AwardRecord, error)
CancelRfq(rfqID string) error
SupplierBids(rfqID, supplier string) ([]BidView, error)
BidHistory(rfqID, supplier, lineID string) ([]BidView, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要做到的行为：
1. 建询价单先落在草稿态，行标识必须唯一且至少一行，截止时刻必须晚于建单时刻；重复单号返回 ErrRfqExists，空行或重复行返回 ErrInvalidLine。
2. 询价单从草稿切到开放后只允许邀请供应商；邀请只在草稿或开放态进行，供应商去重，总数最多 50 家，超过返回 ErrSupplierLimit。
3. 只有被邀请的供应商能报价，报价必须在开放态、截止时刻之前、金额为正；首条报价版本为一，其余供应商看不到。
4. 同一供应商同一行再次报价走修改入口，生成新版本并把旧版本标记为已替代，只有最新版本参与后续比较，历史版本按序可查。
5. 截止前供应商查询只返回自己的最新报价，不返回其他供应商的价格、也不返回排名；查询别家返回 ErrSupplierNotInvited。
6. 截止动作把开放态转为已截止；已截止后再提交或修改报价不再进入有效版本，统一按迟到处理。
7. 迟到报价返回 ErrBidLate，同时进入迟到清单，可在截止后查询，但不进入比价表，也不影响已经开封的结果。
8. 开封比较只在已截止或已授标后可用，未截止返回 ErrRfqNotClosed；比价按行独立排序，先按金额升序，金额相同按供应商标识升序。
9. 每行授标独立进行，供应商必须在该行有有效报价，授标记录行、供应商、金额与版本；一行只能有一个胜出供应商，全部行授完才转为已授标。
10. 同一行重复授给同一供应商返回首次授标记录，不新增第二条；授给第二家返回 ErrLineAlreadyAwarded，已授标行不能再改。
11. 取消只允许在未授标前进行，草稿、开放、已截止都能取消；取消后报价、开封与授标都返回 ErrRfqCancelled，已存在的迟到清单保留。
12. 导出与恢复保留询价单、全部报价版本、迟到清单与授标记录；恢复后比价和授标结果可继续查询，损坏载荷返回 ErrBadSnapshot。截止后供应商提出撤回只做登记备注，不改变已开封的比价与授标结果；授标之后该行报价版本不再接受任何修改。

硬约束：截止前查询不返回他方价格与排名；同一供应商同一行只保留最新版本；截止后不接受新报价；每行授标唯一且重复授标返回首次结果；供应商上限 50 家；密封状态与授标状态在同一临界区推进，导出与恢复不出现半份授标。

请交付 procure_rfq_awarder.go 的实现、截止前后查询对照、按行排序依据，以及恢复后的授标回查记录。
<!-- prompt-end -->

## 运行方式

```bash
cd batch55-go-app-procure-02
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
