# 批次树拆并服务：数量守恒、版本裁决与来源链说明

模块 `gsb/batch55-go-app-warehouse-08`，实现文件 `warehouse_batch_split_merge.go`，类型 `WarehouseBatchSplitMerge`。

## 1. 记账口径

- 树上的 `BatchNode` 是唯一账本；`SplitOrder` / `MergeOrder` 只是动作记录，单据状态不决定可用量。
- 每个节点维护 `Quantity`（当前记账数量，出库直接扣减）、`Reserved`（预留）、`Shipped`（累计出库审计）。
- 对外可分配量：`AvailableQty = Quantity - Reserved`。
- 每个节点有单调递增的 `Version`：收货登记为 `1`；任何落账写操作（预留、出库、拆分父子落账、合并来源清零、撤销反向记账）都在同一临界区内令相关节点 `Version+1`。提交单据只快照版本，不递增版本。
- 树结构由两类有序关系维护：拆分边 `splitKids[父] = [子…]`（子节点 `ParentID=父`、`SourceIDs=[父]`），合并边 `mergeKids[新批次] = [来源…]`（新批次 `SourceIDs=来源`）。`BatchTree(root)` 沿两类边 BFS 展开，重复节点只出现一次。

## 2. 三条路径的数量守恒口径

设 `A(n)=Quantity(n)-Reserved(n)` 为节点可用量，守恒针对拆 / 并 / 撤三类记账动作；预留是“可用→预留”的桶迁移，出库是货物离开库存，二者都即时回写节点。

**拆分执行（`ExecuteSplit`）**：提交时已校验子数量均为正、合计 `Σcᵢ ≤ A(父)` 并快照 `ParentVersion`；执行时版本一致后，在一个临界区内同时落账——父节点 `Quantity -= Σcᵢ`（清零则 `Status=split`，否则 `partial_split` 并保留剩余），按顺序生成子节点 `Quantity=cᵢ` 且复制继承 `SKU/Expiry/QCStatus`。

```
ΔΣ树 A = (Q父-Σcᵢ-R父) + Σcᵢ - (Q父-R父) = 0
```

父节点上的预留不参与拆分（拆分上限是扣除预留后的可用量），落账后 `Q父' = Q父-Σcᵢ ≥ R父`，预留仍然挂在父节点。

**拆分撤销（`CancelSplit`）**：前置检查每个子批次 `Shipped==0`、`Reserved==0` 且没有已执行的下游拆分，否则分别返回 `ErrBatchShipped` / `ErrBatchReserved` / `ErrBatchNotAvailable`。全部检查通过后反向记账：子节点 `Quantity=0、Status=cancelled`，父节点 `Quantity += Σcᵢ` 并重算状态。

```
ΔΣ树 A = +Σcᵢ(父回补) - Σcᵢ(子作废清零) = 0
```

**合并执行（`ExecuteMerge`）**：提交时校验来源同 `SKU`、同 `Expiry`（`time.Equal`）、同 `QCStatus`、无预留，并快照每个来源版本；执行时任一来源版本与快照不符即 `ErrStaleVersion`，整单拒绝、零写入、不按变化后数量重算。全部一致时一次性生成新父批次 `Q新 = Σ Q来源`（继承同一组属性），来源同时 `Quantity=0、Status=merged`。

```
ΔΣ树 A = Q新 - Σ Q来源 = 0
```

**合并撤销（`CancelMerge`）**：新批次 `Shipped==0`、`Reserved==0` 且无下游拆分，否则返回 `ErrBatchShipped` / `ErrBatchReserved` / `ErrBatchNotAvailable`；随后新批次 `Quantity=0、Status=cancelled`，各来源按合并执行时保存的数量快照恢复 `Quantity` 与 `available` 状态。

```
ΔΣ树 A = Σ Q来源(恢复) - Q新(作废清零) = 0
```

盘点时对 `BatchTree(root)` 逐层 BFS 相加（`merged` / `cancelled` 节点可用量已为 0 或按用例口径跳过），任何差异都能落到具体节点；题目中“100 拆 30+70 却显示 200”的根因（父未扣减、子先可用）由“父子同一临界区同时落账”消除。

## 3. 并发拆并的版本裁决

- 服务内一把 `sync.Mutex` 串行化所有公开方法；版本号是单据的乐观裁决令牌，互斥锁是串行化点。
- 单据提交记录快照版本 `V`；执行时在锁内重读节点版本：`node.Version != V` 即返回 `ErrStaleVersion` 且不写任何节点。
- 同一批次并发拆并：先获得锁并执行成功的单据在临界区内完成父子（或新父与来源）同时落账，相关节点版本 +1；后执行的单据快照过期，被裁决为 `ErrStaleVersion`，不会覆盖先到结果。调用方需基于最新版本重新提交才能生效。
- 单据状态机（`draft → executed → cancelled`）保证重复执行、重复撤销、执行已撤单据返回 `ErrOrderState`。
- 合并按多来源版本快照联合裁决：必须全部匹配才落账，杜绝“部分来源按新数量”的错账。

## 4. 部分拆分后再次拆分的来源链延续

父批次身份与最初收货节点始终是同一个 `BatchID`，不会因拆分次数变化。每次拆分都追加一条 `SplitOrder`（含 `ParentBatchID`、`ParentVersion`、`ChildQuantities`、`ChildBatchIDs`）和一条有序 `splitKids` 边；子节点携带来源指针，继承字段是复制值，不会被后续拆单覆盖。

示例（收货 100）：

```
b-1(100, available)
  ├─ S1 [30] 执行 → c1=30(available)；b-1=70(partial_split)
  └─ S2 [20] 执行 → c2=20(available)；b-1=50(partial_split)
```

树内可分配量合计 `50 + 30 + 20 = 100`，最初收货节点 `b-1` 与中间拆单 `S1/S2` 均保留。若撤销 `S1`：`c1` 作废清零，`30` 反向加回 `b-1`（变为 `80`；因 `S2` 仍有效，父状态保持 `partial_split`），合计 `80 + 20 = 100`。撤销遵循依赖反序：子批次若已被再次拆分，必须先撤销下游拆单。

## 5. 上限与验证

- 单棵批次树节点数上限 `maxBatchTreeNodes = 10000`，拆并单总条数上限 `maxOrders = 100000`；上限校验全部在写树之前完成，超限返回新增的 `ErrTreeLimit`，不允许写坏树再回滚。
- 交付验证：`go build ./...`、`go vet ./...`、`go test ./... -count=1` 全部通过，`go test -race ./...` 无数据竞争；`tests/extra_spec_behavior_test.go` 额外覆盖合并版本过期、合并撤销守卫、重复拆分来源链、单据状态机、未知 ID 与并发版本裁决。
