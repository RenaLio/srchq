---
name: srchq
description: |
  Use this skill whenever a task needs the web: searching for information, checking current facts or news, scoping a search to a site or date range, or reading the full content of known URLs. Runs on the srchq CLI — nine search providers (Tavily, Exa, Keenable, DeepSeek, Brave, AnySearch, SearXNG, Firecrawl, Parallel) behind one fallback chain; search and fetch work keyless out of the box.
allowed-tools: Bash(srchq *)
---

# srchq — agent web toolbox

One binary, two research surfaces, zero setup. `search` finds pages; `fetch` reads
pages you already know. Nine search providers (Tavily, Exa, Keenable, DeepSeek,
Brave, AnySearch, SearXNG, Firecrawl, Parallel) sit behind one fallback chain; Brave and SearXNG are search-only; Parallel requires a key for search/fetch.
A local readability fetcher is the last
resort. Output is JSON-first: pass `--json` whenever you parse.

## Command routing

| You have | You need | Use |
| --- | --- | --- |
| A question or topic | Ranked results | `srchq search "query"` |
| URLs | Their full content | `srchq fetch <url> [url...]` |
| Uncertainty about setup | What is usable right now | `srchq status` |
| A tavily key | Credit headroom | `srchq usage` |

## search

```sh
srchq search "golang error handling"                     # basics
srchq search "hono routing" -n 5 --json                  # 5 results, JSON
srchq search "hono routing" --site hono.dev --after 2025-01-01
srchq search "query" --lang zh --exclude-site medium.com
srchq search "query" --aggregate all --json              # parallel multi-provider
srchq search "query" -p tavily                           # pin one provider
```

- `-n/--count` per provider, 1–20 (default 10). `--aggregate all|N|name,name` runs
  providers in parallel and returns per-provider sections (never merged).
- `-p` pins one search provider: `tavily | exa | keenable | deepseek | brave | anysearch | searxng | firecrawl | parallel`.
  Fetch uses `tavily | exa | keenable | deepseek | anysearch | firecrawl | parallel | local` (Brave and SearXNG are search-only).
- Firecrawl supports keyless search/fetch with IP-based limits. Search does not
  scrape every result by default; fetch returns Markdown and supports PDF parsing.
  Search language is unsupported and reported as such.
- Parallel requires `PARALLEL_API_KEY` for search/fetch; its Account API balance and
  usage endpoints require a separate OAuth token, so `usage` reports unsupported.
  `search_queries` is required upstream; srchq sends the query as one keyword query.
- SearXNG requires `[providers.searxng].base_url` and JSON output enabled on the
  instance. First page only; count is a local cap. Exact dates are unsupported,
  site filters run locally, and language support depends on upstream engines.
- AnySearch returns at most 10 results even when count is higher; language is a
  preference. Date and site filters are unsupported and reported as such.
- Filters are best-effort: a provider that cannot apply one still answers, and its
  run is tagged `"unsupported": ["lang", ...]`. Never re-run without the filter —
  check the tag instead.
- Dates are exact `YYYY-MM-DD`. Never write "today" or "last week" into the query;
  use `--after`/`--before` (or resolve the user's date first).
- `providers[].tier` says who answered (`keyed_basic`, `keyless`, …) — cite it when
  the user asks where data came from.

**Write queries for a search engine.** Use the names and terms you expect to find
on the page, not the user's whole request. Split a multi-part question into one
focused search per part, and issue those searches together in one turn — separate
Bash calls, one `srchq` command each. Avoid `&`, `$()` and loops: they trigger
permission prompts.

**Narrow before you widen.** `--site` and `--exclude-site` are hard filters — if a
scoped search misses, drop the scope and search again rather than inflating
`-n`. Use `--after`/`--before` for recent events or a stated period.

**Keep large results on disk.** Save bulky output with
`-o .srchq/<name>.json` (a `.json` suffix implies JSON) and read back only the
parts you need with `head`, `grep` or `python3`. Don't retype results into files
yourself — the file from `-o` is the original payload.

## fetch

```sh
srchq fetch https://example.com/a https://example.com/b --json
srchq fetch https://example.com --max-chars 4000 -o .srchq/page.json
```

- Up to 10 URLs per call; each input URL yields exactly one `Page`.
- `-p` pins one provider: `tavily | exa | keenable | deepseek | anysearch | firecrawl | parallel | local`.
- AnySearch fetch has an upstream 50,000-character limit and does not support PDF;
  `format: text` is conservative because upstream supplies no format field.
- Extract only the results worth reading — snippets answer most facts.
- `ok: false` pages carry `error` (upstream 403/404, empty content, …). Retry a
  failed URL once at most; a URL that fails everywhere is dead, not slow.
- `content` is the full extracted text; `snippet` (≤200 chars) is display-only.
  `truncated: true` means `--max-chars` cut it.

## When to stop

- Stop once two independent sources agree on a fact.
- For releases, official figures, and decisions by a named body, confirm on the
  official domain; a secondary site is not enough.
- Before answering, close any gap your draft would fill from memory: one targeted
  search or one `fetch` of the page you already have.

## Output conventions

- Default output is human text. `--json` prints the stable machine shape;
  `-o file` writes it to disk instead of stdout (stdout gets `Output saved to …`).
- `providers[]` reports providers reached during the request: `ok`, `latency_ms`,
  `tier`, `error`, `unsupported`. In fallback (order) mode the first `ok` run holds
  the results; later providers are omitted. A reached provider without a key is
  reported as `attempted: false` with `error: "not configured"`.
- `--explain` prints the per-provider attempt table in text mode. `--raw` adds
  each provider's native result rows (`rawresults`) when you need fields the
  normalized shape drops.

## Exit codes

`0` ok · `2` bad input (flag validation) · `3` all providers failed (one retry may
clear a transient rate limit; do not loop) · `4` upstream failure (usage queries) ·
`5` config problem · `6` partial fetch failure — some URLs failed but the full
payload is still printed; check each Page's `ok`/`error` before retrying.

## Configuration

Zero-config works: tavily, exa, keenable, anysearch and firecrawl answer keyless (free, rate-limited;
AnySearch allows 20 calls/day/IP, resetting at 00:00 UTC;
keenable shares a per-IP hourly pool). Keys upgrade quota — `TAVILY_API_KEY` /
`EXA_API_KEY` / `KEENABLE_API_KEY` / `DEEPSEEK_API_KEY` / `BRAVE_API_KEY` / `ANYSEARCH_API_KEY` / `FIRECRAWL_API_KEY` / `PARALLEL_API_KEY` env vars beat the config
file (`~/.config/srchq/config.toml`). DeepSeek, Brave and Parallel require keys; without a key,
no request is sent. Endpoint URLs live only in the config file (`base_url` /
`mcp_url`) — there are no env overrides for them. `srchq status` shows the
effective modes and where keys come from without ever printing them.
