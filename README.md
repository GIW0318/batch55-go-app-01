# batch55-go-app-finance-01 / finance_revenue_recognition

模块路径：`gsb/batch55-go-app-finance-01`
包名：`task`
实现文件：`finance_revenue_recognition.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-finance-01` 导入实现）

## 题面

月结前最后一轮对账，财务把三张表并排摊开：同一份一千元合同拆成六百与四百两个履约义务，第一期已经确认三百；合同追加两百之后，系统把已确认的三百一起放进新计划重算，收入凭空多出一截，旧计划版本也被覆盖得查不到原值。另一张表里，三个义务按比例分摊后合计只有九百九十九元，尾差没有人接；还有一张调整单落在已关账期间，批准后却把上期确认记录改掉了。问题落在模块 gsb/batch55-go-app-finance-01 的 finance_revenue_recognition.go，包名 task，类型 FinanceRevenueRecognition，负责合同登记、履约义务、分摊计划版本、收入确认与调整单。关键方法签名保持如下：

NewFinanceRevenueRecognition() *FinanceRevenueRecognition
RegisterContract(contractID string, total int64) (Contract, error)
AddObligation(contractID, obligationID string, standalonePrice int64) (Obligation, error)
GeneratePlan(contractID string) (AllocationPlan, error)
ActivatePlan(contractID string) error
RegisterProgress(obligationID string, percent int) error
Recognize(obligationID, period string, amount int64) (RecognitionRecord, error)
ChangeContract(contractID string, delta int64) (AllocationPlan, error)
OpenPeriod(period string) error
ClosePeriod(period string) error
SubmitAdjustment(note AdjustmentNote) (AdjustmentNote, error)
ApproveAdjustment(noteID string) error
PostAdjustment(noteID string) (RecognitionRecord, error)
PlanVersions(contractID string) []int
RecordsForPeriod(period string) []RecognitionRecord

需要修好的行为：
1. 登记合同只接受正金额与唯一标识，空白返回 ErrInvalidContract，重复返回 ErrContractExists，非正金额返回 ErrInvalidAmount；履约义务必须挂到已登记合同，独立售价为正，重复义务返回 ErrObligationExists。
2. 首次分摊按各义务独立售价生成计划草稿，各义务金额合计恒等于合同金额；除不尽的尾差只能落到单个义务，尾差落到独立售价最大的义务，售价相同取标识靠前者，不能吞掉或凭空增加合同总额。
3. 计划激活后状态为生效，只有生效计划能用于确认收入；重复激活返回 ErrPlanState；计划版本一旦生成即不可改写，后续变化产生新版本。
4. 确认收入校验期间开放、金额为正、同一义务同一期间只确认一次；重复确认返回 ErrAlreadyRecognized，超过该义务未确认余额返回 ErrOverRecognize，已关账期间返回 ErrPeriodClosed。
5. 确认成功后累加该义务已确认金额并写入确认记录；确认额达到分摊额时义务转为已确认完毕，未达到时为履行中；登记履约进度只更新进度与履行状态，不直接生成确认记录。
6. 合同变更只重算未确认部分，已确认金额原样保留；新版本只对未确认余额按独立售价比例重新分摊，已确认部分保留在原义务下不参与重算，旧版本转被替代且只读；缩减后合同总额低于已确认合计时拒绝变更。
7. 变更产生的新计划立即生效，旧版本仍可按版本号查询原分摊；版本列表按升序返回，未知版本返回 ErrPlanNotFound。
8. 调整单提交时校验合同、义务与开放期间，重复单号返回 ErrAdjustmentExists；审批只接受待审单，入账只接受已批准单，状态不符返回 ErrAdjustmentState。
9. 调整单入账只在调整期间生成新的确认记录，不回写原确认记录，也不改变原记录的金额与期间；调整金额计入该义务已确认合计。
10. 按期间导出确认明细时按义务标识稳定排序，空期间返回空列表；同一义务同一期间的原确认与调整记录各自保留，便于审计追溯。
11. 履约进度从高百分比回退时按什么口径处理、合同变更同时新增与缩减义务时先分摊哪一侧，这两处要在实现中给出确定顺序，不能让合计漂移，也不能把已确认金额卷进重算。
12. 硬性约束：已确认金额不可回退，只能用调整单修正；各义务分摊合计恒等于合同金额；同一义务同一期间只确认一次；计划版本不可变，变更时冻结未确认余额快照；同一合同的确认、变更与调整入账必须按版本串行，导出期间明细不得看到半更新的确认账。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
