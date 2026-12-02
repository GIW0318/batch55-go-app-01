# 内容时效的两段时钟与延期绑定

## 模块

模块路径 `gsb/batch55-go-app-content-05`，包名 `task`，实现文件 `content_freshness_two_clock.go`，核心类型 `ContentFreshnessTwoClock`。

## 题面

内容运营的复核日历上，一批专题页的日期已经翻红，另一批还差几天才进入窗口；值班编辑却发现，已经过了到期时刻的页面并没有进陈旧队列，而是在第二天被直接下架；另一条内容在待复核窗口里提交了延期，编辑隔天改稿后，延期仍然按旧修订继续生效。请在模块 `gsb/batch55-go-app-content-05` 的 `content_freshness_two_clock.go` 中实现 `ContentFreshnessTwoClock`，把待复核与陈旧拆成两段绝对时钟。运营要求把两段时钟的触发时刻、延期归属和改稿后的走向一次说清。

公开入口如下：`NewContentFreshnessTwoClock() *ContentFreshnessTwoClock`、`RegisterCategory(category string, reviewIntervalDays int) error`、`RegisterContent(contentID, category, revisionID string, publishedAt time.Time) error`、`Advance(now time.Time) ([]StateChange, error)`、`DueList(now time.Time) ([]string, error)`、`State(contentID string) (ContentState, error)`、`Expiry(contentID string) (time.Time, error)`、`Readable(contentID string) (bool, error)`、`ApproveReview(contentID, revisionID string, now time.Time) error`、`Extend(contentID, revisionID string, days int, now time.Time) error`、`Archive(contentID string, now time.Time) error`、`UpdateRevision(contentID, revisionID string, publishedAt time.Time) error`、`ExtensionsUsed(contentID string) (int, error)`、`Snapshot() ([]byte, error)`、`Restore(data []byte) error`。

1. 每个内容类别登记复核间隔，内容到期时刻为当前修订发布时间加间隔，精确到绝对时刻，不随查询时间漂移。
2. 距到期 7 天进入待复核；距到期 7 天前一秒仍为新鲜；到期时刻仍未复核转陈旧，陈旧只进队列、不删除、不阻断阅读。
3. 待复核窗口内复核通过，内容回新鲜并推进一个周期，新到期时刻为复核时刻加间隔；同一修订重复复核幂等，复核通过后延期次数清零，下一周期重新计数。
4. 延期只能在待复核窗口内提出，每次最多 14 天，每个周期最多两次；延期只延长当前修订的到期时刻，不移动发布时间。
5. 延期必须携带当前修订号，修订号不符拒绝；修订更新后两段时钟按新发布时间重算，未生效延期随之失效。
6. 归档为终态，归档后不再参与时钟推进，复核与延期都拒绝，阅读入口关闭。
7. 待复核状态被归档时，尚未完成的复核按归档处理，不再产生陈旧记录。
8. 延期次数用满后编辑修订是否恢复次数，按新周期重新判定，不沿用旧周期的计数。
9. 查询时刻回拨时，到期判定仍以内容自身的绝对到期时刻为准，不因调用方时间倒退而反复进出陈旧。
10. 导出快照包含类别间隔、修订号、两段时钟与延期链；恢复后各内容状态和到期时刻与导出时一致，快照载荷损坏时恢复失败且现有记录不变。
11. 重复延期同一修订不重复计数；超过次数或天数的请求只拒绝当次，不改动已有到期时刻。
12. 大批内容推进按内容标识稳定排序，输出变更只包含本次真正发生转移的条目。

硬约束：待复核起点固定为到期前 7 天，陈旧起点固定为到期时刻，两段都按绝对时刻计算；每个周期延期最多两次、每次最多 14 天，且绑定当前修订；修订更新使未生效延期失效并重算两段时钟；陈旧内容仍可读并带标记，归档不可逆。快照导出与恢复必须保持类别间隔、修订与延期链一致，恢复后的推进结果与未中断时相同。推进与复核对同一条内容串行，查询状态时不得看到只更新了一半的时钟，任何一次推进失败都不能留下既新鲜又陈旧的中间态，也不能改动原状态与到期时刻。

把实现、两个时钟的触发时刻说明和一份延期绑定示例一并提交；说明要能回答待复核从哪天开始、陈旧从哪一刻生效、改稿后时钟如何重走。

## 运行方式

```bash
cd batch55-go-app-content-05
go test ./... -count=1
```
