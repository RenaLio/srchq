# searxng

官方文档与协议参考：

- Search API：https://docs.searxng.org/dev/search_api.html
- 搜索语法：https://docs.searxng.org/user/search-syntax.html
- JSON 输出配置：https://docs.searxng.org/admin/settings/settings_search.html
- JSON 响应生成：https://github.com/searxng/searxng/blob/master/searx/webutils.py

## 配置

```toml
[providers.searxng]
base_url = "http://localhost:8080"
```

无默认公共实例，不自动探测本机服务。需要自己部署或明确选择允许 API 调用的实例。
base_url 只从配置文件读取，可包含部署子路径，不能包含凭据、查询参数或 fragment。
未配置时 Configured 为 false，不发请求；无统一 API key 机制，不实现反向代理专用认证。

实例的 settings.yml 必须开启 JSON：

```yaml
search:
  formats:
    - html
    - json
```

未启用格式可能返回 403；公共实例还可能限制访问或要求验证码，不能保证可用。

## 协议和映射

- 仅 search：`GET <base_url>/search?q=...&format=json&categories=general&pageno=1`。
- 请求语言映射 language；实际效果取决于实例配置和上游引擎。
- API 没有统一 count 参数：取第一页，在本地过滤后保留最多 count 条，不为补足结果自动翻页。
- after/before 不支持：time_range 只有 day/month/year，不能等价代替精确日期区间，标记 unsupported。
- site/exclude-site 使用本地 URL hostname 精确/子域名匹配，不依赖上游是否理解 site:；排除优先，多包含域名为 OR，可能过滤到零条。
- 结果 content 是搜索摘录，不是网页正文：完整放 summary，短 snippet 限制 200 字符；不填充统一 Result.content。
- score 原样保留，不归一化；publishedDate 可解析的绝对时间转换 RFC3339，无时区日期按 UTC。
- 未保证可用的 favicon 不生成；--raw 保留被选中结果的原始 JSON 条目及引擎信息。
- HTTP 200 下的 error 字段仍当失败；无结果且存在 unresponsive_engines 时作为失败触发 provider fallback。有结果时允许上游部分失败。
- 不接入 fetch；没有标准计费余额 API，usage 返回 unsupported。
