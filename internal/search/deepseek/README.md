# deepseek（search 适配器）

DeepSeek Tools API 的 search 适配器。**仅 keyed**：上游无 keyless/匿名通道，
无 key 时该 provider 被 `Configured()=false` 跳过（不会真连）。

- **keyed**：`POST /v1/tools/search`（`Authorization: Bearer <key>`）
- 计费：5 元 / 1000 次成功请求（失败/无结果不计费）；限流账号级 100 QPS

官方文档地址：

- Search API：https://api-docs.deepseek.com/zh-cn/api/search
- 搜索语法（query 操作符）：https://api-docs.deepseek.com/zh-cn/guides/search
- 定价：https://api-docs.deepseek.com/zh-cn/quick_start/pricing

Markdown 版：

- Search API：https://api-docs.deepseek.com/zh-cn/api/search.md
- 指南：https://api-docs.deepseek.com/zh-cn/guides/search.md

## 参数映射

| CLI 过滤器 | Deepseek 表达 |
| --- | --- |
| `--lang` | query 追加 `lang:zh,en` |
| `--after` / `--before` | query 追加 `after:YYYY-MM-DD` / `before:...`（上游支持年份粒度） |
| `--site` | query 追加 `site:host`（多站各一个操作符） |
| `--exclude-site` | query 追加 `-site:host` |
| `need_content` | 恒为 true（search 阶段即返回正文到 `content` 字段） |

## 注意事项

- **query 128 字符硬上限（含操作符）**：适配层的预算策略——操作符是用户
  显式要求的硬过滤，优先于 query 文本：query 先被截断腾出空间；只有操作符
  本身放不下时才从尾部丢弃（极端场景下部分过滤器会被静默丢弃）
- **`rerank_score` 不做归一化**：上游 0~3 标度（≥1.5 优质），原样透传到
  `score` 字段，与其他 provider 的 0~1 分不可直接比较
- 无发布日期的页面其 `date` 为 null（隐藏）；日期过滤对无日期页面的行为
  上游文档未说明
- `authority`（权威度）字段上游有但我们接口无对应字段，丢弃
- 402 = 余额不足（按次付费很快耗尽），错误透传，不可重试
