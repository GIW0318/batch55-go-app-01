# 画像用户更正的压制集合、到期永久排除与撤销解除

## 题面

客服本周接到两起画像投诉：一位用户声明“暂不关注母婴”后，压制期内新到的一条浏览记录仍出现在画像说明里；另一位用户更正到期后，先前要求压掉的旧记录又回来了。两条工单指向同一处：压制集合按来源和值匹配，而不是按声明时刻已存在的断言标识。问题落在模块 `gsb/batch55-go-app-recommend-10` 的 `recommend_user_correction_suppression.go`，类型为 `RecommendUserCorrectionSuppression`，需要把用户更正、压制集合与展示重裁做成可解释的链。

对外入口保持以下签名：`NewRecommendUserCorrectionSuppression() *RecommendUserCorrectionSuppression`；`SubmitAssertion(Assertion) error`；`ExpireAssertion(assertionID string, at time.Time) error`；`RemoveAssertion(assertionID string) error`；`DeclareCorrection(Correction) (Correction, error)`；`SuppressionSet(correctionID string) ([]string, error)`；`ActiveCorrection(userID, dimension string) (Correction, bool, error)`；`VisibleAssertions(userID, dimension string, at time.Time) ([]string, error)`；`CorrectedValue(userID, dimension string, at time.Time) (string, bool, error)`；`ExpireCorrection(correctionID string, at time.Time) (int, error)`；`RevokeCorrection(correctionID string, at time.Time) error`；`PermanentExclusions(userID, dimension string) ([]string, error)`；`CorrectionHistory(userID, dimension string) ([]Correction, error)`；`Assertions(userID, dimension string) ([]Assertion, error)`。

需要落实的行为与边界：

1. 更正声明是一条带压制集合的声明；集合只收声明时刻已经存在且有效的断言标识，声明之后新到的断言不入集合；断言标识重复返回 `ErrAssertionExists`，字段缺失返回 `ErrInvalidArgument`，未知标识返回 `ErrAssertionNotFound`。
2. 压制期内 VisibleAssertions 返回空集合，返回零长度而不是空字符串占位；同一时刻 CorrectedValue 返回更正值。
3. 压制期新到的断言照常登记，可以在 Assertions 中查到，但不参与展示，也不回填进已经生成的压制集合。
4. 到期之前调用 ExpireCorrection 返回 `ErrNotYetExpired`，更正保持有效；到期之后调用，集合内断言转为永久排除并返回排除条数。
5. 到期后按当前有效且未被排除的断言重新裁定可见集合；被压制的旧断言不得复活，压制期内新到的断言这时才开始参与。
6. 撤销有效更正立即解除全部压制，不留下永久排除；已经到期或已经撤销的更正不能再次撤销，返回 `ErrCorrectionState`。
7. 同一用户同一维度任一时刻只有一条有效更正；新更正替换旧更正，旧更正状态转为已替换，压制集合取两边并集；被替换不等于到期，不触发永久排除，也不继承旧更正的到期时刻。
8. 压制集合中的断言到期或被移除，不影响更正自身的到期时刻；更正仍按原 ExpiresAt 到期，集合内断言即使已经过期也计入永久排除结果。
9. 断言按有效、已到期、已移除推进；已到期或已移除的断言不参与展示，撤销更正也不恢复。
10. 同来源在压制期后重新提交的断言是新标识，不在压制集合内，更正到期后应当参与展示，不能按来源一并排除。
11. 更正到期永久排除的是压制集合内的具体断言标识，不是同值或同来源的后续断言；后续断言只要未被列入集合，就按正常规则参与展示。
12. 读取可见断言按创建时刻过滤，未来创建的断言不能出现在更早时间点的结果里；无可见断言时返回空集合，不按来源权威排序。

硬性约束：压制集合只记录声明时刻已存在的断言标识；同一用户同一维度任一时刻只有一条有效更正，替换时合并且只合并压制集合；更正到期时集合内断言转永久排除，后续更正撤销也不恢复；更正撤销立即解除全部压制，被撤销的更正在压制集合上不留永久排除；压制集合中的断言到期或消失不影响更正自身的到期时刻；声明、到期、撤销与读取按用户和维度串行，读取方不得看到半更新的压制集合。

完成后交付 `recommend_user_correction_suppression.go` 的完整实现和一次 `go test ./...` 记录，测试目录保持原样；并发声明、到期与读取自行补场景，任何一次展示结果都要能追溯到当时有效且未被排除的断言。

## 模块与运行方式

- 模块路径：`gsb/batch55-go-app-recommend-10`
- 包名：`task`
- 实现文件：`recommend_user_correction_suppression.go`
- 测试目录：`tests/`，测试文件 `test_recommend_user_correction_suppression_test.go`

在模块根目录执行：

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```
