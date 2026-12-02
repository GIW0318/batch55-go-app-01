# 发布前可用性复核、一次性替补与重校验说明

模块：`gsb/batch55-go-app-recommend-08` ｜ 实现：`recommend_availability_substitution.go` ｜ 入口类型：`RecommendAvailabilitySubstitution`

## 快照与串行模型

- 每个 `CreateRequest(requestID)` 在创建时分配并固定一个快照版本（服务内从 `1` 递增，单请求用例即 `1`），复核、替换、重校验、发布全部读写同一份请求状态，替换记录与 `SubstitutionOutcome`/`RevalidationReport`/`PublishedList` 都携带该版本号，审计可按 `requestID + SnapshotVersion` 复现。
- 服务内用注册表锁管理请求表，每个请求一把 `sync.Mutex`：同一请求的四步操作按请求串行，临界区内完成“槽位切换 + 替换记录追加”，`Publish` 在同一把锁内构建完整清单，因此发布读到的永远是完整快照，不会出现一半新一半旧或替换记录落一半时对外发布。
- 每个请求的状态相互独立，复核结果不跨请求复用；`Results`、`Candidates`、`RecordSubstitution`、`SnapshotAvailability` 均返回副本。
- 注册上限：单请求槽位 `MaxSlotsPerRequest = 256`，同组候选 `MaxCandidatesPerGroup = 64`，超出返回 `ErrLimitExceeded`。

## 四步输入输出

| 步骤 | 入口 | 输入 | 输出 / 副作用 |
| --- | --- | --- | --- |
| 1. 复核 | `CheckAvailability(requestID)` | 请求快照中每个槽位当前对象的可用性映射（`SetAvailability` 写入，已登记对象默认 `true`）；槽位按登记顺序排列 | `[]AvailabilityResult{SlotID, ObjectID, Available, Status}`；逐槽把 `selected/reviewing` 落为 `available` 或 `unavailable`。已 `substituted/placeholder` 的终态槽位不被重复复核回滚 |
| 2. 替补 | `SubstituteOnce(requestID, slotID)` | 一个处于 `unavailable` 且 `SubstitutionCount == 0` 的槽位；同组候选按登记顺序排列 | 成功：`SubstitutionOutcome{Status: substituted, OriginalObject, SubstituteObject, Reason, SnapshotVersion}`，槽位对象切到**同组登记顺序中当前对象之后的第一个候选**、计数置 1，并追加一条 `SubstitutionRecord`（原对象/替补/原因 `original_unavailable`/快照版本）；价格与库存按替补对象自身的快照读取（`SetObjectSnapshot`/`ObjectSnapshot`），不沿用原对象。失败：返回 `Status: placeholder` + 原因码，槽位置占位，**不写替换记录、计数不增加** |
| 3. 重校验 | `Revalidate(requestID, categoryLimits)` | `categoryLimits map[类目]上限`；任一上限 `<= 0` 直接返回 `ErrInvalidLimit` 且不改状态 | `RevalidationReport{RequestID, SnapshotVersion, Passed, Demoted, Reasons}`。按槽位登记顺序：对象首次出现才保留，重复对象把后到槽位降级为 `duplicate_object` 占位；类目已计数达到上限再加入则降级为 `category_limit` 占位。被降级槽位写入 `PlaceholderReason` |
| 4. 发布 | `Publish(requestID)` | 全部槽位的当前终态 | 若任一槽位仍是 `selected/reviewing`，返回 `ErrPublishIncomplete`；否则返回 `PublishedList{RequestID, SnapshotVersion, Items, ExposureBudget}`，`Items` 按槽位登记顺序，占位项 `Placeholder=true` 且带 `Reason`，`ExposureBudget` 只统计非占位项 |

辅助查询：`Results`（槽位当前对象/状态/计数/原因）、`Candidates`（分组候选顺序）、`SnapshotAvailability`（可用性映射副本）、`RecordSubstitution`（审计记录副本）、`Placeholder`（人工置占位，如 `manual_hold`）。

## 占位与曝光预算的关系

- 占位是**解释，不是曝光**：占位槽位仍保留在 `PublishedList.Items` 中，带稳定原因码（`no_next_candidate` / `candidate_unavailable` / `duplicate_object` / `category_limit` / `manual_hold`），供客服排障时看到与发布侧一致的槽位与原因。
- 占位项 `Placeholder=true`，不计入 `ExposureBudget`（例如 2 个槽位中 1 个人工占位，预算为 `1`）。
- 占位对象不参与跨槽去重占用，也不参与类目上限计数；重校验第二轮会直接跳过占位槽位。

## 替补失败为什么只保留占位，而不继续顺延

1. **授权边界只有“下一个候选”一次**：规则允许不可售槽位从同组按登记顺序取紧邻的下一个候选补一次。第三个、第四个候选没有经过本次复核时刻的可用性判定，也没有经过针对它的去重/类目校验，擅自顺延等于把未授权对象拖进发布清单。
2. **审计必须可复现**：每条替换记录绑定快照版本与唯一的“原对象 → 替补”。若连顺延多个候选，替换链会变成多级跳变，客服与审计无法从发布对象反查到唯一的复核快照和候选顺序。
3. **失败原因都应转人工/运营解释**：无候选（`no_next_candidate`）、下一个候选同样不可售（`candidate_unavailable`）、替补已在其他槽位展示（`duplicate_object`）、重校验类目/去重不过（`category_limit`）——这些情形的正确收敛是带原因占位，而不是用更后面的候选“碰运气”。
4. **状态机不可逆但可解释**：替换成功后即使原对象在复核后恢复可售，也按复核时刻快照执行，不回滚；反过来，替补任一步失败也不会留下半成品替换记录。第二次对已替换槽位调用返回 `ErrAlreadySubstituted`，对可用槽位调用返回 `ErrSlotNotUnavailable`。

## 错误哨兵

`ErrRequestNotFound`（请求不存在）、`ErrSlotNotFound`（槽位不存在）、`ErrRequestExists` / `ErrSlotExists` / `ErrCandidateExists`（重复登记）、`ErrSlotNotUnavailable`（可用槽位不进入替换）、`ErrAlreadySubstituted`（每槽最多一次）、`ErrPublishIncomplete`（仍有选中/复核中槽位）、`ErrInvalidLimit`（类目上限非正数）、`ErrLimitExceeded`（超过注册上限）。

## 本地验证

在题包根目录执行：

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

本环境沙箱默认 `GOCACHE` 指向只读路径，验证时使用可写缓存，例如：

```bash
GOCACHE=/tmp/gocache-uid64679 GOTMPDIR=/tmp go test ./...
```

交付时 `go test ./...` 全部通过：题包自带 15 个用例与 `tests/zz_spec_edge_test.go` 中 11 个规格边界测试（覆盖行为 9–12、注册上限、端到端四步、快照版本固定、快照副本、跨请求隔离、并发串行）均为 `PASS`，`go test -race -count=3 ./...` 无数据竞争。
