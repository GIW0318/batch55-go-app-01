# 客户偏好变更的时间点留痕、补录禁区与同意范围校验

## 题面

内审在抽样客户偏好变更时翻出一条无法解释的时间线：客户上周明确要求只收邮件，系统却在三天后补录了一条更早生效的“短信开启”，把当时已经生效的区间整段盖住；回查当期页面又只看到今天的值。问题落在模块 `gsb/batch55-go-app-crm-10` 的 `crm_preference_audit.go`，类型为 `CrmPreferenceAudit`，需要把客户偏好变更做成可回放、不可覆盖的留痕，并把客户同意书作为写入闸门。

对外入口保持以下签名：`NewCrmPreferenceAudit(AuditOptions) *CrmPreferenceAudit`；`DeclareConsent(ConsentScope) error`；`NarrowConsent(customerID string, keepKeys []string) error`；`RevokeConsent(customerID string) error`；`Propose(PreferenceChange) (PreferenceChangeEntry, error)`；`ValidateConsent(entryID string) (bool, error)`；`CommitEntry(entryID string) (PreferenceChangeEntry, error)`；`ResolveAt(customerID, key string, at time.Time) (string, bool, error)`；`History(customerID, key string) ([]PreferenceChangeEntry, error)`；`RevokeFuture(customerID, key string, from time.Time) (int, error)`；`Rejections(customerID string) ([]PreferenceChangeEntry, error)`；`ArchivedCount(customerID string) int`。

需要落实的行为与边界：

1. 条目只追加不修改。Propose 生成“已登记”条目；ValidateConsent 将条目置为“校验中”并返回同意范围判定；CommitEntry 只对通过校验的条目置为“已生效”，已经生效的条目字段不得被后续调用改写。
2. 同一客户同一偏好键的生效区间不得重叠。补录只能落在过去，补录时刻不在过去时提交返回 `ErrInvalidArgument`；补录区间可以从更早时刻开始，但不得覆盖任何已生效时刻；若补录区间与已有生效区间相交，CommitEntry 返回 `ErrIntervalOverlap`，原条目与按时间点查询的结果保持不变。
3. 查询按生效时刻解析。ResolveAt 对任意历史时间点返回当时生效的唯一值；当前值不能代替历史值，同一时刻不能解析出两条生效值，区间之间留有空隙时返回未找到；只按区间解析，不做组织强制、类别继承或覆盖栈求值。
4. 变更超出客户同意书范围时只登记拒绝记录，不产生生效条目；Rejections 能看到该条记录及原因，CommitEntry 对其返回 `ErrEntryRejected`。
5. 同意撤回后，新变更一律登记为拒绝，不得再写入新的生效条目；撤回同意不回溯删除已有生效条目，只拦截撤回之后的登记；收窄同意只保留明确列出的偏好键。
6. 同刻到达的排序：同一客户同一偏好键在同一生效时刻只允许一条，实时变更优先占位，补录与实时变更同刻到达时补录转拒绝；两条同为补录时保留先登记的一条。
7. 同意范围收窄时，已经排期但尚未生效的条目按登记时刻的同意口径继续生效，收窄只拦截之后登记的条目。
8. RevokeFuture 撤回生效时刻晚于给定时刻的已排期条目，返回撤回条数；被撤回条目不再参与时间点解析，早于它的生效值自然顺延。
9. 单客户偏好键数超过上限时，DeclareConsent 返回 `ErrKeyLimit`；单键历史条目超过上限时，把已经结束的最旧条目转入归档，归档条目仍参与历史时间点解析，History 只返回未归档条目；归档只发生在写入路径，不对读取路径做隐式清理；没有已结束条目可归档时，CommitEntry 返回 `ErrEntryLimit`，历史保持不变。
10. 没有任何可生效条目时，查询返回未找到，不伪造空值占位；空客户、空键与非法生效时刻在入口处返回明确错误。

硬性约束：同一客户同一偏好键的写入按客户与偏好键串行，并发登记不得产生重叠区间或重复生效值；条目只追加，拒绝与撤回通过状态变化表达，不能删除或改写历史；变更时刻、生效时刻与登记时刻必须区分，同意校验以登记时刻为准；上限、归档与同意范围判定必须在同一把锁内完成，读取方不得看到半更新的区间链。

完成后交付 `crm_preference_audit.go` 的完整实现和一次 `go test ./...` 记录，测试文件保持原样；并发写入与归档边界自行补测，不得靠跳过用例或改断言通过。

## 模块与运行方式

- 模块路径：`gsb/batch55-go-app-crm-10`
- 包名：`task`
- 实现文件：`crm_preference_audit.go`
- 测试目录：`tests/`，测试文件 `test_crm_preference_audit_test.go`

在模块根目录执行：

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```
