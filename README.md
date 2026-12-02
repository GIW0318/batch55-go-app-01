# batch55-go-app-privacy-02 / privacy_field_patch_replay

模块路径：`gsb/batch55-go-app-privacy-02`
包名：`task`
实现文件：`privacy_field_patch_replay.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-privacy-02` 导入实现）

## 题面

<!-- prompt-start -->
客服转来一张更正单：客户只改了手机号，主档已经显示新号码，两个派生副本里一个改了、另一个仍显示旧号，投诉单上追问的却是“副本到底算不算更正完成”。另一张更正单里，客户先改手机号又补改邮箱，系统把两次变更拼成整记录写回，连未声明的地址也被旧值覆盖；另一张单子里，映射升级后旧补丁被重新解释，副本上已正确的字段又跳回旧值。受理台需要的是字段级最小补丁和可解释的重放结果。问题落在模块 gsb/batch55-go-app-privacy-02 的 privacy_field_patch_replay.go，包名 task，类型 PrivacyFieldPatchReplay，负责更正补丁、主档字段版本、派生副本映射重放与字段级缺口。关键方法签名如下：

NewPrivacyFieldPatchReplay(recordID string, fields map[string]string, mappings []FieldMapping) (*PrivacyFieldPatchReplay, error)
AddReplica(replicaID string, mappingVersion int, fields map[string]string) error
SetReplicaMapping(replicaID string, mappingVersion int) error
SubmitCorrection(requestID string, sequence int, changes map[string]string) (CorrectionPatch, error)
ApplyToMaster(patchID string) (MasterView, error)
ApplyToReplicas(patchID string) ([]ReplicaResult, error)
FieldVersion(field string) (int, error)
MasterField(field string) (string, int, error)
ReplicaField(replicaID, field string) (string, error)
Patch(patchID string) (CorrectionPatch, bool)
PatchesFor(requestID string) []CorrectionPatch
Gaps(replicaID string) []FieldGap
UpgradeMapping(version int, fields map[string]string) error
Snapshot() ([]byte, error)
Restore(data []byte) error

需要做到的行为：
1. 建受理台时登记主档字段与映射版本，每个字段初始版本为一；映射版本重复或非递增返回 ErrMappingVersion，未知字段返回 ErrFieldNotFound。
2. 派生副本带自己的映射版本与字段副本，标识重复返回 ErrReplicaExists，映射版本不存在返回 ErrMappingNotFound；副本改动不回写主档。
3. 更正请求只把实际发生变化的字段组成补丁，未变化字段不得进入补丁；全部未变化返回 ErrNoChanges，补丁字段按字段名排序。
4. 补丁在生成时钉住当时的映射版本；幂等键是更正请求与字段集合的组合，同一请求同一字段集合重复提交返回同一补丁，不产生第二个版本。
5. 同一更正请求先后覆盖不同字段时，各字段补丁按提交顺序分配递增序号，后续补丁只能在前序补丁产生的字段版本上应用。
6. 主档应用只推进补丁声明的字段版本，未声明字段保持原值与版本；同一补丁重复应用幂等，不重复推进版本。
7. 同一字段的补丁按请求序号串行，序号不大于该字段已应用序号的补丁返回 ErrSequenceConflict，字段版本保持单调递增。
8. 副本重放取副本映射版本与补丁钉住版本中较小的一版；映射缺该字段时该字段保持原值并登记字段级映射缺口，副本其余字段照常更新。
9. 单字段缺口不阻断副本其余字段，副本整体仍可查询；同一补丁重复重放不重复登记缺口，也不改写已经应用的值。
10. 映射版本升级只影响其后生成的补丁，已生成补丁仍按钉住版本重放；副本升级映射后，尚未应用的旧补丁也不按新映射重新解释。
11. 字段级缺口补齐后，历史补丁不追溯补应用；只有补齐之后新生成的补丁才按新映射写入该字段，旧缺口记录保留。
12. 补丁依次进入主档已应用、副本已应用或缺口，不可修改只能追加；导出与恢复保留主档字段版本、补丁、副本与缺口，损坏载荷返回 ErrBadSnapshot。

硬约束：补丁只含实际变更字段；幂等键为更正请求与字段集合的组合；同一字段按请求序号串行且版本单调递增；派生副本按钉住的映射版本重放，缺字段保持原值并登记缺口；映射升级不追溯旧补丁；主档应用与副本重放在同一临界区推进，导出看不到半份补丁。

请交付 privacy_field_patch_replay.go 的实现、最小补丁样例、主档字段版本对照、两个副本的重放结果与缺口清单，以及一次恢复后的字段版本回查。
<!-- prompt-end -->

## 运行方式

```bash
cd batch55-go-app-privacy-02
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。
