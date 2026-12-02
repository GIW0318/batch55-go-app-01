# batch55-go-app-messaging-07 / messaging_number_sticky_orphan

模块路径：`gsb/batch55-go-app-messaging-07`
包名：`task`
实现文件：`messaging_number_sticky_orphan.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-messaging-07` 导入实现）

## 题面

短信运营的交接班记录本上，一批找不到上下文的回信被摆在最上面：号码已经停用，回信仍按接收号码进来，却归不到原会话；另一些既没有会话标识、时间也过了一周的回信被直接丢进待处理；还有一张工单写着，号码池耗尽后值班同学把刚释放的号码立刻分配给新会话，旧会话的迟到回信落到了陌生人手里。交接班的人说，号码生命周期和无主队列必须分开核对。问题落在模块 gsb/batch55-go-app-messaging-07 的 messaging_number_sticky_orphan.go，包名 task，类型 MessagingNumberStickyOrphan。关键方法签名如下：

RegisterNumber(numberID string) error
DisableNumber(numberID string) error
Send(sessionID, signature string, at time.Time) (string, error)
EndSession(sessionID string, at time.Time) error
BindingOf(sessionID string) (NumberPoolBinding, bool)
NumberState(numberID string) (SmsNumber, bool)
ApproveReuse(numberID string) error
ReceiveReply(replyID, toNumber, fromNumber, signature string, at time.Time) (ReplyOutcome, error)
MatchOrphan(replyID string, at time.Time) (ReplyOutcome, error)
ClaimOrphan(replyID, sessionID, agent string, at time.Time) (OrphanReply, error)
CloseOrphan(replyID, reason string, at time.Time) error
ReplyState(replyID string) (OrphanReply, bool)

需要修好的行为：
1. 号码登记后为可用状态，重复登记拒绝；一个会话同一时刻只绑定一个号码，首次发送选择可用号码并持续到会话结束。
2. 同一会话重复发送返回同一号码，不重复占号；并发首次发送也只能产生一个绑定，不能出现两个号码。
3. 号码停用只影响后续发送，已绑定会话再发送返回错误；停用前的历史回信仍按接收号码归集到原会话。
4. 号码池没有可用号码时拒绝新会话绑定并转人工审批，不自动借用停用号码或已释放号码。
5. 会话结束使绑定转已结束并释放号码；释放号码不自动进入可分配池，必须人工批准后才能复用。
6. 活动绑定收到的回信按接收号码归集到会话，回信状态为已归集，会话标识写回回信记录。
7. 会话结束后七十二小时内的回信仍按接收号码、时间窗与签名匹配到原会话，历史归集不因会话结束中止。
8. 超出时间窗、签名不符或接收号码没有绑定历史的回信进入无主队列，不自动创建会话。
9. 无主回信只能人工认领或在接收满七天后到期关闭；匹配不到时保持无主状态，不做猜测分配，也不复制给多个会话。
10. 号码停用与回信到达发生在同一时刻时，按回信接收时刻的绑定状态判定归属，停用不追溯改写历史归集。
11. 人工认领前原会话已经结束时，认领仍按回信原接收号码和签名校验，不因会话结束把回信改判给其他会话。
12. 池耗尽审批期间又有号码被释放时，审批结果只影响批准时刻之后的新绑定，不回溯改写已拒绝的请求。

硬性约束：一个会话同时只能有一个活动绑定，一个号码同一时刻也只能供一个会话使用；号码停用不删除历史绑定，历史回信仍按接收号码归集；无主匹配必须同时校验接收号码、时间窗与签名三项，缺一项只能挂起；释放号码不复用，池耗尽必须人工批准。绑定创建、号码状态和回信归集必须原子，避免同一号码被两个会话同时占用。快照导出要能恢复号码、绑定与回信状态。交付时给出号码生命周期表和回信归集表两张清单。

## 运行方式

```bash
go test ./...
```
