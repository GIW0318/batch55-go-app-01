# batch55-go-app-growth-08

## 题面

实验评审会上，增长同学把两版变体参数并排投影：左边是上线时的两个变体，右边是热改后的三个变体，主指标也从下单率换成支付率，系统里只有一条修订记录。客服又反馈，一位已进入实验的用户今天被换到新变体；一条旧修订在仍有用户钉住时被退役，回滚时又原样复活。问题落在模块 `gsb/batch55-go-app-growth-08` 的文件 `growth_variant_revision_pin.go`，包名 `task`，核心类型 `GrowthVariantRevisionPin`。

它只允许提交阶段调整参数或新增变体，改变体数量、改主指标或删除变体一律拒绝；修订接受后立即供新用户使用，已曝光用户钉住首次曝光的修订快照，不重分桶；旧修订在钉住清零前只读保留，回滚只能提新修订。关键方法签名：
NewGrowthVariantRevisionPin(cfg RevisionConfig) *GrowthVariantRevisionPin
Config() RevisionConfig
SetNow(now time.Time)
CreateExperiment(experimentID, primaryMetric string, variants []string) (Experiment, error)
ProposeRevision(experimentID string, proposal RevisionProposal) (VariantRevision, error)
AcceptRevision(experimentID string, revision int) (VariantRevision, error)
RejectRevision(experimentID string, revision int, reason string) (VariantRevision, error)
AssignUser(experimentID, userID string) (Assignment, error)
ResolveUser(experimentID, userID string) (Assignment, bool)
ReleasePin(experimentID, userID string) (PinRelease, error)
RetireRevision(experimentID string, revision int) (VariantRevision, error)
RollbackViaRevision(experimentID string, targetRevision int, reason string) (VariantRevision, error)
EndExperiment(experimentID string) (Experiment, error)
Revision(experimentID string, revision int) (VariantRevision, bool)
Revisions(experimentID string) []VariantRevision
PinCount(experimentID string, revision int) int
SnapshotRevisions(experimentID string) (RevisionSnapshot, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要实现的行为：
1. CreateExperiment 校验实验标识、主指标与至少两个不重名变体，重名返回 ErrDuplicateVariant，单变体或空变体返回 ErrInvalidVariantSpec；新实验运行态、最新修订为零。
2. ProposeRevision 的基准修订必须等于最新已接受修订，落后返回 ErrRevisionStale；改主指标返回 ErrPrimaryMetricLocked；声明变体数须等于清单长度且等于现有加新增，否则 ErrVariantCountChanged；已有变体不能少，替换或删除返回 ErrVariantRemoved；只允许调参数或追加变体，通过后生成下一修订号草稿，不立即影响新用户。
3. 修订记录达到配置上限后再提交返回 ErrRevisionLimit；被驳回的修订也占一条，不能靠反复提交绕过。
4. AcceptRevision 只接受草稿，接受后成为最新修订，新用户从这一刻使用它，此前已接受的修订留给钉住用户；RejectRevision 只接受草稿并转已驳回，驳回后不能再接受，最新修订不变；无已接受修订时 AssignUser 返回 ErrNoAcceptedRevision。
5. AssignUser 为新用户选择最新已接受修订并稳定选择一个变体，写入首次曝光与钉住状态；实验已结束返回 ErrExperimentEnded。
6. 已曝光用户再遇新修订仍停留原修订，归属与变体按钉住记录计算，不重分桶；PinCount 按修订统计仍钉住人数，ReleasePin 结束钉住并记录释放时刻。
7. RetireRevision 只接受已接受且非最新的修订，仍有钉住用户返回 ErrRevisionPinned，退役最新修订返回 ErrRevisionInUse；退役后只读保留，不能复活。
8. RollbackViaRevision 以目标修订的参数另提新修订并成为最新；目标保持原状态，旧修订号不复用，回滚同样占修订次数。
9. 实验结束后不再接受修订与新用户，已有钉住关系保留；结束优先于在途修订。
10. SnapshotRevisions 输出修订链与各修订钉住人数；Snapshot 保存实验、修订与钉住关系，Restore 后最新修订、钉住人数与状态一致；载荷损坏返回 ErrBadSnapshot 且现有内容不变。硬约束：每实验最多三条修订记录；结构变更在提交时拒绝，不进入待审；已曝光用户的钉住修订与变体不可改；旧修订在钉住清零前只读保留；主指标不可改；接受修订与钉住写入在同一临界区完成，并发接受同一修订只能成功一个。
交付修订链、各修订钉住人数和一份变体参数对照；对照里出现没有修订号的参数变化，或旧修订被复活，都算没有收口。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-growth-08`，包名 `task`，源码文件 `growth_variant_revision_pin.go`，测试位于 `tests/test_growth_variant_revision_pin_test.go`。只使用标准库。
