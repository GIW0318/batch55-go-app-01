# batch55-go-app-support-10

## 题面

客服周报里有一条反复出现的记录：一位客户照着知识库条目操作后问题没有解决，回复里引用的却是旧版本的做法；另一位客户在同一个工单里连点两次没有帮助，统计只记了一次，还把账算到了最新版本头上。更麻烦的是，编辑把这条目撤下后，推荐位仍然把它推给新工单；三个月前的老工单再查引用时，又找不到当初依据的那一版。问题落在模块 `gsb/batch55-go-app-support-10` 的文件 `support_article_feedback.go`，包名 `task`，核心类型 `SupportArticleFeedback`。它要回答四件事：工单引用的是哪一版、负反馈记在谁头上、什么条件进入退役评审、退役后哪些还能查。关键方法签名：
NewSupportArticleFeedback(cfg FeedbackConfig) *SupportArticleFeedback
Config() FeedbackConfig
SetNow(now time.Time)
Publish(articleID string, version int, lang string) (ArticleVersion, error)
Bind(ticketID, articleID string, version int) (VersionRef, error)
Feedback(ticketID, articleID string, version int, negative bool) (VersionFeedbackTally, error)
Threshold(articleID string, version int) (VersionFeedbackTally, error)
Review(articleID string, version int) (VersionReview, error)
Retire(articleID string, version int) (ArticleVersion, error)
Recommend(articleID, lang string) (ArticleVersion, error)
References(articleID string, version int) []VersionRef
Tally(articleID string, version int) (VersionFeedbackTally, bool)
VersionState(articleID string, version int) (ArticleVersion, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 发布版本校验条目标识、版本号与语言，同一文章同一版本号重复发布返回 ErrVersionExists，参数缺失返回 ErrInvalidArticle；新版本进入已发布并记录发布时间。
2. 绑定引用只能指向已发布版本，引用保存文章、版本、语言与绑定时刻；同一工单对同一版本重复绑定返回原引用且引用数不增加，版本不存在返回 ErrVersionNotFound，评审中返回 ErrVersionInReview，已退役返回 ErrVersionRetired。
3. 每个版本的引用条数受上限约束，达到上限后新绑定返回 ErrRefLimit；没有绑定过该版本的工单提交反馈返回 ErrNoReference。
4. 反馈按版本隔离累计，正负反馈分别计数，同一工单对同一版本只计一次，重复提交返回 ErrFeedbackExists 且计数不变；记录数超过存储上限后转抽样，总数继续累计，StoredRecords 停在上限，Tally 的 Sampling 置为真。
5. 负反馈达到阈值时该版本进入退役评审并冻结计数，后续反馈返回 ErrTallyFrozen；阈值、当前负数与冻结状态都要能在 Threshold 查到。
6. 评审只接受达到阈值的版本，未达阈值返回 ErrThresholdNotReached；评审记录保存开启时刻与当时的负反馈数。
7. 退役只能从评审中执行，未评审返回 ErrReviewRequired；退役后版本进入终态，记录退役时刻，该版本全部引用转只读，历史引用仍可查询。
8. 已退役版本不能复活或再次发布，同版本号发布返回 ErrVersionRetired；要恢复供给只能发布更高版本。
9. 推荐按语言返回版本号最高的已发布版本，评审中与已退役版本都不返回，没有可推荐版本返回 ErrNoPublishedVersion。
10. 同一文章的多语言版本各自独立评审与退役，某语言退役不改变其他语言推荐，引用按语言保留只读。
11. 工单关闭后重开不自动改绑版本，仍以原引用为准；原版本退役后重开只能查看，不能据此发起新引用。
12. 快照保存版本、引用、反馈计数、评审记录与时钟，恢复后引用只读状态与计数不变；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
硬约束：同一版本的绑定、反馈累计、阈值判定、评审开启与退役在同一临界区完成，同一工单并发提交反馈只能计一次；引用绑定的版本号在引用生命周期内不可修改；负反馈阈值、单版本引用上限与反馈存储上限都是硬上限；快照恢复要么全成要么全不成。交付一份版本账：每个版本一行，写清引用数、正负反馈、反馈是否抽样、是否在评审，以及退役后历史引用是否仍可查。版本账里出现跨版本累计，就说明反馈没有按版本隔离。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-support-10`，包名 `task`，源码文件 `support_article_feedback.go`，测试位于 `tests/test_support_article_feedback_test.go`。只使用标准库。
