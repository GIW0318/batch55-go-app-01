# 工单依赖图与阻塞唤醒

## 题面

客服后台的阻塞关系上周连续出了三次事故：一张工单被自己间接阻塞，依赖图里绕出一个圈，两个组互相等了一整天；另一张工单的前置刚刚解除，系统却把下游四张传递工单一起叫醒，实际只有直接后继具备条件；还有一张工单的前置被取消，阻塞方一直停在等待里，既没有转独立评估，也没有关闭。当时值班只能手工改图，第二天又出现两张工单同时被同一条前置挂住，队列顺序和依赖图彻底对不上。请在模块 `gsb/batch55-go-app-support-08` 的 `support_ticket_dependency.go` 修复 `SupportTicketDependency`，让依赖图重新成为唯一事实源。

接口保持如下：`NewSupportTicketDependency() *SupportTicketDependency`；`RegisterTicket(id TicketID) error`；`Declare(blocked, blocker TicketID, reason string) (*Dependency, error)`；`Validate(blocked, blocker TicketID) error`；`Block(id TicketID, reason string, at time.Time) error`；`Release(dependencyID string, at time.Time) ([]TicketID, error)`；`Wake(id TicketID) error`；`CancelUpstream(id TicketID, at time.Time) ([]TicketID, error)`；`Resolve(id TicketID, at time.Time) ([]TicketID, error)`；`Graph() map[TicketID][]TicketID`；`Queue() []TicketID`；`SetLimits(maxEdgesPerTicket, maxDepth int) error`；`Snapshot() Snapshot`；`Restore(Snapshot) error`。

需要做到：

1. 依赖图是唯一事实源；Declare 只写一条从被阻塞方指向前置方的边，重复声明返回 ErrDuplicateDependency，自依赖返回 ErrSelfDependency。
2. 建立依赖前先做环检测：加入这条边会让前置方经既有路径回到被阻塞方时，返回 ErrCycle，且图、状态、队列都不发生变化。Validate 与 Declare 使用同一套判定，预检通过后落图不得再改变结论。
3. 图深度与单工单依赖边数都有上限，由 SetLimits 配置；超限返回 ErrDepthExceeded 或 ErrEdgeLimitExceeded，拒绝时同样不得留下半条边。默认上限为单工单三十二条边、图深八层，调用方调低后立即生效。
4. Block 把该工单所有待确认依赖置为生效，工单进入被阻塞并移出处理队列；没有可生效依赖时返回 ErrNoDependencies。
5. 阻断生效时只提交一条暂停原因给 SLA 计时模块，本模块不保存暂停起止时间，暂停区间由计时模块记账。
6. Release 只处理一条生效依赖；解除后仅当被阻塞方没有其他生效上游时才把它置为可处理并加入队列，返回被唤醒的直接后继。Resolve 走同样规则，解决前置后只唤醒直接后继。
7. 传递后继不得被连带唤醒：直接后继就绪后，它的下游仍要等自己的依赖全部解除。
8. 直接后继还有其他生效上游时保持被阻塞，Release 返回空列表；重复 Release 返回 ErrDependencyNotActive。
9. Wake 只允许用于没有生效上游的工单，否则返回 ErrStillBlocked；唤醒成功后工单只入队一次，重复调用返回 ErrInvalidTransition。
10. 前置取消时，所有指向它的生效依赖置为已取消，直接后继转可处理并要求独立评估，不得自动解决；独立评估标记要一直保留到该工单被处理，不能因再次 Wake 被清掉。
11. 同一对工单双向声明应被拒绝且图不变，拒绝后两条依赖边一条都不能留下。
12. 前置工单转派后，既有依赖仍归原前置方承担，转派本身不改写依赖归属。

公开面还包括 `ActiveUpstreams(id TicketID) []TicketID`、`AssessmentRequired(id TicketID) bool`、`Dependency(id string) (Dependency, error)`、`TicketState(id TicketID) (TicketState, error)`、`PauseRecords(id TicketID) []PauseRecord` 与 `Reassign(id TicketID, assignee string) error`。硬约束：同一工单的依赖写入必须串行，并发声明同一对工单只能成功一条；Snapshot 与 Restore 要还原依赖、工单状态、队列与暂停原因；单工单依赖边数与图深度由 SetLimits 硬顶；暂停原因按提交顺序保留，重复阻断不得覆盖首次原因。交付以依赖图快照、队列顺序和并发声明计数为准，既有调用方无需改动。

## 模块与运行

- 模块路径：`gsb/batch55-go-app-support-08`
- 包名：`task`
- 实现文件：`support_ticket_dependency.go`
- 测试文件：`tests/test_support_ticket_dependency_test.go`

```bash
go build ./...
go vet ./...
go test ./... -count=1
```
