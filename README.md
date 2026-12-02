# batch55-go-app-warehouse-08

## 题面

月底盘点时，同一个 SKU 在系统里显示两百件，货架上只有一百件；追溯发现一批一百件先拆成三十和七十，父批次没有扣减，全树可分配量变成了两百。问题落在模块 `gsb/batch55-go-app-warehouse-08` 的 `warehouse_batch_split_merge.go`，类型是 `WarehouseBatchSplitMerge`。它要维护批次树、拆分单、合并单和继承字段，入口保持下列签名：
`NewWarehouseBatchSplitMerge() *WarehouseBatchSplitMerge`
`ReceiveBatch(batchID, sku string, quantity int, expiry time.Time, qcStatus string) (BatchNode, error)`
`SubmitSplit(batchID string, childQuantities []int) (SplitOrder, error)`
`ExecuteSplit(orderID string) (SplitOrder, error)`
`CancelSplit(orderID string) error`
`SubmitMerge(batchIDs []string) (MergeOrder, error)`
`ExecuteMerge(orderID string) (MergeOrder, error)`
`CancelMerge(orderID string) error`
`Reserve(batchID string, quantity int) error`
`Ship(batchID string, quantity int) error`
`BatchTree(rootBatchID string) []BatchNode`
`AvailableQty(batchID string) (int, error)`

批次树像一本家谱：父节点留下剩余量，子节点承接被拆走的部分，合并再把几个来源收成一个新父节点。账实差异的根源不是拆分本身，而是父子两边没有同时落账；只看单据状态、不看树上数量，迟早会出现同一批货被算两次。继承字段也不能被拆单覆盖，效期和质检状态必须从来源一路带下去。

具体行为：
1. 收货登记生成可用节点，数量、效期、质检状态、SKU 成为后续拆分与合并的继承字段。
2. 拆分单提交时记录父批次版本与子数量；执行时版本不一致返回 `ErrStaleVersion`。
3. 拆分数量必须为正整数且合计不超过父批次可用量，超出返回 `ErrInvalidQuantity`。
4. 全额拆分后父批次转已拆分、数量清零；子批次按顺序生成并继承 SKU、效期与质检状态。
5. 部分拆分后父批次转部分拆分并保留剩余量；父剩余量加子批次数量等于初始收货量。
6. 全树可分配量守恒：拆分、合并、撤销后各活跃节点可用量合计不凭空增减。
7. 撤销拆分只允许子批次未出库且无预留；否则返回 `ErrBatchShipped` 或 `ErrBatchReserved`。
8. 合并只允许同 SKU、同效期、同质检状态且无预留的来源；任一不符返回 `ErrIncompatibleMerge`。
9. 合并生成新父批次，数量为来源可用量之和，来源转已归并、数量清零且不可再分配。
10. 合并撤销只允许新批次未出库且无预留；来源恢复可分配，合并批次作废。
11. 合并单按来源批次提交时的版本快照执行；任一来源版本在执行前发生变化返回 `ErrStaleVersion`，不按变化后的数量重算合并结果。
12. 部分拆分后父批次再次拆分，来源链继续保留最初收货节点与中间拆单，不因父子关系变化丢失。

硬约束：同一批次的拆分、合并、预留、出库按批次版本串行，执行时冻结父子关系快照，后发单据不能覆盖先到结果，也不能在父节点未落账时先给子节点可用量；全树可分配量守恒，任何拆分或合并后父子数量必须同时落账，撤销走反向记账；单批次树节点数与拆并单条数有上限，超出拒绝，不允许把树写坏后再回滚。拆并单只是动作记录，真正对外的是树上可用量，任何一笔出库、预留、撤销都要回写节点，不能让单据和树各说各话。盘点时按批次树逐层相加，差异必须能落到具体节点。

交付前把 `go test ./...` 跑到无失败，另附一页说明拆分、合并、撤销三种路径的数量守恒口径，以及同一批次并发拆并时版本号如何裁决、部分拆分父节点再次拆分时来源链如何延续。

## 运行方式

模块路径：`gsb/batch55-go-app-warehouse-08`

包名：`task`

实现文件：`warehouse_batch_split_merge.go`

用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-warehouse-08` 导入实现）

在题包根目录执行：

```bash
go test ./...
```

也可以先执行 `go build ./...` 与 `go vet ./...`。
