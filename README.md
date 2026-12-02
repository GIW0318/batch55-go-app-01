# batch55-go-app-org-02

## 题面

季度费用对账会上，财务把代批台账和审批流水并排投影：同一笔支出在代理人名下多批了一层，批准人写的是代理人的名字，可他的个人限额比被代理人还高；另一笔在代批到期后进入下一节点，办理人仍是旧代理人；还有一笔支出已经过了两个节点，矩阵换版后系统把已通过的节点退回重批。财务要求把限额矩阵、代批登记和逐节点解析三本账分开。请在模块 gsb/batch55-go-app-org-02 的文件 org_spend_delegation_limit.go 中实现类型 OrgSpendDelegationLimit，包名 task。

对外接口：NewOrgSpendDelegationLimit() *OrgSpendDelegationLimit；PublishMatrix(version int, limits map[string]int64) error；Matrix() LimitMatrix；RemainingLimit(principalID, costCenter string) int64；RegisterDelegation(id, principalID, delegateID, costCenter string, startsAt, endsAt, at time.Time) (Delegation, error)；Delegation(id string) (Delegation, bool)；RevokeDelegation(id string, at time.Time) (Delegation, error)；ExpireDelegations(now time.Time) (DelegationSweep, error)；LeaveOrganization(principalID string, at time.Time) (DelegationSweep, error)；SubmitRequest(id, applicantID, costCenter string, amount int64, approvers []string, at time.Time) (SpendRequest, error)；AdvanceRequest(requestID, decision string, at time.Time) (SpendRequest, error)；ResolvePending(requestID string, at time.Time) (SpendRequest, error)；ChangeCostCenter(requestID, costCenter string, at time.Time) (SpendRequest, error)；Request(requestID string) (SpendRequest, bool) 与 Trace(requestID string) []ApprovalTrace。

请求状态为草稿、审批中、已批准、已拒绝或已撤回；代批状态为已登记、生效、已到期或已撤销；节点状态为待进入、已通过、已拒绝、已跳过或已失效待重解析。需要做到：

1. 限额矩阵按版本发布，版本号必须递增，否则返回 ErrMatrixVersion；每名审批人有独立限额，剩余限额等于限额减已批准支出。
2. 代批登记记录被代理人、代理人、成本中心和起止时刻；同一被代理人在同一成本中心的生效窗口不得重叠，重叠返回 ErrDelegationOverlap。
3. 代批限额只继承被代理人的剩余限额，不得使用代理人自己的限额；可批上限始终按被代理人计算。
4. 代批不得转授：正在代理他人审批的人不能再把同一权力登记给第三人，违者返回 ErrSubDelegation。
5. 请求提交时校验申请人不得出现在任何节点，也不得与解析后的办理人相同，违者返回 ErrSelfApproval；重复请求号拒绝。
6. 提交时对每条节点按当时生效的矩阵与代批关系解析办理人并校验金额，超过被代理人剩余限额返回 LimitExceededError，其中带可批上限。
7. 进入节点时按进入时刻重新解析办理人；已通过节点保留原办理人、原限额和原结论，不回滚也不重批。
8. 代批到期或撤销后，只把尚未进入的节点标为已失效待重解析；已进入或已通过的节点不受影响。
9. 成本中心变更只作用于未进入节点，重新解析后继续审批；已通过节点保持原成本中心下的结论。
10. 代批到期正落在节点边界时，以节点进入时刻的生效关系为准；边界前后不得出现两个办理人。
11. 被代理人调离时调用 LeaveOrganization，其剩余限额按调离时刻冻结并撤销其代批，未进入节点改按调离后的关系重解析。
12. 同一请求同一节点并发裁决只留一个终态，重复裁决返回 ErrNodeAlreadyDecided；两个节点命中同一代批时各自独立解析与裁决，不共享状态；每次解析与裁决都写入审批流转记录，包含节点序号、办理人、代批号、金额与限额。

验收看：代理人提交超过被代理人剩余限额的支出被拒绝并返回可批上限；代批到期后请求进入下一节点解析回原审批人；申请人被配置为审批节点时提交被拒；矩阵换版后已通过节点不回滚。交付物包含实现与跑测结果，另加一页写明代批限额、节点解析与回滚边界的约定。

## 运行

```bash
go test ./...
```

模块路径为 `gsb/batch55-go-app-org-02`，包名为 `task`，实现文件为 `org_spend_delegation_limit.go`，测试位于 `tests/` 目录。
