# batch55-go-app-messaging-06

模块路径 `gsb/batch55-go-app-messaging-06`，包名 `task`，核心文件 `messaging_contact_gate_replan.go`，类型 `MessagingContactGateReplan`。

## 题面

客服接到换号后的投诉：收件人已停用旧号码，通知仍在往旧地址发；另一批通知发送前复核发现联系方式已失效，却既没发出也没进入待处理；重规划完成后，旧地址退信又记到新计划项上。问题落在模块 gsb/batch55-go-app-messaging-06 的 messaging_contact_gate_replan.go，包名 task，类型 MessagingContactGateReplan，负责联系方式验证、发送前逐条复核与计划项重规划。关键方法签名保持如下：

NewMessagingContactGateReplan() *MessagingContactGateReplan
RegisterContact(contactID, recipientID, address string) (*Contact, error)
ContactState(contactID string) (*Contact, error)
VerifyContact(contactID string) (*Contact, error)
InvalidateContact(contactID string) error
RevalidateContact(contactID string) (*Contact, error)
CreatePlanItem(itemID, recipientID, contactID string) (*PlanItem, error)
ReviewBeforeSend(itemID string) (string, error)
Replan(itemID, newItemID, newContactID string) (*PlanItem, error)
CancelItem(itemID string) error
RecordBounce(itemID, reason string) error
PlanItems(recipientID string) ([]PlanItem, error)
Item(itemID string) (*PlanItem, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 登记联系方式校验联系方式号、收件人与地址，空白返回 ErrInvalidArgument，重复编号返回 ErrDuplicateContact；新联系方式处于待验证状态，版本号为一。
2. 验证置为已验证并递增版本；失效置为已失效并递增版本；重新验证只改回已验证，不触碰任何计划项；未知联系方式返回 ErrContactNotFound。
3. 创建计划项校验计划项号、收件人与联系方式号，空白返回 ErrInvalidArgument，重复编号返回 ErrDuplicateItem，联系方式不存在返回 ErrContactNotFound；新计划项处于待发送状态，不记录联系方式版本；查询计划项按创建顺序返回副本。
4. 发送前复核只作用于待发送计划项，其他状态返回 ErrInvalidState；联系方式已验证且属于该收件人时置为已发送并返回 sent。
5. 联系方式未验证、已失效或不属于该收件人时，该计划项转为待重规划并返回 pending_replan，不得直接发送，也不得自动改投旧地址或复用其他收件人的联系方式。
6. 重规划只作用于待重规划计划项，新计划项号不能重复，新联系方式必须存在且属于同一收件人；原计划项置为已取消，新计划项处于待发送状态并记录派生来源。
7. 同一计划项最多重规划一次，原计划项再次重规划返回 ErrReplanLimit；派生出的新计划项若再次复核失败，只能置为已取消，不得二次重规划。
8. 重新验证只影响之后新建或待发送的计划项，不恢复已经取消的原计划项；已取消计划项再次复核返回 ErrInvalidState。
9. 退信只登记在原始计划项上，原因为空返回 ErrInvalidArgument，未发送或已登记的项返回 ErrInvalidState；派生项收到退信返回 ErrNotOriginal，重规划完成后迟到的退信仍记回原计划项。
10. 取消只作用于待发送或待重规划计划项，已发送、已退信或已取消的项返回 ErrInvalidState；取消后不得再被复核发送。
11. 复核通过后、实际发送前联系方式再次失效时，发送必须被拦下并转为待重规划，不能因为复核曾经通过就继续发送。
12. 快照保存联系方式状态与版本、计划项状态、派生来源、重规划次数与退信原因；恢复后原计划项与派生项状态一致，载荷损坏返回 ErrBadSnapshot，恢复要么全成要么全不成。

硬性约束：发送前逐条复核联系方式已验证且属于该收件人；复核不通过只能转待重规划，不自动改投旧地址；同一计划项最多重规划一次，重规划生成新项并取消原项；退信只登记在原计划项，不按联系方式版本或批次聚合；复核、重规划、取消与退信登记必须原子完成，同一计划项并发复核只允许一次通过。交付时请把原计划项、派生项与退信记录三栏对照，说明每一条通知为什么发出、为什么改派、为什么停下。

## 运行

```bash
go test ./... -count=1
```
