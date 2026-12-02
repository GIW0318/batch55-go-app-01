# 冷链偏移分账说明（gsb/batch55-go-app-warehouse-05）

## 三本账分开记账
- **采样账** `samples`：`RecordSample` 按观测时刻排序插入，乱序到达按时间归并，`SampleCount` 可查；只追加，不按采样间隔臆造偏移分钟（采样中断如何计时属于第 8 条现场登记口径）。
- **区间账** `intervals`：每次 `OpenExcursion` 登记一条新区间（`IntervalRunning`）；`CloseExcursion` 把本段整分钟写入该区间并置为 `IntervalPaused`。已有 Running 区间时重复 Open 返回 `ErrExcursionOpen`，且不改开始时间、不重复累计；没有 Running 区间时 Close 返回 `ErrNoOpenExcursion`。
- **累计账** `minutes/version/state`：按批次 ID 唯一一份，只增不减；每次闭合且本段分钟 > 0 时 `minutes += 本段`、`version += 1`；累计达到构造阈值 `limitMinutes` 后批次转 `TempPendingAssessment`，未到保持 `TempNormal`。
- **评估账** `assessments`：创建时把当时累计版本快照进 `Assessment.BoundVersion`；`SubmitConclusion` 只登记结论（Open→Concluded）；`ExecuteDisposition` 在同一把锁的临界区内完成版本校验、评估单置 `AssessmentExecuted`、批次落处置状态，结论与处置在同一提交点一起落账。

## 回温为什么只暂停、不清零
回温只表示“本次超限的温度条件结束”，并不撤销已经发生的 40 分钟偏移事实。旧逻辑回温即清零，下午再超 25 分钟时账上只剩 25，正是争议单里“40 分钟 + 25 分钟被当成 25 分钟”的根因。现在 `CloseExcursion` 的语义是暂停计时：区间转 `IntervalPaused`、本段分钟追加进累计账并保留在区间记录上；下一次超限由新的 `OpenExcursion` 登记，闭合后在 40 之上继续累加成 65，版本 1→2。区间账与累计账分离，暂停、恢复、闭合都不覆盖历史分钟；每个闭合段只入账一次，重复开启被拒，因此月报不会把同一段偏移累计两遍。

## 评估结论为什么绑定版本
累计版本是累计账的单调序号：每新增一段有效偏移版本加一。评估单创建时绑定 `BoundVersion`，结论（放行/降级/报废 + 备注）是针对“那一版累计事实”出具的处置意见。结论出具后若又发生偏移，版本变化，旧结论的事实基础已经改变——对应争议单中“评估单出具后又发生偏移，仓库拿旧结论直接放行”。`ExecuteDisposition` 在提交点比较 `BoundVersion` 与当前版本：不一致即返回 `ErrStaleConclusion`，评估单保持 `AssessmentConcluded`、批次保持 `TempPendingAssessment`，不产生任何处置落账；必须用当前版本另开评估单（新 ID、新 `BoundVersion`），重新结论并执行。版本一致时才原子提交评估已执行与批次状态。

## 报废后为什么不能再评估
报废是终局处置：货物销毁，批次进入 `TempScrapped` 且不可逆。`CreateAssessment` 对报废批次直接返回 `ErrScrapped`，`OpenExcursion/CloseExcursion` 也拒绝新的偏移登记。但采样账是独立的只追加日志：处置执行后迟到的 `RecordSample` 仍正常排序保存，却不能改写已 `Executed` 的评估结论或批次处置状态，完整温度证据链保留。放行、降级后再发生偏移时，闭合会把批次重新置回 `TempPendingAssessment`，旧评估已执行、不得复用，须另开评估；报废是唯一不可再评估的终态。

## 月报按库区拉取
`ExportByZone(zoneID)` 遍历按批次 ID 归集的台账：只保留当前库位等于该 zone 且 `minutes > 0` 的批次；map 以批次 ID 为键天然去重（跨库位移动只更新 `zoneID`，累计始终挂在批次上延续，对应第 9 条登记口径）；结果按批次标识排序，每行携带累计分钟、版本与当前状态。只登记库位、从未发生偏移的批次（`minutes == 0`）不进入清单，即“未发生偏移的批次不进入清单”。

## 第 7–9 条现场口径
回温后是否复用原区间（第 7 条）、采样中断如何计入偏移（第 8 条）、跨库位移动累计是否延续（第 9 条）一律以现场登记为准：实现不做回温清零、不按采样时长自动推算、不按库位拆分累计；区间新建/复用由现场的 `OpenExcursion` 登记表达，采样只排序存档，跨库位用 `AssignZone` 更新当前库位。

## 验证结果
- `go vet ./...`：无输出（通过）。
- `go test ./... -count=1`：根包构建通过，`gsb/batch55-go-app-warehouse-05/tests` 全部 15 个用例 `ok`（15/15 PASS）。
- `go test -race -count=20 ./...`：通过，无数据竞争。
- 沙箱内默认 `GOCACHE` 路径只读，运行时设置 `GOCACHE=/tmp/gocache-batch55`；普通环境直接执行 `go test ./...` 即可。
