# 外部账号连接刷新代际

## 题面

周四凌晨，外部日历、邮箱和企业网盘三个连接器同时报刷新失败，值班同事看到监控里一片红色：有的连接收到永久失效的拒绝，程序却按固定间隔继续重试，把外部方的限流额度耗尽；有的连接在重新授权成功后，几分钟前发出的旧刷新结果才回来，把新凭据又覆盖成旧的；还有一条连接被用户主动撤销后，后台仍在安排下一次刷新。厂商工程师要求把连接代际、失败分级与下一步动作放在同一张表里。

请在模块 `gsb/batch55-go-app-integration-04` 的 `integration_connected_account.go` 中实现 `IntegrationConnectedAccount`，包名 task。入口包括：

Register(id, userID, provider, externalTenant string) (AccountConnection, error)
BeginRefresh(id string, generation int) (AccountConnection, error)
CompleteRefresh(id string, generation int, outcome RefreshOutcome, detail string) (RefreshResult, error)
ClassifyFailure(detail string) RefreshOutcome
BackoffPlan(id string) (time.Duration, error)
Reauthorize(id string) (AccountConnection, error)
Revoke(id string) error
Connection(id string) (AccountConnection, bool)
CheckGeneration(id string, generation int) error
Connections(userID string) []AccountConnection
NextActionOf(id string) (ConnectionState, string, error)

连接状态为已连接、刷新中、受限重试、待重新授权、已撤销；刷新结果为成功、瞬时失败、永久失败；下一步动作使用 none、retry_after_backoff、reauthorize 三个值。

行为要求：
1. Register 要求编号、用户、提供方与外部租户均非空，任一为空返回 ErrInvalidConnection；连接初始为已连接、代际一、动作为 none；重复编号返回 ErrConnectionExists。
2. BeginRefresh 只接受当前代际；旧代际返回 ErrStaleGeneration，代际正确但状态不是已连接或受限重试时返回 ErrRefreshNotAllowed。刷新中状态的动作保持 none。
3. CompleteRefresh 收到旧代际结果时不改变连接，返回 Accepted 为 false 的结果且不报错；只有当前代际的结果才会推进状态。未知连接返回 ErrConnectionNotFound，未知刷新结果返回 ErrUnknownOutcome。
4. 当前代际刷新成功回到已连接，失败计数清零，退避归零；BackoffPlan 对未知连接返回 ErrConnectionNotFound。
5. ClassifyFailure 把 invalid_grant、invalid_client、unauthorized_client、access_denied 判为永久失败，把 rate_limited、timeout、server_error 判为瞬时失败，未知原因按瞬时失败处理。
6. 永久失败立即转待重新授权，动作变为 reauthorize，退避为零，并且不再接受 BeginRefresh。
7. 瞬时失败累计失败次数并进入受限重试，退避按连接声明的退避策略执行并受策略上限约束；动作变为 retry_after_backoff。
8. 瞬时失败达到最大尝试次数后同样转待重新授权，不再安排退避。
9. Reauthorize 只允许待重新授权状态调用；成功后递增代际、回到已连接并清空失败次数与退避，其他状态返回 ErrReauthNotAllowed。
10. Revoke 把连接置为已撤销；已撤销连接的任何刷新、重新授权都返回 ErrConnectionRevoked，重复撤销幂等。
11. CheckGeneration 在当前代际返回 nil，旧代际返回 ErrStaleGeneration，未知连接返回 ErrConnectionNotFound；NextActionOf 同步返回状态与下一步动作，未知连接同样返回 ErrConnectionNotFound，不返回空动作。
12. Connections 按用户返回该用户的全部连接，同一用户的多个外部租户连接按外部租户与编号排序，不返回其他用户的记录；Connection 对未知编号返回 false。

硬约束：同一连接的刷新开始、结果回填、重新授权与撤销必须串行，代际只能在重新授权成功时加一；旧代际的迟到结果既不能覆盖新代际，也不能清空失败计数。刷新进行中被撤销的连接，后续结果不得让它复活。退避必须有硬上限，永久失败后不得再生成退避计划。

运维交接以对照表为准：每次操作后状态与动作必须成对可查，全部用标准库实现；重新授权后的迟到结果、永久失败不再重试、退避封顶三条路径要逐条演示。表中每一行写明代际、退避与可执行动作，并标出连接被撤销后哪些入口返回错误。

## 运行方式

```bash
cd batch55-go-app-integration-04
go test ./... -count=1
```

模块路径：`gsb/batch55-go-app-integration-04`
包名：`task`
