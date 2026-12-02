# batch55-go-app-integration-10

## 题面

升级发布后的第二天，数据对账发现少了一天体：源端做过一次重置，增量任务仍拿着旧游标往前推，重置前后的变更整段漏掉；运维改用手工全量，重建还没跑完，追平任务已经把新游标写回去，重复的商品又被应用了两次。定位到模块 `gsb/batch55-go-app-integration-10` 的文件 `integration_sync_cursor_recovery.go`，包名 `task`，核心类型 `IntegrationSyncCursorRecovery`。它负责游标代际校验、失效重建与追平切换，任何新旧游标都不能混用。关键方法签名：
NewIntegrationSyncCursorRecovery() *IntegrationSyncCursorRecovery
RegisterCursor(id, generation string, position, issuedAt, expiresAt int64) (*Cursor, error)
ValidateGeneration(cursorID, sourceGeneration string, now int64) (*CursorValidation, error)
InvalidateCursor(cursorID, reason string, at int64) (*Cursor, error)
StartRebuild(cursorID, sourceGeneration string, watermark int64, at int64) (*SyncJob, error)
ApplyChange(cursorID string, change Change, at int64) (ApplyResult, error)
VerifyRebuild(jobID string, expectedApplied int, at int64) (*SyncJob, error)
CatchUp(jobID string, at int64) (*Cursor, error)
FailRebuild(jobID, reason string, at int64) error
CursorByID(id string) (*Cursor, error)
JobByID(id string) (*SyncJob, error)
History(cursorID string) []CursorEvent
Snapshot() ([]byte, error)
Restore(data []byte) error

需要补齐的行为：
1. 登记游标绑定源端代际、位置与有效期，编号重复返回 ErrCursorExists；初始状态为有效，位置为负或有效期早于签发时间返回 ErrInvalidInput。
2. 代际校验比较游标代际与源端当前代际，发生变化即把游标整体转已失效并返回原因 generation_mismatch，不能继续增量。
3. 游标过期同样整体转已失效，原因为 expired；校验通过的游标保持有效，原因 ok，不得因一次校验把位置推进。
4. 已失效游标只能启动全量重建，有效游标启动返回 ErrCursorNotInvalid；重建任务记录源代际、重建水位与启动时刻。
5. 重建期间收到的变更按主键去重，同一主键版本只应用一次，后到的高版本覆盖低版本，低版本不得回退，结果分别标记已应用与重复忽略。
6. 重复变更只累计重复计数，不重复应用；应用计数、重复计数与最后版本要能在任务上查到，供追平校验使用。
7. 重建完成前不得生成或推进新游标，追平返回 ErrRebuildIncomplete；重建校验的预期数量必须等于已应用变更数，不等返回 ErrRebuildMismatch。
8. 校验通过后追平生成新游标，新游标从重建水位起步、绑定新代际并转有效；旧游标转已废弃，旧游标再次应用变更返回 ErrCursorSuperseded。
9. 重建失败的游标保持已失效并停止增量，后续应用返回 ErrIncrementalStopped；旧游标仍可查询，但不得被新任务复用；游标历史按发生顺序记录登记、代际失效、重建开始、重建校验、追平完成与重建失败。
10. 快照导出与恢复保留游标、任务、已应用主键版本和历史；恢复后重复变更仍按同一版本判断，损坏载荷返回 ErrInvalidInput 且现有内容不变。
11. 重建期间源端再次重置时，本次重建作废并保留旧游标，不能把两次重建的计数混在一起。
12. 重建数据量超过变更保留窗口时，追平前必须重新校验窗口覆盖，覆盖不足返回 ErrRebuildIncomplete。

硬约束：游标绑定源端代际，失效后只能全量重建，重建完成前不得推进新游标；同一主键版本只应用一次，新旧游标不混用；任务状态、应用计数与游标切换在同一临界区完成，并发追平只能一个成功；单次重建应用量有上限，超过上限分批推进但不得提前切换。

追平完成后按主键版本对账：代际变化前后的游标状态、重建期间重复变更的应用计数、新游标位置与旧游标拒绝结果逐条对照；同一主键出现两次已应用，就回到版本去重账上查。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-integration-10`，包名 `task`，源码文件 `integration_sync_cursor_recovery.go`，测试位于 `tests/test_integration_sync_cursor_recovery_test.go`。只使用标准库。
