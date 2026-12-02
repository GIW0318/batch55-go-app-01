# 处理者协议签署与活动准入对照表（合规抽查交付）

- 模块：`gsb/batch55-go-app-privacy-10`（Go 1.23，仅标准库）
- 源码：`privacy_processing_agreement_gate.go`，包 `task`，核心类型 `PrivacyProcessingAgreementGate`
- 验收：`tests/test_privacy_processing_agreement_gate_test.go`（给定 15 例，未修改，全部通过）
- 加固：`tests/privacy_hardening_test.go`（12 例边界/并发/快照用例，全部通过，`-race` 干净）
- 重建程序：`cmd/audit/main.go` 驱动真实 API 复现三起事故并生成下表；机器报告见 `artifacts/privacy_agreement_checklist_report.md`
- 一键复跑：`bash scripts/verify.sh`

审计基准时钟 `2026-06-08 10:00 UTC`。条款集：`v1=[clause-lawful-basis, clause-data-subject-rights, clause-retention]`；复核中注册 `v2` 新增 `clause-cross-border-transfer`。必附附件配置：`scope-data=[att-dp-note（数据处理说明）, att-dpia（个人信息保护影响评估）]`，`scope-new=[att-new-term]`，`scope-revoke=[att-rev-breach]`。

## 一、签署一致性与冻结对照

| 协议 ID | 处理者 / 范围 | 条款集版本（引用→签署时当前） | 必附附件是否齐全 | 冻结数（条款 / 附件） | 有效期至 (UTC) | 状态 | 签署 / 终止时刻 (UTC) | 签署校验结论 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `ag-missing-note` | `proc-omega` / `scope-data` | v1 → v1 | 否：缺 `att-dp-note`（数据处理说明） | 0 / 0（未冻结） | 2026-06-09 10:00 | `pending_signature` 待签署 | — | `Sign` 返回 `ErrMissingAttachment`，协议停在待签署；事故一在链路上不可能生效 |
| `ag-ghost-clause` | `proc-omega` / `scope-data` | v1 → v1 | 是（两份必附均在） | 0 / 0（未冻结） | 2026-06-09 10:00 | `pending_signature` 待签署 | — | `att-dpia` 引用 `clause-ghost-not-in-set`，v1 中不存在 → `ErrUnknownClause`，停在待签署；事故二被拦截 |
| `ag-master` | `proc-omega` / `scope-data` | v1 → v1 | 是（`att-dp-note`→合法依据、`att-dpia`→主体权利） | 3 / 2 | 2026-06-09 10:00 | `expired` 已到期 | 签署 2026-06-08 10:00；到期扫描终止 2026-06-09 11:00 | 校验通过后冻结 v1 全部 3 条条款与 2 份附件并生效，记 `signed` 审计；v2 改版/移出条款后冻结不变，增删附件一律 `ErrAgreementSigned` |
| `ag-dup` | `proc-omega` / `scope-data` | v1 → v1 | 是 | 0 / 0（未冻结） | 2026-06-09 10:00 | `pending_signature` 待签署 | — | 同处理者+范围已有有效 `ag-master`，`Sign` 在同一临界区判定 → `ErrAgreementConflict`；两份有效协议并存被杜绝 |
| `ag-stale` | `proc-omega` / `scope-data` | v1 → 签署时当前 v2 | 是 | 0 / 0（未冻结） | 2026-06-09 10:00 | `pending_signature` 待签署 | — | 协议在 v1 下提交待签，条款集改版为 v2 后签署 → `ErrClauseSetStale`（行为 5） |
| `ag-newscope` | `proc-omega` / `scope-new` | v2 → v2 | 是（`att-new-term`） | 4 / 1 | 2026-06-11 10:00 | `effective` 有效 | 签署 2026-06-08 10:30 | 更换业务范围后按新范围配置与 v2 独立签署；新范围活动只认本协议 |
| `ag-renew` | `proc-omega` / `scope-data` | v2 → v2 | 是（两份必附，引用均在 v2） | 4 / 2 | 2026-06-11 10:00 | `effective` 有效（补签） | 签署 2026-06-09 11:00 | 前置 `ag-master` 已到期，补签在同一临界区完成提交+校验+冻结+生效；仅对未来活动开放准入 |
| `ag-breach` | `proc-breach` / `scope-revoke` | v2 → v2 | 是（`att-rev-breach`→保存期限条款） | 4 / 1 | 2026-06-10 12:00 | `revoked` 已撤销 | 签署 2026-06-09 12:00；撤销终止 2026-06-09 12:00 | 因“越权向第三方提供个人数据”被撤销，`revoked` 审计留存动作、原因与时刻；再撤销/撤草稿均 `ErrAgreementState` |
| `ag-breach-draft` | `proc-breach` / `scope-revoke` | v2 | 否（未挂附件） | 0 / 0 | 2026-06-10 12:00 | `draft` 草稿 | — | 非有效协议撤销 → `ErrAgreementState` |

## 二、每项活动的准入 / 阻断依据

| 活动 ID | 处理者 / 范围 | 命中协议 | 状态 | 登记 / 完成时刻 (UTC) | 准入或阻断依据 |
| --- | --- | --- | --- | --- | --- |
| `act-001` | `proc-omega` / `scope-data` | `ag-master` | `completed` 已完成 | 登记 2026-06-08 10:00；完成 10:30 | 准入：按处理者+范围匹配到当时唯一有效且在有效期内的 `ag-master`；完成时刻写入记录，重复完成幂等返回已完成 |
| `act-002` | `proc-omega` / `scope-data` | `ag-master` | `completed` 已完成 | 登记 2026-06-08 10:00；完成 2026-06-09 11:00 | 准入发生在到期前；`ExpireAgreements(2026-06-09 11:00)` 把 `ag-master` 转 expired 后，已登记活动仍可完成（行为 9） |
| `act-scope-new` | `proc-omega` / `scope-new` | `ag-newscope` | `admitted` 已准入 | 登记 2026-06-08 10:30 | 范围切换后新范围只按 `ag-newscope` 准入；`Activities("proc-omega","scope-data")` 不含本活动（范围隔离，行为 7） |
| `act-003` | `proc-omega` / `scope-data` | — | `blocked` 已阻断 | 登记 2026-06-09 11:00 | 阻断依据：`ag-master` 截止 2026-06-09 10:00 不晚于扫描时刻 11:00，已转 expired，无有效协议；原因写明协议 ID 与到期时刻。补签 `ag-renew` 后再次 `CompleteActivity("act-003")` 仍返回 `ErrActivityBlocked`，同 ID 重复登记返回 `ErrActivityExists` |
| `act-004` | `proc-omega` / `scope-data` | `ag-renew` | `admitted` 已准入 | 登记 2026-06-09 11:00 | 补签协议 `ag-renew` 生效后的**未来**新活动，按 v2 新冻结清单准入到 `ag-renew`；不回溯任何历史阻断 |
| `act-rev-1` | `proc-breach` / `scope-revoke` | `ag-breach` | `completed` 已完成 | 登记 2026-06-09 12:00；完成 12:00 | 撤销前已准入的未开始活动按已登记处理；`Revoke` 后仍可完成（行为 10） |
| `act-rev-new` | `proc-breach` / `scope-revoke` | — | `blocked` 已阻断 | 登记 2026-06-09 12:00 | 阻断依据：`ag-breach` 已于 12:00 撤销，原因“处理者越权向第三方提供个人数据，合规复核认定违反处理者协议第 3 条”；新活动立即阻断，完成返回 `ErrActivityBlocked` |

## 三、两道门独立的关键证据

- 签署一致性门（`SubmitForSignature` → `Sign`）负责：条款集版本等于当前版本、必附附件齐全、引用条款存在于所选条款集、同处理者+范围唯一有效协议；通过后在同一临界区冻结条款与附件、写 `signed` 审计并转有效。
- 活动准入门（`AdmitActivity` / `CompleteActivity`）只按处理者+范围匹配**当前有效**协议；无协议时落一条带原因的 `blocked` 活动记录，且该记录独立留存、不被任何签署动作改写。
- 对照表中 `act-003` 在补签 `ag-renew` 之前阻断、补签之后依旧阻断（`CompleteActivity` 始终 `ErrActivityBlocked`），而新活动 `act-004` 正常准入——没有出现“补签后恢复已阻断活动”，证明两道门没有被合并成一道。
- 并发不变量：64 路并发签同一待签协议仅 1 个成功；32 路并发签同一处理者+范围的两份待签协议仅 1 个成功、最终恰好 1 份 effective（`go test -race` 通过，重复 20 次无抖动）。
- 快照原子性：`Snapshot` 保存条款集、协议（含冻结清单）、活动与审计；`Restore` 先完整解码校验并构建新状态，全部通过后才在锁内整体替换；`{broken`、空串、`{}`、`null`、非快照文本均返回 `ErrBadSnapshot` 且现有内容不变；恢复后 expired/revoked/effective 状态与 blocked 活动及 `ErrActivityBlocked` 行为保持。

## 四、状态机与实现约定

- 协议状态：`draft` → `pending_signature` → `effective` →（`ExpireAgreements` 到点）`expired` 或（`Revoke`）`revoked`；`expired`/`revoked` 为终态，任何方法都不会把它们改回有效；补签是**新建**一份协议。
- 签署只从 `pending_signature` 执行；重复 `SubmitForSignature` 保持待签署；非草稿/待签的附件增删与签署按状态返回 `ErrAgreementSigned`（已签署冻结，含其后到期/撤销）或 `ErrAgreementState`。
- 兼容验收流的补签一步路径：当同一处理者+范围存在已 `expired`/`revoked` 的前序协议时，对**草稿**补签可在同一个临界区内原子完成“提交→校验→冻结→生效”（对应给定用例 `TestResignDoesNotRestoreBlockedActivity` 直接 `Sign("ag-2")`）；无终止前序时草稿直接签署仍返回 `ErrAgreementState`（对应 `TestCreateAgreementStartsDraft`）。
- 时钟由 `SetNow` 注入；`Sign`/`AdmitActivity`/`CompleteActivity`/`Revoke` 的时间戳取注入时钟，`ExpireAgreements(now)` 以入参时刻为准，截止时刻 `<= now` 即到期。
- 全部状态由单个 `sync.Mutex` 保护；所有查询返回深拷贝（条款切片、附件切片），调用方改写返回值不影响门内状态。

## 五、复跑

```bash
export GOCACHE=/tmp/gocache-privacy-uid64787 GOPATH=/tmp/gopath-privacy-uid64787 GOTMPDIR=/tmp
go test ./... -count=1          # 15 个给定用例 + 12 个加固用例
go test ./... -count=1 -race    # 竞态检测
go run ./cmd/audit artifacts/privacy_agreement_checklist_report.md
bash scripts/verify.sh          # gofmt + vet + 全量测试 + race + 对照表重建
```
