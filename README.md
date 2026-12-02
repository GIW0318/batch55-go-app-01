# batch55-go-app-integration-08

## 题面

联调前夜十点，集成群里同时冒出两条消息：合作方按昨天拿到的测试凭据调用沙箱，全部未授权；另一个团队说测试任务跑到一半被踢了出来。记录显示，一次重置只清了一半资源，代际没推进，旧凭据第二天还能用；另一次重置把生产环境的密钥一起列进了清理范围，受理阶段没人拦住。问题落在模块 `gsb/batch55-go-app-integration-08` 的文件 `integration_sandbox_epoch.go`，包名 `task`，核心类型 `IntegrationSandboxEpoch`。

它管理沙箱重置代际、测试凭据与生产隔离：每次成功重置把代际加一，旧代际测试凭据立即失效且不可恢复；重置期间测试调用被拒；失败回滚原代际；生产凭据与资源不参与重置。关键方法签名：
NewIntegrationSandboxEpoch(cfg SandboxConfig) *IntegrationSandboxEpoch
Config() SandboxConfig
SetNow(now time.Time)
RequestReset(scope ResetScope) (ResetTask, error)
CleanEnvironment(taskID string) (CleanReport, error)
SwitchEpoch(taskID string) (EpochState, error)
RollbackReset(taskID, reason string) (ResetTask, error)
IssueTestCredential(label string) (Credential, error)
RegisterProductionCredential(credentialID string) (Credential, error)
RegisterProductionResource(resourceID string) error
ValidateCredential(credentialID string) (CredentialCheck, error)
CurrentEpoch() EpochState
ResetTask(taskID string) (ResetTask, bool)
RevokedCredentials(epoch int) []Credential
CaptureFixture(name string) (Fixture, error)
Fixtures(epoch int) []Fixture
IsolationCheck(scope ResetScope) error
Snapshot() ([]byte, error)
Restore(data []byte) error

需要实现的行为：
1. 沙箱初始为代际一、可用状态；IssueTestCredential 为当前代际签发测试凭据，单代际数量达到配置上限返回 ErrCredentialLimit，超限不覆盖旧凭据。
2. RequestReset 要求任务标识非空；同一任务重复受理返回 ErrResetTaskExists，已有重置在途返回 ErrResetInProgress；范围内出现生产凭据或生产资源，受理阶段直接返回 ErrProductionInScope，不建立任务也不改变环境。
3. 受理成功的重置把环境置为重置中，代际保持不变，任务记录原代际与目标代际；重置期间测试凭据调用被拒，生产凭据不受影响。
4. CleanEnvironment 只接受已受理任务，把状态推进到清理中并返回清理资源数；重复清理或状态不符返回 ErrResetState，代际仍不变。
5. SwitchEpoch 只接受已清理任务，成功后代际恰好加一，全部旧代际测试凭据立即标记失效，任务进入已切换，环境回到可用。
6. RollbackReset 接受已受理、清理中或已清理任务，把环境退回原代际、任务记为失败回滚；失败回滚不增加代际，原代际测试凭据重新可用；已切换任务不得回滚。
7. ValidateCredential 对生产凭据始终校验通过，即使环境正在重置；测试凭据只在当前代际有效，旧代际返回 ErrCredentialRevoked，未知标识返回 ErrCredentialUnknown。
8. RevokedCredentials 按代际列出发失效的测试凭据；失效凭据不因再次校验、重新签发或快照恢复而复活，重新使用必须换新代际的新凭据。
9. CaptureFixture 在当前代际保存只读夹具快照，Fixtures 按代际列出；旧代际夹具不得被新代际复用或改写。
10. 生产凭据与生产资源各有独立登记，IsolationCheck 对混入生产资产的清理范围返回 ErrProductionInScope；生产资源不计入清理资源数。
11. Snapshot 保存代际、凭据、重置任务、失效清单与夹具快照，Restore 后代际、有效凭据、任务状态和失效清单一致；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
12. 任意时刻最多一个在途重置，并发受理只能一个成功，其余返回 ErrResetInProgress；代际切换与旧凭据失效在同一临界区完成，不得出现新代际已生效而旧凭据仍可用的窗口。硬约束：旧代际测试凭据不可恢复，只有切换前的失败回滚能让它重新可用；重置失败必须回到原代际，不得留下半个环境；生产凭据与生产资源绝不进入沙箱清理范围；代际只增不减，切换只推进一次；单代际测试凭据数与在途重置数都是硬上限；快照恢复要么全成要么全不成。
交付重置受理与切换记录、失效凭据清单和隔离核对结果；清单里还混着生产凭据，或旧代际凭据还能调用，就说明代际边界或隔离门没立住。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-integration-08`，包名 `task`，源码文件 `integration_sandbox_epoch.go`，测试位于 `tests/test_integration_sandbox_epoch_test.go`。只使用标准库。
