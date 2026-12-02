# batch55-go-app-content-01 / content_redirect_migrator

模块路径：`gsb/batch55-go-app-content-01`
包名：`task`
实现文件：`content_redirect_migrator.go`
用例目录：`tests/`（`package task`，经 `gsb/batch55-go-app-content-01` 导入实现）

## 题面

搜索后台的抓取异常曲线先掉后升：周三上午一批旧链接从 301 变成 404，收录量掉了两成；下午另一条链在两个跳转之间打转，抓取器连续请求同一对地址，带宽被占满。值班同学翻开规则表才发现，目标页上个月又被重定向过一次，旧链没有重新压平；版本切换也只换了一半路径，旧映射还在部分节点生效。问题落在模块 gsb/batch55-go-app-content-01 的 content_redirect_migrator.go，包名 task，类型 ContentRedirectMigrator，负责规则版本、路径映射、链路压平、成环拒绝、墓碑返回与快照恢复。关键方法签名保持如下：

NewContentRedirectMigrator() *ContentRedirectMigrator
CreateVersion(version int) (RuleVersion, error)
AddMapping(version int, source, target string, wildcard bool) error
Activate(version int) error
Resolve(path string) (Resolution, error)
Disable(version int, source string) error
Tombstones(version int) []string
ExportSnapshot() (RedirectSnapshot, error)
RestoreSnapshot(snapshot RedirectSnapshot) error
ActiveVersion() int

需要修好的行为：
1. 创建规则版本只接受正整数，非正返回 ErrInvalidVersion，重复版本返回 ErrVersionExists；新版本处于草稿态，版本号只追加，不覆盖已存在版本。
2. 映射只能加到草稿版本，非草稿返回 ErrVersionNotDraft；来源路径或目标路径空白返回 ErrInvalidMapping；同一版本内同一来源与通配属性重复返回 ErrMappingExists。
3. 通配映射以星号结尾，格式非法返回 ErrInvalidWildcard；解析时精确映射优先于通配映射，通配目标保留来源路径的剩余部分。
4. 激活版本一次性替换全部生效映射并返回空错误；旧生效版本转被替代且只读，同一时刻只有一个生效版本；对已生效版本再次激活返回 ErrVersionAlreadyActive，激活前的解析结果不得混入新版本。
5. 解析直达映射返回终跳、跳数一与直达结果；链式映射连续跟随直到终点，返回压平后的终跳与完整跳数，不返回中间目标。
6. 链中回到已访问路径判为成环，返回成环结果与空目标，不得继续跟随；成环判定覆盖起点自身被再次访问的情况。
7. 单链最多解析八跳，第八跳仍有后继时返回过长结果与空目标；恰好八跳到达终点时仍按压平结果返回。
8. 生效版本中的目标路径被停用后，来源解析返回墓碑结果，Tombstone 为真且目标为空，不能继续指向已失效页面；重复停用同一来源保持幂等。
9. 生效版本没有对应映射时返回未找到结果与空目标，不得把输入路径当成成功跳转；空路径返回 ErrInvalidPath。
10. 导出快照保存全部版本、映射、停用标记与生效版本；恢复后解析结果与版本状态一致，载荷缺少版本或生效版本不存在返回 ErrBadSnapshot，且不得破坏当前存储；导出与恢复要么全成要么全不成。
11. 链路跨越两个规则版本时按哪一版解析、目标路径等于来源路径的自指规则算成环还是其它结果，这两处要在实现中给出确定口径，不能无限跟随，也不能悄悄跳过。
12. 硬性约束：版本激活原子切换全部映射，解析结果不缓存跨版本，激活后立即按新版本解析；同一版本内同一来源唯一，通配规则让位精确规则；单链八跳是硬上限，成环与过长都返回明确结果；激活、停用与解析在同一临界区完成，导出快照不得看到半更新的规则表。

## 运行方式

在模块目录执行：

```bash
go test ./...
```
