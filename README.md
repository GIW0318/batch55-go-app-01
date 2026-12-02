# batch55-go-app-support-01

模块路径：`gsb/batch55-go-app-support-01`；包名：`task`；核心文件：`support_sla_timer.go`。

## 题面

周一上午，客服中心的值班表上摞着十七张超时工单：客户明明在等回复，系统却显示还有大半天余量；另一些工单只是短暂等待客户回复，几次暂停之后截止时刻却被一路推到下周。复盘发现，计时把午休和周末都算进去了，等待客户的暂停区间被重复扣减，累计暂停额度用完后也没有恢复计时，最要命的是到点时并发触发了两条升级记录。问题落在模块 gsb/batch55-go-app-support-01 的 support_sla_timer.go，类型 SupportSlaTimer，包名 task。口径评审要求把工作时段、暂停扣减、额度上限与到点升级四件事分别落到计时器上，而不是等报表出来再手工修正。

计时以工作时段为底。SlaPolicy 里的 Windows 按星期与分钟描述每天的工作窗口，窗口之外不计时；Target 是目标工作时长。PauseInterval 保存暂停的绝对起止时刻与计入扣减的时长，PauseQuota 是整张工单固定的累计暂停额度，MaxPausePerInterval 限制单次暂停的计入上限，MaxPauseIntervals 限制暂停区间条数。入口包括 NewSupportSlaTimer(ticketID string, policy SlaPolicy) *SupportSlaTimer、Start(at time.Time) error、Pause(at time.Time, reason string) (PauseInterval, error)、Resume(at time.Time, forced bool) (PauseInterval, error)、Elapsed(now time.Time) (time.Duration, error)、Deadline() (time.Time, error)、TriggerEscalation(now time.Time) (EscalationRecord, error)、State() SlaState、PauseHistory() []PauseInterval、PauseQuotaUsed() time.Duration、TransferTo(team string, at time.Time) error、Snapshot() ([]byte, error)、Restore([]byte) error。

具体行为：

1. 启动后按工作窗口累计已消耗时长；工作窗口之外的时间不计入 Elapsed。
2. 暂停期间不消耗目标时长，暂停区间按绝对时刻记录，起止必须落在同一条时间线上，不能与已有暂停重叠。
3. 单次暂停计入扣减的时长不超过 MaxPausePerInterval，超出部分仍然暂停但不扣额度。
4. 累计扣减不得超过 PauseQuota；额度在暂停途中用尽时，计时器自动恢复计时，当前暂停区间以额度用尽的时刻结束。
5. Resume 结束当前暂停并返回该暂停区间；强制恢复同样要保留历史暂停，不得删除或覆盖已有区间。
6. 暂停区间条数超过 MaxPauseIntervals 后拒绝新的暂停。
7. Deadline 从未消耗的目标时长反推，跨工作窗口、跨周末时按日历顺延，已计入的暂停会等量延长截止时刻。
8. 已消耗时长达到 Target 后状态转为已达标或已违约；TriggerEscalation 只能在到点后调用，提前调用拒绝。
9. 升级只允许触发一次；并发调用时只有一个调用成功，其余返回已触发，升级记录只保留一条。
10. 转派只改变工单归属团队，计时归属、已消耗时长与当前暂停延续不变；转派不重置历史。
11. Snapshot 记录工作时段策略、启动时刻、暂停历史、额度用量与升级记录；Restore 后继续计时，结果与未中断时一致。

硬约束：同一工单的 Pause、Resume、TriggerEscalation 必须串行生效，升级记录的写入与状态迁移在同一临界区内完成；暂停区间按绝对时刻保存且互不重叠，累计额度为固定值，不能因重启或转派而回涨；工作时段外不计时，到点的升级只产生一条；所有区间端点按同一时区换算后再比较。

先交 SlaTimer 的可运行实现；随附一份工作日历与暂停扣减口径，说明每一次扣减落在哪个窗口；最后用重启前后的两份对账记录证明额度与升级记录没有回涨。暂停一小时再恢复时，已消耗时间不含暂停区间；累计额度用尽后计时自动恢复；八路并发同时到点只留下一条升级记录。

## 运行

在 WSL Ubuntu 或任意安装了 Go 1.23 的环境中执行：

```bash
go test ./... -count=1
```

模块路径与导入路径均为 `gsb/batch55-go-app-support-01`，测试文件位于 `tests/test_support_sla_timer_test.go`。
