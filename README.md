# batch55-go-app-messaging-10

## 题面

发信域名的值班记录连着三晚写着同一句话：新域名第一天就按全量放行，退信率冲到两位数才有人发现；第二天运营把投诉率超线的域名手工停掉，当晚又以已经恢复为由直接跳回稳定档，第三天再次被投诉打回。记录里还夹着一条：同一域名下两个租户共用信誉，一个租户群发把另一个租户的事务邮件一起拖下了水。问题落在模块 `gsb/batch55-go-app-messaging-10` 的文件 `messaging_sender_reputation.go`，包名 `task`，核心类型 `MessagingSenderReputation`。预热、配额、降级与恢复必须按同一份域名信誉账推进。关键方法签名：
NewMessagingSenderReputation(cfg ReputationConfig) *MessagingSenderReputation
Config() ReputationConfig
SetNow(now time.Time)
RegisterDomain(domain, tenantID string) (SenderDomain, error)
AttachTenant(domain, tenantID string) error
Tenants(domain string) []string
VerifyDomain(domain string) (SenderDomain, error)
PlanWarmup(domain string) (WarmupPlan, error)
AdmitSend(domain string, count int) (SendDecision, error)
RecordOutcome(domain string, sent, bounced, complained int) (ReputationState, error)
Degrade(domain, reason string) (SenderDomain, error)
Pause(domain, reason string) (SenderDomain, error)
BeginObservation(domain string) (SenderDomain, error)
FinishObservation(domain string) (SenderDomain, error)
DomainState(domain string) (SenderDomain, bool)
RemainingQuota(domain string) int
Snapshot() ([]byte, error)
Restore(data []byte) error
需要修好的行为：
1. 登记域名校验域名与租户，同域名重复登记返回 ErrDomainExists；登记后停在待验证，档位零、当日配额零。附加租户共享该域名信誉并按字典序返回，所有租户共享档位、配额与冻结状态，一个租户越线，其他租户一并受限。
2. 验证只接受待验证域名，验证后进入预热中，档位一、预热第一天，当日配额取配置中档位一的固定值。
3. 预热计划返回当前预热天数、档位、当日配额与剩余配额；跨过新的自然日时重置当日已用与冻结标记，预热中的域名按天把档位升一级，直到稳定档；节假日流量低谷不顺延预热天数，也不因发送量低跳过档位。
4. 发送准入只对已验证域名开放，待验证返回 ErrDomainNotVerified，已暂停返回 ErrDomainPaused；一次申请超过当日剩余配额时只放行剩余量，不允许透支。
5. 当日配额用尽后剩余配额为零，再次申请只放行零，不回退也不跨日借额。
6. 结果回写校验发送量、退信量与投诉量，任一为负或退信加投诉超过发送量返回 ErrInvalidOutcome；按本批发送量计算千分比。
7. 投诉率或退信率超过配置线时立即降一级档位、进入受限并冻结当日剩余配额，记录原因；档位最低降到一，不得清零。
8. 受限与暂停状态下发送准入只放行零，暂停立即生效并保留原因；受限域名的剩余配额恒为零。
9. 恢复观察只能从受限状态开始，否则返回 ErrObservationNotAllowed；完成观察必须等满一个观察窗口，未满返回 ErrObservationWindow。
10. 观察期内结果回写再次越线时终止本轮观察、退回受限并再降一级，随后完成观察返回 ErrNoObservation。
11. 观察窗口满且期间未越线时只升一级档位，未到稳定档就回到预热中，到稳定档才进入稳定；不允许一次跳回稳定档。
12. 快照保存域名档位、预热天数、当日已用、冻结标记、观察起点与租户列表，恢复后配额与状态不变；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
硬约束：发送准入、配额扣减、结果回写、降级与冻结在同一临界区完成，并发申请不得超出当日配额；每日配额按档位固定，越线当日冻结；恢复至少经过一个完整观察窗口且每次只升一级；快照恢复要么全成要么全不成。交付一份域名信誉账：每个域名一行，写清所属租户、当前档位、当日配额与已用、冻结原因、观察起点和下一次可升档条件。信誉账上出现跨级升降或同一域名两套配额，就说明预热与信誉还没有共用一把尺。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-messaging-10`，包名 `task`，源码文件 `messaging_sender_reputation.go`，测试位于 `tests/test_messaging_sender_reputation_test.go`。只使用标准库。
