# batch55-go-app-marketing-08

## 题面

活动报名后台接到一张工单：客户候补成功后收到购票通知，点进去席位已经没了；另一位用户两次点击候补，系统发出两张购买资格，最后只买成一张，另一张过期后把后面的人堵了半天。客服对比记录，发现候补序号在两次释放之间被打乱，资格有效期也没有统一口径。问题落在模块 `gsb/batch55-go-app-marketing-08` 的文件 `marketing_event_waitlist.go`，包名 `task`，核心类型 `MarketingEventWaitlist`。

它按活动维护候补队列：每个释放的席位只向队首签发限时购买资格，资格使用、放弃或到期后，席位按队列顺延；后加入者不能插到队首。关键方法签名：
NewMarketingEventWaitlist(cfg WaitlistConfig) *MarketingEventWaitlist
Config() WaitlistConfig
SetNow(now time.Time)
Join(eventID, waiterID string) (WaitlistEntry, error)
ReleaseSeat(eventID string) (SeatRelease, error)
OfferNext(eventID string) (PurchaseOffer, error)
RedeemOffer(eventID, offerID string) (RedeemResult, error)
AbandonOffer(eventID, offerID string) (OfferResolution, error)
ExpireOffer(eventID, offerID string) (OfferResolution, error)
ExpireOffers(now time.Time) (int, error)
Position(eventID, waiterID string) (PositionInfo, bool)
Waitlist(eventID string) []WaitlistEntry
Offers(eventID string) []PurchaseOffer
AvailableSeats(eventID string) (int, bool)
CancelEvent(eventID string) (CancelReport, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要实现的行为：
1. Join 校验活动和候补者标识非空，活动首次出现时自动建队；加入序号从 1 起严格递增，队列顺序只认序号，新成员永远排在已有成员之后。
2. 同一候补者重复加入返回原条目与原顺位，不新增序号、不占名额；单活动人数达到上限返回 ErrWaitlistFull，既有条目不变。
3. ReleaseSeat 先记入待分配席位，再在没有有效资格时向队首签发一张；队首已有资格时，新席位留作待分配，不得给同一人再发。
4. OfferNext 只在有待分配席位且无有效资格时签发；无释放席位返回 ErrNoSeatReleased，已有资格返回 ErrOfferActive，队列为空返回 ErrNotQueued。
5. 资格从签发时刻按固定有效期计算，截止时刻写入资格；同一活动最多一张有效资格，同一候补者在该活动最多持有一张。
6. RedeemOffer 只接受已签发且未过截止时刻的资格；核销后资格变为已使用、条目变为已购票、席位正式消耗，若还有待分配席位则立即向新队首签发下一张；超时核销返回 ErrOfferExpired 且不改动资格与条目。
7. ExpireOffer 只处理已到截止时刻的资格，未到返回 ErrOfferNotDue；过期后条目记为已过期、席位退回待分配，并自动向下一位签发资格，结果里带出下一张。
8. AbandonOffer 处理主动放弃，资格记为已放弃并同样顺延；ExpireOffers 按传入时刻扫描所有到期资格，逐个过期与顺延并返回条数，两者都不得留下半张资格或半条队列。
9. Position 返回一位起顺位与条目状态；Waitlist 按加入顺序返回条目，Offers 按签发顺序返回资格流水。
10. 活动取消时清理有效资格、待分配席位与全部顺位，条目记为已过期并返回清理条数，取消后不再接受加入。
11. 不同活动的队列、席位与资格互不影响，SetNow 只影响之后的判定。
12. Snapshot 保存队列、序号、待分配席位、资格流水、时钟与关闭标记，Restore 恢复后顺位、截止时刻与活动状态一致；载荷损坏返回 ErrBadSnapshot 且现有内容不变。硬约束：同一活动的加入、释放、签发、核销、放弃与过期在同一临界区串行，并发释放只能产生一张有效资格；顺位只认加入序号，后加入者不得插入队首；同一活动同一候补者最多一张有效资格，过期或放弃的资格不复活；候补人数、资格有效期与单人有效资格数都是硬上限，超限拒绝而不是覆盖。
交付候补顺序表、资格签发与核销流水，并说明一次席位释放如何顺延到下一人；顺序表与流水对不上，或同一人出现两张有效资格，就说明顺位与唯一性没有守住。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-marketing-08`，包名 `task`，源码文件 `marketing_event_waitlist.go`，测试位于 `tests/test_marketing_event_waitlist_test.go`。只使用标准库。
