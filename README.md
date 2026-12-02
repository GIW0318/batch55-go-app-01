# batch55-go-app-messaging-01

模块路径：`gsb/batch55-go-app-messaging-01`；包名：`task`；核心文件：`messaging_unread_recount.go`。

## 题面

客服后台接到一张三端数字不一致的工单：同一条消息在列表里算未读、角标里算已读，撤回与归档之后数字还对不上；有人把同一条消息点了两次已读，未读数被减了两次；删除一个分类后，原本在该分类里的未读消息从清单里消失，已读消息却莫名其妙变回未读。值班同学把列表、角标和客服视图并排放在一起，发现三处各自按旧的有效消息集在算。问题落在模块 gsb/batch55-go-app-messaging-01 的 messaging_unread_recount.go，类型 MessagingUnreadRecount，包名 task。

消息入箱时只属于一个分类，全部是一个内置分类，分类删除时消息迁入全部。有效消息集按分类维护并带版本；已读集合按消息标识增删，不设单调水位。撤回、归档、删除都会把消息移出有效集合，生成新版本后再重算未读；已读集合的变化只影响读数，不改变有效集版本。入口包括 NewMessagingUnreadRecount() *MessagingUnreadRecount、AddCategory(categoryID, name string) error、DeleteCategory(categoryID string) error、Receive(categoryID, messageID string) error、MarkRead(messageID string) error、MarkReadBatch(messageIDs []string) error、UnmarkRead(messageID string) error、Recall(messageID string) error、Archive(messageID string) error、Delete(messageID string) error、UnreadCount(categoryID string) (int, error)、UnreadList(categoryID string) (UnreadSnapshot, error)、ActiveMessages(categoryID string) []Message、Snapshot() ([]byte, error)、Restore([]byte) error。

具体行为：

1. 新消息只能入到存在的分类，消息标识全局唯一；同一条消息不能同时出现在两个分类里。
2. 未读数只由分类内当前有效消息集减去已读集合得出；列表返回的消息标识顺序与入箱顺序一致。
3. 单条已读和批量已读都幂等：同一条消息重复标记只减一次，批量里的重复标识先去重，乱序提交结果相同。
4. 取消已读把消息放回未读集合，同样幂等；查询不存在的消息返回明确错误。
5. 撤回、归档、删除只对有效消息生效；重复撤回或对已撤回消息再归档要拒绝，且不改变未读数。
6. 三种动作都会移出有效消息集合并推进该分类的版本；之后按新版本重算计数与清单。
7. 未读清单与未读数必须用同一个有效集版本：快照里的计数等于清单长度，不能出现清单为空但计数非零。
8. 仅改变已读集合的操作不推进有效集版本，避免列表与计数各自引用新旧两版。
9. 删除分类时该分类消息整体迁入全部，原有已读状态不因迁移改变，未读消息不得丢失；内置全部分类不能删除。
10. 分类删除后原分类查询返回不存在；迁入全部的消息按原入箱顺序接在全部现有消息之后。
11. Snapshot 保存分类、消息归属、有效状态、已读集合与各分类版本；Restore 后未读数、清单顺序与重复已读的幂等性保持一致。

硬约束：同一消息在任一时刻只属于一个有效分类；未读数只允许由同一版本的有效消息集与已读集合计算；已读集合增删幂等，重复已读不改变结果；分类删除必须把未读消息迁入全部，且已读状态不因迁移改变。分类删除与批量已读并发时，已读状态必须可解释且不丢失。

三端对数时只看两个数：同一版本下的未读清单长度与未读数；两者对不上就算失败。请给出重算实现、有效集版本与分类迁移说明，并附一张撤回、重复已读、删除分类三种场景的核对表。

## 运行

在 WSL Ubuntu 或任意安装了 Go 1.23 的环境中执行：

```bash
go test ./... -count=1
```

模块路径与导入路径均为 `gsb/batch55-go-app-messaging-01`，测试文件位于 `tests/test_messaging_unread_recount_test.go`。
