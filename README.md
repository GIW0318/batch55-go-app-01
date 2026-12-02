# 个人数据访问透明的披露视图与调查冻结

## 题面

外部审计在个人数据访问透明页上抽了三张截图：第一张里，客户 A 的披露视图带出了同一次访问中客户 B 的姓名和手机号；第二张里，工程组为了避免泄露，把一次同时涉及 A、B 的访问拆成两条记录，同一次访问在统计里算了两次；第三张里，一条调查性访问冻结三个月后仍不出现在任何披露视图里，值班只能手工改库。审计意见只有一句：披露对象是过滤后的条目集合，不是原始日志，也不能靠拆条目解决。请在模块 `gsb/batch55-go-app-privacy-08` 的 `privacy_access_transparency.go` 修复 `PrivacyAccessTransparency`。

接口保持如下：`NewPrivacyAccessTransparency() *PrivacyAccessTransparency`；`RecordAccess(entry AccessEntry) (string, error)`；`EntryCount() int`；`Entry(id string) (AccessEntry, error)`；`QueryBySubject(subjectID string) ([]AccessEntry, error)`；`BuildDisclosureView(subjectID string, now time.Time) (*DisclosureView, error)`；`View(viewID string) (*DisclosureView, error)`；`Deliver(viewID string, now time.Time) error`；`ApplyInvestigationFreeze(entryIDs []string, until time.Time, caseID string) error`；`LiftFreeze(caseID string, now time.Time) error`；`FreezeStatus(entryID string, now time.Time) (FreezeState, error)`；`AccessStats() []SubjectStat`；`Snapshot() Snapshot`；`Restore(Snapshot) error`。

需要做到：

1. 一次访问只登记一条条目，以访问键幂等；条目写入后不可改，重复登记返回首次条目标识，不新增记录。
2. 条目可以同时关联多个主体；不得按主体拆分条目，访问统计按一次访问计，不按主体引用数计。
3. 按主体查询时先过滤出以该主体为对象的条目，其他主体的条目不得出现在结果里。
4. 披露视图在过滤后的条目集合上生成；共享条目仍可见并且只计一次，不因涉及多个主体变成多条。
5. 视图逐字段遮蔽其他主体标识：其他主体的 SubjectID 与姓名、邮箱、电话等每个标识字段都替换为 `[masked]`。
6. 主体自己的标识字段完整保留，视图不能暴露其他主体的姓名、邮箱、电话，也不能因为遮蔽而把整条访问藏掉。
7. 调查冻结从生效时刻起隐藏被冻结条目，冻结生效中的条目不出现在披露视图，状态为生效中；冻结按条目生效，同一案件可以冻结多条，未冻结条目照常出现。
8. 冻结带绝对到期时刻，到期后无需人工解除就自动可见，冻结状态为已到期，视图生成不得依赖后台任务。
9. 处置人可以提前解除冻结；解除后视图立即重算并包含条目，冻结状态为已解除。
10. 重复披露幂等：同一视图重复交付只保留首次交付时刻，访问统计不因交付次数增加。
11. 遮蔽后主体仍可能通过时间与地点组合推断他人，因此视图保留访问时间、地点与目的，但调用方不得据此反推第三方身份；这是披露口径的已知残余风险。
12. 冻结期间主体撤销查询的，条目不删除、访问统计继续保留，后续视图返回空结果；同一访问被多次查询时仍按一次访问计数，不因查询次数膨胀。

公开面还包括 `RevokeQueries(subjectID string) error` 与 `MaskedValue` 常量。硬约束：条目一经登记不可修改，重复登记与重复披露都必须幂等；同一访问键的并发登记只能产生一条条目；Snapshot 与 Restore 要还原条目、披露视图、交付时刻与调查冻结。交付以条目总数、按主体视图的条目数、被遮蔽字段集合和冻结到期时刻为准，隐私办不对原始访问记录做二次拆分。

## 模块与运行

- 模块路径：`gsb/batch55-go-app-privacy-08`
- 包名：`task`
- 实现文件：`privacy_access_transparency.go`
- 测试文件：`tests/test_privacy_access_transparency_test.go`

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
