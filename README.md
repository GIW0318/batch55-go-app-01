# batch55-go-app-project-08

## 题面

项目收尾会的白板上贴着三张未完成任务卡：一张写完成，一张写取消，一张写迁往承接项目；会议结束时有人先把项目标成关闭，第二天仓库发现迁移过去的任务依赖全丢了。问题落在模块 `gsb/batch55-go-app-project-08` 的 `project_closure_disposition.go`，类型是 `ProjectClosureDisposition`。它负责关闭单、任务处置、迁移承接与封存快照，入口保持下列签名：
`NewProjectClosureDisposition() *ProjectClosureDisposition`
`AddProject(projectID string) error`
`AddTask(projectID, taskID, title string, dependencies []string) error`
`CreateClosure(projectID string) (Closure, error)`
`DisposeTask(closureID, taskID string, kind DispositionKind) error`
`MigrateTask(closureID, taskID, targetProjectID string) (MigratedTask, error)`
`Validate(closureID string) (ValidationReport, error)`
`Seal(closureID string, at time.Time) (ClosureSnapshot, error)`
`Cancel(closureID string) error`
`Snapshot(projectID string) (ClosureSnapshot, bool)`

关闭单不是把项目状态一改了之，它是一张处置台账：每条未完成任务都要留下结论，迁移还要回答新任务落在哪个项目、依赖指向谁、原项目里留下什么。项目一旦进入关闭中，任何新增任务都不能绕过台账混进来；封存后再改台账，等于把已经对外承诺的收尾结果作废。

具体行为：
1. 创建关闭单后项目从活跃转关闭中，不再接受新任务；关闭单状态为处置中。
2. 每个未完成任务必须选择完成、取消或迁移；缺一条校验不通过，报告列出缺失任务标识。
3. 全部处置后校验通过，关闭单进入待封存；只有这个状态才能封存。
4. 封存写入不可变快照，覆盖任务清单、处置结论、迁移映射与封存版本，项目转已关闭。
5. 迁移目标必须是活跃项目，生成新任务标识，复制标题与依赖边，原项目保留只读副本。
6. 迁移保持依赖：依赖任务已迁移时，新任务的依赖指向承接项目里的新标识，不指向原项目旧标识。
7. 已迁移任务不能被二次处置；封存后不能再处置、取消或新增任务。
8. 封存前取消关闭，项目回到活跃，已完成或已取消的处置恢复为待处置；已迁移任务留在承接项目，不迁回。
9. 处置过程中从旧看板补录的任务仍归原项目，不自动进入当前关闭单；未纳入台账的任务不能被当作已处置。
10. 迁移目标拒绝接收时整次迁移回退，原任务保持待处置，不留下半套副本。
11. 部分迁移后取消关闭，只清理原项目中未迁移的处置，已迁移副本和承接项目里的依赖不动。
12. 项目不存在返回 `ErrProjectNotFound`，关闭单不存在返回 `ErrClosureNotFound`，任务不存在返回 `ErrTaskNotFound`，处置不完整返回 `ErrIncompleteDisposition`，已封存返回 `ErrClosureSealed`。

硬约束：关闭单的登记、迁移、校验、封存按关闭单串行，封存快照一次性写入，读方只能看到封存前或封存后的完整清单，不能读到只写了一半的迁移映射；同一任务处置与迁移只能成功一次，重复请求报错且不改状态，迁移映射按源任务标识唯一；单项目任务数与迁移映射条数有上限，超出拒绝并保留原状，不能先拆掉再回滚。处置结论写入后不允许悄悄改口，重复提交同一任务按原结论返回或直接报错。

收尾交付：本地 `go test ./...` 无失败，附一份关闭单从处置到封存的字段说明，说明并发登记处置与封存同时发生时的可见性，以及取消关闭后哪些副本留在承接项目、哪些回到待处置。

## 运行方式

模块路径：`gsb/batch55-go-app-project-08`

包名：`task`

实现文件：`project_closure_disposition.go`

用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-project-08` 导入实现）

在题包根目录执行：

```bash
go test ./...
```

也可以先执行 `go build ./...` 与 `go vet ./...`。
