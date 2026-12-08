# parallel

官方文档：

- Search API：https://docs.parallel.ai/api-reference/search/web.md
- Extract API：https://docs.parallel.ai/api-reference/extract/extract.md
- 文档索引：https://docs.parallel.ai/llms.txt
- Search Quickstart：https://docs.parallel.ai/search/search-quickstart.md
- Extract Quickstart：https://docs.parallel.ai/extract/extract-quickstart.md
- Source Policy：https://docs.parallel.ai/search/source-policy.md
- Balance：https://docs.parallel.ai/service-api/balance/get-balance.md
- Usage：https://docs.parallel.ai/integrations/usage-api.md

## 认证与能力

Parallel Search/Extract 需要 `x-api-key`，配置 `PARALLEL_API_KEY` 或 `[providers.parallel].key`；无 key 时不发请求。
Search、Extract 都走 `https://api.parallel.ai/v1`，基础代码只从配置读取 `base_url`。
余额 API 使用 Account OAuth token 和不同的 Account API，不能用普通 Search API key；因此 usage 标记 unsupported。

## Search

- 请求必须有 `search_queries`；统一入口把 query 放入一个 keyword query，使用 `mode: fast`。objective 可选，不将同一 query 重复填入 objective，不额外调用模型改写查询。
- `max_results`、域名和日期过滤放在 `advanced_settings`，不是顶层。
- `site` / `exclude-site` 映射 Source Policy 的 include/exclude domains；after 映射 `after_date`；before 没有对应字段，标记 unsupported。
- 返回 `excerpts[]`，合并到 Summary，截取前 200 字符作为 Snippet；不编造 score/favicon/content。
- `--raw` 保留原始 result 条目。publish_date 解析为 RFC3339。

## Fetch

- `/v1/extract` 支持最多 20 个 URL；批量一次调用，`advanced_settings.full_content = true`。
- full_content 原样映射到 Page.Content，再按 `--max-chars` 本地截断；返回 Markdown。
- errors 数组按 URL 映射到对应 Page，成功和失败可以混合；保留输入 URL 顺序。
- 上游支持 PDF 的 Markdown 提取，SupportsPDF 默认 true，可通过 supports_pdf 关闭。
- `Metered()` 为 true，fetch 会占用远程 provider 尝试额度。
