# batch55-go-app-content-02

## 题面

发布评审会上，编辑把一张勾选清单和依赖箭头画在同一张纸上：只勾了子块，父块却在箭头另一端；旁边还写着两种提交方式，一种说系统自动补齐，另一种说必须补交完整集合，谁也没讲清校验该返回什么、补齐由谁拍板、应用后草稿里还剩什么。上次发布就因为两种方式同时提交，校验清单和实际应用的口径对不上。请在模块 `gsb/batch55-go-app-content-02` 的 `content_change_unit_closure.go` 中补齐包 `task` 里的 `ContentChangeUnitClosure`，对外签名保持：`NewContentChangeUnitClosure(int) *ContentChangeUnitClosure`、`CreateUnit(string) error`、`DeclareDependency(string,string) error`、`SelectUnits(string,[]string) (PublishBatch,error)`、`Validate(string) (ValidationResult,error)`、`Confirm(string,string) (ConfirmResult,error)`、`Apply(string) (ApplyResult,error)`。

需要修好的行为：
1. 建单元为草稿，标识不能为空；声明依赖要求两端都存在，自依赖或成环返回 ErrDependencyCycle，依赖指向已丢弃单元时该单元不可选，不能先选后补。
2. 发布批次由 SelectUnits 建立，单批单元数超过上限返回 ErrBatchUnitLimit，同一单元在一批中只出现一次；已发布单元不能再次入选，返回 ErrUnitPublished。
3. Validate 只计算缺口，不替调用方拒绝；结果同时给出直接缺失与传递缺失，直接与间接上游都要列出，已勾选单元本身不重复出现在缺口里，同一批次的缺口结果按单元标识稳定排序。
4. 新草稿依赖已发布上游时，校验结果要能说明该上游是已满足还是仍计入缺口，供调用方决定是否补交；这个口径在同一个批次内必须稳定。
5. 确认时必须显式声明自动补齐或提交完整集合，缺模式返回 ErrModeRequired，同一批次换一种模式重提返回 ErrModeConflict，两种模式不得在同一次提交里混用。
6. 显式集合缺依赖即返回 ErrMissingDependencies，不写入确认状态；自动补齐由系统补全，并在应用前回传最终集合供核对，回传后集合不得再被隐式扩大。
7. 自动补齐后最终集合大于调用方预期时，确认边界以回传的最终集合为准，调用方复核后才能继续应用；未复核的批次保持已确认但不应用。
8. 应用成功后线上版本恰好前进一次，已发布单元转只读并从草稿摘除；重复应用同一批次返回首次结果，版本号不再增加。
9. 未选中的单元与其依赖边原样保留，新建批次仍能看到原来的依赖关系，依赖边不允许因应用而丢失；已丢弃单元不可再被选中，已发布单元再选返回 ErrUnitPublished。
10. 快照覆盖单元状态、依赖边与线上版本；恢复后已应用批次、只读单元与未选草稿都回到快照时刻，恢复后可继续发布，未完成的确认不得留下半个版本。
11. 取消未应用批次把批次转为已取消，单元回到草稿并保留依赖边；已应用批次不能取消，取消后的批次不能再次确认或应用。

硬性约束：缺口清单必须包含直接与间接缺失依赖，已发布的上游是否计入缺口按第 4 条口径统一；显式集合缺依赖即拒绝，自动补齐的最终集合在应用前回传；两种补齐模式一次提交只能选一种。单批不超过构造时的单元上限，同一单元在一批中只出现一次，应用成功后线上版本只增一次；确认、应用与快照恢复在同一临界区完成，重复应用与并发应用都不得让版本跳两格。

交付源码、最终集合回传样例与一次快照恢复记录。

## 运行方式

```bash
cd batch55-go-app-content-02
go test ./...
```

模块路径为 `gsb/batch55-go-app-content-02`，包名为 `task`，实现文件为 `content_change_unit_closure.go`。
