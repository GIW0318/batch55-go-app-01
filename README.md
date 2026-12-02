# batch55-go-app-crm-05

模块路径：`gsb/batch55-go-app-crm-05`
实现文件：`crm_contact_cluster.go`
包名：`task`
测试目录：`tests/`

## 题面

客服在整理同一客户的三个工单时发现，邮箱、手机号和社交账号分散挂在三份联系人档案上，系统却仍按最早创建的那份回信和发券；更麻烦的是，一条手机号上周已经验证失效，第二天的主档选举仍把它排在第一位，两位值班同学同时点了重选之后，簇里出现了两条主档记录。问题落在模块 `gsb/batch55-go-app-crm-05` 的文件 `crm_contact_cluster.go`，类型为 `CrmContactCluster`，需要把渠道验证、联系人归簇与主档选举重新对齐。

对外入口保持以下签名：`NewCrmContactCluster() *CrmContactCluster`、`CreateCluster(tenantID, clusterID string) error`、`RegisterContact(tenantID, contactID string) error`、`VerifyChannel(tenantID, contactID, kind, value string, at time.Time) error`、`ExpireChannel(tenantID, contactID, kind string) error`、`AttachContact(tenantID, clusterID, contactID string) error`、`Detach(tenantID, clusterID, contactID string) error`、`ElectPrimary(tenantID, clusterID string) (PrimaryElection, error)`、`LockCluster(tenantID, clusterID string) error`、`UnlockCluster(tenantID, clusterID string) error`、`ResolvePrimary(tenantID, clusterID string) (PrimaryElection, error)`。

要求的行为与边界如下：
1. 只有已验证渠道参与主档排序，未验证渠道不参与；渠道验证失效后状态转为已失效，立即退出下一次排序，但当前主档保持不动，直到下一次选举。
2. 主档按渠道优先级、验证时间、稳定标识依次裁决：优先级由高到低为邮箱、手机号、社交账号；同优先级时验证时间早者优先；验证时间也相同按联系人标识升序。
3. 一个簇同一时刻只有一个主档；重复选举若结果不变不追加记录，主档变化才追加一条选举记录。
4. 主档变化只切换簇对联系人的引用，备档与主档都留在成员清单里，历史选举记录只增不删。
5. 簇锁定期间禁止自动改选，锁定后即使最优渠道失效，重复选举仍返回原主档；解锁后才允许重新裁决。
6. 解除关联若撤下当前主档，主档引用立即清空并由下一次选举重新裁决；撤下备档不影响当前主档。
7. 同一簇的选举串行执行并读取当时的验证快照，多路同时选举只能产生一条主档记录，返回结果一致。
8. 单簇成员上限 50、单联系人渠道上限 2；超限的成员或渠道进入待复核清单，条目分别以 `cluster:<簇标识>:<联系人标识>` 和 `channel:<联系人标识>:<渠道种类>` 的格式记录，原簇成员与原渠道保持不变，不得静默丢弃。
9. 同一渠道值出现在两个租户时分别记账，一个租户的验证或失效不影响另一个租户的簇与主档。
10. 主档联系人注销后，注销当时不自动改选，备档在下一次选举中接替，历史引用保留。
11. 簇状态从单成员进入多成员，锁定时进入已锁定，解锁后按当前成员数回到单成员或多成员；归档联系人不从历史选举记录里删除。

硬约束有两类：一是并发与原子性，选举、锁定、解除关联必须在同一临界区内完成并基于当时的验证快照，任何并发选举不得出现两个主档；二是资源上限与历史保全，成员与渠道上限是硬边界，超限必须报错并进入待复核，历史选举记录和簇成员引用不可删除。第 9、10 条按上述口径处理，不得用先到先得、立即改选或跨租户共享来替代。

交付时给出可运行的 `go test ./...` 结果，并附一段说明，讲清渠道失效到下一次选举之间主档引用为何保持稳定、超限条目如何进入待复核。

## 运行方式

在本题目录下执行：

```bash
go test ./...
```

该命令运行 `tests/test_crm_contact_cluster_test.go` 中的全部用例。
