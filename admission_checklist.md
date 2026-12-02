# 采购供应商准入清单（内审交付）

- 模块：`gsb/batch55-go-app-procure-10`（Go 1.23，仅标准库）
- 核心源码：`procure_supplier_onboarding.go`，包 `task`，类型 `ProcureSupplierOnboarding`
- 给定验收测试：`tests/test_procure_supplier_onboarding_test.go`（15 个用例，未修改）
- 加固测试：`tests/procure_hardening_test.go`（13 个补充用例：银行账户命中、无效/重复裁决、未知资质、激活重校验回退、暂停重激活、64 路并发激活、快照原子性、副本隔离与排序等）
- 清单重建程序：`cmd/audit/main.go`（驱动真实 API 重建三起事故，29 条断言）
- 机器生成报告：`artifacts/admission_checklist_report.txt`
- 一键复跑：`bash scripts/verify.sh`（gofmt + vet + 全量测试 `-count=1` + `-race` + 审计重建）

## 1. 准入清单（审计抽取时刻 2026-06-15 09:00 UTC，每个供应商一行）

品类配置 `electronics` 必需资质：`q-iso`（质量体系）、`q-warranty`（质保声明）；补件上限 `MaxResubmits=3`。缺失/过期列按审计时刻读取**当前**资质记录——同一资质项只保留替换后的唯一凭证，校验不会再看到旧资质。

| 供应商ID | 名称 | 品类 | 缺失或过期资质 | 补件次数 | 重复复核结论 | 当前状态（准入案 / 供应商） |
| --- | --- | --- | --- | --- | --- | --- |
| `A-WARRANTY-MISSING` | 华宇电子 | electronics | 缺失 `q-warranty`（质保声明未入袋） | 1 | 无 | 待补件 `pending_supplement` / 潜在 `potential` |
| `B-OLD-VENDOR` | 恒信五金（库内老供应商） | electronics | 无（两项均有效） | 0 | 无（被 `B-BANK-TWIN` 以银行账户命中） | 已合格 `qualified` / 活跃 `active` |
| `B-BANK-TWIN` | 恒信关联贸易 | electronics | 缺失 `q-iso`；缺失 `q-warranty` | 0 | 银行账户命中 `B-OLD-VENDOR`（`BA-BANK-62220001` 相同、法定主体不同）→ `pending` 待裁决 | 重复复核中 `duplicate_review` / 潜在 `potential` |
| `B-LEGAL-TWIN` | 恒信五金重登记 | electronics | 缺失 `q-iso`；缺失 `q-warranty` | 0 | 法定主体命中 `B-OLD-VENDOR`（`LE-HENGXIN-CO` 相同）→ `pending` 待裁决 | 重复复核中 `duplicate_review` / 潜在 `potential` |
| `C-CERT-EXPIRED` | 精工质量 | electronics | 过期 `q-iso`（有效期至 2026-05-21，审计时刻已过期） | 0 | 无 | 已合格 `qualified` / 暂停 `suspended`（巡检原因含过期项与到期时刻） |
| `D-HEALTHY` | 安泰电子 | electronics | 无（两项均有效） | 0 | 无 | 已合格 `qualified` / 活跃 `active` |
| `E-LIMIT-REJECTED` | 无源贸易 | electronics | 缺失 `q-iso`；缺失 `q-warranty` | 3 | 无 | 已拒绝 `rejected` / 潜在 `potential` |

清单逐行可解释性：

- `A-WARRANTY-MISSING` 停在待补件，是因为当前资质表里只有 `q-iso`、没有 `q-warranty`；`Validate` 累加 1 次补件并停在 `pending_supplement`，此时 `Activate` 必然返回 `ErrNotQualified`——“袋里少了质保声明却显示合格准备激活”在链路上不可能发生。
- `B-BANK-TWIN` / `B-LEGAL-TWIN` 停在 `duplicate_review`，重复结论精确到命中维度（`bank_account` / `legal_entity`）与被命中供应商；裁决前 `Validate` 与 `Activate` 都返回 `ErrDuplicateReview`，供应商记录保持 `potential`，因此库里不可能在裁决前出现第二条活跃档案。
- `C-CERT-EXPIRED` 出现在清单里是因为巡检按传入时刻重算有效期，`q-iso` 过期即把活跃供应商转 `suspended` 并记录原因与时刻；补件次数为 0 是因为它当初的 `Validate` 确实通过，失活由巡检/激活重校验负责，不占用补件轮次。
- `E-LIMIT-REJECTED` 三次校验均缺件，`Attempts=3 >= MaxResubmits`，准入案转 `rejected`，激活返回 `ErrCaseRejected`。

## 2. 三起事故的封闭机制

| 事故 | 根因（骨架缺失的行为） | 本实现的封闭点 | 证据 |
| --- | --- | --- | --- |
| 袋一：少质保声明，案子却合格待激活 | 登记后没有逐项强制校验，或校验读了旧/重复资质 | `Validate` 对每个必需项检查“存在且 `ValidUntil >= now`”；缺失/过期即 `pending_supplement` 并累加 `Attempts`；`Activate` 除要求 `qualified` 外，在同一临界区重跑全部资质校验，任一问题退回 `pending_supplement` 并返回 `ErrNotQualified`。同一资质项替换为单条当前记录，校验只认新凭证 | `TestMissingQualificationStaysPending`、`TestExpiredQualificationDoesNotCount`、`TestActivateRequiresQualified`、`TestHardeningReplacementThenValidateSeesNewDoc`、`TestHardeningActivationRecheckExpiryRollback` |
| 袋二：银行账户与老供应商相同，两条活跃档案 | 登记时未做主体/账户比对，重复主体可直接走到激活 | `Register` 在同一临界区按法定主体优先、银行账户次之扫描既有档案；命中即 `duplicate_review/pending` 并记录 `MatchedOn` 与 `MatchedSupplierID`（同账户不同主体也算）。`ResolveDuplicate` 只接受 `keep`/`reject`，非法值或重复裁决返回 `ErrInvalidDecision` 且不改状态；未裁决时 `Validate`/`Activate` 返回 `ErrDuplicateReview`；`reject` 置 `rejected`，后续激活返回 `ErrCaseRejected`；`keep` 回 `screening` 重走校验链 | `TestDuplicateLegalEntityEntersReview`、`TestDuplicateRejectRejectsCase`、`TestDuplicateKeepReturnsToScreening`、`TestActivateBlockedWhileDuplicatePending`、`TestHardeningBankAccountMatchDifferentLegalEntity`、`TestHardeningInvalidAndRepeatedDecision` |
| 袋三：体系证书过期仍活跃，审计抽到才发现 | 激活后没有到期巡检，激活时也不重新校验 | `SweepExpired(now)` 按传入时刻只检查 `active` 供应商的必需资质，任一缺失/过期即转 `suspended`，写入 `SuspendedAt` 与含过期项/到期时刻的 `SuspendReason`，返回暂停数；`Suspend` 只作用于活跃供应商，否则 `ErrSupplierState`。`Activate` 提交内必须重新校验，暂停户重激活同样走完整校验，不沿用暂停前结论 | `TestSweepExpiredSuspendsSupplier`、`TestSuspendActiveSupplier`、`TestHardeningSweepOnlyActiveAndRecordsReason`、`TestHardeningSuspendedReactivationRedoesChecks` |

## 3. 状态机与不变量

- 准入案：`screening` →（校验失败）`pending_supplement` →（补件后校验通过）`qualified`；失败轮次 `Attempts` 达到 `MaxResubmits`（配置为 3，非正值回退 3）→ `rejected`。登记命中重复主体时直接进入 `duplicate_review`：`keep` → `screening`，`reject` → `rejected`。`rejected` 为终态。
- 供应商：登记即建 `potential`；只有 `qualified` 且激活提交内重新校验全部有效时才转 `active` 并写 `ActivatedAt`；`Suspend`/`SweepExpired` 转 `suspended` 并保留原因与时刻；暂停户补件、重新 `Validate` 后可再次 `Activate`，激活时刻刷新为当前时钟。
- 临界区：单个 `sync.Mutex` 保护全部 map 与状态迁移；资质替换、补件计数、校验、复核裁决、激活、巡检、快照均在锁内完成。并发 64 路 `Activate` 同一合格供应商时，首个调用完成状态翻转，其余看到 `active` 返回 `ErrSupplierState`，成功数恒为 1（`-race` 下通过）。
- 副本语义：`CaseState`/`SupplierState` 返回值副本，`Qualifications` 返回按 `ItemCode` 稳定排序的新切片；查询路径不做任何状态写入。
- 快照：JSON 信封带格式魔数与版本，保存准入案（含资质、合格/拒绝/登记时刻）、重复复核、`Attempts` 与供应商状态/暂停信息及时钟。`Restore` 先完整解码并构建新 map，全部通过后才在锁内整体替换；损坏或外来载荷返回 `ErrBadSnapshot`，现有内容不变。恢复后复核裁决与补件计数保持。

## 4. 复跑方式

```bash
bash scripts/verify.sh
# 或分步：
GOCACHE=/tmp/gocache-uid64786 go test ./... -count=1
GOCACHE=/tmp/gocache-uid64786 go test ./... -count=1 -race
GOCACHE=/tmp/gocache-uid64786 go run ./cmd/audit
```

在本沙箱内默认 Go 构建缓存目录只读，需把 `GOCACHE` 指到 `/tmp`（脚本已内置默认值）。
