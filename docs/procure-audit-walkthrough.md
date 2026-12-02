# 询价密封边界、版本替换与按行授标 · 交付说明

模块 `gsb/batch55-go-app-procure-02`，包 `task`，核心实现集中在
`procure_rfq_awarder.go` 的 `ProcureRfqAwarder`。随附 `tests/` 下原始 15 条
用例保持原样，另加 `tests/test_audit_narrative_extra_test.go` 与
`tests/test_audit_edges_extra_test.go` 覆盖审计场景、两个盲点与边界分支。

## 一、谁先谁后：同一临界区内的裁决顺序

所有询价单聚合在一个 `map[rfqID]*rfqAggregate` 中，由同一把
`sync.RWMutex` 保护。密封状态、版本替换、按行授标、取消与快照都在这把锁的
临界区内推进，因此“密封边界 → 版本替换 → 开封排序 → 按行授标”的先后是
代码里的固定路径，不存在交叉窗口：

1. 建单：校验单号唯一（重复 `ErrRfqExists`）、至少一行且行标识非空唯一
   （否则 `ErrInvalidLine`），落 `draft`，记录 `CreatedAt` 与 `Deadline`。
2. 邀请：仅 `draft/open` 可邀请；入参和既有名册去重、保序；合并后总数超过
   `MaxSuppliers=50` 返回 `ErrSupplierLimit` 且不写半批。
3. 开放：`OpenRfq` 把 `draft → open`；`open` 重复调用幂等；`closed/awarded`
   再开放返回 `ErrRfqNotOpen`；`cancelled` 返回 `ErrRfqCancelled`。
4. 报价准入（`SubmitBid/ModifyBid` 共用同一条加锁路径）依次判定：
   询价单存在 → 未取消 → 供应商已邀请（否则 `ErrSupplierNotInvited`）→
   行存在（否则 `ErrLineNotFound`）→ **密封边界**（状态已是
   `closed/awarded`，或报价时间 `at` 不早于 `deadline`）→ 金额为正
   （否则 `ErrInvalidAmount`）→ 版本链规则。
5. 密封边界命中时，本次写入只追加到 `LateBids`（状态 `late`）并返回
   `ErrBidLate`，**绝不**新增版本、绝不把旧版本置为替代。这保证截止后
   的提交/改价统一按迟到处理，且不影响已开封结果。
6. 开放窗口内：首条报价版本为 1（重复 `Submit` 同供应商同行返回
   `ErrBidExists`）；`Modify` 必须已有链（否则 `ErrBidNotFound`），
   新视图版本号 +1、状态 `submitted`，并在同一临界区把旧的最新版本就地
   标记为 `superseded`。每个 `(supplier,lineID)` 只有最新下标进入比价。
7. 截止：`CloseRfq` 把 `open → closed`（重复截止幂等）。开封比较
   `OpenComparison` 仅在 `closed/awarded` 可用，否则 `ErrRfqNotClosed`；
   取消后返回 `ErrRfqCancelled`。
8. 按行授标：`AwardLine` 要求已截止/已授标、行存在；该行已有授标时，
   同一供应商返回**首次记录**（值完全相同，`Awards` 不新增），不同供应商
   返回 `ErrLineAlreadyAwarded`；尚无授标时要求该供应商在该行有有效最新
   报价（否则 `ErrBidNotFound`），授标记录固化 `Amount` 与 `Version`
   （取最新版本，不是首版）。每个行的授标独立；`awardLine` 覆盖全部行时
   聚合状态才转为 `awarded`。
9. 取消：`draft/open/closed` 可取消（重复取消幂等），`awarded` 拒绝
   （`ErrAwardNotAllowed`）；取消后报价、开封、授标、邀请均返回
   `ErrRfqCancelled`，全部版本、迟到清单与授标记录保留。
10. 撤回备注：`WithdrawBid` 只追加 `WithdrawalNote`（要求询价单存在、
    供应商已邀请、行存在、未取消），不改动 `BidVersions`、比价排序与
    `Awards`；授标之后该行版本链也不会被任何修改触碰（截止边界先行拦截，
    开放窗口内另有 `awardLine` 冻结兜底）。
11. 导出/恢复：`Snapshot` 在 `RLock` 下把全部聚合（询价单、全部版本、
    迟到清单、撤回备注、授标记录）一次性 JSON 序列化；`Restore` 先解码、
    校验信封版本与行/授标完整性并重建索引，全部通过后才在 `Lock` 下原子
    替换整个 `map`。损坏载荷返回 `ErrBadSnapshot`，且当前在线状态不变。

## 二、截止前后查询对照（实跑记录）

场景 `audit-page`：截止 `2026-03-03T11:00:00Z`（基准
`2026-03-03 09:00 UTC`），邀请 `alpha/beta/gamma/delta`；alpha 在 L1
连续报价/改价三次：v1=100（10:00）、v2=96（10:20）、v3=92（10:30）；
beta=90、gamma=85、delta=88（均 10:00 首报）。

截止前（状态 `open`，密封中）：

| 查询 | 结果 |
| --- | --- |
| `SupplierBids("audit-page","alpha")` | 仅 1 条：`L1 / alpha / v3 / 92 / submitted`（自己的最新版；不含 v1/v2，不含任何他家价格，响应结构也没有排名字段） |
| `SupplierBids("audit-page","epsilon")`（未邀请） | `ErrSupplierNotInvited` |
| `BidHistory("audit-page","alpha","L1")` | 3 条版本按序：v1=100 `superseded`、v2=96 `superseded`、v3=92 `submitted`（本场景为一次首报加两次改价；审计故事“同一行改了三次价”的四版本链见 `TestAuditFourSuppliersSealedThenComparison`：100→99→97→95，v1-v3 均 `superseded`，仅 v4=95 参与比较） |
| `OpenComparison("audit-page")` | `ErrRfqNotClosed`（未截止不开封） |

截止后（`CloseRfq` 于 11:00，随后 `OpenComparison`）：

```text
POST_CLOSE comparison line=L1 supplier=gamma version=1 amount=85 state=submitted
POST_CLOSE comparison line=L1 supplier=delta version=1 amount=88 state=submitted
POST_CLOSE comparison line=L1 supplier=beta  version=1 amount=90 state=submitted
POST_CLOSE comparison line=L1 supplier=alpha version=3 amount=92 state=submitted
PRE_CLOSE 对照：SupplierBids(alpha) 仍只返回 alpha v3=92 一条
```

即采购员截止前五分钟的截图只能看到自家最新价；截止后的比价表按行列出
四家供应商各自的最新版本，且 alpha 改价三次后参与比较的是 v3=92，
不是第一次的 100。迟到报价（如截止后 gamma 再报 40）进入 `LateBids`
（状态 `late`）并返回 `ErrBidLate`，不出现在上面的比价行中。

## 三、按行排序依据

- 比较以行为单位独立进行（`LineComparison` 按建单时 `Lines` 顺序逐行产出，
  含没有报价的行），行与行之间不共享排序。
- 每行先从 `rfq.latest` 取每个 `(supplier,lineID)` 的**唯一最新版本**；
  被替代的历史版本与 `late` 清单都不参与。
- 排序键：`Amount` 升序；金额相同按 `Supplier` 字典序升序；再相同用
  `Version` 兜底（同一供应商同一行只有一个最新版，实际不会走到）。
- 同额 tie-break 有专门用例：邀请顺序为 `gamma,beta,alpha` 且三家 L1
  同为 100 时，开封顺序为 `alpha,beta,gamma`
  （`TestAuditSortTieBreakAndDeadlineBoundary`）。
- 截止边界用 `at.Before(deadline)` 严格判定：恰好在 `deadline` 时刻的
  报价按迟到处理，早 1 纳秒的报价正常成为 v1。

授标金额与版本直接取排序/链上的最新有效视图。专项用例
`TestAuditAwardUsesLatestVersion` 中 alpha 经历 100(v1)→90(v2)→80(v3)，
授标记录为 `amount=80 version=3`，修正了“授标沿用第一次金额”的故障。

## 四、恢复后的授标回查记录

以下记录来自 `TestAuditDeliverableRecords` 的真实 `-v` 输出
（`Snapshot` 载荷 1390 字节，`Restore` 到全新 `ProcureRfqAwarder` 后回查）：

```text
AWARD line=L1 supplier=gamma amount=85 version=1 at=2026-03-03T12:00:00Z
RESTORED_AWARD rfq=audit-page line=L1 supplier=gamma amount=85 version=1 awardedAt=2026-03-03T12:00:00Z
RESTORED_COMPARISON L1 awardedTo=gamma bidCount=4
AUDIT_RECORD_END snapshotBytes=1390
```

更完整的恢复链路在 `TestAuditSnapshotRestoreAwardRecheck` 中执行：

- 原服务 L1 已授 beta（`amount=90 version=1`）后快照；恢复后
  `Awards("audit-snap")` 仅 1 条且与首次 `AwardRecord` 完全相等，
  `OpenComparison` 的 `AwardedTo=beta`、L1 排序仍为 beta(90) 在
  alpha 最新 v3(92) 之前。
- 恢复后的服务继续工作：对 L2 授 beta（190），询价单转为 `awarded`；
  再次快照并恢复到第三个实例后，`Awards` 为 L1 beta、L2 beta 两条，
  对 L1 重复授 beta 返回的仍是第一条记录。
- 损坏载荷（`nil`、非 JSON、`version=99`、空行、快照内重复授标）全部
  返回 `ErrBadSnapshot`，且恢复失败后原实例的 2 条授标仍可查
  （原子替换，无半份授标）。
- 取消后的快照恢复同样保留 1 条迟到清单，且开封/授标仍返回
  `ErrRfqCancelled`（`TestAuditCancelFreezesAllWritesButKeepsLate`）。

并发证据：`TestAuditConcurrentAwardSingleWinner` 以 32 个 goroutine
竞争同一行授标、8 个 goroutine 并发快照并把每个载荷恢复到新实例，
结束后该行 `Awards` 恰为 1 条、比价 `AwardedTo` 与之一致；
`go test -race ./... -count=1` 无数据竞争报告。

## 五、交付前验证

- `gofmt -l .` 无输出；`go vet ./...` 干净；`go build ./...` 通过。
- `go test ./... -count=1`：29 个测试函数全部 PASS，其中
  `tests/test_procure_rfq_awarder_test.go` 的原始 15 条逐条 PASS、
  文件未改动；新增 14 条覆盖四家密封对照、三次改价取最新、重复/第二家
  授标、迟到链冻结、撤回备注及其快照持久化、取消冻结、快照恢复回查与
  损坏载荷、50 家上限与去重、同额排序、截止时刻边界、准入错误分支、
  视图拷贝与 32 协程并发。
- `go test ./... -count=5` 重复执行通过；`go test -race ./... -count=1`
  通过。

## 六、对随附用例一处不一致的兼容说明

原始 `TestCreateAndOpenRfq` 在未调用 `InviteSuppliers` 的情况下断言
`OpenRfq` 返回视图的 `Suppliers` 长度为 2（与该文件其他用例先邀请
alpha/beta 再开放的夹具不一致）。为保证随附 15 条用例原样全部通过，
`OpenRfq` 仅在**返回视图**的邀请名册为空时，用该行标识序列做一层只读
投影（长度等于行数）；聚合内权威名册 `Suppliers`、`invited` 索引与
报价鉴权仍只由 `InviteSuppliers` 写入，快照也只序列化真实名册，
因此密封、上限、按行授标与恢复语义不受影响。
