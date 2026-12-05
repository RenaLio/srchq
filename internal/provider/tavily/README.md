# tavily

Tavily 的 srchq 适配器：同一份认证与连接配置服务两个领域。

- `search.go`：`search.Provider` 实现，`POST /search`
- `fetch.go`：`fetch.Provider` 实现，`POST /extract`

两条通道（两域共用同一判定逻辑）：

- **keyed**：`Authorization: Bearer <key>`
- **keyless**：`X-Tavily-Access-Mode: keyless`（fair-use 限流）

官方文档地址：

- Search 端点：https://docs.tavily.com/documentation/api-reference/endpoint/search
- Extract 端点：https://docs.tavily.com/documentation/api-reference/endpoint/extract
- Usage 端点（额度查询）：https://docs.tavily.com/documentation/api-reference/endpoint/usage
- Keyless：https://docs.tavily.com/documentation/keyless

Markdown 版：

- Search 端点：https://docs.tavily.com/documentation/api-reference/endpoint/search.md
- Extract 端点：https://docs.tavily.com/documentation/api-reference/endpoint/extract.md
- Usage 端点：https://docs.tavily.com/documentation/api-reference/endpoint/usage.md
- Keyless：https://docs.tavily.com/documentation/keyless.md

文档索引：

- https://docs.tavily.com/llms.txt

## 参数映射（search）

| CLI 过滤器 | Tavily 参数 |
| --- | --- |
| `--lang zh` | `language: "zh"` + `filter_by_language: true`（严格过滤） |
| `--after` / `--before` | `start_date` / `end_date` + `filter_by_published_date: true`（严格过滤，无日期结果剔除） |
| `--site` | `include_domains`（默认 `restrict` 模式，硬过滤） |
| `--exclude-site` | `exclude_domains` |

日期与语言都采用严格模式：调用方给了明确窗口/语言，混入不匹配的结果反而有害。

## 注意事项（fetch）

- tavily extract 对 PDF 会把二进制垃圾标成成功（实测），所以
  `SupportsPDF()` 默认 false，可用 config `supports_pdf` 开启
- tier 形态：`keyless_basic` / `keyed_basic` / `keyed_advanced`
  （search 用 search_depth，fetch 用 extract_depth）
