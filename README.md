# batch55-go-app-marketing-06

- 模块路径：`gsb/batch55-go-app-marketing-06`
- 包名：`task`
- 实现文件：`marketing_short_link.go`
- 测试目录：`tests/`

## 题面

<!-- prompt-start -->
周三下午，运营发现同一顾客扫了两次同一张海报二维码，点击报表翻倍；活动把落地页从 /spring 换成 /summer 后，旧扫码记录又被挂到新目标，客服按报表解释活动效果时前后口径对不上，渠道方也开始质疑结算数据。渠道结算按点击量分成，翻倍与错挂直接影响付款。请在模块 `gsb/batch55-go-app-marketing-06` 的 `marketing_short_link.go` 实现 `MarketingShortLink`，`LinkConfig` 里带着单活动别名上限、单短链窗口记录上限、去重窗口与回收冷却时长。

接口：`NewMarketingShortLink(LinkConfig) *MarketingShortLink`；`ReserveAlias(string, string, string, int64) error`；`Activate(string, string, int64) error`；`Retarget(string, string, string, int64) error`；`Resolve(string, string, int64) (ResolveResult, error)`；`RecordClick(string, string, string, int64) (ClickResult, error)`；`Expire(string, string, int64) error`；`Recycle(string, string, int64) error`；`AliasState(string, string) (string, error)`；`TargetVersion(string, string) (int, error)`；`ClickCount(string, string) int`；`ClickCountForTarget(string, string, string) int`；`Freeze(string, string, int64) error`；`Unfreeze(string, string, int64) error`。

行为：
1. 别名在活动内唯一，预占只占住名字、不可解析，生效后才允许跳转；同一活动重复预占同一别名返回已占用，其他活动不受影响。
2. 解析只读当前目标版本；已经过期返回过期错误，已经回收返回回收错误，两种情况都不跳转；预占中的别名解析返回未生效。
3. 回收只接受已过期的短链，回收后别名进入冷却，冷却期内预占被拒，冷却期满后才能再次占用；未过期的短链不能直接回收，冷却时长取自配置并以回收时刻起算。
4. 重定向生成新的目标版本，旧版本置为被替代，解析立即返回新目标；重定向只影响之后的跳转，不改写历史点击归属。
5. 点击按短链、访问标识与去重窗口计数，同一访问在同一窗口只计一次，跨窗口再次访问可以再计；窗口内重复点击返回未计数而不是错误。
6. 每条点击记录归属点击发生时的目标版本，重定向之后查询旧目标的点击仍然只算旧目标，查询总量与按目标分项之和一致。
7. 单活动的别名数量与单条短链的窗口记录数量都有硬上限，达到上限后新记录被丢弃，解析与跳转不受影响，也不阻塞正常访问；两个上限分别按活动与短链计算。
8. 被举报的短链可以冻结，冻结期间解析返回冻结错误，解冻后恢复原来的状态与目标版本，冻结之前已经计入的点击不丢失。
9. 印刷二维码上的旧别名被回收后，访问按冷却规则处理，既不回到旧目标，也不能误计到新活动，报表上要能看出这类访问被挡下。
10. 同一别名的写操作串行执行，解析只能看到完整的旧快照或完整的新快照，不出现中间状态；点击去重与换目标同时发生时，结果也必须落在两个快照之一。
11. 回收别名与冷却期预占并发时，唯一性与冷却不能被绕过；同一别名的重复预占只成功一次，失败方看到已占用或冷却中。
12. 别名上限与窗口记录上限都是硬顶，不因重试、并发或补齐历史而放宽；超限只丢弃新的点击记录，不向访问者返回错误，已计点击与解析结果仍然可查。

硬约束：别名唯一与回收冷却不能被并发预占绕过；跳转只读当前目标版本；去重键由短链、访问标识与去重窗口共同决定；两个数量上限都是硬顶，任何重试与并发都不能突破。交付实现与说明，`go test ./...` 全部通过，不改断言不跳过。
<!-- prompt-end -->

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

测试位于 `tests/test_marketing_short_link_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-marketing-06"` 引用实现。
