# 勘误案状态流转说明（`ContentErrataCase`，包 `task`）

## 绑定关系

每个勘误案把三样东西绑死：**文章**（`ArticleID`）、**原文片段**（`Excerpt`）、**修订链**（`OriginalRevision` 指向被报告的已发布修订；`CorrectionRevision` 指向修正修订）。修正修订同时携带 `Supersedes = OriginalRevision`、`ErrataCaseID = 案件 ID`、`Excerpt = 片段`，因此勘误页永远能定位到“错在哪一版、改在哪一版”。幂等键为 `(ArticleID, Excerpt)`。

## 六个状态的允许操作

| 状态 | 允许的操作 | 流转结果与错误 |
| --- | --- | --- |
| `reported` 已报告 | `Verify`；`Void`；重复 `Report` 同键 | `Verify` → `verified`；`Void` → `voided`。对该案直接 `SubmitCorrection`/`Confirm`/`PublishCorrection`/`RejectCorrection` 返回 `ErrWrongCaseState`。 |
| `verified` 已核实 | `SubmitCorrection`；`Void`；再次 `Verify` | `SubmitCorrection` 生成一条 `draft` 修正修订（绑定原修订号、片段、案号），案件 → `fixing` 并记录 `CorrectionRevision`；`Void` → `voided`。重复 `Verify` 返回 `ErrWrongCaseState`。 |
| `fixing` 修正中 | `PublishCorrection`；`RejectCorrection`；`Void`；重复 `SubmitCorrection` | `PublishCorrection` 按“先写新修订为 `published` → 再把原修订置 `superseded` → 最后案件 → `published`”顺序提交，全程持锁、先校验后写入，无半态；`RejectCorrection` 删除草稿修订、`CorrectionRevision` 清零，案件退回 `verified`，链上不留发布修订；重复提交返回 `ErrCorrectionPending`；`Void` → `voided`（草稿记录保留）。 |
| `published` 已发布 | `Confirm`；`Void` | `Confirm` → `confirmed`，修订链原样保留；`Void` → `voided`（案件作废，不回滚已发布修订）。重复 `PublishCorrection` 返回 `ErrWrongCaseState`；`Confirm` 之前（含 `fixing`）调用返回 `ErrWrongCaseState`。 |
| `confirmed` 已确认 | 重复 `Confirm` | 重复 `Confirm` 直接返回同一案件、`nil`（幂等，只留一条记录）；`Void` 返回 `ErrWrongCaseState`，已确认案不可作废。 |
| `voided` 已失效 | 仅只读查询 `Case`/`Cases`/`RevisionChain` | 终态、不可复活：`Verify`、`SubmitCorrection`、`Confirm` 统一返回 `ErrCaseVoided`；`PublishCorrection`、`RejectCorrection` 同样拒绝；再次 `Void` 返回 `ErrWrongCaseState`。 |

## 撤下与重新发布

`WithdrawArticle(articleID)` 把该文章所有 `published` 修订置为 `withdrawn`（`superseded`/`draft` 维持原态，全部记录保留），并把 `reported`/`verified`/`fixing`/`published` 的开放案件批量置为 `voided`；`confirmed` 案件保持 `confirmed`。之后 `PublishArticle` 产生递增的新已发布修订，但不会复活任何失效案件；对同一片段再次 `Report` 仍命中幂等键并返回原失效案。

## 重复报告返回已有案时可见的字段

同 `(ArticleID, Excerpt)` 的重复 `Report` 不新建记录、案件数不增加、修订链不变，而是**原样返回首次登记的 `ErrataCase`**，可见字段为：

- `ID`：首次生成的案号（重复调用返回同一 `ID`）；
- `ArticleID`、`Excerpt`：文章与片段（幂等键本身）；
- `OriginalRevision`：首次报告指向的已发布修订号；
- `State`、`CorrectionRevision`：该案当前状态与已绑定的修正修订号；
- `ClientRef`：**首次**报告的来源单号；重复请求携带的新 `clientRef`（如 `ticket-9`）不会覆盖原值（如 `ticket-1`）。

重复 `Confirm` 同理返回同一案件，`ID` 与 `CorrectionRevision` 均不变。

## 快照

`Snapshot` 用标准库 `encoding/json` 输出全部案件、各文章修订链、登记顺序与修订号计数器；`Restore` 先解析并校验结构（版本、引用完整性、状态枚举、修订号唯一），失败返回 `ErrSnapshotCorrupt` 且不破坏当前状态，成功后整体替换。恢复后案件状态、修订号、片段与导出时逐项一致，后续操作的案号/修订号继续递增、不碰撞。
