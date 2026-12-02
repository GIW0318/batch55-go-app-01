# batch55-go-app-success-01

模块路径：`gsb/batch55-go-app-success-01`；包名：`task`；核心文件：`success_health_snapshot.go`。

## 题面

续约季的客户成功例会上，运营把同一账户连续三天的健康分投在大屏上：周二只有两个分项有数据，总分却被按零分算成三十多；周三迟到的使用数据一进来，历史快照跟着变了；周四调整权重后，回看旧快照的分数也和当时对不上。续约团队拿着三张表问：到底哪一版分数是当时对外承诺的那一版。问题落在模块 gsb/batch55-go-app-success-01 的 success_health_snapshot.go，类型 SuccessHealthSnapshot，包名 task。

健康分由使用、支持、账单、互动、满意度五个分项加权合成。每个分项的证据带来源、数值、采集时刻与过期时刻；快照记录账户、日期、总分、参与分项、被排除分项与权重版本。入口包括 NewSuccessHealthSnapshot() *SuccessHealthSnapshot、SetWeights(version string, weights map[ComponentName]float64) error、ResolveWeights(version string) (WeightSet, error)、CollectComponent(accountID string, evidence ComponentEvidence) error、EvidenceFor(accountID string, component ComponentName) (ComponentEvidence, error)、Score(accountID, date string, now time.Time) (float64, error)、ExplainScore(accountID, date string, now time.Time) (ScoreExplanation, error)、PublishSnapshot(accountID, date string, now time.Time) (*HealthSnapshot, error)、SupersedeSnapshot(accountID, date, newDate string) error、Snapshot(accountID, date string) (*HealthSnapshot, error)、Trend(accountID string, dates []string) ([]HealthSnapshot, error)、AccountState(accountID string) (AccountHealth, error)、MergeAccounts(fromAccountID, toAccountID string) error、Dump() ([]byte, error)、Load([]byte) error。

具体行为：

1. 总分只在有效分项上做加权；缺失分项先剔除，再按剩余权重重新归一，绝不能把缺失当成零分。
2. 过期分项不参与合成，发布时被排除并记录在快照的排除清单里；至少三个有效分项才允许发布。
3. 权重版本固定，单个分项权重不得超过四成，全套权重之和必须为一；不满足的权重版本拒绝登记。
4. 每个账户每日只发布一个快照，同日重复发布拒绝；快照里保存当次参与分项、权重与权重版本。总分七十五及以上为正常，五十及以上为观察，其余为风险。
5. 迟到数据只进入下一日快照，已发布快照不回写；查询历史时必须返回发布时的分数与分项。
6. 权重调整只影响此后新建的快照，已发布快照保留原权重版本与当时的分项贡献。
7. 账户合并时历史快照仍按原账户保留，合并后的新快照使用合并后账户，不能把历史记录改挂到新账户。
8. SupersedeSnapshot 只能由次日快照替代前一日快照，替代关系单向记录；不允许原地改写已发布快照，也不允许跨日替代。
9. ExplainScore 列出参与分项、被排除分项与权重版本；总分与参与分项的加权结果一致，被排除分项不得混入。
10. Trend 只读已发布快照，按日期升序返回；请求里出现未发布的日期时返回明确错误。
11. Dump 保存权重版本、分项证据与已发布快照；Load 后同日重复发布仍被拒绝，历史快照的分数与状态不变。

硬约束：至少三个有效分项才发布；单分项权重不超过四成；每账户每日只发布一个快照；过期分项不参与合成。同一账户同一天的并发发布只能有一个成功，分数与分项写入在同一临界区内完成；发布后的快照不可改写，只能由次日快照登记替代关系。

只有两个有效分项时不发布并返回分项不足；某分项过期后总分按剩余权重重归一；已发布快照之后到达的迟到数据不改变历史，次日快照使用新值。续约团队回看历史时，只认发布当时的分数与权重版本。请交付健康分实现、重归一与权重版本说明，并附一张迟到数据进入次日快照的前后对照。

## 运行

在 WSL Ubuntu 或任意安装了 Go 1.23 的环境中执行：

```bash
go test ./... -count=1
```

模块路径与导入路径均为 `gsb/batch55-go-app-success-01`，测试文件位于 `tests/test_success_health_snapshot_test.go`。
