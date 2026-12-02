# batch55-go-app-integration-07

## 题面

开发者大会现场，合作方订阅已批准却调不通，已退订应用的旧密钥还能用，降档后的配额却当场生效把在跑的调用掐断。订阅绑定产品版本与速率计划，审批通过才签发消费者凭据，退订先停新调用再回收凭据，计划变更只在账期边界生效，凭据只对已签发的订阅有效。请在模块 `gsb/batch55-go-app-integration-07` 的 `integration_api_product_subscription.go` 实现 `IntegrationApiProductSubscription`，管理产品版本、订阅、凭据、调用校验与速率计划。

签名：`NewIntegrationApiProductSubscription()`；`RegisterPlan(string,int) (Plan,error)`；`PublishProductVersion(string,string,time.Time) (ProductVersion,error)`；`ApplySubscription(string,string,string,string,time.Time,time.Time) (Subscription,error)`；`IssueCredential(string,time.Time) (Credential,error)`；`Unsubscribe(string,time.Time) (Subscription,error)`。

行为：
1. 速率计划配额为正且编号唯一，配额不能为零或负数；产品版本发布后生效，同一产品同一版本重复发布报错，版本下线后不能再被新订阅引用。
2. 订阅只能引用生效版本与已注册计划，账期起止合法且结束晚于开始；订阅记录产品、版本、计划与应用，提交后进入待审批。
3. 只有待审批订阅可以批准或拒绝；被拒订阅不签发任何凭据，拒绝理由必须留痕，审批人一并记录，已批准订阅不能再改判拒绝。
4. 凭据签发以批准为前置，未批准、已退订或已拒绝的订阅都拒绝签发；同一订阅只签发一份凭据，凭据有效期跟随账期。
5. 调用校验要求凭据有效且订阅处于已签发状态，退订后旧凭据立即失效，不得继续放行；校验按调用时刻判定，失败要区分凭据过期与订阅失效。
6. 退订立即停止新调用并回收凭据，订阅与凭据同时转为已回收；回收动作先于任何后续调用判定，退订后不再产生新凭据。
7. 计划变更只在账期结束边界切换，当前账期内的计划与配额保持不变，降档不得立刻掐断已批准配额，下一账期按新计划执行。
8. 同一应用对同一产品只保留一个有效订阅；重复申请按已存在处理，不产生第二份待审记录，也不重复签发凭据，原订阅的账期与计划都不变。
9. 历史订阅只追加不覆盖，退订与重新申请形成新的记录，旧记录的审批、凭据与回收状态保持可查，旧记录不可删除。
10. 审批期间产品版本被下线时，不得凭旧批准签发凭据，必须重新确认版本后再走签发，原批准不自动失效但签发被挡。
11. 订阅状态查询同时返回订阅状态、凭据状态与凭据有效期；调用校验失败要能指出是凭据问题还是订阅问题，历史订阅按应用与产品可查，查询结果按账期与版本归档。

硬约束一（前置顺序）：批准先于签发、签发先于调用、退订先停新调用再回收凭据，顺序不得颠倒。硬约束二（账期与追加）：计划变更只在账期边界生效，当前账期配额不动；订阅与凭据记录只追加，历史不可改写。

交付：`go test ./...` 的 15 个用例全过，测试文件保持原样；自查退订与调用并发时已回收凭据不放行。

## 运行方式

```bash
cd batch55-go-app-integration-07
go test ./...
```

- 模块路径：`gsb/batch55-go-app-integration-07`
- 包名：`task`
- 源文件：`integration_api_product_subscription.go`
- 测试文件：`tests/test_integration_api_product_subscription_test.go`
