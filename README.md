# batch55-go-app-recommend-03 / recommend_coldstart_probe_budget

模块路径：`gsb/batch55-go-app-recommend-03`
包名：`task`
实现文件：`recommend_coldstart_probe_budget.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-recommend-03` 导入实现）

## 题面

新用户冷启动复盘时，运营把探针发放记录和标签证据表并排摊开：同一个用户点了两次，标签就被当成两个会话确认了；一批没有人响应的探针过期后，第二天的探索预算还是不够用；更奇怪的是，上周刚排除的标签又被召回探针重新探测。问题落在模块 `gsb/batch55-go-app-recommend-03` 的 `recommend_coldstart_probe_budget.go`，包名 `task`，类型 `RecommendColdstartProbeBudget`，负责探针预算、弱强证据、冷却与主动选择通道。关键方法签名保持如下：

NewRecommendColdstartProbeBudget(cfg ProbeConfig) *RecommendColdstartProbeBudget
Config() ProbeConfig
SetNow(now time.Time)
IssueProbe(userID, tag, objectID, sessionID string) (Probe, error)
RecordExposure(probeID string) (Probe, error)
RecordFeedback(probeID, sessionID string, positive bool) (TagEvidence, error)
PromoteTag(userID, tag string) (TagEvidence, error)
ExcludeTag(userID, tag, reason string) (TagEvidence, error)
ReopenTag(userID, tag string) (TagEvidence, error)
SelectTag(userID, tag string) (TagEvidence, error)
ReleaseBudget(probeID string) (Probe, error)
SnapshotInterest(userID string) (InterestSnapshot, error)
ExplainProbe(probeID string) (ProbeExplanation, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 配置给出每日探针预算、单标签每日上限、会话间隔、排除冷却、年度主动选择次数与探针有效期，默认每日 6 个探针、单标签 2 个、会话间隔 1 小时、冷却 30 天、年度 1 次、有效期 24 小时；判断按生效配置执行。
2. 发放探针要求用户、标签、对象与会话都非空，空值返回 ErrInvalidProbe；当日预算用尽返回 ErrBudgetExhausted，同一标签当日达到上限返回 ErrTagBudgetExhausted；成功后探针为已派发并带绝对到期时刻。
3. 每日预算与单标签计数按自然日重置；跨日后从完整预算开始，前一日未响应探针不占新一日额度。
4. 曝光只作用于已派发探针，重复曝光或对已响应、已过期探针曝光返回 ErrProbeState；只有已曝光探针可以记录反馈。
5. 反馈会话必须与探针会话一致，不一致返回 ErrSessionMismatch；正反馈同时增加弱证据与正证据，并按会话去重登记；负反馈只增加负证据；单次点击只算弱证据，不得直接确认。
6. 标签确认需要两个不同会话的正反馈，且首次与最后一次正反馈间隔不少于配置的会话间隔；满足后立即转已确认并记录确认时刻，同一会话重复点击不增加会话数。
7. PromoteTag 用于人工复核晋升：证据不足返回 ErrEvidenceInsufficient；已满足条件或已确认时返回当前证据。
8. 排除标签后状态为已排除并记录排除时刻与原因，冷却期为配置天数；冷却未满重开返回 ErrCooldownActive，冷却满后重开转探测中并清空弱、正、负证据与会话集合；对未排除标签重开返回 ErrTagNotExcluded。
9. 主动选择只接受未确认标签，立即转已确认、清零负证据并消耗年度额度；已确认标签再次主动选择返回 ErrTagConfirmed 且不消耗额度；额度按年度重置。对已排除标签，冷却满后主动选择可直接确认并开启新一轮证据。
10. 探针到期后回收预算：ReleaseBudget 只接受已过期且未响应的探针，回收每日与单标签名额并把探针置为已过期，不产生负证据；仍有效的探针返回 ErrProbeActive，重复回收返回 ErrProbeState；探针对象下架时按撤销处理并同样归还预算。
11. SnapshotInterest 返回单用户的探针、证据与当日已用预算，ExplainProbe 返回单探针及其证据与预算；两者都返回独立副本。
12. 快照保存探针、证据、冷却、年度额度与当日用量，恢复后状态与到期时刻一致，载荷损坏返回 ErrBadSnapshot 且不破坏现有账。硬性约束：每日预算与单标签上限是硬顶；确认必须两个不同会话且间隔达标；排除冷却按绝对时刻计算；主动选择每年一次且只对未确认标签生效；发放与回收在同一临界区完成，并发抢最后一个预算只能成功一个。再给出一张单用户探针账页，列出当日预算、各标签证据与冷却到期时间，作为下一轮发放依据。

## 运行方式

```bash
go test ./...
```
