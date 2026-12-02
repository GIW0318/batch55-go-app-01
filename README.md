# batch55-go-app-recommend-09 / recommend_exposure_sample_arbiter

模块路径：`gsb/batch55-go-app-recommend-09`
包名：`task`
实现文件：`recommend_exposure_sample_arbiter.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-recommend-09` 导入实现）

## 题面

推荐事故复盘会上，客服把三条记录并排贴出：同一件商品的点击和隐藏各自生成了一条样本；购买事件在组关闭后才到，却被写回旧样本；同一会话在两台设备上被算成两个会话。运营复核时还发现同一商品在同一会话里留下两条样本，一条来自点击、一条来自隐藏。问题落在模块 `gsb/batch55-go-app-recommend-09` 的文件 `recommend_exposure_sample_arbiter.go`，包名 `task`，核心类型 `RecommendExposureSampleArbiter`。关键方法签名如下：
NewRecommendExposureSampleArbiter(cfg ArbiterConfig) *RecommendExposureSampleArbiter
Config() ArbiterConfig
SetNow(now time.Time)
BindSession(sessionToken, userID, deviceID string, at time.Time) (Session, error)
Session(sessionToken string) (Session, bool)
OpenGroup(sessionToken, objectID string, at time.Time) (ExposureGroup, error)
AppendExposure(sessionToken, objectID, eventID string, at time.Time) (string, error)
CloseGroup(groupID string, at time.Time) error
AddFeedback(groupID string, feedback Feedback, at time.Time) error
ArbitrateLabel(groupID string, at time.Time) (string, string, error)
ParkLateFeedback(objectID string, feedback Feedback) error
OpenNextGroup(sessionToken, objectID string, at time.Time) (string, error)
Group(groupID string) (ExposureGroup, bool)
Sample(groupID string) (Sample, bool)
Holding() []Feedback
PurgeExpired(at time.Time) (int, error)
GroupsFor(sessionToken, objectID string) int

需要做到的行为：
1. BindSession 以会话令牌唯一映射一个会话，同一令牌同一用户重复绑定返回原会话；同一令牌换用户返回 ErrSessionConflict，未绑定的令牌曝光返回 ErrSessionNotFound；会话建立时刻与首条曝光时刻分别记录，换设备不换令牌就不新开会话。
2. 同一会话令牌出现在两台设备时按同一会话合并，曝光事件按事件序号幂等去重，不得把设备数当成会话数。
3. 同一会话对同一对象的连续曝光每五次封一组，第五次到达即关闭该组并生成一条样本；第六次曝光自动开新组，旧组保持已关闭；AppendExposure 返回所属组标识。
4. 每个对象每个会话最多二十组，第二十一次开组返回 ErrGroupLimit；组序号按会话与对象单调递增。
5. CloseGroup 允许提前关闭收集中组并固定关闭时刻，重复关闭返回 ErrGroupClosed；关闭后不再接收新反馈。
6. AddFeedback 只在收集中组有效，关闭后返回 ErrGroupClosed；同一事件标识重复到达只记一次，不重复参与仲裁。
7. ArbitrateLabel 只对已关闭组执行，未关闭组返回 ErrGroupNotClosed，且必须在关闭后十分钟内调用；超过十分钟返回 ErrArbitrationWindowClosed，组不再补算。
8. 仲裁按证据等级比较，购买高于负反馈、负反馈高于有效停留、停留高于点击；同等级按发生时刻早者优先，返回胜出事件标识。
9. 迟到反馈只进入有界滞留区，等同一对象再次曝光时由新组接走；旧组样本永不改写，滞留区满时淘汰最旧一条。
10. 每个曝光组只生成一条样本，样本以会话令牌、用户、对象与组序号唯一确定；组关闭时样本状态为已关闭，仲裁后为已标注；样本上的曝光次数等于该组实际曝光次数，标签与依据事件一并写入。
11. 样本保留九十天，PurgeExpired 只清理超过保留期的已关闭或已标注样本，保留期内样本不受影响，返回清理条数；清理按关闭时刻计算，不按仲裁时刻计算。

硬约束：单组最多五次曝光、第六次开新组，组关闭后十分钟内完成标签计算且期间不再接收反馈，每对象每会话最多二十组，样本保留九十天，会话令牌唯一映射一个会话；同一会话同一对象的开组、曝光、关闭与反馈写入串行，关闭后到达的反馈只进滞留区，不产生第二条样本；组数、滞留条数与保留天数都是硬上限；样本写入与仲裁串行，关闭后到达的反馈不得改写旧样本，滞留区有界且只按对象暂存。交付前请按会话令牌、对象、组号三列把样本表过一遍：每组是否只有一条样本、标签是否只有一个来源、关闭后到达的反馈去了哪里。样本表、滞留区与组状态要能互相解释，不能用设备维度重算会话。

## 运行方式

```bash
go test ./...
```
