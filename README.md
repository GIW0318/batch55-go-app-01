# batch55-go-app-project-09 / project_checklist_rollup

模块路径：`gsb/batch55-go-app-project-09`
包名：`task`
实现文件：`project_checklist_rollup.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-project-09` 导入实现）

## 题面

季度验收归档会上，审计同事把一张清单截图投在屏幕上：父项显示已完成，展开后却有一个子项挂着三个月前的证据，节点内容上周刚改过；另一个清单重开根节点后，历史证据整段消失，谁也说不清当时交过什么。问题落在模块 `gsb/batch55-go-app-project-09` 的文件 `project_checklist_rollup.go`，包名 `task`，核心类型 `ProjectChecklistRollup`。关键方法签名如下：
NewProjectChecklistRollup(cfg ChecklistConfig) *ProjectChecklistRollup
Config() ChecklistConfig
CreateChecklist(id, title string) error
AddNode(checklistID, nodeID, parentID string) error
ReviseNode(checklistID, nodeID, content string) (int, error)
AttachEvidence(nodeID, evidenceID, content string) error
RevokeEvidence(nodeID, evidenceID string) error
Reopen(nodeID string) error
MoveNode(nodeID, newParentID string) error
Completion(checklistID string) (Completion, error)
Node(nodeID string) (NodeView, bool)
EvidenceHistory(nodeID string) []EvidenceRecord
Snapshot() ([]byte, error)
Restore(data []byte) error

需要做到的行为：
1. CreateChecklist 建立空清单，标识重复时拒绝；新清单状态为未完成、节点数为零。
2. AddNode 只允许挂到已存在的父节点下，根节点的父标识为空；树深超过五层返回 ErrDepthExceeded，单清单节点超过两百个返回 ErrNodeLimit，节点标识重复返回 ErrNodeExists，新节点版本为一。
3. ReviseNode 递增节点版本并更新内容；该节点此前绑定的有效证据立即转为陈旧，节点状态转为已失效，不再计入完成度，历史记录仍然保留。
4. AttachEvidence 把证据绑定到节点的当前版本，每个节点最多一条有效证据；同一证据在同一节点重复挂接幂等，不新增历史。
5. 同一证据不能同时绑定两个节点，第二次绑定返回 ErrEvidenceConflict，两个节点的状态都不改变。
6. 证据挂在非叶子节点时只作为该节点的说明材料，不直接计入清单完成度，完成度仍只由叶子节点的有效证据推导。
7. Completion 只统计叶子节点的有效证据，父节点的满足状态由子树推导；叶子总数、满足数、完成标志与百分比互相一致，空清单不算完成；父节点的满足不改变叶子总数，只影响路径上的推导结果。
8. RevokeEvidence 撤销当前有效证据，节点回到待完成，历史保留为已撤销；撤销不存在的证据被拒。
9. Reopen 从指定节点沿子树撤销推导完成，后代节点回到待完成，历史证据不删除、只转陈旧。
10. MoveNode 把节点移到同一清单的另一父节点下，移动后新子树与原子树分别重算完成度，证据随节点版本保留，成环移动拒绝。
11. Snapshot 与 Restore 保存并恢复节点树、节点版本、证据历史与完成度；载荷损坏返回 ErrBadSnapshot，且现有内容不变。
12. 完成度百分比按叶子满足数向下取整，父节点不单独计数；节点改版、重开与证据挂接对同一清单串行生效，读完成度只能看到一棵完整的树。

硬约束：节点树深度不超过五层、单清单节点不超过两百个，每个节点最多一条有效证据，证据必须绑定节点版本，完成度只统计叶子节点的有效证据、父节点由子树推导，重开只撤销推导结果、不删除证据历史；同一节点同一版本只保留一条有效证据，旧版本证据只能作为历史材料查阅；节点新增、改版、重开与证据挂接在同一清单内串行，快照恢复要么全成要么全不成。复核时按清单、节点、证据三层各打一行：清单看叶子总数与满足数，节点看版本与状态，证据看绑定版本与是否陈旧。清单里每个未满足的叶子都要能指回缺失的证据，不允许用父节点状态代替；三层对不上，就说明还有按节点总数或旧证据算完成度的路径。

## 运行方式

```bash
go test ./...
```
