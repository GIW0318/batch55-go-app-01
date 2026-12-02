# batch55-go-app-privacy-10

## 题面

合规抽查翻出一张处理者协议：附件清单少了一份数据处理说明，另一条附件引用的条款在签署时的条款集里根本不存在，协议却已经生效；同月这份协议到期后，新登记的处理活动仍被系统放行。复核时还发现，同一处理者同一业务范围并存过两份有效协议；撤销记录只有状态变更，没有留下谁在何时因为什么撤销。问题落在模块 `gsb/batch55-go-app-privacy-10` 的文件 `privacy_processing_agreement_gate.go`，包名 `task`，核心类型 `PrivacyProcessingAgreementGate`。签署一致性与活动准入是两道门，不能互相兜底。关键方法签名：
NewPrivacyProcessingAgreementGate(cfg AgreementConfig) *PrivacyProcessingAgreementGate
Config() AgreementConfig
SetNow(now time.Time)
RegisterClauseSet(version int, clauseIDs []string) error
CurrentClauseSet() (ClauseSet, error)
CreateAgreement(spec AgreementSpec) (ProcessorAgreement, error)
AddAttachment(agreementID, attachmentID, clauseID string) (ProcessorAgreement, error)
RemoveAttachment(agreementID, attachmentID string) (ProcessorAgreement, error)
SubmitForSignature(agreementID string) (ProcessorAgreement, error)
Sign(agreementID string) (ProcessorAgreement, error)
AdmitActivity(activityID, processorID, scope string) (ProcessingActivity, error)
CompleteActivity(activityID string) (ProcessingActivity, error)
ExpireAgreements(now time.Time) (int, error)
Revoke(agreementID, reason string) (ProcessorAgreement, error)
AgreementState(agreementID string) (ProcessorAgreement, bool)
Activities(processorID, scope string) []ProcessingActivity
AuditLog(agreementID string) []AuditEntry
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 注册条款集要求版本号高于当前版本且条款标识不重复，否则返回 ErrClauseSetStale 或 ErrInvalidClauseSet；注册成功后成为当前条款集，查询返回副本。
2. 创建协议校验标识、处理者、范围与生效截止，条款集版本必须等于当前版本，否则返回 ErrClauseSetStale；同标识重复创建返回 ErrAgreementExists，新协议停在草稿。
3. 附件增删只允许草稿协议，已签署返回 ErrAgreementSigned；提交签署转待签署，重复提交保持，草稿直接签署返回 ErrAgreementState；附件标识重复返回 ErrAttachmentExists，移除不存在附件返回 ErrAttachmentNotFound。
4. 签署前核对必附附件齐全且引用条款存在于所选条款集，缺附件返回 ErrMissingAttachment，引用不存在条款返回 ErrUnknownClause，协议停在待签署。
5. 条款集版本不等于当前版本返回 ErrClauseSetStale。
6. 同一处理者同一业务范围已有有效协议时签署返回 ErrAgreementConflict；签署成功冻结条款与附件清单、记录签署时刻，并记 action 为 signed 的审计，此后条款集改版或移出条款不改冻结，增删附件一律返回 ErrAgreementSigned。
7. 受理活动按处理者与范围匹配有效协议，无协议返回阻断活动并写明原因；更换业务范围后，原范围已登记活动归原协议完成，新范围只按新协议准入；活动标识重复返回 ErrActivityExists。
8. 完成活动只接受已准入活动，完成时刻写入记录；已阻断活动返回 ErrActivityBlocked，重复完成按已完成返回。
9. 到期扫描把截止时刻不晚于当前的有效协议转已到期，返回数量；到期后新活动被阻断，到期前已准入的活动仍可完成。
10. 撤销把有效协议转已撤销并保留原因，记 action 为 revoked 的审计，新活动立即阻断；撤销前已准入未开始的活动按已登记处理，可完成不得新增；对非有效协议撤销返回 ErrAgreementState。
11. 补签只对未来活动开放准入，不恢复已阻断；到期或撤销协议不得改回有效。
12. 快照保存条款集、协议、冻结清单、活动与审计，恢复后有效协议与阻断不变；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
硬约束：签署只能从待签署执行，签署校验、冻结、转生效与唯一协议判定在同一临界区完成，并发签署同一处理者同一业务范围只能有一个成功；到期或撤销立即阻断新增活动，已登记活动可完成但不恢复已阻断；补签协议只对未来活动开放准入；快照恢复要么全成要么全不成。交付一份签署与准入对照表：写清条款集版本、必附附件是否齐全、冻结数、有效期与状态，再列出每项活动准入或阻断依据。对照表里出现补签后恢复已阻断活动，就说明两道门被合并成了一道。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-privacy-10`，包名 `task`，源码文件 `privacy_processing_agreement_gate.go`，测试位于 `tests/test_privacy_processing_agreement_gate_test.go`。只使用标准库。
