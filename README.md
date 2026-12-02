# 已发布内容勘误案

## 题面

一封读者来信指出，三天前上线的《季度采购指引》里把预算上限写成了八百万元，实际应为六百万元。编辑在后台改完正文点发布，勘误页却把修正挂到了上一版修订上；同一天，运营把这篇文章临时撤下，已经进入待确认的勘误案又被点了一次确认；更早的一条同类错误，两位编辑各开了一个案，各自发布了一次修正。复核会上，大家要求把勘误案、原文片段与修订链三者绑死。

请在模块 `gsb/batch55-go-app-content-04` 的 `content_errata_case.go` 中实现 `ContentErrataCase`，包名 task。需要以下入口：

PublishArticle(articleID, body string) (Revision, error)
Report(articleID string, revision int, excerpt, clientRef string) (ErrataCase, error)
Verify(caseID string) (ErrataCase, error)
SubmitCorrection(caseID, body string) (Revision, error)
RejectCorrection(caseID string) (ErrataCase, error)
PublishCorrection(caseID string) (ErrataCase, error)
Confirm(caseID string) (ErrataCase, error)
Void(caseID string) (ErrataCase, error)
WithdrawArticle(articleID string) error
Case(caseID string) (ErrataCase, bool)
Cases(articleID string) []ErrataCase
RevisionChain(articleID string) []Revision
Snapshot() ([]byte, error)
Restore(data []byte) error

勘误案状态为已报告、已核实、修正中、已发布、已确认、已失效；文章修订为草稿、已发布、被替代、已撤下。

行为要求：
1. PublishArticle 为同一文章递增修订号，新修订发布时上一版转为被替代；文章标识为空或正文全为空白时返回 ErrInvalidInput。
2. Report 只能指向已发布修订，否则返回 ErrRevisionNotPublished；片段为空返回 ErrInvalidExcerpt。
3. 同一文章同一片段只允许一个开放勘误案；重复报告返回已有案且不报错，案件数不增加。
4. 新案进入已报告，记录文章、原修订号、片段与来源单号；Verify 只允许已报告转已核实，重复核实返回 ErrWrongCaseState。
5. SubmitCorrection 只允许已核实案件调用；生成一条新修订，绑定原修订号、片段与案号，案件进入修正中并把该修订号记到案件上，重复提交返回 ErrCorrectionPending。
6. 修正修订在发布前保持草稿状态，不得替代原文；PublishCorrection 把它转为已发布，同时原修订转为被替代，案件进入已发布。RejectCorrection 删除草稿并把案件退回已核实，不留下已发布修订。
7. 确认只能发生在修正发布之后；Confirm 把案件置为已确认并保留修订链；重复 Confirm 返回同一案件且不报错。
8. 已报告、已核实、修正中或已发布的案件可以作废；已确认案件不允许作废，返回 ErrWrongCaseState；作废后不可复活。
9. WithdrawArticle 把该文章所有已发布修订转为已撤下，并把所有开放勘误案转为已失效，记录全部保留；之后重新发布同一文章，已失效案件也不得复活。
10. 已失效案件不可再核实、提交修正或确认，统一返回 ErrCaseVoided。
11. Snapshot 输出完整案件与修订链，Restore 在另一实例恢复后案件状态、修订号与片段必须一致；快照无法解析时返回 ErrSnapshotCorrupt。
12. Case 与 Cases 只读；未知案号返回 false，未知文章返回空链，RevisionChain 按修订号升序返回，不得因为查询改变状态。

硬约束：同一文章同一片段的登记必须幂等，重复报告与重复确认都只能留下一条记录；修正发布必须先写新修订再改旧修订与案件状态，任何一步失败时不得出现修正已发布但案件仍停在修正中的半态。快照恢复后的案件与修订链必须与导出时逐项一致。

状态流转以文字定稿：实现只放在本包，快照使用标准库编码；重复报告必须返回已有案且不新增记录，原文撤下后所有开放案转失效，修正发布前案件不得越过核实。请附一页流转说明，按已报告、已核实、修正中、已发布、已确认、已失效六个状态写清允许的操作，并注明重复报告返回已有案时可见的字段。

## 运行方式

```bash
cd batch55-go-app-content-04
go test ./... -count=1
```

模块路径：`gsb/batch55-go-app-content-04`
包名：`task`
