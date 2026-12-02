# batch55-go-app-warehouse-01 / warehouse_cycle_count_adjudicator

模块路径：`gsb/batch55-go-app-warehouse-01`
包名：`task`
实现文件：`warehouse_cycle_count_adjudicator.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-warehouse-01` 导入实现）

## 题面

月末盘点对账会上，财务把一张库存差异单推回来：账面一百、实盘九十，仓库按加十入库，账面变成一百一；另一张单子更离谱，盲盘员拿到的复核页上直接印着首盘数量，第二次盘点成了照抄；盘点还没结束，库位又出了一次库，差异再也说不清是谁的责任。请在模块 `gsb/batch55-go-app-warehouse-01` 的文件 `warehouse_cycle_count_adjudicator.go` 里实现包名 `task`、核心类型 `WarehouseCycleCountAdjudicator` 的循环盘点裁决账。

关键方法签名：
NewWarehouseCycleCountAdjudicator(cfg CycleCountConfig) *WarehouseCycleCountAdjudicator
Config() CycleCountConfig
SetNow(now time.Time)
SeedStock(locationID, batchID string, qty int64) error
CreateCountTask(spec CountTaskSpec) (CycleCountTask, error)
StartCount(taskID string) (CycleCountTask, error)
RegisterCount(taskID, operator, source string, countedQty int64) (CountRecord, error)
EndCount(taskID string) (VarianceItem, error)
StartBlindCount(taskID string) (BlindCountView, error)
SubmitBlindCount(taskID, operator string, countedQty int64) (BlindResult, error)
GenerateAdjustment(taskID string) (AdjustmentEntry, error)
CancelTask(taskID, reason string) (CycleCountTask, error)
FreezeState(locationID string) (LocationFreeze, bool)
RequestMovement(locationID, batchID, direction string, qty int64) (MovementResult, error)
ExportLedger() []VarianceLedgerRow
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：
1. 库存按库位与批次登记，数量不得为负；创建盘点任务要求两个标识非空，同一库位同一时刻只允许一个盘点任务，冲突返回 ErrLocationBusy；任务数到上限返回 ErrTaskLimit。
2. 任务从 scheduled 进入 counting 时冻结库位；冻结期间出入库请求返回 ErrLocationFrozen，并带回冻结原因，账面不得变化。
3. 首盘只登记一次，必须带操作者与来源（manual/scanner/system）；重复登记返回 ErrCountExists，来源非法返回 ErrInvalidSource，负数返回 ErrInvalidCount。
4. 结束盘点时差异数量等于账面数量减实盘数量：正数为盘亏 shortage，负数为盘盈 surplus，零为一致；不一致生成带版本一的差异项，任务转 variance_review，库位继续冻结。
5. 差异项是后续调整的唯一依据，不得直接改库存；首盘数量、差异方向、版本与计数来源都随差异项保存，台账可按差异项导出。
6. 盲盘只返回差异项标识、版本与库位批次，不返回首盘数量、差异数量或方向；盲盘开始后任务转 blind_counting，重复开始返回 ErrTaskState。
7. 盲盘结论只接受一次：复核数量与首盘一致时差异项转 blind_matched、任务转 adjustable；不一致时转 pending_adjudication，不生成调整流水，第二次提交返回 ErrBlindDecided。
8. 只有 blind_matched 的差异项允许生成调整流水，流水方向与差异方向相反：盘亏生成 decrease，盘盈生成 increase，数量为差异的相反数；每条流水引用差异项版本，只追加不修改。
9. 生成调整流水同时改账面并关闭任务、释放库位冻结；同一差异项重复生成返回首条流水，不产生第二条，也不二次改账面。
10. 盘点中途取消先释放冻结再置为 canceled；已登记的首盘记录保留，差异项按取消处理，取消前不得生成调整。
11. 一致盘点直接关闭任务并释放冻结，不生成差异项也不进台账；同一库位同一批次在差异项关闭前不得再开新盘点任务。
12. 导出差异台账按差异项标识稳定排序，每行带版本、方向、状态与调整流水标识；快照保存任务、计数、差异项、冻结与库存，恢复后账面与台账一致，损坏载荷返回 ErrBadSnapshot 且不破坏现有状态。

硬约束：差异数量等于账面减实盘，正数盘亏、负数盘盈；调整流水方向必须与差异方向相反；同一库位同一时刻只能有一个盘点任务；盲盘期间不得泄露首盘数量；库存改动只能经调整流水或出入库请求完成。交付前请拿一张盘亏差异走完整条链：首盘、盲盘、调整、解冻，四步的账面数字必须能连续对上；盘盈与多库位汇总按台账口径另行核对。
## 运行方式

```bash
go test ./...
```
