# batch55-go-app-finance-03

模块路径：`gsb/batch55-go-app-finance-03`

包名：`task`

源文件：`finance_tax_exemption.go`

类型：`FinanceTaxExemption`

## 题面

季度税务审计抽到一张账单：客户去年就过期的免税证书，系统仍在按零税额开票；同一张证书还被用到证书上没有声明的硬件类目；更麻烦的是一张已经发给客户的账单，因为补了一份新证书，后台把历史税额改掉了。审计意见只有一句：判定要用当时的证书版本、送达地与税类，补证只能改还没发送的部分。请在模块 `gsb/batch55-go-app-finance-03` 的 `finance_tax_exemption.go` 中实现类型 `FinanceTaxExemption`，把证书验证、账单行判定与补证重算排成一条链。

事故不是出在税率本身：旧证书在验证时状态还是有效，开票时没人再比对有效期；判定结果只存了税额，没有存证书版本与送达地，补证时就只能整张账单重算。请把判定发生的时间点固定下来，让查询、导出与重算都读同一份判定依据。

证书从待验证进入有效，再进入已过期或已撤销；账单行从待判定进入已判定或待补证；补证单从已提交进入已验证，最后到已重算或已驳回。对外至少提供：`NewTaxExemption(rates map[string]int64) (*FinanceTaxExemption, error)`、`RegisterCertificate(customerID, certificateID string, categories []string, region string, validFrom, validTo int64) (TaxCertificate, error)`、`VerifyCertificate(certificateID string, at int64) (TaxCertificate, error)`、`RevokeCertificate(certificateID string, at int64) error`、`OpenInvoice(invoiceID, customerID, shipTo string) (Invoice, error)`、`AddLine(invoiceID, lineID, category string, amountCents int64) (InvoiceLine, error)`、`DetermineLine(invoiceID, lineID string, at int64) (LineDetermination, error)`、`MarkPendingCertificate(invoiceID, lineID, reason string, at int64) (InvoiceLine, error)`、`SubmitRemediation(invoiceID, lineID, certificateID string, at int64) (RemediationCase, error)`、`VerifyRemediation(caseID string, at int64) (RemediationCase, error)`、`RecalculateLine(caseID string, at int64) (LineDetermination, error)`、`SendInvoice(invoiceID string, at int64) (Invoice, error)`、`InvoiceTaxTotal(invoiceID string) (int64, error)`、`LineBasis(invoiceID, lineID string) (LineDetermination, error)`、`ExportByCategory(category string) ([]LineDetermination, error)`。

需要落实的行为：

1. 免税只对证书声明的税类与有效期内的交易生效，判定时同时写入证书编号、证书版本、送达地与税类，证书版本从 1 起。
2. 标准税率按税类在构造时给定，税率以万分之一为单位，未知税类在加行时直接拒绝；税额按金额与税率计算并保持整数分。
3. 证书必须先验证为有效才能用于免税判定；未验证、已撤销或已过期的证书不能产生零税行。
4. 证书过期后新开的账单行转待补证，并按标准税率暂记税额，账单合计包含暂记部分；手工标记待补证时同样按标准税率暂记并记录原因。
5. 已判定的行保存不可变的判定快照，首次判定行版本为 1，重算后递增；之后证书过期、撤销或换版都不重算该行。
6. 每张账单行只能有一个当前有效判定，重复判定同一行必须拒绝。
7. 补证只针对待补证行，提交时绑定原行与证书；未验证的补证单不能触发重算。
8. 补证验证通过后只重算对应行并生成新的判定版本，同账单其他已判定行保持原税额。
9. 已发送账单整单只读，发送后不再接受加行、判定、补证提交与重算。
10. 同一客户多张证书覆盖同一税类时，以最近验证通过且声明范围更窄的证书优先。
11. 跨境服务的送达地与证书登记地区不一致时，按证书未覆盖处理并转待补证。
12. 补证验证通过时，已发送行保持只读，未发送行按原行版本串行重算，两者不混在同一批次。

判定与重算可以并发进入，但同一行必须按行版本串行推进；账单合计必须等于当前各行判定税额之和，补证前后的差额只能来自被重算的行。证书状态查询与开票判定必须看到同一份依据，查询历史行时不能临时按今天的证书重算。按税类导出时按账单号与行号稳定排序。任何一行账单都要能追到当时的证书版本与送达地，补证只在新判定版本里留痕，旧版本不会回写。

## 运行方式

在题目目录执行：

```bash
go test ./... -count=1
```

测试文件位于 `tests/test_finance_tax_exemption_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-finance-03"` 引用实现。
