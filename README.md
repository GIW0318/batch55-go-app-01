# batch55-go-app-privacy-06

模块路径 `gsb/batch55-go-app-privacy-06`，包名 `task`，核心文件 `privacy_decision_explanation.go`，类型 `PrivacyDecisionExplanation`。

## 题面

客服转来用户书面问询：同一笔额度调整，去年按旧规则拒绝，今天用新规则演示却解释成通过；复核员图省事，直接把原决策记录改成新结论，历史链上找不到当初依据；另一份解释包还带出同住人手机号。问题落在模块 gsb/batch55-go-app-privacy-06 的 privacy_decision_explanation.go，包名 task，类型 PrivacyDecisionExplanation，负责决策记录冻结、解释包重放与人工复核。关键方法签名保持如下：

NewPrivacyDecisionExplanation() *PrivacyDecisionExplanation
RegisterDecision(decisionID, subjectID, ruleVersion string, input map[string]string, hits []string) error
FreezeDecision(decisionID string) error
SetCurrentRuleVersion(version string) error
AcceptExplanationRequest(requestID, decisionID string) (*ExplanationRequest, error)
GenerateExplanation(requestID string) (*ExplanationPackage, error)
DeliverExplanation(requestID string) error
SubmitReview(reviewID, decisionID, reviewer string) (*Review, error)
ResolveReview(reviewID, outcome, newDecisionID string) (*Review, error)
DecisionChain(decisionID string) ([]string, error)
ExplanationsFor(decisionID string) ([]ExplanationPackage, error)
Records() []DecisionRecord
ExportLedger() ([]string, error)

需要修好的行为：
1. 登记决策记录校验决策号、主体与规则版本，空白返回 ErrInvalidArgument，重复登记返回 ErrDuplicateDecision；输入快照与命中项保存副本，登记后修改调用方映射不得影响记录。
2. 冻结只作用于已登记记录，未知记录返回 ErrDecisionNotFound；重复冻结幂等成功；冻结后规则版本、输入与命中项不可改变，切换当前规则版本也不得回写历史记录。
3. 解释请求可以在冻结前受理，未知决策返回 ErrDecisionNotFound，重复请求编号返回 ErrDuplicateRequest；请求初始为已受理。
4. 生成解释包只作用于已受理请求，记录未冻结返回 ErrNotFrozen，请求状态不符返回 ErrInvalidState；同一请求只能生成一次，并发生成只能有一个成功。
5. 解释只按冻结记录重放：规则版本、输入字段与命中项全部取自记录，不读当前规则版本，也不重新求值；解释包的请求、决策与规则版本三项必须与原记录一致。
6. 解释包中的第三方输入必须遮蔽：键名以 third_party. 开头的字段值输出为三个星号，并在遮蔽字段清单中按升序逐项列出；主体自身字段保持原值。
7. 交付只作用于已生成解释包，未生成返回 ErrInvalidState；交付成功标记包与请求为已交付，重复交付返回 ErrInvalidState；台账按决策、请求、复核三类记录登记顺序输出，状态取导出时的当前状态，分别形如 decision:<决策号>:<规则版本>:<状态>、request:<请求号>:<决策号>:<状态>、review:<复核号>:<决策号>:<结论>。
8. 提交复核只针对决策链上的最新记录，旧记录返回 ErrNotLatest；复核号、复核人与决策号为空返回 ErrInvalidArgument，未知决策返回 ErrDecisionNotFound，重复复核号返回 ErrDuplicateReview。
9. 复核结论为维持时只关闭复核单并把原记录标为已维持，不新增决策记录，决策链长度不变；已解决的复核单再次处理返回 ErrInvalidState。
10. 复核结论为改判时必须提供已登记的新决策号，改判生成新记录，原记录转为已被替代，原记录保持冻结可查；新记录标注被替代记录，决策链按从旧到新返回两条。
11. 规则版本下线时，历史解释包仍按冻结记录里的版本重放，不用当前版本替换，也不因版本下线而拒绝已受理的解释请求。
12. 同一决策记录在解释尚未交付期间收到多次解释请求时合并为同一次生成，只产出一个解释包，不重复计交付次数。

硬性约束：解释只基于冻结记录，记录一旦冻结不可改写；改判生成新记录并保留原记录，不能覆盖；解释包中第三方输入必须遮蔽；同一请求的生成与交付必须原子完成，并发生成只产生一个解释包；复核只针对最新记录。交付时请把决策、解释请求、解释包与复核单按时间线排开，说明哪一版规则解释了哪一条结论、改判后又新开了哪条记录。

## 运行

```bash
go test ./... -count=1
```
