# batch55-go-app-success-02 / success_risk_signal_case

模块路径：`gsb/batch55-go-app-success-02`
包名：`task`
实现文件：`success_risk_signal_case.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-success-02` 导入实现）

## 题面

<!-- prompt-start -->
续约季第一周，客户成功团队在周会上并排打开三张账户卡片：第一张只有一条低权重登录异常，系统却直接开了风险案，销售当天就收到跟进提醒；第二张的立案权重来自五条信号，其中两条已经到期，权重却没有下降，案卷一直挂在处理中；第三张更奇怪，客户刚续约成功，案卷仍停在处理中，第二天旧信号又被重新累计。运营把卡片翻到背面，发现每条信号只有权重，没有归属账户，也没有关案依据。问题落在模块 gsb/batch55-go-app-success-02 的 success_risk_signal_case.go，包名 task，类型 SuccessRiskSignalCase，负责风险信号累计、案卷开启、关案依据与误报冷却。关键方法签名如下：

NewSuccessRiskSignalCase(threshold int) *SuccessRiskSignalCase
IngestSignal(accountID, signalKey, signalType, source string, weight int, expiresAt, at time.Time) (RiskSignal, error)
Accumulate(accountID string, now time.Time) (int, error)
OpenCase(accountID string, at time.Time) (RiskCase, error)
ResolveSignal(signalKey string, at time.Time) error
ExpireSignals(accountID string, now time.Time) ([]string, error)
CloseCase(accountID, basis string, at time.Time) (RiskCase, error)
MarkFalsePositive(accountID string, at time.Time) (RiskCase, error)
MarkChurned(accountID, reason string, at time.Time) (RiskCase, error)
RecordRenewalOutcome(accountID string, outcome RenewalOutcome, at time.Time) (RiskCase, error)
Case(accountID string) (RiskCase, bool)
Signal(signalKey string) (RiskSignal, bool)
ExplainRisk(accountID string) ([]RiskContribution, string, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要做到的行为：
1. 信号按信号键幂等，空账户、空信号键或非正权重返回 ErrInvalidSignal；首次登记为账户建立观察态案卷，信号记在产生它的账户上。
2. 累计只对活跃且未到期的信号求和，已解除与已到期的信号不计入；同一信号键重复登记不重复加权，权重以首次为准。
3. 累计权重低于阈值时开案返回 ErrThresholdNotMet，案卷保持观察态；达到或超过阈值才进入已立案，并记录信号条数与总权重。
4. 每个账户同时活跃的信号最多 20 条，超过返回 ErrSignalLimit 且不写入新信号；关案后新信号仍可登记，不得丢弃。
5. 单条信号解除或到期只减少对应权重并把案卷推进到处理中，不自动关案；活跃集合仍有信号时案卷保持打开。
6. 关案只在活跃信号集合为空时允许，还有活跃信号返回 ErrCaseNotClosable；关案要记录关案依据与时刻。
7. 续约成功强制关案为已化解，即使还有活跃信号也不再等待清零，旧信号不再继续累计；关案依据记为 renewal_success，案卷状态与依据要能回查。
8. 续约失败与客户注销先记录结果，案卷不自动终结；必须再调用流失入口才进入已流失终态，终态后拒绝重新开案。
9. 误报关案把案卷置为已误报、关案依据记为 false_positive，并写入 30 天冷却，冷却内同账户同类型信号不重新开案，返回 ErrFalsePositiveCooldown。
10. 冷却内出现不同类型的新信号时允许重新开案，旧冷却只约束原类型；重新开案产生新的案卷标识与新的立案时刻。
11. 续约成功与信号全部解除同时到达时，以续约成功优先，案卷关为已化解，不再等待信号清零。
12. 父子账户的信号各自记在产生它的账户，父账户不自动继承子账户信号；导出与恢复保留信号、案卷、续约结果与冷却记录，损坏载荷返回 ErrBadSnapshot。

硬约束：开案阈值固定为构造时给定值；每案最多 20 条活跃信号；误报冷却 30 天，冷却内同账户同类信号不重新开案；续约成功强制关案；续约失败或客户注销必须走已流失终态；信号登记、累计与关案在同一临界区推进，解释结果不得出现半份权重。

请交付 success_risk_signal_case.go 的实现、案卷权重明细、三种关案依据的对照，以及一次恢复后的冷却回查。
<!-- prompt-end -->

## 运行方式

```bash
cd batch55-go-app-success-02
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
