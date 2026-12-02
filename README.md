# batch55-go-app-warehouse-02

## 题面

仓库季度审计抽到一张矛盾清单：同一批货在临期看板上标着黄色，出库分配却照样把它选走；另一批货上午刚生成临期提醒，下午又生成一次，冻结单开出两张；还有一批货解冻时用的质检结论来自上一次冻结，凭据上的代际和当前事件对不上。收货组、质检组和计划组各拿一张表，谁都说自己的表是对的。审计意见写得很直接：档位迁移、冻结事件和解冻凭据必须分开推进，不能揉成一个状态。请在模块 gsb/batch55-go-app-warehouse-02 的文件 warehouse_shelf_life_gate.go 中实现类型 WarehouseShelfLifeGate，包名 task。

对外接口：NewWarehouseShelfLifeGate(ShelfLifeConfig) *WarehouseShelfLifeGate；RegisterBatch(id, zone string, quantity int, productionAt, expiresAt time.Time) (ShelfLifeBatch, error)；SplitBatch(batchID string, childIDs []string, quantities []int) ([]ShelfLifeBatch, error)；AdvanceTier(batchID string, at time.Time) (TierEvent, bool, error)；ClaimEvents(zone string, now time.Time, limit int) []TierEvent；ConsumeEvent(eventID string, at time.Time) (ShelfLifeBatch, error)；RevokeEvent(eventID string, at time.Time) (TierEvent, error)；RegisterConclusion(eventID, grade string, at time.Time) (QualityConclusion, error)；IssueUnfreezeCredential(conclusionID string, ttl time.Duration, at time.Time) (UnfreezeCredential, error)；Unfreeze(credentialID string, at time.Time) (ShelfLifeBatch, error)；Batch(batchID string) (ShelfLifeBatch, bool)；AllocatableBatches(zone string) []ShelfLifeBatch；LimitedBatches(zone string) []ShelfLifeBatch；ExportExpiring(zone string, now, horizon time.Time) (ExpiryManifest, error)。

登记批次视为收货待检已通过，状态从可用开始，再进入临期、冻结待检、已解冻限用或已隔离报废；档位只能单向推进。需要做到：

1. 登记批次记录库区、数量、生产时刻和到期时刻；数量必须为正，到期必须晚于生产，库区不能为空，非法数量或效期返回 ErrInvalidQuantity 或 ErrInvalidShelfLife，重复批次号返回 ErrDuplicateBatch。
2. 档位按绝对时刻判定：剩余效期小于等于配置窗口进入临期，到达到期时刻进入已过期，不按当地日界取整。
3. 每次跨入更高档位生成一次跨档事件，事件带批次内单调递增的代际和绝对过期时刻；同一批次同一档位只生成一次。
4. 跨档事件未消费时批次仍可分配；事件只负责通知，不得提前把批次移出分配候选。
5. 消费事件才触发冻结，冻结后批次不进入任何分配候选；同一事件只能被消费一次，重复消费返回 ErrEventNotPending，过期事件消费返回 ErrEventExpired，冻结动作返回冻结后的批次快照。
6. 事件只能在其被消费前撤销；已消费事件撤销返回 ErrEventConsumed，已过期的事件不得撤销，也不得再次冻结。
7. 质检结论按事件代际登记，事件登记后即可登记，不要求批次已冻结，结论可以是通过或拒绝；同一事件可以登记多条结论，签发凭据时按结论号继承其事件代际。
8. 解冻只接受签发时事件代际与当前冻结代际一致的凭据；旧代际返回 ErrGenerationMismatch，已使用返回 ErrCredentialUsed，已过期返回 ErrCredentialExpired，凭据一旦使用立即作废。
9. 解冻通过的批次进入限用分配池，不直接恢复全量可用；质检拒绝的批次进入隔离，不再参与分配。
10. 批次拆分后的子批次继承原档位与事件代际，子批次各自持有效期，不与父批次共享事件。
11. 冻结请求在事件队列中排队，不抢占正在进行的分配；查询可分配列表时只排除已冻结和已隔离批次。
12. 同一批次并发消费只允许一个事件生效；按库区导出的临期清单按到期时刻升序，包含档位与状态，不得包含已报废批次。

验收看：批次跨入临期只生成一次事件且状态转临期；再次推进不产生第二个事件；消费事件后批次转冻结并从可分配集合移除；上一代际凭据解冻被拒绝，当前代际凭据转已解冻限用。把实现和跑测记录一并交付，再用半页纸画清事件、冻结、解冻三道门的先后。

## 运行

```bash
go test ./...
```

模块路径为 `gsb/batch55-go-app-warehouse-02`，包名为 `task`，实现文件为 `warehouse_shelf_life_gate.go`，测试位于 `tests/` 目录。
