# batch55-go-app-recommend-04 / recommend_explanation_fingerprint_gate

模块路径：`gsb/batch55-go-app-recommend-04`
包名：`task`
实现文件：`recommend_explanation_fingerprint_gate.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-recommend-04` 导入实现）

## 题面

故障复盘会上，推荐团队先看两段录屏：用户已经屏蔽“浏览行为”类理由，解释卡片里仍然出现同类理由；另一个商品的成交价改过两次，页面还在引用打包时的旧价；更糟的是一次信号值改回原值后，已经判过期的理由又冒了出来。问题落在模块 `gsb/batch55-go-app-recommend-04` 的 `recommend_explanation_fingerprint_gate.go`，包名 `task`，核心类型 `RecommendExplanationFingerprintGate`。它管理信号指纹、解释包与读取过滤账。关键方法签名保持如下：
NewRecommendExplanationFingerprintGate(cfg GateConfig) *RecommendExplanationFingerprintGate
Config() GateConfig
SetNow(now time.Time)
ValueFingerprint(canonicalValue string) string
ObserveSignal(obs SignalObservation) (Signal, error)
QuerySignal(objectID, signalKey string) (Signal, bool)
SetBlockedType(userID, signalType string, blocked bool) error
BlockedTypes(userID string) []string
PublishExplanation(draft ExplanationDraft) (ExplanationPackage, error)
ReadExplanation(userID, objectID, requestID string) (ExplanationView, error)
QueryPackage(objectID, requestID string) (ExplanationPackage, bool)
PackageByID(packageID string) (ExplanationPackage, bool)
PackageStatus(objectID, requestID string) (ExplanationStatus, bool)
ExpiredReasonKeys(objectID, requestID string) []string
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 观测信号校验对象、信号键、类型与规范值都非空，否则返回 ErrInvalidSignal；同一对象同一键再次观测按更新处理，只改当前值、指纹与观察时刻，不新增一条，新增超上限返回 ErrSignalLimit。
2. 指纹只按信号规范值计算，同一规范值得到同一指纹；展示文案、单位换算、千分位或本地化变化不得改变指纹。
3. 屏蔽类型按用户维度维护，重复屏蔽幂等，空白用户或类型分别返回 ErrInvalidUser 与 ErrInvalidSignal；屏蔽列表按类型字典序返回，解除屏蔽只影响之后的建包与读取。
4. 建包要求对象、请求、用户非空，分别返回 ErrInvalidObject、ErrInvalidDraft 与 ErrInvalidUser；理由条数在一到五之间，超出范围返回 ErrInvalidDraft，每条理由绑定一个信号键；未知信号返回 ErrSignalNotFound，重复信号键返回 ErrDuplicateReason，信号类型不一致按无效草稿拒绝。
5. 建包时按当时屏蔽集剔除被屏蔽类型；被剔除的理由不进入解释包，之后解除屏蔽也无法补回，包内理由数至少保留一条。
6. 每条理由只绑定一个信号值、一个值指纹与一个观察时刻；解释包发布后只读，信号变化不修改包内快照。
7. 同一对象同一请求任一时刻最多一个已发布包，重复建包返回 ErrPackageNotExhausted；并发建包只能有一个成功。
8. 读取时按当前屏蔽集再过滤一次：被屏蔽类型只是不可见，不算过期；解除屏蔽且指纹仍匹配时该理由重新出现；读取不存在的包返回 ErrPackageNotFound。
9. 读取时用当前信号规范值重算指纹，与包内指纹不一致就把该条标记为永久过期并过滤；信号值改回原值也不撤销已落下的过期标记。
10. 只有某次读取校验发现不匹配才落过期标记，值改动后未经过读取校验又改回原值的，不追溯判定；过期标记只追加到读取侧账本，不写回包。
11. 全部理由被过滤时返回空解释与过滤原因计数，不返回通用解释或占位文案；只有旧包全部理由都被标记过期后才允许重建，重建生成新包，旧包置为被替代并留档。
12. 快照保存信号、屏蔽类型、解释包与读取侧过期账本；恢复后过期标记和屏蔽状态继续生效，状态查询回传总数、过期数、是否全部过期与包状态，损坏载荷返回 ErrBadSnapshot 且现有内容不变。硬约束：每包一到五条理由；同一对象同一请求最多一个已发布包；过期标记只追加不撤销；屏蔽在建包与读取两个时点都过滤。
交付时请把同一解释包的两次读取并排打印：一次在信号变更前，一次在变更后，标出每条理由的指纹、屏蔽过滤与过期标记；两次结果相同或出现通用解释文案，都说明读取闸门没有生效。

## 运行方式

```bash
go test ./...
```
