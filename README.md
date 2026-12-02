# batch55-go-app-integration-06

- 模块路径：`gsb/batch55-go-app-integration-06`
- 包名：`task`
- 实现文件：`integration_bidirectional_sync.go`
- 测试目录：`tests/`

## 题面

<!-- prompt-start -->
接口契约评审会上，同一客户地址上午被下游改成新值、下午又被上游旧值盖回；另一条记录双方同时修改归属字段，系统没有挂起仍然继续同步，最终两边各留一半，客服看到的地址与账单地址对不上，对账组也说不清哪个值才是最终来源，评审组要求字段最终来源必须逐项落表，不接受只在日志里口头解释。请在模块 `gsb/batch55-go-app-integration-06` 的 `integration_bidirectional_sync.go` 实现 `IntegrationBidirectionalSync`。

接口：`NewIntegrationBidirectionalSync() *IntegrationBidirectionalSync`；`DeclareOwnership(string, string) error`；`ReviseOwnership(string, string, int) error`；`Ownership(string) (string, int, bool)`；`OwnershipVersion() int`；`Seed(string, map[string]string) error`；`ReceiveChange(ChangeRequest) (ChangeDecision, error)`；`PendingConflict(string) (ConflictView, bool)`；`ResolveConflict(string, string, string) (ChangeDecision, error)`；`Resume(string) error`；`RecordView(string) (RecordView, error)`；`FieldSource(string, string) (string, error)`。

行为：
1. 每个字段只允许一个归属方，重复声明不同归属方返回冲突；归属配置整体带版本，每次变更版本加一，查询能看到当前版本。
2. 未声明归属的字段收到变更返回未声明错误，既不建立候选也不落值，记录视图保持原样，记录中其他已声明字段不受影响。
3. 归属方基于当前版本提交直接应用，值、来源与版本一起推进，来源记录为归属方侧别；基准版本落后时返回版本过期，不覆盖当前值。
4. 非归属方单边修改只记候选，不改当前值，返回被归属覆盖；候选不进入记录视图的正式值，但可以查询到；候选保留提交时的基准版本，供后续裁决对照。
5. 双方基于同一版本修改归属字段时进入冲突队列，记录转为冲突并暂停同步，冲突保留双方值、侧别与基准版本。
6. 记录处于冲突暂停时，任何字段的新变更都被拒绝，直到裁决完成并显式恢复，期间不推进任何版本，记录视图保持冲突前的值。
7. 裁决只保留一侧，保留归属方或候选方都合法；裁决只应用一次，第二次返回已裁决且不改值、不改版本。
8. 裁决之后记录仍然暂停，必须显式恢复；冲突未裁决就恢复返回冲突未决，恢复之后记录回到一致状态。
9. 恢复后归属方的后续修改可以继续；同一字段反复来回覆盖必须被归属规则挡住，不能形成两头互盖的循环；归属方变更之后，原归属方的提交按非归属方处理。
10. 归属方把字段改为空值按正常修改处理，空值也推进版本；同步过程中归属配置被修改时，按变更发生时的归属版本判定。
11. 冲突裁决与恢复对同一记录串行执行，记录视图不得出现半更新；重复裁决与重复恢复返回明确结果。
12. 归属配置变更与在途变更并发时，旧版本提交按旧归属判定，新版本提交按新归属判定，不能把两次配置混用，在途变更不能因为配置换版而改写已接收的判定。

硬约束：每个字段只有一个归属方；冲突未裁决时该记录暂停同步；裁决结果只应用一次；归属配置按版本生效。并发修改同一记录时版本推进串行，来源与值必须同步更新，记录视图不得半更新。交付实现与状态说明，`go test ./...` 全部通过，不得改测试。
<!-- prompt-end -->

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

测试位于 `tests/test_integration_bidirectional_sync_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-integration-06"` 引用实现。
