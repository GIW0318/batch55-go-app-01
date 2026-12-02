# 风险登记的敞口快照与触发转案

## 题面

季度风险评审会上，项目经理把两张敞口截图并排放在桌上：同一笔供应商风险，上周影响档还是 3，这周改成 5 后敞口仍显示 12，等级也没有变；另一边，一个已经触发阻塞案的风险还在被修改概率档，关闭时又拿不出残余风险签收人。问题落在模块 `gsb/batch55-go-app-project-10` 的 `project_risk_register.go`，类型为 `ProjectRiskRegister`，需要把档位、敞口快照、触发转案与关闭签收串成一条不可回退的链。

对外入口保持以下签名：`NewProjectRiskRegister() *ProjectRiskRegister`；`RegisterRisk(RiskRegistration) (RiskRecord, error)`；`Assess(riskID string, probability, impact int) (ExposureSnapshot, error)`；`LinkTask(riskID, taskID string) error`；`AdvanceToMonitoring(riskID string) error`；`Trigger(riskID, eventKey string) (BlockingCase, error)`；`ResolveCase(riskID string) error`；`Close(riskID, signer string) error`；`Accept(riskID, signer string) error`；`Exposure(riskID string) (int, error)`；`Level(riskID string) (string, error)`；`Snapshots(riskID string) ([]ExposureSnapshot, error)`；`BlockingCaseOf(riskID string) (BlockingCase, bool, error)`；`Events(riskID string) ([]RiskEvent, error)`；`Export() ([]byte, error)`；`Restore([]byte) error`。

需要落实的行为与边界：

1. 概率与影响档位只能取 1 到 5 的整数，超出范围时 Assess 返回 `ErrInvalidGrade`，原有档位与快照链保持不变。
2. 敞口为概率档与影响档的乘积；敞口不高于 4 为低，5 到 9 为中，10 到 15 为高，16 及以上为极高；等级只由敞口决定，不接受外部标签覆写。
3. 每次档位变化追加一份敞口快照并重算等级，快照版本从 1 开始递增；一份快照记录概率、影响、敞口、等级与写入时刻，缺一不可；历史快照只读，调用方修改返回的切片不得影响已存快照。
4. 风险按“已识别→已评估→监控中→已触发→已关闭或已接受”推进；未评估不能进入监控，非法推进返回 `ErrRiskState`。
5. Trigger 只允许在监控中调用，命中后生成一个阻塞案并把当前敞口冻结在案上，案状态为 open。
6. 同一风险同一事件键重复上报幂等，返回原阻塞案且不生成第二个；同一风险换事件键再触发返回 `ErrAlreadyTriggered`；事件键已被其他风险占用时返回 `ErrEventKeyConflict`。
7. 触发之后再调用 Assess 一律返回 `ErrRiskFrozen`，敞口、等级与快照链都不得变化；冻结不可逆，即使阻塞案已经解决也不解锁档位。
8. 关闭与接受都必须携带非空白的残余风险签收人，缺失时返回 `ErrResidualSignoffRequired`，风险保持已触发；签收后写入关闭时刻。
9. 已关闭或已接受的风险不可再评估、再触发、再关联任务或重复关闭，统一返回 `ErrRiskClosed`；终态之后的写入尝试只读失败，不留下新的事件记录。
10. 阻塞案解决与关联任务取消是两条旁路：ResolveCase 只把案置为 resolved，风险仍停在已触发；CancelTask 只移除任务关联，不改变风险状态，也不补写快照。
11. 导出与恢复必须覆盖风险状态、档位、快照链、关联任务、阻塞案和按序号排列的事件日志；恢复后事件序号连续递增，触发与关闭的先后关系不变，事件日志把触发记为 triggered、关闭记为 closed。
12. 写入、触发、导出共享同一份状态，导出期间不得读到半更新的记录；阻塞案与风险记录必须同时可见或同时不可见，读取方看到的风险、快照与案要么全旧要么全新。

硬性约束：同一风险最多触发一次，触发后档位与敞口快照冻结；概率、影响与敞口三者必须守恒，任何快照都能独立复算出相同敞口；关闭与接受必须带残余风险签收，签收人只接受去空白后的非空字符串；触发事件按事件键幂等，重复上报不得生成第二个阻塞案；导出快照要与写入串行，恢复后历史顺序完全一致。

完成后交付 `project_risk_register.go` 的完整实现和一次 `go test ./...` 记录，测试文件不得改动或跳过；并发触发与导出恢复请自行补场景，测试结论要能复现。

## 模块与运行方式

- 模块路径：`gsb/batch55-go-app-project-10`
- 包名：`task`
- 实现文件：`project_risk_register.go`
- 测试目录：`tests/`，测试文件 `test_project_risk_register_test.go`

在模块根目录执行：

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```
