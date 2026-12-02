# batch55-go-app-finance-10

## 题面

季度审计在应收底稿上圈出两笔：一笔逾期两百天的款项已经核销，客户三天后又打来五百元，系统把原发票重新打开，账龄表里多出一行；另一笔只有一百七十天，操作员点了提交核销，审批流也走到通过。对应模块为 `gsb/batch55-go-app-finance-10` 下的文件 `finance_ar_writeoff.go`，包名 `task`，核心类型 `FinanceArWriteoff`。它按账龄分档计提准备，用核销审批关闭应收，并把核销后的回款单独记入收回归档。关键方法签名：
NewFinanceArWriteoff() *FinanceArWriteoff
Configure(thresholdDays int, rules []AgingRule) error
RegisterReceivable(r Receivable) (*Receivable, error)
Receivable(id string) (*Receivable, error)
ComputeAging(customerID string, asOfDay int64) ([]AgingBucket, error)
ExportAging(customerID string, asOfDay int64) (*AgingReport, error)
AccrueProvision(period string, asOfDay int64) (*ProvisionRun, error)
SubmitWriteoff(receivableID, requestedBy, reason string, amountCents int64, atDay int64) (*WriteoffTicket, error)
ApproveWriteoff(ticketID, approver string, atDay int64) (*WriteoffTicket, error)
ExecuteWriteoff(ticketID string, atDay int64) (*WriteoffArchive, error)
RegisterPayment(receivableID string, amountCents int64, atDay int64) (*RecoveryEntry, error)
PostRecovery(recoveryID string, atDay int64) (*RecoveryEntry, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要钉住的行为：
1. 账龄规则按区间与准备金率配置，区间不得重叠，未到期金额单列且不计提；规则非法返回 ErrInvalidRules。
2. 登记应收生成未到期条目，编号重复返回 ErrReceivableExists，剩余余额从原始金额开始，编号或客户为空返回 ErrInvalidInput。
3. 账龄按到期日与计提日计算，逾期天数落入唯一分档；已核销条目退出账龄，剩余为零的条目不再出现在分档里。
4. 计提按账期生成快照，同一账期重复计提返回同一快照，不重复累加；快照记录计提时点的金额、准备金与条目数，后续修改不回溯。
5. 按客户导出账龄要给出各分档金额、准备金与合计，已核销和已收回部分不得混入，结果按分档顺序稳定返回。
6. 提交核销必须达到或超过账龄门槛（含恰好等于），未达门槛返回 ErrBelowThreshold；核销金额必须大于零且不超过剩余余额，提交后条目进入待核销并锁定余额。
7. 核销单必须经审批才能执行，未审批执行返回 ErrNotApproved；审批人不能为空，重复审批返回 ErrInvalidTransition。
8. 执行核销生成可追溯档案，记录原发票、客户、金额、账龄天数、审批人与执行时点；全额核销后条目转已核销且只读，重复执行返回 ErrAlreadyWrittenOff。
9. 核销后登记回款只生成收回归档，先待入账再入账；原条目保持已核销，不复活发票，也不重新进入账龄，收回金额单独累计。
10. 快照导出与恢复保留应收条目、计提快照、核销单、档案与收回记录；恢复后查询与账龄结果一致，损坏载荷返回 ErrInvalidInput 且现有内容不变。
11. 部分核销后剩余余额仍按原到期日计算账龄，剩余部分不得重新起算账期，也不得重复计提，部分核销的审批仍按该条目逾期天数判断。
12. 关联方应收的核销审批级别高于普通客户，必须由指定级别审批人签批，级别不足返回 ErrNotApproved，不得以口头同意代替签批。

硬约束：核销门槛与审批缺一不可，已核销条目只读且退出账龄；同一账期计提幂等，计提、提交与执行按账期快照推进；核销审批期间余额锁定，回款入账不得改写核销档案，核销档案保留原始凭证；快照恢复要么全成要么全不成。

底稿要能逐笔复算：门槛前后两次提交、执行后的账龄合计、核销后回款的收回分录与原条目状态并排放；回款若让原发票重新出现在账龄表，终态就没有钉住。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-finance-10`，包名 `task`，源码文件 `finance_ar_writeoff.go`，测试位于 `tests/test_finance_ar_writeoff_test.go`。只使用标准库。
