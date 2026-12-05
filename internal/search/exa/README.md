# exa（search 适配器）

Exa Search 的 search 适配器，两条通道：

- **keyed**：REST API `/search`（`x-api-key` 头，也接受 `Authorization: Bearer`）
- **keyless**：托管 MCP 服务器的 `web_search_advanced_exa` 工具（匿名、限流；
  REST 无 keyless，仅 MCP 通道支持）。该工具镜像 REST 的域名/日期过滤器，
  返回结构化 JSON，需要 MCP URL 带
  `?tools=web_search_exa,web_fetch_exa,web_search_advanced_exa` 参数
  （默认值已含；显式 tools 列表会替换默认工具集，自定义 mcp_url 时务必带上）

官方文档地址：

- Search API（keyed）：https://docs.exa.ai/reference/search
- Exa MCP（含 keyless 说明）：https://docs.exa.ai/reference/exa-mcp
- OpenAPI 规格（请求/响应 schema 的 source of truth）：https://exa.ai/docs/exa-spec.yaml

Markdown 版：

- Search API：https://docs.exa.ai/reference/search.md
- Exa MCP：https://docs.exa.ai/reference/exa-mcp.md

文档索引：

- https://exa.ai/docs/llms.txt

## 参数映射

keyed 通道（REST）：

| CLI 过滤器 | Exa 参数 |
| --- | --- |
| `--lang` | 不支持（结果标注 `unsupported: ["lang"]`，照常搜索） |
| `--after` | `startPublishedDate`（date-only 补 `T00:00:00Z`） |
| `--before` | `endPublishedDate`（date-only 补 `T23:59:59Z`，含当天） |
| `--site` | `includeDomains` |
| `--exclude-site` | `excludeDomains` |

keyless 通道（MCP `web_search_advanced_exa`）：同样支持域名与日期过滤器，
日期按工具 schema 传 `YYYY-MM-DD` 纯日期；`--lang` 不支持。
`enableHighlights: true` 固定开启（开启后页面全文默认省略，只取 highlights）。

注意事项：

- spec 要求 `startPublishedDate` / `endPublishedDate` 为 ISO 8601 date-time，
  纯日期字符串会被补齐时间部分；end 取当天 23:59:59，避免丢失末日的当天结果
- `contents.summary` 在现行 spec（v2.0.0）中是对象（`{query?, schema?}`），
  不是布尔；本适配器发 `summary: {}` 请求默认 LLM 摘要
- 不默认请求 `contents.text`（额度消耗高），`content` 字段留空
- keyless 通道要求 IPv4 直连 `https://mcp.exa.ai/mcp`：从 IPv6 或代理路径访问
  会返回 403，此时需配置 key 走 keyed 通道
- **字段差异（keyless 通道）**：MCP 上游不回传 `score` 和 `favicon`
  （实测 result 只有 id/url/title/publishedDate/highlights/image/author），
  keyless 结果这两个字段为空；keyed REST 通道两者都有。
  `score` 无法客户端补齐，`favicon` 如需可后续做域名推导兜底

