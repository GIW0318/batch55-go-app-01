# batch55-go-app-marketing-03

模块路径：`gsb/batch55-go-app-marketing-03`

包名：`task`

源文件：`marketing_raffle_campaign.go`

类型：`MarketingRaffleCampaign`

## 题面

大促抽奖结束后的第二天，客服把三张工单转到运营组：一位顾客开奖后又看到报名成功的提示，另一位同一手机号两次出现在中奖名单里，还有一位中奖者点了放弃之后，奖品一直挂在待领取，既没有回到奖池也没有补给别人。复盘时又发现，开奖结果是在报名表上直接改状态算出来的，名单在开奖后还变过两次。请在模块 `gsb/batch55-go-app-marketing-03` 的 `marketing_raffle_campaign.go` 中实现类型 `MarketingRaffleCampaign`，把报名次数、封存开奖与弃权补位重新串起来。

活动状态依次为报名中、已封存、开奖中、已开奖、已结束；参与记录从已登记进入有效，再落到已中奖、未中奖或已弃权；奖品从可分配进入已预留，最后到已领取或已回收。对外至少提供以下方法：`NewCampaign(campaignID string, dailyLimit, prizeCount, maxEntries int) (*MarketingRaffleCampaign, error)`、`Enter(participantID, day string, daySeq int) (RaffleEntry, error)`、`SealEntries() error`、`Draw() (DrawResult, error)`、`ReservePrize(participantID string) (PrizeReservation, error)`、`Claim(participantID string) error`、`Forfeit(participantID string) error`、`Result(participantID string) ([]RaffleEntry, error)`、`Snapshot() ([]RaffleEntry, error)`、`Winners() ([]string, error)`、`PrizeLedger() ([]PrizeRecord, error)`、`CampaignState() CampaignState` 以及 `Export`/`Restore`。

需要落实的行为：

1. 参与去重键由活动、参与者、日期与当日序号共同组成，同一天同一序号重复登记必须拒绝。
2. 每日序号从 1 开始，超过每日次数上限的登记返回明确错误；同一参与者换一天重新从序号 1 开始。参与序号在全活动内从 1 连续递增。
3. 活动总参与量有上限，达到上限后新的参与者登记被拒绝，已有参与者换日登记也计入总量。
4. 封存动作只允许执行一次，封存之后任何登记一律拒绝，也不能再改封存名单。
5. 开奖只能在封存后进行，开奖读取的是封存时刻的参与快照，之后新增的参与不进入本轮任何结果。
6. 开奖按参与序号升序产生中奖顺序，同一参与者在一个活动中最多中奖一次，重复出现的参与记录在后续顺位跳过。
7. 中奖名额不超过奖品数量；奖品先预留再领取，未预留就领取要拒绝，重复领取也要拒绝。
8. 弃权或超时未领时，按开奖顺序在尚未中奖的参与者中补位，补位沿用原奖品位次，奖品总数不变，也不重新开奖、不改封存快照。
9. 已弃权的参与者不能再次进入补位名单，别人弃权也不能把奖品还给他。
10. 参与者注销后，其封存时的参与记录与中奖资格以快照为准，不因注销动作回溯改写本轮结果。
11. 奖品库存少于补位需求时，多余的中奖顺位保持空缺，不超发奖品，回收顺序按奖品位次从高到低处理。
12. 导出与恢复必须保留活动状态、参与序号、奖品位次与弃权结果；恢复后继续登记仍受封存状态约束。

同一活动的封存、开奖与补位需要串行执行，登记可以按参与者与日期分片推进，但任何时刻对外看到的名单必须是一份完整结果。活动参与量与奖品数量是硬上限，超限只能拒绝，不能裁掉已有名单。开奖结果一旦公布，中奖名单、奖品账与参与快照三者必须能互相对上；任何一项对不上都以快照为准重新核对，不回头改名单。

## 运行方式

在题目目录执行：

```bash
go test ./... -count=1
```

测试文件位于 `tests/test_marketing_raffle_campaign_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-marketing-03"` 引用实现。
