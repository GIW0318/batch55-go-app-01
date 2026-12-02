# batch55-go-app-recommend-06

## 题面

值班复盘会上，三张投诉被摆在一起：一张说隐藏过的商品从另一个推荐位又冒出来，一张说类目抑制到期后单独撤销过的商品也一起回来了，还有一张说同一件商品换了类目之后又能被推荐。三条线索都指向抑制记录的归属没有冻结。问题落在模块 `gsb/batch55-go-app-recommend-06` 的文件 `recommend_negative_feedback_scope.go`，包名 `task`，核心类型 `RecommendNegativeFeedbackScope`。它维护对象归属、抑制项与请求级抑制快照，关键方法如下：
NewRecommendNegativeFeedbackScope() *RecommendNegativeFeedbackScope
RegisterObject(objectID, brandID, categoryID string) error
MoveObject(objectID, brandID, categoryID string) error
SuppressItem(userID, objectID string, at time.Time) (Suppression, error)
SuppressBrand(userID, brandID string, days int, at time.Time) (Suppression, error)
SuppressCategory(userID, categoryID string, days int, at time.Time) (Suppression, error)
RevokeItem(userID, objectID string, at time.Time) (Suppression, error)
SnapshotForRequest(userID, sessionID string, at time.Time) (FeedbackSnapshot, error)
FilterWithSnapshot(snapshot FeedbackSnapshot, candidates []Candidate) ([]Candidate, error)
Expire(now time.Time) (int, error)
ActiveSuppressions(userID string) []Suppression
SessionSuppressItem(sessionID, objectID string, at time.Time) (Suppression, error)
EndSession(sessionID string, at time.Time) error
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 对象登记要求对象、品牌、类目标识都非空；对象归属可以改挂，改挂只更新当前品牌与类目，不回写任何已登记的抑制项。
2. 条目级抑制在登记时把对象当时的品牌与类目写入抑制记录，抑制本身长期有效、没有到期时刻，状态为生效中。
3. 品牌抑制按天登记，天数只允许一至六十；类目抑制按天登记，天数只允许一至九十；超限返回 ErrScopeLimit，零或负数返回 ErrInvalidInput。
4. 同一用户同一对象同一范围只保留一条有效抑制，重复登记返回原记录，不新增第二条，也不改变原登记时刻与冻结归属。
5. 撤销条目级抑制只把这一条转为已撤销，品牌抑制与类目抑制不受影响；没有有效条目级抑制时返回 ErrSuppressionNotFound。
6. 每次请求用 SnapshotForRequest 封存一份抑制集合，快照记录用户、版本、封存时刻与条目集合，状态为已封存；封存后不能再向该快照追加条目。
7. FilterWithSnapshot 对条目抑制按对象标识命中，对品牌抑制按候选品牌命中，对类目抑制按候选类目命中，过滤后保持候选原有顺序。
8. 同一次请求的多个召回源必须共用同一份快照；快照封存之后新登记的抑制不会回写旧快照，只有重新封存的新快照才包含它。
9. 到期清理把超过期限的品牌与类目抑制转为已到期并返回条数，已到期记录不复活；条目级抑制长期有效，不参与到期清理。
10. 对象在条目抑制登记后改挂到别的类目时，旧条目抑制仍按登记时冻结的品牌与类目命中，不跟随对象的新归属。
11. 类目抑制到期只解除该类目，条目级抑制与已经单独撤销的条目记录都保持原状，不得因为类目到期把撤销记录一起放回。
12. 匿名会话的抑制只写入会话快照，会话结束后即失效，不并入登录账号；同一对象在账号侧是否可见要按账号自己的抑制重新判断。
硬约束：同一用户同一对象同一范围的唯一有效抑制、品牌六十天与类目九十天的硬上限、条目级永久有效，三者不能被任何入口绕过；快照一旦封存就是只读集合，过滤过程中不得边读边写；匿名会话抑制不跨会话、不跨账号。快照导出保存对象归属、全部抑制项与快照版本，恢复后过滤结果一致，载荷损坏返回 ErrBadSnapshot 且现有内容不变。交付前把同一请求的快照版本、两条召回源的候选清单和过滤结果并排打印，隐藏对象在两条源里都必须消失，快照封存后新登记的抑制不得出现在这次结果里。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-recommend-06`，包名 `task`，源码文件 `recommend_negative_feedback_scope.go`，测试位于 `tests/test_recommend_negative_feedback_scope_test.go`。只使用标准库。
