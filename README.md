# batch55-go-app-support-05 / support_warranty_coverage

模块路径：`gsb/batch55-go-app-support-05`
包名：`task`
实现文件：`support_warranty_coverage.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-support-05` 导入实现）

## 题面

客服中心连续三周收到同一类返修工单：客户拿着还在保修期内的机器到店，系统却判定不在覆盖范围；另一台机器已经过户给二手买家，原买家仍能查到覆盖结论；还有一位客户同时买了两份延保，门店把两个区间直接相加，算出的覆盖期比最晚合同截止日还晚。问题落在模块 `gsb/batch55-go-app-support-05` 的 `support_warranty_coverage.go`，包名 `task`，类型 `SupportWarrantyCoverage`。它维护每台设备的保修档案、购买凭证、延保合同与维修记录，并给出可以复核的覆盖判定。关键方法签名如下：

NewSupportWarrantyCoverage(cfg WarrantyConfig) *SupportWarrantyCoverage
Config() WarrantyConfig
SetNow(now time.Time)
Register(serial, holder string, manufacturedAt time.Time) (WarrantyProfile, error)
AttachProof(proof PurchaseProof) (WarrantyProfile, error)
AddExtension(ext ExtensionContract) (WarrantyProfile, error)
Evaluate(serial, holder, faultTicket string) (CoverageDecision, error)
TransferOwnership(serial, newHolder string) (WarrantyProfile, error)
Expire(now time.Time) (int, error)
RecordRepair(serial, repairID, note string) (RepairRecord, error)
Decision(faultTicket string) (CoverageDecision, bool)
Profile(serial string) (WarrantyProfile, bool)
Repairs(serial string) []RepairRecord
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落地的行为：

1. 序列号登记要求非空且全局唯一，空白序列号返回 ErrInvalidSerial，持有人缺失返回 ErrInvalidHolder，出厂日期缺失返回 ErrInvalidManufacture；重复登记返回 ErrSerialExists，成功档案从已登记开始，证据版本从 1 起。
2. 购买凭证必须绑定已登记序列号且持有人与当前持有人一致，持有人不符返回 ErrInvalidHolder；购买时间早于到期时间、到期时间不早于出厂日期；重复凭证返回 ErrProofExists，区间非法返回 ErrInvalidInterval，错误凭证返回 ErrInvalidProof。
3. 单序列号凭证数量有硬上限，达到上限后再绑定转人工复核（ErrManualReview），档案不得因此被标成拒保，已绑定凭证原样保留。
4. 延保合同只能延长覆盖终点，不能早于或扩大原范围；范围含区域与部件，超出基础凭证范围返回 ErrScopeNotAllowed，合同自身起止非法返回 ErrInvalidExtension，合同号重复返回 ErrExtensionExists。
5. 覆盖区间由购买凭证与所有已生效延保合同合成：起点取凭证购买时间，终点取凭证到期日与延保到期日中的最晚值，但延保不改变基础范围；有效期外判定覆盖外。
6. 覆盖判定必须绑定当前持有人；持有人与档案不一致时判定覆盖外并给出原因，不得抛错中断工单。
7. 同一故障单重复判定返回首次判定，判定号与证据版本都不变；每绑定一份凭证或延保，证据版本递增，证据后续变化只影响新故障单，旧判定保持原快照。
8. 过户立即让原持有人覆盖失效，原持有人已有判定转为已失效；维修历史不随过户消失，序列号未知返回 ErrProfileNotFound，维修号为空返回 ErrInvalidRepair，重复维修号返回 ErrRepairExists，新持有人的新维修按新持有人记录。
9. 到期处理按业务时钟推进档案与延保状态，延保未到期时档案保持覆盖中，全部到期后才转已过期；返回受影响的档案数。
10. 无购买凭证时按出厂日期加默认保修天数兜底；平行进口设备只在凭证登记区域判断保修，区域外转复核。
11. 快照保存档案、凭证、延保、维修与判定，恢复后判定与证据版本一致，损坏载荷返回 ErrBadSnapshot 且现有内容不变。

硬约束：判定与过户按序列号串行，同一故障单并发判定只能产生一个判定号；过户与判定互斥，过户进行中的判定返回 ErrTransferConflict。凭证与延保上限是硬边界，超限只转复核，不能静默丢弃也不能直接拒保。导出恢复要么全成要么全不成。

交付物是覆盖判定台账、过户前后对照与恢复记录；并发判定与重启恢复用本地脚本复跑，覆盖区间以凭证和延保合同的合成结果为准，不按合同条数简单相加。

## 运行方式

```bash
cd batch55-go-app-support-05
go test ./...
```

只使用 Go 标准库，`go build ./...`、`go vet ./...`、`gofmt -l .` 均须干净。

## 实现与本地复跑（交付补充）

实现位于 `support_warranty_coverage.go`（包 `task`），覆盖题面 11 条行为与并发硬约束：

- 覆盖区间合成：起点取凭证购买时间（无凭证时取出厂日期 + `DefaultWarrantyDays` 兜底），终点取全部凭证到期日与全部延保到期日的最晚值，绝不按合同条数相加；延保只延长终点，区域/部件范围不得超出基础凭证。
- 持有人绑定：`Evaluate` 对持有人不符返回 `covered_out` 判定与原因，不抛错；`TransferOwnership` 立即把该序列号原持有人的既有判定置为 `invalidated`，维修历史按序列号保留并按新持有人归因。
- 证据版本：登记档案版本从 1 起，每成功绑定一份凭证或延保档案版本递增；新判定冻结当时的证据版本（首份证据为 1），同一故障单重复判定返回首次判定号与版本。
- 硬边界：凭证/延保达到 `WarrantyConfig` 上限后再绑定返回 `ErrManualReview`，不追加记录、不改变档案状态；未知序列号、重复 ID、非法区间、越权范围、损坏快照分别返回对应哨兵错误。
- 并发：状态由单一互斥锁保护；同故障单由票据级锁 + 台账双重检查保证只有一个判定号；判定与过户按序列号经 `sync.RWMutex` 互斥，与进行中过户竞争的判定以 `ErrTransferConflict` 快速失败。
- 快照：JSON 载荷带 `format/version`，`Restore` 先完整解码校验再整体切换，损坏载荷返回 `ErrBadSnapshot` 且现有内容不变。

额外回归用例（原题 15 条之外的新场景）：

- `tests/support_warranty_coverage_extra_test.go`：兜底保修、平行进口区域复核、双延保最晚终点合成、证据版本冻结、过户级联失效与二次过户、上限非破坏、全部校验分支、到期计数、台账顺序、并发竞争压力。
- `zz_warranty_internal_test.go`：确定性钉住过户门占用时的 `ErrTransferConflict` 与恢复原子性。

一键复跑（含 `gofmt`、`go vet`、全部测试与场景驱动）：

```bash
bash scripts/run_repro.sh
```

场景驱动 `scripts/warranty_repro/main.go` 会把交付物写入 `artifacts/`：

- `artifacts/warranty_ledger.csv` / `warranty_ledger.json`：覆盖判定台账（全状态）。
- `artifacts/transfer_before_after.md` / `transfer_before_after.json`：过户前后档案与判定对照。
- `artifacts/concurrency_repro.json`：32 并发同单判定与 48 轮过户/判定竞争结果。
- `artifacts/snapshot_recovery_record.md` / `.json` 与 `artifacts/warranty_snapshot.json`：重启恢复与 7 种损坏载荷的原子拒绝记录。
- `artifacts/REPRO_REPORT.md` / `REPRO_SUMMARY.json`：55 项检查的逐条结果。

竞态复跑：

```bash
GOCACHE=/tmp/gocache-uid64760 go test ./... -race -count=1
```
