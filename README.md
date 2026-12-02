# batch55-go-app-privacy-09

模块路径：`gsb/batch55-go-app-privacy-09`
包名：`task`
核心文件：`privacy_agent_authority.go`
核心类型：`PrivacyAgentAuthority`

## 题面

合规审计把最近三个月的数据主体请求抽样摆到桌面：一位代理人只拿到访问授权，却替客户提交了删除请求，系统照样把删除任务排进了执行队列；另一位客户的授权已经被撤销，挂着该授权的请求仍然跑完了；更麻烦的是，当代理人凭据不匹配时，接口返回“主体不存在”，而凭据过期时返回“授权无效”，错误差异足以让人试探主体是否存在。审计要求请求人与权利主体分开记账，代理授权独立核验，核验失败的对外答复完全一致。请在模块 `gsb/batch55-go-app-privacy-09` 的文件 `privacy_agent_authority.go` 中实现类型 `PrivacyAgentAuthority`，包名 `task`。

关键方法签名：
NewPrivacyAgentAuthority(cfg AuthorityConfig) *PrivacyAgentAuthority
RegisterSubject(subjectID string) (Subject, error)
SubmitRequest(req AgentRequest) (AgentRequest, error)
RegisterAuthority(auth AgentAuthority) (AgentAuthority, error)
VerifyAuthority(requestID string) (Verification, error)
HoldRequest(requestID, reason string) (AgentRequest, error)
ResumeRequest(requestID string) (AgentRequest, error)
CompleteRequest(requestID string, expectedVersion int) (AgentRequest, error)
RevokeAuthority(authorityID, reason string) (RevocationReport, error)
TerminateRequest(requestID, reason string) (AgentRequest, error)
RequestState(requestID string) (AgentRequest, bool)
Requests() []AgentRequest
AuthorityLedger() []AgentAuthority
AuthorityState(authorityID string) (AgentAuthority, bool)

需要落实的行为：
1. 登记主体校验标识非空，重复登记返回 ErrSubjectExists；登记授权校验授权号、主体、代理人、范围与有效期，范围只能取访问、删除、更正、可携带四类动作。
2. 提交请求要求请求号、主体号、请求人、动作与授权号齐全；重复请求号返回 ErrRequestExists，未完成请求数达到上限返回 ErrLimitReached，新请求状态为已受理且版本为一。
3. 提交阶段不因主体不存在而拒绝，也不急着核验授权；请求人与权利主体分别记账，请求只挂一个授权凭据。
4. 核验在调用时读取授权当前状态：授权必须存在、未撤销、当前时刻落在有效期内、授权主体与请求主体一致、授权范围覆盖请求动作，五项缺一不可。
5. 核验通过把请求推进到处理中并清空对外答复，授权状态记为有效；核验不通过把请求挂起，并把统一答复写入请求与核验结果。
6. 无论失败原因是授权不存在、授权已撤销、授权过期、主体不匹配还是范围不覆盖，对外答复都必须完全相同；核验结果内部的排查原因不得出现在对外答复里。
7. 挂起请求恢复处理时必须重新核验，不得复用别的请求或上一次核验的结论；恢复时授权已过期或已撤销的，请求保持挂起。
8. 撤销授权立即把该授权置为已撤销，并终止所有挂着它且尚未完成的请求；撤销报告按请求号排序列出被终止的请求与数量，重复撤销不产生新的终止。
9. 已完成或已终止的请求不再接受核验、挂起与恢复；撤销后迟到的完成请求返回 ErrStateConflict，不得把状态改回已完成。
10. 完成请求要求传入当前版本号，版本落后返回 ErrVersionStale 且状态不变；完成成功状态转为已完成。
11. 终止请求对未完成请求生效，重复终止返回同一个已终止记录；未完成请求数与授权数都是硬上限，释放后才能再提交。
12. 快照保存主体、授权、请求、版本与当前时刻，恢复后请求状态、授权撤销标记与统一答复不变；载荷损坏返回 ErrBadSnapshot 且现有内容不变。

硬约束：授权范围必须覆盖请求动作才允许处理；撤销即终止未完成请求；核验失败答复与不存在主体的答复完全一致；同一请求只有一个有效授权；撤销与处理按请求版本串行；核验结果不跨请求缓存，有效期校验在核验时进行。上线前提供请求与授权对照表，每个请求一行，写清请求人、权利主体、动作、授权号、核验时刻、核验结论、对外答复与请求版本；对照表里一旦出现第二种失败答复，这版核验就不能上线。

## 运行方式

```bash
cd "/mnt/d/CC-领域专项/工作区/batch55-go-app/batch55-go-app-privacy-09"
go build ./...
go vet ./...
go test ./... -count=1
```

测试文件位于 `tests/test_privacy_agent_authority_test.go`，包名 `task`，通过 `impl "gsb/batch55-go-app-privacy-09"` 引用实现。
