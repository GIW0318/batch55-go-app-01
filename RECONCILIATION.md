# 收款核销与预收对账底稿（batch55-go-app-finance-04）

实现文件：`finance_cash_application.go`（包 `task`，模块 `gsb/batch55-go-app-finance-04`）。
金额一律使用最小货币单位整数（分），三本账（收款账、核销分录账、预收余额账）同包维护，
所有变更在同一把互斥锁内串行完成；任何失败校验都发生在写状态之前，因此被拒绝的操作不产生分录。

## 一、三本账的数额口径

- 收款账 `Receipt`：`Amount` 为登记金额；`Applied` 为当前仍有效（未被冲回）的核销净额；
  `Remaining` 为可继续核销的未核销余额；`Refunded` 为退票时由未核销余额 sweep 转入的已退金额；
  `State` 取值 `received / partially_applied / applied / bounced`。
- 发票账 `Invoice`：`Amount` 为发票金额，`Paid` 为有效核销合计，未收余额 = `Amount - Paid`；
  `Version` 从 1 开始，每登记一条核销/冲回分录后加一；分录上的 `Version` 记录的是过账当时
  （加一之前）的发票版本，保证“分录版本 = 核销当时的发票版本”且同一发票版本严格递增。
- 预收账 `Credit(customerID, currency)`：按 `(客户, 币种)` 隔离，由该客户该币种的收款桶派生：
  `Available = Σ Receipt.Remaining`（未核销余额），`Used = Σ Receipt.Applied`（有效核销合计），
  `Refunded = Σ Receipt.Refunded`（退票转入已退）。无收款时返回零值结构，不跨客户、不跨币种。

## 二、题面标准场景（收款 1000，核销 600 + 300，随后退票）

初始：`r-1 / c-1 / CNY = 1000`（`Remaining=1000, State=received`）；
`inv-a / c-1 / CNY = 600`（`Version=1, open`）；`inv-b / c-1 / CNY = 300`（`Version=1, open`）。

1. `Apply(r-1, inv-a, 600, 2026-01)`：生成分录 `ALLOC-000001 +600 Version=1`；
   `inv-a.Paid=600 Version=2 State=paid`；`r-1.Applied=600 Remaining=400 State=partially_applied`。
2. `Apply(r-1, inv-b, 300, 2026-01)`：生成分录 `ALLOC-000002 +300 Version=1`；
   `inv-b.Paid=300 Version=2 State=paid`；`r-1.Applied=900 Remaining=100 State=partially_applied`。
3. 此时 `Credit(c-1, CNY) = {Available:100, Used:900, Refunded:0}`，即题面“预收的一百元”。
4. 对剩余 100 再核销 200（任意未结清发票）→ `ErrReceiptExhausted`，不产生分录、余额不变。
5. `BounceReceipt(r-1)`：逐条冲回两条有效分录，再把当前未核销余额 100 转入 `Refunded`。

退票后三本账数额（本底稿口径，与测试 `TestBounceReversesAllAllocations` 一致）：

| 账册 | 标识 | 关键数额 | 状态/版本 |
| --- | --- | --- | --- |
| 收款账 | `r-1` (c-1/CNY) | `Amount=1000, Applied=0, Remaining=0, Refunded=100` | `bounced` |
| 发票账 | `inv-a` | `Amount=600, Paid=0, 未收余额=600` | `open, Version=3` |
| 发票账 | `inv-b` | `Amount=300, Paid=0, 未收余额=300` | `open, Version=3` |
| 预收账 | `c-1/CNY` | `Available=0, Used=0, Refunded=100` | — |

说明：退票后收款的“可核销余额” `Remaining=0`（收款已失效，不能再核销）；未核销的 100 元
不再挂在 `Available`，而是记入 `Refunded`（收款 `Refunded=100` 与预收 `Refunded=100` 同额同源）。
已核销的 900 元通过两条反向分录逐笔 unwind，发票未收余额恢复为 600 与 300；这部分不进
`Refunded` 桶，其轨迹完全保留在分录账的正向/反向配对中。

## 三、冲回记录如何指回原分录（逐笔可追）

退票只追加反向记录，绝不删除或改写原分录金额：

| 分录 ID（顺序） | Receipt/Invoice/Customer | Amount | Version | Reversed | ReversalOf |
| --- | --- | --- | --- | --- | --- |
| `ALLOC-000001` | r-1 / inv-a / c-1 | `+600` | 1 | `true`（被冲回标记） | `` |
| `ALLOC-000002` | r-1 / inv-b / c-1 | `+300` | 1 | `true`（被冲回标记） | `` |
| `ALLOC-000003` | r-1 / inv-a / c-1 | `-600` | 2 | `false` | `ALLOC-000001` |
| `ALLOC-000004` | r-1 / inv-b / c-1 | `-300` | 2 | `false` | `ALLOC-000002` |

- 每条冲回记录 `Amount = -原分录.Amount`，并通过 `ReversalOf` 直接指向原分录 ID；
  同时复制 `ReceiptID / InvoiceID / CustomerID / Period`，沿任一字段都能回到原收款与原发票。
- 手动 `ReverseAllocation(id, reason)` 走同一套追加逻辑：原分录置 `Reversed=true`，
  追加负向记录并同步恢复 `Invoice.Paid` 与 `Receipt.Remaining`（手动冲回会把金额退回可用余额，
  故冲回后 `Credit.Available` 回升）；同一原分录再次冲回返回 `ErrAllocationAlreadyReversed`。
- `BounceReceipt` 对所有“有效原分录”（`Reversed=false` 且 `ReversalOf=""`）逐条追加反向记录；
  已被手动冲回的分录不会重复冲回；重复退票返回 `ErrReceiptAlreadyBounced`。
- `Allocations(receiptID)` 按登记顺序返回该收款全部分录（含冲回）；
  `ExportAllocations(customerID)` 按客户返回其全部分录（含冲回），冲回记录的 `CustomerID`
  继承原分录，因此“核销 → 冲回”在客户导出中成对出现。

## 四、跨客户预收路径

`ApplyCredit(customerID, currency, invoiceID, amount, period)` 先校验发票归属：
发票客户与传入客户不一致 → `ErrCustomerMismatch`；币种不一致 → `ErrCurrencyMismatch`。
通过后按收款登记顺序（`receiptOrder`）选择该 `(客户, 币种)` 下最早一条 `Remaining>0` 的收款
（FIFO），复用与 `Apply` 完全相同的过账管线生成同构分录（`Allocation.ReceiptID` 指向实际扣减的
收款）。例：`c-1` 的预收去冲 `c-3` 的 `inv-c` → `ErrCustomerMismatch`，无分录、无余额变动；
客户在该币种无可用收款（未登记或已耗尽）→ `ErrCreditExhausted`。

## 五、关账期间与匹配建议

- `ClosePeriod("2026-02")` 后，`Apply/ApplyCredit(..., "2026-02")` 的分录 `Period` 落为
  `2026-02-ADJ`；未关账期间原样保留；冲回分录继承原分录期间，保证链路同期可查。
- `SuggestMatch` 只读不写：仅保留与收款同客户、同币种的发票，按
  `|发票金额 - 收款当前剩余|` 升序（金额吻合度）排序，距离相同按发票 ID 稳定排序；
  `Score` 为金额一致百分比（等额=100）。不占用余额、不生成分录、不改发票版本。

## 六、并发与守恒

- `FinanceCashApplication.mu sync.Mutex` 覆盖全部导出方法与内部状态；同一收款的并发核销
  串行化，“校验剩余 → 扣减 `Remaining`/增加 `Applied` → 追加分录”在同一临界区内完成，
  任意时刻 `Amount = Applied + Remaining (+ Refunded，仅退票后)` 守恒。
- 同一发票的核销同样被全局锁串行化，`Version` 读-记-增原子，分录版本集合连续不重复。
- 退票/冲回只追加负向记录，原分录与原 ID 永久保留，满足审计追迹要求。

## 七、验证记录（本机 Go 1.23.4，Linux）

```bash
cd <module-root>   # 模块 gsb/batch55-go-app-finance-04
gofmt -l finance_cash_application.go          # 无输出（clean）
go vet ./...                                   # pass
go build ./...                                 # pass
go test -count=1 ./...                         # root: no test files; tests: ok（15/15）
go test -race -count=1 ./...                   # ok（含 race 检测）
go test -count=3 ./...                        # 稳定通过
```

另用临时并发/边界测试（验证后已删除）覆盖：20  goroutine 抢同一 1000 收款各核销 100
（恰 10 笔成功、10 笔 `ErrReceiptExhausted`，终态守恒）、50 goroutine 同发票核销版本
1..50 无重复、`ApplyCredit` 多收款 FIFO 扣减与耗尽、SuggestMatch 排序/过滤、
退票前已手动冲回的混合链路、零值 `FinanceCashApplication` 可用；均在 `-race` 下通过。
