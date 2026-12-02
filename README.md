# batch55-go-app-warehouse-04 / warehouse_hazmat_compat_admission

模块路径：`gsb/batch55-go-app-warehouse-04`
包名：`task`
实现文件：`warehouse_hazmat_compat_admission.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-warehouse-04` 导入实现）

## 题面

季度巡检报告里有一页很难解释：某个库位先放氧化剂、后放惰性物，最近一次上架明明是惰性物，值班员却批准了易燃液体进同一库位；月底盘点又发现另一处库位的体积还有余量，承重却早已超限。问题落在模块 `gsb/batch55-go-app-warehouse-04` 的 `warehouse_hazmat_compat_admission.go`，包名 `task`，核心类型 `WarehouseHazmatCompatAdmission`。它管理危化品类别、库位资质、上架申请与整改单。关键方法签名保持如下：
NewWarehouseHazmatCompatAdmission(cfg WarehouseConfig) *WarehouseHazmatCompatAdmission
Config() WarehouseConfig
SetNow(now time.Time)
RegisterCategory(code string, labels []string) (Category, error)
RegisterLocation(spec LocationSpec) (Location, error)
SetCompatRule(a, b string, compatible bool) error
IsCompatible(a, b string) bool
QueryLocation(locationID string) (Location, bool)
SubmitPlacement(req PlacementRequest) (PlacementDecision, error)
ReportMixedStorage(f MixedFinding) (Location, error)
OpenRectification(locationID, reason string) (RectificationCase, error)
StartRectification(caseID string) (RectificationCase, error)
SubmitReview(caseID, conclusion string) (RectificationCase, error)
CloseRectification(caseID string) (RectificationCase, error)
QueryRectification(caseID string) (RectificationCase, bool)
ReleaseIsolation(caseID string) (Location, error)
RemoveItem(locationID, itemID string) (CapacityView, error)
QueryCapacity(locationID string) (CapacityView, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 类别登记校验编码非空与不重复，空白返回 ErrInvalidCategory、重复返回 ErrCategoryExists；库位登记校验标识、资质类别集合与体积、承重两个正数上限，标识空白或上限非正返回 ErrInvalidLocation，重复返回 ErrLocationExists，引用未登记类别返回 ErrCategoryNotFound。
2. 相容矩阵双向生效，同一类别恒相容，未声明的不同类别默认不相容；声明顺序不影响结果，空白或同一角色对声明返回 ErrInvalidRule。
3. 准入判定顺序固定：先看库位是否隔离，再看资质类别，再看体积与承重是否同时有余量，最后把申请类别与库位现存类别全集逐一比对；拒绝时按原因返回 isolated、qualification、volume、weight、incompatible 之一，重复请求号返回 ErrRequestExists。
4. 相容判定基于库位现存类别的全集，不只与最近一次上架类别比较；任一不相容即拒绝，并返回具体冲突类别。
5. 体积与承重两个上限必须同时满足；任一不足都拒绝，拒绝不扣减任何容量，所有拒绝都要回传拒绝码，准入结果回传扣减后的已用体积与已用承重，只有准入成功才原子扣减两个维度。
6. 隔离库位拒绝一切上架与移入，即使容量和相容性都满足；整改期间现存物品只能移出不能新增。
7. 混放告警把正常库位置为混放告警，未告警就立案返回 ErrNotMixedWarning；整改单按已立案、整改中、已复核、已关闭推进，重复立案返回 ErrCaseExists，未知整改单返回 ErrCaseNotFound，每一步状态不符返回 ErrCaseState。
8. 整改单关闭必须带复核结论，空白结论返回 ErrInvalidConclusion；未复核就关闭返回 ErrReviewRequired；解除隔离只在已关闭后允许。
9. 同一物品带多个类别标签时按最严类别取值，任一标签与现存类别不相容即拒绝；整改期间移出物品按实际占用回补容量，移出顺序不影响最终容量。
10. 同一库位并发上架按体积与承重原子扣减，只有一个申请能拿到剩余容量，失败申请不留下扣减。
11. 查询库位可用容量同时返回两个维度的已用与剩余，以及当前类别集合与状态；类别集合按字典序去重，查询本身不改变任何状态，未知库位返回 ErrLocationNotFound。
12. 快照保存类别、相容规则、库位容量与状态、整改单；恢复后隔离状态与规则继续生效，仍在隔离的库位继续拒绝上架，损坏载荷返回 ErrBadSnapshot 且现有内容不变。硬约束：相容矩阵对称且与申请顺序无关；隔离库位零新增；双容量上限同时校验；整改单关闭必须有复核结论。
交付时请给出一个库位的类别变更时间线：先存氧化剂、再存惰性物、最后申请易燃液体的每一步判定与拒绝码，以及整改单从立案到解除隔离的复核结论；时间线断了就说明相容判定还在看最近一次。

## 运行方式

```bash
go test ./...
```
