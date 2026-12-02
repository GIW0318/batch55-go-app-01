# 交付说明：batch55-go-app-growth-02 首曝归因账

## 交付物

- 源码：`growth_first_exposure_ledger.go`（包 `task`，补齐 `GrowthFirstExposureLedger`，对外签名与题面完全一致）。
- 归因查询样例：`examples/attribution_query/main.go`，运行记录见 `artifacts/attribution_query_sample.log`。
- 回收窗口运行记录：`examples/reclaim_window/main.go`，运行记录见 `artifacts/reclaim_window_run.log`。
- 测试证据：`artifacts/go_test_verbose.log`（ shipped 15 个测试全部 PASS）、`artifacts/go_test_race.log`（`-race -count=1` 无数据竞争）。

## 运行方式

```bash
# 模块根目录即本目录（go.mod: module gsb/batch55-go-app-growth-02）
go test ./...
go test -race -count=1 ./...

go run ./examples/attribution_query   # 归因查询样例
go run ./examples/reclaim_window      # 7 天回收窗口运行记录
```

> 本沙箱默认 `GOCACHE` 指向只读路径，实际执行时使用 `GOCACHE=/tmp/gocache-growth GOTMPDIR=/tmp`。

## 行为与实现对照

- 预留只写账：`ReserveAssignment` 仅落 `Assignment`（含实验/用户/变体/`ReservedAt`/`ExpiresAt=at+7d`/状态），不触碰分析队列；实验/用户/变体为空返回明确错误；同实验同用户已有有效预留返回原记录（重复预留按 `ExpiresAt` 裁决）。
- 回收窗口：`ReclaimUnexposed(exp, at)` 只处理该实验下 `status=reserved` 且 `at-ReservedAt >= reclaimDays*86400` 的预留，置 `reclaimed`，用户按字典序稳定排序返回；已 `locked` 分配与其他实验不受影响；重复回收为 0；回收后可再次预留（新分配标识）。
- 曝光校验三错误：分配标识不存在 → `ErrAssignmentNotFound`；已回收/过期 → `ErrAssignmentNotReserved`；变体与预留不一致 → `ErrVariantMismatch`；拒绝路径不写锁、不记冲突、不入队。
- 唯一首锁：每 `(实验,用户)` 至多一把 `Lock`；首次有效曝光固定变体与 `ExposureID` 并把用户加入 `AnalysisQueue`；后续同变体曝光回传首锁，不改写、不重复入队。
- 幂等：曝光按 `(ExperimentID,UserID,ExposureID)` 缓存首次裁决；重复上报返回 `Status=duplicate, Duplicate=true` 且携带首锁，不重复写锁/冲突/队列；冲突与迟到台账同样按曝光标识去重。
- 变体冲突：`RecordConflictExposure` 依据首锁生成 `ConflictRecord{实验,用户,FirstVariant,ConflictingVariant,ExposureID,At}` 只追加冲突台账；首锁与队列不变；无首锁时返回 `ErrLockNotFound`。
- 迟到台账：`EndExperiment(exp,at)` 记录结束时刻；此后 `At>=endAt` 的曝光（24h 窗口内外皆然）经 `RecordExposure` 只追加 `LateRecord{实验,用户,变体,曝光标识,到达时刻}`，不改锁、不进主分析；`MarkLateExposure` 为显式记账原语且幂等。
- 归因读取：`ExplainAttribution` 一次返回首锁字段与按到达顺序稳定排列的 `Conflicts`/`Late` 完整副本。
- 快照隔离与恢复：`SnapshotLedger` 对预留/锁/冲突/迟到返回全新切片与值副本；`ExplainAttribution`/`AnalysisQueue` 同样返回副本，调用方篡改不污染内部账；`RestoreSnapshot` 可由快照重建全部台账、队列与预留当前状态（含幂等索引）。
- 并发安全：单一 `sync.Mutex` 覆盖预留、首锁写入、冲突记账、迟到记账与回收裁决的 check-and-act 临界区；并发首曝仅一个写锁，其余回传同一把锁；`-race` 与 64 路并发压测通过。

## 验证

- 仓库自带 `tests/test_growth_first_exposure_ledger_test.go` 的 15 个测试全部通过（含并发单锁、快照篡改隔离、跨实验/锁定回收等）。
- 交付前另用 16 个临时规格测试覆盖幂等重放标记、边界回收排序、迟到窗口内外、三类记录顺序、深拷贝隔离、快照恢复与并行回收，全部通过后已移除临时测试文件。
- 两个样例程序内置断言，正常结束分别打印 `ATTRIBUTION_QUERY_SAMPLE_OK` 与 `RECLAIM_WINDOW_RUN_OK`。
