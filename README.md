# batch55-go-app-finance-09

## 题面

财务对账会上，三条用量记录被并排投影：一月账期已经出账，迟到的用量却又把当期金额改了一遍；二月按阶梯算出的金额与一月重复累计；承诺用量没达标，补差和上期抵扣又被重复扣了一次。审计把封账前后的流水按账期排开，要求把每一笔的去向写清楚。问题落在模块 `gsb/batch55-go-app-finance-09` 的文件 `finance_usage_commitment.go`，包名 `task`，核心类型 `FinanceUsageCommitment`。它先归期、再按账期累计分档、最后封账时算承诺补差，迟到记录只能进下一账期抵扣。关键方法签名：
NewFinanceUsageCommitment(commitmentUnits int64, tiers []Tier) (*FinanceUsageCommitment, error)
RegisterMeter(meterID, unit string) error
RecordUsage(meterID string, units int64, occurredAt time.Time, recordKey string) (UsageRecord, error)
AssignPeriod(recordID, period string) (UsageRecord, error)
ClosePeriod(meterID, period string) (PeriodBill, error)
ComputeCommitment(meterID, period string) (CommitmentCharge, error)
PeriodUsage(meterID, period string) (PeriodUsage, error)
ExportPricing(meterID, period string) ([]TierLine, error)
AmendCommitment(meterID string, newUnits int64, fromPeriod string) error
ExportSnapshot() ([]byte, error)
RestoreSnapshot(data []byte) error

需要修好的行为：
1. 阶梯按累计用量从小到大声明，档位上限必须严格递增且为正，承诺用量不得为负；不合法返回 ErrInvalidTiers 或 ErrInvalidCommitment。
2. 计量器标识重复注册返回 ErrMeterExists；未注册计量器提交用量返回 ErrUnknownMeter，数量非正返回 ErrInvalidUnits；计量单位只做登记，不在本模块换算。
3. 计量记录先处于已接收，按 recordKey 幂等：同一键重复提交返回首次记录，不新增条数，数量与发生时刻都取第一次。
4. 归期把记录挂到账期，同一记录重复归到同一账期返回原记录；已归到别的账期返回 ErrAlreadyAssigned，记录标识不存在返回 ErrRecordNotFound。
5. 归期到已封账账期返回 ErrPeriodClosed，该笔用量只记入下一账期的抵扣额度，不重开原账期。
6. 封账按账期累计用量分段计价，各档区间按累计用量从左到右填满，前一档未满不进入下一档，各档金额在封账时固定；同一计量器同一账期只能封一次，重复封账返回 ErrPeriodClosed。
7. 封账时若有效用量低于承诺用量，补差按缺口乘最后一档单价计算，并与阶梯金额一起出账；未封账查询补差返回 ErrNotClosed。
8. 封账后账期用量、各档金额与补差只读，迟到记录在原账期只留下迟到标记，不得改写任何已封账字段。
9. 账期抵扣额度按账期单调结转：下一账期有效用量等于归期用量减抵扣额度，抵扣后的实计量参与分档；补差与抵扣分开计算，不跨期互相抵消。
10. 归期、封账、补差在同一临界区完成，同一账期并发封账只能成功一次，其余返回 ErrPeriodClosed，查询用量与导出明细不得看到封账中间态。
11. 快照保存计量记录、账期用量、档位金额、承诺补差与抵扣额度；恢复后已封账账期金额不变，未封账记录仍可继续归期。
12. 同一计量记录重复提交幂等，抵扣额度不因重复查询或重复恢复而重复扣减；提交用量与归期可并发，但同一记录只能落一个账期；承诺用量可在指定账期起调整，但已封账账期不回溯。硬约束：已封账期只读；迟到记录只能进下一账期抵扣；同一计量器同一账期只计价一次；阶梯按账期累计量分段且各档金额在封账时固定。交付账期计价明细、补差与抵扣对账样例，本地测试通过后交回。

## 运行方式

```bash
go test ./... -count=1
```

模块路径为 `gsb/batch55-go-app-finance-09`，根目录实现包名为 `task`，测试位于 `tests` 目录。
