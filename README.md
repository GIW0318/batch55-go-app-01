# batch55-go-app-privacy-04

模块路径：`gsb/batch55-go-app-privacy-04`
包名：`task`
源文件：`privacy_assessment_gate.go`

## 题面

季度审计翻到一张处理活动变更单：接收方从内部客服换成了外部云呼叫中心，变更单上只有一个总评估结论，上线日期却早于评估结论三天。追问下去，同一张单涉及联系方式与账单地址两个数据类别，前者的评估通过了，后者的评估还在进行，系统却把两类一起切到了新目的；另一张单里，评估过期后联系方式仍在按新目的处理，账单地址却回到了旧方式。请在模块 `gsb/batch55-go-app-privacy-04` 的 `privacy_assessment_gate.go` 中实现 `PrivacyAssessmentGate`，按处理活动、变更单、数据类别与评估结论四本账收口。

对外接口保持一致：`NewPrivacyAssessmentGate() *PrivacyAssessmentGate`、`RegisterActivity(activityID string, baseline map[string]string) error`、`SubmitChange(changeID, activityID string, categories []string, newPurpose string, now time.Time) error`、`OpenAssessment(changeID, category string, now time.Time) (string, error)`、`SubmitConclusion(assessmentID string, approved bool, validUntil, now time.Time) error`、`ReleaseCategory(changeID, category string, now time.Time) error`、`CategorySnapshot(activityID, category string) (CategoryState, error)`、`MarkAssessmentExpired(assessmentID string, now time.Time) error`、`DeactivateActivity(activityID string) error`、`ChangeStatus(changeID string) (ChangeStatus, error)`、`AssessmentInfo(assessmentID string) (Assessment, error)`、`AssessmentsFor(changeID string) []Assessment`、`ExportLedger() []LedgerEntry`。

行为要求：
1. `RegisterActivity` 为每个数据类别登记基线处理目的，重复活动返回已存在错误，未知类别查询返回活动不存在或类别未知。
2. `SubmitChange` 提交后变更单处于草拟，类别必须属于该活动且不得重复，新目的不能为空，变更编号重复返回已存在错误。
3. `OpenAssessment` 按变更单与类别开启评估，同一变更单同一类别只有一份评估，重复开启返回已有标识；首次评估版本为一。
4. 评估过期后再次开启生成新版本，旧版本结论不得复用；评估状态按进行中、已结论、已过期推进。
5. `SubmitConclusion` 只接受进行中的评估，已结论或已过期返回状态错误；结论记录通过与有效期，有效期不得早于当前时刻。
6. `ReleaseCategory` 只放行已通过且未过期的评估；未结论、未通过、已过期分别返回对应错误，类别维持原处理方式。
7. 放行时把评估标识与版本绑定到类别，类别转入已生效并按新目的处理，同时保留上一已批准目的作为回退基线。
8. 未通过或未放行的类别保持原处理方式，不得按新目的处理；部分类别放行时变更单处于部分生效并保持开放。
9. 所有类别放行后变更单全部生效；所有类别评估均未通过时变更单标记已驳回。
10. `MarkAssessmentExpired` 只让绑定该评估的类别回退到上一已批准目的，其他类别不受影响，也不删除已有数据。
11. 停用活动后拒绝新变更，已生效类别的状态保留；`ExportLedger` 按登记、提交、开评估、结论、放行、过期的发生顺序导出记录。
12. 同一活动多个变更并行时，同类别评估以已存在的评估为准合并，不重复开评估；类别通过后变更单其余类别被撤销时，已通过类别保持已生效。

类别状态说明：数据类别按待评估、已通过、已生效、已过期推进，变更单按草拟、部分生效、全部生效或已驳回推进；评估按进行中、已结论、已过期推进。类别状态是活动整体状态的唯一来源，活动不得越过类别自行宣布全部生效。

硬约束：每个类别独立绑定评估结论与版本；未通过类别维持原处理方式；评估过期只回退对应类别且不删除数据；同一类别评估唯一，放行与结论版本必须一致；同一变更单的类别放行串行执行，并发开评估只能产生一份。

实现和测试都放在本模块内；`go test ./...` 通过后，附一页类别级放行、版本绑定与过期回退的说明，供审计复核。

## 运行

```bash
go test ./...
```
