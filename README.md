# batch55-go-app-procure-03 / procure_po_change_order

- 模块路径：`gsb/batch55-go-app-procure-03`
- 包名：`task`
- 源文件：`procure_po_change_order.go`
- 测试文件：`tests/test_procure_po_change_order_test.go`
- 类型名：`ProcurePoChangeOrder`

## 题面

采购对账会上，财务把三张纸并排摊开：原采购单、两张到货记录和一张变更单。两行已经收过货，采购员却在变更单里把其中一行单价下调；另一张变更单把整单总额重新送审，原来已经批过的两层审批被清零重走；最麻烦的是供应商还没回执，仓库已经能按新版本下单了。采购员认为降价是让利，不该再走审批；财务坚持只要金额动了就要重新定额度；仓库只认系统里当前能下单的那一版。三方吵到下午，最后把问题收敛成一句：采购单发行之后，谁能改、改哪几行、补几层审批、哪一版对外，必须写死。请在模块 `gsb/batch55-go-app-procure-03` 的 `procure_po_change_order.go` 中实现 `ProcurePoChangeOrder`，把采购单版本、行锁与差额补审串成一条链。对外入口：`NewProcurePoChangeOrder() *ProcurePoChangeOrder`；`CreatePurchaseOrder(poID string, lines []POLine, approvedLayers int) (*PurchaseOrder, error)`；`IssuePurchaseOrder(poID string) (*PurchaseOrder, error)`；`OpenChangeOrder(changeID, poID string) (*ChangeOrder, error)`；`DeclareLineChange(changeID, lineID string, newQuantity int, newUnitPriceCents int64) error`；`AddReplacementLine(changeID, lockedLineID, newLineID, sku string, quantity int, unitPriceCents int64) error`；`ComputeNetIncrease(changeID string) (int64, error)`；`SubmitChange(changeID string) (*ChangeOrder, error)`；`AcknowledgeChange(changeID string) (*ChangeOrder, error)`。

需要做到：
1. 新建采购单为草稿，按行数量与单价汇总金额，有收货数量的行整行锁定，已批层数原样保留，行号在同一采购单内唯一。
2. 草稿发行后进入已发行态，只有已发行的采购单才允许开变更单；草稿状态直接开变更单拒绝。
3. 同一采购单同时只能有一个开放变更单，草稿、待审批、待回执都算开放，重复开口拒绝并保留原变更单。
4. 变更单在草稿态逐行声明新数量与新单价；已锁定行拒绝改数量或单价，未锁定行可多次声明但以最后一次为准。
5. 已收货行只能新建行承接，新行不得与原有行号重复；原收货行数量、单价与收货数保持不变，新行是否锁定按新行自身收货情况判断；部分收货行整行锁定，未收数量留在原行，不得拆成新行。
6. 净增量只累计未锁定行的金额差与新增行金额，已锁定行不计入；金额字段以分计，判定审批层时换算成元，四舍五入只发生在展示层，计算过程不得提前舍入；净增量为负时不补层，已批层保持不变。
7. 提交时按净增量折算成元补审批层：不超过五万元补一层，五万元到十万元补两层，十万元到二十万元补三层，超过二十万元补四层；已通过的层保留，降价不减少已批层。
8. 提交后进入待审批，审批通过进入待回执；待回执期间对外查询与下单仍读旧版本，旧版本行数据、已批层数与总金额都保持不变。
9. 供应商回执到达才切换到新版本，版本号加一，旧版本进历史且只读；重复回执返回首次结果，版本号不再增加，也不得重复加审批层。
10. 回执前可撤回变更单，撤回不产生新版本，原采购单保持原样；回执生效后撤回一律拒绝，只能再开新的变更单。
11. 快照导出覆盖采购单、变更单、行锁状态与版本链，恢复后当前生效版本、已批层数与变更单状态必须一致，未回执的变更单也要恢复为待回执。

变更单的差额只看未锁定行，主单版本切换必须以回执为闸门；审批层只补不退，历史版本只读留档。

## 运行

```bash
go test ./...
```

仅使用 Go 标准库。
