# batch55-go-app-crm-08

## 题面

客服工单里连续出现同一种投诉：客户上周刚做完高级实名，今天去办大额业务却提示材料过期；更离谱的是，另一位客户把身份证照片重复上传了三次，档案等级反而一路升到最高。问题落在模块 `gsb/batch55-go-app-crm-08` 的 `crm_identity_profile.go`，类型是 `CrmIdentityProfile`。它要管材料提交、审核、有效期、按业务线定级和操作准入，入口保持下列签名：
`NewCrmIdentityProfile() *CrmIdentityProfile`
`RegisterBusinessLine(line string, requiredDocTypes []string, minLevel IdentityLevel) error`
`SubmitDocument(profileID, docType, fingerprint string, allowedLevel IdentityLevel, issuedAt, expiresAt time.Time) (DocumentVersion, error)`
`Review(profileID, fingerprint string, approved bool, at time.Time) (DocumentVersion, error)`
`RecalculateLevel(profileID string, at time.Time) (LevelChange, error)`
`ExpireDue(at time.Time) ([]LevelChange, error)`
`RevokeDocument(profileID, fingerprint string, at time.Time) error`
`CheckAccess(profileID, businessLine string, at time.Time) (AccessDecision, error)`
`Profile(profileID string) (ProfileSnapshot, bool)`

档案等级不是材料数量的加法，客户多传一张低等级材料不会加分；每份材料只声明自己最多支撑到哪一档，档案和业务线都按最低的那条线收敛。整套服务要回答三个问题：这份材料现在是否有效、它支撑哪些业务线、撤销或到期后哪些操作要立刻停。业务线登记的是材料集合，不是一句口头要求，缺哪一份必须能说清。

具体行为：
1. 同一档案内材料版本全局递增：首份提交生成版本一并建立档案，之后每份新指纹材料依次加一；同一指纹重复提交直接返回原版本和原审核结论，不新增版本。
2. 审核通过后材料状态为已通过，档案至少为已认证；等级取所有已通过材料允许等级的下限，不按材料数量累加。
3. 业务线登记所需材料类型和最低等级；缺任何一份材料，准入结论为需补充，不是允许。
4. 材料到期按绝对时刻判定，到点即过期；ExpireDue 返回每个档案一次等级变化，重复调用不再重复报变更。
5. 材料到期只重算依赖它的业务线，不依赖该材料的业务线继续允许。
6. 撤销已通过材料立即重算，依赖它的高等级操作马上拒绝，不能等下一次批量复核。
7. 等级变化绑定当时材料证据版本，证据版本取本次定级所依据的最新已通过材料版本，等级未变化时同样返回该版本；档案快照按材料版本升序列出材料，快照和准入结论都要带证据版本号。
8. 降级后恢复必须提交新的材料指纹并重新审核，旧指纹重放不能恢复等级。
9. 同一人不同证件类型都通过时，等级按最低允许等级收敛；不同业务线各自看自己的材料集合。
10. 无到期日的长期证件参与定级，复核触发口径按业务线配置的周期处理，不因缺到期日跳过。
11. 未登记业务线查询返回 `ErrBusinessLineUnknown`；档案不存在返回 `ErrProfileNotFound`；材料不存在返回 `ErrDocumentNotFound`；非法状态流转返回 `ErrInvalidTransition`。

硬约束：同一档案的材料提交、审核、撤销、到期处理按档案串行，定级读取已通过材料快照，重算过程中不能读到半份材料集合，也不能在审核落一半时对外给出等级；等级判定只能绑定材料证据版本，不能先改等级再补版本；单档案材料数与复核历史有上限，超出归档，到期扫描重复执行不得重复产生等级变化，批量扫描与单档案提交同时发生时以先提交的证据版本为准。

交付时把 `go test ./...` 跑到全部通过，并说明同一档案并发提交与到期扫描重复执行时的串行口径；实现只留在这个模块里，不接外部存储。

## 运行方式

模块路径：`gsb/batch55-go-app-crm-08`

包名：`task`

实现文件：`crm_identity_profile.go`

用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-crm-08` 导入实现）

在题包根目录执行：

```bash
go test ./...
```

也可以先执行 `go build ./...` 与 `go vet ./...`。
