# batch55-go-app-procure-10

## 题面

内审在采购部翻出两个档案袋：第一个袋里少了一份质保声明，准入案却已经显示合格准备激活；第二个袋的银行账户与库里一家老供应商完全相同，系统里同时存在两条活跃档案。往下追还有第三件事：一家供应商上季度激活后，质量体系证书早已过期，状态仍是活跃，直到审计抽到才被发现。问题落在模块 `gsb/batch55-go-app-procure-10` 的文件 `procure_supplier_onboarding.go`，包名 `task`，核心类型 `ProcureSupplierOnboarding`。登记、资质提交、逐项校验、补件、重复主体复核、激活与到期巡检要落在同一条链上。关键方法签名：
NewProcureSupplierOnboarding(cfg OnboardingConfig) *ProcureSupplierOnboarding
Config() OnboardingConfig
SetNow(now time.Time)
Register(reg SupplierRegistration) (OnboardingCase, error)
SubmitQualification(supplierID, itemCode, docID string, validUntil time.Time) (OnboardingCase, error)
Validate(supplierID string) (OnboardingCase, error)
ResolveDuplicate(supplierID, decision string) (OnboardingCase, error)
Activate(supplierID string) (Supplier, error)
Suspend(supplierID, reason string) (Supplier, error)
SweepExpired(now time.Time) (int, error)
CaseState(supplierID string) (OnboardingCase, bool)
SupplierState(supplierID string) (Supplier, bool)
Qualifications(supplierID string) []Qualification
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 登记校验标识、名称、品类、法定主体与银行账户，品类不在资质清单配置中返回 ErrCategoryUnknown，同标识重复登记返回 ErrSupplierExists；准入案进入筛查中，供应商为潜在。
2. 登记时按法定主体标识或银行账户与现有供应商比对，命中任一项进入重复主体复核并记为待裁决；命中法定主体记 legal_entity，命中银行账户记 bank_account，银行账户相同但法定主体不同也按复核处理；未命中的准入案直接进入筛查中。
3. 复核决定取 keep 或 reject：通过放回筛查中，拒绝则置为已拒绝，后续激活返回 ErrCaseRejected；复核未裁决前调用逐项校验或激活返回 ErrDuplicateReview，重复裁决返回 ErrInvalidDecision。
4. 提交资质按品类必需项校验，未知资质项返回 ErrUnknownQualification；同一资质项重复提交同一凭证返回原记录且不加补件次数，新凭证替换并记录时刻。
5. 逐项校验要求每个必需项存在且在有效期内，任一缺失或过期则停在待补件并累加一次补件；补件次数达到上限后仍缺，准入案转为已拒绝。
6. 全部必需资质有效时准入案转已合格并记录合格时刻；校验只判定准入案，不改状态。
7. 激活要求准入案已合格，并在激活提交内重新校验全部资质有效，任一过期即退回待补件并返回 ErrNotQualified；已暂停供应商重新激活必须重走全部校验，不能沿用暂停前结论；重复主体复核未裁决返回 ErrDuplicateReview。
8. 激活成功后供应商转活跃并记录时刻；激活与资质校验在同一提交完成，不允许先置活跃再补校验。
9. 巡检按传入时刻检查活跃供应商的必需资质，任一项过期即转暂停并记录原因，返回暂停数量。
10. 暂停只作用于活跃供应商，状态不符返回 ErrSupplierState；原因与时刻保留在记录上。
11. 查询准入案与供应商返回副本，资质列表按编码稳定排序；查询不改状态。
12. 快照保存准入案、资质、重复复核、供应商状态与补件计数，恢复后复核裁决与补件数不变；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
硬约束：资质替换、补件计数、校验、复核裁决与激活在同一临界区完成，并发激活只能一个成功；任一必需资质过期即失活，激活提交必须重新校验；补件重提最多三次，重复主体未裁决不得激活；快照恢复要么全成要么全不成。交付一份准入清单：每个供应商一行，写清品类、缺失或过期资质、补件次数、重复复核结论与当前状态。清单解释不了某条档案为何停在待补件，就说明校验还在看旧资质。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-procure-10`，包名 `task`，源码文件 `procure_supplier_onboarding.go`，测试位于 `tests/test_procure_supplier_onboarding_test.go`。只使用标准库。
