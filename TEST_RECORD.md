# 跑测记录：batch55-go-app-recommend-02

- 模块：`gsb/batch55-go-app-recommend-02`（`go.mod`，Go 1.23）
- 包名：`task`
- 实现文件：`recommend_slot_assembler.go`（类型 `RecommendSlotAssembler`）
- 用例文件：`tests/test_recommend_slot_assembler_test.go`（题包自带，未改动，恰好 15 个 `Test`）
- 验证环境：`go version go1.23.4 linux/amd64`

## 1. 正式验收命令

题面约定命令（普通可写缓存环境直接执行）：

```bash
cd /home/admin/feedback/uid64649
go test ./...
```

本沙箱默认 `GOCACHE` 位于只读的 relay home 下，因此本次执行显式指定可写缓存
（与同批其他题目的做法一致）：

```bash
export GOCACHE=/tmp/gocache-64649 GOPATH=/tmp/gopath-64649
gofmt -l .                 # 无输出（格式干净）
go vet ./...               # 无诊断（exit 0）
go build ./...             # BUILD_OK
go test ./... -count=1 -v  # 15/15 PASS
go test ./... -count=1 -race
go test ./... -count=20
```

原始日志保存在 `artifacts/`：

| 日志 | 内容 | 结果 |
| --- | --- | --- |
| `artifacts/go-test-verbose.log` | `go test ./... -count=1 -v` 全量输出 | 15/15 `--- PASS`，`ok .../tests` |
| `artifacts/go-test-race.log` | `go test ./... -count=1 -race` | `ok .../tests`（无 DATA RACE） |
| `artifacts/go-test-count20.log` | `go test ./... -count=20` | `ok .../tests`（20 轮稳定） |
| `artifacts/go-vet.log` | `go vet ./...` | 0 字节，无告警 |
| `artifacts/gofmt-l.log` | `gofmt -l .` | 0 字节，无格式问题 |
| `artifacts/acceptance-probe.log` | 补充探针（覆盖题面两个 blind spot 与并发） | 10/10 PASS（`-race`） |

## 2. 题包 15 个用例结果（全部通过）

```text
TestAssembleReservesByPriority              PASS
TestAssembleRejectsTooManySlots             PASS
TestAssembleRejectsInvalidDemand            PASS
TestCategoryCapLimitsSlot                   PASS
TestSameObjectOnlyOneSlot                   PASS
TestPinWinsBeforeSlotPriority               PASS
TestBorrowDirectionRejected                PASS
TestBorrowReservedObjectRejected            PASS
TestBorrowQuotaLimitedToThirtyPercent       PASS
TestBorrowTransfersAndKeepsLendingFloor     PASS
TestBorrowFloorZeroTreatsAsOne              PASS
TestValidateQuota                           PASS
TestPublishAndDegradeKeepOccupancyList      PASS
TestReleaseFreesAllReservations             PASS
TestSnapshotPoolMatchesAssemblyAfterBorrow  PASS
```

根包 `gsb/batch55-go-app-recommend-02` 无测试文件（`[no test files]`），
测试位于 `tests/` 包，以 `impl "gsb/batch55-go-app-recommend-02"` 黑盒调用。

## 3. 补充验收探针（临时文件，验证后已移出模块）

题面 `verification` 的第 4 条「置顶项失效 → 兜底并标降级原因」与 blind spot
「借出槽只剩 `max(1,下限)` 时整笔拒绝」没有被 15 条可见用例直接钉死。
我另写了 `tests/zz_acceptance_probe_test.go`（10 个 `TestZZProbe*`）做针对性
验证，`-race -count=1` 全部通过后已把该临时文件移到 `/tmp`，交付树只保留
题包原测试；探针输出见 `artifacts/acceptance-probe.log`。覆盖点：

- 置顶链 `[置顶, 兜底]`：置顶 ID 不在候选池（下架）时取第二个 ID 兜底，
  槽位 `degraded` 且 `DegradeReason` 非空，兜底对象在借入/本槽唯一占用。
- 单置顶失效：按 Rank 升序取第一个合格候选作为兜底并标降级。
- 兜底仍受跨槽独占：兜底对象已被高优先级置顶占用时跳过，改取后续候选。
- 借出槽剩余未预留候选恰好等于 `max(1,Floor)`（Floor=0 与 Floor=1）时
  借用返回 `ErrBorrowFloor`，槽位内容、占用条数、借用记录全部不变。
- 连续借用后触底拒绝；借用配额按单次借入量 `floor(demand*30/100)` 判定。
- 重复槽位 `ErrDuplicateSlot`、未配置槽位 `ErrSlotNotFound`、重复配置
  `ErrSlotExists`、重复装配同一 requestID `ErrRequestExists`。
- `ReserveCandidate` 成功/跨槽冲突 `ErrObjectClaimed`/未知槽与未知单。
- 24 个不同请求并发装配+发布+释放全部成功；同一请求 8 个读协程并发
  `Assembly`/`SnapshotPool` 与借用/降级/发布交错，`-race` 无竞争；
  16 个协程并发装配同一 requestID 恰有 1 个成功、15 个 `ErrRequestExists`。

## 4. 结论

`go test ./...` 在 Go 1.23.4 下 15/15 通过，`-race` 与 `-count=20` 稳定；
题面 12 条行为约束与 4 条验收口径均有对应实现与验证（核对明细见
`RECONCILIATION.md`）。

## 5. 最终源码复跑（含加固后的零值构造兼容）

实现收尾加入 `ensureLocked` 惰性初始化后，对最终文件重新执行全量验证：

```text
gofmt -l .                                  # 无输出
go vet ./...                                # exit 0，无诊断
go test ./... -count=1 -v                   # 15/15 PASS（artifacts/go-test-verbose.log）
go test ./... -count=1 -race                # ok（artifacts/go-test-race.log）
go test ./... -count=20                     # ok（artifacts/go-test-count20.log）
go test ./... -count=1 -race -v（含临时探针） # 25/25 PASS，无 DATA RACE
                                            # 日志 artifacts/full-with-probe-race.log
零值 var a RecommendSlotAssembler{} 冒烟     # 配置/置顶/装配/释放/配额全通过（临时文件已移出）
```

临时探针与零值冒烟测试均为验证用、验证后已移出模块；交付的 `tests/` 目录保持题包
原始 15 用例不变。
