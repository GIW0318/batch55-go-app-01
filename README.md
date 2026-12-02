# batch55-go-app-project-03 / project_template_instantiator

模块路径：`gsb/batch55-go-app-project-03`
包名：`task`
实现文件：`project_template_instantiator.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-project-03` 导入实现）

## 题面

项目启动会上，交付经理把一张实例化失败的回执单摊在桌面：模板版本一栏写着 3，参数清单只勾了两项，已生成节点一栏是空的，可项目列表里已经能看到这个项目。开发同学解释，任务是边算边写进去的，第三条参数校验失败时前面两条已经落库。问题落在模块 `gsb/batch55-go-app-project-03` 的 `project_template_instantiator.go`，包名 `task`，类型 `ProjectTemplateInstantiator`，负责模板版本、参数绑定、整单展开与回滚。关键方法签名保持如下：

NewProjectTemplateInstantiator() *ProjectTemplateInstantiator
SetNow(now time.Time)
RegisterTemplate(templateID string, parameters []TemplateParameter, tasks []TemplateTask) (TemplateVersion, error)
PublishTemplate(templateID string, version int) (TemplateVersion, error)
RetireTemplate(templateID string, version int) error
SubmitOrder(orderKey, templateID string, parameters map[string]string) (InstantiationOrder, error)
ValidateOrder(orderKey string) (InstantiationOrder, error)
ExpandOrder(orderKey string, store ProjectStore) (InstantiationResult, error)
RollbackOrder(orderKey string) (InstantiationOrder, error)
OrderState(orderKey string) (InstantiationOrder, bool)
ProjectNodes(projectID string) ([]ProjectNode, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要修好的行为：
1. 注册模板要求模板标识非空、参数名唯一、任务键唯一、每个依赖都指向本模板内的任务，且至少有一个任务；版本号从 1 递增，新版本停在草稿态，非法内容返回 ErrInvalidTemplate。
2. 发布只作用于草稿版本，发布后不可再次发布，重复发布返回 ErrTemplateState；模板或版本不存在返回 ErrTemplateNotFound。
3. 退役只作用于已发布版本，退役后不能再被新实例化单钉住；已经提交的单仍按自己钉住的版本展开，模板在展开过程中退役也不改变本次展开结果。
4. 提交实例化单时钉住当时最新的已发布版本号并复制参数快照，可选参数用默认值补齐；没有已发布版本返回 ErrTemplateNoPublish；参数绑定指向已归档成员时按未绑定处理。
5. 校验阶段要求全部必填参数已绑定且非空，缺一项返回 ErrMissingParam；依赖成环返回 ErrDependencyCycle；任务数超过 200 返回 ErrTaskLimit；任一失败都让单子停在草稿且不生成节点。
6. 展开只接受已校验的单，先生成完整节点清单与依赖清单：每个任务一个节点，每个不同里程碑一个节点，每条依赖一条边，再通过 ProjectStore 一次提交。
7. 落库提交失败时整单回滚：调用存储删除本次项目，实例化单转为已回滚，项目标识为空，节点与边数量归零。
8. 提交前可以回滚，回滚后单子只读；已提交的单再回滚返回 ErrOrderCommitted；不存在的单返回 ErrOrderNotFound；回滚后同一实例键可以重新提交，返回一张新的草稿单。
9. 同一实例键在首次成功前复用但模板或参数不同，返回 ErrOrderConflict；已经提交后重复提交返回首次项目标识与已提交状态，节点数不变。
10. 项目节点查询返回独立副本，项目不存在返回 ErrProjectNotFound；节点与依赖的顺序按模板登记顺序稳定，不随重复查询变化。
11. 快照保存模板全部版本、实例化单、钉住参数、项目节点与依赖；恢复后版本状态、单子状态、项目标识与节点数一致；载荷损坏返回 ErrBadSnapshot 且不覆盖现有内容。
12. 同一实例键的提交、校验与展开在同一临界区完成，两个并发展开只能有一个提交成功，另一个返回 ErrOrderState。硬性约束：单模板展开不超过 200 个任务，依赖成环必须在展开前拒绝；落库与回滚要么全成要么全不成；同一实例键首次成功后重复提交必须返回首次结果。另外留一页实例化回执，按模板版本、参数清单、节点与依赖三栏对齐，回滚时附上清理结果。

## 运行方式

```bash
go test ./...
```
