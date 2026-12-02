# batch55-go-app-procure-05 / procure_three_way_match

模块路径：`gsb/batch55-go-app-procure-05`
包名：`task`
实现文件：`procure_three_way_match.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-procure-05` 导入实现）

## 题面

月末对账时，财务把采购单、收货单和发票并排摊开：一张发票的数量比累计收货多十件，系统却按整张发票放进付款候选；同一张发票被供应商重传两次，后台出现两条匹配记录；另一张发票仅一行超出价格容差，整张被挂起，通过的行也拿不到款。问题落在模块 `gsb/batch55-go-app-procure-05` 的 `procure_three_way_match.go`，包名 `task`，类型 `ProcureThreeWayMatch`。它接收采购单行、收货行和发票，以采购单行为锚点逐行做三单匹配，输出行结果、例外单和付款候选。关键方法签名如下：

NewProcureThreeWayMatch(cfg MatchConfig) *ProcureThreeWayMatch
Config() MatchConfig
AddPurchaseOrderLine(line PurchaseOrderLine) error
AddReceiptLine(receipt ReceiptLine) error
ReceiveInvoice(invoice Invoice) (MatchCase, error)
Match(invoiceKey string) (MatchCase, error)
ResolveException(exceptionID, resolution string) (ExceptionLine, error)
Rematch(invoiceKey, caseID string) (MatchCase, error)
ApprovePayment(caseID string) (MatchCase, error)
LineResults(caseID string) ([]LineResult, error)
Exceptions(caseID string) ([]ExceptionLine, error)
CaseFor(invoiceKey string) (MatchCase, bool)
PaymentCandidates() []string
ApplyCreditNote(note CreditNote) (MatchCase, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：

1. 采购单行要求行号、单号、品类非空，数量大于零、单价不小于零，品类须有容差配置；重复行号返回 ErrLineExists，字段非法返回 ErrInvalidLine。
2. 收货行须引用已登记采购单行，收货号唯一，数量大于零，冲销不超过收货；不满足返回 ErrInvalidReceipt。
3. 发票接收要求发票键与供应商非空、至少一行、行号不重复、每行引用已登记采购单行且数量大于零；非法返回 ErrInvalidInvoice。
4. 单张发票行数有硬上限，超过上限返回 ErrInvoiceTooLarge，不得只取前几行继续匹配；发票键全局唯一，同一发票重复提交返回首次匹配案并标记重复，不新增行与例外。
5. 匹配按行号升序进行，每行先汇总采购单行的累计收货，再比发票数量，最后比价格；累计收货按收货减退货冲销计算。
6. 发票数量超过累计收货，或收货与发票差额超过品类数量容差，该行判数量例外；差异行单独挂起，不影响其他行。
7. 价格偏差按采购单单价计算基点，超过品类价格容差判价格例外；数量与价格同时超出容差记为两者，行结果保留数量与偏差值。
8. 全部行通过时匹配案进入已匹配；任一行例外时整案进入已例外，但通过行仍是可付款行，不被例外行拖住。
9. 付款批准只释放匹配通过且未批准的行，逐行记录批准行号；没有可付款行返回 ErrNoPayableLines，例外行不进候选。
10. 例外处置须先登记为已解决并写明接受或拒绝，接受后该行按匹配通过处理，拒绝则保持例外；重复匹配返回原案并标记重复，已匹配行不参与重匹配，未解决时重新匹配返回 ErrExceptionOpen，重新匹配须给出原发票键与原案号，案号不符返回 ErrCaseNotFound。
11. 贷项通知单可冲减已匹配发票的金额与指定行，冲减不得超过原匹配金额，行状态与付款候选随之重算；已批准行的冲减保留原批准记录。
12. 收货被冲销后，已匹配行按剩余累计收货重新核验；剩余数量不足且超容差的行转例外，已批准未付款的行回退例外，不影响其他行。

硬约束：发票接收与匹配按发票键串行，同一发票并发提交只能生成一个匹配案，重复匹配不得产生第二条例外；匹配、例外处置与付款批准在同一临界区完成。快照保存采购与收货行、发票、行结果、例外与候选，恢复后重复提交仍返回原案；损坏载荷返回 ErrBadSnapshot 且现有内容不变。单发票行数与品类容差都是硬边界，超限拒绝而不是只取前几行。

交付逐行匹配结果、例外单清单和付款候选名单；重复提交与快照恢复各复跑一次，行结果与候选名单须一致。

## 运行方式

```bash
cd batch55-go-app-procure-05
go test ./...
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
