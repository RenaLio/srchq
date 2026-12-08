# srchq

[English](#readme) | [中文](./README.zh-CN.md)

<a id="readme"></a>
**srchq** is a web toolbox for AI agents: one binary, one config, one fallback
chain for everything that touches the web — web search, page fetch, provider
credit checks, and an MCP server. Search and fetch work keyless out of the box.

## Features

- **`search`** — web search across Tavily, Exa, Keenable, DeepSeek, Brave, AnySearch, SearXNG, Firecrawl and Parallel behind one
  fallback chain, with language/date/site filters and multi-provider aggregate mode
- **`fetch`** — read up to 10 URLs in one call: clean markdown/text per page,
  per-URL error attribution, a readability pipeline, and a local fetcher as the
  last resort
- **`usage`** — credit/balance queries per provider (progress bars or balances)
- **`status`** — effective config and provider modes, no network
- **`config`** — config file management (`init` template, `path`)
- **`mcp`** — run srchq as a [Model Context Protocol](https://modelcontextprotocol.io)
  server over stdio, exposing `srchq_web_search` and `srchq_web_fetch` to any
  MCP client

Every result reports which provider answered and at what tier
(`keyless_basic`, `keyed`, …), so you can always tell where the data came from.

## Providers

| Provider | Search | Fetch | Keyless | Free tier |
| --- | --- | --- | --- | --- |
| Tavily | ✅ | ✅ | ✅ (fair-use) | 1,000 credits/month with key |
| Exa | ✅ | ✅ | ✅ (hosted MCP) | $10 credits with key |
| Keenable | ✅ | ✅ | ✅ (per-IP pool) | 100k requests/month with key |
| DeepSeek | ✅ | ✅ | ❌ keyed-only | 5 CNY / 1000 successful requests |
| Brave | ✅ | — | ❌ keyed-only | See [API plans](https://api-dashboard.search.brave.com/documentation/pricing) |
| AnySearch | ✅ | ✅ | ✅ (20 calls/day/IP) | 1,000 calls/day with a free account |
| Firecrawl | ✅ | ✅ | ✅ (IP-limited) | See [rate limits](https://docs.firecrawl.dev/rate-limits) |
| Parallel | ✅ | ✅ | ❌ keyed-only | Search/Extract API key required |
| SearXNG | ✅ | — | ✅ (configured instance) | Self-hosted; instance URL required |
| Local | — | ✅ | — | free (runs on your machine) |

Keyless channels work with zero configuration. DeepSeek, Brave and Parallel require API keys;
keys upgrade quota for the other remote providers.

## Install

Windows (Scoop):

```sh
scoop bucket add srchq https://github.com/RenaLio/srchq
scoop install srchq
```

Upgrade with `scoop update; scoop update srchq`. The release workflow updates the
bucket manifest and publishes SHA256 checksums automatically for each stable
release; no manual version or hash edits are needed.

Go (any platform, Go 1.27+):

```sh
go install github.com/RenaLio/srchq/cmd/srchq@latest
```

Prebuilt archives for macOS / Linux / Windows (amd64 + arm64) are attached to
each [GitHub Release](https://github.com/RenaLio/srchq/releases).

Or build from source:

```sh
git clone https://github.com/RenaLio/srchq && cd srchq
go build -o srchq ./cmd/srchq
```

## Quick start

No API key needed — the keyless channels answer out of the box:

```sh
srchq search "golang error handling"
srchq fetch https://example.com
srchq status        # which providers are usable, and how
```

Add keys to upgrade quota (env vars beat the config file):

```sh
export TAVILY_API_KEY=tvly-xxx       # tavily / exa / keenable / deepseek / brave / anysearch
srchq config init                    # or edit ~/.config/srchq/config.toml
```

## search

```sh
srchq search "golang error handling"                     # basics
srchq search "hono routing" -n 5 --json                  # 5 results, JSON
srchq search "hono routing" --site hono.dev --after 2025-01-01
srchq search "query" --lang zh --exclude-site medium.com
srchq search "query" --aggregate all --json              # parallel multi-provider
srchq search "query" -p exa                              # pin one provider
```

- Filters are best-effort: a provider that cannot apply one still answers, and
  its run is tagged `"unsupported": ["lang", ...]`.
- Dates are exact `YYYY-MM-DD`; `--site`/`--exclude-site` are hard filters.
- `--aggregate all|N|name,name` runs providers in parallel and returns
  per-provider sections (never merged).

SearXNG is search-only and requires an instance with JSON output enabled:

```toml
[providers.searxng]
base_url = "http://localhost:8080"
```

Use `srchq search "query" -p searxng --json`. No public instance is selected by
default. Enable `search.formats: [html, json]` in the instance's `settings.yml`.
The adapter reads the first result page and limits returned rows locally; exact
date ranges are unsupported. Site filters are enforced locally, so fewer results
may be returned. Language support depends on the configured upstream engines.

## fetch

```sh
srchq fetch https://example.com/a https://example.com/b --json
srchq fetch https://example.com --max-chars 4000 -o .srchq/page.json
```

- Up to 10 URLs per call; each input URL yields exactly one `Page`.
- Failed URLs carry `ok: false` with an `error`; the rest still succeed.
- AnySearch supports keyless fetch through a paced single-URL API, but not PDFs.
  Its upstream content limit is 50,000 characters, even without `--max-chars`.
- `-o` writes the full payload to disk (a `.gitignore` is dropped into newly
  created output directories).

## MCP server

Register srchq as a stdio MCP server and expose `srchq_web_search` /
`srchq_web_fetch` to any MCP client:

```sh
claude mcp add srchq -- srchq mcp
```

```json
{ "mcpServers": { "srchq": { "command": "srchq", "args": ["mcp"] } } }
```

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | ok |
| 2 | bad input (flag validation) |
| 3 | all providers failed (one retry may clear a transient rate limit) |
| 4 | upstream failure (usage queries) |
| 5 | config problem |
| 6 | partial fetch failure — the full payload is still printed |

## Configuration

Config lives at `~/.config/srchq/config.toml` (see
[config.toml.example](./config.toml.example) for every option with comments).
API keys can come from env vars (`TAVILY_API_KEY`, `EXA_API_KEY`,
`KEENABLE_API_KEY`, `DEEPSEEK_API_KEY`, `BRAVE_API_KEY`, `ANYSEARCH_API_KEY`, `FIRECRAWL_API_KEY`, `PARALLEL_API_KEY`) which beat the config file; endpoint
URLs live only in the config file. `srchq status` shows the effective modes
without ever printing keys.

## License

MIT
