# 装配单 / 占用表 / 借用记录 核对说明（recommend-02）

实现：`recommend_slot_assembler.go`（包 `task`，类型 `RecommendSlotAssembler`）。
三张账在同一个请求账本 `assemblyState` 内、同一把请求锁下提交；`Assembly()` 与
`SnapshotPool()` 返回深拷贝，任何时刻只读得到完整旧态或完整新态。

## 1. 三张账各自记什么

- **装配单 `Assembly`**：请求级状态 `assembling → published / degraded → released`
  （`AssemblePage` 产出即 `assembling`）；`Slots[]` 是每槽视图，含
  `Priority/Demand/Floor/Status/Items/Borrowed/DegradeReason/Pins`。
  槽位状态：`pending`（未填满）、`satisfied`（按需求装配完成）、
  `borrowed`（作为借入方发生过成功移交）、`degraded`（置顶兜底或 `Degrade`）。
- **占用表 `Occupancies[]`**：一行 = 一个对象对一个槽的占用，状态
  `reserved → displayed（Publish）/ released（Release）`。未被选中的候选
  没有行（即题面“空闲”）。同一 `objectID` 在一个请求内至多有一行活动占用，
  `occupied[objectID]` 是唯一索引。
- **借用记录 `Borrows[]`**：只追加的移交单，每条
  `{RequestID, FromSlot(高优先级), ToSlot(低优先级), ObjectIDs, Amount, Status=transferred}`；
  校验全部通过后才一次性入账，任何一条不通过则整笔拒绝、零改动。

## 2. 可勾稽的守恒式

1. 跨槽独占：任一时刻，状态为 `reserved/displayed` 的行里每个 `ObjectID` 只出现一次，
   且该行 `SlotID` 等于持有它的槽。
2. 槽内容对账：`len(Slot.Items) == 占用表中 SlotID==该槽 的行数`（发布/释放只改
   `State`，不删行、不清 `Items`，所以释放后仍可完整导出）。
3. 借用对账：`Slot.Borrowed == Σ Amount(Borrows 中 ToSlot==该槽)`；每条记录
   `Amount == len(ObjectIDs)`；被借对象在借入槽各有一行 `reserved`，原高槽
   `Items` 与其占用行不变（被借的本就是高槽未预留的剩余候选，原先无行）。
4. 行数变化：一次成功借用 N 个“无行候选”后 `len(Occupancies)` 恰好 +N
   （`TestSnapshotPoolMatchesAssemblyAfterBorrow`：10 → 12）；被拒借用行数不变。
5. 配额与下限：每笔成功借用满足
   `Amount ≤ floor(ToSlot.Demand × BorrowPercent/100)` 且
   `借出后高槽池中无占用候选数 ≥ max(1, FromSlot.Floor)`（Floor=0 按 1）。

## 3. 四个验收场景逐笔核对（夹具取自 tests/ 与补充探针）

**① 同一对象竞争两槽，只留高优先级（`TestSameObjectOnlyOneSlot`）**
配置 `high P10`、`low P5`，需求各 1；池 `high=[x,y]`、`low=[x,z]`，入参槽序
`["low","high"]`。裁决序固定为 置顶→槽优先级→候选 Rank，故 high 先取 `x`，
low 再取时 `x` 已有行被跳过、取 `z`。结果：`high.Items=[x] satisfied`、
`low.Items=[z] satisfied`；占用表 `(x,high,reserved)`、`(z,low,reserved)`，
`countOccupancy(x)=1`；无借用记录。

**② 低借高的未预留候选，移交成功且借出槽不低于下限（`TestBorrowTransfersAndKeepsLendingFloor`）**
`high Floor=1 Demand=2` 池 `c1..c5`，装配后 high 持 `[c1,c2]`，剩余无占用候选
`{c3,c4,c5}=3`；`low Demand=10` 池 `d1..d8` 持 8 项。借 `[c3,c4]`：方向
10>5、配额 `floor(10×30%)=3`（2≤3）、下限校验 `3−2=1 ≥ max(1,1)=1`，通过。
入账：借用单 1 条 `high→low [c3,c4] Amount=2 transferred`；新增占用行
`(c3,low,reserved)`、`(c4,low,reserved)`；`low.Items` 变 10 项、`Borrowed=2`、
状态 `borrowed`；`high.Items` 仍 `[c1,c2]`，剩余未预留 `{c5}=1` 正好保底。

**③ 借用目标已被预留 → `ErrObjectClaimed` 且原预留不变（`TestBorrowReservedObjectRejected`）**
同构夹具下借 `[c1]`，而 `c1` 已有行 `(c1,high,reserved)`，在任何写入前返回
`ErrObjectClaimed`。随后 `Assembly("r1")` 核对：high 仍 `[c1,c2]`、low 仍 7 项、
占用条数与装配返回时一致（9）、借用记录仍为 0。方向校验先于占用校验，故
`low→high` 即使对象恰好被 low 自己预留，也先返回 `ErrBorrowDirection`
（`TestBorrowDirectionRejected`）。

**④ 置顶失效走兜底并标降级原因（blind spot，补充探针 `TestZZProbePin*`）**
`SetPin("low", ["delisted-pin","fallback-1"])`，low 池含 `fallback-1` 不含
`delisted-pin`。装配置顶阶段先按槽优先级处理各槽置顶；low 的首置顶在候选池中
缺失（下架）→ 只降一级取链上第二个 `fallback-1`（仍过跨槽独占检查），
`low.Status=degraded`、`DegradeReason="pin_unavailable_fallback"`，
`low.Items=[fallback-1]`，`delisted-pin` 无占用行。若只登记单个失效置顶
`["gone"]`，则降一级取 Rank 最小的合格候选 `backstop` 兜底并同样标降级。
兜底对象若已被更高优先级置顶占用，则跳过它改取后续候选（探针
`TestZZProbeFallbackRespectsCrossSlotExclusivity`）。

**下限整笔拒绝（blind spot，`TestZZProbeFloorRejectsAtReserveAndKeepsState`）**
`high Floor=1` 池 `c1,c2,c3`、需求 2：装配后剩余无占用候选只有 `{c3}=1`，
等于保留数 `max(1,1)`；此时借 `[c3]` 得 `ErrBorrowFloor`，整笔拒绝——
high 内容 `[c1,c2]` 不变、占用行数不变、`Borrows` 为空、`c3` 仍无行。
`Floor=0` 时保留数按 1（`TestBorrowFloorZeroTreatsAsOne` 的成功侧：池
`c1..c4`、借 `c3` 后剩 `c4=1` 合规，`c4` 始终无占用）。

## 4. 生命周期与并发核对

- `Publish`：单 → `published`，全部行 `reserved→displayed`；再次发布返回
  `ErrAlreadyPublished`（`TestPublishAndDegradeKeepOccupancyList`）。
- `Degrade(r2,"low","stockout")`：装配单 `degraded`，low 槽
  `degraded/stockout`，占用清单条数与降级前完全一致（4 行）。
- `Release`：全部行 `→released`，快照 `Released=true` 且仍返回全部行
  （`TestReleaseFreesAllReservations`）；此后查询看不到任何
  reserved/displayed 对象。
- 并发：装配器一把配置锁保护 `slots/pins/requests` 注册表；每个请求一把
  独立 `sync.Mutex` 串行本单的装配后操作，不同请求并行。24 个不同请求并发
  装配/发布/释放、同单 8 读协程与借用/降级/发布交错、16 协程同单装配竞争，
  均在 `go test -race` 下通过（见 `artifacts/acceptance-probe.log`）。

## 5. 复现核对

```bash
export GOCACHE=/tmp/gocache-64649 GOPATH=/tmp/gopath-64649   # 仅本沙箱缓存只读时需要
go test ./... -count=1 -v        # 题包 15 用例全绿
go test ./... -count=1 -race     # 无数据竞争
```

业务侧可直接用 `Assembly(requestID)` 取装配单与占用表、`SnapshotPool(requestID)`
取请求末占用快照、`Assembly(...).Borrows` 取借用记录，按第 2 节五条恒等式勾稽。
