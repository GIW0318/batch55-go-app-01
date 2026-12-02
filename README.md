# batch55-go-app-content-06

- 模块路径：`gsb/batch55-go-app-content-06`
- 包名：`task`
- 实现文件：`content_identifier_deposit.go`
- 测试目录：`tests/`

## 题面

<!-- prompt-start -->
编目组年度审计时发现：一个标识刚预留就出现在对外检索页；一份更正单批准后原始题名被覆盖；一本撤稿图书的标识撤回后又被重新登记，登记簿的追加顺序与回执时间对不上，馆藏方无法证明当前元数据来自哪一次存缴。检索页与登记簿本是两条线，现在对外先于登记、更正覆盖原件、撤回后复用旧号，三件事都指向同一条登记链，审计要求每个对外可用状态都能追到一份被接受的存缴。请在模块 `gsb/batch55-go-app-content-06` 的 `content_identifier_deposit.go` 实现 `ContentIdentifierDeposit`。

接口：`NewContentIdentifierDeposit() *ContentIdentifierDeposit`；`Reserve(string) (Reservation, error)`；`IdentifierState(string) (string, error)`；`PubliclyAvailable(string) bool`；`SubmitDeposit(string, string, Metadata) (DepositReceipt, error)`；`AcceptDeposit(string) (DepositReceipt, error)`；`FailDeposit(string, string) (DepositReceipt, error)`；`SubmitCorrection(string, string, string, Metadata) (DepositReceipt, error)`；`Withdraw(string) (Reservation, error)`；`History(string) ([]HistoryEntry, error)`；`MetadataSnapshot(string) (Metadata, bool)`；`DepositSnapshot(string) (Metadata, bool)`；`Snapshot() ([]byte, error)`；`Restore([]byte) error`。

行为：
1. 标识全局唯一，预占只占住号码，状态为已预留且不可对外，重复预占返回已占用；同一标识只能属于一份内容。
2. 预占之后可以提交多份存缴，提交只产生已提交回执，标识仍是已预留；提交阶段不写当前元数据，也不对外宣告可用。
3. 接受一份存缴后标识转为已登记并可以对外，当前元数据可查；一个标识只能有一份已接受的基准存缴，第二份接受被拒；基准存缴一旦确定，后续更正只能引用它，不能另起第二份基准。
4. 同一存缴键重复提交返回首次回执且不新增；同一键换内容提交返回键复用错误，首次快照保持不变，回执保留首次内容以便核对。
5. 已提交的存缴可以标记失败，失败之后再次接受返回状态错误；失败存缴不进入当前元数据，也不占用基准位置。
6. 更正必须新建一份存缴并引用已接受的原始存缴，接受后当前快照更新，原快照仍按原键可查，两份快照并存，当前元数据取最新一次被接受的更正。
7. 原始存缴不属于该标识或者尚未接受时，提交更正被拒；更正不得引用失败或未提交的存缴，引用键不存在与状态不对返回不同错误。
8. 撤回把标识置为终态并留下历史；撤回之后新存缴、更正与再次预占一律拒绝，旧历史仍可查询，撤回不删除任何历史行。
9. 历史只追加，按序返回预占、提交、接受、更正、撤回的回执；序号连续，不因撤回或失败而回退，重复查询返回同一序列，历史行包含动作、键、状态与序号。
10. 撤回请求到达时存缴仍在审核中，以撤回为终态，审核中的存缴不再进入已接受；这条竞态要有确定结果，不能两边都生效。
11. 预留后长期未存缴的标识一直保持已预留，不自动登记，也不对外宣告可用；查询状态与对外可用判断要一致，长时间无人处理也不改变状态。
12. 导出快照恢复到新实例后，标识状态、当前元数据、每份存缴快照与历史顺序保持一致，不出现半套登记。

硬约束：标识唯一与一份已接受基准存缴不能被并发接受绕过；重复提交按存缴键幂等；历史只追加，撤回为终态；快照恢复要么整份生效要么完全不生效。交付实现与运行记录，`go test ./...` 全绿。
<!-- prompt-end -->

## 运行方式

```bash
go build ./...
go vet ./...
gofmt -l .
go test ./... -count=1
```

测试位于 `tests/test_content_identifier_deposit_test.go`，包名为 `task`，通过 `impl "gsb/batch55-go-app-content-06"` 引用实现。
