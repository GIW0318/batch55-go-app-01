# batch55-go-app-growth-09

## 题面

收尾值班手册翻到上一轮实验的记录：停止入组之后仍有新用户被分进组；同一名用户先被标成回退又被改成迁移，两份配置同时生效；回退用户的客户端一直用旧缓存，迁移用户在两个实验里都被计数。复盘人把三段时间线按分钟摊开，问题不是某一个开关，而是处置、代际与排除三本账没有对齐。问题落在模块 `gsb/batch55-go-app-growth-09` 的文件 `growth_closeout_disposition.go`，包名 `task`，核心类型 `GrowthCloseoutDisposition`。它把实验收尾拆成停止入组、冻结分类、执行处置与收尾只读四段，每名已曝光用户只能有一种处置。关键方法签名：
NewGrowthCloseoutDisposition(experimentID string) *GrowthCloseoutDisposition
StopEnrollment() error
Assign(userID string) (string, error)
ClassifyUser(userID string, kind DispositionKind, targetExperiment string, at time.Time) (UserDisposition, error)
ReclassifyUser(userID string, kind DispositionKind, targetExperiment string, at time.Time) (UserDisposition, error)
ApplyDisposition(userID string) (UserDisposition, error)
CompleteInflight(userID string) error
FinishCloseout(at time.Time) error
ConfigGeneration(userID string) (int, error)
CheckCache(userID string, generation int) error
CrossExperimentExcluded(userID, experimentID string) (bool, error)
SetTargetCapacity(experimentID string, capacity int) error
ExportSnapshot() ([]byte, error)
RestoreSnapshot(data []byte) error

需要修好的行为：
1. 停止入组之前的分配请求返回实验变体并记录为已曝光，分配结果与被记录的用户标识必须对应，分配请求在返回变体时登记为在途、由 CompleteInflight 清除；停止入组之后的新分配一律返回 ErrEnrollmentStopped。
2. 分类只对已曝光用户开放，未曝光或未知用户返回 ErrNotExposed；分类结果为保留、回退、迁移三类之一，其他取值返回 ErrInvalidDisposition。
3. 每名用户只能有一种处置，重复分类返回 ErrAlreadyClassified；迁移必须给出非空的目标实验，目标实验容量不足时转保留、不写排除，且不再允许改类。
4. 每类处置有独立观察窗，从分类时刻起七天；观察窗结束前改类返回 ErrWindowOpen，结束后才允许改一次类并重置观察窗，迁移的窗口从迁移分类时刻重新起算。
5. 回退处置执行时把该用户的配置代际加一，并写缓存失效标记，失效标记在代际推进后立即可查；保留处置维持原变体与代际；迁移处置写入跨实验排除。
6. 迁移用户的旧实验必须被排除、目标实验不得排除，使用户只在目标实验计数；保留与回退用户不写跨实验排除。
7. 执行处置幂等，同一用户重复执行只生效一次，配置代际不会连跳。
8. 在途请求完成只是收尾前置条件：仍有未完成在途请求时结束收尾返回 ErrInflight，完成之后才可结束；在途请求按用户登记，未登记用户视为已完成。
9. 结束收尾要求所有观察窗都已结束；结束后配置只读，分类、改类、执行处置都返回 ErrClosed。
10. 配置代际初始为一；缓存检查只接受当前代际，代际不匹配返回 ErrStaleGeneration，旧代际请求只提示重新拉取，不修改任何处置。
11. 执行与结束收尾在同一临界区完成，同一用户并发执行回退只推进一次代际，查询不得看到半执行状态。
12. 快照保存处置类型、目标实验、配置代际、排除标记与观察窗；恢复后处置与代际保持不变，已结束的收尾仍为只读。硬约束：观察窗七天；每用户一种处置；回退必须推进代际；迁移必须写跨实验排除；结束后配置只读。交付处置分类清单、代际变更记录与收尾只读检查结果；测试在交付目录内自行跑通后再交回。

## 运行方式

```bash
go test ./... -count=1
```

模块路径为 `gsb/batch55-go-app-growth-09`，根目录实现包名为 `task`，测试位于 `tests` 目录。
