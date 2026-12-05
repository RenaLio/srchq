package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"srchq/internal/config"
	"srchq/internal/fetch"
	fetchdeepseek "srchq/internal/fetch/deepseek"
	fetchexa "srchq/internal/fetch/exa"
	fetchkeenable "srchq/internal/fetch/keenable"
	"srchq/internal/fetch/local"
	fetchtavily "srchq/internal/fetch/tavily"
	"srchq/internal/output"
)

const maxFetchURLs = 10

func newFetchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:        `fetch <url> [url...]`,
		Short:      "Fetch clean page content by URL (tavily → exa → local fallback)",
		SuggestFor: []string{"extract"},
		Example: `  srchq fetch https://hono.dev/docs/api/routing
  srchq fetch https://a.com https://b.com --json
  srchq fetch https://example.com -p local --explain`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runFetch(cmd, args, cfg)
		},
	}

	flags := cmd.Flags()
	flags.StringP("provider", "p", "", "use only one provider: tavily | exa | local")
	flags.Int("max-chars", 0, "truncate each page to N characters (default: no truncation)")
	flags.Duration("timeout", 0, "overall timeout for the fetch (default: 90s or config)")
	flags.String("ua", "", `user agent for the local provider: chrome | curl | srchq | <custom>`)
	flags.StringP("output", "o", "", `save full output to file (.json → JSON, other → text)`)
	flags.Bool("json", false, "stable JSON output")
	flags.Bool("explain", false, "show per-URL attempts")

	return cmd
}

func runFetch(cmd *cobra.Command, args []string, cfg *config.Config) error {
	urls, err := normalizeURLs(args)
	if err != nil {
		return err
	}

	maxChars, err := cmd.Flags().GetInt("max-chars")
	if err != nil {
		return err
	}
	timeout, err := cmd.Flags().GetDuration("timeout")
	if err != nil {
		return err
	}
	providerName, err := cmd.Flags().GetString("provider")
	if err != nil {
		return err
	}
	asJSON, err := cmd.Flags().GetBool("json")
	if err != nil {
		return err
	}
	explain, err := cmd.Flags().GetBool("explain")
	if err != nil {
		return err
	}
	ua, err := cmd.Flags().GetString("ua")
	if err != nil {
		return err
	}
	outPath := outFlag(cmd)

	if maxChars < 0 {
		return fmt.Errorf("--max-chars must be >= 0")
	}
	if timeout < 0 {
		return fmt.Errorf("--timeout must be positive (e.g. 30s, 2m)")
	}
	if timeout == 0 {
		parsed, perr := time.ParseDuration(cfg.Engine.FetchTimeout)
		if perr != nil {
			parsed = 90 * time.Second
		}
		timeout = parsed
	}
	if timeout <= 0 {
		return fmt.Errorf("--timeout must be positive (e.g. 30s, 2m)")
	}
	switch providerName {
	case "", "tavily", "exa", "keenable", "deepseek", "local":
	default:
		return fmt.Errorf("unknown provider %q (want tavily, exa, keenable, deepseek or local)", providerName)
	}

	loc := local.New()
	uaValue := firstNonEmpty(ua, cfg.Providers.Local.UserAgent)
	if uaValue != "" {
		loc.UserAgent = local.UserAgentFor(uaValue)
	}
	loc.Concurrency = cfg.Engine.Concurrency
	if cfg.Providers.Local.SupportsPDF != nil {
		loc.PDFSupport = *cfg.Providers.Local.SupportsPDF
	}
	eng := fetch.New([]fetch.Provider{
		newFetchTavily(cfg),
		newFetchExa(cfg),
		newFetchKeenable(cfg),
		newFetchDeepSeek(cfg),
		loc,
	})
	eng.MaxTryProviders = cfg.Engine.MaxTryFetchProviders

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	resp, err := eng.Fetch(ctx, urls, maxChars, cfg.Defaults.FetchOrder, providerName, explain)

	payloadJSON := strings.EqualFold(filepath.Ext(outPath), ".json")
	if outPath != "" {
		if werr := writeFetchFile(outPath, resp, payloadJSON, explain); werr != nil {
			return werr
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Output saved to %s\n", outPath)
	} else if asJSON {
		_ = output.FetchJSON(cmd.OutOrStdout(), resp)
	} else {
		output.FetchText(cmd.OutOrStdout(), resp, explain)
	}

	if err != nil {
		if errors.Is(err, fetch.ErrNotConfigured) {
			return &exitError{code: 5, err: err}
		}
		return err
	}

	ok, failed := 0, 0
	for _, p := range resp.Pages {
		if p.OK {
			ok++
		} else {
			failed++
		}
	}
	switch {
	case ok == 0:
		return &exitError{code: 3, err: fmt.Errorf("no urls fetched")}
	case failed > 0:
		return &exitError{code: 6, err: fmt.Errorf("%d of %d urls failed", failed, len(resp.Pages))}
	}
	return nil
}

func normalizeURLs(args []string) ([]string, error) {
	seen := make(map[string]bool, len(args))
	out := make([]string, 0, len(args))
	for _, raw := range args {
		u := strings.TrimSpace(raw)
		parsed, err := url.Parse(u)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, fmt.Errorf("invalid url %q (want http or https)", raw)
		}
		if seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) > maxFetchURLs {
		return nil, fmt.Errorf("too many urls: %d (max %d)", len(out), maxFetchURLs)
	}
	return out, nil
}

func writeFetchFile(path string, resp fetch.Response, asJSON, explain bool) error {
	if asJSON {
		return output.FetchJSONFile(path, resp)
	}
	output.FetchTextFile(path, resp, explain)
	return nil
}

func newFetchKeenable(cfg *config.Config) *fetchkeenable.Provider {
	p := fetchkeenable.New(keyOr(os.Getenv("KEENABLE_API_KEY"), cfg.Providers.Keenable.Key))
	p.BaseURL = firstNonEmpty(
		os.Getenv("SRCHQ_KEENABLE_URL"),
		cfg.Providers.Keenable.BaseURL,
		p.BaseURL,
	)
	if cfg.Providers.Keenable.SupportsPDF != nil {
		p.PDFSupport = *cfg.Providers.Keenable.SupportsPDF
	}
	return p
}

func newFetchDeepSeek(cfg *config.Config) *fetchdeepseek.Provider {
	p := fetchdeepseek.New(keyOr(os.Getenv("DEEPSEEK_API_KEY"), cfg.Providers.DeepSeek.Key))
	if u := os.Getenv("SRCHQ_DEEPSEEK_URL"); u != "" {
		p.BaseURL = u
	}
	return p
}

func newFetchTavily(cfg *config.Config) *fetchtavily.Provider {
	p := fetchtavily.New(keyOr(os.Getenv("TAVILY_API_KEY"), cfg.Providers.Tavily.Key))
	p.BaseURL = firstNonEmpty(
		os.Getenv("SRCHQ_TAVILY_URL"),
		cfg.Providers.Tavily.BaseURL,
		p.BaseURL,
	)
	p.ExtractDepth = cfg.Providers.Tavily.ExtractDepth
	if cfg.Providers.Tavily.SupportsPDF != nil {
		p.PDFSupport = *cfg.Providers.Tavily.SupportsPDF
	}
	return p
}

func newFetchExa(cfg *config.Config) *fetchexa.Provider {
	p := fetchexa.New(keyOr(os.Getenv("EXA_API_KEY"), cfg.Providers.Exa.Key))
	p.BaseURL = firstNonEmpty(
		os.Getenv("SRCHQ_EXA_URL"),
		cfg.Providers.Exa.BaseURL,
		p.BaseURL,
	)
	p.MCPURL = firstNonEmpty(
		os.Getenv("SRCHQ_EXA_MCP_URL"),
		cfg.Providers.Exa.MCPURL,
		p.MCPURL,
	)
	if cfg.Providers.Exa.SupportsPDF != nil {
		p.PDFSupport = *cfg.Providers.Exa.SupportsPDF
	}
	return p
}
