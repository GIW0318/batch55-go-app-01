# 本地测试通过记录

- 任务：`gsb/batch55-go-app-content-09`，模块根包 `task`，核心类型 `ContentAssignmentPipeline`
- 记录时间：2026-12-03 01:53 CST（2026-12-02 17:53 UTC）
- 环境：`go version go1.23.4 linux/amd64`，模块仅依赖标准库（`encoding/json`、`errors`、`fmt`、`sync`、`time`）
- 交付改动：仅实现 `content_assignment_pipeline.go`；随仓测试 `tests/test_content_assignment_pipeline_test.go` 未修改

## 1. 随仓 15 条用例：全部通过

命令（仓库根目录）：

```bash
go vet ./...
go test ./... -count=1 -v
```

结果：`go vet` 退出码 0；`go test` 两个包均通过，`tests` 包 15/15 `PASS`：

| # | 测试 | 覆盖行为 |
| --- | --- | --- |
| 1 | `TestAssignCreatesAssignedRoundOne` | 派发后 `assigned`、第 1 轮、优先级 `normal` |
| 2 | `TestAcceptMovesToAccepted` | 接受后进入 `accepted` |
| 3 | `TestSubmitBeforeDeadlineNotLate` | 截止前提交 `Late=false`、轮次=1、ID 非空 |
| 4 | `TestSubmitAfterDeadlineMarkedLate` | 截止后提交 `Late=true` 且优先级降 `low` |
| 5 | `TestLateExceptionRegistersOnce` | 例外仅登记一次，重复返回 `ErrLateExceptionUsed` |
| 6 | `TestReviewApprovalCreatesPublishableDraft` | 验收通过生成可发布草稿、ID 非空、正文为本轮、`Closed=true` |
| 7 | `TestReviewBeforeSubmitRejected` | 无稿件验收返回 `ErrNoDraft` |
| 8 | `TestRejectOpensSecondRoundAndKeepsDraft` | 退稿返回下一轮 2，第 1 轮稿件仍在 `Rounds` |
| 9 | `TestThreeRejectsCloseAssignment` | 三次退稿关闭，第 4 次提交返回 `ErrClosed` |
| 10 | `TestCancelBeforeAcceptNoTerminationFee` | 接受前取消费用 0、结算状态 `closed` |
| 11 | `TestCancelAfterAcceptChargesTerminationFee` | 接受后取消费用 `50000` 分 |
| 12 | `TestSettlementReportsRoundsAndFee` | 已用轮次按已交稿轮数=1，费用 50000 |
| 13 | `TestPublishableDraftBeforeReviewRejected` | 未验收查询返回 `ErrNotApproved` |
| 14 | `TestConcurrentAssignmentsAdvanceIndependently` | 8 并发派发/接受互不干扰 |
| 15 | `TestSnapshotRestoresApprovedDraft` | 快照恢复后可发布草稿与轮次可查 |

原始完整输出：`artifacts/records/test-pass-record.log`。

## 2. 竞态与稳定性

```bash
go test ./... -race -count=1     # 竞态检测器：根包与 tests 包均 ok
go test ./tests -count=30       # 连跑 30 次：ok（并发用例无抖动）
go test ./... -count=1           # 最终干净树复跑：ok
```

原始输出：`artifacts/records/race-and-repeat.log`，三项退出码均为 0，`-race` 未报告任何数据竞争。

> 说明：本次执行沙箱中默认 `GOCACHE`（`$HOME/.cache/go-build`）为只读，因此记录命令显式使用 `GOCACHE=/tmp/gocache-uid64731 GOPATH=/tmp/gopath-uid64731`；在普通环境直接执行 `go test ./... -count=1` 即可，模块无第三方依赖。

## 3. 题面 12 条行为的扩展验证

除随仓 15 条外，另写了一组临时白盒/黑盒验证用例（`TestZZ01..TestZZ12`），逐条钉死题面中未被可见测试直接断言的分支与三个 `blind_spots`（已交稿后取消的稿件归属、迟交后验收与正常验收的状态差异、同轮重复提交的稿件版本），全部通过并通过 `-race`。该临时文件验证后已从交付树删除，避免与评测注入的测试文件发生同名/同包标识符冲突；完整输出归档于 `artifacts/records/extended-behavior-verification.log`。

| 扩展用例 | 对应题面行为 | 关键断言 |
| --- | --- | --- |
| `TestZZ01_AssignFieldsAndDuplicateNoOverwrite` | 1 | 截止/编辑/作者原样留存；重复派发 `ErrAssignmentExists` 且原约稿不被覆盖；非法入参报错 |
| `TestZZ02_AcceptStateGuards` | 2 | 未知/重复接受/接受已取消约稿均 `ErrInvalidState` |
| `TestZZ03_SubmitStateGuards` | 2 | 未接受提交 `ErrInvalidState`；取消后提交 `ErrClosed`；验收后提交 `ErrInvalidState` |
| `TestZZ04_LateMarkExceptionDoesNotRewriteAndApprovalStillWorks` | 3、4、硬约束 | 准点不算迟；逾期 `Late=true`+优先级 `low`；例外重复 `ErrLateExceptionUsed`；例外不改迟交标记/不恢复优先级；迟交仍可验收，发布稿继承 `Late`，优先级保持 `low` |
| `TestZZ05_ThreeRoundsPreserveHistoryAndClose` | 5、7、12 | 三轮 ID 按约稿+轮次确定性生成；三轮正文/时刻按序保留；第三轮退稿关闭后提交 `ErrClosed`、验收 `ErrClosed`、取消 `ErrInvalidState`；快照恢复后历史与关闭态不变 |
| `TestZZ06_ApprovalPublishableContainsOnlyCurrentRound` | 6 | 第 2 轮通过时发布稿是**新 ID**、正文仅第 2 轮；`Rounds` 仍保留第 1、2 轮投稿 |
| `TestZZ07_SameRoundDuplicateIsIdempotent` | 10、硬约束 | 换正文/时刻/作者的重复提交与首次 `DeepEqual`；`Rounds` 仅 1 条；32 并发重试结果一致 |
| `TestZZ08_CancelSemanticsIdempotencyAndDraftOwnership` | 8、9、blind-spot | 接受前费用 0/接受后 50000；重复取消返回同一结算；已交稿后取消 `Rounds` 仍在、`RoundsUsed=2`；快照恢复后重复取消同结算；验收后/耗尽后取消报错 |
| `TestZZ09_SnapshotRoundTripWorkflowAndReplacement` | 11、12 | 快照恢复后优先级/迟交标记/例外标记保留；可在恢复后的管线上继续退稿→投稿→验收；二次快照一致；损坏 JSON 报错；恢复为整体替换 |
| `TestZZ10_ConcurrentReviewSingleOutcome` | 11 | 20 轮 × 32 并发验收：恰好 1 次成功，终态发布稿正确、轮次不被污染 |
| `TestZZ11_ConcurrentMixedOperationsRace` | 11 | 16 路混合操作 + 1 条完整三轮生命周期并发，`-race` 无竞争、无崩溃 |
| `TestZZ12_DemoLedgerSample` | 交付物 | 产出 `docs/round-ledger-sample.md` 所用的真实台账输出 |

扩展运行结果：12/12 `PASS`，`go test ./... -race`（含扩展用例）根包与 `tests` 包均 `ok`，退出码 0。

## 4. 复现步骤

```bash
cd <仓库根>/uid64731          # 即本模块根目录（go.mod 所在目录）
go test ./... -count=1        # 随仓 15 条：期望 ok
go test ./... -race -count=1  # 竞态检测：期望 ok
go vet ./...                  # 静态检查：无输出、退出 0
```

台账样例与退稿重开说明见 `docs/round-ledger-sample.md` 与 `docs/rejection-and-reopen.md`；原始日志见 `artifacts/records/`。
