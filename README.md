# 集章卡活动账务

## 题面

会员日的集章活动上线第三天，客服把同一张工单转了三遍：一位顾客用同一张小票在两家门店各盖了一次章，卡上直接多出两格；另一位顾客退货后，原本差一格就能换礼品的进度不但没退回，反而显示已达标；还有顾客反映自己前一天已经盖满三格，第二天再消费时却被提示当天还能继续盖。运营复核时发现，活动时区写的是北京时间，程序却按服务器时区切日，退款也只改了状态，没有留下冲回记录。

请在模块 `gsb/batch55-go-app-marketing-04` 的 `marketing_stamp_card.go` 中实现 `MarketingStampCard`，包名 task。入口包括：

DefineActivity(cfg ActivityConfig) error
OpenCard(activityID, memberID string) (Card, error)
Stamp(cardID, voucherID string, amount int64, at time.Time) (StampEntry, error)
DailyCount(cardID string, at time.Time) (int, error)
Complete(cardID string) (Card, error)
IssueReward(cardID string) (Reward, error)
ClaimReward(cardID string) (Reward, error)
Revert(cardID, voucherID string, at time.Time) (RevertResult, error)
Card(cardID string) (Card, bool)
Entries(cardID string) []StampEntry
Rewards(cardID string) []Reward
Debt(cardID string) int64
ExtendPeriod(activityID string, newEnd time.Time) error
CloseCard(cardID string) (Card, error)

卡片状态为收集中、已达标、奖励可领、已领取、已结束；章状态为有效或已回撤；奖励状态为待生成、可领取、已领取、已过期。

行为要求：
1. 活动配置必须校验时区能否解析、周期起点早于终点、每日上限与单卡上限均为正、奖励金额不为负；任一不满足返回 ErrInvalidActivity。
2. 每个活动对同一会员只能开一张卡，重复开卡返回 ErrCardExists；新卡处于收集中且章数为零。
3. 同一张卡上，消费凭证是盖章唯一键；同一凭证第二次盖章返回 ErrDuplicateVoucher，章数与记录数都不变。同一订单拆成多张凭证时，凭证各自独立登记。
4. 每日上限按活动配置的时区切日统计有效章，达到上限返回 ErrDailyLimitReached；已回撤的章不再占当日额度。
5. 盖章时间早于活动开始或不早于活动结束，返回 ErrOutsidePeriod，不产生记录；换一个活动即视为新周期，章数不累计。
6. 单卡章数达到 CardLimit 后继续盖章返回 ErrCardLimitReached；Complete 只允许在章数达到上限时调用，否则返回 ErrNotComplete；成功后卡片进入已达标、进度冻结，再盖章返回 ErrCardCompleted；重复 Complete 返回当前卡片且不报错。
7. IssueReward 只允许对已达标卡片调用，生成一张可领取奖励并把卡片置为奖励可领；对未达标卡片调用返回 ErrNotComplete，重复发放返回 ErrRewardAlreadyIssued。
8. ClaimReward 把可领取奖励置为已领取、卡片置为已领取；重复领取返回 ErrRewardNotClaimable。
9. Revert 按原章回撤：原章置为已回撤并追加一条金额为负的冲回记录；达标前回撤会减少有效章数，达标后卡片进度保持只读。未知凭证返回 ErrEntryNotFound，重复回撤返回 ErrEntryAlreadyReverted。
10. 达标且奖励已领取后再回撤，只累计 Debt，奖励保持已领取，不自动追回。
11. 只有已领取的卡片可以关闭，关闭后进入已结束；再对已结束卡片盖章、回撤或领奖都返回 ErrCardClosed。
12. DailyCount、Card、Entries、Rewards、Debt 查询只读，Entries 按登记顺序返回；DailyCount 对未知卡号返回 ErrCardNotFound，Card 对未知卡号返回 false。活动延期只影响之后的盖章窗口，已封存周期的每日计数与上限不得被改写。

硬约束：同一张卡的盖章与回撤必须串行，任意时刻的有效章数加回撤章数不得超过已登记凭证数；奖励只能由已达标卡片产生，已领取奖励不得因回撤被重置为可领取。单卡章数与单日盖章数都受硬上限约束，不允许先写入再清理。

账务口径说明随卡片一并留档：全部行为在单包内用标准库实现，时间只按活动时区换算；同一凭证重复提交、达标后冻结、退款只冲未兑换进度并记欠账，是三条不能松动的红线。说明里要写清每日上限在活动延期后的取法，以及欠账与已领奖励的统计边界。

## 运行方式

```bash
cd batch55-go-app-marketing-04
go test ./... -count=1
```

模块路径：`gsb/batch55-go-app-marketing-04`
包名：`task`
