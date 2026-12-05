# deepseek（fetch 适配器）

DeepSeek Tools API 的 fetch 适配器。**仅 keyed**：上游无 keyless/匿名通道，
无 key 时该 provider 被 `Configured()=false` 跳过。

- **keyed**：`POST /v1/tools/fetch`（`Authorization: Bearer <key>`）
- 计费：5 元 / 1000 次成功请求；限流账号级 25 QPS + 未公开的域名级 QPS

官方文档地址：

- Fetch API：https://api-docs.deepseek.com/zh-cn/api/fetch
- 错误码：https://api-docs.deepseek.com/zh-cn/guides/search（鉴权/错误/计费同页）

Markdown 版：

- Fetch API：https://api-docs.deepseek.com/zh-cn/api/fetch.md

## 行为映射

| srchq 语义 | Deepseek 行为 |
| --- | --- |
| 批量 | 上游单 URL——适配器内部逐个调用，按调用方顺序返回 |
| `--max-chars N` | 客户端截断（上游无截断参数，`truncated` 自行置位） |
| per-URL 失败 | 404/403/422 等是**业务失败**（如 `page_not_found`），映射为该页 `ok: false`，不影响其他 URL |
| `SupportsPDF` | false（PDF 走上游单独的文件解析产品） |
| 同域限速 | 同一 host 的请求间隔 ≥150ms（域名级 QPS 上限未知，防 429）；不同 host 不互相等待 |

## 注意事项

- 402 = 余额不足：错误以 `insufficient_credits` 透传，不可重试
- 429 无 Retry-After 说明——不做自动退避，交给回退链下一家
- 返回正文长度上游无上限说明——`--max-chars` 建议对大页面显式设置
