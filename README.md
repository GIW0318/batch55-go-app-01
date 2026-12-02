# batch55-go-app-crm-06

## 题面

客服在退款工单里发现同一名被推荐人拿了两份推荐奖励，退款完成后系统又补发了一笔，客户坚持自己只被邀请过一次。问题落在模块 `gsb/batch55-go-app-crm-06` 的文件 `crm_referral_relation.go`，包名 `task`，核心类型 `CrmReferralRelation`。它维护邀请关系、资格窗口与奖励成熟记录，关键方法如下：
NewCrmReferralRelation(cfg ReferralConfig) *CrmReferralRelation
RegisterProfile(accountID, householdID, deviceID, paymentInstrumentID string) error
Invite(inviterID, refereeID string, at time.Time) (ReferralRelation, error)
AcceptCandidate(relationID string, at time.Time) (ReferralRelation, error)
Qualify(relationID string, payment PaymentEvent) (QualificationResult, error)
Expire(now time.Time) (int, error)
RelationOf(refereeID string) (ReferralRelation, bool)
CandidateRelations(refereeID string) []ReferralRelation
IssueReward(relationID string, at time.Time) (ReferralRewardMaturity, error)
Refund(event RefundEvent) (ReferralRewardMaturity, error)
RewardOf(relationID string) (ReferralRewardMaturity, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 档案登记要求账号、同户标识、设备标识、支付工具均非空，重复登记以最新一次为准，供命中判断使用。
2. 邀请只建立候选关系；邀请人与被推荐人不能相同，邀请人必须有档案，被推荐人已有生效关系时拒绝，重复邀请同一对账号返回 ErrRelationExists。
3. 被推荐人接受邀请后进入资格窗口，窗口从接受时刻起算，结束时刻写入关系；只有候选关系可以接受，其他状态返回 ErrRelationState。
4. 合格付费必须是窗口内、未退款未撤销的首笔成功付费；付费不成功或已退款返回 ErrPaymentIneligible，关系停在资格中，不建立奖励。
5. 付费的同户标识、设备标识或支付工具任一命中邀请人档案，关系立即转过期，返回对应原因，且不建立奖励记录。
6. 首笔合格付费成立时关系转生效，只建立一条待成熟奖励，成熟时刻为付费时刻加退款窗口；同一被推荐人的其他候选关系同时过期。
7. 一个被推荐人同一时刻最多一条生效关系；生效后不可改绑，也不能再接受新邀请；再次接受或再次付费返回状态冲突，且不改动现有关系与奖励。
8. 奖励在成熟前不得发放；到达成熟时刻后可转可发放，再由 IssueReward 转已发放并记录发放时刻，提前调用返回 ErrRewardNotMature，重复发放返回 ErrRewardState。
9. 退款按奖励标识找到原奖励，待成熟、可发放或已发放都只把这一条转为已回冲，记录退款标识与回冲时刻；不生成第二笔奖励或补偿记录，未知奖励返回 ErrRewardNotFound。
10. 资格窗口结束仍未完成首笔合格付费的关系由 Expire 转为过期，返回本次过期条数；过期关系不得延窗、复活或再接受。
11. 退款恰好落在成熟到期与发放调用之间时，仍以原奖励为唯一回冲对象，发放与否都不改变回冲归属。
12. 同一被推荐人的两条候选关系在同一时刻完成首笔合格付费时，只能裁决一条生效，另一条按过期处理；推荐人与被推荐人同户但支付工具不同时，按同户命中处理。
硬约束：生效关系与被推荐人的唯一性、奖励的单条性、退款按原奖励回冲必须在同一临界区完成，并发接受或并发付费只能有一个成功；资格窗口与成熟窗口都是硬时限，到点后不得延长；快照保存档案、关系、奖励与窗口，恢复后状态一致，载荷损坏返回 ErrBadSnapshot 且现有内容不变。交付前把每个被推荐人的关系台账与奖励台账各打一份，写清关系停在哪一态、奖励是待成熟、已发放还是已回冲，两本账对不上就说明回冲还在按新奖励补记。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-crm-06`，包名 `task`，源码文件 `crm_referral_relation.go`，测试位于 `tests/test_crm_referral_relation_test.go`。只使用标准库。
