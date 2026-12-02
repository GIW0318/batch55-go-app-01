# batch55-go-app-crm-09 / crm_annual_benefit

模块路径：`gsb/batch55-go-app-crm-09`
包名：`task`
实现文件：`crm_annual_benefit.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-crm-09` 导入实现）

## 题面

客服主管把三张工单并排放在桌上：同一位会员在一个年度里收到两份生日礼遇，仓库同一品项的可分配数却比礼遇单占用的还少；另一张工单说领取窗口已经结束一周，未领取的礼遇仍占着库存，谁也不敢动。问题落在模块 `gsb/batch55-go-app-crm-09` 的文件 `crm_annual_benefit.go`，包名 `task`，核心类型 `CrmAnnualBenefit`。关键方法签名如下：
NewCrmAnnualBenefit(cfg BenefitConfig) *CrmAnnualBenefit
Config() BenefitConfig
SetNow(now time.Time)
Generate(memberID string, year int) (*Grant, error)
SnapshotEligibility(memberID string, year int, birthday time.Time) (Eligibility, error)
IssueVoucher(grantID, itemID string) (*Voucher, error)
Claim(voucherID string) error
RevokeVoucher(voucherID string) error
ExpireWindow(grantID string) ([]string, error)
ReclaimStock(grantID, itemID string, qty int) (int, error)
Grant(grantID string) (Grant, bool)
Voucher(voucherID string) (Voucher, bool)
Bucket(itemID string) (StockBucket, bool)
Ledger() []StockEntry
GrantCount(memberID string, year int) int

需要做到的行为：
1. Generate 以会员与年度为唯一键，同一会员同一年度重复调用返回原发放单，不新建第二条；新单状态为已生成，截止时刻为生成时刻加配置窗口。
2. SnapshotEligibility 记录会员年度资格快照并把发放单推进到可领取；生日落在闰年二月二十九日或年度切换前后的会员，按归属年度唯一口径归档，不得在相邻两个年度重复生成。
3. IssueVoucher 只接受可领取发放单和单内品项，从可分配桶占用一件生成已签发凭证；单会员凭证数达到上限时返回 ErrVoucherLimit，且不占库存；品项不在单内返回 ErrItemNotGranted，库存不足返回 ErrStockExhausted。
4. Claim 只接受已签发凭证，核销后占用转已核销、凭证置为已核销并记录核销时刻；同一凭证再次核销返回 ErrVoucherClaimed，已核销记录不回退。
5. RevokeVoucher 只撤销未核销凭证，把占用退回可分配桶并记一条回收流水；已核销凭证撤销返回 ErrVoucherClaimed。
6. ExpireWindow 只在窗口结束后执行，把全部未核销凭证置为已作废、占用统一退回可分配桶并逐张记账，发放单结束；窗口未结束调用返回 ErrWindowOpen。
7. 窗口到期回收幂等，重复调用不再产生新的作废凭证或库存流水，桶上的回收计数不重复累加。
8. ReclaimStock 按品项回收指定数量的占用库存，回收数不超过当前占用，退回可分配桶并记账，不得把桶直接清零。
9. 任一时刻同一品项满足可分配加已占用加已核销等于期初总库存，回收计数单列累计；Ledger 按发生顺序给出每笔占用、核销、撤销与到期回收。
10. 会员在领取窗口内注销后又恢复的，沿用原发放单与原凭证状态，不重新签发，也不把已作废凭证恢复成可领取；撤销后的凭证再次核销返回 ErrVoucherVoided。
11. 同一品项多张凭证并发核销时，库存按凭证占用先后逐张落账，桶上已核销数只增不减，不得出现一张凭证的占用被另一张重复吃掉的顺序错乱。

硬约束：发放单唯一键为会员与年度，凭证核销全局唯一，窗口结束的未核销库存统一回收且必须记账，撤销只影响未核销凭证、不追溯已核销记录；同一会员年度的生成串行执行，同一凭证并发只允许一次成功；单会员凭证数上限与单品项库存上限都是硬顶。交付前请把按品项汇总的库存账和按凭证列出的状态表对一遍：可分配、已占用、已核销、已回收四栏要与凭证状态逐条对得上。库存账、凭证状态表与发放单三份材料还要能互相解释，任何一张凭证都能说清它占用过哪件库存、最后去了哪里；账对不上，就说明回收或撤销仍在直接清数。

## 运行方式

```bash
go test ./...
```
