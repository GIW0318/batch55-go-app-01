# batch55-go-app-success-04

模块路径：`gsb/batch55-go-app-success-04`
包名：`task`
源文件：`success_expansion_eligibility.go`
测试：`tests/test_success_expansion_eligibility_test.go`、`tests/test_success_expansion_eligibility_extra_test.go`

## 续约复盘可引用口径

**资格下限（三项同时满足，边界值包含）**

| 资格指标 | 字段 | 下限 | 通过条件 |
| --- | --- | --- | --- |
| 用量 | `Usage` | `0.60`（60%） | `usage >= 0.60` |
| 席位利用率 | `SeatUtilization` | `0.70`（70%） | `seatUtilization >= 0.70` |
| 功能采用 | `FeatureAdoption` | `0.50`（50%） | `featureAdoption >= 0.50` |

三项取值必须在 `[0, 1]`；账号或产品为空、数值越界或为 NaN/Inf 都会返回参数错误。只有三项全部达到下限，快照等级才是 `eligible`；`marginal` 与 `ineligible` 都不能生成建议，`CreateRecommendation` 分别返回 `ErrNotEligible` 或 `ErrNoEligibility`（从未评估时）。

**十四天有效期**

- 建议创建时记录 `CreatedAt`，并固定 `ExpiresAt = CreatedAt + 14 * 24h`，常量为 `RecommendationValidityDays = 14`。
- 到期未接受建议可由 `ExpireDue(now)` 逐条扫描并置为 `expired`，返回本次实际处理的建议 ID 列表；已接受、已撤回或已过期记录不会重复处理。
- `Accept` 遇到到期建议时返回 `ErrRecommendationExpired`，同时把建议状态置为 `expired` 并移出有效建议索引。
- 有效期内接受会原子创建 `Quote`：报价保存 `ID`、`RecommendationID`、账号、产品、数量和接受时间；建议同时置为 `accepted` 并回填 `QuoteID`。

**撤回与资格跌破边界**

- `Withdraw(recommendationID, now)` 只允许把当前 `recommendable` 的未接受建议置为 `withdrawn`，记录 `WithdrawnAt` 并删除该账户产品的有效索引。
- 对已接受建议调用 `Withdraw` 返回 `ErrAlreadyAccepted`；建议保持 `accepted`，已生成报价和 `QuoteFor` 结果不变。
- 对已撤回、已过期等终态建议再次撤回返回 `ErrInvalidStatus`。
- `ExpireEligibility(accountID, productID, ...)` 使用同一账户产品的最新资格读数判断；任一指标低于对应下限，就撤回该账户、该产品下所有当前仍为 `recommendable` 的建议，并返回实际撤回的 ID。
- 资格跌破按“账户 + 产品”精确作用，不影响其他产品；已接受建议及其报价不受 `ExpireEligibility`、`Withdraw` 或 `ExpireDue` 影响。

**快照与追溯链**

- `Evaluate` 保存最近一次资格快照；`CreateRecommendation` 只使用最近一次 `eligible` 快照，并把三项值、等级和 `FrozenAt` 复制冻结到建议中。
- 后续 `Evaluate` 或 `ExpireEligibility` 只更新最新快照，不会改写已生成建议的 `Recommendation.Snapshot`；`ExplainBasis(recommendationID)` 始终返回生成建议时冻结的资格值。
- 追溯链路为：建议 ID → `RecommendationInfo` / `ExplainBasis` 的冻结快照；建议 ID → `Accept` 返回的 `Quote` 与 `Recommendation.QuoteID`；报价 → `Quote.RecommendationID`。
- 每对 `(accountID, productID)` 同时最多一个 `recommendable` 建议，重复创建返回 `ErrRecommendationExists`；不同产品互不占用名额。存储层用互斥锁串行化状态变更，并发创建只有一个成功。
- 资格跌破撤回后，旧建议和旧快照不会复活；必须重新调用 `Evaluate` 得到新的合格快照，才能调用 `CreateRecommendation` 生成新建议。

## 题面

月度续约复盘会上，客户成功经理把三条扩张建议并排放在桌上：第一条只有席位利用率过线，第二条三项都过线却在两周后资格跌破，第三条已经转成报价但原建议仍挂在待跟进列表里。财务问的是同一件事：建议生成时到底冻结了哪一版资格，跌破下限之后哪些该撤、哪些不能动。请在模块 `gsb/batch55-go-app-success-04` 的 `success_expansion_eligibility.go` 中实现 `SuccessExpansionEligibility`，把资格快照、建议与报价串成一条可解释的链。

对外接口保持一致：`NewSuccessExpansionEligibility() *SuccessExpansionEligibility`、`Evaluate(accountID, productID string, usage, seatUtilization, featureAdoption float64, now time.Time) (EligibilitySnapshot, error)`、`CreateRecommendation(accountID, productID string, quantity int, now time.Time) (string, error)`、`Accept(recommendationID string, now time.Time) (Quote, error)`、`Withdraw(recommendationID string, now time.Time) error`、`ExpireEligibility(accountID, productID string, usage, seatUtilization, featureAdoption float64, now time.Time) ([]string, error)`、`ExplainBasis(recommendationID string) (EligibilitySnapshot, error)`、`RecommendationStatus(recommendationID string) (RecommendationStatus, error)`、`ActiveRecommendation(accountID, productID string) (string, bool)`、`QuoteFor(recommendationID string) (Quote, bool)`、`ExpireDue(now time.Time) ([]string, error)`、`RecommendationInfo(recommendationID string) (Recommendation, error)`、`EligibilityFor(accountID, productID string) (EligibilitySnapshot, error)`。

行为要求：
1. `Evaluate` 同时读取用量、席位利用率与功能采用三项，取值必须在零到一之间，超出范围返回参数错误，账号或产品为空同样拒绝。
2. 三项分别达到用量六成、席位七成、功能采用五成的下限才算资格通过；任一项不过线不得生成建议。
3. `Evaluate` 保存最近一次资格快照；`CreateRecommendation` 必须基于最近一次通过的快照，未评估或未通过分别返回对应错误。
4. 建议生成时冻结三项值与冻结时刻，`ExplainBasis` 按建议返回该快照，后续重新评估不得改写已生成建议的资格依据。
5. 每账户每产品同时只能有一个有效建议，重复生成返回已存在错误；不同产品各自独立，不互相占用名额。
6. 建议有效期为十四天，从生成时刻起算；超过有效期后 `Accept` 返回已过期错误并把建议状态置为已过期。
7. `Accept` 把建议转为报价，报价记录建议、账户、产品与数量，已接受建议不再出现在有效建议中。
8. `Withdraw` 按建议逐条撤回，只作用于未接受建议；对已接受建议撤回返回已接受错误，已转出的报价保持不变。
9. `ExpireEligibility` 在任一资格项跌破下限时撤回该账户该产品下全部未接受建议，已接受并转出的报价不受影响。
10. 资格恢复后必须重新 `Evaluate` 生成新快照，再生成新建议；旧快照与已撤回建议不得复活。
11. `ExpireDue` 批量把到期未接受建议置为已过期并返回处理清单，按建议逐条处理，不按账户一刀切。
12. 同一账户产品的评估、生成与撤回串行执行，并发创建只能有一个成功；资格快照在建议生命周期内只读。

状态说明：建议按评估中、可推荐、已接受、已拒绝、已过期或已撤回推进；资格按满足、边缘、不满足三档记录，边缘不产生建议；资格快照一旦冻结只读，报价生成后不再回写建议。建议、快照与报价三者的标识必须能互相追溯，客服按任一标识都能还原生成时的三项资格值。

硬约束：建议有效期十四天；每账户每产品同时只有一个有效建议；撤回只作用于未接受建议；再生成必须使用新的资格快照；资格跌破只影响未接受建议，已转报价不动；并发创建只有一个成功。

实现与测试一并交付；`go test ./...` 通过后，在 README 里写清三项下限、十四天有效期和撤回边界，供续约复盘直接引用。

## 运行

```bash
go test ./...
```
