# batch55-go-app-integration-09

## 题面

接口契约评审会上，合作方把升级后的联调记录投在屏幕上：能力版本从一推到二，旧沙箱认证还在放行全量生产调用；运维一着急把能力整体停用，已签发的凭据也跟着被回收；另一家合作方在重新认证期间又被推了一次版本，认证通过后系统直接恢复正式。评审结论很直接：认证、版本与受限档必须绑在一起，不能各管各的。问题落在模块 `gsb/batch55-go-app-integration-09` 的文件 `integration_partner_capability_cert.go`，包名 `task`，核心类型 `IntegrationPartnerCapabilityCert`。它负责伙伴能力开通、认证版本绑定、受限档裁决与恢复记录。关键方法签名：
RegisterPartner(partnerID, qualificationID string, validUntil time.Time) error
OpenCapability(partnerID, capabilityID string, version int, restrictedMode string, rateLimit int, at time.Time) (Capability, error)
RegisterCertification(partnerID, capabilityID, certID string, version int, passed bool) (SandboxCertification, error)
AdvanceVersion(partnerID, capabilityID string, newVersion int) (VersionReport, error)
CapabilityState(partnerID, capabilityID string) (CapabilityState, error)
CompareVersion(partnerID, capabilityID string) (VersionReport, error)
RestoreFormal(partnerID, capabilityID string) (Capability, error)
CallVerdict(partnerID, capabilityID string, at time.Time) (Verdict, error)
Records(partnerID, capabilityID string) ([]Record, error)
ExportSnapshot() ([]byte, error)
RestoreSnapshot(data []byte) error

需要修好的行为：
1. 伙伴登记要求伙伴标识与资质标识非空、资质到期时刻晚于开通时刻才可用于开通；重复登记返回 ErrPartnerExists，登记时资质已经过期的伙伴不得进入开通流程。
2. 开通能力要求资质在开通前有效，并且该能力当前版本已有通过的沙箱认证；认证未通过不产生有效认证版本，任一条件不满足分别返回 ErrQualificationExpired 与 ErrCertificationRequired。
3. 认证结果绑定具体能力版本，同一伙伴同一能力同时只允许一个有效认证；已有有效认证时再登记返回 ErrVersionConflict。
4. 资质只在开通前查询一次并固化；开通后资质到期不改变能力的调用状态，也不回收已签发凭据，调用裁决只看固化资质与认证版本，不按当前时刻重查资质。
5. 能力有只读与限额两种受限档，开通时声明；受限档必须按声明执行，不能把能力整体停用，档位与限额在能力上可查且档位不能为空。
6. 能力版本推进把旧认证转为已过期，已开通能力降到受限档并留下降级记录，降级原因与档位必须可查，版本报告给出旧版本、新版本、认证状态与当前档位。
7. 受限期间生产调用仍有响应：只读档返回只读裁决，限额档返回每分钟上限，调用不被拒绝。
8. 重新认证只认当前能力版本；认证通过且版本匹配才能调用恢复正式，版本不匹配返回 ErrCertVersionMismatch，补交旧版本认证不能用于当前版本的恢复。
9. 恢复正式只回到通过认证的当前版本，并留下恢复记录；版本回退不复活任何已过期认证。
10. 同一能力并发提交两份认证只能一份生效，另一份返回 ErrVersionConflict；并发登记按能力加锁，不能出现两个有效认证。
11. 快照保存伙伴、能力、认证与降级恢复记录；恢复后受限档、认证版本与记录都保持原样。
12. 资源上限：同一能力只保留一个有效认证版本，降级与恢复记录按时间追加，不因重复查询而增长。硬约束：生产开通只查一次资质；同一能力只允许一个有效认证版本；版本推进只降档不停用、不回收凭据；认证版本与当前版本不一致时不得恢复正式。交付版本对照表、受限档裁决样例与恢复记录，本地测试全部通过后交回。

## 运行方式

```bash
go test ./... -count=1
```

模块路径为 `gsb/batch55-go-app-integration-09`，根目录实现包名为 `task`，测试位于 `tests` 目录。
