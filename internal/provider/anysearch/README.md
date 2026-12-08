# anysearch

官方文档：

- 文档索引：https://www.anysearch.com/llms.txt
- Search API：https://www.anysearch.com/docs/api-endpoints/v1-search.md
- Extract API：https://www.anysearch.com/docs/api-endpoints/v1-extract.md
- 认证：https://www.anysearch.com/docs/auth.md
- 额度与限流：https://www.anysearch.com/docs/usage-and-rate-limits.md

本适配器接入 `POST https://api.anysearch.com/v1/search` 与 `POST /v1/extract`，
同一份 key/base_url 供 search 和 fetch 使用。

## 认证

- 无 key：不发送 Authorization，按 IP 使用匿名额度（20 次/天、5 QPS，UTC 00:00 重置）。
- 有 key：`Authorization: Bearer <key>`，配置 `ANYSEARCH_API_KEY` 或 `[providers.anysearch].key`。
- 无效 key 不降级为匿名模式。401/403、402 额度耗尽、429 限流按错误返回，交给 provider 回退链处理，不在适配器内重试。
- `base_url` 默认 `https://api.anysearch.com`，只从配置文件读取。

## 参数与结果

- `query` 原样发送，不指定 tag/params，使用通用搜索。
- `count` 映射 `max_results`，上游最大 10；请求超过 10 时只请求 10 条，不追加调用。
- `lang` 映射 `language`，仅语言偏好，不承诺严格语言过滤。
- 通用 Search API 不支持发布日期过滤，也没有文档保证站点操作符有效；`after`、`before`、`site`、`exclude-site` 标记为 unsupported，不往 query 塞未经确认的语法。
- 固定 `format: markdown`；外层仍是 JSON，从 `data.results` 读取条目。
- `snippet` 缩短到 200 字符用于显示，完整 snippet 保留为 `summary`；`content` 不截断、不去空白。
- `published_at` 只有能够解析的绝对时间才转换为 RFC3339；相对时间不猜测，date 留空，原文可通过 `--raw` 查看。
- `--raw` 保留 `data.results` 的原始条目。没有 score/favicon 时不编造。
- 检查 HTTP 状态与业务 `code`，并保留 request_id 便于诊断。
- 官方索引及完整文档未列出公开 usage/balance API，只说明在控制台查看额度；不调用未公开的控制台私有接口，usage 输出 unsupported。

## Fetch

- `/v1/extract` 仅接受一个 `url` 字段，不发送 format/max_chars 等额外字段。
- 多 URL 由 provider 内的 3 worker 并发池处理，每 200ms 放行一个请求，以适配匿名 5 QPS 上限；该节流仅覆盖单次 Fetch 调用，不是跨进程限流器。
- 单 URL 错误写到对应 Page，保留输入顺序，不让一个失败覆盖整批。
- 不支持 PDF，`SupportsPDF()` 为 false；keyless 仍消耗远程额度，`Metered()` 为 true。
- 上游不返回格式标记，也不能指定输出格式，保守使用 `format: text`，不冒充 Markdown。
- 上游最多返回 50,000 Unicode 字符；检测截断标记或达到上限时保守设置 truncated，本地 --max-chars 再次截断也设置该字段。上游可能为保护 HTML 结构提前截断，没有字段能完全确认完整性。
- 客户端 35s 超时覆盖上游 30s 处理预算；引擎整体超时仍然优先。
