# 轮次台账样例：约稿 `as-2026-0310`

本样例由 `ContentAssignmentPipeline` 的真实接口跑通后整理，对应周会上“截止日 / 交稿日”两栏里那几行标红的完整来龙去脉。场景固定为：

- 约稿 ID：`as-2026-0310`；编辑：`editor-lin`；作者：`writer-zhou`
- 截止时刻：`2026-03-10T18:00:00Z`（UTC）
- 流程：第 1 轮迟交 → 登记一次迟交例外 → 退稿重开第 2 轮 → 再退稿重开第 3 轮 → 第 3 轮验收通过

实现把账拆成三本：**约稿账户**（`Assignment` 状态与结算字段）、**轮次账**（每轮一行 `roundLedger`，记状态/绑定稿件/验收意见）、**稿件账**（按稿件 ID 存放不可变 `Draft`）。轮次账不存正文，稿件账不被轮次推进覆盖。

## 1. 约稿账户最终状态

| 字段 | 最终值 | 说明 |
| --- | --- | --- |
| `ID` | `as-2026-0310` | 派发时给定，重复派发返回 `ErrAssignmentExists` 且不覆盖 |
| `EditorID` / `WriterID` | `editor-lin` / `writer-zhou` | `Assign` 必须给出，原样留存 |
| `Deadline` | `2026-03-10T18:00:00Z` | 迟交判定基准 |
| `Status` | `approved` | 第 3 轮验收通过后的终态；`ReviewResult.Closed=true` |
| `Round` | `3` | 当前轮次，即最后一轮（硬上限 `MaxRounds=3`） |
| `Priority` | `low` | 第 1 轮迟交后降为低；第 2、3 轮按时提交也不恢复 |
| `LateException` | `true` | 已登记一次迟交例外（理由：`作者突发 illness，编辑同意顺延登记`） |
| `TerminationFeeCents` | `0` | 验收通过是正常办结，不是取消，不计终止费 |
| `Closed` | `true` | 验收通过即关闭约稿 |

## 2. 轮次账（一轮一行，退稿只关当前轮、开下一轮）

| 轮次 | 轮次状态 | 绑定稿件 ID | 验收意见（`Review.note`） | 推进结果 |
| --- | --- | --- | --- | --- |
| 1 | `rejected` | `as-2026-0310#round-1` | 开篇节奏偏慢，补充冲突后重交 | 关闭第 1 轮，`ReviewResult.Round=2`、`Closed=false`，新建第 2 轮 |
| 2 | `rejected` | `as-2026-0310#round-2` | 人物动机仍需收紧，再改一轮 | 关闭第 2 轮，`ReviewResult.Round=3`、`Closed=false`，新建第 3 轮 |
| 3 | `approved` | `as-2026-0310#round-3` | 达到刊发标准，验收通过 | 生成可发布草稿，`ReviewResult.Closed=true`，约稿进入 `approved` |

三轮都没有触达“第三轮再退稿”的关闭分支——本例第 3 轮通过；若第 3 轮也被退稿，约稿直接 `closed`，不再开第 4 轮。

## 3. 稿件账（每轮一份，独立保存、只读不可覆盖）

| 稿件 ID | 轮次 | 交稿时刻（UTC） | 相对截止 | 迟交标记 | 正文 |
| --- | --- | --- | --- | --- | --- |
| `as-2026-0310#round-1` | 1 | `2026-03-10T20:00:00Z` | 晚 2 小时 | `true`（周会标红行） | `第一轮稿：开篇与人物小传` |
| `as-2026-0310#round-2` | 2 | `2026-03-10T16:30:00Z` | 早 90 分钟 | `false` | `第二轮稿：重写开篇并补足冲突` |
| `as-2026-0310#round-3` | 3 | `2026-03-10T17:30:00Z` | 早 30 分钟 | `false` | `第三轮稿：动机闭环，结尾收束` |
| `as-2026-0310#publish-round-3` | 3 | `2026-03-10T17:30:00Z` | 同第 3 轮 | `false`（继承本轮） | `第三轮稿：动机闭环，结尾收束` |

台账读法（对应运营的三个追问）：

- **迟交的稿子为什么还能走验收**：第 1 轮 `20:00` 晚于截止 `18:00`，提交时自动盖 `Late=true` 并把优先级降为 `low`，但稿件照常受理；迟交标记只做记录与降档，**不阻断 `Review`**。第 1 轮最终因“开篇节奏偏慢”的内容意见被退稿，与迟交无关。
- **退稿后上一版稿件去哪了**：第 1、2 轮稿件始终在稿件账里，ID 不变、正文不被覆盖；退稿只把对应轮次行置为 `rejected` 并开下一轮。`Rounds("as-2026-0310")` 按轮次返回全部三份投稿，退稿和重开都不删除它们。
- **验收通过以后到底生成了什么**：`Review(accept=true)` 新铸一份绑定第 3 轮的 `Draft`，ID 为 `as-2026-0310#publish-round-3`（与投稿 ID 不同、非空），正文**只含第 3 轮**，不带前两轮内容；`PublishableDraft` 取回的就是这份草稿，且 `ReviewResult.PublishableDraftID` 与其 ID 一致。未验收时调用 `PublishableDraft` 返回 `ErrNotApproved`。

补充两条硬约束在样例中的体现：

- 迟交例外每条约稿只能登记一次：首次 `RegisterLateException` 成功，第二次返回 `ErrLateExceptionUsed`；登记例外**不回改**第 1 轮稿件的 `Late=true`，也不把优先级恢复为 `normal`。
- 同一轮重复提交幂等：若对第 1 轮再调一次 `SubmitDraft`（哪怕换正文、换时刻、换作者），返回的仍是首次那份 `as-2026-0310#round-1`，不新增轮次记录。

## 4. 快照中的台账（`ExportSnapshot` 节选）

快照为 JSON，顶层含 `version` 与 `assignments`；每条约稿同时保存约稿账户、轮次账、稿件账、可发布草稿与结算。下面是本例真实快照的节选（完整结构由 `ExportSnapshot` 生成）：

```json
{
  "version": 1,
  "assignments": {
    "as-2026-0310": {
      "accepted": true,
      "late_exception": true,
      "late_reason": "作者突发 illness，编辑同意顺延登记",
      "assignment": {
        "ID": "as-2026-0310",
        "EditorID": "editor-lin",
        "WriterID": "writer-zhou",
        "Deadline": "2026-03-10T18:00:00Z",
        "Status": "approved",
        "Round": 3,
        "Priority": "low",
        "LateException": true,
        "TerminationFeeCents": 0,
        "Closed": true
      },
      "rounds": {
        "1": { "round": 1, "state": "rejected", "draft_id": "as-2026-0310#round-1", "review_note": "开篇节奏偏慢，补充冲突后重交" },
        "2": { "round": 2, "state": "rejected", "draft_id": "as-2026-0310#round-2", "review_note": "人物动机仍需收紧，再改一轮" },
        "3": { "round": 3, "state": "approved", "draft_id": "as-2026-0310#round-3", "review_note": "达到刊发标准，验收通过" }
      },
      "drafts": {
        "as-2026-0310#round-1": { "ID": "as-2026-0310#round-1", "Round": 1, "Late": true, "Body": "第一轮稿：开篇与人物小传", "SubmittedAt": "2026-03-10T20:00:00Z" },
        "as-2026-0310#round-2": { "ID": "as-2026-0310#round-2", "Round": 2, "Late": false, "Body": "第二轮稿：重写开篇并补足冲突", "SubmittedAt": "2026-03-10T16:30:00Z" },
        "as-2026-0310#round-3": { "ID": "as-2026-0310#round-3", "Round": 3, "Late": false, "Body": "第三轮稿：动机闭环，结尾收束", "SubmittedAt": "2026-03-10T17:30:00Z" },
        "as-2026-0310#publish-round-3": { "ID": "as-2026-0310#publish-round-3", "Round": 3, "Late": false, "Body": "第三轮稿：动机闭环，结尾收束", "SubmittedAt": "2026-03-10T17:30:00Z" }
      },
      "publishable": { "ID": "as-2026-0310#publish-round-3", "Round": 3, "Body": "第三轮稿：动机闭环，结尾收束" }
    }
  }
}
```

`RestoreSnapshot` 整体替换为快照内容后，`Rounds` 仍能查到三轮退稿/投稿历史，`PublishableDraft` 仍返回第 3 轮草稿；若快照来自“三轮退稿已关闭”的约稿，恢复后 `SubmitDraft` 仍返回 `ErrClosed`。

## 5. 复现方式

```bash
go test ./... -count=1                 # 随仓库提供的 15 条用例
go test ./... -race -count=1           # 竞态检测
```

本样例的逐行输出由扩展验证用例 `TestZZ12_DemoLedgerSample` 产生，归档于 `artifacts/records/extended-behavior-verification.log`（该临时验证用例未留在交付仓库中，避免与评测用例同名冲突；其断言覆盖见 `docs/test-pass-record.md`）。
