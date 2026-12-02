# batch55-go-app-success-05 / success_coterm_renewal

模块路径：`gsb/batch55-go-app-success-05`
包名：`task`
实现文件：`success_coterm_renewal.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-success-05` 导入实现）

## 题面

季度续约复盘时，商务把同一客户的三份订阅合同摊开：三份合同到期日分别是月底、下月中和三个月后，客户要求合成一个共同终止日；运营按剩余天数手工折算，结果两份子项相加比汇总多出几百元；另一个客户明确说有一份订阅不参与合并，系统仍把它算进折算金额；还有一张合并单已经生效，客户回头要求拆回原订阅。问题落在模块 `gsb/batch55-go-app-success-05` 的 `success_coterm_renewal.go`，包名 `task`，类型 `SuccessCotermRenewal`。它登记独立订阅，按共同终止日草拟合并单，排除不参与的子订阅，按剩余天数折算金额并推动确认、撤回与生效。关键方法签名如下：

NewSuccessCotermRenewal(cfg CotermConfig) *SuccessCotermRenewal
Config() CotermConfig
SetNow(now time.Time)
RegisterSubscription(sub Subscription) (Subscription, error)
Draft(orderID, customer string, commonEnd time.Time, subscriptionIDs []string) (CotermOrder, error)
AddSubscription(orderID, subscriptionID string) (CotermOrder, error)
ExcludeSubscription(orderID, subscriptionID string) (CotermOrder, error)
QuoteProration(orderID string) (ProrationQuote, error)
Confirm(orderID string) (CotermOrder, error)
Withdraw(orderID string) (CotermOrder, error)
Activate(orderID string) (CotermOrder, error)
ExplainBreakdown(orderID string) ([]BreakdownItem, error)
Order(orderID string) (CotermOrder, bool)
Subscription(subscriptionID string) (Subscription, bool)
UpgradeSubscription(subscriptionID string, dailyPriceCents int64, expiresAt time.Time) (Subscription, error)
RefundSubscription(subscriptionID, refundID string) (Subscription, error)
MoveCustomer(subscriptionID, newCustomer string) (Subscription, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：

1. 订阅登记要求订阅号、客户、产品非空且订阅号唯一，到期日在业务时钟之后、日价大于零；字段非法返回 ErrInvalidSubscription，重复返回 ErrSubscriptionExists，成功为独立状态。
2. 草拟合并单要求单号唯一、客户非空、共同终止日不早于所选订阅中最晚的到期日，初始订阅集合非空且不超过上限；终止日过早返回 ErrCommonEndTooEarly，超限返回 ErrTooManySubscriptions。
3. 只有草稿阶段可以追加或排除订阅，非草稿追加返回 ErrOrderState；追加只收独立且同客户的订阅，已并入其他单返回 ErrNotIndependent，并发草拟同一订阅返回 ErrSubscriptionMerged，客户不符返回 ErrCustomerMismatch，未知订阅返回 ErrSubscriptionNotFound。
4. 排除的订阅保持独立、不进入折算，排除后仍可查询原到期日与价格；全部订阅被排除后报价返回 ErrNoSubscriptions，整单不得确认。
5. 折算按业务时钟到各订阅到期日的剩余天数乘以当日日价，金额以分保存并等价保留两位小数；每个子项金额等于日价乘剩余天数，汇总严格等于各子项之和。
6. 确认冻结订阅集合、共同终止日与折算总额，之后不能再增删订阅；非草稿或空集合确认返回 ErrOrderState，确认时重新校验共同终止日。
7. 撤回只允许在生效前整单执行，撤回后全部并入订阅恢复独立，排除项保持原状；已生效撤回返回 ErrAlreadyEffective，重复撤回返回 ErrOrderState。
8. 生效只允许已确认的合并单，生效后子订阅终止且只读，不能再拆回或单独排除；生效后排除与撤回返回 ErrAlreadyEffective，追加仍按非草稿返回 ErrOrderState，重复生效返回 ErrOrderState。
9. 子订阅在合并期间升级时，升级先生效并更新到期日与日价，折算按升级后的版本重新计算；已确认单遇到升级需重开报价并再次确认。
10. 合并期间发生退款时，该订阅退出合并单并恢复独立，其余订阅按原计划继续，折算金额按剩余子项重算；整单已生效的退款只终止该子订阅，不回滚其他子订阅。
11. 客户层级变更时，合并单仍归签约主体，不随客户组织层级迁移；层级变更后的新订阅要进入合并必须重新草拟，不能直接挂到旧单。

硬约束：同一订阅最多归属一张未撤回的合并单，草拟与追加并发时只能有一个成功；生效与撤回互斥，同一单并发操作只允许一个结果。共同终止日与 20 个子订阅上限都是硬边界。快照保存订阅、合并单、折算子项与状态，恢复后已生效单不得撤回，损坏载荷返回 ErrBadSnapshot 且现有内容不变。

交付时给出每个子订阅的剩余天数、折算金额与汇总表；排除、撤回和生效三条路径各复跑一次，折算总额必须等于各子项之和。

## 运行方式

```bash
cd batch55-go-app-success-05
go test ./...
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
