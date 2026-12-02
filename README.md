# batch55-go-app-privacy-05 / privacy_subprocessor_change_order

模块路径：`gsb/batch55-go-app-privacy-05`
包名：`task`
实现文件：`privacy_subprocessor_change_order.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-privacy-05` 导入实现）

## 题面

子处理者变更评审会上，三个客户的流量被摆在同一张变更单里：其中一个客户在异议窗口内提交了反对意见，运营却已经把另外两个客户的流量切到了新子处理者；审计追问这张单为什么出现部分生效，又发现冻结客户后来只凭一封邮件就被解除。问题落在模块 `gsb/batch55-go-app-privacy-05` 的 `privacy_subprocessor_change_order.go`，包名 `task`，类型 `PrivacySubprocessorChangeOrder`。它登记变更单、开启统一异议窗口、记录客户异议、整单结算、显式拆分并关闭父单。关键方法签名如下：

NewPrivacySubprocessorChangeOrder(cfg ChangeConfig) *PrivacySubprocessorChangeOrder
Config() ChangeConfig
SetNow(now time.Time)
RegisterOrder(orderID, subprocessor string, customers []string) (ChangeOrder, error)
Notify(orderID string) (ChangeOrder, error)
RaiseObjection(orderID, customer, reason string) (Objection, error)
SettleWindow(orderID string) (ChangeOrder, error)
Split(parentID, childID string, customers []string) (ChangeOrder, error)
ApplyToCustomer(orderID, customer string) (ChangeOrder, error)
ReleaseObjection(objectionID string, record RemediationRecord) (Objection, error)
Close(orderID string) (ChangeOrder, error)
Objections(orderID string) ([]Objection, error)
Order(orderID string) (ChangeOrder, bool)
Children(orderID string) ([]ChangeOrder, error)
WithdrawChild(childID string) (ChangeOrder, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：

1. 变更单登记要求单号、子处理者、客户范围非空，单号或子处理者为空分别返回 ErrInvalidOrder 与 ErrInvalidSubprocessor，客户不重复且不超过上限；重复单号返回 ErrOrderExists，范围非法返回 ErrInvalidScope，成功为草稿状态。
2. 通知只在草稿状态允许，开启第一轮异议窗口并记录截止时刻；重复通知返回 ErrOrderState，窗口长度取配置值。
3. 提出异议只允许在窗口内、且客户属于本单范围；范围外返回 ErrCustomerNotInScope，原因为空返回 ErrInvalidObjection，同一客户重复提出返回 ErrObjectionExists。
4. 结算窗口必须在截止时刻之后，提前结算返回 ErrWindowOpen；窗口内存在未解除异议时整单冻结，否则整单生效并记录生效时刻。
5. 一张变更单不允许内部部分生效：整单冻结或尚未生效时，对任何客户调用引入都返回 ErrOrderNotEffective，对范围外客户返回 ErrCustomerNotInScope，已同意的客户也不得先切换。
6. 需要分客户推进时，只能在通知中或待关闭阶段显式拆分；父单进入待关闭，子单继承子处理者并各自开启独立窗口，父单本身不生效。
7. 子单客户范围不得超出父单，也不得与已存在的兄弟子单重叠；超出父单返回 ErrScopeNotInParent，重叠返回 ErrScopeOverlap，空范围返回 ErrInvalidScope，子单数量受上限约束。
8. 子单各自结算；父单只在全部子单结算后关闭，仍有子单在窗口内返回 ErrChildrenPending；父单整单生效或关闭后不再接受新子单，拆分请求返回 ErrOrderNotSplittable。
9. 冻结客户解除必须提交同一单、同一客户且含方案与批准人的方案记录，缺失或不匹配返回 ErrRemediationRequired；解除后异议转为已解除，所属单回到通知中、窗口轮次加一并重新开窗。
10. 父单关闭不解除子单冻结，冻结子单仍按方案记录解除并重开窗口；子单重新结算后独立生效，父单保持已关闭。
11. 客户在窗口结束后补交的异议不改变已经结算的变更单，也不能倒推冻结已生效的单，只能凭新的变更单重新走通知与窗口。
12. 拆分后撤回子单时，父单关闭只统计仍存续的子单；同一子处理者在父单与子单重复出现时，引入凭据归实际生效的那张单。

硬约束：异议提出、窗口结算、拆分、解除与关闭按变更单串行，父单的任一客户异议与整单结算互斥，同一异议并发解除只能成功一次；子单范围校验与父单关闭在同一临界区完成。窗口长度、客户数、子单数都是硬边界，超限拒绝而不是只取前几项。快照保存父单、子单、异议、窗口轮次与方案记录，恢复后冻结状态与截止时刻不变；损坏载荷返回 ErrBadSnapshot 且现有内容不变。

交付材料包括父单与子单的状态表、异议与方案记录清单、窗口结算时间线；整单冻结、显式拆单与关闭条件都要能在本地复跑。

## 运行方式

```bash
cd batch55-go-app-privacy-05
go test ./...
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。

## 状态与审计速查

### 单据状态表

| 单据 | 合法迁移 | 约束 |
| --- | --- | --- |
| 父单 | `draft -> notifying` | `Notify` 只允许草稿，开启第 1 轮统一窗口 |
| 父单 | `notifying -> effective/frozen` | 未拆分时整单结算；有未解除异议则冻结 |
| 父单 | `notifying/pending_close -> pending_close` | 显式拆出子单；父单自身不生效 |
| 父单 | `pending_close -> closed` | 仅存续子单全部为 `effective/frozen` 后关闭 |
| 子单 | `notifying -> effective/frozen` | 独立窗口、独立结算；冻结不影响已关闭父单 |
| 子单 | `frozen -> notifying` | 提交匹配方案记录解除，轮次加一并重新开窗 |
| 子单 | `notifying -> withdrawn` | 只在结算前可撤回；撤回后父单关闭不再统计该子单 |

### 异议与方案记录

- 异议记录包含异议号、单据号、客户、原因、状态、提出时间与解除时间；状态为 `raised` 或 `released`。
- 同一单据同一客户只保留一条异议；异议只在当前窗口内可提出。
- 方案记录必须匹配同一单据、同一客户，并包含非空方案与批准人；记录随快照保存。
- 冻结单据只有在全部未解除异议处理完后，重新结算才不会再次冻结。

### 窗口结算时间线

1. `Notify` 在业务时钟 `t0` 开窗，截止为 `t0 + ObjectionWindow`。
2. `t < 截止时刻` 时 `SettleWindow` 返回 `ErrWindowOpen`；`t >= 截止时刻` 才允许结算。
3. 窗口内存在 `raised` 异议时整单冻结；否则整单生效并记录 `EffectiveAt = t`。
4. 冻结客户在 `t` 解除后，窗口轮次加一，新截止时刻为 `t + ObjectionWindow`。

### 本地复跑

```bash
GOCACHE=/tmp/go-build go test ./...
GOCACHE=/tmp/go-build go test -race ./...
GOCACHE=/tmp/go-build go vet ./...
```
