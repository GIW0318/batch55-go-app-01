# batch55-go-app-content-08

## 题面

季度审计翻开一张发布回执：回执只写三个地区，第四个地区的访客却能看到同一篇内容，回执里找不到新增记录；同一天，一份被多条内容共用的声明被吊销，值班按地区表逐区下线，既漏了直接引用它的那篇，又把没引用它的地区一起关了。问题落在模块 `gsb/batch55-go-app-content-08` 的文件 `content_release_region_freeze.go`，包名 `task`，核心类型 `ContentReleaseRegionFreeze`。

它发布时把地区集合与每个地区的声明引用版本一起冻结：集合内任一地区钉不住声明就整次拒绝，冻结后不能静默扩张；新增地区只能回溯评定，按快照钉住的版本重放并只校验新增地区；移除地区立即撤回许可；共享声明失效只沿直接引用边传播并逐条登记。关键方法签名：
NewContentReleaseRegionFreeze(cfg ReleaseConfig) *ContentReleaseRegionFreeze
Config() ReleaseConfig
SetNow(now time.Time)
RegisterDeclaration(decl Declaration) error
Declaration(declarationID string, version int) (Declaration, bool)
CreateReleaseDraft(contentID string, regions []RegionSpec) (ReleaseDraft, error)
FreezeRelease(contentID, releaseID string) (ReleaseRegionSet, error)
SubmitRetroAssessment(contentID, region, declarationID, requestKey string) (RetroResult, error)
AddRegion(contentID, region, declarationID string) (RegionLicense, error)
RemoveRegion(contentID, region string) (RemovalResult, error)
InvalidateDeclaration(declarationID string, version int) (ImpactReport, error)
ImpactList(eventID string) []ImpactEntry
ReleaseSet(contentID string) (ReleaseRegionSet, bool)
License(contentID, region string) (RegionLicense, bool)
Licenses(contentID string) []RegionLicense
ReviseContent(contentID string) (int, error)
Snapshot() ([]byte, error)
Restore(data []byte) error

需要实现的行为：
1. CreateReleaseDraft 校验内容标识、地区名与声明标识非空，拒绝重复地区，超过配置上限返回 ErrRegionLimit，草稿阶段不产生许可。
2. FreezeRelease 只接受未冻结草稿，为每个地区挑发布时刻有效的最新声明版本；任一地区无版本可钉，整次返回 ErrReleaseRejected，不落许可，草稿保留可重试。
3. 冻结后的成员与引用版本不得因声明续期、新版本注册、内容改版或查询改变；AddRegion 一律返回 ErrRetroRequired。
4. SubmitRetroAssessment 要求请求键非空，只处理尚无有效许可的地区，声明标识必须已在快照里钉住；未钉住返回 ErrDeclarationNotPinned，不得改取最新版本。
5. 回溯先按发布时刻核对被钉住版本的有效期，再核对该版本未失效；通过后只追加该地区与许可，已发布地区不回改；被拒绝时集合与许可不变；同一请求键幂等，已获许可换键返回 ErrRegionAlreadyLicensed。
6. RemoveRegion 立即撤回该地区许可并阻断访问，其他许可不变；已撤回不复活，重新加入必须重开回溯评定。
7. InvalidateDeclaration 只沿直接引用边传播，仅撤销引用该版本的地区许可，并按每个许可登记影响；已先撤回的地区不重复计入影响清单；不做传递闭包，不逐区扫描，未直接引用的地区不受影响。
8. ImpactList 按失效事件返回记录，重复登记同一版本按幂等处理且不产生重复；同一内容同一地区至多一个有效许可，License 只返回有效许可。
9. Snapshot 保存草稿、冻结集合、许可历史、声明登记、失效事件与影响清单，Restore 后集合边界、引用版本、有效许可和影响条数一致；载荷损坏返回 ErrBadSnapshot 且现有内容不变。
10. 内容产生新修订不重新钉住已冻结集合，也不改变既有地区许可；任何查询动作都不得扩张地区集合。硬约束：发布整体原子，任一地区缺可钉住的声明就整次拒绝；冻结后的集合与引用版本不可被新版本、内容改版或查询改写，新增只能走回溯且只校验新增地区；回溯先核对发布时刻有效期再核对未失效，同一请求键幂等；失效只沿直接引用边撤销并逐条登记；同一内容同一地区至多一个有效许可，已撤回不复活；冻结、回溯、移除与传播在同一临界区完成，并发回溯同一地区只能成功一个。
交付发布回执、地区许可清单和失效影响清单；回执地区数、第四地区的许可来源、影响条数三者要能互相解释，解释不了就说明集合边界或传播边没有定住。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-content-08`，包名 `task`，源码文件 `content_release_region_freeze.go`，测试位于 `tests/test_content_release_region_freeze_test.go`。只使用标准库。
