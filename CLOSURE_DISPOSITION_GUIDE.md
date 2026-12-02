# 项目关闭处置台账：字段说明、并发可见性与取消留存

模块：`gsb/batch55-go-app-project-08`
实现：`project_closure_disposition.go`（包 `task`，类型 `ProjectClosureDisposition`）

本文对应题面“三张任务卡”的收尾场景：一张完成、一张取消、一张迁往承接项目。
关闭单不是项目状态开关，而是一张处置台账——每条建单时纳入范围的未完成任务都必须有
终态结论；迁移还要回答“新任务落在哪个项目、依赖指向谁、原项目留下什么”。

## 1. 状态机

- 项目 `ProjectStatus`：`active` →（`CreateClosure`）`closing` →（`Seal`）`closed`；
  封存前 `Cancel` 把 `closing` 拉回 `active`。
- 关闭单 `ClosureStatus`：`disposing`（处置中）→（`Validate` 完整通过）
  `pending_seal`（待封存）→（`Seal`）`sealed`；封存前任意时刻可 `Cancel` → `cancelled`。
- 任务 `TaskStatus`：建任务为 `open`；`DisposeTask(complete)` → `completed`；
  `DisposeTask(cancel)` → `cancelled`；`MigrateTask` → `migrated` 且 `ReadOnly=true`
  （原项目保留只读副本），承接项目里的新副本为 `open`。
- 处置行 `DispositionStatus`：结论落账即终态 `completed` / `cancelled` / `migrated`；
  取消关闭时，未迁移的结论行回到 `pending`，迁移行保持 `migrated`。

## 2. 对外字段说明

| 结构 | 字段 | 含义与写入时机 |
| --- | --- | --- |
| `Closure` | `ClosureID` | 关闭单标识，服务生成 `closure-N`，全局唯一。 |
| `Closure` | `ProjectID` | 被关闭的原项目标识。 |
| `Closure` | `Status` | 关闭单阶段，取值见状态机；`Closure(id)` 读取值拷贝。 |
| `Closure` | `Version` | 关闭单版本，建单为 `1`，封存快照 `Version` 同为 `1`。 |
| `Closure` | `SealedAt` | 封存时间，取 `Seal(closureID, at)` 传入值，原样存入快照。 |
| `Task` | `TaskID` / `ProjectID` | 任务标识与所属项目；迁移副本使用全新标识与承接项目 ID。 |
| `Task` | `Title` | 任务标题；迁移时原样复制到承接副本。 |
| `Task` | `Dependencies` | 依赖任务标识边；迁移时按迁移映射重写（见第 4 节），切片深拷贝。 |
| `Task` | `Status` / `ReadOnly` | 任务状态；原项目迁移副本为 `migrated` + 只读，其余任务可写。 |
| `Disposition` | `ClosureID` / `TaskID` | 台账行所属关闭单与源任务标识；同一 `(closure, task)` 至多一条终态行。 |
| `Disposition` | `Kind` | 结论类型：`complete` / `cancel` / `migrate`。 |
| `Disposition` | `Status` | 行状态：`completed` / `cancelled` / `migrated`；取消回滚的非迁移行为 `pending`。 |
| `Disposition` | `TargetProjectID` / `NewTaskID` | 仅迁移行填写：承接项目与新任务标识，与 `MigratedTask` 及迁移映射一致。 |
| `ClosureSnapshot` | `ClosureID` / `ProjectID` / `Version` / `SealedAt` | 快照元数据，封存时一次性固化。 |
| `ClosureSnapshot` | `Tasks` | 台账范围内源项目任务清单的深拷贝（含完成/取消/迁移只读副本的最终状态），按建单顺序。 |
| `ClosureSnapshot` | `Dispositions` | 全部处置结论行的值拷贝，按首次登记顺序。 |
| `ClosureSnapshot` | `MigrationMap` | 源任务标识 → 承接项目新任务标识，按源标识唯一；即“迁移映射”。 |
| `MigratedTask` | `SourceTaskID` / `TargetTaskID` / `TargetProjectID` / `Dependencies` | 单次迁移结果；`Dependencies` 是本次重写后的依赖边副本。 |
| `ValidationReport` | `ClosureID` / `Complete` / `MissingTaskIDs` | 校验结论；不完整时 `MissingTaskIDs` 按建单顺序列出缺结论的任务标识。 |

错误哨兵（`errors.Is` 可判定）：`ErrProjectNotFound`、`ErrClosureNotFound`、
`ErrTaskNotFound`、`ErrProjectNotActive`（向关闭中/已关闭项目登记任务、向非活跃
目标迁移）、`ErrIncompleteDisposition`、`ErrClosureNotDisposing`、`ErrClosureSealed`、
`ErrInvalidDisposition`（重复/冲突结论、对已迁移任务再处置）、以及登记侧的
`ErrProjectAlreadyExists`、`ErrTaskAlreadyExists`、`ErrLimitExceeded`。

容量上限（常量，超限在任何写入前拒绝并保留原状）：

- `MaxTasksPerProject = 10000`：单项目任务条数，含迁移到该项目的承接副本；
- `MaxMigrationEntriesPerClosure = 10000`：单张关闭单迁移映射条数。

## 3. 从处置到封存的字段流转

1. `AddProject` / `AddTask`：项目为 `active`，任务为 `open`，依赖切片被复制保存。
2. `CreateClosure(projectID)`：
   - 项目不存在 → `ErrProjectNotFound`；项目非活跃 → `ErrProjectNotActive`。
   - 生成 `Closure{Status: disposing, Version: 1}`；项目转 `closing`。
   - 固定台账范围 `scope`：建单时项目内所有 `open` 任务，顺序即看板顺序。
     此后 `AddTask` 对该项目一律拒绝，新任务不能绕过台账混入。
3. `DisposeTask(closureID, taskID, complete|cancel)`：
   - 校验关闭单存在且未封存/取消、任务在台账范围内；
   - 写入一条终态 `Disposition`，并把源任务置为 `completed` / `cancelled`；
   - 同一结论重复提交幂等返回 `nil` 且不改状态；不同结论（含对迁移行再处置）
     返回 `ErrInvalidDisposition`，原结论不变。
4. `MigrateTask(closureID, taskID, targetProjectID)`：见第 4 节。
5. `Validate(closureID)`：
   - 遍历 `scope`，凡无终态行的任务进入 `MissingTaskIDs`；
   - 有缺失：`Complete=false`，关闭单保持 `disposing`；
   - 全部有结论：`Complete=true`，关闭单转 `pending_seal`。
6. `Seal(closureID, at)`：
   - 已封存 → `ErrClosureSealed`；已取消 → `ErrClosureNotDisposing`；
   - 仍有缺失 → `ErrIncompleteDisposition`（即使状态还是 `disposing`，也先报完整性）；
   - 状态不是 `pending_seal`（未跑 `Validate`）→ `ErrClosureNotDisposing`；
   - 全部通过后，在锁内构造完整 `ClosureSnapshot`（任务、处置、迁移映射全部为
     独立副本），一次性写入 `snapshots[projectID]`；关闭单转 `sealed` 并记录
     `SealedAt`，项目转 `closed`；返回快照深拷贝。
7. `Snapshot(projectID)`：返回项目最近一次封存快照的深拷贝与 `true`；从未封存
   返回零值与 `false`。调用方修改返回值不会影响已发布快照。

## 4. 迁移如何保住依赖边（原事故根因）

迁移在关闭单台账内维护 `migration[源任务ID] = 承接新任务ID`，并保证源标识唯一。

- 生成新标识 `migrated-N`（服务级单调序号 + 目标项目内去重），与旧 ID 不同；
- 复制 `Title`；复制依赖边时逐条重写：
  - 依赖任务**已迁移**（映射存在）→ 指向承接项目里的新标识；
  - 依赖任务尚未迁移 → 暂保留原标识；
- 目标项目必须存在且 `active`，并通过目标任务数与本单映射条数上限检查；
  任一前置检查失败都在写入前返回错误，源任务保持 `open`、台账无行、目标无副本，
  即“整次迁移回退，不留半套副本”；
- 提交后把源任务置 `migrated + ReadOnly`，写迁移处置行与映射，再执行一次
  依赖边清扫：若本单此前生成的副本依赖了“本次才迁移”的源任务，把其中的旧
  标识改写为新标识。因此即使按 `b(依赖a)` 先迁 `b`、后迁 `a` 的乱序操作，
  最终承接项目里 `b` 的依赖也指向 `a` 的新标识，不会残留原项目旧 ID。

典型链 `a → b`（`b` 依赖 `a`），按先 `a` 后 `b` 迁移：`a` → `migrated-1`，
`b` → `migrated-2` 且 `b.Dependencies = ["migrated-1"]`；`TestMigratePreservesDependencyEdges`
与 `tests/test_closure_hardening_test.go` 的乱序清扫用例分别覆盖两种顺序。

## 5. 并发登记处置与封存同时发生时的可见性

实现用一把 `sync.RWMutex` 保护全部内存台账：

- 所有写操作（登记项目/任务、建单、处置、迁移、校验转态、封存、取消）都在
  `Lock` 临界区内完成；读操作（`Tasks`、`Closure`、`Dispositions`、`Snapshot`、
  `ProjectStatus`）持 `RLock` 并返回深拷贝。
- 因此“关闭单的登记、迁移、校验、封存按关闭单串行”得到满足，而且比按单加锁
  更强：跨关闭单共享项目、承接项目的访问也不会交错；同一任务的处置/迁移由
  锁 + 台账唯一行双重保证只成功一次。
- 快照发布是单次完整写入：`Seal` 在持锁状态下先把 `Tasks`/`Dispositions`/
  `MigrationMap` 全部构造为全新对象，再执行一次 map 赋值发布；`Snapshot` 在
  `RLock` 下深拷贝。读方不可能观察到“迁移映射写了一半”的清单——要么 `Snapshot`
  返回 `ok=false`（封存尚未发布），要么拿到与封存结果完全一致的完整快照。

`DisposeTask` 与 `Seal` 并发时只有两种线性化结果：

1. 处置先拿到锁：结论与任务状态先提交，`Seal` 的完整性检查看到全部终态结论，
   正常封存并发布完整快照；并发读方在封存前后只会看到旧台账或完整新快照。
2. `Seal` 先拿到锁：快照发布、关闭单转 `sealed`、项目转 `closed`；随后的
   `DisposeTask`/`MigrateTask` 收到 `ErrClosureSealed`，状态不变；封存后的
   `AddTask` 收到 `ErrProjectNotActive`。

同一任务并发多次 `MigrateTask`：恰好一个 goroutine 成功并生成唯一副本与映射，
其余收到 `ErrInvalidDisposition`，目标项目只有一个副本、台账只有一条迁移行
（见 `TestHardeningConcurrentSameTaskMigrationSucceedsOnce`，64 路并发）。
`TestHardeningConcurrentDisposeAndSealVisibility` 以 64 个并发处置 + 常驻读方
循环校验，配合 `go test -race` 验证无数据竞争、无半更新可见。

## 6. 取消关闭后：什么留下、什么回到待处置

`Cancel` 只允许在封存前（`disposing` 或 `pending_seal`）执行；封存后调用返回
`ErrClosureSealed`。取消的清理范围严格按处置类型区分：

| 对象 | 取消后的去向与状态 |
| --- | --- |
| 项目 `p-1` | 状态 `closing → active`，可重新登记任务、可再次创建关闭单。 |
| 已 `complete` 的原任务（如“补齐文档”卡） | 状态 `completed → open`、`ReadOnly=false`，即回到待处置，可在新关闭单中重新结论。 |
| 已 `cancel` 的原任务 | 状态 `cancelled → open`，同上回到待处置。 |
| 对应处置行（完成/取消） | 行状态 `→ pending`，`Kind` 与结论附属字段清空；关闭单本身转 `cancelled` 终态，不可再操作。 |
| 已迁移任务在原项目的只读副本 | 保留在 `p-1`，保持 `migrated + ReadOnly=true`，不迁回、不删除（它是迁移事实的原项目留痕）。 |
| 承接项目 `p-2` 中的新任务副本 | **留在承接项目**，状态保持 `open`，标题、依赖边（已重写为承接新标识）原样保留；取消不删除、不回改。 |
| 承接项目内的依赖边/清扫结果 | 不动；部分迁移时已建立的映射与乱序清扫改写都保留。 |
| 迁移映射（源→新） | 作为已发生迁移的记录随取消关闭单保留；不会因取消而删除承接副本。 |
| 封存快照 | 取消不产生快照；只有 `Seal` 成功才写入不可变快照，故取消路径没有“作废快照”问题。 |

这正对应题面第 8、11 条：部分迁移后取消，只清理原项目中**未迁移**的完成/取消
处置；已迁移副本与承接项目里的依赖一律不动（见
`TestHardeningCancelPartialMigrationScope` 与原有用例
`TestCancelKeepsMigratedTaskInTarget`）。

## 7. 台账边界（题面第 9 条）

关闭单的台账范围在 `CreateClosure` 时固定为当时项目内全部未完成任务。处置过程中
若有“旧看板补录”任务通过任何旁路进入原项目，它不属于本关闭单的 `scope`：
`Validate` 不把它计入缺失，`Seal` 快照不包含它，`DisposeTask/MigrateTask` 对
范围外任务按 `ErrTaskNotFound` 拒绝，不能被当作已处置。经本服务公开 API 的
补录通道 `AddTask` 在项目 `closing/closed` 期间直接拒绝，从入口上杜绝新任务
绕过台账。

## 8. 本地验证

在题包根目录（模块根）执行：

```bash
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
```

当前结果：自带 `tests/test_project_closure_disposition_test.go` 的 15 个用例全部
`PASS`；新增 `tests/test_closure_hardening_test.go` 的 8 个加固用例覆盖重复结论
语义、目标拒绝回退、乱序依赖清扫、部分迁移取消范围、快照深拷贝不可变、
64 路并发处置/封存可见性与同任务并发迁移唯一、哨兵错误映射，全部通过且
`-race` 无报告。若默认 `GOCACHE` 所在目录只读，可临时指定：

```bash
GOCACHE=/tmp/gocache-64676 go test ./...
```
