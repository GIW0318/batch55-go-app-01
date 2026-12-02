# 连接代际 / 失败分级 / 下一步动作 对照表

模块：`gsb/batch55-go-app-integration-04`，包 `task`，全部用标准库实现（`sync` 串行锁、`sort` 排序、`time` 退避）。

串行保证：`IntegrationConnectedAccount` 内部用一把 `sync.RWMutex` 串行化同一连接的
`BeginRefresh` / `CompleteRefresh` / `Reauthorize` / `Revoke`；读入口（`Connection`、
`BackoffPlan`、`CheckGeneration`、`NextActionOf`、`Connections`）用读锁，可并发查询。
代际只在 `Reauthorize` 成功时加一，其余入口不改代际。

## 状态与动作对照表

| 状态 | 含义 | 代际 | 退避 | 下一步动作 | 可执行入口 |
| --- | --- | --- | --- | --- | --- |
| `connected` | 已连接（初始 / 刷新成功 / 重授权后） | 初始 1，重授权后递增 | `0` | `none` | `BeginRefresh`、`Revoke` |
| `refreshing` | 刷新中 | 当前代际 | 保持原值 | `none` | `CompleteRefresh`、`Revoke` |
| `retry_limited` | 受限重试（瞬时失败且未达上限） | 当前代际 | `1s → 2s`（≤ `MaxBackoff=16s`） | `retry_after_backoff` | 退避后 `BeginRefresh`、`Revoke` |
| `pending_reauth` | 待重新授权（永久失败或瞬时失败耗尽） | 当前代际 | `0`（不再安排退避） | `reauthorize` | 仅 `Reauthorize`、`Revoke` |
| `revoked` | 已撤销（含刷新进行中被撤销） | 冻结，不再递增 | `0` | `none` | 仅查询；`Revoke` 幂等 |

退避策略：`baseBackoff=1s` 起按失败次数指数翻倍，`backoff = min(1s << (attempts-1), 16s)`，
硬上限 `MaxBackoff = 16s`，单调不减。当前 `MaxRefreshAttempts=3`，实际计划值为 `1s、2s`，
第 3 次瞬时失败即耗尽并转 `pending_reauth`；策略本身在更高次数下同样封顶在 `16s`（见演示路径三）。

## 失败分级

| `detail` | `ClassifyFailure` 结果 | 状态推进 |
| --- | --- | --- |
| `invalid_grant`、`invalid_client`、`unauthorized_client`、`access_denied` | `permanent` | 立即 `pending_reauth`，退避归零 |
| `rate_limited`、`timeout`、`server_error` | `transient` | 累计 `Attempts`，`retry_limited` 或耗尽后 `pending_reauth` |
| 其他未知原因 | `transient`（默认保守重试） | 同上 |

## 三条运维路径（实测值，见 `integration_connected_account_demo_test.go`）

### 路径一：重新授权后的迟到结果

| 步骤 | 状态 | 代际 | 退避 | 动作 |
| --- | --- | --- | --- | --- |
| `Register` | `connected` | 1 | 0s | `none` |
| `BeginRefresh(1)` | `refreshing` | 1 | 0s | `none` |
| `CompleteRefresh(1, permanent, invalid_grant)` | `pending_reauth` | 1 | 0s | `reauthorize` |
| `Reauthorize` | `connected` | **2** | 0s | `none` |
| 迟到 `CompleteRefresh(1, success)` | `connected`（未变） | 2（未变） | 0s | `none` |

迟到结果返回 `Accepted=false` 且不报错；因为 `generation(1) != 当前代际(2)`，直接丢弃，
既不覆盖新代际，也不清空失败计数。

### 路径二：永久失败不再重试

| 步骤 | 状态 | 代际 | 退避 | 动作 |
| --- | --- | --- | --- | --- |
| `Register` | `connected` | 1 | 0s | `none` |
| `CompleteRefresh(1, permanent, access_denied)` | `pending_reauth` | 1 | 0s | `reauthorize` |
| 再次 `BeginRefresh(1)` | 拒绝：`ErrRefreshNotAllowed` | - | - | - |
| `BackoffPlan` | 返回 `0, nil`（不生成退避计划） | - | - | - |

永久失败立即转 `pending_reauth`、退避归零，唯一出路是 `Reauthorize`。

### 路径三：退避封顶

| 步骤 | 状态 | `Attempts` | 退避 | 动作 |
| --- | --- | --- | --- | --- |
| 第 1 次瞬时失败 | `retry_limited` | 1 | 1s | `retry_after_backoff` |
| 第 2 次瞬时失败 | `retry_limited` | 2 | 2s | `retry_after_backoff` |
| 第 3 次瞬时失败（达 `MaxRefreshAttempts`） | `pending_reauth` | 3 | 0s | `reauthorize` |
| 策略扩展：第 4/5/6 次（仅策略函数） | - | 4/5/6 | 8s / **16s / 16s（封顶）** | - |

任何计划值都不超过 `MaxBackoff=16s`；耗尽后退避归零、不再安排重试。

## 撤销后的入口错误矩阵

撤销可在任意状态（含 `refreshing`）执行，执行后状态冻结为 `revoked`、退避清零、动作 `none`。
刷新进行中被撤销时，随后到达的 `CompleteRefresh` 因撤销检查先于代际处理而直接报错，连接不会复活。

| 入口 | 已撤销连接上的返回 |
| --- | --- |
| `BeginRefresh` | `ErrConnectionRevoked` |
| `CompleteRefresh`（含在途结果） | `ErrConnectionRevoked` |
| `Reauthorize` | `ErrConnectionRevoked` |
| `Revoke` | `nil`（重复撤销幂等） |
| `Connection` / `Connections` | 正常返回，状态字段为 `revoked` |
| `CheckGeneration` | 正常按当前冻结代际校验（旧代际仍为 `ErrStaleGeneration`） |
| `BackoffPlan` | 返回 `0, nil`（撤销时已清零） |
| `NextActionOf` | 返回 `revoked, none, nil`（不返回空动作） |

## 其他入口错误速查

| 场景 | 错误 |
| --- | --- |
| `Register` 任一参数为空 | `ErrInvalidConnection` |
| `Register` 编号重复 | `ErrConnectionExists` |
| 未知编号（`BeginRefresh`/`CompleteRefresh`/`Reauthorize`/`Revoke`/`BackoffPlan`/`CheckGeneration`/`NextActionOf`） | `ErrConnectionNotFound` |
| 旧代际 `BeginRefresh` / `CheckGeneration` | `ErrStaleGeneration` |
| 旧代际 `CompleteRefresh` | 不报错，返回 `Accepted=false` 的当前状态快照 |
| 状态非 `connected`/`retry_limited` 时 `BeginRefresh` | `ErrRefreshNotAllowed` |
| 非 `pending_reauth` 状态 `Reauthorize` | `ErrReauthNotAllowed` |
| 未知刷新结果值 | `ErrUnknownOutcome` |

## 验证方式

```bash
cd batch55-go-app-integration-04
go test ./... -count=1 -race -v
```

`go test -run TestOpsHandoffDemo -v` 会逐条打印上表三条路径与撤销矩阵的实时代际、退避、动作。
