# 版本账（SupportArticleFeedback 交付账）

- 场景：`kb-refund-flow` 客服知识库；阈值=2，单版本引用上限=20，反馈存储上限=3。
- 数据来源：事件回放后 `Snapshot()` → 新账本 `Restore()`，所有行均由 `Tally`/`References`/`VersionState` 逐版本查询得到，无跨版本汇总。

| 文章 | 版本 | 语言 | 生命周期状态 | 引用数 | 正反馈 | 负反馈 | 反馈总数 | 抽样 | 存储记录 | 是否在评审 | 退役后历史引用可查 |
| --- | --- | --- | --- | ---: | ---: | ---: | ---: | --- | ---: | --- | --- |
| `kb-refund-flow` | 1 | zh-Hans | `retired` | 3 | 0 | 2 | 2 | 否 | 2 | 否（评审已完结/已退役） | 可查：3 条历史引用全部 read_only（含 2025-12-01 老工单） |
| `kb-refund-flow` | 2 | zh-Hans | `published` | 5 | 4 | 1 | 5 | 是（抽样，StoredRecords 停在 3） | 3 | 否 | — |
| `kb-refund-flow` | 3 | zh-Hans | `published` | 1 | 1 | 0 | 1 | 否 | 1 | 否 | — |
| `kb-refund-flow` | 4 | en-US | `published` | 2 | 1 | 1 | 2 | 否 | 2 | 否 | — |


## 关键对账结论

- 工单单次重复点击：`t-20260302-02` 第二次 `Feedback` 返回 `ErrFeedbackExists`，v2 负反馈只计 1 次，且记在被引用的 v2 头上，没有算到最新版本或其他版本。
- 旧版本引用不漂移：`t-20260302-01` 与三个月前的 `t-20251201-09` 始终绑定 v1；v1 退役后 `References(kb-refund-flow,1)` 仍返回 3 条引用且全部 `read_only`。
- 退役与推荐：v1 达阈值自动进入 `retirement_review` 并冻结计数，`Review` 记录开启时刻与负反馈数，`Retire` 后为终态；`Recommend` 不再返回 v1，中文推荐先落到最高已发布 v2，发布更高的 v3 后恢复供给。
- 多语言隔离：`en-US` v4 独立累计（正 1 负 1）、独立推荐，中文 v1 退役不影响 `Recommend(kb-refund-flow, en-US)`。
- 抽样与快照：v2 共 5 条反馈，`StoredRecords=3`（硬上限）且 `Sampling=true`，总数继续累计为 5；快照恢复后引用只读状态、计数、去重记忆与时钟均保持一致，损坏载荷返回 `ErrBadSnapshot` 且现有内容不变。
