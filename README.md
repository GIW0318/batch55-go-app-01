# batch55-go-app-support-09

模块路径：`gsb/batch55-go-app-support-09`
包名：`task`
核心文件：`support_priority_matrix.go`
核心类型：`SupportPriorityMatrix`

## 题面

客服中心在季度复盘时发现两张互相矛盾的工单：一张企业客户上周从战略级降为普通级，系统当晚就把仍在处理中的工单从紧急降到中；另一张工单原本只牵涉一个门店，后来同一批客户陆续报障，影响面扩大到整个租户，工单却还挂着最初的优先级，直到第二天人工发现才补升。值班主管要求把优先级评估从按客户等级直接查表改成按影响范围、紧急度与客户等级三项矩阵求值，并且把影响范围记成客户集合而不是一个下拉枚举。请在模块 `gsb/batch55-go-app-support-09` 的文件 `support_priority_matrix.go` 中实现类型 `SupportPriorityMatrix`，包名 `task`。矩阵按“客户等级|紧急度|影响级别”查值，影响级别由当前客户集合去重后的数量与已知客户总数比较得出。

关键方法签名：
NewSupportPriorityMatrix(cfg PriorityConfig) *SupportPriorityMatrix
RegisterCustomer(customerID, tier string) (Customer, error)
UpdateCustomerTier(customerID, tier string) (Customer, error)
OpenTicket(ticketID, urgency string) (Ticket, error)
Assess(ticketID string, customers []string) (PriorityAssessment, error)
Raise(ticketID string, customers []string) (PriorityAssessment, error)
Shrink(ticketID string, customers []string) (PriorityAssessment, error)
AdvanceEvaluation(ticketID string) (PriorityAssessment, error)
Effective(ticketID string) (PriorityAssessment, bool)
Scope(ticketID string) []string
Assign(ticketID, agent string) (Ticket, error)
CloseTicket(ticketID string) (Ticket, error)
History(ticketID string) []PriorityAssessment
UpdateMatrix(matrix map[string]string) (int, error)

需要落实的行为：
1. 登记客户校验标识与等级，等级只接受普通、优先、战略三档；重复登记返回 ErrCustomerExists，未知客户更新返回 ErrCustomerNotFound。
2. 开单校验工单标识与紧急度，紧急度只接受正常、较高、紧急三档；重复开单返回 ErrTicketExists，新单状态为开放且当前优先级为空。
3. 首次评估要求客户集合非空、去重后每个客户均已登记，超过单票客户上限返回 ErrInvalidImpact 并转人工复核；影响级别按去重数量判定为单客户、多客户或全租户。
4. 评估按矩阵取值并记录矩阵版本、影响级别、影响数量、最高客户等级与客户集合快照；缺少矩阵条目返回 ErrMatrixEntryMissing，评估不生效。
5. 同一工单任意时刻只保留一个当前评估，新评估把上一份当前评估置为已被替代；历史按生成顺序保留，超过上限淘汰最旧。
6. 影响范围扩大必须即时重算并只升不降；扩大后客户集合取并集，重复客户不重复计数，客户总数上限是硬边界。
7. 影响范围缩小先登记待生效的移除集合，当前评估与对外优先级保持不变；只有推进评估点时才应用移除并允许降级。
8. 已分派工单在客户等级下降后不得自动降级；等级变更本身不触发重算，推进评估点时若结果更低则保留原级。
9. 矩阵更新产生新版本号，只影响更新后的评估；已生成的评估冻结当时的矩阵版本，查询历史时仍能看到旧版本。
10. 已关闭工单不再重算，评估、扩大、缩小都返回 ErrTicketClosed；关闭前生效的评估保留为只读历史。
11. 矩阵条目、客户等级、紧急度与影响级别的组合必须齐全，未知组合不得猜测默认值；单票历史条数与客户数都有上限，达到上限保留当前级而不是覆盖。
12. 快照保存客户、工单、评估历史、待生效移除集合、矩阵与版本；恢复后待生效移除仍在，载荷损坏返回 ErrBadSnapshot 且现有内容不变。

硬约束：同一工单的评估、扩大、缩小、推进、关闭与分派在同一临界区串行，并发评估只能留下一个当前评估；影响扩大即时生效，影响缩小必须等到下一个评估点；已关闭工单不重算。评估记录按时间保留，每次写清矩阵版本、影响集合、当前级与被替代评估；台账里必须同时出现旧版本与替代关系，审计才能解释每一次升降。

## 运行方式

```bash
cd "/mnt/d/CC-领域专项/工作区/batch55-go-app/batch55-go-app-support-09"
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_support_priority_matrix_test.go`，包名 `task`，通过 `impl "gsb/batch55-go-app-support-09"` 引用实现。
