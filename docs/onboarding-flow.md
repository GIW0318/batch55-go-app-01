# 入职包状态流转说明：依赖闸门、生效日激活与取消回滚

模块：`gsb/batch55-go-app-org-08` ｜ 实现文件：`org_onboarding_package.go` ｜ 入口类型：`OrgOnboardingPackage`

本文对应题面 11 条行为与全部硬约束，说明入职包从创建、任务执行、生效日激活到取消回滚的完整状态流转，并明确回答：前置任务失败时哪些分支继续、哪些分支停下；取消后可逆任务与不可逆任务各自的去向。

## 1. 三类状态机

**包状态 `Package.Status`**

```
created ──AddTask(首个任务)──▶ preparing ──全部任务 success──▶ pending_effective
                                   │                              │
                                   │  Activate(at >= EffectiveAt 且全成功)
                                   │                              ▼
                                   │                          active（授权全部 active）
                                   │                              │
                                   └──────────── Cancel ──────────┴──▶ cancelled
                                                          （任意非终态/active 均可取消）
```

- `created`：`CreatePackage` 成功，`Version=1`。
- `preparing`：已登记任务；任务执行期间只要还有任务未成功就停留在此。
- `pending_effective`：包内任务**全部** `success`，只等生效时刻；授权仍全部 `pending_activation`。
- `active`：到达生效日且激活成功，授权在同一临界区内整体转为 `active`。
- `cancelled`：取消完成的终态；任务不可再执行，回滚报告永久保留可查。

**任务状态 `OnboardingTask.Status`**

```
pending ──ExecuteTask(fail=false 且前置全成功)──▶ success
   │                                              │
   │ ExecuteTask 时前置仍 pending/running         │ ExecuteTask(fail=true)
   │ （本次拒绝，状态不变）                         ▼
   │                                          failed ──重跑成功──▶ success
   │
   └──ExecuteTask 时前置为 failed/blocked──▶ blocked ──前置恢复后重跑──▶ success
                                                │
                                            Cancel（包取消）后：
                          可逆且 success ──逆层级回滚──▶ rolled_back
                          不可逆且 success ──保持 success，进回收清单（开回收单）
```

- `Failure` 字段只记录**本任务自己**的失败/阻断原因，并带上出错前置的标识与原因；不会写到无关分支。
- `Layer` 为依赖最长路径层级：无依赖 `0`，否则 `max(前置 Layer)+1`；用于取消时的逆层级回滚排序。

**授权状态 `Grant.Status`**

```
pending_activation ──Activate（生效时刻到达 + 任务全成功，原子翻转）──▶ active
                                                                      │
                                                  Cancel（包取消）──▶ revoked（记录保留，不删除）
```

- 授权与任务成功解耦：任务成功只推动包进入 `pending_effective`，授权绝不提前放出。
- 激活是整份清单一起翻转：不存在“一半 active 一半 pending”的可读快照。

## 2. 端到端流转

1. **创建（幂等）**：`CreatePackage(packageID, personID, effectiveAt)` 建立 `created` 包。幂等键是 `(personID, effectiveAt 绝对时刻)`：同一人员同一生效日重复提交（即使换了 `packageID`）返回原实例，新标识作为别名解析到同一账本，不新建任务、不重复声明授权。同一 `packageID` 被不同人员/时刻复用返回 `ErrPackageExists`；包不存在的各入口统一返回 `ErrPackageNotFound`。
2. **登记任务**：`AddTask` 校验任务标识唯一（重复返回 `ErrTaskExists`）、依赖均已登记（否则 `ErrDependencyNotFound`）、自依赖/成环拒绝（`ErrDependencyCycle`，被拒任务不入账）；随后重算全图层级。首个任务登记后包转 `preparing`。单包任务数上限 `MaxTasksPerPackage = 64`。
3. **声明授权**：`DeclareGrant(packageID, taskID, grantKey)` 把授权绑定到具体任务，初始 `pending_activation`；同包授权标识重复返回 `ErrGrantExists`；单包授权条数上限 `MaxGrantsPerPackage = 128`。
4. **执行任务**：`ExecuteTask(packageID, taskID, fail)` 同步执行并返回任务快照。`fail=true` 表示任务自身失败：任务转 `failed`、写入原因，方法本身返回 `nil error`（失败是业务结果而非调用错误）。
5. **待生效**：每次执行后重算，全部任务 `success` 时包转 `pending_effective`；授权保持 `pending_activation`。
6. **生效日激活**：`Activate(packageID, at)` 先做绝对时刻门控（`at.Before(EffectiveAt)` 即返回 `ErrNotEffectiveYet`，**不写任何状态**），再校验全部任务成功（否则 `ErrTasksIncomplete`）；通过后在同一把包锁内把包置 `active`、把全部授权翻为 `active`，返回 `ActivationResult.ActivatedGrants` 清单。`at == EffectiveAt` 或更晚即放行（按 `time.Time` 绝对瞬时比较，时区无关）。
7. **推迟生效日**：`PostponeEffectiveAt(packageID, newAt)`（同义入口 `RescheduleEffectiveAt`）仅允许在 `created/preparing/pending_effective` 调整 `EffectiveAt` 并递增 `Version`；已完成任务状态不变、授权仍待激活，旧时刻的激活仍被 `ErrNotEffectiveYet` 拒绝，直到新时刻且任务齐全才激活。
8. **取消**：`Cancel(packageID)` 在同一临界区内完成分类、逆层级回滚、回收开单与授权撤销，产出 `CancelReport` 并经 `RollbackReport` 可复查；重复取消幂等返回同一报告。

## 3. 前置失败时：哪些分支继续，哪些分支停下

依赖图按硬前置构成 DAG，闸门只作用于“直接/间接依赖失败支路”，不做整包停机。以题面的典型三条任务线为例：

| 任务 | 依赖 | 可逆 | 场景 | 结果 |
| --- | --- | --- | --- | --- |
| `account`（账号） | 无 | 是 | `ExecuteTask("account", true)` | `failed`，`Failure` 记录账号任务自身失败原因，调用返回 nil |
| `door`（门禁） | `account` | 是 | 随后 `ExecuteTask("door", false)` | 前置为 `failed` → `door` 转 `blocked`，`Failure` 写“前置任务 account 未成功（状态=failed）：…”，返回 `ErrTaskBlocked` |
| `training`（培训） | 无 | 否 | 之后 `ExecuteTask("training", false)` | 与账号支路无依赖，**独立继续并成功**；`Failure` 为空，失败原因不会错记到它头上 |

两条闸门层级，避免误伤“还没轮到”的任务：

- 前置仍是 `pending/running`（尚无结论）时提前执行下游：返回包装了 `ErrTaskBlocked` 的错误，但下游**保持 `pending`**，不写阻断原因（对应 `TestExecuteTaskBeforeDependencyRejected`）。
- 前置已是 `failed/blocked/rolled_back`（失败结论落定）时执行下游：下游转 `blocked` 并把原因记在**下游任务自己**身上，返回 `ErrTaskBlocked`。

因此：

- **停下的只有失败点及其下游依赖支路**：`account` 失败 → `door`（以及任何以 `door`/`account` 为前置的任务）被阻断，不会“前置失败后面的门禁任务照样执行”。
- **独立分支不受影响**：`training` 这类无依赖任务照常执行成功，包不会因为一条支路失败而整体卡死。
- **可以补办恢复**：运维重跑 `account` 成功后，`door` 再次执行会重新过闸门并成功；`failed/blocked` 任务均允许在前置恢复后重跑，成功时清空 `Failure`。

激活的完整性门槛是“全部任务 success”：只要存在 `failed/blocked/pending` 任务，`Activate` 到了生效日也返回 `ErrTasksIncomplete`，授权不会放出。

## 4. 取消后各类对象的去向

`Cancel` 不删除任何账本记录，只做有依据的处置，并在 `CancelReport.Steps` 中逐条列出 `TaskID / Layer / Classification / Destination / Detail`：

| 对象 | 取消时条件 | 去向 | 报告字段 / 状态 |
| --- | --- | --- | --- |
| 可逆任务 | `Status=success && Reversible=true` | 按**层级逆序**执行回滚（Layer 大的下游先回滚，再回滚上游），变更撤销 | `RolledBack=[任务ID…]`（即回滚执行顺序）；任务状态 `rolled_back`；步骤 `classification=rolled_back`，`destination=rollback-backout` |
| 不可逆任务 | `Status=success && Reversible=false` | 账号等产物已经建成，不能当作没发生：**不回滚**，转入回收清单并开具回收单 | `Recycled=[任务ID…]`；任务状态保留 `success`；步骤 `classification=recycled`，`destination=recycle-ticket:<packageID>:<taskID>` |
| 未成功任务 | `pending/failed/blocked` | 没有成功产物，无需回滚/回收 | 不进 `RolledBack/Recycled`；`Steps` 中 `classification=skipped, destination=none` 并注明当前状态与原因 |
| 已激活授权 | `Grant.Status=active` | 走**撤销**而非删除 | `RevokedGrants=[grantKey…]`；授权状态 `revoked`，清单中记录仍在；步骤 `classification=grant_revoked, destination=grant-revoke:<grantKey>` |
| 待激活授权 | `Grant.Status=pending_activation`（取消发生在生效/激活前） | 从未到统一激活点、**从未实际发放**，无需撤销；记录保留 | 状态保持 `pending_activation`，由 `ExplainGrants` 解释“包已取消、未激活” |

逆层级顺序示例（链 `a(L0) → b(L1) → c(L2)`，三者均可逆且成功）：`CancelReport.RolledBack == ["c", "b", "a"]`，保证先撤下游配置再撤上游账号。同层任务之间无依赖关系，按登记序号稳定排序。

取消后：包状态 `cancelled`；`ExecuteTask/AddTask/DeclareGrant/Activate` 均返回 `ErrPackageCancelled`（`Activate` 对已取消包返回带 `PackageCancelled` 状态的结果与该错误）；`Cancel` 重复调用返回同一份报告，不会二次回滚或二次撤销；`RollbackReport` 随时可取回完整报告副本。

## 5. 并发与一致性模型

- `OrgOnboardingPackage` 内部一把 `sync.Mutex` 保护全部包账本；每个公开操作在临界区内完成“校验 + 状态落账 + 清单构建”，任务执行、授权激活、取消对同一包严格串行，激活与取消不会交错。
- `Activate` 与 `Cancel` 都在同一临界区内一次性翻转包状态与整份授权清单；`Grants/Package/Tasks/Task/RollbackReport` 均在锁内返回值或深拷贝切片，调用方无法改写服务内账本，读者永远看不到“一半 active 一半 pending 又被撤销”的中间态。
- 重复激活幂等：已 `active` 的包再次 `Activate` 直接返回当前完整清单，不重复发放授权、不重复计数；并发的激活/取消竞争下，最终授权状态全部一致（全部 `active` 后被撤销为 `revoked`，或取消先发生则全部 `pending_activation`），授权条数不变。
- 不同包之间状态完全隔离，幂等键、任务表、授权表、报告均按包持有。

## 6. 逐条解释与审计

`ExplainGrants(packageID) []GrantExplanation` 对授权清单按人逐条给出解释，每条包含 `PersonID / TaskID / TaskStatus / GrantStatus / EffectiveAt / DeclaredAt / ActivatedAt / RevokedAt / Reason`：

- 待激活且任务未成功：说明关联任务状态/层级与失败原因，以及生效时刻之前一律不放出；
- 待激活且任务已成功：说明“任务成功不等于授权发放”，等待绝对生效时刻统一激活；
- 已激活：指回关联任务、生效时刻与实际激活时刻；
- 已撤销：指回激活时刻、包取消时刻与撤销时刻，说明是撤销而非删除；
- 取消前未激活：说明包在生效点前取消、授权从未发放、记录保留。

`CancelReport.Steps` 与 `GrantExplanation` 让回滚报告不止于数量：每个任务标识都有处置分类与回收去向（回滚动作或 `recycle-ticket:` 回收单），每条授权都能指回具体任务和生效/撤销时刻。

## 7. 错误哨兵与上限

| 错误 | 触发场景 |
| --- | --- |
| `ErrPackageNotFound` | 包/别名不存在时访问任一入口 |
| `ErrPackageExists` | 同一 `packageID` 被不同人员或不同生效时刻复用 |
| `ErrTaskExists` | 包内任务标识重复 |
| `ErrTaskNotFound` | 执行/查询不存在的任务，或授权关联不存在的任务 |
| `ErrDependencyNotFound` | 新增任务引用未登记依赖 |
| `ErrDependencyCycle` | 自依赖或依赖图成环 |
| `ErrTaskBlocked` | 执行时前置未成功（失败结论落定→本任务 blocked；前置未结论→保持 pending 拒绝） |
| `ErrTasksIncomplete` | 到生效日但仍有任务未成功 |
| `ErrNotEffectiveYet` | 激活调用时刻早于包生效绝对时刻 |
| `ErrPackageCancelled` | 已取消包上的登记/执行/声明/激活，或对已取消任务执行 |
| `ErrPackageActive` | 已激活包上继续登记任务/声明授权，或调整生效日 |
| `ErrGrantExists` | 同包重复声明同一授权标识 |
| `ErrLimitExceeded` | 任务数超过 `MaxTasksPerPackage=64` 或授权条数超过 `MaxGrantsPerPackage=128` |
| `ErrInvalidArgument` | 关键标识为空或推迟时刻为零值 |

所有哨兵均可用 `errors.Is` 判定；包装错误使用 `%w` 保留链路。

## 8. 本地验证

在题包根目录（模块 `gsb/batch55-go-app-org-08`）执行：

```bash
go build ./...
go vet ./...
go test ./...
go test -race ./...
```

- `tests/test_org_onboarding_package_test.go`：题面随附的 15 个契约用例，全部通过。
- `tests/zz_edge_flow_test.go`：交付补充的 15 个边界/硬约束用例，覆盖幂等重复提交、包不存在全入口、环/重复哨兵、失败原因归属、补办恢复、生效日推迟、激活门控顺序、重复激活幂等、逆层级回滚顺序与回收单去向、取消前后授权解释、注册上限、快照副本隔离、32 写者 + 8 读者并发激活/取消串行化（`-race` 通过）、跨包隔离。

若本机默认 `GOCACHE` 目录只读，可临时指定：`GOCACHE=/tmp/gocache go test ./...`。
