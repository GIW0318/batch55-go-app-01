# 收款核销与预收余额

## 题面

月末对账时，出纳把一张收款单和两张发票并排放在桌上：收款一千元，分别核销了六百和三百，系统里两张发票仍显示未收；隔天银行通知这笔钱退票，操作员点了退票，发票余额没有恢复，预收的一百元还挂在客户名下；另一位客户的预收却被用来冲了第三家客户的发票。会计主管要求把收款、核销分录和预收余额三本账同时摆出来，任何一笔冲回都要能追到原分录。

请在模块 `gsb/batch55-go-app-finance-04` 的 `finance_cash_application.go` 中实现 `FinanceCashApplication`，包名 task。入口包括：

RegisterReceipt(id, customerID, currency string, amount int64) (Receipt, error)
RegisterInvoice(id, customerID, currency string, amount int64) (Invoice, error)
SuggestMatch(receiptID string, invoiceIDs []string) ([]MatchSuggestion, error)
Apply(receiptID, invoiceID string, amount int64, period string) (Allocation, error)
ApplyCredit(customerID, currency, invoiceID string, amount int64, period string) (Allocation, error)
ReverseAllocation(allocationID, reason string) (Allocation, error)
BounceReceipt(receiptID string) (Receipt, error)
ClosePeriod(period string) error
Receipt(id string) (Receipt, bool)
Invoice(id string) (Invoice, bool)
Credit(customerID, currency string) CreditBalance
Allocations(receiptID string) []Allocation
ExportAllocations(customerID string) []Allocation

收款状态为已到账、部分核销、已核销、已退票；发票状态为未收、部分收、已收；核销分录为已登记或已冲回。

行为要求：
1. 登记收款与发票时金额必须大于零、编号唯一；金额非正返回 ErrInvalidAmount。收款初始为已到账，未核销余额等于金额，发票初始为未收、版本为一。重复编号返回 ErrDuplicateReceipt 或 ErrDuplicateInvoice。
2. Apply 只允许同一客户、同一币种之间核销；跨客户返回 ErrCustomerMismatch，跨币种返回 ErrCurrencyMismatch。跨币种收款的折算时点在登记时确定，核销阶段不再临时折算。
3. 同一收款的核销合计不得超过收款金额；超出剩余返回 ErrReceiptExhausted，且不产生分录。同一收款拆到多张发票时，各分录金额之和必须精确等于本次核销总额，不产生尾差科目。
4. 核销金额不得超过发票未收余额；超出返回 ErrInvoiceOverpaid。已收发票再次核销返回 ErrInvoicePaid。
5. 每次成功核销生成一条已登记分录，记录收款、发票、金额、期间和发票版本；发票版本加一，收款与发票状态随之重算。
6. 收款未核销的余额进入该客户的预收；预收按客户与币种隔离，不可跨客户使用，跨用返回 ErrCustomerMismatch。Credit 的 Available 为未核销余额，Used 为有效核销合计，Refunded 为退票转入的已退金额。
7. ApplyCredit 从该客户最早登记的可用收款余额中扣减，生成与 Apply 相同的分录；没有可用余额返回 ErrCreditExhausted。
8. ReverseAllocation 按原分录金额冲回：原分录置为已冲回，追加一条金额为负、指向原分录的冲回记录，发票未收余额与收款余额同步恢复；返回的冲回记录金额为负。
9. BounceReceipt 对该收款的所有有效分录逐条冲回，再把未核销余额转入已退并写入收款的 Refunded；收款状态为已退票，发票余额恢复，已退金额记入 Credit 的 Refunded。
10. 同一分录不得重复冲回，同一收款不得重复退票，重复操作分别返回 ErrAllocationAlreadyReversed 与 ErrReceiptAlreadyBounced。
11. SuggestMatch 只返回同一客户、同一币种的候选并按金额吻合度排序，不占用收款余额、不改变任何状态。
12. 关账期间不能把分录留在原期间，Apply 与 ApplyCredit 遇到已关账期间时把分录期间改为期间名后加 -ADJ 的调整期；未关账期间保持原样。ExportAllocations 按客户只导出该客户的分录，含冲回记录。

硬约束：同一收款的并发核销必须串行，核销金额与剩余额在任意时刻守恒；同一发票的核销按版本递增，分录上的版本必须与核销当时的发票版本一致。退票只能追加反向记录，不得删除原分录。

对账底稿要求三本账同包维护，金额一律用最小货币单位整数；核销、退票冲回与跨客户预收三条路径必须逐笔可追。底稿需给出退票后收款余额、发票未收余额与预收余额的数额口径，并说明冲回记录如何指回原分录。

## 运行方式

```bash
cd batch55-go-app-finance-04
go test ./... -count=1
```

模块路径：`gsb/batch55-go-app-finance-04`
包名：`task`
