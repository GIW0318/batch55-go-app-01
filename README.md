# batch55-go-app-support-02 / support_escalation_chain

模块路径：`gsb/batch55-go-app-support-02`
包名：`task`
实现文件：`support_escalation_chain.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-support-02` 导入实现）

## 题面

<!-- prompt-start -->
周三下午，客服后台积了三张升级单，每一张都缺一段说不清的经过：第一张工单已经从一线跳到二线，二线却说自己从未点过接手；第二张在跳级之后，一线又补了一条确认，页面当前处理人跟着变了回去；第三张更麻烦，主管处理完想退回一线，系统允许退回两次，历史里两条确认记录还互相覆盖。三张单子都没有留下谁在什么时候接过手，也没有说明为什么只能退回一次。值班主管把这几张单摊开，发现升级链只记了当前层级，没有把交接凭证、确认时限和回落资格串起来。问题落在模块 gsb/batch55-go-app-support-02 的 support_escalation_chain.go，包名 task，类型 SupportEscalationChain，负责固定层级的升级链、层级交接凭证、超时跳级与一次回落。关键方法签名如下：

NewSupportEscalationChain(tiers []TierSpec) (*SupportEscalationChain, error)
Start(chainID, ticketID string, at time.Time) (ChainSnapshot, error)
RequestHandoff(chainID string, level int, receiver string, at time.Time) (TierHandoff, error)
SetDelegate(chainID string, level int, delegate string) error
ConfirmHandoff(chainID string, level int, by string, at time.Time) (TierHandoff, error)
Timeout(chainID string, level int, at time.Time) (ChainSnapshot, error)
Escalate(chainID, reason string, at time.Time) (ChainSnapshot, error)
Fallback(chainID string, level int, at time.Time) (ChainSnapshot, error)
Close(chainID string, at time.Time) error
Chain(chainID string) (ChainSnapshot, bool)
Handoffs(chainID string) []TierHandoff
Events(chainID string) []ChainEvent

需要做到的行为：
1. 层级按 1 到 N 固定升序，最多 6 级；层数超出范围、层级不连续或确认时限非正都拒绝建链，超过层数上限返回 ErrTierLimit。
2. 发起升级链后当前层级为 1，状态为待交接；同一工单重复发起返回既有链，不新建第二张链、不重置当前层级与历史（这条按业务幂等处理）。
3. 交接凭证带上层级、接收人、请求时刻与按该级配置算出的截止时刻；同一链同一级只允许一张待确认凭证，重复请求返回 ErrHandoffNotPending，接收人变更要先撤销旧凭证再重新申请。
4. 截止时刻内确认把凭证置为已确认、层级置为已交接、链进入处理中；确认人可以是接收人登记的休假代理，凭证归属仍记原接收人，代理姓名单独留痕。
5. 未到截止时刻就调用超时返回 ErrTimeoutEarly；超过截止时刻仍未确认，凭证记为已超时且未接手，链只向前跳一级，原层级与原因写入事件。
6. 跳级之后旧层级再补确认返回 ErrHandoffExpired，链的当前层级与状态保持不变，迟到确认不得改写当前处理人。
7. 只有当前层级已确认才能向上升级，每次只前进一级；升级事件类型记为 escalate，并保存原层级、目标层级与原因；未确认就升级返回 ErrHandoffNotConfirmed。
8. 回落只能指向低于当前层级、且仍持有已确认交接凭证的层级；目标没有有效凭证返回 ErrFallbackNoCredential，目标不低于当前层级返回 ErrTierOrder。
9. 每条链只能回落一次，第二次返回 ErrFallbackUsed；回落不删除任何已确认层级的交接记录，历史查询仍能看到每一级。
10. 链关闭后任何升级、确认、回落都返回 ErrChainClosed；关闭前已完成的确认记录继续保留。
11. 确认时限按级配置并随凭证固化，不做策略版本求值；同一条链的状态推进串行完成，交接记录最多 24 条，达到上限后拒绝继续跳级而不是覆盖旧记录。

请交付 support_escalation_chain.go 的实现与 tests 目录下现有用例的通过记录，另附一段说明，交代跳级、回落和迟到确认三者的先后关系，并写清确认时限按级固化的依据与回落目标的筛选顺序。
<!-- prompt-end -->

## 运行方式

```bash
cd batch55-go-app-support-02
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
