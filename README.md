# batch55-go-app-procure-09

模块路径：`gsb/batch55-go-app-procure-09`
包名：`task`
核心文件：`procure_invoice_split_batch.go`
核心类型：`ProcureInvoiceSplitBatch`

## 题面

月结前，应付会计把同一采购单一周内的发票按接收日期排开：单张都不大，累计却刚好压在审批线上，采购同事坚持说每张都单独走过审批，财务却在付款时才发现这批发票应当合并复核；另一张采购单在合并批关闭后又到了一张新发票，系统把新票塞回旧批，批里的金额和票数当场对不上。请在模块 `gsb/batch55-go-app-procure-09` 的文件 `procure_invoice_split_batch.go` 中实现类型 `ProcureInvoiceSplitBatch`，包名 `task`。登记发票先按供应商与票号做唯一键，再按同一采购单的七天滚动窗口累计净额；窗口内净额达到或超过十万元时，把相关发票并入同一个合并审批批。

关键方法签名：
NewProcureInvoiceSplitBatch(cfg SplitBatchConfig) *ProcureInvoiceSplitBatch
RegisterInvoice(inv Invoice) (InvoiceRecord, error)
RegisterCreditNote(cn CreditNote) (CreditRecord, error)
LookupInvoice(supplierID, invoiceNo string) (InvoiceRecord, bool)
LookupCreditNote(supplierID, noteNo string) (CreditRecord, bool)
Aggregate(purchaseOrder string, at time.Time) (WindowAggregate, error)
Decide(purchaseOrder string, at time.Time) (Decision, error)
OpenBatch(purchaseOrder string, at time.Time) (MergeBatch, error)
CloseBatch(batchID string, at time.Time) (MergeBatch, error)
BatchFor(purchaseOrder string) (MergeBatch, bool)
Batches(purchaseOrder string) []MergeBatch
BatchInvoices(batchID string) []string
DecisionFor(purchaseOrder string) (Decision, bool)

需要落实的行为：
1. 登记发票校验供应商、票号、采购单、币种、金额与接收时刻，金额必须为正；供应商与票号组成唯一键，重复登记返回 ErrDuplicateInvoice，且不改变累计。
2. 登记贷项通知校验供应商、通知号、采购单与金额，通知号在同一供应商内唯一；重复登记返回 ErrDuplicateCreditNote，贷项以负额进入累计。
3. 聚合窗口从评估时刻向前推一百六十八小时，起点与终点都包含在窗口内；窗口边界按接收时刻比较，早于起点或晚于终点的票不计入。
4. 聚合分别返回发票总额、贷项总额、净额、票数与贷项数；净额等于发票总额减贷项总额，未知采购单返回零值聚合而不是报错。
5. 十万元阈值是闭区间，净额恰好等于阈值也触发合并；未达阈值时发票保持已登记状态，不打开合并批。
6. 触发时把窗口内尚未并入批的发票放进同一个开放批，发票状态改为已并入并记录批号；已并入旧批的发票不再重复计入新批。
7. 同一采购单同一时刻只能有一个开放批；已有开放批时再次触发并入该批，重复打开返回同一个批号与同一份票号清单。
8. 合并批关闭后清单冻结，新到的发票只能另开新批，不得写回旧批；旧批的票号、金额与关闭时刻保持不变。
9. 贷项冲减后净额低于阈值的，判定结果转为未触发，已打开的批仍可关闭；关闭批不重算历史聚合，也不改动发票状态。
10. 关闭批按批号幂等，重复关闭返回同一个已关闭批；未知批号返回 ErrBatchNotFound，未达阈值时打开批返回 ErrThresholdNotMet。
11. 快照保存发票台账、贷项台账、合并批与最近一次判定，恢复后唯一键与开放批仍然有效；载荷损坏返回 ErrBadSnapshot 且现有台账不变。

硬约束：窗口边界与十万元阈值都按闭区间处理，不能按单张票金额判断；同一采购单同一时刻只有一个开放批，批关闭后不再吸收新票；供应商与票号的唯一键先于累计执行，重复登记不能改变净额；关闭批与重复关闭都是幂等的。随批交付一张按采购单展开的窗口对账单，逐票列出接收时刻、金额、是否在窗口内、是否已并入批，表尾写出窗口起止、净额、阈值结论和批号；对账单与批内票号能互相校验，财务才会认可这次合并。

## 运行方式

```bash
cd "/mnt/d/CC-领域专项/工作区/batch55-go-app/batch55-go-app-procure-09"
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_procure_invoice_split_batch_test.go`，包名 `task`，通过 `impl "gsb/batch55-go-app-procure-09"` 引用实现。
