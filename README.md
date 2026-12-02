# batch55-go-app-integration-02

## 题面

应用下架后的第二天，运维在调用日志里看到旧集成仍在打接口：管理页上的安装记录已经消失，凭据却还能通过校验，Webhook 队列里积着一批没人认领的事件。更麻烦的是，保留期内重装回来的租户发现旧凭据也跟着复活，到期清除和重装撞在一起时，安装有时停在既非有效也非清除的半恢复状态。请在模块 `gsb/batch55-go-app-integration-02` 的 `integration_install_uninstall.go` 中补齐包 `task` 里的 `IntegrationInstallUninstall`，对外签名保持：`NewIntegrationInstallUninstall(int,int) *IntegrationInstallUninstall`、`Install(string,string) (Installation,error)`、`BeginUninstall(string,int64) (UninstallTicket,error)`、`ReclaimCredentials(string) (ReclaimResult,error)`、`Reinstall(string,int64) (ReinstallResult,error)`、`Purge(string,int64) (PurgeResult,error)`。

需要修好的行为：
1. 安装生效后签发凭据，安装标识与租户不能为空；卸载受理后旧凭据调用立即返回 ErrCredentialRejected，不能等到冻结或回收阶段才失效。
2. 卸载按冻结、凭据回收、事件排空、保留期、清除五段推进，阶段回执按发生顺序记录，同一阶段不能重复记两次；跳段或倒序推进返回 ErrInvalidStage。
3. 冻结后不再接受任何新调用；未冻结不得回收凭据，未回收不得进入排空，删除安装记录本身不能代替其中任何一段。
4. 凭据回收后旧凭据永不复用；重装只恢复安装身份并签发新凭据，安装回到已生效，旧凭据仍然无效，重装回执要区分恢复的身份与新凭据，身份沿用原安装标识。
5. 保留期内重装成功；保留期最后一天重装是否放行按传入的截止时刻判定，越过截止返回 ErrRetentionExpired，不能按本地时钟提前裁决。
6. 保留期结束后重装拒绝；清除为终态，清除后不可再恢复，重装返回 ErrReinstallAfterPurge，清除结果列出已回收凭据与已丢弃事件。
7. 事件排空有截止时刻；截止前裁决返回 ErrDrainDeadlineNotReached，截止后未确认事件按丢弃留痕，且不再阻塞清除。
8. 卸载时仍有大量在途事件，排空只处理已确认的那部分，其余保留到截止裁决；事件再多也不能把安装卡在排空中，已确认事件不得重复排空。
9. 重装与排空截止同时到达时只允许一个结果，不得出现安装已生效但事件仍在排空的半恢复状态，迟到裁决只能落到丢弃或排空之一。
10. 凭据回收必须在冻结之后，事件排空必须在回收之后；阶段回执查询要能看到当前阶段与历史阶段，历史顺序不得被后续重装改写。
11. 重装与清除并发时只有一个结果：重装成功则清除失败，清除成功则重装返回不可恢复，两个结果都不得留下半套凭据或半套事件。
12. 保留期与排空宽限在构造时配置，各阶段时刻由调用方传入并按天序号解释：卸载受理的起始时刻为起始天序号，排空截止日为起始天序号加排空宽限，保留期最后一天为起始天序号加保留天数减一，清除最早从起始天序号加保留天数开始，不按 Unix 秒或本地时钟换算；不可恢复清单要列出已回收凭据与已丢弃事件，导出顺序稳定，供客服核对。

硬性约束：冻结后不再接受新调用，旧凭据永不复用，清除为终态；排空截止后未确认事件按丢弃留痕。卸载五阶段必须按顺序推进，回收在冻结后、排空在回收后；重装与清除并发只能有一个结果，凭据状态、事件状态与安装状态在同一临界区更新，任何时刻都不得让旧凭据重新生效。

交付源码、阶段回执样例与排空截止裁决记录。

## 运行方式

```bash
cd batch55-go-app-integration-02
go test ./...
```

模块路径为 `gsb/batch55-go-app-integration-02`，包名为 `task`，实现文件为 `integration_install_uninstall.go`。
