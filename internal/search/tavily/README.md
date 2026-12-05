# tavily（search 适配器）

Tavily Search 的 search 适配器。官方文档地址：

- Search 端点：https://docs.tavily.com/documentation/api-reference/endpoint/search
- Keyless：https://docs.tavily.com/documentation/keyless

Markdown 版：

- Search 端点：https://docs.tavily.com/documentation/api-reference/endpoint/search.md
- Keyless：https://docs.tavily.com/documentation/keyless.md

文档索引：

- https://docs.tavily.com/llms.txt

## 参数映射

| CLI 过滤器 | Tavily 参数 |
| --- | --- |
| `--lang zh` | `language: "zh"` + `filter_by_language: true`（严格过滤） |
| `--after` / `--before` | `start_date` / `end_date` + `filter_by_published_date: true`（严格过滤，无日期结果剔除） |
| `--site` | `include_domains`（默认 `restrict` 模式，硬过滤） |
| `--exclude-site` | `exclude_domains` |

日期与语言都采用严格模式：调用方给了明确窗口/语言，混入不匹配的结果反而有害。
