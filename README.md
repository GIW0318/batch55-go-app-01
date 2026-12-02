# batch55-go-app-growth-02

## 题面

增长分析组在周报里发现，某实验的分析人数比实际曝光人数多出三成，另有一批用户在同一实验里被记到了两个变体，实验结束后的曝光还把已经固定的分组改了回去。追查发现，分配预留被直接当成了入组，重复上报的曝光没有幂等处理，未曝光预留长期占着流量，冲突曝光又把首锁覆盖掉。请在模块 `gsb/batch55-go-app-growth-02` 的 `growth_first_exposure_ledger.go` 中补齐包 `task` 里的 `GrowthFirstExposureLedger`，对外签名保持：`NewGrowthFirstExposureLedger(int,int) *GrowthFirstExposureLedger`、`ReserveAssignment(string,string,string,int64) (Assignment,error)`、`RecordExposure(ExposureEvent) (ExposureResult,error)`、`ReclaimUnexposed(string,int64) (ReclaimResult,error)`、`RecordConflictExposure(ExposureEvent) (ConflictRecord,error)`、`ExplainAttribution(string,string) (Attribution,error)`。

需要修好的行为：
1. ReserveAssignment 只写预留，不进分析队列；预留带实验、用户、变体与到期时刻，实验或用户为空、变体为空返回明确错误，同一用户同一实验已有预留时返回原预留而不是新建第二条。
2. 未曝光预留满回收天数即回收，回收不影响其他实验，也不动已锁定分配；回收后同一用户可再次预留，回收结果按用户稳定排序。
3. 只有携带分配标识且变体一致的有效曝光才写唯一锁；分配标识不存在、已回收或变体不符分别返回 ErrAssignmentNotFound、ErrAssignmentNotReserved、ErrVariantMismatch，拒绝时不得写锁。
4. 每用户每实验最多一把曝光锁；首次有效曝光固定变体与曝光标识，后续同变体曝光不得改写首锁，也不得让该用户在分析队列里出现第二次。
5. 同一曝光事件重复上报按实验、用户、曝光标识幂等，只计一次；重复事件返回第一次的结果，不得因为重试多写锁、多记冲突或多进分析队列。
6. 同一用户出现第二个变体曝光只写冲突记录，主分析保留首次锁；冲突记录要带实验、用户、首变体、冲突变体与曝光标识，冲突不得覆盖锁或改变分析队列。
7. 实验结束后的曝光标迟到，只追加迟到台账，不改锁、不进主分析；迟到窗口在构造时配置，窗口内外的曝光都不得回写分组。
8. 迟到记录带实验、用户、曝光标识与到达时刻；ExplainAttribution 能同时看到首锁、冲突与迟到三类记录，返回顺序稳定且为完整副本。
9. 回收只清未曝光预留，已锁定分配不回收；两个实验并行回收互不影响，回收不得把已锁用户的曝光锁删掉或让分析队列缩短。
10. SnapshotLedger 与 ExplainAttribution 返回锁、冲突、迟到台账的完整副本，调用方修改返回值不得污染内部账；快照恢复后三类记录与预留状态一致。
11. 同一用户的首次曝光在并发下只能写一把锁，分析队列中该用户只出现一次；分桶与比例分配不属于本模块，预留只认传入的变体，重复预留按到期时刻判定。

硬性约束：未曝光预留满 7 天回收，回收不跨实验；每用户每实验最多一把曝光锁；曝光事件按实验、用户、曝光标识幂等；迟到窗口 24 小时，只记账不改锁、不进主分析。首次曝光写锁、冲突记录与回收裁决在同一临界区完成，并发首次曝光只能有一个成功写锁，其余返回同一把锁或明确的重复结果。

交付源码、归因查询样例与回收窗口运行记录。

## 运行方式

```bash
cd batch55-go-app-growth-02
go test ./...
```

模块路径为 `gsb/batch55-go-app-growth-02`，包名为 `task`，实现文件为 `growth_first_exposure_ledger.go`。
