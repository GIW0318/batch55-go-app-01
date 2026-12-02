# 自动回复识别与线程循环兜底

## 题面

邮件网关的运行手册这周补了三页：一页记着两位同事的休假自动回复互回了四十多封，线程里全是“我在休假”；一页记着同一线程第二条自动回复仍被投递，收件人手机震了一下午；还有一页写着一个主题带“自动回复”的人工邮件被当成机器回复，直接被抑制。网关组临时按主题关键字做黑名单，结果把客户的正常回复也压了。请在模块 `gsb/batch55-go-app-messaging-08` 的 `messaging_autoreply_loop_guard.go` 修复 `MessagingAutoreplyLoopGuard`。

接口保持如下：`NewMessagingAutoreplyLoopGuard() *MessagingAutoreplyLoopGuard`；`Classify(msg Message) (InboundClass, error)`；`Ingest(msg Message) (Decision, error)`；`ThreadState(threadID string) (ThreadState, error)`；`ThreadCounts(threadID string) (autoCount, loopCount int, err error)`；`IsSuppressed(threadID string) (bool, error)`；`Terminate(threadID, reason string) error`；`Audit(threadID string) ([]AuditRecord, error)`；`Snapshot() Snapshot`；`Restore(Snapshot) error`。

需要做到：

1. 分类只认标准标记头：Auto-Submitted 为 auto-replied 或 auto-generated、X-Autoreply 为 yes、Precedence 为 auto_reply 时判为自动回复；主题和正文里出现“自动回复”不参与判定；标记匹配不区分大小写，头值两侧空白先去除。
2. 同一线程第一条自动回复放行，自动计数加一，循环计数加一，线程保持开放。
3. 同一线程第二条及之后的自动回复一律抑制，自动计数继续增加，线程转为已抑制；抑制原因记为每线程一条额度已用完。
4. 人工回复不受抑制，永远放行，不消耗自动回复额度，也不清空已经形成的抑制状态。
5. 循环计数按自动回复跳数累加；只有观察到两个以上不同发件人的自动回复，才算双方都是自动响应。
6. 双方自动回复的循环计数达到固定阈值三时终止线程，终止动作记审计；单方连续自动回复只抑制、不终止；线程终止时循环计数保留在终止值，用于后续对账。
7. 终止后线程只读，任何入站邮件都返回 ErrThreadTerminated，自动计数、循环计数与审计都不再变化。
8. 人工可以调用 Terminate 提前终止线程，终止原因写入审计，重复终止不得追加第二条终止记录。
9. 每次抑制与终止都留审计记录，按到达顺序可查，记录包含消息标识、线程标识、动作与原因；审计只追加不改写，终止后仍可读。
10. 自动回复里带人工补充内容的，仍按自动回复分类处理，补充内容不额外放行，也不改变每线程一条自动回复的额度。
11. 线程标识缺失时按保守策略处理：不自动回复、不创建线程、不写自动计数，也不进入循环判定。
12. 同一 MessageID 重复投递幂等，返回首次判定，不重复计数，也不再追加审计。

公开面还包括 `LoopThreshold` 常量与 `Message`、`Decision`、`AuditRecord` 等类型。硬约束：同一线程的入站判定必须串行，并发投递同一线程时只能有一条自动回复被放行；自动回复额度按线程计、不按发件人计，人工回复不计入循环计数；循环阈值固定为三，不允许按线程调整；Snapshot 与 Restore 要还原线程状态、两类计数、消息判定和审计序列。交付以每条入站的判定、线程计数与审计序列为准，网关只按判定投递或丢弃。

## 模块与运行

- 模块路径：`gsb/batch55-go-app-messaging-08`
- 包名：`task`
- 实现文件：`messaging_autoreply_loop_guard.go`
- 测试文件：`tests/test_messaging_autoreply_loop_guard_test.go`

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
