# batch55-go-app-messaging-09

模块路径：`gsb/batch55-go-app-messaging-09`
包名：`task`
核心文件：`messaging_bounce_suppression.go`
核心类型：`MessagingBounceSuppression`

## 题面

邮件送达率周报的复盘页被画成三列：硬退信、软退信、投诉。硬退一列写着某个地址已经不存在，软退一列记着同一地址在甲租户下连续四次临时失败，投诉一列则来自用户点了垃圾邮件举报。值班同学按旧逻辑处理，把软退直接写成全局抑制，乙租户的营销邮件被一并拦住；另一个地址被投诉后，自动恢复任务跑了一次就把抑制清掉，第二天又发出去；还有一条硬退信只在一个租户里生效，换了发件租户照样投递。请在模块 `gsb/batch55-go-app-messaging-09` 的文件 `messaging_bounce_suppression.go` 中实现类型 `MessagingBounceSuppression`，包名 `task`。硬退信按收件地址全局抑制，软退信只在当前发件租户内累计升级，投诉地址单独登记且只能人工解除。

关键方法签名：
NewMessagingBounceSuppression(cfg SuppressionConfig) *MessagingBounceSuppression
Classify(code int) (string, error)
ReportBounce(ev BounceEvent) (BounceRecord, error)
RegisterComplaint(address, tenantID, reason string) (Suppression, error)
SoftBounceCount(tenantID, address string) int
CheckSend(tenantID, address string) (SendDecision, error)
SuppressionFor(tenantID, address string) (Suppression, bool)
VerifyRecovery(tenantID, address string) (RecoveryResult, error)
ManualRelease(address, operator string) (Suppression, error)
SuppressionRecords() []Suppression
BounceRecords() []BounceRecord

需要落实的行为：
1. 按 SMTP 码分类退信，五百段为硬退、四百段为软退，其余码与负数返回 ErrInvalidCode；分类结果只取硬退、软退两类，投诉走单独登记。
2. 上报退信校验地址、租户、类别与接收时刻，地址为空返回 ErrInvalidAddress，租户、类别、时刻不合法返回 ErrInvalidEvent 或 ErrInvalidKind。
3. 硬退信立即按收件地址建立全局抑制，任意发件租户向该地址发送都被拒绝，判定结果带全局范围；同一地址重复硬退只保留一条有效抑制。
4. 软退信按发件租户与地址分别累计，未达次数阈值时仍允许发送并返回当前计数，达到阈值后只抑制该租户，不建立全局抑制。
5. 软退信计数按租户隔离，甲租户的累计不改变乙租户的计数；发送前检查先看全局与投诉，再看当前发件租户的软退抑制。
6. 投诉地址单独登记为投诉范围，登记后任意租户发送都被拒绝；投诉抑制不可自动恢复，自动恢复核验对投诉地址返回未恢复并保持已登记。
7. 自动恢复只对软退抑制有效，核验成功清除该租户的软退抑制并把计数归零；对硬退与投诉的恢复核验只返回不可恢复，不改变抑制。
8. 人工解除要求操作人非空，解除后抑制状态转为已解除并记录操作人与解除时刻；地址没有有效抑制时返回 ErrSuppressionNotFound。
9. 同一地址同时存在软退与硬退时，发送检查以全局硬退为准；硬退解除前不得因软退恢复而放行。
10. 发送前检查与抑制查询按租户维度与全局维度分别判断，返回命中的范围与原因；抑制记录与退信记录都保留完整历史。
11. 快照保存退信记录、抑制记录与各租户软退计数，恢复后硬退全局性、软退租户范围与投诉已登记状态不变；载荷损坏返回 ErrBadSnapshot 且现有抑制不变。

硬约束：硬退信按收件地址全局抑制；软退信抑制只作用于当前发件租户；投诉抑制不可自动恢复且只能人工解除；软退次数阈值是硬边界，不能一次软退就全局抑制；抑制查询与人工解除必须带出操作人。随抑制记录附一张按地址与租户展开的口径表，每行写清地址、发件租户、退信类别、抑制范围、累计次数、状态与解除方式；只有范围和解除条件拆开，运营才能判断下一次该等自动恢复还是走人工。

## 运行方式

```bash
cd "/mnt/d/CC-领域专项/工作区/batch55-go-app/batch55-go-app-messaging-09"
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_messaging_bounce_suppression_test.go`，包名 `task`，通过 `impl "gsb/batch55-go-app-messaging-09"` 引用实现。
