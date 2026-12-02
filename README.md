# batch55-go-app-support-06

模块路径 `gsb/batch55-go-app-support-06`，包名 `task`，核心文件 `support_ticket_reopen.go`，类型 `SupportTicketReopen`。

## 题面

周一，客服主管把三张重开工单摊在复盘会上：一张已关闭的工单被客户要求重开，旧处理记录被改写成重开后的结论；另一张重开后系统仍把新段的责任算在原处理人头上，原同事已离岗；第三张工单两个月里被反复重开七次，每次都能直接建段，SLA 沿用首次起算时间。问题在模块 gsb/batch55-go-app-support-06 的 support_ticket_reopen.go，包名 task，类型 SupportTicketReopen，负责工单重开的分段追加、责任重派与重开额度。关键方法签名保持如下：

NewSupportTicketReopen() *SupportTicketReopen
RegisterClosedTicket(ticketID, owner, resolution string, closedAt int64) (*TicketSegment, error)
RequestReopen(ticketID, requester, reason string) (*ReopenRequest, error)
ApproveReopen(requestID, approver string) (*ReopenRequest, error)
OpenSegment(ticketID, owner string, now int64) (*TicketSegment, error)
AssignOwner(ticketID, newOwner string) error
CloseSegment(ticketID, resolution string, now int64) (*TicketSegment, error)
History(ticketID string) ([]SegmentView, error)
Segments(ticketID string) ([]TicketSegment, error)
ReopenCount(ticketID string) int
PendingReopens(ticketID string) int
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 登记已关闭工单时校验工单、责任人与解决记录，空白返回 ErrInvalidArgument，重复登记返回 ErrInvalidState；首段序号为一，状态为已归档，只读，SLA 起算点与关闭时刻一致。
2. 只有已关闭的工单可以提交重开申请；工单不存在返回 ErrNotFound，申请人或原因为空返回 ErrInvalidArgument；新申请处于待审批状态。
3. 审批只作用于待审批申请，审批人为空返回 ErrInvalidArgument；审批通过后工单进入重开中，重开次数加一，同一申请再次审批返回 ErrInvalidState。
4. 开段只作用于已批准且尚无活动段的重开工单；责任人为空返回 ErrInvalidArgument，责任人不能与上一段相同，否则返回 ErrSameOwner；新段追加在末尾，工单转为已重开，段状态为处理中，SLA 起算点取开段时刻，旧段解决记录不得改写。
5. 重新分派只作用于活动段，空责任人返回 ErrInvalidArgument，与当前责任人相同返回 ErrSameOwner；分派后历史里的旧责任人保持只读记录。
6. 关段只作用于活动段，解决记录为空返回 ErrInvalidArgument；关段后该段转为已归档只读，并写回关闭时刻，工单回到已关闭，可以再次申请重开。
7. 单工单重开次数上限为三、处理段总数上限为四；任一上限达到后的重开申请直接进入待主管审批状态，不生成新段，审批该申请返回 ErrReopenLimit，而不是继续追加处理段。
8. 分段历史按段序号升序返回，已归档段的只读标记为真，只有活动段的活动标记为真；查询分段返回副本，调用方修改返回值不得影响内部记录。
9. 同一张重开申请被并发审批时只能有一个成功，其余返回 ErrInvalidState；重开次数与段数不得出现中间态。
10. 同一工单在申请尚未审批期间重复提交重开申请时，合并到同一张申请，只保留一个待审批入口，审批一次只产生一个处理段。
11. 原处理人已离职时，责任重派必须落到新接手人，历史里原处理人的段保持只读，不得把新段责任记到离职人员名下。
12. 快照保存工单状态、分段、重开申请、重开次数与下一个编号；恢复后分段、责任人与 SLA 起算点不变，载荷损坏返回 ErrBadSnapshot，恢复要么全成要么全不成。

硬性约束：重开只追加新段，不改写旧段，上一段解决记录不可修改；责任按重开时刻重新分派，原处理人保留只读；重开次数上限为三，处理段总数上限为四，超限转主管审批而不是继续新建段；审批、开段、关段与快照恢复必须在同一临界区完成，同一申请并发审批只产生一个段。复核时请把重开前后的段号、责任人、SLA 起算点与旧段解决记录排成对照，说明哪一段只能读、哪一段正在计时。

## 运行

```bash
go test ./... -count=1
```
