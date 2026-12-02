# batch55-go-app-procure-07 / procure_catalog_guard

模块路径：`gsb/batch55-go-app-procure-07`
包名：`task`
实现文件：`procure_catalog_guard.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-procure-07` 导入实现）

## 题面

接口契约评审会上，采购目录团队把搜索页截图和采购行报错并排投在屏幕上：一个已经停用的供应商仍带着旧价格出现在候选里，采购员选中后单据直接过审；另一张单子上，目录项上周已经失效，采购行却按缓存里的价格通过；还有一张例外采购单，凭据被同一采购单的第二行再次使用。采购员说搜索页给的是缓存快照，审批页又没有把校验口径写清楚，两边都不认账。评审结论是先停掉自动过审，把目录准入重做。问题落在模块 gsb/batch55-go-app-procure-07 的 procure_catalog_guard.go，包名 task，类型 ProcureCatalogGuard。关键方法签名如下：

NewProcureCatalogGuard() *ProcureCatalogGuard
RegisterSupplier(s Supplier) error
SetSupplierActive(supplierID string, active bool) error
RegisterItem(item CatalogItem) error
RevisePrice(itemID string, priceCents int64, at time.Time) (CatalogItem, error)
ValidateLine(line PurchaseLine, at time.Time) (LineVerdict, error)
LineResult(lineID string) (LineVerdict, bool)
IssueException(orderID, lineID string, issuedAt, expiresAt time.Time) (string, error)
Credential(credentialID string) (ExceptionCredential, bool)
UseException(credentialID string, line PurchaseLine, at time.Time) (LineVerdict, error)
CloseException(credentialID string) error
CatalogSize() int

需要修好的行为：
1. 目录项按条目标识加修订号登记，同一修订重复登记返回拒绝，单个供应商必须先在册；不同修订各有生效与失效时刻。
2. 目录项数量上限为五千，超过上限拒绝新条目且不改变已有内容；同一标识的新修订不重复占用条目数。
3. 有效期按左闭右开判定，校验时刻正好等于失效时刻视为无效；目录项不存在与未生效分别给出不同原因并阻断。
4. 采购行的供应商必须等于目录项供应商，且供应商处于活跃状态；供应商停用后新采购行阻断，历史结论不变。
5. 采购行单价必须与校验时刻生效的最高修订一致，高修订生效后旧价格一律阻断。
6. 通过校验的采购行保存当时的目录快照，包括条目、修订、供应商、价格与有效期。
7. 同一采购行重复校验返回原结论与原快照，不因之后的目录修订被改写；目录调价只影响新的校验。
8. 例外采购必须单独签发凭据，凭据绑定采购单与采购行，带签发时刻和到期时刻，同一行已有未用凭据时拒绝再签。
9. 凭据只能使用一次，跨行或跨单使用一律拒绝；使用成功后仅绑定的那一行转为例外批准，其他行仍按目录校验。
10. 目录调价与采购审批分别留痕：价格修订保留修订号、价格与生效时刻，审批记录保留提交与处理记录，两本账可按单据逐条追溯，审计时可分别核对调价与审批的时间顺序。
11. 例外凭据到期后采购行保持在阻断状态，不因曾经签发凭据而自动转为例外批准；到期凭据不能使用，也不会被自动复核。
12. 同一采购行拆成两个目录项时，按行汇总的数量与金额分别落到各自目录项校验，拆分归属与单价口径要在实现说明里写清。

硬性约束：目录查询、价格修订与采购行结论必须原子，任何时刻读到的目录项都是完整修订；目录条目上限五千、凭据一次性绑定和已批准行快照都是硬边界；目录快照按校验时刻冻结，价格变动不追溯已经存下的结论；快照导出要能恢复目录、供应商、行结论与凭据状态。交付时给出目录与采购行结论表，以及一份例外凭据使用清单。

## 运行方式

```bash
go test ./...
```

## 实现说明

### 目录与修订口径

- 目录以 `(ItemID, Revision)` 为唯一键登记，同一修订重复登记返回 `ErrItemExists`，不会覆盖原修订。目录上限按不同 `ItemID` 计数，最多 5000 个；同一 `ItemID` 的新修订不重复占用额度。
- `RegisterItem` 接收每个修订自己的 `[ValidFrom, ValidTo)`。判定采用左闭右开：`ValidFrom` 当刻有效，`ValidTo` 当刻无效。
- 对校验时刻 `at`，先找出所有已到达 `ValidFrom` 的修订，取修订号最高者作为当前治理修订；若其已到 `ValidTo` 或无任何已生效修订，则返回 `item_not_effective`，不回落使用更低修订的旧价格。这样高价新修订生效后，旧价格不会在高修订失效后重新变为有效。
- `RevisePrice` 以原条目的最晚 `ValidTo` 为失效时刻，在 `at` 生成下一个修订号，供应商继承当前最高修订；历史修订不修改。

### 采购行与拆分口径

- 普通采购行按 `LineID` 首次校验后冻结结论与目录快照。再次调用 `ValidateLine` 直接用原结论，不再读取之后的价格、供应商状态或有效期。
- 若同一采购行拆到多个目录项，使用 `PurchaseLine.Splits`。每个 `PurchaseLineSplit` 归属一个 `ItemID`，自带该目录项的数量与目录单价；父行 `Quantity>0` 时必须等于各拆分数量之和，父行 `UnitPriceCents` 不参与拆分明细定价。
- 每个拆分明细独立校验供应商、活跃状态、最高生效修订与单价，并按 `数量 × 目录单价` 形成该明细金额；所有明细均通过时整行才为 `compliant`，任一明细失败时整行 `blocked`，原因为拆分顺序中的首个失败原因。整行总数量、总金额和逐项快照保存在 `LineVerdict.SplitVerdicts`、`TotalQuantity`、`TotalAmountCents`。
- 例外凭据按 `(OrderID, LineID)` 绑定。同一绑定行已有 `issued` 凭据时拒绝新签；凭据只在 `[IssuedAt, ExpiresAt)` 内可用，成功使用一次后置为 `used`，仅覆盖绑定行结论为 `exception_approved`，其他行仍走目录校验。到期不会自动改变行结论。

### 审计、快照与导出表

- 调价账 `PriceHistory(itemID)` 保存修订号、价格与生效时刻；审批账 `ApprovalHistory(lineID)` 保存提交时间、处理时间、结论、原因、凭据号与快照。两本账独立追加，`Snapshot`/`Restore` 一并恢复。
- `Snapshot` 原子导出供应商、全部目录修订、行结论快照、凭据状态、调价账、审批账与凭据使用账；`Restore` 先完整校验再替换内存状态，失败返回 `ErrBadSnapshot` 且不改动现有数据。
- 目录结论表按 `ItemID/Revision/SupplierID/PriceCents/ValidFrom/ValidTo` 输出；采购行结论表按 `LineID/OrderID/Status/Reason/SubmittedAt/ProcessedAt/Snapshot` 输出，拆分行另列 `SplitVerdicts`。
- 例外凭据使用清单由 `ExceptionUsageList()` 提供，字段为 `CredentialID/OrderID/LineID/UsedAt/Status`，可用于逐张采购单核对签发、到期与实际使用顺序。
