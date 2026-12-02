# batch55-go-app-org-07

模块路径：`gsb/batch55-go-app-org-07`
包名：`task`
文件：`org_management_chain_snapshot.go`

## 题面

主管更替后，一批上周提交的单据卡在新旧主管之间：系统把已提交单重新解析给新主管；另一张单二级审批人离职后，系统跳过其余节点直接转链耗尽；同一员工还被登记出两条同时生效的管理边。审计要求逐单解释链快照来源与降级原因，说明每张单据提交时冻结的链快照、失效时为何只能沿快照降级，以及新旧单的边界。模块 gsb/batch55-go-app-org-07，文件 org_management_chain_snapshot.go，类型 OrgManagementChainSnapshot，实现管理边、链快照与失效降级。接口：NewOrgManagementChainSnapshot() *OrgManagementChainSnapshot；RegisterEdge(string, string, int64) (ManagementEdge, error)；ActivateEdge(string, int64) (ManagementEdge, error)；Submit(string, string, int, FallbackPolicy, int64) (ApprovalView, error)；Approve(string, string, int64) (ApprovalView, error)；InvalidateApprover(string, int64) (int, error)。行为：
1. 登记管理边后为待生效，生效前只作为候选，不参与任何审批链解析；同一员工同一时刻只能有一条生效边。
2. 已有生效边时再次激活返回 ErrEffectiveEdgeExists；必须先停用旧边，停用只影响之后的链解析，不改已提交单；旧边不删除，保留被替代时刻供历史链查询。
3. 提交时按提交时刻的生效边向上冻结三级链快照，快照写入链节点顺序与来源边，写入单据后不再改写。
4. 汇报关系变更只影响新单，已提交单仍按旧快照逐级走完，不重新解析组织图，也不重算已走节点。
5. 审批只认当前节点，非当前节点的人调用返回 ErrNotCurrentApprover，不跳级也不代签；当前节点未处理前下一节点不能审批。
6. 节点失效只在原快照内向后找下一位可用者，不跨出快照，不补入新组织图的人；其他单或其他节点的位置不变。
7. 当前节点失效时降级到快照下一位，跳过的失效节点要留下降级痕迹；快照内全部节点失效时按单据上的兜底策略处理。
8. 自动拒绝兜底把单据转已拒绝并记链耗尽；人工兜底转待裁决并留痕，两种结果都要记录兜底策略、触发时刻与链耗尽原因。
9. 撤回只能由提交人发起，撤回后不能再审批，也不能再降级；撤回只发生在批准或拒绝之前，撤回后链快照保留供查询，节点不再推进。
10. 新主管处于休假代理期不写入快照；同一员工一个月内两次换主管，旧单不改；提交前链上全部节点已失效时按兜底处理并留痕。
11. 快照覆盖管理边、链节点、当前节点、审批决策与兜底策略，恢复后按冻结链继续审批，当前节点不得回退，已批准或已拒绝的决策不得翻转。
12. 同一提交人并发提交多张单时，各单各自冻结自己的链快照；并发失效与审批只能看到完整旧链或完整新链，不得出现同一单一半旧节点一半新节点。
硬约束：提交后快照不得改写，降级只能发生在快照范围内，同一员工同一时刻只有一条生效边；链快照是审批归属的唯一依据；失效降级与审批推进必须按快照顺序串行，不能跳过失效节点直接找新人；并发提交与失效不得产生断链或重复生效边；恢复后当前节点与决策不回退。
go test ./... 15 个用例须全绿，测试不改跳；并发失效与恢复补跑，附源码与链快照说明，说明要逐单列出提交时链、失效节点、降级后节点与兜底结果。

## 运行

```bash
go test ./... -count=1
```

## 实现交付与审计说明

- 完整实现：`org_management_chain_snapshot.go`（管理边三态、提交时三级链冻结、快照内串行降级、兜底、撤回、快照恢复、并发安全）。
- 链快照逐单说明（提交时链 / 失效节点 / 降级后节点 / 兜底结果）：`docs/chain_snapshot_audit.md`。
- 逐单审计重建程序：`cmd/audit/main.go`，报告输出 `artifacts/chain_snapshot_audit_report.txt`。
- 并发失效与恢复补跑用例：`tests/supplement_concurrency_test.go`（8 个新增用例，给定 15 用例未改动）。
- 一键复跑（格式检查 + `go vet` + 全部测试 + `-race` + 审计重建）：`bash scripts/verify.sh`。
- 最近验证：`go test ./... -count=1` 共 23 个用例全绿（给定 15 + 补跑 8）；`go test ./... -count=1 -race` 无竞争；日志见 `artifacts/test_run_verbose.txt`、`artifacts/test_run_race.txt`。

> 若本机默认 Go 构建缓存目录只读，先 `export GOCACHE=/tmp/gocache-uid64673 GOPATH=/tmp/gopath-uid64673` 再运行测试。
