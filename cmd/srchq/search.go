package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"srchq/internal/config"
	"srchq/internal/engine"
	"srchq/internal/output"
	"srchq/internal/provider"
	"srchq/internal/provider/exa"
	"srchq/internal/provider/tavily"
	"srchq/internal/types"
)

func newSearchCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:        `search "query"`,
		Short:      "Web search via a provider fallback chain (Tavily → Exa)",
		SuggestFor: []string{"query"},
		Example: `  srchq search "hono routing" -n 5
  srchq search "hono routing" --json
  srchq search "hono routing" -p exa --explain`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := loadConfig(cmd)
			if err != nil {
				return err
			}
			return runSearch(cmd, args[0], cfg)
		},
	}
	addSearchFlags(cmd)
	return cmd
}

func addSearchFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.IntP("limit", "n", 0, "results per provider (default: 10 or config)")
	flags.StringP("provider", "p", "", "use only one provider: tavily | exa")
	flags.StringP("output", "o", "", `save full output to file (.json → JSON, other → text)`)
	flags.Bool("json", false, "stable JSON output")
	flags.Bool("explain", false, "show per-provider attempts")
}

func runSearch(cmd *cobra.Command, query string, cfg *config.Config) error {
	query = strings.TrimSpace(query)
	if query == "" {
		return fmt.Errorf("query must not be empty")
	}

	limit, err := cmd.Flags().GetInt("limit")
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
	outPath, err := cmd.Flags().GetString("output")
	if err != nil {
		return err
	}

	if limit == 0 {
		limit = cfg.Defaults.SearchLimit
	}
	if limit < 1 || limit > 20 {
		return fmt.Errorf("--limit must be between 1 and 20")
	}
	if providerName != "" && providerName != "tavily" && providerName != "exa" {
		return fmt.Errorf("unknown provider %q (want tavily or exa)", providerName)
	}

	eng := engine.New([]provider.Provider{newTavily(cfg), newExa(cfg)})
	mode := "order"
	if providerName != "" {
		mode = "single"
	}

	searchTimeout, perr := time.ParseDuration(cfg.Engine.SearchTimeout)
	if perr != nil {
		searchTimeout = 90 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), searchTimeout)
	defer cancel()

	searchResp, serr := eng.Search(ctx, types.Request{Query: query, Limit: limit}, mode, providerName, cfg.Defaults.SearchOrder)

	payloadJSON := asJSON || strings.EqualFold(filepath.Ext(outPath), ".json")

	if outPath != "" {
		if werr := writeSearchFile(outPath, searchResp, payloadJSON, explain); werr != nil {
			return werr
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Output saved to %s\n", outPath)
		return serr
	}

	if asJSON {
		_ = output.JSON(cmd.OutOrStdout(), searchResp)
	} else {
		output.Text(cmd.OutOrStdout(), searchResp, explain)
	}
	return serr
}

func writeSearchFile(path string, resp types.Response, asJSON, explain bool) error {
	if asJSON {
		return output.JSONFile(path, resp)
	}
	output.TextFile(path, resp, explain)
	return nil
}

func outFlag(cmd *cobra.Command) string {
	v, _ := cmd.Flags().GetString("output")
	return v
}

func newTavily(cfg *config.Config) *tavily.Provider {
	p := tavily.New(keyOr(os.Getenv("TAVILY_API_KEY"), cfg.Providers.Tavily.Key))
	p.BaseURL = firstNonEmpty(
		os.Getenv("SRCHQ_TAVILY_URL"),
		cfg.Providers.Tavily.BaseURL,
		p.BaseURL,
	)
	p.SearchDepth = cfg.Providers.Tavily.SearchDepth
	return p
}

func newExa(cfg *config.Config) *exa.Provider {
	p := exa.New(keyOr(os.Getenv("EXA_API_KEY"), cfg.Providers.Exa.Key))
	p.BaseURL = firstNonEmpty(
		os.Getenv("SRCHQ_EXA_URL"),
		cfg.Providers.Exa.BaseURL,
		p.BaseURL,
	)
	return p
}
