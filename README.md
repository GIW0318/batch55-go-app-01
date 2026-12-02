# batch55-go-app-support-04

模块路径：`gsb/batch55-go-app-support-04`
包名：`task`
源文件：`support_problem_case.go`

## 题面

客服主管在周一例会上摊开两张工单：同一个支付回调故障下，运营刚把客户甲的单子按个别情况结案，下午问题单统一解决时又把这张单子重新关闭，客户收到两条互相矛盾的回复；另一头，一张已经关闭的问题单在隔天被新工单重新挂上，工程师以为旧修复仍然有效，排查又从头开始。请在模块 `gsb/batch55-go-app-support-04` 的 `support_problem_case.go` 中实现 `SupportProblemCase`，把问题单、工单关联与工单结论放在同一本账上。

对外接口保持一致：`NewSupportProblemCase() *SupportProblemCase`、`OpenProblem(id, title string) error`、`Link(problemID, ticketID string) error`、`ReleaseLink(problemID, ticketID string) error`、`ConfirmRootCause(problemID string) error`、`VerifyFix(problemID string) error`、`Resolve(problemID string) ([]string, error)`、`Close(problemID string) error`、`Links(problemID string) ([]ProblemLink, error)`、`MarkTicketHandled(ticketID, conclusion string) error`、`TicketConclusion(ticketID string) (string, bool)`、`Snapshot() ([]byte, error)`、`Restore(data []byte) error`。

行为要求：
1. `OpenProblem` 创建的问题单从调查中开始，编号重复返回已存在错误。
2. `Link` 只在问题单处于调查中、根因已确认或修复验证中时接受，关联唯一键为问题与工单，重复关联返回已存在错误；单个问题单的关联工单上限为 200。
3. `ConfirmRootCause` 只能从调查中推进到根因已确认，`VerifyFix` 只能从根因已确认推进到修复验证中，跳步返回状态错误。
4. `Resolve` 只能从修复验证中执行，执行前固定本次关联快照，再逐单裁决；超过 50 条关联时分批处理。
5. 批量解决只关闭仍开放且未被单独处理的关联工单，已单独处理的工单保留原结论并继续挂在关联中。
6. `ReleaseLink` 后该工单状态为已解除，不再参与批量解决，也不会被批量关闭。
7. `MarkTicketHandled` 的单独处理标记优先于后续批量裁决，标记本身不改变问题单状态。
8. `Resolve` 重复执行保持幂等，返回首次关闭的工单清单，不重复关闭也不改写已有关联。
9. `Close` 只能从已解决进入已关闭，关闭后不可复活；关闭后再 `Link` 返回关闭错误并提示新建问题单，`Close` 重复调用保持幂等。
10. 同一工单先后关联多个问题单时，批量解决只看仍开放的问题单关联，已关闭问题单的关联不参与裁决。
11. 修复回滚后旧工单重新出现时，只在新问题单下登记关联，原工单的原结论与关闭状态不被改写。
12. `Snapshot` 与 `Restore` 必须还原问题单状态、关联关系、单独处理结论与已关闭工单清单；同一问题单的 `Link`、`Resolve`、`Close` 串行执行，批量解决期间新到的关联不进入本次快照，不同问题单可以并行。

状态与归档说明：问题单按调查中、根因已确认、修复验证中、已解决、已关闭单向推进；关联按待确认、已关联、已解除或已随问题解决归档。工单结论只在首次单独处理时写入，后续批量动作不得覆盖，已解除的关联仍保留在历史中供客服追溯。

硬约束：问题单关闭不可复活；批量解决只影响开放且未单独处理的关联；关联唯一键为问题与工单；单问题关联上限 200，批量上限 50；批量裁决必须先固定关联快照再逐单处理，重复执行结果一致。

请提交 `support_problem_case.go` 和配套测试；本地 `go test ./...` 跑通后，再用一页纸交代问题单状态如何推进、批量快照在哪里截断、单独处理结论为何不能被覆盖。

## 运行

```bash
go test ./...
```
