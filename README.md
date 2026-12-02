# batch55-go-app-crm-02

## 题面

会员中心月底对账时，客服主管把一叠工单推到桌上：一位客户退掉上月的订单后，退回的积分有效期被默默延长了三个月；另一位客户在同一秒到期的两批积分里，扣减顺序每次刷新都不一样；积分过期任务重跑了一次，账户余额直接变成负数。门店和线上同时发起退款时，客服只能手工补录，补录的积分又变成新的批次，下一次退款继续延长。财务要求把积分从一个总数改成按入账批次记账，所有路径都不许合并批次。请在模块 gsb/batch55-go-app-crm-02 的文件 crm_point_lot_ledger.go 中实现类型 CrmPointLotLedger，包名 task。

对外接口如下：NewCrmPointLotLedger(LedgerConfig) *CrmPointLotLedger；Accrue(memberID string, points int64, effectiveAt, expiresAt time.Time) (PointLot, error)；Deduct(memberID string, points int64, at time.Time) ([]PointEntry, error)；Reverse(memberID, lotID string, points int64, at time.Time) (ReverseResult, error)；ExpireDue(now time.Time, cursor string, limit int) (ExpireReport, error)；Balance(memberID string, at time.Time) int64；History(memberID string) []PointEntry；Lots(memberID string) []PointLot；MemberSummary(memberID string, at time.Time) MemberSummary；Snapshot() ([]byte, error) 与 Restore([]byte) error。LedgerConfig 的 ClosedBefore 标记关账切点，流水的 ClosedPeriod 记录回冲归属。

批次状态包含待生效、可用、部分消耗、已耗尽与已过期；流水分为入账、扣减、冲正、过期与补偿五种。需要做到：

1. 每次入账生成独立批次，记录原始入账量、生效时刻、到期时刻和入账序号；入账金额必须为正，生效时刻必须早于到期时刻，非法入参返回 ErrInvalidAmount 或 ErrInvalidTimeRange，生效前不计余额，到期后即使未扫描也不计余额。
2. 扣减按最早到期优先，跨批次拆分，每个被扣批次各记一条负数流水；余额不足时整笔拒绝并返回 ErrInsufficientPoints，不产生任何流水，也不改任何批次；扣减即生效，不提供预占、确认、释放。
3. 可冲正量按该批次原始扣减流水的入账量减去已冲正量计算，不按当前余额反推；超过可冲正量返回 ErrReverseExceeds。
4. 未过期且仍有余额的批次，冲正直接回到原批次，余额增加但到期时刻保持不变，并记一条正数流水。
5. 已过期或已耗尽的批次不复活；冲正为其生成补偿批次，带新的到期时刻并保留来源批次号，原批次保持只读。
6. 过期扫描按到期日分页、以批次为幂等键推进，可用游标续跑；重复执行不得二次扣减，也不得重复写过期流水。
7. 单会员活跃批次数与单批次流水数都有上限，超限时入账返回 ErrActiveLotLimit、扣减返回 ErrLotEntryLimit，不得合并批次，也不得静默丢弃。
8. 同一秒到期的批次按入账序号稳定消耗，任何两次执行顺序一致。
9. 负向调整若落在已关账账期，回冲走补偿路径并在流水中保留关账期标识，不直接改写历史批次。
10. 同一会员的写操作串行执行，不同会员之间可以并行，并发扣减不得透支同一批次，失败时批次余额与流水条数都不变。
11. 快照同时保存批次、流水与游标，恢复后重复扫描不会二次过期，也不会重复生成同源补偿批次。
12. MemberSummary 返回可用余额、活跃批次数和三十天内到期批次数，口径与 Balance 一致。

验收看：两批到期日不同时必须先动早到期批次；冲正未过期批次后原批次余额与到期时刻恢复；冲正过期批次生成补偿批次且原批次仍为已过期；过期任务重跑不产生第二次扣减；并发扣减后余额不为负。最后请附上 go test ./... 的执行记录，并用一页纸写清批次、流水、补偿三本账的对账口径。

## 运行

```bash
go test ./...
```

模块路径为 `gsb/batch55-go-app-crm-02`，包名为 `task`，实现文件为 `crm_point_lot_ledger.go`，测试位于 `tests/` 目录。
