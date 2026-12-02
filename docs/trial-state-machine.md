# 增长试用状态转移说明

模块 `gsb/batch55-go-app-growth-05`（包名 `task`），实现文件 `growth_trial_conversion.go`，核心类型 `GrowthTrialConversion`。本说明面向增长运营周报与客服逐单核查，覆盖**起算、延长、转付费、到期、冷却**五段状态转移，并给出转付费折算样例，以及**账户合并**与**试用中降级**两条边界口径。

## 1. 时间口径（一切自然日以账户登记时区为准）

- 账户时区由 `RegisterAccount(accountID, timezone, registeredAt)` 的 `timezone` 指定（IANA 名称，如 `UTC`、`Asia/Shanghai`、`America/New_York`）；时区无法加载时返回 `ErrInvalidTimezone`，账户不建立。
- 试用锚点是**首个合格使用时刻** `QualifiedAt`：第一次 `RecordQualifiedUse` 写入，之后的合格使用只记录、不移动起点。
- 基础试用 14 天。设起算时刻在账户时区的日历日为 `D`，则：
  - `StartAt = QualifiedAt`（与 `StartTrial(accountID, at)` 传入的 `at` 无关；`at` 再晚也以首个合格使用为准）；
  - `ExpiresAt = D 加 13 个自然日的 23:59:59（账户时区）`，即 `D … D+13` 共 14 个自然日，**起算当天计为第 1 天**。
- 合格使用时刻早于注册时刻时，以合格使用为准，不补算“注册到首次使用”之间的天数。
- 剩余天数按账户时区自然日折算：`剩余 = 到期日历日 − 折算日历日 + 1`（起算日与到期日都计入）。折算时刻已过到期日时记 `0`，不产生负天数。
- 跨时区示例：账户时区 `Asia/Shanghai`，首个合格使用为 `2026-01-01T02:00:00Z`（即北京时间 `2026-01-01 10:00`），则到期时刻为 `2026-01-14 23:59:59 +08:00`（对应 `2026-01-14 15:59:59 UTC`），而不是 UTC 口径的 `2026-01-14 23:59:59 UTC`。

## 2. 五段状态转移图

```text
(账户不存在)
   │  RegisterAccount(id, timezone, registeredAt)
   │  只建立账户与时区，不启动试用
   ▼
┌──────────────┐
│ not_started  │  Status() = "not_started"
└──────┬───────┘
       │  RecordQualifiedUse(id, at)  ← 首次合格使用 = 唯一锚点
       │  StartTrial(id, at)          ← 没有合格使用 → ErrNoQualifiedUse
       ▼
┌───────────────────────────────────────────────┐
│ 段一 · 起算：active                            │
│   StartAt    = 首个合格使用时刻                 │
│   ExpiresAt  = 起算日 + 13 个自然日 23:59:59   │
│               （账户时区，基础 14 个自然日）     │
└──────┬───────────────────────────────┬───────┘
       │ Extend(id, days, at)          │ Convert(id, plan, at)
       │ （段二 · 延长）                │ （段三 · 转付费）
       ▼                               ▼
┌─────────────────────┐   ┌──────────────────────────────┐
│ 段二 · extended      │   │ 段三 · converted（终局 A）     │
│ 到期日只向后叠加天数  │   │ 试用立即结束                  │
│ 起点 StartAt 不变    │   │ Conversion{Plan,             │
│ 延期链 Extensions[]  │   │   CreditedDays=N, At} 同账写入│
│ 硬边界：             │   │ N = 按自然日折算的剩余天数    │
│  · 每次 1..14 天     │   │ 写入付费周期，不折现、不退现  │
│  · 最多 2 次         │   │ 之后 Extend/Start/Expire 全拒 │
│  · 合计 ≤ 14 天      │   └──────────────┬───────────────┘
└──────────┬──────────┘                  │
           │ 仍可继续 Extend（受同上边界） │ Convert 与 Expire 争同一终局：
           │ Expire(id, at) 且 at≥到期    │ 先提交者生效，失败方整单拒绝、
           ▼                               │ 不改动试用记录
┌──────────────────────────────────────────────────┐
│ 段四 · 到期 → 段五 · 冷却：cooldown（终局 B）       │
│   Expire 在到期前调用 → ErrTrialNotExpired，状态不变│
│   到期后 Expire 成功：                            │
│     Status        = "cooldown"                    │
│     ReadOnly()    = true（账户数据保留、只读）     │
│     CooldownUntil = ExpiresAt + 180 个自然日       │
│   冷却期内 StartTrial(at < CooldownUntil)          │
│     → ErrCooldownActive（重新申请直接拒绝）         │
│   冷却期内 Convert → ErrInvalidTrialState（争终局失败）│
│   重复 Expire → 幂等无操作，冷却不重复延长          │
│   at ≥ CooldownUntil：180 天硬边界解除，            │
│     才允许新的试用判定（新试用申请按新试用单受理）  │
└──────────────────────────────────────────────────┘
```

状态与入口对照：

| 状态 | 含义 | 允许的关键操作 | 拒绝要点 |
| --- | --- | --- | --- |
| `not_started` | 已注册、未起算 | `RecordQualifiedUse`、`StartTrial` | 无合格使用启动 → `ErrNoQualifiedUse`；重复注册 → `ErrAccountExists` |
| `active` | 14 天基础试用中 | `Extend`、`QuoteRemaining`、`Convert`、到期后的 `Expire` | 重复启动 → `ErrTrialAlreadyStarted` |
| `extended` | 已叠加合法延期 | 继续 `Extend`（受次数/合计约束）、`QuoteRemaining`、`Convert`、`Expire` | 超限延长 → `ErrExtensionLimit`/`ErrExtensionTooLong`/`ErrInvalidDays`，当次拒绝且原链不变 |
| `converted` | 已转付费（终局） | 查询、快照 | `Extend` → `ErrTrialNotActive`；`StartTrial`/`Expire` → 状态类拒绝（`ErrInvalidTrialState`/`ErrTrialAlreadyStarted`） |
| `cooldown` | 到期后 180 天冷却（终局） | 查询、`ReadOnly`、快照；重复 `Expire` 幂等 | 冷却窗内 `StartTrial` → `ErrCooldownActive`；`Convert` → `ErrInvalidTrialState` |

## 3. 转付费折算样例（客服可逐单复述）

以公开用例的标准账户为例（时区 `UTC`）：

| 时刻（UTC） | 操作 | 台账结果 |
| --- | --- | --- |
| `2026-01-01 10:00:00` | `RegisterAccount("acc-1", "UTC", registeredAt=2026-01-01 10:00)` | 仅建档；**试用不启动** |
| `2026-01-01 10:00:00` | `RecordQualifiedUse("acc-1", 2026-01-01 10:00)` | 首个合格使用 → 锚点 `QualifiedAt` |
| `2026-01-01 12:00:00` | `StartTrial("acc-1", 2026-01-01 12:00)` | `StartAt = 2026-01-01 10:00:00`（不采用传入的 12:00）；`ExpiresAt = 2026-01-14 23:59:59` |
| `2026-01-10 08:00:00` | `Convert("acc-1", "pro", 2026-01-10 08:00)` | 折算剩余 **5 天**，写入 pro 付费周期；状态 → `converted` |

折算日格（账户时区自然日，起算当天计 1）：

```text
自然日   01-01 01-02 01-03 01-04 01-05 01-06 01-07 01-08 01-09 01-10 01-11 01-12 01-13 01-14
计日      1     2     3     4     5     6     7     8     9    [10]   [11]   [12]   [13]   [14]
                                                              ↑ 转付费当日                  ↑ 到期日
剩余区间（01-10 至 01-14，含两端）= 14 − 10 + 1 = 5 天
```

返回的折算记录：

```go
&Conversion{Plan: "pro", CreditedDays: 5, At: time.Date(2026,1,10,8,0,0,0,time.UTC), Status: "converted"}
```

这正对应两类投诉的修复口径：

- “注册当天就算试用开始，两天后才第一次打开编辑器”——起算只认**首个合格使用**（本例 01-01 10:00 就是首次打开编辑器的时刻；若注册与首次使用不同日，锚点也是使用时刻而非注册时刻），注册本身绝不启动试用。
- “试用中升级付费，剩余天数清零、续费周期从升级当天重算”——`Convert` 把按自然日折算的剩余 **5 天**作为付费周期额度同账写入，续费周期不从升级时刻清零重算；不折现、不退现。

带延期的折算样例（快照恢复用例同源数据）：

- 起算与到期同上；`Extend("acc-1", 7, 2026-01-02)` 后 `ExpiresAt = 2026-01-21 23:59:59 UTC`，`StartAt` 仍为 `2026-01-01 10:00:00`，延期链 1 条（7 天）。
- `2026-01-10 08:00` 转付费：剩余 = `01-10 … 01-21` 含两端 = **12 天**，即 `CreditedDays = 12`。
- 再延长 7 天（第二次）后到期为 `2026-01-28 23:59:59`；第三次延长、单次 15 天、或 `14+1` 使合计超过 14 天的请求均被拒绝，到期日与延期链保持不变。

## 4. 到期与 180 天冷却

- 到期操作有时间前置：`Expire(id, at)` 仅在 `at >= ExpiresAt`（绝对时刻比较，时区已在到期时刻计算中固化）时成功；`at < ExpiresAt` 返回 `ErrTrialNotExpired`，状态保持 `active/extended`。例如 `2026-01-14 00:00 UTC` 调用仍早于 `2026-01-14 23:59:59`，拒绝。
- 成功进入冷却：`CooldownUntil = ExpiresAt.AddDate(0, 0, 180)`。标准账户为 `2026-01-14 23:59:59 UTC + 180 天 = 2026-07-13 23:59:59 UTC`。冷却锚定**到期时刻**，而不是 `Expire` 操作的调用时刻（01-15 调用不会把冷却起点推到 01-15）。
- 冷却期内（`StartTrial` 的 `at < CooldownUntil`）重新申请试用返回 `ErrCooldownActive`，账户数据保留且 `ReadOnly() = true`。
- `Expire` 只推进一次：已处于 `cooldown` 时重复调用为幂等无操作，`CooldownUntil` 与首次一致，不会因重复到期而把冷却再延长 180 天。
- 冷却窗结束（`at >= CooldownUntil`）后，180 天硬边界解除，系统才允许对新的试用申请做判定；冷却期内“直接放行”的旧行为已被该闸门取代。

## 5. 边界一：账户合并

账户合并属于账户主数据/归并流程（公开入口中没有 `Merge` 方法；合并结果写入本试用账时必须遵循以下口径）：

- **起点取较早者**：合并后试用锚点取合并双方 `StartAt`（即各自首个合格使用时刻）中的较早者 `min`，不平均、不以后注册/后发起方为准。
- **剩余天数不叠加**：合并后的剩余天数只按“较早起点推导出的到期口径（含该试用单自身的合法延期链）”在合并判定时刻折算**一次**；A 单剩余天数与 B 单剩余天数不得相加，B 单未消耗的试用额度不迁入合并单。
- 示例（UTC，合并判定日 `2026-01-10`）：

  | 账户 | 首个合格使用（起点） | 基础到期日 23:59:59 | 01-10 折算剩余 |
  | --- | --- | --- | --- |
  | A | `2026-01-01 10:00` | `2026-01-14` | 5 天（01-10…01-14） |
  | B | `2026-01-05 10:00` | `2026-01-18` | 9 天（01-10…01-18） |

  合并取较早起点 A（01-01），合并单到期口径为 A 的 `2026-01-14`（若 A 有合法延期则只叠加 A 自己的延期链），合并剩余为 **5 天**；不得写成 `5 + 9 = 14`。延长硬边界（最多两次、合计 14 天）是**单条试用链**的边界，合并不产生新的延长额度。

## 6. 边界二：试用中降级

- 试用中的版本/套餐降级（例如 Pro 试用降为 Starter）是订阅版本层事件，**不触发试用账的任何写操作**：`StartAt`、`ExpiresAt`、`Extensions` 链与冷却时间均保持不变。
- 降级**不重置起点、不补偿天数、不延长当前试用**；它只影响到期之后的版本权益（到期转正式、续费或冷却后重新开通时，按降级后的版本生效）。
- 试用内升级付费走 `Convert(plan, at)` 终局落地，折算天数与套餐版本无关，写入的 `Plan` 以转付费时刻的有效套餐为准；单纯的版本调整既不是 `Convert`，也不与 `Expire` 竞争终态。

## 7. 客服逐单核查对照

| 客服问题 | 调用 | 逐单说明取数 |
| --- | --- | --- |
| 试用从哪一刻起算？ | `Trial(id)` / `Status(id)` | `Trial.StartAt`（等于 `QualifiedAt`，首个合格使用）；`RegisterAccount` 的 `registeredAt` 仅为注册时刻，不参与起算 |
| 延长了几次、各几天？ | `Extensions(id)` 或 `Trial(id).Extensions` | 切片长度即次数；每条 `Extension{Days, At}` 给出天数与受理时刻；`Status="extended"` |
| 转付费折算了几天？ | `Convert` 返回值或 `Trial(id).Conversion` | `Conversion.CreditedDays` 即折算自然日数，`Plan` 为付费套餐，`At` 为转付费时刻；转前可用 `QuoteRemaining(id, at)` 试算 |
| 冷却期何时结束？ | `CooldownUntil(id)` / `ReadOnly(id)` / `Status(id)` | `CooldownUntil` 为到期时刻 +180 天的绝对时刻；`ReadOnly=true` 且 `Status="cooldown"` 表示冷却中 |

## 8. 一致性、并发与快照

- 同一本书的所有启动、延长、转付费、到期与查询由同一把互斥锁串行化；`Trial`/`Extensions` 返回的是锁内深拷贝视图，调用方修改返回值不会污染台账，查询也不会看到写了一半的延期链。
- `Convert` 先完成天数折算与记录构造，再在同一临界区把 `status=converted` 与 `conversion` 记录一起提交；任何校验/折算失败都在写入前返回，保证不会出现“试用已结束但付费周期未登记”的半态，折算记录与试用终态同账写入。
- 终局竞争（`Convert` 与 `Expire` 同一账户）只有一方提交成功，失败方返回 `ErrInvalidTrialState` 且不改动任何试用记录。
- `SnapshotTrial(id)` 导出自描述信封（`kind`/`version` + 时区名、注册时刻、首个合格使用、起点、到期、完整延期链、折算记录、冷却结束时刻）；`RestoreTrial(data)` 先反序列化并完整校验（信封、版本、状态枚举、时区可加载），通过后才落账。损坏载荷返回 `ErrSnapshotCorrupted` 且不破坏当前状态；恢复后起点、到期、延期链与折算记录与导出时一致。

## 9. 错误码与场景

| 错误 | 触发场景 |
| --- | --- |
| `ErrAccountNotFound` | 对未注册账户调用任何入口 |
| `ErrAccountExists` | 同一 `accountID` 重复注册 |
| `ErrInvalidTimezone` | 注册时区无法加载 |
| `ErrNoQualifiedUse` | 没有首个合格使用记录就 `StartTrial` |
| `ErrTrialAlreadyStarted` | 已有试用记录的账户再次启动（非冷却窗拦截场景） |
| `ErrTrialNotActive` | 未起算/非活跃态调用 `Extend`、`QuoteRemaining`、`Convert`、`Expire` |
| `ErrInvalidDays` | 延长天数 ≤ 0 |
| `ErrExtensionTooLong` | 单次延长 > 14 天 |
| `ErrExtensionLimit` | 延长超过 2 次，或累计天数超过 14 天 |
| `ErrTrialNotExpired` | 到期时刻之前调用 `Expire` |
| `ErrCooldownActive` | 180 天冷却窗内重新申请试用 |
| `ErrInvalidTrialState` | 已转付费后到期、或已冷却后转付费等终局冲突 |
| `ErrSnapshotCorrupted` | 快照载荷损坏/版本或时区不可用 |

## 10. 验证

在模块根目录执行：

```bash
go test ./... -count=1
```

公开用例 `tests/test_growth_trial_conversion_test.go` 的 15 个用例全部通过，`go test -race ./...` 同样通过；时区换算与夏令时、非法时区、快照损坏隔离、转付费/到期终局竞争、并发串行与视图拷贝隔离等边界，另经临时用例逐项验证。
