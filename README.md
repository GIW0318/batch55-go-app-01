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
