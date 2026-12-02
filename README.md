# batch55-go-app-success-03 / success_qbr_packet

- 模块路径：`gsb/batch55-go-app-success-03`
- 包名：`task`
- 源文件：`success_qbr_packet.go`
- 测试文件：`tests/test_success_qbr_packet_test.go`
- 类型名：`SuccessQbrPacket`

## 题面

季度业务回顾前一周，客户成功团队把两份 QBR 材料并排审阅：同一账户同一周期出现了两个已发布包，销售拿到的指标和客户成功手里的一份对不上；另一份包在截止时刻之后又补进了新指标，旧包内容被悄悄改写；还有一份修订包没有列出与上一版的差异，却被当成正式版本发给了客户。负责材料的同学翻出运行手册，发现冻结、发布、修订三个动作各自为政：有人先发布后补引用，有人把旧包直接覆盖，有人把归档当成删除。客户成功负责人要求把所有材料都收口到“一个周期一个当前包、每次变化都有差异清单”的口径上，否则下周的 QBR 会无法解释数据来源。请在模块 `gsb/batch55-go-app-success-03` 的 `success_qbr_packet.go` 中实现 `SuccessQbrPacket`，把数据截止、冻结发布与修订版本管住。对外入口：`NewSuccessQbrPacket() *SuccessQbrPacket`；`OpenPacket(packetID, accountID, cycle string) (*QBRPacket, error)`；`FreezeData(packetID string, cutoffAt, frozenAt int64) (*QBRPacket, error)`；`AddReference(packetID, refID, kind, name, version string, sourceAt int64) (*DataReference, error)`；`VerifyReferences(packetID string, now int64) error`；`PublishPacket(packetID string, now int64) (*QBRPacket, error)`；`RevisePacket(oldPacketID, newPacketID string, cutoffAt, frozenAt int64) (*QBRPacket, error)`；`SetDiff(packetID string, diffs []ReferenceDiff) error`；`Supersede(packetID string, now int64) error`。

需要做到：
1. 新建 QBR 包属于一个账户与一个周期，初始为草稿，版本从一开始；同一账户同一周期允许存在多个草稿，但只能有一个当前已发布包。
2. 冻结数据锁定截止时刻与冻结时刻；冻结后引用清单只能引用截止时刻之前的数据，晚于截止的引用直接拒绝，引用时刻与服务端时钟无关。
3. 引用只能加在已冻结的包上；包发布、转修订或归档后引用清单只读，新增引用一律拒绝，草稿状态也不允许提前挂引用。
4. 校验引用时要求清单非空、全部引用同一截止且状态未失效；未通过校验的包不得发布，校验失败后包停留在已冻结状态；引用文件被删除时校验失败，不得带着失效引用进入发布。
5. 发布必须在冻结后二十四小时内完成；超过窗口的发布请求被拒绝，包停留在已冻结状态，重新冻结不被允许。
6. 同一账户同一周期最多只有一个已发布包；已有发布包时，另一个包的首次发布请求被拒绝，必须通过修订与替代流程。
7. 修订包从已发布包生成，版本号加一，截止时刻必须晚于旧包，旧引用复制到新包；每个周期最多三个修订包，第四个修订请求直接拒绝。
8. 修订包必须显式设置与旧包的差异清单，并完成引用校验，缺差异清单不允许替代旧包；差异清单要能说明新增、移除与更新。
9. 替代成功后旧包转为已修订且只读，新修订包成为该周期唯一已发布包；差异查询返回两版之间的引用变化，来源解释给出每个引用的名称、版本、取数时刻与截止。
10. 归档只改变包状态、不删除记录；归档包不再作为当前发布包对外提供，但历史查询与来源解释仍可读，归档后不得再修订或新增引用。

冻结的是一份可追溯的数据引用快照；发布后旧版本只读保留，后到数据只能进入新的修订包。指标重算只作为新修订包的输入，不改已发布包的引用；账户合并后旧包仍归属原账户，新周期包才使用合并后的账户。

## 运行

```bash
go test ./...
```

仅使用 Go 标准库。
