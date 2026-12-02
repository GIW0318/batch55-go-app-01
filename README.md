# batch55-go-app-marketing-07

## 题面

同一客户同一条产品线上，两份渠道报备同时受保护，佣金归属吵到总监；更糟的是一份已经过期两周的报备仍挡着新报备，另一份续期了三次仍在生效，冲突裁决的证据也只剩一方。请在模块 `gsb/batch55-go-app-marketing-07` 的 `marketing_deal_registration.go` 实现 `MarketingDealRegistration`，按报备单与保护期两条线管理提交、审批、开窗、冲突裁决、续期与到期扫描，保证同一客户与产品线只有一个有效报备。

签名：`NewMarketingDealRegistration()`；`Submit(string,string,string,string,time.Time) (DealRegistration,error)`；`Approve(string,time.Time) (DealRegistration,error)`；`OpenWindow(string,time.Time,time.Time) (ProtectionWindow,error)`；`ResolveConflict(string,string,time.Time) (Conflict,error)`；`Renew(string,time.Time,time.Time) (ProtectionWindow,error)`。

行为：
1. 提交生成待审报备，编号重复报错；同一客户与产品线组合最多一个有效报备，重复提交不覆盖原证据，报备单记录客户、产品线、归属人与提交时刻。
2. 只有待审可批准，未批准不能开保护期；批准后才进入可开窗状态，批准与驳回都要记录时刻，已驳回的报备不能续期。
3. 开窗要求已批准且起止合法，保护期按绝对时刻计算，时长按固定配置执行；已有保护期覆盖该时刻时，新报备转冲突待裁而非直接生效，两份报备同时受保护的情况不允许出现。
4. 冲突要保留双方证据，裁决只能维持原报备、驳回新报备或转共同跟进三种；裁决记录冲突双方报备号、证据清单与裁决人，裁决后不可再改。
5. 维持原报备时新报备被驳回并保持只读；转共同跟进时新报备不获得独占保护期，原保护期与归属都不变。
6. 到期前只能续期一次，续期只延长到期时刻，不改变归属与保护范围，续期次数单独可查；第二次续期拒绝并保持原到期。
7. 过期扫描把到期的保护期与报备置为已过期，扫描结果逐条返回；过期报备只读，不可批准也不可续期，历史证据仍可查。
8. 过期报备不阻止同客户同产品线的新报备批准与开窗；撤销与赢单同样结束保护，结束后不自动恢复，也不产生新的保护期。
9. 客户并购后归属按生效时刻的主档判断，历史保护期不延长，也不因主体变更重新起算或转移归属。
10. 直销介入时暂停区间必须留痕，恢复后仍按原到期时刻计算，暂停不产生新的保护期，也不改变续期次数。
11. 单客户有效报备与单报备冲突记录各有容量上限，超限转人工队列并保留待处理标记；查询与裁决结果都要能看到证据位置。

硬约束一（并发与原子性）：同客户与产品线的批准、开窗、续期与裁决串行执行，并发提交最多留下一个有效保护期；重复提交不得覆盖证据，冲突与裁决证据一次写入。硬约束二（幂等与顺序）：裁决只执行一次，重复裁决返回原结果；续期与过期扫描按绝对时刻判定，扫描与续期不得交错改写同一保护期，处理顺序以提交时刻为准。

交付：`go test ./...` 的 15 个用例全过，测试文件不得改动或跳过；自查并发批准只留一个保护期，并说明冲突证据的存放位置。

## 运行方式

```bash
cd batch55-go-app-marketing-07
go test ./...
```

- 模块路径：`gsb/batch55-go-app-marketing-07`
- 包名：`task`
- 源文件：`marketing_deal_registration.go`
- 测试文件：`tests/test_marketing_deal_registration_test.go`
