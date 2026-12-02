# batch55-go-app-crm-03 / crm_membership_generation

模块路径：`gsb/batch55-go-app-crm-03`
包名：`task`
实现文件：`crm_membership_generation.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-crm-03` 导入实现）

## 题面

运营在月度复盘时把两个导出文件并排打开，才发现同一分群的名单已经互相打架：有人上周还收到触达，这周却从名单里消失；同一批客户的属性明明改过，新名单里却仍是旧值；更糟的是财务按封存计数核对明细时，数字比名单条数多了十几条。问题落在模块 `gsb/batch55-go-app-crm-03` 的 `crm_membership_generation.go`，包名 `task`，类型 `CrmMembershipGeneration`，负责规则版本、整代成员快照、封存计数与两代差异。关键方法签名保持如下：

NewCrmMembershipGeneration() *CrmMembershipGeneration
SetNow(now time.Time)
UpsertCustomer(customerID string, tags []string, values map[string]string) (int64, error)
DraftRule(segmentID string, rule SegmentRule) (SegmentRuleVersion, error)
PublishRule(segmentID string, version int) (SegmentRuleVersion, error)
StartGeneration(segmentID string) (MembershipGeneration, error)
SealGeneration(generationID string) (MembershipGeneration, error)
Activate(generationID string) (MembershipGeneration, error)
Archive(generationID string) (MembershipGeneration, error)
Diff(leftID, rightID string) (MembershipDiff, error)
Members(generationID string) ([]Membership, error)
ActiveGeneration(segmentID string) (MembershipGeneration, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 写入客户属性时标识不能为空，属性快照要完整保存，并返回单调递增的属性水位；空标识返回 ErrInvalidCustomer。
2. 规则版本只有草稿与已发布两态，版本号从 1 递增；发布只作用于草稿，发布后不可修改，重复发布返回 ErrRuleState；空分群标识或空规则标识返回 ErrInvalidRule。
3. 开始构建只认已发布规则，没有已发布版本返回 ErrRuleNotPublished；代际要钉住最新已发布版本号与开始时刻的属性水位。
4. 代际成员按全量属性快照重新计算：包含标签必须全部命中，排除标签必须全不命中，必需属性逐项相等；同一客户去重，每个成员带规则版本与属性副本。规则引用的标签被停用后，该客户按属性变化口径保留，不按移出处理。
5. 构建开始后、封存之前到达的属性修正不得写进当前代际，只进入随后新建的代际；当前代际的成员与计数保持一致。
6. 封存把成员集、成员计数与规则版本一次冻结，计数必须等于去重后的成员条数；再次封存返回 ErrGenerationSealed，已封存代际不可再构建或写入。
7. 启用只接受已封存代际，同一分群同时只能有一个启用代际；新代际启用后旧启用代际转为已归档，任何已封存内容与计数都不被改写。
8. 归档接受已封存或已启用代际，归档后代际只读；重复归档返回 ErrGenerationState。
9. 差异只接受同一分群的两个已封存代际，非封存代际返回 ErrGenerationNotSealed，不同分群返回 ErrSegmentMismatch，代际不存在返回 ErrGenerationNotFound。
10. 差异按进入、移出、属性变化三类返回，进入项按客户标识升序；移出项必须带移出时的规则版本与命中的排除条件；客户在两代之间被合并到另一客户标识时，差异按合并后的标识归属，不重复计入进入与移出；同名属性值不同的客户只进属性变化，不得混报成移出。
11. Members 返回独立副本，调用方修改返回值不影响已封存内容；ActiveGeneration 按分群返回当前启用代际，没有启用代际时返回 false。
12. 快照保存规则版本、属性水位、代际、成员与启用关系，恢复后规则版本、成员计数与启用关系一致；载荷损坏返回 ErrBadSnapshot 且不破坏现有内容。硬性约束：所有写入口在同一临界区完成，同一分群同一时刻只能有一个启用代际；已封存代际的成员、计数与规则版本只读；属性水位在开始构建时钉住；快照恢复要么全成要么全不成。最后把进入、移出、属性变化三类差异结果，连同移出项引用的规则版本与排除条件，写进一份可复核的交接记录。

## 运行方式

```bash
go test ./...
```
