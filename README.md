# batch55-go-app-org-05

模块路径：`gsb/batch55-go-app-org-05`
实现文件：`org_unit_grant_revocation.go`
包名：`task`
测试目录：`tests/`

## 题面

组织单元裁撤当天的权限核对表上，审计发现三行对不上的记录：撤销单已经标为生效，绑定该单元作用域的授权仍在放行；清单里的豁免授权没有转成个人作用域，它的下游派生授权反而还亮着；还有人把一条已失效的授权改回有效，重新授予时沿用了旧标识。问题落在模块 `gsb/batch55-go-app-org-05` 的文件 `org_unit_grant_revocation.go`，类型为 `OrgUnitGrantRevocation`，需要把撤销单、豁免裁定与失效传播分开处理。

对外入口保持以下签名：`NewOrgUnitGrantRevocation() *OrgUnitGrantRevocation`、`AddUnit(unitID string) error`、`Grant(grantID, unitID, holderID, sourceID string) error`、`AddPersonalGrant(grantID, holderID string) error`、`DraftOrder(orderID, unitID string) error`、`AddExemption(orderID, grantID string) error`、`SubmitOrder(orderID string) error`、`ActivateOrder(orderID string) error`、`WithdrawOrder(orderID string) error`、`Propagate(orderID string) ([]string, error)`、`GrantState(grantID string) (GrantState, error)`、`GrantScope(grantID string) (Scope, error)`、`CheckAccess(holderID, unitID string) (bool, error)`、`Regrant(oldGrantID, newGrantID string) error`。

要求的行为与边界如下：
1. 撤销单从草稿提交后进入待生效，只有待生效可以生效或撤回；生效后不可撤回，撤回后授权保持原状。
2. 同一单元同时只能有一张未生效撤销单，第二次拟制必须拒绝。
3. 撤销单生效即拒绝该单元作用域的全部授权，即使传播尚未收束也不得放行；生效事务只把授权置为传播失效中并立即拒绝访问，收束由传播步骤完成；个人作用域授权与其他单元的授权不进入本次传播。
4. 失效沿授权引用图从派生授权向源授权逐层收束，任一源授权转为已失效之前，它的全部派生授权必须已失效或已转为个人。
5. 豁免只作用于清单内的单条授权，豁免清单只能收录本单元授权，生效事务内原地转为持有人个人作用域，不向下延伸；其原有派生授权仍须失效，其他源授权失效也不影响已转个人的豁免项。
6. 已失效授权不可回到有效，重新授予必须生成新授权标识；旧标识保持已失效。
7. 豁免项本身处在另一条派生链中间时，转个人后上下游归属按现场记录单独核对；同一持有人在多个单元各持一份授权、只撤销其中一个单元时，另一个单元的授权不受影响。
8. 撤销单生效瞬间仍有授权正在绑定该单元作用域，按生效时的快照处理，绑定事务要么落在生效前、要么被拒绝。
9. 撤销单不处理成员安置，也不设结案门槛；成员是否安置不影响撤销单生效。
10. 传播可重复调用，首次返回失效顺序，后续调用不再产生新记录；所有终态不可回退。

硬约束：撤销单生效即全面拒绝且不依赖传播收束；豁免仅限清单内单条、在生效事务内转个人、不向下延伸；失效必须自派生向源收束，源授权不得先于派生授权成为终态；已失效与已转个人不可回退，重新授予只能使用新标识；同一单元未生效撤销单单例。并发核对时以激活事务提交后的快照为准，个人授权与其他单元授权不进入传播范围；授权引用图只包含同一单元内的派生关系，跨单元引用不参与本次传播。第 7、8 条按现场记录处理，不得用豁免扩散或复用旧标识替代。

交付时给出 `go test ./...` 结果，并在说明里列出三条链：豁免授权从有效到个人作用域、派生授权到源授权的失效顺序、旧标识到新标识的重新授予。

## 运行方式

在本题目录下执行：

```bash
go test ./...
```

该命令运行 `tests/test_org_unit_grant_revocation_test.go` 中的全部用例。
