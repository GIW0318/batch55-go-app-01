# 期末外币重估、下期冲回与结算损益

## 模块

模块路径 `gsb/batch55-go-app-finance-05`，包名 `task`，实现文件 `finance_fx_revaluation.go`，核心类型 `FinanceFxRevaluation`。

## 题面

月末关账后的第一张差异表上，外币账户的余额比总账多出一倍：上一期已经按期末汇率重估过的金额，下期首日没有冲回，新的重估又叠了一层；另一笔结算在重估之后完成，损益却把已经确认过的汇率差又算了一遍；同一个账户同一期间还被允许算出第二个重估批次。请在模块 `gsb/batch55-go-app-finance-05` 的 `finance_fx_revaluation.go` 中实现 `FinanceFxRevaluation`，把期末、下期首日与结算三个时点分开。关账组要求把重估、冲回、结算三个环节的期间归属和金额守恒一次讲清，重估明细要能按账户与期间逐条追溯。

公开入口如下：`NewFinanceFxRevaluation() *FinanceFxRevaluation`、`RegisterAccount(accountID, currency string, balance int64, bookRate float64) error`、`SetPeriodRate(currency, period string, rate float64) error`、`PeriodRate(currency, period string) (float64, error)`、`CalculateRevaluation(accountID, period string) (RevaluationBatch, error)`、`PostBatch(batchID string) error`、`RunReversals(period string) ([]JournalEntry, error)`、`RegisterSettlement(accountID string, amount int64, rate float64) (SettlementResult, error)`、`BookValue(accountID string) (int64, error)`、`Balance(accountID string) (int64, error)`、`RevaluedQuantity(accountID string) (int64, error)`、`Batch(accountID, period string) (RevaluationBatch, error)`、`PeriodEntries(period string) ([]JournalEntry, error)`、`VoidBatch(batchID string) error`、`Snapshot() ([]byte, error)`、`Restore(data []byte) error`。

1. 登记外币账户时记录外币余额与账面汇率；账面价值按外币余额乘账面汇率计算。
2. 期末汇率按币种与期间单独登记，期间格式为 YYYY-MM；同一账户同一期间只能存在一个重估批次，重复计算直接拒绝。
3. 计算重估时按外币余额乘期末汇率减当前账面价值得出差额，同时生成下期首日冲回的镜像分录，两条分录分属不同期间，金额相等、方向相反。
4. 过账后才把期末汇率应用到账户，并登记重估分录；冲回分录在过账时一并登记为待执行，生效日期固定为下期首日。
5. 下期首日执行冲回，账户账面汇率回到重估前水平，批次转已冲回；在错误期间执行冲回不产生任何分录，同一批次只能冲回一次，重复冲回不产生分录。
6. 冲回前重复过账拒绝；已冲回批次不能再过账或再生成分录。
7. 结算损益只按尚未重估的余额计算，结算汇率与账面汇率之差乘以未重估数量；已经重估的部分不再重复计入。
8. 结算金额不得超过账户剩余外币余额；结算后余额、账面价值与重估数量同步递减。
9. 同一期间多次结算按发生顺序累计，每次只对当时未重估的部分计损益。
10. 期间重开后，已冲回分录按原批次归属保留，不因重开再次过账。
11. 多币种账户部分结算时，余额按币种分别分摊，不用一个币种的汇率折算另一个币种。
12. 重估批次作废后，其冲回分录归入作废批次，不再参与后续期间冲回。

硬约束：冲回分录必须落在下一期间首日，且与重估分录成对登记；同一账户同一期间的批次唯一；结算损益只处理未重估部分，已重估差额不得二次入账。过账、冲回与结算对同一账户串行，查询余额与期间明细时不得看到只过账一半的批次；快照恢复后批次状态、账面汇率和已重估数量必须与中断前一致。任何一次重估失败都要整批回滚，不能留下只有重估分录而没有冲回分录的半套账。冲回不只是余额回转，还要留下可核对的分录与期间归属。批次、分录与账户余额在同一个事务边界内更新。

最终交付源码、本期重估与冲回的分录清单和一张期间边界表；表里逐笔标明分录所属期间、冲回生效日与未重估余额。

## 运行方式

```bash
cd batch55-go-app-finance-05
go test ./... -count=1
```
