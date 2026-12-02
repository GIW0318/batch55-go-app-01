# batch55-go-app-finance-06

- 模块路径：`gsb/batch55-go-app-finance-06`
- 包名：`task`
- 实现文件：`finance_commission_accrual.go`
- 测试目录：`tests/`

## 题面

<!-- prompt-start -->
季度对账时，财务发现三月订单已按 5% 计提 50 元，四月计划升到 8% 后旧订单被重算成 80 元；一笔 200 元退货只冲订单额没冲佣金；一位离职销售的订单在归属转移后金额又被重算，工资单与总账因此对不上。佣金按成交时计划快照计提的规则早就写在制度里，制度要求按成交时点的计划版本锁定费率，后续计划换版只对新订单生效，系统却没有守住。请在模块 `gsb/batch55-go-app-finance-06` 的 `finance_commission_accrual.go` 实现 `FinanceCommissionAccrual`。

接口：`NewFinanceCommissionAccrual() *FinanceCommissionAccrual`；`RegisterPlan(CommissionPlan) error`；`BindOwner(string, string) error`；`Accrue(string, string, string, Cents) (CommissionEntry, error)`；`RegisterPayment(string, Cents) (PaymentResult, error)`；`MoveToSettleable(string) (Cents, error)`；`Settle(string, Cents) (Cents, error)`；`RegisterReturn(string, string, Cents, string) (ReversalEntry, error)`；`RegisterRecovery(string, string, Cents, string) (ReversalEntry, error)`；`TransferOwner(string, string) (TransferResult, error)`；`Balance(string) (Balance, error)`；`Entry(string, string, string) (CommissionEntry, bool)`；`PlanSnapshot(string) (CommissionPlan, error)`。

行为：
1. 计划按标识与版本保存，新版生效旧版被替代，低于当前版本的登记被拒；版本号只增不减，查询返回当前生效版本，同一计划标识的版本回退登记被拒。
2. 计提前必须已绑定归属人，条目记录订单额、计划标识、版本、费率与归属人；同一订单行同一计划再次计提返回已计提，不生成第二条。
3. 换版只影响新订单，已计提条目保持原费率与原版本，不按新比例重算，查询条目仍能看到当时的计划快照，条目上的费率与版本不随后续计划变化。
4. 退货按原比例生成负分录，冲减不超过剩余可冲减额；跨期退货的期间记在分录上，不重算原计提，也不改原费率。
5. 回款先登记，再按回款进度把净计提转待结算；未登记回款就转待结算被拒；回款可以分批登记，累计回款与订单额的关系要能核对。
6. 结算只从待结算扣减，结算后条目只读；已结算条目不能直接退货冲减，只能由追偿分录冲减，追偿金额不超过已结算额。
7. 归属转移只改归属人并记录转移状态，计提额、费率、版本与冲减额都不变；转移前后的条目金额可以逐笔核对。
8. 余额返回已计提、已冲减、待结算、已结算与未结净额，始终满足已计提减已冲减等于未结净额加已结算；余额各分项都来自条目与分录，不允许用汇总覆盖明细。
9. 部分回款按条目版本串行计算可转待结算额，同一订单多次回款不能把同一段佣金转两次；分批比例按净计提与回款进度对应。
10. 零额、负额、未知计划与未知订单返回对应错误，不生成零额分录，也不留下半条记录，非法输入不改变任何余额。
11. 坏账冲减只冲未结算部分，已结算部分走追偿；同一订单行的冲减与追偿合计不超过原计提额。
12. 计划换版与计提并发时，条目只能锁定一个版本；重复计提、重复回款与重复冲减要么幂等返回首次结果，要么明确拒绝，都不产生第二份金额。

硬约束：同一订单行同一计划只计提一次，重复与并发只留一条且只算一次；退货冲减不超过原计提额；已结算条目只能由追偿分录冲减；回款、转结算与余额查询对同一订单串行，不得看到半条记录。交付实现，`go test ./...` 全部通过。
<!-- prompt-end -->

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

测试位于 `tests/test_finance_commission_accrual_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-finance-06"` 引用实现。
