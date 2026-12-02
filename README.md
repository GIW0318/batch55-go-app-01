# batch55-go-app-success-06

模块路径 `gsb/batch55-go-app-success-06`，包名 `task`，核心文件 `success_renewal_quote.go`，类型 `SuccessRenewalQuote`。

## 题面

续约报价评审被销售主管叫停：一单折扣从一成提到两成半，销售直接发了出去，审批记录里只有一个含糊的已批准；另一单客户接受后，系统生成了两份合同草稿；还有一单销售先把报价发送，再回头改金额，客户手里的版本和系统里的金额对不上。问题落在模块 gsb/batch55-go-app-success-06 的 success_renewal_quote.go，包名 task，类型 SuccessRenewalQuote，负责续约报价的折扣分档、审批与合同绑定。关键方法签名保持如下：

NewSuccessRenewalQuote() *SuccessRenewalQuote
RegisterCustomer(customerID, name string) error
RenameCustomer(customerID, newName string) error
TierForDiscount(discountPct int) int
DraftQuote(quoteID, customerID string, amount int64, discountPct int, now int64) (*QuoteVersion, error)
ReviseAmount(quoteID string, version int, newAmount int64) error
SubmitApproval(quoteID string, version int, role string) (*DiscountApproval, error)
ApprovalFor(quoteID string, version int) (*DiscountApproval, error)
Send(quoteID string, version int, now int64) error
Supersede(quoteID string, version int) error
Accept(quoteID string, version int, now int64) (*ContractDraft, error)
Reject(quoteID string, version int) error
CurrentVersion(quoteID string) (int, error)
Version(quoteID string, version int) (*QuoteVersion, error)
ContractFor(quoteID string) (*ContractDraft, error)
ContractCount(quoteID string) int
SnapshotTerms(quoteID string) (QuoteTerms, error)

需要修好的行为：
1. 登记客户校验客户号与抬头，空白返回 ErrInvalidArgument，重复返回 ErrDuplicateCustomer；创建报价校验客户存在、金额为正、折扣在零到五十之间，非法返回 ErrInvalidArgument，客户不存在返回 ErrCustomerNotFound；首个版本为一，状态为草稿。
2. 折扣固定三档：零到一成为第一档，十一到两成为第二档，二十一以上为第三档；档位由报价折扣计算，不按审批人级别浮动。
3. 金额只能在草稿状态修改；已发送版本调用 ReviseAmount 返回 ErrImmutable，原金额与版本号不变，需要改价只能新建版本。
4. 第一档报价可直接发送；第二档必须由 sales_manager 批准，第三档必须由 finance_director 批准；角色与档位不匹配返回 ErrRoleNotAllowed，不写入批准记录。
5. 审批记录只引用报价版本、折扣档与审批角色，不引用客户或合同；同一版本重复提交同角色批准返回已有记录，不新增。
6. 发送只作用于当前版本，非当前版本返回 ErrNotCurrent；第二、三档没有对应版本的批准返回 ErrApprovalRequired；发送成功写入三十天有效期，起算点为发送时刻。
7. 替代只移动当前版本指针，不复制条款也不改写旧版本金额；旧版本转为已被替代，旧版本的发送状态与批准记录保留。
8. 客户接受必须命中当前版本；接受已被替代的旧版本返回 *SupersededError 并在其中带回当前版本号，不得生成合同。
9. 接受按报价版本幂等，同一版本重复接受返回同一份合同草稿；同一报价只能生成一份合同，不同版本不能换绑重签。
10. 合同草稿与报价版本一对一绑定，草稿编号为 CT-<报价号>-v<版本号>，记录客户与金额；SnapshotTerms 输出当前版本、全部版本、全部审批记录与合同绑定。
11. 审批期间客户改抬头不改变报价版本号，合同草稿按接受时的客户快照生成，抬头与报价时不一致要在草稿的备注字段标注，金额与版本仍按原报价。
12. 报价超过三十天有效期后客户接受返回 *ExpiredError，并带回当前仍有效的版本号（若存在），不得按过期版本生成合同，也不得把该版本重新置为已发送。

硬性约束：折扣固定三档，档内可直接发送，跨档必须由对应角色批准；报价有效期三十天；每客户同时只有一个当前版本；接受按报价版本幂等；合同与报价版本一对一绑定；接受、合同生成与版本指针移动必须原子完成，同一版本并发接受只生成一份合同。请在交付说明里按版本列出客户报价的折扣档、审批角色与合同绑定，并解释旧版本为什么不能再签。

## 运行

```bash
go test ./... -count=1
```
