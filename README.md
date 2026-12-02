# batch55-go-app-content-09

## 题面

编辑部把约稿台账摊在周会上：一栏是截止日，一栏是交稿日，几行已经标红。运营追问三件事：迟交的稿子为什么还能走验收，退稿后上一版稿件去哪了，验收通过以后到底生成了什么。主编要求把每一轮的来龙去脉写清楚，不能再用一句已处理带过。问题落在模块 `gsb/batch55-go-app-content-09` 的文件 `content_assignment_pipeline.go`，包名 `task`，核心类型 `ContentAssignmentPipeline`。它管约稿派发、接受、分轮投稿、迟交例外、验收、退稿重开、取消与结算，轮次账和稿件账必须分开记。关键方法签名：
NewContentAssignmentPipeline() *ContentAssignmentPipeline
Assign(assignmentID, editorID, writerID string, deadline time.Time) (Assignment, error)
Accept(assignmentID string) (Assignment, error)
SubmitDraft(assignmentID, writerID, body string, at time.Time) (Draft, error)
RegisterLateException(assignmentID, reason string) error
Review(assignmentID string, accept bool, note string) (ReviewResult, error)
Cancel(assignmentID string) (Settlement, error)
Rounds(assignmentID string) ([]Draft, error)
Priority(assignmentID string) (string, error)
PublishableDraft(assignmentID string) (Draft, error)
ExportSnapshot() ([]byte, error)
RestoreSnapshot(data []byte) error

需要修好的行为：
1. 派发约稿必须给出截止时刻、编辑与作者，新约稿处于已派发、第一轮、优先级正常；重复派发返回 ErrAssignmentExists，不得覆盖原约稿。
2. 接受只允许已派发约稿，接受后进入已接受；稿件只能在已接受状态提交，未派发或已关闭的约稿接受返回 ErrInvalidState，其他状态提交同样返回 ErrInvalidState。
3. 截止前提交的稿件不带迟交标记；截止后提交自动带迟交标记，并把约稿优先级降为低，但稿件仍然受理。
4. 迟交例外每条约稿只能登记一次，重复登记返回 ErrLateExceptionUsed；登记例外不改变稿件已经带上的迟交标记。
5. 每轮投稿独立保存且不可覆盖，最多三轮；每轮的投稿标识按约稿与轮次生成，退稿只关闭当前轮次并开启下一轮，旧轮次稿件仍可通过 Rounds 查到，且不会因退稿被删除。
6. 验收通过必须生成一份绑定本轮稿件的新草稿，草稿标识非空，且只包含本轮正文、不带前几轮内容；未验收时查询可发布草稿返回 ErrNotApproved。
7. 验收不通过时轮次加一；第三轮再退稿后约稿关闭，后续提交返回 ErrClosed；轮次用尽不得再开新轮。
8. 取消分两种：派发后接受前取消不产生终止费，接受后取消记录五百元终止费并关闭约稿；已验收或已关闭的约稿不能取消，取消请求重复提交返回同一结算结果。
9. 结算返回当前状态、已用轮次与终止费，已用轮次按已经提交稿件的轮次数计算；终止费只在接受后取消时出现，退稿与关闭都不计终止费。
10. 同一轮重复提交返回首次稿件，稿件标识、正文、提交时刻与迟交标记都取第一次，不新增轮次记录。
11. 验收、退稿、取消与投稿在同一临界区推进，同一约稿并发验收只能有一个结果，查询与快照读取不得看到半更新的轮次。
12. 快照保存约稿状态、轮次、每轮稿件与终止费；恢复后退稿历史仍可查，已关闭约稿不能重新提交。硬约束：每轮投稿只读且不可覆盖，最多三轮是硬上限；同一轮重复提交必须幂等；迟交标记不阻断验收，但优先级必须保持低档。交付轮次台账样例、退稿与重开说明，以及本地测试通过记录。

## 运行方式

```bash
go test ./... -count=1
```

模块路径为 `gsb/batch55-go-app-content-09`，根目录实现包名为 `task`，测试位于 `tests` 目录。
