# batch55-go-app-messaging-03 / messaging_message_recall

- 模块路径：`gsb/batch55-go-app-messaging-03`
- 包名：`task`
- 源文件：`messaging_message_recall.go`
- 测试文件：`tests/test_messaging_message_recall_test.go`
- 类型名：`MessagingMessageRecall`

## 题面

接口契约评审会上，客服把一条发错的站内信投到屏幕上：发送后两分钟客户要求撤回，系统却把整条记录和已读标记一起删掉，审计查不到原始内容；另一次撤回刚好卡在窗口边界，客服点一次成功、再点一次失败，两端给出的提示互相矛盾；还有客户在撤回后仍能点开附件下载。产品经理补了一句：撤回后原位置要留一个统一的占位，不能让对话出现空洞；合规同学紧接着问，撤回记录要留多久、已读状态还能不能作为触达证据；客服主管还提到，客户经常一次勾选多条消息，逐条结果必须能直接落到具体消息号，不能只给一个失败总数。会议室里最后落下一句话：撤回不是删除，是把可见内容换掉，同时把所有旁路关死。请在模块 `gsb/batch55-go-app-messaging-03` 的 `messaging_message_recall.go` 中实现 `MessagingMessageRecall`，把撤回窗口、占位替换与附件失效固定下来。对外入口：`NewMessagingMessageRecall(windowSeconds int64) *MessagingMessageRecall`；`SendMessage(id, conversationID, senderID, body string, receivedAt int64, attachmentIDs []string) (*RecallMessage, error)`；`MarkRead(messageID string, readAt int64) error`；`PrecheckRecall(messageID string, now int64) error`；`RecallMessage(messageID string, now int64) (*RecallPlaceholder, error)`；`Placeholder(messageID string, now int64) (*RecallPlaceholder, error)`；`SendCorrection(originalID, correctionID, body string, receivedAt int64) (*RecallMessage, error)`；`BatchRecall(messageIDs []string, now int64) (*BatchRecallResult, error)`。

需要做到：
1. 发送消息记录服务端接收时刻、会话、发送者、正文与附件清单，初始为已发送未读；消息号在会话内唯一，重复发送直接拒绝。
2. 已读登记只记录首次读取时刻；撤回后再次查询，已读时刻仍在，未读消息撤回后仍保持未读。
3. 撤回窗口从服务端接收时刻起算，窗口长度由构造参数给定；恰好落在窗口末刻仍可撤回，超过一毫秒即关闭，客户端本地时间不参与判定。
4. 撤回预检只判定不改状态；未知消息、已撤回消息与超窗消息分别返回明确结果，预检通过也不代表执行一定成功。
5. 窗口内撤回把原消息替换为撤回占位，不删除消息记录，原始正文与已读状态保留；占位文本对所有接收方一致，不暴露发送者身份；撤回与接收方读取并发时，读取方只能看到原文或占位之一，不得看到正文与占位混排。
6. 撤回占位在保留期内有效，保留期为三十天，超过保留期后查询只得到已过期占位，消息记录仍保留，历史查询仍能定位到这条消息。
7. 消息一旦撤回不可逆，再次撤回请求必须被拒绝，也不得生成第二个占位；撤回后的消息不能再补发原附件。
8. 撤回后该消息的全部附件立即拒绝访问；撤回前正常附件可访问，未知附件有独立错误，附件错误不能伪装成撤回错误。
9. 超过撤回窗口只能补发更正消息，窗口内不允许补发更正；更正消息记录它指向的原消息，并可正常标记已读，更正本身不再进入撤回窗口。
10. 批量撤回逐条独立判定，单次最多一百条，这是硬上限；结果分别给出已撤回、已超窗与未找到的清单，任何一条失败都不影响其他条。

撤回只替换可见内容，不删除记录；窗口判定以服务端接收时刻为准，撤回不可逆，批量撤回单次一百条是硬上限。

## 运行

```bash
go test ./...
```

仅使用 Go 标准库。
