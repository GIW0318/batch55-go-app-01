# batch55-go-app-support-03 / support_ticket_merge_split

- 模块路径：`gsb/batch55-go-app-support-03`
- 包名：`task`
- 源文件：`support_ticket_merge_split.go`
- 测试文件：`tests/test_support_ticket_merge_split_test.go`
- 类型名：`SupportTicketMergeSplit`

## 题面

客服工单合并专席在季度复盘时摊开两张单：一张是把五条同一故障的工单并到主单后，客户在主单里的回复找不到原来是谁报的，旧单还在继续收新消息；另一张是从主单拆出的子单上线后，切点前后各有一条消息同时出现在两张单里，两个客服各回了一遍。值班主管把工单谱系表压在两张单上面，要求先把谁继承谁、每条消息归谁、SLA 从哪一刻起算讲清楚，再谈页面怎么展示。促销期工单量翻了三倍，任何一次归属错乱都会让客户收到重复回复。请在模块 `gsb/batch55-go-app-support-03` 的 `support_ticket_merge_split.go` 中实现 `SupportTicketMergeSplit`，以工单谱系作为唯一事实源，把合并、拆分、消息迁移和 SLA 归属固定下来。对外入口：`NewSupportTicketMergeSplit() *SupportTicketMergeSplit`；`OpenTicket(id, subject string, openedAt, slaSeconds int64) (*Ticket, error)`；`AppendMessage(ticketID, body string, receivedAt int64) (*Message, error)`；`OpenMerge(caseID string, memberIDs []string) (*MergeCase, error)`；`SelectSurvivor(caseID, ticketID string) error`；`Merge(caseID string) (*MergeCase, error)`；`OpenSplit(splitID, masterID, childID string) (*SplitDraft, error)`；`AssignCutpoint(splitID string, cutpoint int) error`；`Split(splitID string) (*Ticket, error)`；`Lineage(ticketID string) ([]LineageNode, error)`；`ConsumeSLA(ticketID string, seconds int64) error`。

需要做到：
1. 新建工单初始为开放状态、可写，SLA 按传入秒数全额计时，来源工单号就是自身；根工单在谱系中属于第一代，后续每经一次合并或拆分代际加一。
2. 追加消息使用全系统递增序号，写入时同时记录当前归属工单和原始来源工单；消息迁移到主单或子单后，原始来源标识不得被覆盖。
3. 合并案成员限定二到二十张工单，未知工单、重复成员或超过上限的合并案直接拒绝；一个合并案只产生一个主单；同一工单同时出现在两个开放合并案时拒绝，并提示先解除其中一个合并案。
4. 主单只能从合并案成员中选定，而且只能选定一次；非成员、已并入的旧单或二次改选都要拒绝，主单选择必须唯一。
5. 未选定主单不得执行合并；合并在一次提交内完成，重复执行同一合并案返回首次结果，不得重复迁移消息，也不得产生第二份 SLA 留档。
6. 合并后主单可继续追加消息，旧工单全部转为只读，旧单上的追加请求一律拒绝，历史消息迁到主单但保留原始来源标识。
7. 合并后由主单继续 SLA 计时，来源工单的 SLA 记录冻结留档并标明归属主单，不得再被消费；主单已用时长不因合并而重置。
8. 拆单草稿只能挂在开放或主单状态的工单上，切点必须落在该工单已有消息的序号范围内，超出范围的切点或空消息工单都拒绝。
9. 拆分按切点时刻划分：切点及以前的历史复制给子单并标为只读，切点之后的消息只归子单，主单不再可见；两个单不得同时拥有切点之后的消息。
10. 拆分子单从切点重新起算全额 SLA，不继承主单剩余时长；主单剩余时长保持不变，已冻结的来源工单 SLA 也不受影响。
11. 已合并的工单不得再次进入任何合并案；拆分子单不得拼回原谱系，只能作为新合并案进入新的谱系节点，再次合并时按新节点重新计代，不与原谱系混算；单次拆分涉及消息不得超过二百条，超限拒绝且不改动任何归属。

谱系查询要能给出每张工单的父单、代际和关系类型，根单代际为一。所有状态迁移与消息归属必须在同一事务内生效，任一步校验失败时工单状态、消息归属和 SLA 记录都保持原样；重复的合并或拆分请求按幂等处理，只能得到同一结果。

## 运行

```bash
go test ./...
```

仅使用 Go 标准库。
