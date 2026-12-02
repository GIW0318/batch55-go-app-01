# batch55-go-app-crm-04 / crm_lifecycle_stage

模块路径：`gsb/batch55-go-app-crm-04`
包名：`task`
实现文件：`crm_lifecycle_stage.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-crm-04` 导入实现）

## 题面

客服中心转来一张投诉单：客户的还款能力证据已经过期两周，生命周期却还停在“风险”阶段，续约团队照着这个阶段继续压价挽留；另一边，运营在冷却期里连点两次回退，客户从“成熟”一路掉到“潜在”，历史里却只多了一条记录。问题落在模块 `gsb/batch55-go-app-crm-04` 的 `crm_lifecycle_stage.go`，包名 `task`，核心类型 `CrmLifecycleStage`。它管理客户阶段单、证据账与阶段历史。关键方法签名保持如下：
NewCrmLifecycleStage(cfg StageConfig) *CrmLifecycleStage
Config() StageConfig
SetNow(now time.Time)
OpenCase(customerID string) (LifecycleStageCase, error)
CloseCase(customerID, reason string) (LifecycleStageCase, error)
ReactivateCase(customerID string) (LifecycleStageCase, error)
QueryCase(customerID string) (LifecycleStageCase, bool)
AttachEvidence(customerID string, ev StageEvidence) (StageEvidence, error)
Evidence(customerID string) ([]StageEvidence, error)
Evaluate(customerID, targetStage string) (Evaluation, error)
Advance(customerID, targetStage string, evidenceVersion int) (AdvanceResult, error)
RequestRollback(customerID, reason string) (RollbackRequest, error)
ConfirmRollback(customerID, requestID string) (RollbackRequest, error)
History(customerID string) ([]StageChange, error)
ArchivedChanges(customerID string) ([]StageChange, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 建档只接受非空客户标识，新单停在“潜在”、状态“活跃”；重复建档返回 ErrCaseExists，空白返回 ErrInvalidCustomer；未知客户的操作返回 ErrCaseNotFound，对已关闭客户继续挂证据或推进返回 ErrCaseClosed，重复关闭同样返回 ErrCaseClosed。
2. 每条证据有自己的证据编号、目标阶段、版本、生效时刻与失效时刻；编号空白或版本小于一返回 ErrInvalidEvidence，目标阶段必须是当前阶段之后的阶段，否则返回 ErrInvalidStage，失效时刻不晚于当前时刻返回 ErrEvidenceExpired；已经过期的证据不能补挂。
3. 证据只进不出；单客户未归档证据数达到上限后继续挂证据返回 ErrEvidenceLimit，已过期证据仍留在账上，不因失效被删除。
4. 判定按目标阶段收集证据快照：证据全部在有效期内且条数达到配置下限才算可推进；任一证据过期即不可推进，并列出过期证据编号；判定本身不改阶段、不改证据。
5. 推进只允许从当前阶段走到紧邻的下一阶段，跨档推进返回 ErrStageNotNext；证据不足返回 ErrEvidenceInsufficient，阶段保持原样。
6. 阶段变更的幂等键是客户、目标阶段与证据版本三者组合；同一组合重复提交返回原结果并标记为重复，不追加历史、不重复改阶段。
7. 证据版本与判定快照不一致时返回 ErrEvidenceVersionMismatch，不得按旧版本推进，阶段不前进。
8. 回退一次只退一档，必须先生成回退单再确认；未确认的回退单不改阶段，同一客户同时只允许一张待确认回退单。
9. 回退确认后按客户维度进入固定冷却，冷却内再次申请回退合并到原回退单并标记合并，不产生第二档，也不追加历史。
10. 阶段历史按单一序列追加，推进与回退共用序号；保留条数超过上限时最旧条目转入归档，History 只返回保留段，ArchivedChanges 能取到归档段，任何一条都不删除。
11. 客户注销后重新激活，阶段与冷却按原客户档案继承；同一份证据既指向推进目标又指向回退参照时，以当前阶段与目标阶段的先后关系取用；证据版本回退到旧版时，判定以提交时的版本为准，不回写已生效历史。
12. 快照保存阶段单、证据账、历史、归档与冷却截止；恢复后冷却和证据有效期按原时刻判断，损坏载荷返回 ErrBadSnapshot 且现有内容不变。硬约束：同一客户的判定、推进与回退写入必须在同一临界区完成，读方只能看到完整旧阶段或完整新阶段；幂等键重复只返回原结果；单客户证据上限、历史保留条数与冷却时长都是硬边界。
交付时请把客户从潜在推进到成熟再回退一档的完整历史打印出来，逐一标明证据版本与冷却截止时刻；历史与冷却对不上，就说明推进与回退还没有共用同一条序列。

## 运行方式

```bash
go test ./...
```
