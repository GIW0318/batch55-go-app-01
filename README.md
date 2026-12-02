# batch55-go-app-recommend-01 / recommend_related_edge_composer

模块路径：`gsb/batch55-go-app-recommend-01`
包名：`task`
实现文件：`recommend_related_edge_composer.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-recommend-01` 导入实现）

## 题面

接口契约评审开到一半，推荐组把一张关系边状态表投在屏幕上：商品甲到商品乙只有单向共访，页面却已经把乙挂进甲的详情页；另一对商品的正反两条边各占一个展示位，乙在甲的列表里出现两次；人工运营设置的关系到期后，系统没有回落到仍有效的算法关系，而是直接把整条关系下线。请在模块 `gsb/batch55-go-app-recommend-01` 的文件 `recommend_related_edge_composer.go` 里实现包名 `task`、核心类型 `RecommendRelatedEdgeComposer` 的相关关系合成账。

关键方法签名：
NewRecommendRelatedEdgeComposer(cfg RelatedEdgeConfig) *RecommendRelatedEdgeComposer
Config() RelatedEdgeConfig
SetNow(now time.Time)
SubmitAlgorithmEdge(sourceItem, targetItem string, visits int, observedAt time.Time) (AlgorithmEdge, error)
ConfirmDirection(sourceItem, targetItem string, visits int, observedAt time.Time) (AlgorithmEdge, error)
UpsertEditorialEdge(sourceItem, targetItem string, expiresAt time.Time, editor string) (EditorialEdge, error)
RetireItem(itemID string) (ItemState, error)
ResolveDisplay(itemID string) DisplayResult
ExplainEdge(sourceItem, targetItem string) (EdgeExplanation, bool)
ListEdges(itemID string) []AlgorithmEdge
ItemStateOf(itemID string) (ItemState, bool)
EditorialEdges(sourceItem string) []EditorialEdge

需要落地的行为：
1. 算法关系按无序商品对合并，正反两个方向分别保存共访次数与观测时刻；同一对商品只保留一条关系记录，两个方向并发提案按稳定键合并，不产生两条。
2. 算法边必须正反两个方向的证据都达到最小共访次数、且观测时刻都落在十四天窗口内，才可展示；只有单向证据或任一方不足时停在 pending_mutual，ResolveDisplay 不返回该目标。
3. ConfirmDirection 只用于补齐已有关系缺失的反向证据，不新增展示位；同一方向已有证据时再次确认返回 ErrDirectionExists，关系对不存在返回 ErrEdgeNotFound。
4. 人工关系 Upsert 后立即生效，带绝对到期时刻；有效期内抢在算法关系之前展示，但不删除、不改写算法边，算法边仍保留原状态。
5. 人工关系到期后先看该对商品的双向算法证据：仍有效则回落到算法关系展示，已过期或不足则不展示；人工边到期只能新建，不允许续期或复活，重复创建有效人工边返回 ErrEditorialExists。
6. 同一对商品只产出一个展示目标：人工边有效时展示 editorial，否则展示 algorithm；ResolveDisplay 按目标去重，不允许正反两条边让同一目标出现两次。
7. ResolveDisplay 每次固定一个关系集版本，返回的目标列表带版本号；调用期间的新写入不改变本次结果，后续查询才看到新版本。
8. 商品下架进入墓碑，墓碑优先于任何关系展示：源商品墓碑时查询返回空并标记 Tombstoned，目标商品墓碑时该目标被过滤；ExplainEdge 对涉及墓碑的关系返回 item_tombstoned。
9. 每个商品最多维护五十条出边，其中有效人工边最多十条；超限返回 ErrEdgeCapacity 或 ErrEditorialCapacity，不得静默淘汰已有关系，也不留下半条新记录。
10. 算法证据窗口固定十四天，窗口外的证据不计入互证；关系状态按查询时刻重算，证据整体过期后 ResolveDisplay 不再返回该目标，ExplainEdge 给出 evidence_expired。
11. 下架商品的旧关系边随下架转为 withdrawn，商品重新上架只恢复在售状态，旧边不会自动复活，必须重新提交算法证据或新建人工边。
12. 同一对商品的算法证据可重复提交，后到的观测替换该方向的最新窗口数据；ListEdges 按商品对标识稳定排序，ExplainEdge 返回双向次数、窗口内外、人工到期与展示结论。

硬约束：算法关系必须双向共访都过阈值才可展示；人工边只借展示位不删算法边；人工到期后按算法边是否仍有效决定回落或下线；墓碑优先于任何关系展示；单商品出边五十条、人工边十条、证据窗口十四天都是硬边界。交付前请把一对商品从单向证据到双向可展示、再到人工覆盖与到期回落的全过程画成状态表：每一步展示哪条边、目标出现几次，必须与接口返回一致。
## 运行方式

```bash
go test ./...
```
