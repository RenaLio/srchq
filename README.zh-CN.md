# srchq

[English](./README.md) | [中文](#srchq)

**srchq** 是一个面向 AI agent 的网络工具箱：一个二进制、一份配置、一条降级
链，覆盖所有需要触碰网络的场景——网页搜索、页面抓取、provider 额度查询、
MCP server；search 和 fetch 均有 keyless 通道，开箱即用。

## 功能

- **`search`** —— 在 Tavily、Exa、Keenable、DeepSeek、Brave、AnySearch、SearXNG、Firecrawl、Parallel 之间做回退链搜索，
  支持语言/日期/站点过滤器与多 provider 并行聚合模式
- **`fetch`** —— 一次抓取最多 10 个 URL：每页干净的 markdown/文本、逐 URL
  错误归因、readability 主内容管线，local 直接抓取作为最终兜底
- **`usage`** —— 各 provider 的额度/余额查询（进度条或余额展示）
- **`status`** —— 查看生效配置与各 provider 通道状态，不发起网络请求
- **`config`** —— 配置文件管理（`init` 模板、`path` 定位）
- **`mcp`** —— 以 [Model Context Protocol](https://modelcontextprotocol.io)
  stdio server 运行，向任意 MCP 客户端暴露 `srchq_web_search` 与
  `srchq_web_fetch` 工具

每个结果都标注回答的 provider 与 tier（`keyless_basic`、`keyed`……），
数据来源永远可追溯。

## Provider 阵容

| Provider | Search | Fetch | Keyless | 免费额度 |
| --- | --- | --- | --- | --- |
| Tavily | ✅ | ✅ | ✅（fair-use） | 有 key 1,000 credits/月 |
| Exa | ✅ | ✅ | ✅（托管 MCP） | 有 key $10 credits |
| Keenable | ✅ | ✅ | ✅（per-IP 共享池） | 有 key 100k 请求/月 |
| DeepSeek | ✅ | ✅ | ❌ 仅 keyed | 5 元 / 1000 次成功请求 |
| Brave | ✅ | — | ❌ 仅 keyed | 见 [API 套餐](https://api-dashboard.search.brave.com/documentation/pricing) |
| AnySearch | ✅ | ✅ | ✅（每 IP 每天 20 次） | 免费账号每天 1,000 次 |
| Firecrawl | ✅ | ✅ | ✅（按 IP 限流） | 见[官方限制](https://docs.firecrawl.dev/rate-limits) |
| Parallel | ✅ | ✅ | ❌ 仅 keyed | Search/Extract 需要 API key |
| SearXNG | ✅ | — | ✅（配置实例后） | 自托管；需指定实例地址 |
| Local | — | ✅ | — | 免费（跑在本机） |

keyless 通道零配置可用；DeepSeek、Brave、Parallel 必须配置 key，其余远程 provider 的 key 用于升级额度。

## 安装

Windows（Scoop）：

```sh
scoop bucket add srchq https://github.com/RenaLio/srchq
scoop install srchq
```

升级时运行 `scoop update; scoop update srchq`。每次发布稳定版时，发布流程会
自动更新 bucket manifest 并发布 SHA256 校验文件，无需手动维护版本和 hash。

Go（任意平台，Go 1.27+）：

```sh
go install github.com/RenaLio/srchq/cmd/srchq@latest
```

macOS / Linux / Windows（amd64 + arm64）的预编译压缩包见每个
[GitHub Release](https://github.com/RenaLio/srchq/releases)。

或从源码构建：

```sh
git clone https://github.com/RenaLio/srchq && cd srchq
go build -o srchq ./cmd/srchq
```

## 快速开始

不需要任何 API key——keyless 通道开箱即用：

```sh
srchq search "golang error handling"
srchq fetch https://example.com
srchq status        # 哪些 provider 可用、以何种通道
```

配 key 升级额度（环境变量优先于配置文件）：

```sh
export TAVILY_API_KEY=tvly-xxx       # tavily / exa / keenable / deepseek / brave / anysearch
srchq config init                    # 或直接编辑 ~/.config/srchq/config.toml
```

## search 示例

```sh
srchq search "golang error handling"                     # 基础
srchq search "hono routing" -n 5 --json                  # 5 条结果，JSON 输出
srchq search "hono routing" --site hono.dev --after 2025-01-01
srchq search "query" --lang zh --exclude-site medium.com
srchq search "query" --aggregate all --json              # 多 provider 并行
srchq search "query" -p exa                              # 固定单 provider
```

- 过滤器是尽力而为：无法应用某过滤器的 provider 仍会回答，其结果带
  `"unsupported": ["lang", ...]` 标注——看标注，不要去掉过滤器重试
- 日期必须精确 `YYYY-MM-DD`；`--site`/`--exclude-site` 是硬过滤
- `--aggregate all|N|name,name` 并行调用多 provider，按家分节返回（不合并）

SearXNG 仅支持 search，需指定开启 JSON 输出的实例：

```toml
[providers.searxng]
base_url = "http://localhost:8080"
```

使用 `srchq search "query" -p searxng --json`。不会默认选择公共实例。
实例 `settings.yml` 需启用 `search.formats: [html, json]`。
适配器只读取第一页并在本地限制条数；精确日期范围标记为 unsupported。
站点过滤在本地执行，可能导致返回不足 count；语言支持取决于实例的上游引擎。

## fetch 示例

```sh
srchq fetch https://example.com/a https://example.com/b --json
srchq fetch https://example.com --max-chars 4000 -o .srchq/page.json
```

- 单次最多 10 个 URL；每个输入 URL 恰好返回一个 `Page`
- 失败的 URL 带 `ok: false` 和 `error`，其余照常成功
- AnySearch 支持 keyless fetch，由 provider 内限速池逐 URL 请求，不支持 PDF；
  即使不设置 `--max-chars`，上游内容仍最多 50,000 字符
- `-o` 把完整载荷落盘（新建输出目录时自动放一个 `.gitignore`）

## MCP server

把 srchq 注册为 stdio MCP server，向任意 MCP 客户端暴露
`srchq_web_search` / `srchq_web_fetch`：

```sh
claude mcp add srchq -- srchq mcp
```

```json
{ "mcpServers": { "srchq": { "command": "srchq", "args": ["mcp"] } } }
```

## 退出码

| 码 | 含义 |
| --- | --- |
| 0 | 成功 |
| 2 | 输入错误（参数校验） |
| 3 | 所有 provider 失败（可重试一次，不要循环重试） |
| 4 | 上游失败（usage 查询） |
| 5 | 配置问题 |
| 6 | fetch 部分失败——完整载荷仍会输出，按 Page 的 `ok`/`error` 处理 |

## 配置

配置文件位于 `~/.config/srchq/config.toml`（每个选项的说明见
[config.toml.example](./config.toml.example)）。API key 可来自环境变量
（`TAVILY_API_KEY`、`EXA_API_KEY`、`KEENABLE_API_KEY`、`DEEPSEEK_API_KEY`、`BRAVE_API_KEY`、`ANYSEARCH_API_KEY`、`FIRECRAWL_API_KEY`、`PARALLEL_API_KEY`），
优先于配置文件；端点 URL 只在配置文件中设置。`srchq status` 查看生效通道，
绝不打印 key。

## 许可

MIT
