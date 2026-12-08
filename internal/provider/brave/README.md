# brave

- Web Search API：https://api-dashboard.search.brave.com/api-reference/web/search/get
- Web Search API（Markdown）：https://api-dashboard.search.brave.com/api-reference/web/search/get/index.html.md
- 文档索引：https://api-dashboard.search.brave.com/llms.txt
- Web Search 指南：https://api-dashboard.search.brave.com/documentation/services/web-search
- 搜索操作符：https://api-dashboard.search.brave.com/documentation/resources/search-operators
- 套餐与额度：https://api-dashboard.search.brave.com/documentation/pricing

仅支持 search，需配置 `BRAVE_API_KEY` 或 `[providers.brave].key`；无 keyless 通道。
端点为 `GET https://api.search.brave.com/res/v1/web/search`，认证头为 `X-Subscription-Token`。

- `count`：1–20。
- `lang`：映射到 `search_lang`，`zh` 转为 `zh-hans`，`zh-TW` / `zh-HK` 转为 `zh-hant`。
- `site`：单站使用 `site:`，多站通过 `OR` 组合；`exclude-site` 使用 `-site:`。
- `after` / `before`：使用 `freshness=YYYY-MM-DDtoYYYY-MM-DD`；只有 after 时上界为当前 UTC 日期，只有 before 时下界为 1970-01-01。
- 日期是页面发布时间或修改时间，不保证仅为首次发布日期；搜索操作符属于上游实验能力。
- 查询含生成的站点操作符最多 600 个 Unicode 字符、75 个空白分隔词；超限会返回明确错误，由 fallback 尝试下一家，不静默截断查询。
- `description` 映射到短 `snippet`；description 和 `extra_snippets` 合并为长 `summary`。
- `page_age` 映射到 `date`，`meta_url.favicon` 映射到 `favicon`。
- Web Search 不提供正文或相关性分数，因此不填充 `content` / `score`；`--raw` 保留 `web.results` 原始条目。
- usage 目前不实现余额查询，需在 Brave API 控制台查看。
