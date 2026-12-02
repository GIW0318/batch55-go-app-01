# batch55-go-app-recommend-08

## 题面

大促发布前的复核会上，运营把两屏结果并排投影：左边是选品清单，右边是发布清单，同一个商品在两个槽位各出现一次；另一个槽位的原商品已经下架，系统却把第三候选也顺延了上来。问题落在模块 `gsb/batch55-go-app-recommend-08` 的 `recommend_availability_substitution.go`，类型是 `RecommendAvailabilitySubstitution`。它负责发布前可用性复核、同组一次性替换与重校验，入口保持下列签名：
`NewRecommendAvailabilitySubstitution() *RecommendAvailabilitySubstitution`
`CreateRequest(requestID string) (int, error)`
`AddSlot(requestID, slotID, groupID, category, objectID string) error`
`AddCandidate(requestID, groupID, objectID, category string) error`
`SetAvailability(requestID, objectID string, available bool) error`
`CheckAvailability(requestID string) ([]AvailabilityResult, error)`
`SubstituteOnce(requestID, slotID string) (SubstitutionOutcome, error)`
`Revalidate(requestID string, categoryLimits map[string]int) (RevalidationReport, error)`
`Publish(requestID string) (PublishedList, error)`

发布清单和选品清单不是同一张表。选中的对象在发布前要再核一次可售状态，不可售只能从同组下一个候选补一次，补完还要重新检查跨槽去重和类目上限。没有合格替补时宁可留占位，也不能继续往后顺延，把第三个、第四个候选一起拖上来；占位是解释，不是曝光。

具体行为：
1. 创建展示请求固定快照版本，同一请求内复核、替换、重校验、发布都读同一份快照。
2. 每个槽位登记已选对象、分组和类目；同组候选按登记顺序排列。
3. 复核逐项读取可用性，可用转可用态，不可用转不可用态，不跨请求复用结果。
4. 不可用槽位只允许从同组下一个候选替换一次，替换记录写原对象、替补、原因和快照版本，替补的价格与库存快照随本次快照更新，不能沿用原对象。
5. 替补后必须重跑跨槽去重与类目上限校验，任一不过转占位并标注原因。
6. 替换只能发生一次，第二次调用返回 `ErrAlreadySubstituted`；可用槽位不进入替换。
7. 占位保留在发布清单中并带原因，但不消耗曝光预算。
8. 发布只接受所有槽位都已复核完成的结果，仍有选中或复核中槽位时返回 `ErrPublishIncomplete`。
9. 同组替补也不可用时保留占位，不再看第三个候选，也不把占位算作替换记录。
10. 替补对象已在其他槽位展示时替换被拒绝并转占位，不再尝试下一个候选。
11. 原对象在复核后恢复可售仍按复核时刻快照执行，不回滚已替换结果。
12. 类目上限不是正数返回 `ErrInvalidLimit`，请求不存在返回 `ErrRequestNotFound`，槽位不存在返回 `ErrSlotNotFound`。

硬约束：同一请求的复核、替换、重校验、发布按请求串行，发布读到的清单必须是完整快照，不能一半新一半旧，也不能在替换记录落一半时对外发布；每条结果最多替换一次，替补只能来自同一分组，占位不消耗曝光预算；单请求槽位数与同组候选数有上限，超出拒绝，替换记录与快照版本绑定，审计可复现，复核之后可用性再变化也不回滚已经完成的替换。复核结果要能反查到请求快照、槽位和候选顺序，客服排障时看到的对象必须和发布出去的一致。占位项留给客服解释，不占曝光，也不参与类目计数。

交付前在本地把 `go test ./...` 跑到无失败，并附一页说明复核、替补、重校验、发布四步各自的输入输出，以及占位与曝光预算的关系、替补失败后为什么只保留占位而不继续顺延。

## 运行方式

模块路径：`gsb/batch55-go-app-recommend-08`

包名：`task`

实现文件：`recommend_availability_substitution.go`

用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-recommend-08` 导入实现）

在题包根目录执行：

```bash
go test ./...
```

也可以先执行 `go build ./...` 与 `go vet ./...`。
