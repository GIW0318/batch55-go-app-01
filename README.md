# batch55-go-app-marketing-01 / marketing_event_checkin

模块路径：`gsb/batch55-go-app-marketing-01`
包名：`task`
实现文件：`marketing_event_checkin.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-marketing-01` 导入实现）

## 题面

周六上午九点四十，城市马拉松博览会的两个入口同时报出同一张签到凭证已经签到：北门刚放行，南门的核验页也显示已签到，后台入场人数却只加了一次。更麻烦的是，前天断网的三个站点今天补传，同一批记录被推了两遍，容量统计翻出一倍；另一个站点人数早已超过场馆上限，补传后系统把已经入场的二十多条记录一起回滚，现场主管只能让观众重新排队。问题落在模块 gsb/batch55-go-app-marketing-01 的 marketing_event_checkin.go，包名 task，类型 MarketingEventCheckin，负责活动凭证签发、入口核销、离线站点按序号补传、场馆容量裁决与冲突留痕。关键方法签名保持如下：

NewMarketingEventCheckin(eventID string, capacity int) *MarketingEventCheckin
IssuePass(passID, holder string) (CheckInPass, error)
VoidPass(passID string) error
Scan(stationID, passID string) (ScanResult, error)
Admit(passID string) (ScanResult, error)
Exit(passID string) error
BeginBatch(stationID string, seq int) (StationBatch, error)
AppendRecord(stationID string, seq int, passID string) error
SyncBatch(stationID string, seq int) (BatchSyncResult, error)
Reconcile(stationID string, seq int) (ReconcileResult, error)
Capacity() CapacitySnapshot
Conflicts() []Conflict

需要修好的行为：
1. 签发凭证校验活动与凭证标识，空白返回 ErrInvalidEvent 或 ErrInvalidPass；重复凭证返回 ErrPassExists；新凭证处于已签发状态，单活动凭证量到硬顶返回 ErrPassLimit，不得挤掉已有凭证。
2. 入口核销先看凭证终态：已作废返回 ErrPassVoided，未知凭证返回 ErrPassNotFound；首次核销成功即入场，凭证变为已入场，占用数加一。
3. 同一凭证第二次核销返回已核销结果，AlreadyRedeemed 为真，Admitted 为假，占用数不得再增加；两条入口同时核销同一凭证也只能留下一条入场记录。
4. 场馆已满时核销把凭证置为待入场，返回 Pending 为真，已入场记录不回滚；退场腾出名额后，Admit 可把待入场凭证正式放行，重复放行返回 ErrPassAlreadyAdmitted。
5. Exit 只接受已入场凭证，占用数只减不增；未入场、待入场或已退场凭证退场均返回 ErrNotAdmitted，退场不得删除凭证记录。
6. 离线批次按站点与序号登记，站点空白返回 ErrInvalidStation，序号非正返回 ErrInvalidSeq，重复批次返回 ErrBatchExists；批次采集期内追加记录，同一批次内重复凭证只保留一条；单站点批次缓存到顶时新批次转为待处理冲突并返回 ErrBatchLimit，已有批次不得丢弃。
7. SyncBatch 按凭证与站点序号双重去重：同一批次重复补传只返回首次结果，占用数不二次增加；批次已对账后再追加记录返回 ErrBatchClosed。
8. 同一凭证经两个站点补传时只承认首次入场，后到批次记重复但不重复占容量；批次状态转冲突，冲突留痕指明站点、序号与凭证。
9. 站点序号必须单调递增，迟到的旧序号批次返回 ErrStaleBatch 并转冲突；已成功批次的序号与结果不可被旧批次覆盖。
10. 补传遇到容量不足时只把未能入场的记录转待处理，先前已入场记录保持不动，场馆状态显示超容待处理；待处理记录可在容量释放后逐个补入场。
11. Reconcile 返回批次已处理条数与冲突条数，未补传批次返回 ErrBatchNotSynced；Conflicts 按站点、序号、凭证稳定排序，重复查询结果一致。
12. 凭证转让后原持有人到场的核销归属、站点时钟偏差造成的批次先后、退场后重新入场按什么状态处理，这三处要在实现中给出确定口径，不能让同一凭证重复占容量。硬性约束：凭证核销全局唯一，站点序号单调且按站点去重，容量只随入场增加、退场减少，绝不因补传冲突或失败回滚已入场记录；同一凭证的核销、入场计数与批次结果必须在同一临界区完成，单站点批次缓存与单活动凭证量都是硬上限。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
