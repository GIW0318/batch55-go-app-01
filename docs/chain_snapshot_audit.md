# 管理链快照与失效降级说明（审计交付）

- 模块：`gsb/batch55-go-app-org-07`
- 核心源码：`org_management_chain_snapshot.go`（包 `task`，类型 `OrgManagementChainSnapshot`）
- 给定验收测试：`tests/test_org_management_chain_snapshot_test.go`（15 个用例，**未修改、未跳过**）
- 并发/恢复补跑测试：`tests/supplement_concurrency_test.go`（新增 8 个用例）
- 逐单审计重建程序：`cmd/audit/main.go`
- 机器生成的逐单报告：`artifacts/chain_snapshot_audit_report.txt`
- 测试日志：`artifacts/test_run_verbose.txt`、`artifacts/test_run_race.txt`
- 一键复跑：`bash scripts/verify.sh`

## 1. 审计结论速览

题面三起事故在本实现中分别由以下机制封闭：

| 事故现象 | 根因 | 本实现的封闭机制 | 证据 |
| --- | --- | --- | --- |
| 主管更替后，上周已提交单被系统重新解析给新主管 | 审批时动态重读组织图，链归属随边变化 | `Submit` 时把三级链的**审批人顺序、层级、来源边 ID** 冻结进单据记录，之后 `Approve`/降级只遍历单据自身 `Chain`，不再查组织图 | `TestOrgChangeDoesNotAlterSubmitted`、`TestInvalidateUsesSnapshotNotNewOrg`；审计单 A |
| 二级审批人离职后，系统跳过其余节点直接转“链耗尽” | 失效后没有在原链内顺序寻找下一位可用者，或把“当前节点失效”误判为“全链耗尽” | `InvalidateApprover` 只在**该单冻结快照**内把节点置失效；推进时 `crossInvalidLocked` 按顺序跨过失效节点并逐节点留痕，只有走到 `len(Chain)` 仍无可用者才触发兜底 | `TestInvalidateCurrentApproverDegrades`；审计单 B（L2 失效→降级 L3 并批准）、C/D（三级全失效→兜底） |
| 同一员工登记出两条同时生效的管理边 | 激活新边前未校验既有生效边，停用与激活非原子 | `ActivateEdge` 在同一把锁内查 `effectiveByEmployee`，已有生效边即返回 `ErrEffectiveEdgeExists`；`RetireEdge` 置 `EdgeSuperseded` 并保留旧边与 `SupersededAt`，仅删除生效映射 | `TestSecondEffectiveEdgeRejected`、`TestRetireThenActivateNewEdge`；`TestSupplementConcurrentEdgeChurnSingleEffectiveEdge` |

硬约束全部由数据结构与串行锁保证：快照提交后不可改写（节点顺序/层级/来源边没有任何写入口）；降级下标始终落在 `req.Chain` 内；生效边映射每员工至多一条；所有状态变更在同一 `sync.RWMutex` 的写临界区串行执行；`Snapshot/Restore` 完整持久化当前下标与决策，恢复后不回退、不翻转。

## 2. 数据模型与不变量

### 2.1 管理边（组织图，可变的“新组织”）

`ManagementEdge` 三态：

- `EdgePending`：`RegisterEdge` 后待生效，**只是候选**，`freezeChainLocked` 的解析只认生效边，待生效边不参与任何链解析（`TestRegisterEdgePending`）。
- `EdgeEffective`：激活后生效。内部映射 `effectiveByEmployee[employeeID] -> edgeID` 保证同一员工同一时刻只有一条生效边。
- `EdgeSuperseded`：`RetireEdge` 停用后保留在 `edges` 表中，记录 `SupersededAt`，不删除，供 `EffectiveEdge(employeeID, at)` 做历史区间查询。

`ActivateEdge` 的校验顺序：边不存在 → `ErrEdgeNotFound`；已是 `EdgeEffective` → 幂等返回；已是 `EdgeSuperseded` → `ErrInvalidTransition`（被替代边不能复活，必须登记新边）；待生效但该员工已有别的生效边 → `ErrEffectiveEdgeExists`。

### 2.2 链快照（单据私有，冻结的“旧链”）

`Submit` 调用 `freezeChainLocked(requesterID, now)`，从提交人开始沿“提交时刻的生效边”向上最多取 `MaxChainDepth = 3` 级，每个节点写为：

```go
ChainNode{EmployeeID: managerID, Level: 1..3, State: NodeAvailable, SourceEdgeID: <来源边 EdgeID>}
```

- `EmployeeID/Level/SourceEdgeID` 一旦写入 `requestRecord.Chain` 即不再改写；组织变更只改动 `edges` 与 `effectiveByEmployee`，触达不到已存快照。
- `State` 允许在**本单快照内**从 `NodeAvailable` 变为 `NodeInvalid`（失效事件），这是快照唯一允许的 mutation。
- 每张单持有独立的 `[]ChainNode` 切片；并发提交各自 `make`/`append`，互不共享底层数组；`Chain`/`Request`/`InFlight` 返回的都是副本。

单据记录 `requestRecord` 还保存：`State`（六态生命周期）、`CurrentIndex`（当前轮次在快照中的下标；终态置为 `len(Chain)`）、`Decisions`（批准/拒绝/人工裁决决策）、`Traces`（失效登记、降级跳过、兜底、撤回、休假排除、人工裁决痕迹）、`Fallback` 策略、`Reason/ExhaustionReason/FallbackAt/WithdrawnAt`。

### 2.3 审计痕迹 `TraceEntry`

| Kind | 何时写入 | 关键字段 |
| --- | --- | --- |
| `node_invalid` | `InvalidateApprover` 命中快照中一个可用节点 | `Level/ApproverID/At/InvalidatedAt/Reason` |
| `degrade_skip` | 推进/降级跨过一个失效节点 | 被跳过节点、`InvalidatedAt`、`FromApprover -> ToApprover`、处理时刻 `At` |
| `fallback` | 快照内无可用节点、按单据策略兜底 | `Policy`、目标 `State`、`At`、完整原因 |
| `withdraw` | 提交人撤回 | 撤回人、时刻 |
| `vacation_proxy_excluded` | 冻结时某主管处于休假代理期 | 说明代理 ID 未写入快照 |
| `adjudicate` | 人工兜底后的裁决 | 裁决人、结论、时刻 |

## 3. 提交时链快照的来源（逐单“链从哪来”）

解析算法（`org_management_chain_snapshot.go:408` `freezeChainLocked`）：

1. 以提交人 `requesterID` 为起点，`level=1..3` 循环。
2. 每级在锁内调用 `effectiveEdgeAtLocked(currentEmployee, now)`：优先取 `effectiveByEmployee` 中的当前生效边且 `EffectiveAt <= now`；否则在已被替代边中按有效区间 `[EffectiveAt, SupersededAt)` 做历史解析。
3. 取边的 `ManagerID` 作为下一级节点，记录 `Level` 与 `SourceEdgeID=edge.EdgeID`，再以该经理为起点继续向上。
4. 第 1 级就没有生效边 → 返回 `ErrNoEffectiveEdge`，提交失败（`TestSubmitWithoutManagerRejected`）；汇报线不足三级则冻结已存在层级；遇到环按 `visited` 截断。

关键性质：**整条链的解析在同一把互斥锁内完成**。因此并发的边更替与提交之间，一次 `Submit` 看到的要么是完整旧组织图、要么是完整新组织图，不可能冻结出“一半旧节点一半新节点”的链。

提交时若某节点对应的审批人此前已被 `InvalidateApprover` 登记失效（`invalidAt` 全局表），冻结节点直接继承 `NodeInvalid` 并写 `node_invalid` 痕迹；若首位即全部失效，`Submit` 末尾的 `settleCurrentLocked` 会立即按兜底策略处理（补测 `TestSupplementInvalidBeforeSubmitFallback`）。

休假代理（`RegisterVacation`）只是人事元数据：链解析只跟随管理边的 `ManagerID`，代理人 ID 永远不会成为 `ChainNode`；冻结时若主管在代理期，仅追加一条 `vacation_proxy_excluded` 说明痕迹（补测 `TestSupplementVacationProxyNotInSnapshot`，审计单 EB）。

## 4. 失效降级与兜底：为什么只能沿快照

`InvalidateApprover(employeeID, now)`（`org_management_chain_snapshot.go:569`）在写锁内：

1. 登记 `invalidAt[employeeID]`（保留首次失效时刻）。
2. 遍历所有**非终态**单据（`Submitted/InProgress`）；终态单据（已批准/已拒绝/已撤回/待裁决）直接跳过——撤回后不能再降级，终态决策不翻转。
3. 在每张单自己的 `Chain` 中找到该审批人节点：若仍可用则置 `NodeInvalid` 并写 `node_invalid` 痕迹；一张单多个节点命中只计一次，返回值为本次新命中的在途单据数（`TestInvalidateCurrentApproverDegrades` 断言 `count==1`）。
4. 若被失效者正好持有当前轮次（`Chain[CurrentIndex]`），立即 `settleCurrentLocked` 降级；若失效的是未来节点，只标记，等审批推进到该位置时再跳过。

降级核心 `crossInvalidLocked`（`org_management_chain_snapshot.go:789`）从指定下标开始**只沿 `req.Chain` 向后**扫描连续失效节点，每个被跨过的节点追加一条 `degrade_skip`（含失效时刻与 `from -> to`），返回第一个可用节点下标；到达链尾返回 `len(Chain)`。

两条推进路径：

- 失效当前节点：`settleCurrentLocked`（`org_management_chain_snapshot.go:824`）从 `CurrentIndex` 开始跨失效。
- 审批通过当前节点后：`advanceAfterApprovalLocked`（`org_management_chain_snapshot.go:840`）从 `CurrentIndex+1` 开始跨失效。`Approve` 本身先校验 `caller == Chain[CurrentIndex].EmployeeID`，非当前节点一律 `ErrNotCurrentApprover`，不跳级、不代签；当前节点未处理时下一节点无法审批（`TestApproveInOrder` 先以 M-2 调用被拒）。

当跨过后下标等于链长，`triggerFallbackLocked`（`org_management_chain_snapshot.go:848`）按**单据上提交时冻结的 `FallbackPolicy`** 处理：

- `FallbackAutoReject` → 单据 `ApprovalRejected`，`Reason` 与 `ExhaustionReason` 记录策略、触发时刻（`FallbackAt`）和逐节点失效明细（`TestAllInvalidAutoReject`）。
- `FallbackManual` → 单据 `ApprovalExhausted`（待裁决），同样留痕（`TestAllInvalidManualFallback`）；之后可由 `Adjudicate` 由裁决人作出最终批准/拒绝，该方法只接受 `Exhausted` 状态。

降级绝不会引用 `edges`/新组织图去补人，也不会修改其他单据或其他节点的位置：每个单据只遍历自己的快照，全局失效表只提供“某人已失效”的事实与时间。

## 5. 新旧单边界

- 边界点 = `Submit` 成功返回的时刻。该时刻之后的一切组织变更（停用旧边、登记/激活新边、休假登记）只影响**之后的新提交**的 `freezeChainLocked`。
- 已提交单的审批归属唯一依据是其冻结 `Chain`；`RetireEdge` 的注释与实现都不触碰 `requests`。
- 旧边不删除、保留 `SupersededAt`，并可通过 `EffectiveEdge(employeeID, at)` 按历史时刻解析，支撑审计对“链快照来源边”的回溯（审计程序演示查询 `E-100` 在更替前时刻仍解析到旧经理 M-1）。
- 同一提交人并发多张单时各单独立冻结（补测 `TestSupplementConcurrentSubmitsIndependentSnapshots`，32 并发）；并发提交与边更替混合压力下链层级始终完整、生效边始终唯一（补测 `TestSupplementConcurrentEdgeChurnSingleEffectiveEdge`）。

## 6. 逐单审计清单（由 `cmd/audit` 实际运行生成）

审计程序在同一管理器内用**互不相交的人员链**重建 7 张单据（A/A-NEW 共用题面 canonical 的 M-1/M-2/M-3 旧线与 E-100 更替；B/C/D 各用独立链以隔离人事失效事件；E 演示一月两次换主管与休假代理）。完整带痕迹输出见 `artifacts/chain_snapshot_audit_report.txt`，以下为逐单结论（时间均为 Asia/Shanghai）。

### 6.1 汇总表

| 单据 | 提交时刻/提交人 | 提交时冻结链（L1→L2→L3，来源边） | 失效节点 | 降级后节点 / 路径 | 兜底与最终结果 |
| --- | --- | --- | --- | --- | --- |
| `R-20261124-A` | 2026-11-24 10:00 / `E-100` | `M-1`(边 `MGMT-EDGE-00000001`, E-100→M-1) → `M-2`(边 `…00000002`) → `M-3`(边 `…00000003`) | 无 | 无降级；M-1→M-2→M-3 顺序审批 | 不触发兜底；2026-11-28 12:00 `approved` |
| `R-20261127-NEW` | 2026-11-27 12:00 / `E-100`（更替后新单对照） | `M-9`(新边 `…00000022`, E-100→M-9) → `M-8`(边 `…00000004`) → `M-7`(边 `…00000005`) | 无 | 无降级；新线顺序审批 | 不触发；2026-11-28 15:00 `approved` |
| `R-20261124-B` | 2026-11-24 10:01 / `E-200` | `B-M1`(边 `…00000006`) → `B-M2`(边 `…00000007`) → `B-M3`(边 `…00000008`) | `B-M2`（L2 二级审批人）2026-11-29 09:00 离职失效 | 失效时当前轮次在 `B-M1`，位置不变；10:00 `B-M1` 通过后跳过 `B-M2`（痕迹 `B-M1 -> B-M3`），降级到 **`B-M3`** | 快照内仍有可用者，**不触发链耗尽**；11:29 11:00 `B-M3` 批准 → `approved` |
| `R-20261124-C` | 2026-11-24 10:02 / `E-300`（策略 `auto_reject`） | `C-M1`(边 `…00000009`) → `C-M2`(边 `…00000010`) → `C-M3`(边 `…00000011`) | `C-M1` 11-30 09:00；`C-M2` 09:05；`C-M3` 09:10 | 09:00 当前 C-M1 失效→跨 C-M1 落到 `C-M2`；09:05 C-M2 失效→跨 C-M2 落到 `C-M3`；09:10 C-M3 失效→跨过 C-M3 后链尾无可用者 | **自动拒绝兜底**：2026-11-30 09:10 转 `rejected`；记录策略 `auto_reject`、触发时刻与耗尽原因（3/3 节点失效及各自失效时刻），7 条痕迹完整 |
| `R-20261124-D` | 2026-11-24 10:03 / `E-400`（策略 `manual`） | `D-M1`(边 `…00000012`) → `D-M2`(边 `…00000013`) → `D-M3`(边 `…00000014`) | `D-M1` 12-01 09:00；`D-M2` 09:05；`D-M3` 09:10 | 同 C 的逐级降级：`D-M1→D-M2→D-M3`；最后 D-M3 被跳过且快照内无继任 | **人工兜底**：2026-12-01 09:10 转 `exhausted_manual(待裁决)` 并留痕；裁决员 `AUDITOR-01` 于 12-02 14:00 `Adjudicate(approve=true)` → `approved`，兜底与裁决两条记录均保留 |
| `R-20261125-EA` | 2026-11-25 10:00 / `E-500`（第一次换主管前） | `W-M1`(边 `…00000015`) → `W-M2`(边 `…00000016`) → `W-M3`(边 `…00000017`) | 无 | 无降级；期间 11-28 09:00 第一次换主管（E-500→`N-M9`，边 `…00000024`）、12-02 10:00 第二次换主管（E-500→`N-M10`，边 `…00000025`），旧单不受影响 | 2026-11-29 14/15/16 点按 W 链审批 → `approved`（一个月内两次换主管，旧单不改） |
| `R-20261203-EB` | 2026-12-03 09:00 / `E-500`（第二次换主管后新单） | `N-M10`(边 `…00000025`) → `N-M11`(边 `…00000020`) → `N-M12`(边 `…00000021`) | 无 | 无降级；`N-M10` 处于 2026-12-01~12-10 休假代理期（代理 `P-VAC`），代理**未写入**快照，仅留 `vacation_proxy_excluded` 痕迹 | 12-03 10/11/12 点按真实主管链审批 → `approved` |

### 6.2 三类原始事故的逐单解释

1. **“卡新旧主管之间 / 重新解析给新主管”对应单 A 与 A-NEW 的边界对照。** A 在 11-24 冻结旧链 `M-1/M-2/M-3`；11-27 组织变更后 `E-100` 的生效边变为 `M-9`（旧边 `…00000001` 置 `superseded` 并保留被替代时刻）。A 的三次审批仍只认快照当前节点，最终按旧链批准；同一天之后提交的 A-NEW 才冻结新链 `M-9/M-8/M-7`。审计程序还验证：对更替前时刻 `2026-11-26 12:00` 调 `EffectiveEdge("E-100", …)` 仍解析到旧经理 M-1，说明旧边保留可供历史链查询；尝试再激活一条 `E-100→M-DUP` 立即得到 `ErrEffectiveEdgeExists`。
2. **“二级审批人离职后跳过其余节点直接转链耗尽”对应单 B 的正确路径，以及 C/D 的真实耗尽边界。** B 的 L2 `B-M2` 失效时，快照后面还有可用的 L3 `B-M3`，系统在 `B-M1` 审批推进时跨过 `B-M2` 并留下 `degrade_skip` 痕迹（`B-M1 -> B-M3`，含失效时刻 09:00 与推进时刻 10:00），随后 B-M3 正常批准——**不会**因为二级离职就把整链判死。只有像 C/D 那样三级节点全部失效、扫描到链尾仍无可用者时，才按单据自带策略兜底：C 自动拒绝并记链耗尽原因，D 转待裁决并由人工闭环。
3. **“两条同时生效管理边”由激活不变量直接禁止。** 见 §2.1 与补跑 `TestSupplementConcurrentEdgeChurnSingleEffectiveEdge`：20 轮“登记新边→停用旧边→激活新边”与 16 个并发提交混合后，`E-900` 仍只有唯一生效边 `CM-N19`，再注册并激活候选边被 `ErrEffectiveEdgeExists` 拒绝；并发压力测试在 `-race` 下无数据竞争。

## 7. 并发失效与恢复补跑

新增补跑用例（`tests/supplement_concurrency_test.go`，与给定 15 用例同包、复用 `newOrgChain/mustSubmit`，未改动原测试文件）：

- `TestSupplementConcurrentSubmitsIndependentSnapshots`：32 个并发提交，逐张校验三级链顺序、层级、来源边与当前节点。
- `TestSupplementConcurrentInvalidateAndApprove`：12 张单 + 3 个失效 goroutine（每人重复 8 次）+ 12 个审批驱动 goroutine 混合压力；结束后串行补跑到终态，校验链顺序永不改写、快照/恢复后状态与痕迹计数一致。
- `TestSupplementRestoreContinuesAfterInvalidation`：M-1 已批、M-2 失效降级到 M-3 后 `Snapshot/Restore` 到新实例，恢复后当前节点仍是 M-3（不回退），批准 M-3 完成，且失效 M-2 节点与跳过痕迹保留。
- `TestSupplementConcurrentEdgeChurnSingleEffectiveEdge`：边 churn 与并发提交混合，校验唯一生效边与链层级完整。
- `TestSupplementInvalidBeforeSubmitFallback`：提交前三节点全失效，AutoReject/Manual 两种提交即兜底并记录时刻与原因。
- `TestSupplementVacationProxyNotInSnapshot`：休假代理 `P-VAC` 不出现在任何链节点且留排除痕迹。
- `TestSupplementWithdrawBlocksDegrade` / `TestSupplementWithdrawOnlySubmitter`：撤回后失效影响数为 0、当前位置保留、审批返回 `ErrInvalidTransition`；非提交人撤回返回 `ErrInvalidArgument`。

实际补跑结果（本环境 Go 1.23.4）：

- `go test ./... -count=1`：`tests` 包 23 个用例全部 `PASS`（给定 15 + 补跑 8），根包与 `cmd/audit` 无测试文件但编译通过。
- `go test ./... -count=1 -race`：`ok gsb/batch55-go-app-org-07/tests`，无 DATA RACE。
- `go test ./tests -count=5`：稳定通过；`go test ./tests -run TestSupplementConcurrent -race -count=3`：通过。
- `go vet ./...`：无告警；`gofmt -l` 对三个 Go 文件无输出。
- `go run ./cmd/audit`：7 张单全部断言通过，输出“审计重建完成：全部断言通过”，并完成 Snapshot/Restore 一致性自检。

## 8. 运行方式

```bash
# 标准验收（README 指定命令）
go test ./... -count=1

# 本沙箱默认 GOCACHE 目录只读时，先指定可写缓存：
export GOCACHE=/tmp/gocache-uid64673 GOPATH=/tmp/gopath-uid64673
go test ./... -count=1 -v
go test ./... -count=1 -race

# 逐单审计重建（打印提交时链/失效/降级/兜底，并写 artifacts/chain_snapshot_audit_report.txt）
go run ./cmd/audit

# 一键全量复跑（格式检查 + vet + 全部测试 + race + 审计报告）
bash scripts/verify.sh
```

## 9. 题面 12 条行为与实现对照

1. 登记即待生效、候选不参与解析；每员工唯一生效边 → `RegisterEdge`/`ActivateEdge`/`effectiveByEmployee`，测试 1–3。
2. 重复激活 `ErrEffectiveEdgeExists`；先停用再激活；旧边保留被替代时刻 → `ActivateEdge`/`RetireEdge`/历史区间查询，测试 3–4。
3. 提交按生效边冻结三级链，节点顺序与来源边写入单据后不改写 → `Submit`+`freezeChainLocked`+`ChainNode.SourceEdgeID`，测试 5。
4. 汇报变更只影响新单，旧单按旧快照走完 → 快照私有且无重解析路径，测试 8、10。
5. 审批只认当前节点，非当前 `ErrNotCurrentApprover`，不跳级不代签，顺序推进 → `Approve`，测试 7。
6. 失效只在原快照内向后找可用者，不跨快照不补新人；其他单/节点位置不变 → `InvalidateApprover`+`crossInvalidLocked`，测试 9、10。
7. 当前节点失效降级到下一位，跳过节点留痕 → `settleCurrentLocked`+`degrade_skip` 痕迹，测试 9。
8. 全失效按策略：自动拒绝转 `ApprovalRejected` 记链耗尽；人工转 `ApprovalExhausted` 留痕；记录策略/时刻/原因 → `triggerFallbackLocked`，测试 11–12。
9. 撤回仅提交人、批准/拒绝之前；撤回后不能审批/降级；快照保留 → `Withdraw`+终态跳过，测试 13 + 补跑 2 个撤回用例。
10. 休假代理不入快照；一月两次换主管旧单不改；提交前全失效按兜底留痕 → `RegisterVacation/VacationProxy`、冻结继承失效态，补跑 3 个用例 + 审计单 E。
11. 快照覆盖边/节点/当前下标/决策/兜底/痕迹；恢复后按冻结链继续，当前不回退、终态不翻转 → `Snapshot/Restore`（JSON），测试 15 + 恢复补跑。
12. 并发多单各自冻结；并发失效与审批串行可见完整链；并发提交/失效无断链与重复生效边 → 单写锁 + 每单独立切片 + race 补跑。

## 10. 交付文件清单

- `org_management_chain_snapshot.go`：完整实现（保留题面全部导出类型、错误变量与方法签名，新增 `TraceEntry/TraceKind/VacationPeriod`、`Adjudicate/ListRequests/RegisterVacation/VacationProxy` 等只读/审计扩展）。
- `tests/supplement_concurrency_test.go`：并发提交、并发失效+审批、恢复续跑、边 churn、提交前失效、休假代理、撤回阻断等 8 个补跑用例。
- `cmd/audit/main.go`：逐单审计场景重建与断言，输出本说明 §6 的报告。
- `scripts/verify.sh`：一键复跑脚本。
- `artifacts/chain_snapshot_audit_report.txt`：审计程序完整输出。
- `artifacts/test_run_verbose.txt`、`artifacts/test_run_race.txt`：全量测试与 race 日志。
- `docs/chain_snapshot_audit.md`：本说明。
