# batch55-go-app-procure-01

模块路径：`gsb/batch55-go-app-procure-01`；包名：`task`；核心文件：`procure_requisition_converter.go`。

## 题面

采购共享中心把请购行与采购单行并排打印出来：一行只批了十件，两张采购单加起来却转了十二件；同一张转换单被重提三次，系统又生出三张新单；另有一张已经关闭的行，剩余数量仍待在待转清单里。财务把这三张纸订在一起，要求把每行的数量账、转换键与供应商归属讲清楚。值班同学翻遍转换记录，发现每张单都自称成功，却没有一张能说清消耗的是哪一段剩余量。问题落在模块 gsb/batch55-go-app-procure-01 的 procure_requisition_converter.go，类型 ProcureRequisitionConverter，包名 task。

请购单从草稿进入提交与批准，行上分别记录获批数量与已转数量。转换请求给出供应商、转换键与本次要转的行和数量；转换键由请购单、行与本次数量派生。入口包括 NewProcureRequisitionConverter() *ProcureRequisitionConverter、CreateRequisition(id string) (*Requisition, error)、AddLine(reqID, lineID, item string, qty int) error、Submit(reqID string) error、Approve(reqID string) error、SetApprovedQty(reqID, lineID string, qty int) error、ConversionKey(reqID string, lines []LineQty) (string, error)、Convert(reqID, supplier, key string, lines []LineQty) (*PurchaseOrder, error)、Remaining(reqID, lineID string) (int, error)、LineState(reqID, lineID string) (LineState, error)、CloseLine(reqID, lineID string) error、Requisition(reqID string) (*Requisition, error)、Snapshot() ([]byte, error)、Restore([]byte) error。

具体行为：

1. 请购单状态按草稿、已提交、已批准、部分转换、已转换推进；未批准的请购单不能转换。
2. 每行分别维护获批数量与已转数量，转换只消耗剩余量；任何时刻累计已转不得超过该行获批数量。
3. 部分转换可以生成多张采购单，每张采购单只属于一个供应商；行随已转数量进入部分转换或已转换。
4. 转换键保持稳定：同一请购单、同一行集合与同一数量重复求键得到相同结果，数量变化则键变化；求键只做派生，不校验审批与行状态，这些校验在提交转换时进行。
5. 同一转换键重复提交必须返回首次生成的采购单，数量、剩余量与转换记录都不再增加。
6. 用旧转换键携带不同的行或数量提交时拒绝，不能借已有键再消耗一次额度。
7. 单次转换最多两百行，超过拒绝；同一行在一次转换里出现两次也拒绝，不能把同一行拆成两笔叠加。
8. 已关闭的行不能再转换，关闭状态先于剩余量判定；任何未关闭行都可以关闭，关闭后行状态为已关闭，不删除该行历史，也不回退已转数量。
9. 审批后只能调低获批数量，调整值不得低于该行已转数量；调高获批数量一律拒绝。
10. 剩余可转数量按行独立计算；查询不存在的请购单或行返回明确错误，不能返回零掩盖问题。
11. Snapshot 保存请购单、行数量账、采购单、转换记录与单号序列；Restore 后剩余量与转换键幂等关系保持不变。

硬约束：同一请购单的转换写账必须原子完成，行数量、请购单状态与转换记录一次落定，不能出现单据已建而数量未扣的中间态；同一转换键的并发重提只允许一张采购单生效；单次转换行数硬顶两百，超限拒绝而不是静默丢弃；一张采购单只能绑定一个供应商，供应商不能在生成后被改写。

采购共享中心最终按行复算：获批十件先转四件，剩余六件；再转六件后行为已转换；同一转换键重提仍返回原单；剩余六件时尝试转七件必须被拒绝，行状态不变。请给出转换实现、按行数量账说明，并附并发重提的两次结果。

## 运行

在 WSL Ubuntu 或任意安装了 Go 1.23 的环境中执行：

```bash
go test ./... -count=1
```

模块路径与导入路径均为 `gsb/batch55-go-app-procure-01`，测试文件位于 `tests/test_procure_requisition_converter_test.go`。
