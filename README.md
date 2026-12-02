# 产品试用的起算、延长、转付费与到期冷却

## 模块

模块路径 `gsb/batch55-go-app-growth-05`，包名 `task`，实现文件 `growth_trial_conversion.go`，核心类型 `GrowthTrialConversion`。

## 题面

增长运营的周报上，试用转化率突然掉了一半，客服同时收到两类投诉：一位客户注册当天就算试用开始，可他两天后才第一次打开编辑器；另一位客户在试用中升级付费，剩余天数被告知清零，续费周期从升级当天重新起算。还有一批到期账户在冷却期内重新申请试用，系统直接放行。请在模块 `gsb/batch55-go-app-growth-05` 的 `growth_trial_conversion.go` 中实现 `GrowthTrialConversion`，把起算、延长、转付费与到期冷却拆开。客服要求逐单说明试用从哪一刻起算、延长了几次、转付费折算了几天，以及冷却期何时结束。

公开入口如下：`NewGrowthTrialConversion() *GrowthTrialConversion`、`RegisterAccount(accountID, timezone string, registeredAt time.Time) error`、`RecordQualifiedUse(accountID string, at time.Time) error`、`StartTrial(accountID string, at time.Time) (*Trial, error)`、`Extend(accountID string, days int, at time.Time) error`、`QuoteRemaining(accountID string, at time.Time) (int, error)`、`Convert(accountID, plan string, at time.Time) (*Conversion, error)`、`Expire(accountID string, at time.Time) error`、`Status(accountID string) (TrialStatus, error)`、`ReadOnly(accountID string) (bool, error)`、`Trial(accountID string) (*Trial, error)`、`Extensions(accountID string) ([]Extension, error)`、`CooldownUntil(accountID string) (time.Time, error)`、`SnapshotTrial(accountID string) ([]byte, error)`、`RestoreTrial(data []byte) error`。

1. 注册只建立账户与时区，不启动试用；没有首个合格使用记录时，启动试用一律拒绝。
2. 试用从首个合格使用时刻起算，基础 14 天；到期时刻为起算日所在自然日加 13 天的账户时区 23:59:59，起算时刻早于注册时刻时以合格使用为准，不补算注册到今天的天数。
3. 后续合格使用不移动起点；启动试用时传入的时刻晚于首个合格使用，也仍以首个合格使用为准。
4. 延长只叠加到期日，不重置起点；每次最多 14 天，最多两次，合计不超过 14 天。
5. 超过次数或单次天数的延长请求只拒绝当次，已有到期日不变。
6. 剩余天数按账户时区的自然日折算，起算当天计为一天；转付费时把剩余天数写入付费周期，不折现、不退现。
7. 转付费立即结束试用，试用状态转已转付费，延期与再次启动都被拒绝；转付费与到期争同一终态，先到者生效，后者拒绝。
8. 到期前调用到期操作拒绝；到期后进入冷却，冷却期为到期日起 180 天，到期操作只推进一次，重复到期不重复延长冷却。
9. 冷却期内再次申请试用返回拒绝，账户数据保留但只读；冷却结束后才允许新的试用判定。
10. 账户合并时试用起点取合并双方较早者，剩余天数不叠加。
11. 试用中降级不重置起点，只影响到期后的版本，不延长当前试用。
12. 跨时区判定以账户登记时区为准，到期时刻不早于起点加 13 个自然日的当日 23:59:59。

硬约束：基础试用 14 天，延长最多两次合计 14 天，冷却 180 天，三者都是硬边界。转付费与到期对同一账户只能有一个终局，失败方整次拒绝且不改动试用记录；剩余天数按日折算且不退现。同一账户的启动、延长、转付费与到期串行执行，查询试用视图时不得看到只写了一半的延期链；快照导出后再恢复，起点、到期、延期链与折算记录必须与导出时一致。任何一次折算失败都要回滚，不能出现试用已结束而付费周期未登记的半态，转付费折算记录与试用终态同账写入。

状态转移说明里要画出起算、延长、转付费、到期与冷却五段，并附一笔转付费的折算样例；运营还要求把账户合并与降级这两种边界写进同一份说明。

## 运行方式

```bash
cd batch55-go-app-growth-05
go test ./... -count=1
```
