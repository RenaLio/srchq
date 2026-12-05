---
name: srchq
description: Web search and page fetching via the srchq CLI (Tavily/Exa, keyless by default). Use for web research, current information, site-scoped or date-scoped search, and extracting clean page content by URL. Runs with zero configuration; adding API keys lifts rate limits.
---

# srchq — agent web toolbox

One binary, two research surfaces, zero setup. `search` finds pages; `fetch` reads
pages you already know. Output is JSON-first: pass `--json` whenever you parse.

## Command routing

| Task | Command |
| --- | --- |
| Web search (ranked results) | `srchq search "query"` |
| Read full content of known URLs | `srchq fetch <url> [url...]` |
| Check which providers are usable / at what tier | `srchq status` |
| Credit balance (tavily, needs key) | `srchq usage` |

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
- Filters are best-effort: a provider that cannot apply one still answers, and its
  run is tagged `"unsupported": ["lang", ...]`. Never re-run without the filter —
  check the tag instead.
- Dates are exact `YYYY-MM-DD`. Never write "today" or "last week" into the query;
  use `--after`/`--before` (or let the user's date be resolved first).
- `providers[].tier` says who answered (`keyed_basic`, `keyless`, …) — cite it when
  the user asks where data came from.

## fetch

```sh
srchq fetch https://example.com/a https://example.com/b --json
srchq fetch https://example.com --max-chars 4000 -o page.json
```

- Up to 20 URLs per call; each input URL yields exactly one `Page`.
- `ok: false` pages carry `error` (upstream 403/404, empty content, …). Retry a
  failed URL once at most; a URL that fails everywhere is dead, not slow.
- `content` is the full extracted text (markdown for tavily); `snippet` (≤200
  chars) is only for display. `truncated: true` means `--max-chars` cut it.

## Output conventions

- Default output is human text. `--json` prints the stable machine shape;
  `-o file` writes it to disk instead of stdout (stdout gets `Output saved to …`,
  a `.json` suffix implies `--json`).
- `providers[]` reports every attempt: `ok`, `latency_ms`, `tier`, `error`,
  `unsupported`. In fallback (order) mode the first `ok` run holds the results.
- `--explain` prints the per-provider attempt table in text mode.

## Exit codes

`0` ok · `2` bad input (flag validation) · `3` all providers failed (one retry may
clear a transient rate limit; do not loop) · `5` config problem.

## Configuration

Zero-config works: tavily and exa are keyless (free, rate-limited). Keys upgrade
quota — `TAVILY_API_KEY` / `EXA_API_KEY` env vars beat the config file
(`~/.config/srchq/config.toml`). `srchq status` shows the effective modes and
where keys come from without ever printing them. `--raw` on search adds each
provider's native result rows (`rawresults`) when you need fields the normalized
shape drops.
