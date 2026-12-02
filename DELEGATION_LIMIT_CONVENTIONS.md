# 代批限额与节点解析约定

本页对应 `org_spend_delegation_limit.go`，用于把限额矩阵、代批台账和审批节点解析三本账分开。

## 1. 限额矩阵

- `PublishMatrix(version, limits)` 的版本必须严格递增；相同或更小版本返回 `ErrMatrixVersion`。
- `Matrix()` 返回当前最新版本及其限额副本；发布新矩阵是整体替换当前限额表，不合并旧版本。
- 限额主体是节点配置中的 `PrincipalID`（被代理人），不是实际办理人 `ActorID`。
- `RemainingLimit(principalID, costCenter)` 按“被代理人 + 成本中心”抵扣已通过节点累计的支出：
  `剩余限额 = 当前矩阵中该被代理人限额 - 该成本中心下已批准支出`。
- 代理人即使在矩阵中有更高限额，也不会用于其代批节点；代批节点的 `Limit` 和 `LimitExceededError.Available` 始终取被代理人的剩余限额。
- `LeaveOrganization(principalID, at)` 会在调离时刻冻结该被代理人各已知成本中心的剩余限额；之后发布的新矩阵不改变冻结值。

## 2. 代批登记

- 代批记录固定包含 `PrincipalID`（被代理人）、`DelegateID`（代理人）、`CostCenter` 和起止时刻。
- 生效窗口采用半开区间 `[StartsAt, EndsAt)`：开始时刻生效，结束时刻即到期。节点进入时刻恰好等于 `EndsAt` 时，按无代批关系解析回被代理人。
- 同一被代理人、同一成本中心的有效窗口不得时间重叠；端点相接不算重叠，冲突返回 `ErrDelegationOverlap`。已撤销代批按撤销时刻截断，不再阻塞新登记。
- 若拟登记的 `PrincipalID` 正作为代理人持有同一成本中心的有效代批，或新窗口与其代理窗口重叠，则返回 `ErrSubDelegation`，禁止转授。
- `ExpireDelegations(now)` 将 `EndsAt <= now` 的未终结代批置为已到期；`RevokeDelegation` 将代批置为已撤销，并以撤销时刻作为实际权限截止点。

## 3. 节点解析与审批流转

- `SubmitRequest` 先检查重复请求号、金额、审批链和申请人身份：申请人出现在原始节点名单中，或任一节点解析后的办理人等于申请人，均返回 `ErrSelfApproval`。
- 提交时会解析全部节点并逐节点校验金额。任一节点超过被代理人剩余限额时返回 `*LimitExceededError`，其中 `PrincipalID` 为被代理人、`ActorID` 为实际办理人、`Required` 为申请金额、`Available` 为可批上限；失败请求不落库。
- 每个节点的配置主体 `PrincipalID` 保持不变；解析只决定 `ActorID`、`DelegationID` 和当时的 `LimitAtEntry`。
- 提交时写入一次 `resolve` 流水；`AdvanceRequest` 进入当前节点时按裁决时刻重新解析，并再写一条 `resolve` 流水和一条 `approve`/`reject` 裁决流水。
- `ResolvePending` 重新解析 `pending` 或 `invalidated` 节点；`ChangeCostCenter` 只重新解析未进入节点，并把这些节点的成本中心切换到新成本中心。
- 每条流水均包含请求号、节点序号、配置被代理人、实际办理人、代批号、金额、限额和时间。

## 4. 回滚与状态边界

- 节点状态只有 `pending`、`passed`、`rejected`、`skipped`、`invalidated`；请求状态为 `draft`、`approving`、`approved`、`rejected`、`withdrawn`。
- 已通过或已拒绝节点是终态：保留原办理人、代批号、成本中心台账归属、限额、结论和时间；矩阵换版、代批到期/撤销、成本中心变更都不会回滚或重批这些节点。
- 代批到期、撤销或被代理人调离时，只把引用该代批且仍为 `pending` 的未进入节点改为 `invalidated`，并写 `invalidated` 流水；已经进入并裁决的节点不受影响。
- 失效节点可由 `ResolvePending` 或下一次 `AdvanceRequest` 按当前生效关系重解析：代批仍有效则恢复代理人，否则回到配置的被代理人；重解析后节点恢复 `pending` 并继续审批。
- 成本中心变更不修改已通过节点原成本中心下的结论和已批准台账；只有未进入节点使用新成本中心重新解析。
- 同一请求同一节点由节点级互斥锁和节点终态检查保证只有一个裁决生效；并发重复裁决得到 `ErrNodeAlreadyDecided`。不同节点即使命中同一条代批，也各自保存解析结果、状态和流水，不共享节点裁决状态。

## 5. 验证

```bash
GOCACHE=/tmp/org-gocache GOPATH=/tmp/org-gopath go test -count=1 ./...
GOCACHE=/tmp/org-gocache GOPATH=/tmp/org-gopath go test -race -count=1 ./...
GOCACHE=/tmp/org-gocache GOPATH=/tmp/org-gopath go vet ./...
```

当前环境默认 Go 缓存目录只读，因此使用 `/tmp/org-gocache`；在普通可写环境中可直接执行 `go test ./...`。详细结果见 `artifacts/test-record.md` 与 `artifacts/` 下日志。
