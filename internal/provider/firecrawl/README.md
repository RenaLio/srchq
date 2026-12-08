# firecrawl

官方文档：

- v2 介绍：https://docs.firecrawl.dev/api-reference/v2-introduction.md
- 索引：https://docs.firecrawl.dev/llms.txt
- 认证与 keyless：https://docs.firecrawl.dev/authentication.md
- 限流：https://docs.firecrawl.dev/rate-limits.md
- Search：https://docs.firecrawl.dev/api-reference/endpoint/search.md
- 搜索过滤与计费：https://docs.firecrawl.dev/features/search.md
- Scrape：https://docs.firecrawl.dev/api-reference/endpoint/scrape.md
- Credit Usage：https://docs.firecrawl.dev/api-reference/endpoint/credit-usage.md

## 认证与配置

默认 `base_url = "https://api.firecrawl.dev"`，端点只从配置文件读取。
`FIRECRAWL_API_KEY` 优先于 `[providers.firecrawl].key`。
search/scrape 支持 keyless：不发送 Authorization。设置 key 后使用 Bearer，不在 key 失败时偷偷退到匿名通道。
keyless 有动态的每日 IP 请求数与 credits 限制，不硬编码免费次数；429/402 直接交给回退链，不自动重试。

## Search

- `POST /v2/search`，`sources: ["web"]`，`highlights: false`，query 最多 500 Unicode 字符。
- 不设置 scrapeOptions，避免普通搜索默认抓取所有结果而额外收费、变慢；需要正文时单独 fetch。
- count 映射 limit（API 1–100，当前 CLI 仍为 1–20）。
- lang 没有搜索语言参数，不拿 scrape location.languages 冒充搜索过滤，标记 unsupported。
- 日期用 tbs 自定义区间，日期转换为 MM/DD/YYYY；单边日期只传对应边界。
- includeDomains/excludeDomains 互斥：有包含域时只向上游传 includeDomains，排除在本地执行；其余情况传 excludeDomains。本地对两者均兜底按 hostname/子域匹配，排除优先。
- data.web 映射标题、URL、短 snippet 与长 summary；若上游附带 markdown 原样放 content，不生成不存在的分数或 favicon。
- --raw 保留选中结果原始条目。HTTP 成功之外仍检查 success/data。

## Fetch

- `POST /v2/scrape`，formats 为 markdown，onlyMainContent 为 true。
- 为兼容 keyless（batch scrape 需要 key），当前两种认证均使用 provider 内 3 worker 池逐 URL 抓取，不创建异步 batch 任务。
- 保留输入 URL（不被重定向地址替换），正文原样保留；--max-chars 仅在本地截断。
- PDF 走默认 PDF parser，按页计费；SupportsPDF 默认 true，可通过 supports_pdf 配置覆盖。
- metadata.totalPages 大于 numPages 时报告 truncated；源码 HTTP >=400、metadata.error、空正文或 success=false 均按该 URL 失败返回。
- 客户端超时 65 秒，上游 scrape 默认预算 60 秒；引擎整体 deadline 仍生效。search 仍受引擎每 provider 的 15 秒预算约束。

## Usage

- `GET /v2/team/credit-usage`，只在有 key 时调用；keyless 返回无数字说明。
- remainingCredits 原样映射 Remaining，unit 为 credits，plan_name 用 keyed（接口不提供套餐名称）。
- planCredits 不包含 coupon/pay-as-you-go，而 remainingCredits 可能包含额外额度，两者口径不同，因此不做 planCredits - remainingCredits 来伪造 Used 或百分比。
- 不使用历史用量 API拼接不一致的账期，不创建或修改账户。
