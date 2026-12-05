# keenable（fetch 适配器）

Keenable Fetch 的 fetch 适配器。上游按页计费但一次调用算一次请求，
单页失败不影响整次调用（200 + per-URL error）。

两条通道：

- **keyed**：`POST /v1/fetch`（`X-API-Key` 头，≤20 URL/次）
- **keyless**：`POST /v1/fetch/public`（免费，per-IP 共享池，≤10 URL/次，
  必须带 `X-Keenable-Title: srchq` 应用标识头）

官方文档地址：

- Fetch API：https://docs.keenable.ai/api-reference/fetch-post
- 认证（含 device login 取 key）：https://docs.keenable.ai/authentication

Markdown 版：

- Fetch API：https://docs.keenable.ai/api-reference/fetch-post.md
- 文档索引：https://docs.keenable.ai/llms.txt

## 行为映射

| srchq 语义 | Keenable 行为 |
| --- | --- |
| `--max-chars N` | `content.max_chars = N`（>0 时发送；0 不发，上游默认 50k/页并自带 truncated 标记） |
| per-URL 失败 | `results[i].error.{code,message}` 直接映射为 `ok: false, error: code`（如 `page_not_found`、`target_paywalled`、`public_domain_requires_api_key`） |
| `SupportsPDF` | 默认 true（上游文档：PDFs 以 markdown 返回）；`supports_pdf` 配置可覆盖 |
| Page.URL | 保持调用方传入的 URL（响应里的 url 可能是重定向后的最终地址，用于溯源但不用于匹配） |

## 注意事项

- 上游缺省优先返回**索引副本**，无副本或页面多变时 live 抓取——同一 URL
  两次调用可能得到不同版本
- 每页 50,000 字符上游硬上限（未发 max_chars 时）
- keyless 与 keyed 的错误码不同：keyless 对部分站点直接
  `public_domain_requires_api_key`，无 key 重试无用
- fetch 一次调用（任意 URL 数）算 1 次限流请求，但按页计费
