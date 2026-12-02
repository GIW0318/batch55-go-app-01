# batch55-go-app-procure-04

模块路径：`gsb/batch55-go-app-procure-04`
包名：`task`
源文件：`procure_receipt_tolerance_gate.go`

## 题面

收货台上并排贴着两张记录：左边是采购行的订单量 100 与发行时容差 5%，右边是本周三次到货 104、2、1 的累计变化。第一张写到 104 就停了，第二张却把 2 记成了部分入账，第三张又把累计倒回 103；月底对账时，库管员说不清哪一版才是这条采购行的真实入账数。请在模块 `gsb/batch55-go-app-procure-04` 的 `procure_receipt_tolerance_gate.go` 中实现 `ProcureReceiptToleranceGate`，按采购行、收货键与累计台账收口。

对外接口保持一致：`NewProcureReceiptToleranceGate(defaultTolerancePct int) (*ProcureReceiptToleranceGate, error)`、`SetToleranceConfig(pct int) error`、`IssueLine(lineID string, orderQty int) (int, error)`、`Receive(lineID, receiptKey string, qty int) (ReceiptResult, error)`、`CloseLine(lineID string) error`、`LineCumulative(lineID string) (int, error)`、`LineLimit(lineID string) (int, error)`、`Rejections(lineID string) []Rejection`、`ReceiptByKey(receiptKey string) (ReceiptResult, bool)`、`ToleranceSnapshot(lineID string) (int, error)`、`Snapshot() ([]byte, error)`、`Restore(data []byte) error`。

行为要求：
1. 容差配置只接受 0 到 10 的整数百分比，超出范围返回参数错误；构造与后续调整同一口径。
2. `IssueLine` 在发行时把当前容差快照写到该行，之后配置变化只影响新发行行，已在途行继续按快照计算。
3. 每行维护订单量与已入账累计，准入上限为订单量乘一加容差；比较用整数进行，不得四舍五入放宽。
4. `Receive` 先按收货键查重，重复提交返回首次结果，不重复累计，也不改写首次的接受或拒绝结论。
5. 累计加本次数量不超过上限时整行入账，累计增加，结果状态为已入账并带回本次累计。
6. 超过上限时整行拒绝并带回超出量，累计保持原值，不生成差异案，也不留下部分入账。
7. 拒绝记录按行可查，包含收货键、数量、拒绝时累计与超出量；接受记录不进入拒绝清单。
8. 关闭行后拒绝新收货，关闭动作幂等；已入账数量不可改写，行不存在或数量非正返回参数错误。
9. `Snapshot` 与 `Restore` 要还原每行累计、容差快照、关闭状态以及已处理收货键的结果。
10. 同一行的并发收货必须串行裁决，任何时刻累计不得超过上限；不同行之间可以并行。
11. 退货与红冲不直接改写已入账累计，退货数量另账登记；容差为 0 时上限严格等于订单量；同一物料拆成多张采购单时各按自己的行累计，不合并。
12. 重复发行同一行返回已存在错误，原行的订单量、容差快照与累计保持不变。

收货行状态说明：每一行收货从录入、校验到整行入账或整行拒绝，只保留一个终态；已入账记录不可改写，拒绝记录不产生入账行，也不生成差异案。采购行从开放、累计入账到已收满或已关闭，关闭后不再接受新收货；累计台账与收货键结果必须一起导出和恢复，恢复后的重复提交仍返回首次结论。每次收货的校验、入账与拒绝共用同一把行级串行锁，导出快照时不得停在半行状态。

硬约束：容差在发行时快照且不追溯在途行；累计入账不得超过订单量乘一加容差；超限整行拒绝并回报超出量；关闭行拒绝新收货；同一收货键幂等并返回首次结果；同一行并发收货串行且累计受硬顶约束。

源码与测试留在本模块，跑完 `go test ./...` 把准入上限、整行拒绝字段和收货键幂等边界整理进 README，作为收货台复核依据。

## 运行

```bash
go test ./...
```

## 收货台复核依据

实现位于 `procure_receipt_tolerance_gate.go`（包 `task`）；验收测试在 `tests/test_procure_receipt_tolerance_gate_test.go`，对账故事与并发压力测试在 `procure_receipt_tolerance_gate_story_test.go`。月底对账以本口径为准：左边记录的订单量 100 与发行容差 5% 是该行唯一上限依据；“2 记成部分入账”“累计倒回 103”都是错误版本，本门控不产生这两种状态。

### 准入上限（发行时快照，整数硬顶）

- 容差配置只接受 `0` 到 `10` 的整数百分比；`NewProcureReceiptToleranceGate` 与 `SetToleranceConfig` 同一校验口径，越界（含 `-1`、`11`）返回 `ErrInvalidTolerance`。
- `IssueLine(lineID, orderQty)` 在发行瞬间把当前容差写入该行 `TolerancePct` 并作为返回值；之后 `SetToleranceConfig` 只影响新发行行，已在途行永远按发行快照计算，配置调整不追溯。
- 每行硬顶只用整数运算：`LineLimit = orderQty * (100 + tolerancePct) / 100`（Go 正整数除法即向下取整）。不四舍五入、不向上放宽；判定条件为 `LineCumulative + qty <= LineLimit`。
- 容差为 `0` 时上限严格等于订单量；同一物料拆成多张采购单时，各行按各自订单量与快照容差独立累计，不合并。

| 订单量 | 发行容差 | 整数上限（算式） | 边界裁决 |
| --- | --- | --- | --- |
| 100 | 5% | 105（100×105/100） | 收 105 入账；再收 1 整行拒绝，超出量 1 |
| 101 | 5% | 106（101×105/100=10605/100） | 收 106 入账；收 107 拒绝，超出量 1 |
| 100 | 0% | 100（100×100/100） | 恰好 100 入账；收 1 拒绝，超出量 1 |

### 整行入账与整行拒绝字段

每次 `Receive` 从校验到裁决只保留一个终态：要么整行入账，要么整行拒绝；没有部分入账，也不生成差异案。

- 准入结果 `ReceiptResult`：`Accepted=true`、`Status="posted"`、`Quantity` 为本批数量、`Cumulative` 为入账后的本行累计、`Overage=0`、`Reason` 为空。
- 超限结果 `ReceiptResult`：`Accepted=false`、`Status="rejected"`、`Cumulative` 为拒绝时的台账累计（保持原值不变）、`Overage = (拒绝时累计 + 本次数量) - LineLimit`、`Reason` 记录完整计算式；累计台账与已入账数量均不改写。
- 拒绝明细 `Rejection`（`Rejections(lineID)` 按行返回）字段：`ReceiptKey`、`LineID`、`Quantity`、`Cumulative`（拒绝时累计）、`Overage`、`Reason`。接受记录不进入拒绝清单；同一收货键只落一条拒绝记录，重放不追加。

收货台场景（采购行 `PO-1`：订单 100、发行容差 5%、上限 105）的正确裁决流水：

| 收货键 | 数量 | 裁决 | 结果 `Cumulative` | `Overage` | 行累计台账 | 拒绝清单 |
| --- | --- | --- | --- | --- | --- | --- |
| `ARR-104` | 104 | 整行入账（104 ≤ 105） | 104 | 0 | 104 | 无 |
| `ARR-2` | 2 | 整行拒绝（104+2=106 > 105） | 104（原值） | 1 | 104 | 新增 `ARR-2`：qty=2、cum=104、overage=1 |
| `ARR-1` | 1 | 整行入账（104+1=105 = 上限） | 105 | 0 | 105 | 保留 `ARR-2` 一条 |

结论：该采购行真实入账数为 `105`。第二批 2 件被整行拒绝，其中超出硬顶的量是 `1`（`Overage=1`），系统不会把它拆成“入 1 拒 1”；第三批 1 件补齐到硬顶 105，累计不会倒回。

### 收货键幂等边界

- 收货键是**全局**幂等令牌，跨采购行共享同一命名空间。`Receive` 先按 `receiptKey` 查重：命中即返回首次 `ReceiptResult`，不重复累计、不改写首次的接受/拒绝结论、不新增拒绝记录；重放携带的新数量被忽略（首次 qty=10、重放 qty=50，仍返回 `Quantity=10`、`Cumulative=10`）。
- 首次结论无论 `posted` 还是 `rejected` 都登记进键注册表，可用 `ReceiptByKey(receiptKey)` 查询；被拒键重放返回完全相同的字段（如累计 0 时收 200、上限 105 → `Overage=95`，重放 qty=1 仍为 `Overage=95`，拒绝清单仍只有 1 条）。
- 同一收货键发到不同行，返回首次提交所归属行的结果（先到先得），不向第二行累计；例如键 `R-shared` 先在 `L-1` 收 10 入账，再在 `L-2` 收 20，返回仍是 `LineID=L-1, Quantity=10, Cumulative=10`，`L-2` 累计为 0。
- 参数与状态错误不登记键：空键返回 `ErrReceiptKeyEmpty`，数量非正返回 `ErrInvalidQuantity`，行不存在返回 `ErrLineNotFound`；关闭行后用新键收货返回 `ErrLineClosed`，`CloseLine` 重复调用幂等。但已登记键的重放优先返回首次终态——即使该行随后关闭，或状态经 `Snapshot/Restore` 恢复。
- 退货与红冲不直接改写已入账累计，退货数量需另账登记；本门控只收口采购收货的整行裁决与累计台账。

### 快照恢复与并发收口

- `Snapshot()` 导出 JSON 信封（`version=1`）：每行的 `OrderQty / TolerancePct / Received / Closed`、全局默认容差、全部收货键的首次 `ReceiptResult`、按行拒绝清单。累计台账与收货键结果一起导出。
- 快照时对每行获取行级串行锁并按行 ID 固定顺序加锁，再复制全局键注册表；任何时刻都不会导出“累计已增加、收货结果未登记”的半行状态。
- `Restore(data)` 整体重建行台账、容差快照、关闭状态与键注册表；恢复后 `LineCumulative`、`ToleranceSnapshot`、`LineClosed`、`Rejections`、`ReceiptByKey` 与导出前一致，恢复后的重复提交仍返回首次结论。
- 同一行的并发收货共用同一把行级锁，校验、入账、拒绝在同一临界区内串行裁决，任何时刻累计不超过硬顶。验收场景：10 个并发各收 15（行 100@5%，上限 105），恰好 7 笔入账（合计 105）、3 笔整行拒绝（每笔 `Overage=15`，超出量合计 45）；不同行使用各自行锁，可并行裁决。`go test -race ./...` 与并发+快照压力测试均无数据竞争。

### 复核与测试命令

```bash
go test ./...          # 运行 tests/ 接口验收套件与根包对账测试
go test -race ./...    # 竞态检测（含并发收货与快照压力）
go test -v ./tests/    # 查看 15 项接口验收明细
```

收货台复核顺序：先用 `LineLimit(lineID)` 核对整数准入上限，再用 `LineCumulative(lineID)` 核对真实台账，然后用 `Rejections(lineID)` 核对每笔超限整行拒绝的 `Quantity/Cumulative/Overage`，最后用 `ReceiptByKey(receiptKey)` 核对每个到货键的首次终态；对疑似重复提交，原样重放同一收货键应得到与首次完全一致的结果。
