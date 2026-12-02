# batch55-go-app-content-10

## 题面

排版工位隔板上还贴着上周的术语对照表：一个词条刚从上线的二版改名为三版，旧文章里的链接却还指着二版地址；同一篇稿子里“网关”出现四次，四个位置都被链成了同一个词；更糟的是运营把某个词条停用后，老链接照样能点开，编辑只好逐篇手工删链接。这次要改的是模块 `gsb/batch55-go-app-content-10` 的文件 `content_glossary_linker.go`，包名 `task`，核心类型 `ContentGlossaryLinker`。它维护术语表、别名和正文链接记录，链接必须跟随当前生效版本。关键方法签名：
NewContentGlossaryLinker() *ContentGlossaryLinker
RegisterTerm(id, name string) (*TermEntry, error)
PublishTerm(id string, version int) (*TermEntry, error)
RenameTerm(id, newName string) (*TermEntry, error)
AddAlias(termID, alias string) error
DisableTerm(termID string) error
Render(contentID string, revision int, text string) (*RenderResult, error)
ResolveAlias(alias string) (*TermEntry, error)
Links(contentID string, revision int) []LinkRecord
Terms() []TermEntry
Snapshot() ([]byte, error)
Restore(data []byte) error

需要落实的口径：
1. 新登记词条为草稿一版，名称必填且编号不得重复；草稿不参与链接，重复登记返回 ErrInvalidTerm。
2. 发布只接受当前草稿版本，发布后转为生效，旧生效版本转被替代；版本不匹配返回 ErrVersionMismatch，未发布词条停用返回 ErrTermNotActive。
3. 每条内容每个词条只建立首个匹配链接，同一词条后续出现的位置保持纯文本，链接记录按正文起始偏移升序返回。
4. 同一位置出现多个候选时最长匹配优先，短词条不得抢占长词条的起始位置；被长词条覆盖的短词条在该位置不生成链接。
5. 链接记录带内容修订号、词条编号与词条版本号，不同修订互不覆盖；同一修订重复渲染的记录逐项一致，正文与起止偏移不变。
6. 别名全局唯一并绑定词条；重复登记到另一词条返回 ErrAliasConflict，原绑定保持；别名解析返回当前生效版本。
7. 改名生成新版本并保留旧名作为别名，旧别名与旧称呼都解析到当前生效版本，旧版本转被替代；改名不改变既有链接的正文修订。
8. 停用词条后不再为任何新内容建立链接；既有修订再次渲染时，该词条的链接记录抑制为纯文本，正文修订本身不改，抑制记录仍可查询。
9. 渲染结果保留原文、修订号与链接起止位置，起止按字节偏移计算；正文没有命中时返回空链接列表而不是错误，空正文同样返回确定结果。
10. 快照导出与恢复要保留词条、版本状态、别名表和每个修订的链接记录；恢复后重新渲染同一修订得到相同记录，损坏载荷返回 ErrInvalidInput 且现有内容不变。
11. 两个词条在同一位置等长重叠时，按登记顺序之外的稳定规则择一，不能随遍历顺序抖动。
12. 内容新修订沿用旧链接范围时只能作为候选参考，仍须按新修订正文重新校验位置，位置失效的旧链接不得直接复用。

硬约束：每条内容每个词条最多一条生效链接，最长匹配优先；别名全局唯一且绑定词条，停用词条只抑制链接、不改内容修订；同一修订重复渲染必须逐项一致，链接表与渲染在同一临界区读取；编号不存在、空别名或空词条名称返回明确错误且不改动已生效版本与链接记录；快照恢复要么全成要么全不成。

把同一词条四次出现、长短词条重叠、改名前后旧别名、停用前后两次渲染的记录并排贴出来；同一修订的起止偏移一旦漂移，就说明链接表还在按遍历顺序覆盖。

## 运行方式

```bash
go test ./...
```

模块路径 `gsb/batch55-go-app-content-10`，包名 `task`，源码文件 `content_glossary_linker.go`，测试位于 `tests/test_content_glossary_linker_test.go`。只使用标准库。
