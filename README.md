# batch55-go-app-content-03

模块路径：`gsb/batch55-go-app-content-03`

包名：`task`

源文件：`content_syndication_ledger.go`

类型：`ContentSyndicationLedger`

## 题面

合作方对接群里同时冒出两种回执：一家说已经收到新版内容，另一家还在打开三天前的旧链接；负责撤回的同事接着说，撤回指令发出后，伙伴后台仍能继续拉取，而系统里已经把这条分发标成已撤回。翻记录才发现，同一份主内容修订被重复投递过四次，生成了四个伙伴版本，撤回窗口也从最后一次重发重新计时。请在模块 `gsb/batch55-go-app-content-03` 的 `content_syndication_ledger.go` 中实现类型 `ContentSyndicationLedger`，把伙伴分发版本、撤回冻结与回执对账连成一条链。

伙伴版本依次为待投递、已投递、已确认，任一非终态可以进入已冻结，冻结后或者凭期限内回执走到已撤回，或者转待对账；待对账只能凭迟到回执转已撤回，或凭对账结论转已终止，已撤回与已终止都是终态。对外至少提供：`NewLedger(contentID string, initialRevision int) (*ContentSyndicationLedger, error)`、`RegisterPartner(partnerID string) error`、`AdvanceContentRevision(revision int) error`、`PublishVersion(partnerID string) (PartnerVersion, error)`、`Deliver(partnerID string) (PartnerVersion, error)`、`RecordReceipt(partnerID, receiptID string, at int64) (PartnerVersion, error)`、`BeginWithdrawal(partnerID string, at int64) (WithdrawalCase, error)`、`Sweep(now int64) ([]WithdrawalCase, error)`、`ReconcilePending(partnerID, conclusion string, at int64) (PartnerVersion, error)`、`PartnerStatus(partnerID string) (PartnerVersion, error)`、`WithdrawalCase(partnerID string) (WithdrawalCase, error)` 与 `Export`/`Restore`。

需要落实的行为：

1. 同一伙伴与同一内容只能有一个活跃分发版本；同一修订重复投递返回已有版本号，不新增版本。已确认的版本不再占用活跃名额，可以按新修订另起版本；待投递、已投递、冻结与待对账中的版本占用活跃名额。
2. 每条分发版本绑定生成时的主内容修订号；主内容之后换代，已投递版本仍保持原修订号，不被自动改写。
3. 单内容登记伙伴不超过 200 个，超过上限的新伙伴直接拒绝；重复登记同一伙伴也拒绝。
4. 投递只能作用于待投递版本，重复投递同一版本返回原记录，不产生第二份投递事实。
5. 撤回先冻结版本，冻结时刻起算 72 小时回执窗口；冻结后继续投递必须拒绝，但已投递记录与回执仍可登记。截止时刻本身仍算窗口内，超过截止时刻才算迟到。
6. 窗口内收到回执，版本转已撤回并记录回执编号；回执按编号幂等，同一编号重复提交不改变状态。
7. 窗口结束仍无回执的版本转待对账并保持可查，任何入口都不得把它显示成已撤回。
8. 待对账收到迟到回执转已撤回；对账确认无法撤回则转已终止，对账结论不能替代回执。
9. 已撤回与已终止为终态，之后的投递、再次冻结都不再生效。
10. 冻结期间主内容产生新修订，归属仍记在原冻结版本上，恢复投递要等终态后另起版本。
11. 同一回执重复提交只保留首次登记时刻，回执计数不因重试累加。
12. 待对账期间再次发起撤回沿用原冻结时刻与原截止时刻，不重置窗口。

快照导出要保留版本号、修订号、冻结时刻与截止时刻；恢复后未回执的窗口仍按原截止时刻继续计算，不能从恢复时刻重新计时。登记伙伴、投递与回执可以并发进入，但同一伙伴的状态推进必须串行，任何查询都不能看到半冻结的版本。回执、冻结与对账三条记录都按版本号关联，任何一条缺失都要在对账视图里显式列出，不能用默认值补齐。交付时请把每个伙伴版本、冻结时刻与回执编号串成可核对的链条，窗口过期与迟到回执都能在台账里找到落点。

## 运行方式

在题目目录执行：

```bash
go test ./... -count=1
```

测试文件位于 `tests/test_content_syndication_ledger_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-content-03"` 引用实现。
