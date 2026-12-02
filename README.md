# batch55-go-app-crm-01 / crm_tier_cycle

模块路径：`gsb/batch55-go-app-crm-01`
包名：`task`
实现文件：`crm_tier_cycle.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-crm-01` 导入实现）

## 题面

客服工单在周一上午被退回来三次：一位会员上个月刚升到金卡，这个月只积了五十分，系统当天就把他降回基础档；另一位会员在关账后补录的消费把已公布等级又改了一次；运营复核时发现同一周期被点了两次关账，台账里躺着两套变更单，客服已经按第一套给客户发了补偿。请在模块 `gsb/batch55-go-app-crm-01` 的文件 `crm_tier_cycle.go` 里实现包名 `task`、核心类型 `CrmTierCycle` 的等级评定账。周期按滚动合格积分结算，升级与降级走不同的落地路径，已发布等级不接受事后改写。

关键方法签名：
NewCrmTierCycle(cfg TierCycleConfig) *CrmTierCycle
Config() TierCycleConfig
SetNow(now time.Time)
OpenCycle(cycleID string, start, end time.Time) (TierCycle, error)
Accrue(cycleID, memberID string, points int64, source string) (AccrualResult, error)
Refund(accrualID string, points int64, reason string) (RefundResult, error)
CloseCycle(cycleID string) (CycleSettlement, error)
Publish(cycleID string) (CycleSettlement, error)
GetTier(memberID string) (MemberTier, bool)
ListChanges(memberID string) []TierChangeOrder
Explain(memberID string) TierExplanation
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 开周期要求标识非空、起止时间先后正确；同一标识重复开周期返回 ErrCycleExists，周期数到上限返回 ErrCycleLimit，新周期处于 open。
2. 归集只接受 open 周期内、标识非空、点数大于零且来源非空的记录；失败分别返回 ErrCycleNotFound、ErrInvalidMember、ErrInvalidPoints、ErrInvalidSource；成功返回的 EffectivePoints 为该会员在该周期的累计有效分。
3. 退款只能按原入账记录回冲，且必须落回该笔记录所属周期；退款额超过剩余可退返回 ErrRefundExceeds；跨周期归集互不抵扣。
4. 关账生成只读结算快照，按会员当期有效分计算达标等级；未达当前等级的记为降级候选，高于当前等级的生成升级单。关账后该周期不再吸收新归集或退款，迟到请求返回 ErrCycleState。
5. 升级单在关账后保持待生效，调用 Publish 才把会员等级改为目标等级并把单子置为 effective；发布前查询等级仍是原级。
6. 降级不直接落地：先生成一笔状态为 grace 的降级单，目标为当期达标等级，等级保持不变，宽限覆盖下一个完整评定周期。
7. 宽限周期关账时重新核对：有效分回到当前等级门槛及以上，只把降级单置为 revoked，等级不动；仍未达标则把该单置为待生效，由本周期 Publish 落地降级。
8. 同一周期重复关账只返回首份结算，变更单标识、结算时刻与首次一致，不生成第二份单；重复 Publish 同样返回首份结算并保持幂等。
9. 单周期评定成员数有上限；超限的新成员返回 Pending=true，积分保留在该周期账上不清零，PendingMembers 能按会员列出保留分数，关账时列入 Deferred 且不参与当期升降级。
10. 同一会员的归集、退款与关账必须串行，并发归集后的有效分等于逐笔之和；变更单按生效时刻可重放，ListChanges 返回稳定顺序，Explain 返回每个周期的累计、回冲、有效分与全部变更单。
11. 快照保存周期、账本、会员等级和变更单；恢复后重复关账仍返回首份结果，损坏载荷返回 ErrBadSnapshot 且不破坏当前状态。
12. 会员在宽限期内注销再激活时，恢复原周期归属与宽限余量，不因重新激活多给一次宽限；跨年周期与闰日按周期起止时刻归档，关账归属以周期结束时刻为准。

硬约束：积分只采信周期内有效记录，退款按原入账周期回冲；等级变更幂等键为会员与周期组合；宽限期固定一个完整评定周期且每会员每周期最多一张降级单。交付前请把一位刚升级又在宽限期回落的会员账本从头回放一遍：哪一周期达标、哪一周期进入宽限、哪一单被撤销，三处必须能独立对上。
## 运行方式

```bash
go test ./...
```
