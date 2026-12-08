package main

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"

	"github.com/RenaLio/srchq/internal/config"
	"github.com/RenaLio/srchq/internal/fetch"
	"github.com/RenaLio/srchq/internal/search"
)

func newMCPCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Run srchq as an MCP server over stdio",
		Long: `Run srchq as a Model Context Protocol server on stdio, exposing
web search and page fetch as tools for MCP clients.

Register it with a client, e.g.:
  claude mcp add srchq -- srchq mcp
  {"mcpServers": {"srchq": {"command": "srchq", "args": ["mcp"]}}}

Tools:
  srchq_web_search  web search across the provider fallback chain
  srchq_web_fetch   read up to 10 pages as markdown/text

Config and keys come from the usual places (config file + key env vars);
the server inherits the environment of the client that launched it.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runMCP(cmd.Context(), cfg)
		},
	}
	return cmd
}

// webSearchArgs 的字段通过 jsonschema tag 生成 MCP input schema。
type webSearchArgs struct {
	Query       string `json:"query" jsonschema:"the search query; describe what to find"`
	Count       int    `json:"count,omitempty" jsonschema:"results per provider, 1-20 (default 10)"`
	Lang        string `json:"lang,omitempty" jsonschema:"language code to prefer, e.g. zh"`
	After       string `json:"after,omitempty" jsonschema:"only results published after YYYY-MM-DD"`
	Before      string `json:"before,omitempty" jsonschema:"only results published before YYYY-MM-DD"`
	Site        string `json:"site,omitempty" jsonschema:"comma-separated domains to include"`
	ExcludeSite string `json:"exclude_site,omitempty" jsonschema:"comma-separated domains to exclude"`
}

type webFetchArgs struct {
	URLs     []string `json:"urls" jsonschema:"1-10 http(s) URLs to read"`
	MaxChars int      `json:"max_chars,omitempty" jsonschema:"truncate each page to N characters"`
}

// buildMCPServer 构造 MCP server 并注册两个工具；provider 接线与 CLI
// 完全一致（同一批厂商实例、同一份 config/env）。
func buildMCPServer(cfg *config.Config) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "srchq",
		Title:   "srchq — agent web toolbox",
		Version: version,
	}, nil)

	tv, ex, ke, ds := newTavily(cfg), newExa(cfg), newKeenable(cfg), newDeepSeek(cfg)
	as, fc, pp := newAnySearch(cfg), newFirecrawl(cfg), newParallel(cfg)
	searchEng := search.New([]search.Provider{tv, ex, ke, ds, newBrave(cfg), as, newSearXNG(cfg), fc, pp})
	fetchEng := fetch.New([]fetch.Provider{tv, ex, ke, ds, as, fc, pp, newLocal(cfg)})
	fetchEng.MaxTryProviders = cfg.Engine.MaxTryFetchProviders

	searchTimeout := engineTimeout(cfg.Engine.SearchTimeout)
	fetchTimeout := engineTimeout(cfg.Engine.FetchTimeout)

	mcp.AddTool(server, &mcp.Tool{
		Name: "srchq_web_search",
		Description: "Web search across Tavily, Exa, Keenable, DeepSeek, Brave, AnySearch, Firecrawl, Parallel and configured SearXNG with a fallback chain. " +
			"Returns ranked results with title, url, snippet, date and the provider/tier that answered.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args webSearchArgs) (*mcp.CallToolResult, any, error) {
		if strings.TrimSpace(args.Query) == "" {
			return nil, nil, fmt.Errorf("query must not be empty")
		}
		count := args.Count
		if count == 0 {
			count = cfg.Defaults.SearchLimit
		}
		if count < 1 || count > 20 {
			return nil, nil, fmt.Errorf("count must be between 1 and 20")
		}
		if err := validateDate(args.After, "after"); err != nil {
			return nil, nil, err
		}
		if err := validateDate(args.Before, "before"); err != nil {
			return nil, nil, err
		}
		sites, err := splitList(args.Site)
		if err != nil {
			return nil, nil, err
		}
		excludes, err := splitList(args.ExcludeSite)
		if err != nil {
			return nil, nil, err
		}

		sreq := search.Request{
			Query:        strings.TrimSpace(args.Query),
			Limit:        count,
			Lang:         args.Lang,
			After:        args.After,
			Before:       args.Before,
			Sites:        sites,
			ExcludeSites: excludes,
		}
		c, cancel := context.WithTimeout(ctx, searchTimeout)
		defer cancel()
		resp, err := searchEng.Search(c, sreq, "order", "", cfg.Defaults.SearchOrder)
		if err != nil {
			return nil, nil, err
		}
		data, err := json.Marshal(resp)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
	})

	mcp.AddTool(server, &mcp.Tool{
		Name: "srchq_web_fetch",
		Description: "Read 1-10 web pages in one call: clean markdown/text per URL, with per-URL " +
			"success/error attribution and the provider/tier that answered.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, args webFetchArgs) (*mcp.CallToolResult, any, error) {
		if len(args.URLs) == 0 {
			return nil, nil, fmt.Errorf("urls must not be empty")
		}
		if len(args.URLs) > maxFetchURLs {
			return nil, nil, fmt.Errorf("too many urls: %d (max %d)", len(args.URLs), maxFetchURLs)
		}
		c, cancel := context.WithTimeout(ctx, fetchTimeout)
		defer cancel()
		resp, err := fetchEng.Fetch(c, args.URLs, args.MaxChars, cfg.Defaults.FetchOrder, "", false)
		if err != nil {
			return nil, nil, err
		}
		data, err := json.Marshal(resp)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
	})

	return server
}

func runMCP(ctx context.Context, cfg *config.Config) error {
	server := buildMCPServer(cfg)
	return server.Run(ctx, &mcp.StdioTransport{})
}

func engineTimeout(v string) time.Duration {
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d
	}
	return 90 * time.Second
}
