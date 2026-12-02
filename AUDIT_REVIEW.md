# `PrivacyAssessmentGate` 审计复核说明

模块 `gsb/batch55-go-app-privacy-04`（包 `task`），实现见 `privacy_assessment_gate.go`，验收测试见 `tests/test_privacy_assessment_gate_test.go`，补充测试见 `privacy_assessment_gate_audit_test.go`。运行 `go test ./...` 即可复核。

## 四本账与状态机

- **活动账**：`RegisterActivity` 把每个数据类别的基线处理目的登记到 `activities[activityID][category]`，并播种 `CategoryState`（`pending_assessment`，`Purpose`=基线目的）；重复登记返回 `ErrActivityExists`。
- **变更单账**：`SubmitChange` 校验编号唯一、活动存在且未停用、类别全部属于该活动且不重复、新目的非空；通过后变更单为 `draft`，失败不落账。停用活动后新变更返回 `ErrActivityInactive`，已有类别状态保留。
- **类别账**：`categories[activityID][category]` 是类别处理方式的唯一事实来源，状态沿 `pending_assessment → approved → effective → expired` 推进；`Purpose` 是当前实际处理目的，`PreviousPurpose` 是回退基线，`AssessmentID/AssessmentVersion` 是当前绑定的结论。
- **评估账**：评估按 `in_progress → concluded → expired` 推进，每个 `(变更单, 类别)` 的版本槽位与活动级类别版本链分开维护；结论独立记录 `Approved` 与 `ValidUntil`（不得早于结论时刻，否则 `ErrInvalidArgument`）。
- **台账**：`ExportLedger` 只追加成功的状态变更，严格按 `register_activity → submit_change → open_assessment → conclude_assessment → release_category → expire_assessment` 的发生顺序导出，并返回切片副本。

## 类别级放行（对应“客服换外部呼叫中心、两类一并切换”）

`ReleaseCategory(changeID, category, now)` 只读取该变更该类别槽位的最新评估，逐类别独立裁决：

- 无评估或仍 `in_progress` → `ErrAssessmentPending`，类别维持原目的；
- 已结论但 `Approved=false` → `ErrAssessmentNotApproved`，类别维持原目的；
- 评估 `expired`，或 `now` 已晚于 `ValidUntil` → `ErrAssessmentExpired`，按过期收口；
- 仅“已通过且未过期”放行：把评估标识与版本写入类别绑定，`PreviousPurpose` 保留放行前的当前目的（首次放行即登记基线），`Purpose` 切换为变更单新目的，类别转 `effective` 并记录 `EffectiveAt`。

未通过或未放行的类别永远不按新目的处理；不存在覆盖全单的“总评估结论”。变更单状态由各类别放行事实收口：全部类别放行 → `fully_effective`；部分放行 → `partially_effective` 且保持开放；所有类别最新评估均未通过 → `rejected`。

## 版本绑定与合并

- 同一 `(变更单, 类别)` 首次开评估版本为 `1`；重复开启返回同一标识，不新增评估。
- 评估过期后再次开启生成新标识、版本号 `+1`；旧版本结论保留在历史链中但不得复用——新版本未结论时放行仍返回 `ErrAssessmentPending`。
- 放行绑定的 `AssessmentVersion` 与所放行评估的 `Version` 严格一致，结论与放行指向同一 `AssessmentID`（放行只认槽位最新且已结论的评估）。
- 同一活动多个变更并行触及同一类别时，若该类别存在未过期评估，`OpenAssessment` 以已存在评估为准合并并挂到新变更槽位，不重复开评估；跨变更链式放行时 `PreviousPurpose` 保存上一已批准目的，形成可逐级回退的基线链。
- 全部门槛操作在同一把 `sync.Mutex` 内完成：并发开评估的 check-then-create 原子化（16 goroutine 仅产生一份评估），同一变更单的类别放行串行执行；所有快照/信息/台账接口返回值或切片副本，`go test -race` 无竞争。

## 过期回退（对应“一张单里一类仍按新目的、另一类回到旧方式”）

`MarkAssessmentExpired(assessmentID, now)` 把评估置为 `expired` 并追加 `expire_assessment` 台账：

- 仅当 `CategoryState.AssessmentID == 该评估ID`（该评估确实绑定了某个类别）时，把该类别 `Purpose` 回退到 `PreviousPurpose`（为空则取登记基线），状态置 `expired`；绑定标识、版本、评估历史与台账数据全部保留，不删除任何数据。
- 评估从未放行（候选结论失效）时，类别回到 `pending_assessment` 与基线目的。
- 其他类别（含同单其他数据类别、其他变更）不受影响：已生效类别继续按各自新目的处理。过期只回退“绑定该评估的那一个类别”，不产生连带切换。

## 复核结论

题面两类审计异常在本实现中均不可能复现：变更单上的两个数据类别拥有各自独立的评估、结论、版本与放行闸门；任一评估过期只回退其绑定类别，其余类别状态不变。验证：`go test -count=1 ./...` 全部通过（验收 15 项 + 补充 11 项，共 26 项），`go test -race ./...` 通过，`go vet ./...` 与 `gofmt -l` 无告警。
