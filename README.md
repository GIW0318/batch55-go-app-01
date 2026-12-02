# batch55-go-app-messaging-02 / messaging_push_registration

模块路径：`gsb/batch55-go-app-messaging-02`
包名：`task`
实现文件：`messaging_push_registration.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-messaging-02` 导入实现）

## 题面

<!-- prompt-start -->
售后群里有人贴出一张截图：一台测试手机先登录甲账号，退出后登录乙账号，甲账号的订单提醒仍然弹在这台手机上；另一位用户换了号码，新号码登记后旧号码的推送还在继续；还有一台设备被推送服务商标记失效，系统只把登记记录删掉，设备绑定却仍挂在用户名下，后台继续往失效地址投递。运营把三件事并到一张表里，发现标识、绑定与反馈各写各的，没有共同的冷却口径。问题落在模块 gsb/batch55-go-app-messaging-02 的 messaging_push_registration.go，包名 task，类型 MessagingPushRegistration，负责推送注册标识的登记、设备绑定、换绑、失效反馈与冷却清理。关键方法签名如下：

NewMessagingPushRegistration(cooldown time.Duration) *MessagingPushRegistration
RegisterToken(tokenID, deviceID string, at time.Time) (RegistrationView, error)
Bind(tokenID, userID string, at time.Time) (PushBinding, error)
Rebind(tokenID, userID string, at time.Time) (PushBinding, error)
Feedback(tokenID string, kind FeedbackKind, at time.Time) (RegistrationView, error)
PurgeExpired(now time.Time) ([]string, error)
BatchPurge(tokens []string, now time.Time) (int, error)
BindingFor(tokenID string) (PushBinding, bool)
TokensFor(userID string) []PushBinding
ActiveDeliveries(userID string) []string
Registration(tokenID string) (RegistrationView, bool)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要做到的行为：
1. 登记标识校验标识与设备，空值返回 ErrInvalidToken；新标识处于待验证，不带用户，也不产生绑定；重复登记同一设备返回既有状态，冷却结束后的重新登记可以更新设备。
2. 一个标识同一时刻只能绑定一个用户：待验证标识绑定后进入已绑定，同一用户重复绑定幂等，已绑给别的用户返回 ErrTokenBound，必须先走换绑。
3. 换绑立即解除旧绑定并建立新绑定，旧用户的可投递名单当场清空，新用户立即可投递；未绑定的标识换绑返回 ErrTokenNotBound。
4. 提供方失效反馈立即停止投递并解除当前绑定，标识进入冷却，冷却截止时刻为反馈时刻加构造时配置的时长；绑定记录保留为已解除供审计。
5. 冷却期内登记或绑定同一标识返回 ErrTokenCooldown，返回状态里带上冷却截止时刻；冷却期不允许被任何用户复用。
6. 有效反馈不改变已有绑定；未知反馈保持原状态，不得把已绑定标识改回待验证，也不得清除冷却。
7. 到期清理把冷却截止时刻已过的标识恢复为待验证并返回标识列表，按标识升序；未到期的保持冷却，列表为空。
8. 批量清理只处理传入清单中确实到期的标识并返回清理条数，清单外的标识与其他用户不受影响。
9. 同一标识重复收到失效反馈不延长冷却，冷却截止时刻保持第一次反馈算出的值；重复反馈不重复解除绑定。
10. 同一用户的多个设备各自独立，其中一个标识失效只停止该设备的投递，其他绑定仍可投递，用户名单按标识升序返回。
11. 提供方反馈延迟到换绑之后到达时，按反馈到达时的当前绑定归属处理，不追溯已经解除的旧绑定，也不把旧用户重新挂回。
12. 冷却到期与重新登记同时到达时，先完成到期清理再判断登记，二者只产生一个结果；导出与恢复保留冷却截止时刻、当前绑定与已解除记录，损坏载荷返回 ErrBadSnapshot。

硬约束：一个标识同一时刻只绑定一个用户；失效反馈立即停止投递并解除绑定；冷却期内不可被任何用户登记；冷却时长按构造配置固定，不按消息类型变更；绑定与反馈在同一临界区推进，导出看不到半份绑定。

请交付 messaging_push_registration.go 的实现、登记与绑定变更记录、一次失效反馈后的冷却清单，以及恢复前后的可投递名单对照。
<!-- prompt-end -->

## 运行方式

```bash
cd batch55-go-app-messaging-02
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
