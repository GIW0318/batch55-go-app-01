# batch55-go-app-support-07 / support_qa_sample

模块路径：`gsb/batch55-go-app-support-07`
包名：`task`
实现文件：`support_qa_sample.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-support-07` 导入实现）

## 题面

客服中心的质检周报上，同一个工单在两张抽检清单里各出现一次，两位质检各交了一版分数；坐席申诉后，原始评分被直接改成新分，旧分在系统里再也查不到。复核还发现，抽检只按队列拉名单，坐席和时间段的配额形同虚设，抽中的工单也没有冻结内容，评分提交后正文又被编辑改过一次。值班同学把抽检、评分与申诉三份清单叠在一起，发现三处各用一套记录，谁也对不上谁。问题落在模块 gsb/batch55-go-app-support-07 的 support_qa_sample.go，包名 task，类型 SupportQaSample。关键方法签名如下：

NewSupportQaSample() *SupportQaSample
Plan(cycleID string, quotas []StratumQuota, totalLimit int) error
AdjustRatio(cycleID string, totalLimit int) (int, error)
Sample(cycleID string, ticket Ticket) (string, error)
FreezeSnapshot(sampleID string, snap QaSnapshot) error
Score(sampleID, scorer string, points int, reason string, at time.Time) (QaScoreVersion, error)
Versions(sampleID string) []QaScoreVersion
Appeal(sampleID, submittedBy string, at time.Time) (string, error)
Review(appealID, reviewer string, upheld bool, points int, reason string, at time.Time) (QaScoreVersion, error)
Result(sampleID string) (string, error)
Snapshot(sampleID string) (QaSnapshot, error)
CycleSamples(cycleID string) []string

需要修好的行为：
1. 质检周期按坐席、队列与时间段登记分层配额和总样本上限，同一周期重复登记返回错误；配额按三列组合登记，任一列为空都视为未登记；抽中后样本进入已抽取状态。
2. 同一工单在同一周期只能抽中一次，再次抽取返回拒绝；换到下一周期则允许重新抽取，样本标识必须重新生成，不得复用上一周期的编号。
3. 总样本数或分层配额用尽时拒绝抽取，已抽样本和顺序保持不变，不占用未登记的坐席队列组合；额度用尽时本周期关闭，工单顺延到下一周期再抽，不得在本周期重复占号。
4. 样本必须冻结工单快照后才能评分，未冻结返回错误；冻结只能做一次，后到的内容不得覆盖首次快照；快照包含工单正文摘要、坐席、队列与重开标记，评分只读取冻结内容。
5. 分数只接受零到一百分，超出范围拒绝且不产生版本；评分人不能为空。
6. 每次评分提交追加一个不可变版本，版本号从一递增；再次评分追加新版本，旧版本的分值、评分人与理由原样保留。
7. 只有已评分的样本可以申诉；每个样本只能申诉一次，重复申诉返回拒绝，申诉记录停在待复核。
8. 复核人不得是原始评分人，命中返回拒绝且申诉保持待复核；复核只由一人完成，不做多人投票或门槛裁决。
9. 复核维持原判时样本转为已维持，不新增评分版本；复核改判时追加新版本，样本转为已改判，原版本仍可查询。
10. 抽检比例动态调整时，按新的总量重算各分层配额，已抽样本不回溯，未用完的配额按新比例分配。
11. 工单重开后仍归入首次抽中的周期与原样本，快照保留重开标记，不因重开重新抽检或重置评分。
12. 同一工单的并发抽取只能成功一次，其余请求拿到重复抽取结果，不能出现两份样本或两条评分链。

硬性约束：抽样计数、工单周期占用和样本状态必须原子更新，并发下不能重复占号；分数版本只追加不覆盖，冻结后的快照不得被后续评分或复核改写；每周期总量与每样本一次申诉都是硬上限。交付时给出实现与三份自查记录：同工单同周期、评分版本链、申诉复核人名单。

## 运行方式

```bash
go test ./...
```
