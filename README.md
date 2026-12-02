# batch55-go-app-recommend-02

## 题面

推荐位的接口契约评审开到一半，前端把两屏截图并排投在屏幕上：同一件商品同时出现在主推位和猜你喜欢，两个槽位各自算了一次曝光；大促主推位只剩两个候选，运营从下面借走三个，借出槽直接空了一格；还有一次置顶商品下架后，槽位整格留空，兜底商品却没顶上。运营、前端和算法三方各拿一份口径，谁也说服不了谁。评审结论是：装配单、槽位配置和候选占用必须在一张单上算清楚。请在模块 gsb/batch55-go-app-recommend-02 的文件 recommend_slot_assembler.go 中实现类型 RecommendSlotAssembler，包名 task。

对外接口：NewRecommendSlotAssembler(AssemblerConfig) *RecommendSlotAssembler；ConfigureSlot(SlotConfig) error；SetPin(slotID string, objectIDs []string) (SlotState, error)；AssemblePage(requestID string, slotIDs []string, demands map[string]int, candidates map[string][]Candidate) (Assembly, error)；ReserveCandidate(requestID, slotID, objectID string) (Occupancy, error)；BorrowFrom(requestID, fromSlot, toSlot string, objectIDs []string) (BorrowRecord, error)；ValidateQuota(slotID string, demand, borrow int) error；Publish(requestID string) (Assembly, error)；Degrade(requestID, slotID, reason string) (Assembly, error)；SnapshotPool(requestID string) (PoolSnapshot, error)；Release(requestID string) error 与 Assembly(requestID string) (Assembly, bool)。

装配单状态为待装配、装配中、已发布、已降级或已释放；槽位状态为待装配、已满足、已借用或已降级；占用状态为空闲、已预留、已展示或已释放；借用状态为已移交。需要做到：

1. 单请求最多 8 个槽位，单槽需求 1 到 20；超过槽位数返回 ErrTooManySlots，需求不在范围内返回 ErrInvalidDemand，重复槽位与未配置槽位拒绝。
2. 同一对象一次请求只占一个槽位；竞争顺序为置顶、槽位优先级、候选序号，先到先得，后面不再出现第二份占用。
3. 置顶对象优先占用，即使所在槽位优先级更低；置顶对象缺失时只降一级取兜底项，兜底项仍受跨槽独占约束。
4. 高优先级槽先按候选序预留自己的需求，再轮到低优先级槽；类别上限按槽位分别计算，超限候选跳过，候选序号按 Rank 升序，重复对象只保留第一次出现。
5. 借用只能从高优先级槽流向低优先级槽，方向不符返回 ErrBorrowDirection；已预留或已展示的对象不可借，返回 ErrObjectClaimed，借出槽内容保持不变。
6. 借入量不超过借入槽需求的百分之三十，按整数向下取整；超过返回 ErrBorrowQuota，借入量为负返回 ErrInvalidBorrow，不做部分移交。
7. 借出槽在借出后至少保留 max(1, 下限) 个未预留候选；下限为 0 时按 1 处理；借出槽当前只剩这个保留数时，任何借用都返回 ErrBorrowFloor 并整笔拒绝。
8. 借用成功后，被借对象在借入槽重新记为已预留，原槽不再持有；同一对象不得同时登记在两个槽位。
9. 发布把装配单转为已发布并把全部占用置为已展示；已发布单再次发布返回 ErrAlreadyPublished。
10. 装配中降级只改槽位状态与原因，不清空占用清单；降级后的装配单仍能导出完整占用。
11. 请求结束调用释放，把全部占用置为已释放；快照记录释放标记，释放后再查询不得看到仍被占用的对象。
12. 同一请求的装配、借用、发布、降级与释放串行执行，不同请求可以并行；占用表在任一时刻只能看到完整旧态或完整新态。

验收看：低优先级槽借用高优先级槽未预留候选时移交成功且借出槽不低于下限；借用目标已被预留时拒绝且原预留不变；同一对象竞争两个槽位只保留高优先级槽；置顶项失效时走兜底并标降级原因。完成后提交源码与跑测记录，并附一页装配单、占用表、借用记录的核对说明。

## 运行

```bash
go test ./...
```

模块路径为 `gsb/batch55-go-app-recommend-02`，包名为 `task`，实现文件为 `recommend_slot_assembler.go`，测试位于 `tests/` 目录。
