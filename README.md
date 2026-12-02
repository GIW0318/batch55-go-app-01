# batch55-go-app-privacy-03 / privacy_backup_suppression

- 模块路径：`gsb/batch55-go-app-privacy-03`
- 包名：`task`
- 源文件：`privacy_backup_suppression.go`
- 测试文件：`tests/test_privacy_backup_suppression_test.go`
- 类型名：`PrivacyBackupSuppression`

## 题面

审计在季度抽查时发现一件难堪的事：一位已经注销的客户，在恢复演练环境里又能被查到，删除请求明明早就处理过。顺着时间线查下去，备份代际封存后仍被补写过，删除条目挂到了错误的代际；恢复作业没重放删除清单就把恢复集挂给业务查询；还有一张表重放失败，整个恢复集却照样上线。审计把备份代际清单、删除条目流水和恢复作业记录并排贴在墙上，要求先证明“备份里的已删除主体在恢复后不会复活”，再谈恢复效率。请在模块 `gsb/batch55-go-app-privacy-03` 的 `privacy_backup_suppression.go` 中实现 `PrivacyBackupSuppression`，只负责备份代际封存、删除清单追加、恢复申请、清单重放与挂载校验；按域擦除与删除请求受理由相邻流程负责，本模块只处理备份代际与删除清单。对外入口：`NewPrivacyBackupSuppression() *PrivacyBackupSuppression`；`RegisterGeneration(genID, parentID string, subjects []string, createdAt int64) (*BackupGeneration, error)`；`SealGeneration(genID string, sealedAt int64) (*BackupGeneration, error)`；`AppendSuppression(genID, entryID, subjectID string, at int64) (*SuppressionEntry, error)`；`ApplyRestore(jobID, genID string) (*RestoreJob, error)`；`ExecuteReplay(jobID string) (*RestoreJob, error)`；`SubmitVerification(jobID string, tablesOK bool) (*RestoreJob, error)`；`ApproveMount(jobID string) (*RestoreJob, error)`；`DestroyGeneration(genID string) (*BackupGeneration, error)`。

需要做到：
1. 登记备份代际时记录代际号、父代际、主体清单与构建时刻，状态为构建中；代际号全局唯一，父代际只用于追溯，不改变本代际的主体清单。
2. 封存把代际从构建中推进到已封存并记录封存时刻；已封存代际不可再次封存，代际号、父代际、主体清单与构建时刻均不可改写。
3. 删除条目只能追加到已封存代际，条目号全局唯一；封存前或已销毁代际拒绝追加，条目主体必须在代际主体清单内；增量代际的删除清单沿父代际链合并后生效。
4. 删除条目只追加不改写，已有条目的主体、登记时刻与状态不能被后续追加覆盖；同一主体允许补录多条，但每条都要独立留痕。
5. 恢复申请只能针对已封存或已恢复过的代际；构建中的代际拒绝恢复，已销毁代际也拒绝恢复。
6. 同一备份代际同时只允许一个活跃恢复作业，已申请、重放中、校验中都算活跃；上一个作业挂载或中止后才允许新申请。
7. 恢复作业先重放该代际匹配的删除清单，重放幂等，重复执行不得把条目计数翻倍。
8. 重放完成后进入校验；校验通过才可挂载，重放或校验未完成时挂载请求一律拒绝，且恢复集对业务不可见；部分表重放失败时整单中止，不得部分挂载。
9. 挂载后对外可见的主体清单必须排除该代际已重放的删除主体；未挂载的作业查询可见主体直接拒绝，已销毁代际的旧作业也不得再挂载。
10. 挂载之后再补录同一代际的删除条目，已挂载视图保持不变，必须新开恢复作业并重新重放才生效；旧作业的可见清单要保留挂载时刻的快照。
11. 销毁只允许针对无活跃恢复作业的代际；销毁后代际状态为已销毁，任何恢复申请都被拒绝，但代际与删除条目记录仍可查询；销毁与恢复申请并发时以先落定的代际状态为准，活跃恢复期间销毁请求失败。
12. 抑制状态查询要分别给出已登记、已重放、已失效的条目数，数字必须与条目明细一致。

代际、删除清单与恢复作业三本账必须能互相对上；封存后代际不可变，删除清单只增不改，挂载前必须完成重放与校验。

## 运行

```bash
go test ./...
```

仅使用 Go 标准库。
