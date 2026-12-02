# batch55-go-app-success-07 / success_auto_renewal_notice

模块路径：`gsb/batch55-go-app-success-07`
包名：`task`
实现文件：`success_auto_renewal_notice.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-success-07` 导入实现）

## 题面

财务对账会上，两份续约扣款单被并排摊开：一份合同在退出截止后提交了退出申请，本期仍然被扣款，客户要求退回；另一份合同的涨价通知晚发了一周，续约却按新价执行；还有同一合同同一周期出现两份预告，退出请求重复提交后留下两条记录。业务同学翻出合同条款，发现通知、退出和计费三段时间并没有用同一把尺子。财务把时间线按通知期、退出窗口和续约执行三段切开，要求每段都有明确边界。问题落在模块 gsb/batch55-go-app-success-07 的 success_auto_renewal_notice.go，包名 task，类型 SuccessAutoRenewalNotice。关键方法签名如下：

AddContract(c RenewalContract) error
Contract(contractID string) (RenewalContract, bool)
ScheduleNotice(contractID, cycle string, newPriceCents int64, disclose bool, at time.Time) (RenewalNotice, error)
SendNotice(contractID, cycle string, at time.Time) error
SubmitOptOut(contractID, cycle string, at time.Time) (OptOutRequest, error)
DeferOptOut(contractID, cycle string) (OptOutRequest, error)
Renew(contractID, cycle string, at time.Time) (RenewalResult, error)
ExplainPrice(contractID, cycle string) (PriceExplanation, error)
Result(contractID, cycle string) (string, error)
Notice(contractID, cycle string) (RenewalNotice, bool)
OptOut(contractID, cycle string) (OptOutRequest, bool)
OptOuts() []OptOutRequest

需要修好的行为：
1. 通知期为续约前六十天，退出截止为续约前三十天，预告签发时刻与截止时刻都从续约时刻倒推。
2. 每合同每周期只生成一份预告，重复生成返回拒绝；预告记录原价、新价、实际披露价与披露标记；预告签发后即锁定本周期价格与截止，后续价格修订不再回写。
3. 涨价必须在预告中披露；未披露时实际披露价仍取原价，续约按原价执行，并在价格说明里标注未披露。
4. 发送预告后才开放退出窗口，未发送前提交退出返回拒绝，也不能直接进入续约；发送记录保留发送时刻与窗口开放标记。
5. 截止前提交退出生效，本期不续约、不计费，下一周期仍按正常规则续约。
6. 截止及以后提交退出转下一周期，本期照常续约，下一周期不续约。
7. 同一合同同一周期重复提交退出返回同一条记录，不新增第二条，也不覆盖首次提交时刻。
8. 续约只能在退出窗口关闭后执行，提前执行返回拒绝；重复执行返回同一结果，不重复计费，后续调用只能读回原结果与原始扣费金额。
9. 价格下调不需要额外披露，按新价续约，价格说明不标注未披露。
10. 合同中途变更只影响下一周期预告，本期的预告内容、退出窗口与截止时刻保持不变。
11. 客户合并后预告仍按合同归属，不随客户合并迁移，也不重新签发或关闭退出窗口。
12. 时区差异下通知期与退出截止按合同约定时区的当地日历计算，跨时区不改变绝对截止时刻。

硬性约束：通知期六十天和退出截止三十天是硬边界；每合同每周期一份预告是硬上限；价格变更必须写入预告，未披露的涨价只能按原价续约；退出提交与续约执行争同一窗口锁，同一合同同一周期的续约与退出必须串行裁决，并发时只能产生一种一致结果；同一合同同一周期的退出记录按幂等处理。快照导出要能恢复合同、预告、退出请求与续约结果，恢复后保留原截止时刻与价格披露标记。交付时给出预告样本、退出请求处理和续约计费说明三份材料。

## 运行方式

```bash
go test ./...
```
