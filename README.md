# batch55-go-app-messaging-05 / messaging_conversation_sync

模块路径：`gsb/batch55-go-app-messaging-05`
包名：`task`
实现文件：`messaging_conversation_sync.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-messaging-05` 导入实现）

## 题面

周五晚上，客服收到同一段会话的两张截图：手机上最后一句是编辑后的新文案，网页上还停在旧文案；另一台设备干脆看不到已经删除的消息，仍显示原文；值班同学让设备从游标重新拉取，设备跳着拉了一段，中间的操作全丢了，补拉之后两台设备看到的最后一句仍不一致。问题落在模块 `gsb/batch55-go-app-messaging-05` 的 `messaging_conversation_sync.go`，包名 `task`，类型 `MessagingConversationSync`。它用单调操作序号记录发送、编辑与删除，设备按自己的游标拉取并折叠视图。关键方法签名如下：

NewMessagingConversationSync(cfg SyncConfig) *MessagingConversationSync
Config() SyncConfig
SetNow(now time.Time)
Append(conversationID, messageID, deviceID, text string) (MessageOperation, error)
Edit(conversationID, messageID, deviceID, text string) (MessageOperation, error)
Delete(conversationID, messageID, deviceID string) (MessageOperation, error)
Pull(conversationID, deviceID string, cursor int64, limit int) (PullResult, error)
Confirm(conversationID, deviceID string, cursor int64) (DeviceCursor, error)
ResetCursor(conversationID, deviceID string) (DeviceCursor, error)
View(conversationID string) []MessageView
Operation(seq int64) (MessageOperation, bool)
Cursor(conversationID, deviceID string) (DeviceCursor, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：

1. 追加消息要求会话号、消息号、设备号与正文非空，同一会话内消息号唯一；空白字段返回 ErrInvalidOperation，重复消息号返回 ErrMessageExists。
2. 每次追加分配一个单调递增且不复用的操作序号，操作状态为已追加；序号跨会话连续分配，不能因并发提交出现重复或倒退。
3. 编辑只追加新操作，不修改原发送操作；消息不存在返回 ErrMessageNotFound，已删除消息返回 ErrMessageDeleted，正文为空返回 ErrInvalidOperation。
4. 删除追加删除操作并把视图折叠为删除占位，正文清空；重复删除返回首次删除操作，不产生新序号，也不恢复消息。
5. 拉取只返回该会话中序号大于给定游标的操作，按序号升序，条数受上限约束；拉取本身不推进设备游标，返回的下一游标为最后一条操作的序号。
6. 设备确认才推进游标，且只能前进；小于或等于当前游标返回 ErrCursorRegression，超过该会话最新序号返回 ErrCursorAhead，游标状态区分落后与追平。
7. 拉取游标超过该会话最新序号按跳跃拒绝，返回 ErrCursorJump 并给出允许的最小游标；视图按操作序号折叠，编辑次数与最后序号随视图返回。
8. 视图是全局折叠结果，任何设备删除后其他设备拉取到删除操作都显示同一占位；折叠只认操作序号，不按到达顺序覆盖新文本。
9. 同一消息连续两次编辑按操作序号折叠，后一次编辑生效，先前编辑仍保留在操作日志中可查；这一条不允许把历史操作改写成最新文本。
10. 设备长时间离线后首次同步，若其游标早于保留窗口起点，从窗口起点重放并标记重置；快照保存操作、视图、设备游标与下一序号，恢复后追加的新操作序号必须大于恢复前最大值，损坏载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一会话的追加、编辑、删除与序号分配串行，多个设备并发追加不能拿到相同序号；设备游标只能前进，确认与拉取互不替代。保留窗口条数是硬上限，超出后旧操作不得再被逐条拉取，只能从窗口起点重放。快照恢复要么全成要么全不成。

交付物是操作日志、设备游标对照和折叠视图；乱序拉取、重复确认和恢复后的序号延续分别复跑，任何设备都不能跳过中间操作。

## 运行方式

```bash
cd batch55-go-app-messaging-05
go test ./...
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
