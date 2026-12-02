# batch55-go-app-privacy-01

模块路径：`gsb/batch55-go-app-privacy-01`；包名：`task`；核心文件：`privacy_dsar_package.go`。

## 题面

季度合规评审会上，隐私办公室把一份数据主体访问请求的交付包投在屏幕上：三个副本里两个返回了数据，一个查询超时，交付包却把超时副本当成零条数据，覆盖清单上还勾了已覆盖；另一份请求里，某个副本既没有回执也没有登记缺口，包照样被封存；下载链接被转发给同事后还能再次打开。评审组要求把覆盖、缺口、封存与凭据串成一条可复述的链路。问题落在模块 gsb/batch55-go-app-privacy-01 的 privacy_dsar_package.go，类型 PrivacyDsarPackage，包名 task。

一个请求先完成身份核验，再展开副本范围并进入收集。副本台账记录系统、地域与状态；副本回执区分命中与明确无数据；超时副本必须单独登记缺口，缺口也是一种结论。请求进度汇总命中数、无数据数、缺口数与仍无结论的副本数。入口包括 NewPrivacyDsarPackage() *PrivacyDsarPackage、OpenRequest(reqID, subjectID string) error、RegisterReplica(reqID, replicaID, system, region string) error、ExpandScope(reqID string) error、BeginCollection(reqID string) error、SubmitReceipt(reqID, replicaID string, receipt ReplicaReceipt) error、MarkTimeout(reqID, replicaID string) error、RegisterGap(reqID, replicaID, reason string) error、SealPackage(reqID string, at time.Time) (*DeliveryPackage, error)、IssueCredential(reqID string, ttl time.Duration, now time.Time) (*DownloadCredential, error)、RedeemDownload(token string, now time.Time) (*DeliveryPackage, error)、RequestProgress(reqID string) (RequestProgress, error)、PackageForRequest(reqID string) (*DeliveryPackage, error)、Snapshot() ([]byte, error)、Restore([]byte) error。

具体行为：

1. 请求按已核验、范围展开、收集中、待封存、已交付推进；同一请求重复登记已存在的副本要拒绝，副本标识在请求内唯一。
2. 命中回执必须带条目并记为命中；明确无数据必须是空条目并记为无数据，不能被算成缺口。
3. 超时副本先标记超时，只有超时副本才能登记缺口；登记后该副本在覆盖清单上算有结论。
4. 所有已登记副本都有结论时请求进入待封存；仍有副本处于待查询或已超时但未登记缺口时，封存必须被拒绝。
5. 封存被拒时错误要列出缺结论的副本标识，便于逐副本追问。
6. 封存包携带覆盖清单与缺口清单；命中条目按副本来源去重，同一副本内相同条目只留一份，不同副本各自保留。
7. 交付包封存后不可修改；对外读取条目返回副本，调用方改写返回的切片不得影响已封存内容。
8. 同一请求只能封存一个交付包，重复封存拒绝；封存操作在并发下只能有一个成功。
9. 下载凭据只对已封存包签发，凭据一次性使用，第二次核销返回已使用；凭据到期后核销返回已过期，包保持封存。
10. 核销成功后包与请求进入已交付；未封存、凭据不存在或过期都不能放出内容。
11. Snapshot 保存请求、副本状态、回执条目、缺口与已封存包；Restore 后副本结论与封存门禁保持，未完成收集可以继续。

硬约束：每个登记副本必须有结论，命中、明确无数据与已登记缺口三者都算结论，只有既无回执也未登记缺口的副本才阻止封存；同一请求的封存、签发与核销必须互斥推进，不能出现两个交付包或两次核销成功；交付包封存后条目与缺口清单不可改写；下载凭据一次性且到期失效。

评审组会按副本逐个核对：超时未登记缺口必须拒绝封存并点名；登记缺口后封存包要同时列命中与缺口；明确无数据不得混入缺口；同一凭据第二次核销必须失效。请提交实现、判定说明和一次并发封存记录。

## 运行

在 WSL Ubuntu 或任意安装了 Go 1.23 的环境中执行：

```bash
go test ./... -count=1
```

模块路径与导入路径均为 `gsb/batch55-go-app-privacy-01`，测试文件位于 `tests/test_privacy_dsar_package_test.go`。
