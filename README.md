# batch55-go-app-procure-06

模块路径 `gsb/batch55-go-app-procure-06`，包名 `task`，核心文件 `procure_contract_version_chain.go`，类型 `ProcureContractVersionChain`。

## 题面

法务把两份合同摊开对照：价格和账期两处被圈出，其余几十条没有标记；采购经办却在未标记的账期上顺手改了数值，新版本生效日又和旧合同重叠了半个月。上一轮续约还留下两份同时开放的草稿，签到第六次时系统照样生成新版本，旧版本的条款也被就地改写。问题落在模块 gsb/batch55-go-app-procure-06 的 procure_contract_version_chain.go，包名 task，类型 ProcureContractVersionChain，负责采购合同版本链、续约派生与条款差异锁定。关键方法签名保持如下：

NewProcureContractVersionChain() *ProcureContractVersionChain
RegisterContract(contractID string, clauses map[string]string, effectiveFrom, effectiveTo string) (int, error)
CreateRenewalDraft(contractID string) (*RenewalDraft, error)
SetDraftClause(draftID, clauseNumber, value string) error
RecordClauseDiff(draftID, clauseNumber, newValue string) error
DeleteClause(draftID, clauseNumber string) error
ValidateDraft(draftID string) error
SetDraftTerm(draftID, from, to string) error
SignRenewal(draftID string) (int, error)
AbandonDraft(draftID string) error
VersionChain(contractID string) ([]ContractVersion, error)
Clauses(contractID string, version int) (map[string]string, error)
CurrentVersion(contractID string) (int, error)
RenewalCount(contractID string) int
Draft(draftID string) (*RenewalDraft, error)
ExportSnapshot() ([]byte, error)
RestoreSnapshot(data []byte) error

需要修好的行为：
1. 登记合同校验合同号、条款与生效区间，空白返回 ErrInvalidArgument，日期格式错误或起始晚于终止返回 ErrInvalidArgument，重复登记返回 ErrContractExists；首版为当前版本，条款保持登记值。
2. 创建续约草稿只从当前版本派生，合同不存在返回 ErrContractNotFound；已有开放草稿返回 ErrOpenDraftExists；续约次数达到五次的合同返回 ErrRenewalLimit；草稿完整继承当前版本条款。
3. 草稿默认生效起点为当前版本终止日的次日，终点按原合同时长顺延，首尾相接，既不重叠也不留空档。
4. 直接改写草稿条款只允许开放草稿，条款号不存在返回 ErrClauseNotFound；改写本身不登记差异，签署前的校验必须发现这种未列改动并返回 ErrDiffNotDeclared。
5. 登记条款差异必须引用存在的条款号，记录条款号、旧值与新值，同一条款重复登记以最后一次为准；差异清单按条款号升序输出。
6. 删除条款必须在差异清单中显式登记为删除，未登记的缺失一律视为非法改动；继承判定只认差异清单，不按条款文本相似度猜测。
7. 签署前全量校验草稿条款与派生结果：未列差异、差异值与草稿值不一致、已登记删除却仍保留条款，都返回 ErrDiffNotDeclared。
8. 签署要求草稿生效起点等于当前版本终止日的次日，重叠或断档返回 ErrEffectiveMismatch；签署成功后生成新版本号，旧版本转为只读并被标记为已被续约替代。
9. 同一草稿重复签署返回同一版本号，不新增版本；已废弃草稿签署返回 ErrStateConflict。
10. 废弃草稿只作用于开放草稿，废弃后释放开放草稿名额，可以重新创建续约草稿。
11. 旧版本已经过期后才补签续约时，新版本的生效起点仍按旧版本终止日的次日计算，不按补签当天顺延，差异清单和旧版本条款都不变。
12. 快照保存版本链、每版条款、差异清单、草稿状态与当前指针；恢复后当前版本、条款和续约次数一致，载荷损坏返回 ErrBadSnapshot，恢复要么全成要么全不成。

硬性约束：差异必须逐条列出条款号与新旧值，未列条款按原值继承且不得改变；新版本生效起点为旧版本终止日的次日，不得重叠或断档；续约次数上限为五，同一合同同时只有一个开放草稿；签署幂等，重复签署返回同一版本号。交付时请把版本链、每版生效区间与差异清单并排展开，说明未列条款为什么逐条继承。

## 运行

```bash
go test ./... -count=1
```
