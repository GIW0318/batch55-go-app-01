# batch55-go-app-marketing-10

## 题面

展会第二天的客服台上摆着一张复现单：同一名观众用同一张胸牌在同一个展台来回扫了三次，后台出现三条线索，销售拿到名单后挨个打了两遍电话；另一张单子更麻烦，客户上午在展台前签了同意，下午在现场平板里撤回，晚上导出的批次里仍然有他。问题落在模块 `gsb/batch55-go-app-marketing-10` 的文件 `marketing_booth_lead.go`，包名 `task`，核心类型 `MarketingBoothLead`。它把展台扫描、同意版本与导出批次封存串在同一条链上。关键方法签名：
NewMarketingBoothLead() *MarketingBoothLead
SetLimits(boothLeadLimit, exportBatchLimit int) error
Scan(in ScanInput) (*Lead, error)
UpsertLead(lead Lead) (*Lead, error)
AttachConsent(leadID string, granted bool, version int, at int64) (*Lead, error)
BuildExport(activityID, boothID string, at int64) ([]ExportBatch, error)
SealBatch(batchID string, at int64) (*ExportBatch, error)
Deliver(batchID string) error
NotifyWithdrawal(leadID string, at int64) ([]WithdrawalNotice, error)
Leads(activityID, boothID string) []Lead
Batch(batchID string) (*ExportBatch, error)
Notices(batchID string) []WithdrawalNotice
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 线索唯一键为活动、展台与胸牌；同键再次扫描只累计次数并更新最后扫描序号，不新增线索，重复扫描返回同一条线索编号。
2. 扫描序号只表示最后到达的位置，离线补传的旧序号不能把累计次数改小或归零；同一胸牌换展台、换活动分别建档，换展台不继承次数。
3. 补充联系人后线索转已补充，原扫描次数与同意版本必须保留；对不存在线索补充返回 ErrLeadNotFound，缺少编号返回 ErrInvalidInput。
4. 同意按版本登记，撤回也带新版本；只有同意状态为授予且版本非零的线索具备导出资格，未登记同意的线索不得导出。
5. 构建导出批次时冻结当时的线索集合与每条线索的同意版本，批次状态为构建中；没有可导出的线索返回 ErrNoEligibleLeads。
6. 单展台线索量与单批次导出量都有上限；导出量超限时按扫描顺序拆成多个批次，任何一条不得因拆批丢失，也不得重复进入两个批次。
7. 批次必须封存才能交付；未封存调用交付返回 ErrBatchNotSealed，封存后的内容、同意版本与撤回告知快照只读，重复封存返回 ErrInvalidTransition。
8. 同意撤回发生在封存前，该线索不进入新批次；发生在封存后，已封存批次的线索集合与同意版本不得改写，只追加一条撤回告知，重复告知按追加记录保留。
9. 单展台线索数达到上限时拒绝新胸牌建档并返回 ErrBoothFull，已建档胸牌的重复扫描仍可累计，不得挤掉同展台已有线索。
10. 快照导出与恢复要还原线索、批次、同意版本和撤回告知；恢复后继续扫描、封存与交付的结果必须一致，损坏载荷返回 ErrInvalidInput 且现有内容不变。
11. 胸牌补印后同一参会人应归并到原线索，补印不新增线索，原扫描次数与同意版本延续到归并后的记录。
12. 离线补传与在线扫描交错到达时，以扫描序号判断最后位置，但累计次数按实际扫描次数累加，事件顺序不能让次数跳号或归零。

硬约束：线索唯一键、单展台上限与单批导出上限都是硬顶，超限只能拆批或拒绝，不能静默丢条目；批次封存后线索集合与同意版本冻结，撤回只追加告知；扫描合并、同意登记与封存切换在同一临界区完成，并发扫描同一胸牌只能得到一条线索；快照恢复要么全成要么全不成。

最后按胸牌、批次号和撤回时点对一遍账：同一胸牌只应留下一条线索，封存批次的同意版本不随撤回变化；任何一处对不上，都回到扫描合并与批次快照两处找原因。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-marketing-10`，包名 `task`，源码文件 `marketing_booth_lead.go`，测试位于 `tests/test_marketing_booth_lead_test.go`。只使用标准库。
