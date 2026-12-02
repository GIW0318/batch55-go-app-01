# batch55-go-app-finance-08

## 题面

月末对账，财务把两张报销单并排放在桌上：同一张出租车发票在两张单子里各报了一次；另一张单子里有一行住宿费 1200 元，超过类别限额 1000 元，整张单却被直接打回，连合规的市内交通也一起卡住；另一张已撤回的单子，发票额度迟迟不回来，下一张再提交被判重复。问题落在模块 `gsb/batch55-go-app-finance-08` 的文件 `finance_expense_claim.go`，包名 `task`，核心类型 `FinanceExpenseClaim`。

它按费用行做政策判定与发票占用：同一发票号在任一未驳回单里只能占用一次，驳回或撤回即释放；财务复核后按行分叉，合规行直接给可批准结论，超限行单开例外审批，不阻断整单的合规行；整单批准要求每行都有结论，支付后只读。关键方法签名：
NewFinanceExpenseClaim(cfg ClaimConfig) *FinanceExpenseClaim
Config() ClaimConfig
SetNow(now time.Time)
CreateClaim(claimID, employeeID, period string) (ExpenseClaim, error)
AddLine(claimID, lineID, category string, amountCents int64, invoiceNo, invoiceKind string) (ExpenseLine, error)
Submit(claimID string) (ExpenseClaim, error)
DepartmentApprove(claimID, approver string) (ExpenseClaim, error)
FinanceReview(claimID, reviewer string) (ReviewResult, error)
ExceptionApprove(claimID, lineID, approver string, approved bool) (ExpenseLine, error)
ApproveClaim(claimID, approver string) (ExpenseClaim, error)
Withdraw(claimID string) (ExpenseClaim, error)
Reject(claimID, reason string) (ExpenseClaim, error)
MarkPaid(claimID string) (ExpenseClaim, error)
Claim(claimID string) (ExpenseClaim, bool)
Lines(claimID string) []ExpenseLine
InvoiceOccupancy(invoiceNo string) (InvoiceOccupancy, bool)
ExportDetail(claimID string) (ClaimDetail, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要实现的行为：
1. CreateClaim 校验单号、员工与期间非空，新单处于草稿且合计为零；重复单号返回 ErrDuplicateClaim，不覆盖原单；跨月提交只在单头记录原归属期间。
2. AddLine 只接受草稿单，金额必须大于零，类别与行号必填，行号重复返回 ErrDuplicateLine；每加一行，单头合计都等于已有行金额之和。
3. Submit 要求至少一行并重算行判定；任一发票号已在本单或别的未驳回单占用，该行标为重复，整次提交返回 ErrDuplicateInvoice，单子留在草稿且不占任何发票。
4. 提交成功后为每张发票登记占用；单行金额超过类别限额记超限，否则记合规，合计等于行合计，单子进入已提交。
5. DepartmentApprove 只接受已提交单，记录审批人；重复审批或状态不符返回 ErrClaimState，不得跳过部门审批直接进入复核。
6. FinanceReview 只接受部门已批单：合规行记自动通过，超限行记例外待审，单子进入财务已复核但不自动批准，并返回待例外行数。
7. ExceptionApprove 只作用于例外待审的超限行；通过记为例外通过，不通过记为例外驳回，其他行结论不变；对合规行或未知行调用分别返回 ErrLineState 与 ErrLineNotFound。
8. ApproveClaim 要求每行结论都是自动通过或例外通过；存在待审、驳回或未判定行时返回 ErrUnresolvedLines，合规行齐全也不等于整单自动通过。
9. Withdraw 与 Reject 都释放该单占用的全部发票，单子分别进入已撤回与已驳回；已进入例外审批的行随单撤回，例外结论不跨单复用；释放后的发票可被新单重新占用，已支付单不得撤回或驳回。
10. MarkPaid 只接受已批准单，支付后单子只读：加行、提交、撤回、驳回、再次支付都返回 ErrClaimPaid，对应发票占用转成已核销。
11. 发票号是全局占用键，纸质与电子发票同号视为同一张，查询口只返回仍有效的占用。
12. Snapshot 保存单头、明细、行结论与发票占用，Restore 后状态、合计与可重新提交资格一致；载荷损坏返回 ErrBadSnapshot 且现有内容不变。硬约束：同一发票号至多被一张未驳回单占用，检查与登记在同一临界区完成，并发提交同一发票只能一个成功；超限行未拿到例外结论前整单不得批准，合规行不自动代表整单通过；审批顺序固定为提交、部门、财务、按行结论、整单批准、支付；已支付只读；单头合计等于行合计；快照恢复要么全成要么全不成。
交付按行结论的报销明细、发票占用与释放流水，并说明超限行为什么不阻断合规行；明细合计与发票流水对不上，或已支付单还能改，就说明分叉或只读边界没守住。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-finance-08`，包名 `task`，源码文件 `finance_expense_claim.go`，测试位于 `tests/test_finance_expense_claim_test.go`。只使用标准库。
