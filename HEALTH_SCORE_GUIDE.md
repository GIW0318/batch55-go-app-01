# 健康分快照实现说明（batch55-go-app-success-01）

- 模块 / 包：`gsb/batch55-go-app-success-01` / `task`
- 实现文件：`success_health_snapshot.go`，核心类型 `SuccessHealthSnapshot`
- 验证：`go test ./... -count=1` 全部通过；`go test ./... -count=1 -race` 通过；并发发布用例 30 轮重复无抖动。

## 1. 续约例会的三张表：以哪一版为准

**对外承诺的唯一版本 = 发布当时冻结的 `HealthSnapshot`。** 通过 `Snapshot(accountID, date)` 与 `Trend(accountID, dates)` 读到的分数、分项值/权重、权重版本、状态与替代链，都是 `PublishSnapshot` 临界区内写入、之后不可改写的记录。`Score` / `ExplainScore` 是用“当前最新证据 + 当前权重版本”做的实时试算，回答“现在算出来是多少”，**不**回答“当时承诺的是多少”。

例会三天的问题与本实现的对应关系：

| 例会现象（旧缺陷） | 根因 | 本实现的行为 |
| --- | --- | --- |
| 周二只有两个分项有数据，总分按零分算成三十多 | 缺失分项被当作 0 分参与全权重求和（`39` 之类的伪分） | 缺失/过期分项先剔除，剩余权重重新归一；且有效分项少于 3 个时 `PublishSnapshot`/`Score` 直接返回 `ErrInsufficientComponents`，不产出伪快照 |
| 周三迟到的使用数据进来，历史快照跟着变 | 发布快照引用了可变证据 | 发布时把每个分项的 `Value/Weight/Source` 拷进快照；迟到数据只覆盖当前证据，只能被次日快照读取，已发布快照永不回写 |
| 周四调整权重后，回看旧快照分数对不上 | 旧快照只存了日期、没钉住权重版本与分项权重 | 每个快照保存 `WeightVersion` 与当次 `Components[].Weight`；`SetWeights` 只切换当前版本，旧快照永远按原版本/原贡献呈现 |

## 2. 合成公式与重归一

五个分项按固定顺序求值：`usage`、`support`、`billing`、`engagement`、`nps`。

对某一评估时刻 `now`，分项 `i` 为**有效**当且仅当：

1. 账户下存在该分项证据；
2. `CollectedAt <= now < ExpiresAt`（未采集或已过期都不参与；过期时刻按“到点即失效”处理）。

设有效分项集合为 `V`，权重版本中对应权重为 `w_i`，证据值为 `v_i`（0–100），则：

```
score = Σ_{i∈V} (w_i · v_i) / Σ_{i∈V} w_i
```

即：**先剔除缺失与过期分项，再把剩余权重归一到和为 1**。缺失数据永远不会被当成 0 分。被剔除的分项（缺失或过期）按固定顺序进入 `Excluded`，并出现在 `ExplainScore` 的 `Excluded` 中，绝不混入 `Included` 与总分。

硬门槛：`len(V) >= 3` 才允许发布；`Score` 同样在不足 3 个有效分项时返回 `ErrInsufficientComponents`（官方测试 `TestFewerThanThreeComponentsRejected` 同时约束了发布与试算）。

数值示例（权重 `w1`/`test-weights-v1`：`0.30 / 0.25 / 0.20 / 0.15 / 0.10`）：

- 三个有效分项 `usage=80, support=60, nps=70`（官方 `TestMissingComponentsRenormalize`）：
  分子 `80·0.30 + 60·0.25 + 70·0.10 = 46`，剩余权重和 `0.65`，得分 `46/0.65 ≈ 70.77`，而不是把缺失两项当 0 得到的 `46`。
- 五项齐全 `80/60/90/50/70`：分子 `24+15+18+7.5+7 = 71.50`，分母 `1.00`，得分 `71.50` → 观察（`50 ≤ score < 75`）。
- `engagement=50`（权重 `0.15`）在发布前过期：有效四项权重和 `0.85`，分子 `64.00`，得分 `64/0.85 ≈ 75.29` → 正常；`engagement` 记入快照 `Excluded`。

状态分档（`AccountState` 与快照状态判定一致）：`score >= 75` → `normal`；`50 <= score < 75` → `watch`；`< 50` → `risk`。

## 3. 权重版本治理

- 开箱自带不可变默认版本 `w1`（权重同 `0.30/0.25/0.20/0.15/0.10`），`NewSuccessHealthSnapshot()` 后即可 `ResolveWeights("w1")`。
- `SetWeights(version, weights)` 登记前强制校验（`success_health_snapshot.go:205`）：
  - 版本号非空；权重表非空；键必须是五个已知分项，否则 `ErrUnknownComponent`；
  - 每个权重必须是有限正数，否则 `ErrInvalidWeights`；
  - 单个权重 `> 0.40` 拒绝并返回 `ErrWeightTooHigh`（恰好 `0.40` 允许）；
  - 全套权重之和与 1 的偏差超过 `1e-9` 返回 `ErrInvalidWeights`；
  - 任一校验失败都不写入、不切换当前版本。
- 登记时对 map 做防御性拷贝；`ResolveWeights` 返回拷贝，调用方篡改不会污染版本库。版本一旦登记即固定。
- `SetWeights` 成功后把该版本设为 **current**；此后 `PublishSnapshot` 冻结的 `WeightVersion` 与每个 `ScoreComponent.Weight` 都取自当前版本。
- 已发布快照不持有对版本表的引用依赖：它自带权重副本，因此之后改权重、甚至 `Dump/Load`，历史分数与分项贡献都不变。
- 周四切换到 `wv2 = {usage:0.40, support:0.20, billing:0.20, engagement:0.10, nps:0.10}`（合法：和为 1、上限恰好 0.40）后，同样证据的新快照得分为 `74.00`；而周三快照仍为 `77.50`（v1）、周二快照仍为 `71.50`（v1）。用新权重重算旧快照会得到不同数字，正是“回看对不上”的来源；本服务以快照钉住的版本为准。

## 4. 迟到数据进入次日快照：前后对照

以下数字来自官方测试 `TestLateDataOnlyEntersNextSnapshot` 的同构数据，并已在实现上实测断言（容差 `0.005`）。账户 `acct-8`，权重版本 `test-weights-v1`。

**采集与发布时间线**

```
2026-12-01 08:00  采集五项证据（均 2026-12-31 过期）：u=80 s=60 b=90 e=50 n=70
2026-12-01 09:00  PublishSnapshot(2026-12-01)  -> 周二快照冻结：71.50（watch）
2026-12-02 08:00  迟到的 usage 证据到达：usage=100（覆盖当前证据，采集时刻 12-02 08:00）
2026-12-02 09:00  PublishSnapshot(2026-12-02)  -> 次日快照：77.50（normal）
```

**前后对照（同一账户、同一权重版本，仅 usage 迟到值变化）**

| 分项 | 权重(v1) | 周二快照发布时取值 | 周二贡献 `w·v` | 周三次日快照取值（迟到后） | 周三贡献 `w·v` |
| --- | ---: | ---: | ---: | ---: | ---: |
| usage | 0.30 | **80**（12-01 08:00 证据） | 24.00 | **100**（12-02 08:00 迟到证据） | 30.00 |
| support | 0.25 | 60 | 15.00 | 60 | 15.00 |
| billing | 0.20 | 90 | 18.00 | 90 | 18.00 |
| engagement | 0.15 | 50 | 7.50 | 50 | 7.50 |
| nps | 0.10 | 70 | 7.00 | 70 | 7.00 |
| **合计（分母=1.00）** | **1.00** | — | **71.50** | — | **77.50** |
| **状态** | — | — | `watch`（50–74.99） | — | `normal`（≥75） |
| **落在** | — | `Snapshot("acct-8","2026-12-01")` 永久冻结 | `WeightVersion=test-weights-v1`，`Components[0].Value=80` | `Snapshot("acct-8","2026-12-02")` | 同版本，usage=100 |

**对照结论**

- 迟到数据（`usage 80 → 100`）只影响 `2026-12-02` 的新快照：`71.50 → 77.50`，状态由 `watch` 升为 `normal`。
- 周二快照事后回读仍是 `71.50`，其 `usage` 分项仍是发布时的 `80`、权重仍是 `0.30`、版本仍是 `test-weights-v1`（官方测试逐字段断言）。
- 续约团队对外引用周二数字时，取 `Snapshot` 返回的 `71.50` 即可；大屏若用当前证据实时重算，只会得到“今天的试算分”，不能覆盖已承诺的历史版。

## 5. 并发、替代链、趋势、合并与持久化

- **并发单赢**：服务内一把 `sync.Mutex` 保护全部状态；`PublishSnapshot` 在同一临界区内完成“日期校验 → 同日快照存在性检查 → 有效分项计算 → 快照构造与写入”。8 个 goroutine 同日并发发布时恰好 1 个成功、7 个收到 `ErrSnapshotExists`（官方 `TestConcurrentPublishProducesOneSnapshot`，`-race` 通过）。
- **每日一快照**：每账户每日期至多一条；重复发布（含已被替代的日期）一律 `ErrSnapshotExists`，且返回的快照是深拷贝，调用方无法改写存储。
- **替代链**：`SupersedeSnapshot(account, date, newDate)` 先校验 `newDate == date+1`（不满足 → `ErrSupersedeRequiresNextDay`，即使目标日快照不存在也优先报跨日）；再要求两日快照都存在（否则 `ErrSnapshotNotFound`）；旧快照已是 `superseded` → `ErrSnapshotAlreadySuperseded`。成功后只把旧快照 `State=superseded`、`SupersededBy=新快照.ID`，单向记录，新快照保持 `published`，不做任何原地分数改写。
- **Trend**：只读已发布记录，按 `Date` 字典序（`YYYY-MM-DD` 即时间序）升序返回；请求中任一日期没有快照即返回包装了 `ErrSnapshotNotFound` 的明确错误；非法日期返回 `ErrInvalidDate`。
- **账户合并**：`MergeAccounts(from, to)` 不迁移、不改挂任何历史快照——`Snapshot(from, date)` 与 `Trend(from, ...)` 原样保留；`Snapshot(to, date)` 对合并前日期返回 `ErrSnapshotNotFound`。当前分项证据按分项补入目标账户（已存在的目标证据不覆盖），合并后新快照用 `toAccountID` 发布；合并关系随 Dump 持久化。
- **Dump / Load**：`Dump` 输出 JSON，含全部权重版本（含默认 `w1` 与当前版本指针）、账户分项证据、全部快照（含 `State/SupersededBy/ID/PublishedAt`）与合并记录；`Load` 整体替换状态。加载后：快照 ID/分数/状态/替代关系不变，同日重复发布仍被 `ErrSnapshotExists` 拒绝，当前权重版本与证据恢复，可继续发布新日期。

## 6. 输入校验与错误映射

| 入口情形 | 哨兵错误 |
| --- | --- |
| 权重和不为 1 / 含非正权重 / 空权重表 | `ErrInvalidWeights` |
| 单分项权重 > 0.40 | `ErrWeightTooHigh` |
| 解析未登记的权重版本 | `ErrWeightVersionNotFound` |
| 未知分项名（采集 / 查询 / 权重） | `ErrUnknownComponent` |
| 数值不在 `[0,100]` / NaN / Inf | `ErrInvalidComponentValue` |
| 来源为空或空白 | `ErrSourceRequired` |
| `ExpiresAt` 早于 `CollectedAt` | `ErrInvalidFreshness` |
| 有效分项少于 3 | `ErrInsufficientComponents` |
| 日期非 `YYYY-MM-DD` 规范形式 | `ErrInvalidDate` |
| 同日重复发布 | `ErrSnapshotExists` |
| 快照 / 趋势日期不存在 | `ErrSnapshotNotFound` |
| 重复替代同一旧快照 | `ErrSnapshotAlreadySuperseded` |
| 替代目标不是次日 | `ErrSupersedeRequiresNextDay` |
| 账户无快照 / 证据缺失 / 空账户 | `ErrAccountNotFound` |

所有错误均以 `%w` 包装哨兵，测试可用 `errors.Is` 判定。

## 7. 本地运行

```bash
# 仓库根目录（Go 1.23）
go test ./... -count=1          # 15 个官方用例全部通过
go test ./... -count=1 -race   # 竞态检测通过
go vet ./...
gofmt -l .                     # 无输出
```

若默认 `GOCACHE` 不可写，可指定 `GOCACHE=/tmp/gocache-go`。

## 8. 交付文件

- `success_health_snapshot.go`：全部实现（保留题面给定的类型、常量与哨兵错误，仅填充状态与方法体）。
- `HEALTH_SCORE_GUIDE.md`：本说明与迟到数据前后对照。
- `tests/test_success_health_snapshot_test.go`：题面提供的验收测试，未改动。
