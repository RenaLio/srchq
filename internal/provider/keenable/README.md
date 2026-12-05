# keenable

Keenable 的 srchq 适配器：自建独立语义索引的 agent 搜索 API（不是聚合器），
keyless 为一等公民设计——专门的 public 端点 + 应用标识头。

- `search.go`：`search.Provider` 实现，`POST /v1/search[/public]`
- `fetch.go`：`fetch.Provider` 实现，`POST /v1/fetch[/public]`

两条通道（两域共用同一判定逻辑）：

- **keyed**：`X-API-Key` 头；免费 key 100k 请求/月
- **keyless**：`X-Keenable-Title: srchq` 应用标识头（缺失返回 400
  missing_app_title）；per-IP 共享池 1,000 次/小时（HTTP+MCP 共享）

官方文档地址：

- Search API：https://docs.keenable.ai/api-reference/search
- Fetch API：https://docs.keenable.ai/api-reference/fetch-post
- Billing API（余额查询）：https://docs.keenable.ai/api-reference/billing
- 认证（含 device login 取 key）：https://docs.keenable.ai/authentication
- 限流：https://docs.keenable.ai/rate-limits

Markdown 版：

- Search API：https://docs.keenable.ai/api-reference/search.md
- Fetch API：https://docs.keenable.ai/api-reference/fetch-post.md
- Billing API：https://docs.keenable.ai/api-reference/billing.md
- 文档索引：https://docs.keenable.ai/llms.txt

## 参数映射（search）

| CLI 过滤器 | Keenable 参数 |
| --- | --- |
| `--lang` | 不支持（结果标注 `unsupported: ["lang"]`，照常搜索） |
| `--after` / `--before` | `published_after` / `published_before`（RFC3339 full-date 原样传，`_before` 上游自动覆盖当天末尾） |
| `--site` 单站 | `site` 参数 |
| `--site` 多站 | query 追加 `site:a OR site:b` 操作符（上游文档推荐做法） |
| `--exclude-site` | `exclude_domains`（host 名单，支持公共后缀 `.gov`） |

## 注意事项

- **search 响应无 `score`、无 `favicon`**（上游不回传），这两个字段恒为空
- 设了日期窗口时，**无发布日期的页面会被上游丢弃**——结果数可能骤减，这是
  上游语义
- `snippet` 默认可达数千字符；本适配器截到 200 字（`snippet_max_length` 不发，
  保证 `--raw` 拿到的是上游原生长度）
- fetch 一次调用（任意 URL 数）算 1 次限流请求，但按页计费；失败页不计费；
  单页失败不影响整次调用（200 + per-URL error）
- keyless 请求会被上游记录并存储（query/URL/IP）——隐私敏感场景配 key 或避开
- 部分域名 keyless 下直接拒绝（429 `public_domain_requires_api_key`），无 key 重试无用
- fetch `SupportsPDF` 默认 true（上游文档：PDFs 以 markdown 返回）
