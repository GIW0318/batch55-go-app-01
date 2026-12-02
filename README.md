# batch55-go-app-recommend-05

模块路径：`gsb/batch55-go-app-recommend-05`
实现文件：`recommend_intent_clarification.go`
包名：`task`
测试目录：`tests/`

## 题面

搜索质量周会上，运营把三张投诉单并排贴在白板上：第一张说输入“智能音箱”后结果页直接按最高分推荐了音箱配件，而另一个意图只差零点零三分、类目也完全不同；第二张说用户点选“音箱本体”后，刷新页面又被旧会话的钉住带回了配件；第三张说澄清框弹出十分钟后才点选项，系统已经按最高分静默给出了结果。问题落在模块 `gsb/batch55-go-app-recommend-05` 的文件 `recommend_intent_clarification.go`，类型为 `RecommendIntentClarification`。

对外入口保持以下签名：`NewRecommendIntentClarification() *RecommendIntentClarification`、`ResolveIntent(deviceID, query string, candidates []IntentCandidate, at time.Time) (IntentResult, error)`、`ShouldClarify(candidates []IntentCandidate) bool`、`OpenClarification(deviceID, query string, candidates []IntentCandidate, at time.Time) (ClarificationSession, error)`、`ChooseIntent(sessionID, intentID string, at time.Time) error`、`PinnedIntent(deviceID string, at time.Time) (string, bool, error)`、`SessionState(sessionID string) (ClarificationState, error)`、`Candidates(sessionID string) []IntentCandidate`、`CancelClarification(sessionID string) error`、`ExplainChoice(sessionID string) (Explanation, error)`。

要求的行为与边界如下：
1. 仅当最高两个意图分数之差落在固定歧义带内，且两个意图的类目集合不同时，才开启澄清；分数差距大或类目相同都直接给出最高分结果。
2. 歧义带宽度是固定常量，不接受调用方覆盖；每查询最多四个澄清候选，按分数降序截取，重复意图合并为一条，候选为空不得开启澄清。
3. 每查询最多开启一次澄清；重复请求按幂等返回同一会话，不得并发开出第二张。
4. 用户选择必须落在候选集合内，选择后会话进入已选择并写入会话钉住；钉住键包含设备会话标识，有效期最长三十分钟。
5. 新查询到达时先撤掉旧钉住再解析，旧钉住不得作用于新查询；同一查询在钉住有效期内直接返回钉住意图。
6. 澄清到期未选择时落到宽意图并标记为宽回退，不得默认取最高分，也不得把候选列表当成结果返回；澄清会话默认五分钟到期。
7. 选择与超时争同一个终态：只有一个终态生效，超时后选择返回已超时，不得再写钉住。
8. 澄清期间用户改查询时，旧澄清取消，新查询重新判定，不复用旧钉住；另一台设备不继承本设备的钉住。
9. 用户可主动取消澄清，取消后不产生钉住；再次选择已取消或已完成的会话必须拒绝。
10. 解释接口返回触发澄清的最高分、次高分、歧义带宽度与两侧类目集合，便于客服复核。
11. 候选分数相同时按意图标识升序打破平局，候选截取后仍保留原分数，不为了凑满四项补入低分意图。

硬约束：每查询最多四个澄清候选，歧义带宽度固定且不可由调用方覆盖，钉住有效期最长三十分钟，每查询最多开启一次澄清，重复请求按幂等处理；状态迁移只允许一条主路径，选择与超时只能有一个终态，钉住键按设备会话隔离。候选排序与截取必须确定，重复意图不得占两个位置；澄清会话与钉住的到期时间都按调用方传入的时刻判定，不读取系统时钟。第 7、8 条按现场时序处理，不得用静默取最高分或继承旧钉住替代。

交付时给出 `go test ./...` 结果，并写清一次完整链路：两个分数进入歧义带、用户选择、钉住生效、新查询撤旧钉住、超时落宽意图。客服复核时只看解释接口与钉住结果，不再回放原始召回列表。

## 运行方式

在本题目录下执行：

```bash
go test ./...
```

该命令运行 `tests/test_recommend_intent_clarification_test.go` 中的全部用例。
