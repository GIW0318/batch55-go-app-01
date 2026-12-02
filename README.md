# batch55-go-app-success-10

## 题面

客户成功与法务的联合复盘会上，三张单子被并排放在桌上：第一张是流失客户的赢回报价，价格用的是流失三个月后发布的新政策，比流失时承诺价低了两成；第二张的流失周期在系统里找不到条款快照，销售却按当前政策现签了一份；第三张同一个流失周期被赢回两次，产出两份新合同，旧周期一直没关。问题落在模块 `gsb/batch55-go-app-success-10` 的文件 `success_winback_eligibility.go`，包名 `task`，核心类型 `SuccessWinbackEligibility`。流失时点、条款快照、冷却期、报价与周期关闭必须绑成一条链。关键方法签名：
NewSuccessWinbackEligibility(cfg WinbackConfig) *SuccessWinbackEligibility
Config() WinbackConfig
SetNow(now time.Time)
MarkChurn(customerID string, terms *ContractTerms) (ChurnCycle, error)
PublishPolicy(policy Policy) (Policy, error)
CheckCooldown(customerID string) (Eligibility, error)
QuoteFromSnapshot(cycleID string) (WinbackQuote, error)
AcceptWinback(quoteID string) (WinbackResult, error)
RejectQuote(quoteID, reason string) (WinbackQuote, error)
CloseCycle(cycleID, reason string) (ChurnCycle, error)
ExplainEligibility(customerID string) (EligibilityExplanation, error)
CycleState(cycleID string) (ChurnCycle, bool)
CyclesForCustomer(customerID string) []ChurnCycle
ContractFor(cycleID string) (Contract, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 登记流失校验客户标识，流失时刻取当前时钟；提供条款时当场冻结快照，保存段位、月价、期限、折扣与政策版本；未提供条款时显式记下快照缺失，不能事后补当前政策。
2. 同一客户已有未关闭的流失周期时再次登记流失返回 ErrCycleOpen；新周期从冷却中开始，周期标识唯一；客户以新主体重新注册时按新客户建档，旧主体的流失周期不因此关闭或合并。
3. 冷却期固定九十天，按流失时刻计算结束点；未到结束点返回不可用、原因为 cooldown，到达后周期转可赢回、原因为 eligible；查询同时返回快照状态。
4. 赢回报价只能在冷却结束后生成，冷却中返回 ErrCooldownActive，已赢回或已放弃的周期返回 ErrCycleClosed，快照缺失返回 ErrSnapshotMissing。
5. 发布政策拒绝版本号小于一的记录并返回 ErrInvalidPolicy；报价只复制冻结快照中的条款与价格，不读取流失后政策；记录快照状态与创建时刻。
6. 接受要求报价仍在草稿、周期可赢回且快照已冻结；接受与新合同生成、周期关闭、报价转已接受在同一提交完成。
7. 新合同沿用报价中的快照条款，生效时刻取接受时刻，合同标识唯一并关联原周期；期限与价格不因新政策重算。
8. 同一周期只能赢回一次；已赢回时再接受另一个报价返回 ErrCycleClosed，即使报价在赢回前已生成。
9. 拒绝报价只置当前报价为已拒绝并记录原因，不关闭周期；周期仍可赢回并重新生成报价。
10. 主动关闭把周期置为已放弃并记录原因；关闭后生成报价或接受赢回都返回 ErrCycleClosed。
11. 资格解释输出冷却结束点、快照状态与不可用原因，原因码与 CheckCooldown 一致；可用时给出周期标识与快照状态，不可用时给出明确原因。
12. 快照保存周期、快照内容、报价与新合同，恢复后周期状态、合同关联与冷却时钟不变；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
硬约束：登记流失与快照冻结在同一临界区完成，条款快照只读且绑定流失时刻；接受赢回、生成合同与关闭周期在同一临界区完成，同一周期并发赢回只能有一个成功；每流失周期最多赢回一次；快照缺失时赢回不可用，不允许按当前政策现签；新合同从生效日重新起算；快照恢复要么全成要么全不成。交付一份流失周期台账：每个周期一行，写清流失时刻、快照状态、冷却结束点、报价引用、赢回结果与新合同生效日。台账里出现流失后政策条款，就说明报价绕过了流失时点。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-success-10`，包名 `task`，源码文件 `success_winback_eligibility.go`，测试位于 `tests/test_success_winback_eligibility_test.go`。只使用标准库。
